package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/peerscope"
	"github.com/vanishs/boxweave/internal/state"
	"golang.org/x/sys/unix"
)

type DiscardCreateReview struct {
	Project        string `json:"project"`
	OriginalID     string `json:"original_operation_id"`
	State          string `json:"state"`
	Reason         string `json:"reason,omitempty"`
	NativePresence string `json:"native_presence,omitempty"`
	UUID           string `json:"observed_uuid,omitempty"`
	ReviewSHA256   string `json:"review_sha256,omitempty"`
	AddressHistory string `json:"address_history"`
}

type discardCreateEvidence struct {
	review              DiscardCreateReview
	root                nativePeerFreshJournalRecord
	original            state.DiscardCreateOriginal
	identity, nativeSHA string
	client              incus.InstanceServer
}

func discardBlock(code string) error { return errors.New(code) }

func discardAddressMatches(value string, b state.VerifiedCreateBinding) bool {
	ip := net.ParseIP(value)
	return ip != nil && (ip.Equal(net.ParseIP(b.IPv4)) || ip.Equal(net.ParseIP(b.IPv6)))
}

// Incus stateless IPv6 reports the MAC-derived reserved address as both a
// static NIC address and a synthetic dynamic EUI-64 lease. Neither proves
// that the instance booted. Accept only the exact reserved tuple, and only
// while its already-proven native instance is present. An absent instance
// must have no remaining matching lease of either type.
func discardLeaseOwned(l api.NetworkLease, name string, b state.VerifiedCreateBinding, present bool) bool {
	if !present || l.Hostname != name || !strings.EqualFold(l.Hwaddr, b.MAC) || !discardAddressMatches(l.Address, b) {
		return false
	}
	if l.Type == "static" {
		return true
	}
	// Unlike general Create validation, discard requires an unbooted
	// quarantine. Do not accept arbitrary DHCPv4 or DHCPv6 records.
	if l.Type != "dynamic" {
		return false
	}
	ip := net.ParseIP(l.Address)
	mac, err := net.ParseMAC(b.MAC)
	if err != nil || len(mac) != 6 || ip == nil || ip.To4() != nil || !ip.Equal(net.ParseIP(b.IPv6)) {
		return false
	}
	return bytes.Equal(ip.To16()[8:], []byte{mac[0] ^ 2, mac[1], mac[2], 0xff, 0xfe, mac[3], mac[4], mac[5]})
}

func discardNativeReferences(c incus.InstanceServer, r nativePeerFreshJournalRecord, p state.ScopedCreateOriginalProof, uuid string, present bool) error {
	all, err := c.GetInstancesAllProjects(api.InstanceTypeAny)
	if err != nil {
		return discardBlock("DISCARD_NATIVE_INVENTORY_UNVERIFIED")
	}
	matches := 0
	b := p.Quarantine
	for _, v := range all {
		marker := v.Config["user.boxweave.create_operation"] == p.OriginalID
		exact := present && v.Project == r.Project && v.Name == p.Intent.Name && v.Config["volatile.uuid"] == uuid && marker
		if exact {
			matches++
		}
		if (marker || uuid != "" && v.Config["volatile.uuid"] == uuid || v.Project == r.Project && v.Name == p.Intent.Name) && !exact {
			return discardBlock("DISCARD_NATIVE_IDENTITY_CONFLICT")
		}
		for key, d := range v.ExpandedDevices {
			if d["type"] == "nic" && d["network"] == r.Bridge &&
				(strings.EqualFold(d["hwaddr"], b.MAC) || strings.EqualFold(v.Config["volatile."+key+".hwaddr"], b.MAC) || discardAddressMatches(d["ipv4.address"], b) || discardAddressMatches(d["ipv6.address"], b)) && !exact {
				return discardBlock("DISCARD_NATIVE_ADDRESS_CONFLICT")
			}
			if d["type"] == "proxy" && (strings.Contains(d["connect"], b.IPv4) || strings.Contains(d["connect"], b.IPv6)) {
				return discardBlock("DISCARD_NATIVE_FORWARD_REFERENCE")
			}
		}
	}
	if (present && matches != 1) || (!present && matches != 0) {
		return discardBlock("DISCARD_NATIVE_IDENTITY_UNVERIFIED")
	}
	for _, s := range []incus.InstanceServer{c, c.UseProject(r.Project)} {
		leases, e := s.GetNetworkLeases(r.Bridge)
		if e != nil {
			return discardBlock("DISCARD_NATIVE_LEASES_UNVERIFIED")
		}
		for _, l := range leases {
			if l.Hostname != p.Intent.Name && !strings.EqualFold(l.Hwaddr, b.MAC) && !discardAddressMatches(l.Address, b) {
				continue
			}
			if !discardLeaseOwned(l, p.Intent.Name, b, present) {
				return discardBlock("DISCARD_NATIVE_LEASE_REFERENCE")
			}
		}
	}
	forwards, e := c.GetNetworkForwards(r.Bridge)
	if e != nil {
		return discardBlock("DISCARD_NATIVE_FORWARDS_UNVERIFIED")
	}
	for _, f := range forwards {
		if discardAddressMatches(f.Config["target_address"], b) {
			return discardBlock("DISCARD_NATIVE_FORWARD_REFERENCE")
		}
		for _, port := range f.Ports {
			if discardAddressMatches(port.TargetAddress, b) {
				return discardBlock("DISCARD_NATIVE_FORWARD_REFERENCE")
			}
		}
	}
	if uuid != "" {
		acl, e := peerscope.ACLName(r.Project, r.Bridge, uuid)
		if e != nil {
			return discardBlock("DISCARD_NATIVE_UUID_UNVERIFIED")
		}
		if _, _, e = c.GetNetworkACL(acl); !api.StatusErrorCheck(e, http.StatusNotFound) {
			return discardBlock("DISCARD_NATIVE_ACL_ABSENCE_UNVERIFIED")
		}
	}
	return nil
}

// This is deliberately the pre-lifecycle quarantine case: a completed or
// partial Root lifecycle journal requires normal recovery or a different
// explicit repair. No adoption of a name, and no power change to a guest.
func observeDiscardCreate(ctx context.Context, p Plan, id, knownUUID string) (discardCreateEvidence, error) {
	return observeDiscardCreateForRequest(ctx, p, id, knownUUID, nil)
}

func observeDiscardCreateForRequest(ctx context.Context, p Plan, id, knownUUID string, request *state.RecoveryRequest) (discardCreateEvidence, error) {
	var out discardCreateEvidence
	out.review = DiscardCreateReview{Project: p.Project, OriginalID: id, State: "BLOCKED", AddressHistory: "RETAINED_NO_REUSE"}
	if !scopedLifecycleID.MatchString(id) {
		return out, discardBlock("DISCARD_EXACT_ORIGINAL_REQUIRED")
	}
	r, identity, e := currentProjectRepairScope(ctx, p)
	if e != nil {
		return out, e
	}
	out.root, out.identity = r, identity
	path, e := scopedLifecyclePath(id)
	if e != nil {
		return out, e
	}
	if _, e = os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		return out, discardBlock("DISCARD_ROOT_LIFECYCLE_JOURNAL_PRESENT_OR_UNVERIFIED")
	}
	db, e := openReviewedRepairLedger(ctx, p)
	if e != nil {
		return out, discardBlock("DISCARD_LEDGER_UNVERIFIED")
	}
	defer db.Close()
	readOriginal := func(uuid string) (state.DiscardCreateOriginal, error) {
		if local, settling := localReviewedTarget(ctx); settling {
			cold, ok := db.(*state.ColdReviewedRecovery)
			if !ok || request != nil || local.Kind != "DISCARD_CREATE" || local.OriginalID != id {
				return state.DiscardCreateOriginal{}, state.ErrInvalid
			}
			return cold.ReadLocalReviewedDiscardOriginal(ctx, local, r.Bridge, id, uuid)
		}
		if request != nil {
			if request.Layer != r.Project || request.OriginalID != id {
				return state.DiscardCreateOriginal{}, state.ErrInvalid
			}
			live, ok := db.(*state.Store)
			if !ok {
				return state.DiscardCreateOriginal{}, state.ErrInvalid
			}
			return live.ReadRootDiscardCreateForRequest(ctx, *request, r.Bridge, uuid)
		}
		return db.ReadRootDiscardCreate(ctx, r.Project, r.Bridge, id, uuid)
	}
	orig, e := readOriginal(knownUUID)
	if e != nil {
		return out, discardBlock(state.DiscardOriginalFailureClass(e))
	}
	c, e := prepareClient(ctx)
	if e != nil {
		return out, discardBlock("DISCARD_NATIVE_UNAVAILABLE")
	}
	c = c.UseProject("default")
	own := c.UseProject(r.Project)
	if e = nativeScopedRecoveryIdle(ctx, own, orig.Original.NativeID); e != nil {
		return out, discardBlock("DISCARD_ORIGINAL_OR_PROJECT_NATIVE_BUSY")
	}
	inst, tag, e := own.GetInstance(orig.Original.Intent.Name)
	present := e == nil
	uuid := knownUUID
	pending := ""
	if present {
		if inst == nil || tag == "" || nativeScopedCreateBindingCheck(inst, orig.Original, peerscope.QuarantineACL, false, false) != nil || !(inst.LastUsedAt.IsZero() || inst.LastUsedAt.Unix() == 0) || inst.Ephemeral || inst.Stateful || (uuid != "" && inst.Config["volatile.uuid"] != uuid) {
			return out, discardBlock("DISCARD_NATIVE_INSTANCE_NOT_EXACT_UNBOOTED_QUARANTINE")
		}
		uuid = inst.Config["volatile.uuid"]
		pending = inst.Name
		snapshots, e := own.GetInstanceSnapshotNames(pending)
		if e != nil || len(snapshots) != 0 {
			return out, discardBlock("DISCARD_NATIVE_SNAPSHOT_DEPENDENCY")
		}
		backups, e := own.GetInstanceBackupNames(pending)
		if e != nil || len(backups) != 0 {
			return out, discardBlock("DISCARD_NATIVE_BACKUP_DEPENDENCY")
		}
	} else if !api.StatusErrorCheck(e, http.StatusNotFound) {
		return out, discardBlock("DISCARD_NATIVE_ABSENCE_UNVERIFIED")
	}
	again, e := readOriginal(uuid)
	if e != nil || !reflect.DeepEqual(again, orig) {
		return out, discardBlock("DISCARD_ORIGINAL_OR_IDENTITY_CHANGED")
	}
	pf, _, nw, e := nativePeerFreshQuarantineRead(ctx, c, r, pending)
	if e != nil || nativeScopedLifecycleInventory(ctx, c, db, r, nw, pending, "", "") != nil {
		return out, discardBlock("DISCARD_PROJECT_POLICY_OR_NATIVE_TOPOLOGY_UNVERIFIED")
	}
	pool := pf.Devices["root"]["pool"]
	if present && inst.ExpandedDevices["root"]["pool"] != pool {
		return out, discardBlock("DISCARD_NATIVE_ROOT_POOL_CHANGED")
	}
	volume, vt, e := own.GetStoragePoolVolume(pool, "container", orig.Original.Intent.Name)
	if present {
		if e != nil || volume == nil || vt == "" || volume.Name != pending || volume.Type != "container" || volume.Project != r.Project || len(volume.UsedBy) != 1 || !nativePeerGuardOwnedURL(volume.UsedBy[0], "instances", pending, r.Project) {
			return out, discardBlock("DISCARD_NATIVE_ROOT_VOLUME_UNVERIFIED")
		}
	} else if !api.StatusErrorCheck(e, http.StatusNotFound) {
		return out, discardBlock("DISCARD_NATIVE_ROOT_VOLUME_ABSENCE_UNVERIFIED")
	}
	if e = discardNativeReferences(c, r, orig.Original, uuid, present); e != nil {
		return out, e
	}
	if e = nativeScopedRecoveryIdle(ctx, own, orig.Original.NativeID); e != nil {
		return out, discardBlock("DISCARD_NATIVE_CHANGED_OR_BUSY")
	}
	last, e := readOriginal(uuid)
	if e != nil || !reflect.DeepEqual(last, orig) {
		return out, discardBlock("DISCARD_ORIGINAL_CHANGED")
	}
	if _, e = nativePeerFreshGuardCurrent(ctx, r.Project, r.Bridge); e != nil {
		return out, discardBlock("DISCARD_GUARD_UNVERIFIED")
	}
	out.original, out.client = orig, own
	out.review.NativePresence = "ABSENT"
	out.review.UUID = uuid
	if present {
		fresh, ft, e := own.GetInstance(pending)
		if e != nil || fresh == nil || ft != tag || !reflect.DeepEqual(fresh.Writable(), inst.Writable()) || fresh.Status != "Stopped" || fresh.LastUsedAt != inst.LastUsedAt {
			return out, discardBlock("DISCARD_NATIVE_PREIMAGE_CHANGED")
		}
		out.review.NativePresence = "PRESENT"
		out.nativeSHA = nativePrepareStateDigest("discard-native-v1", tag, inst.Writable(), inst.LastUsedAt, volume.Writable(), vt)
	} else {
		if _, _, e = own.GetInstance(orig.Original.Intent.Name); !api.StatusErrorCheck(e, http.StatusNotFound) {
			return out, discardBlock("DISCARD_NATIVE_ABSENCE_CHANGED")
		}
		out.nativeSHA = nativePrepareStateDigest("discard-native-absent-v1", r.Project, orig.Original.Intent.Name, uuid, orig.Original.Quarantine)
	}
	out.review.State = "REVIEW_READY"
	out.review.ReviewSHA256 = nativePrepareStateDigest("discard-create-review-v1", r.HostSHA256, r.GuardSHA256, identity, orig.OriginalSHA256, out.review.NativePresence, uuid, out.nativeSHA)
	return out, nil
}

func ReviewDiscardCreate(ctx context.Context, p Plan, id string) DiscardCreateReview {
	o, e := observeDiscardCreate(ctx, p, id, "")
	if e != nil {
		o.review.Reason = e.Error()
	}
	return o.review
}

// The original review and native-absence proof are immutable Root-owned
// records. Native delete and ledger settlement are distinct stages.
type discardCreateJournal struct {
	Schema                                                          int
	Project, Bridge, HostSHA256, GuardSHA256                        string
	OriginalID, OriginalSHA256, NativeID, UUID, Name                string
	Reviewer, KeySHA256, ReviewSHA256, NativePresence, NativeSHA256 string
	RecoveryID, TrackingID, LedgerKeySHA256                         string
}

func discardJournalPath(id, stage string) string {
	return filepath.Join(nativePeerFreshJournalDir, "discard-"+id+"-"+stage+".json")
}

func discardJournalRead(id, stage string, v any) error {
	if !scopedLifecycleID.MatchString(id) {
		return state.ErrInvalid
	}
	b, _, e := diagnosticReadFile(discardJournalPath(id, stage), 0, true, 16384)
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, v); e != nil {
		return e
	}
	raw, e := json.Marshal(v)
	if e != nil || !bytes.Equal(b, append(raw, '\n')) {
		return discardBlock("DISCARD_JOURNAL_UNVERIFIED")
	}
	return nil
}

func discardJournalWrite(id, stage string, v any) error {
	if !scopedLifecycleID.MatchString(id) {
		return state.ErrInvalid
	}
	d, e := nativePeerFreshJournalOpenAt(nativePeerFreshJournalDir, 0)
	if e != nil {
		return e
	}
	defer d.Close()
	raw, e := json.Marshal(v)
	if e != nil || len(raw) > 16383 {
		return state.ErrInvalid
	}
	f, e := os.CreateTemp(nativePeerFreshJournalDir, ".discard-tmp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(append(raw, '\n'))
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if e = unix.Renameat2(int(d.Fd()), filepath.Base(f.Name()), int(d.Fd()), filepath.Base(discardJournalPath(id, stage)), unix.RENAME_NOREPLACE); e != nil {
		return e
	}
	return d.Sync()
}

// Stable actor identity binds the original approval, not a rotating OAuth
// access credential. Local reviewers remain a separate namespace.
func discardReviewer(r state.RecoveryRequest) string {
	if r.LocalReviewer != "" {
		return r.LocalReviewer
	}
	return "mcp:" + r.ActorID
}

func discardJournalMatches(j discardCreateJournal, r state.RecoveryRequest) bool {
	return j.Schema == 1 && j.Project == r.Layer && j.OriginalID == r.OriginalID && j.ReviewSHA256 == r.DiscardReviewSHA256 && j.Reviewer == discardReviewer(r) && j.KeySHA256 == nativePrepareStateDigest("discard-key-v1", r.Key) &&
		nativePeerGuardSHA256Valid(j.HostSHA256) && nativePeerGuardSHA256Valid(j.GuardSHA256) && nativePeerGuardSHA256Valid(j.OriginalSHA256) && nativePeerGuardSHA256Valid(j.NativeSHA256) && j.NativeID != "" && safePrereqName.MatchString(j.Name) && (j.NativePresence == "ABSENT" || j.NativePresence == "PRESENT" && j.UUID != "")
}

// Called only after CLI root approval under the existing maintenance lock.
// The request-byte gate excludes controller admission during native and DB
// effects; native administrator mutations are independently re-observed.
func ApplyDiscardCreate(ctx context.Context, p Plan, r state.RecoveryRequest, settle func(state.DiscardCreateProof) (state.RecoveryRecord, error)) (state.RecoveryRecord, error) {
	var zero state.RecoveryRecord
	if os.Geteuid() != 0 || r.Layer != p.Project || settle == nil || state.ValidateDiscardCreateRequest(r) != nil {
		return zero, state.ErrInvalid
	}
	root, _, e := currentProjectRepairScope(ctx, p)
	if e != nil {
		return zero, e
	}
	gate, e := openForwardGate(true)
	if e != nil {
		return zero, e
	}
	defer gate.Close()
	if r.LocalReviewer == "" {
		e = waitReviewedRequestGate(ctx, gate)
	} else {
		e = forwardRequestLock(gate, true)
	}
	if e != nil {
		return zero, discardBlock("DISCARD_CONTROLLER_REQUESTS_BUSY")
	}
	db, e := openReviewedRepairLedger(ctx, p)
	if e != nil {
		return zero, e
	}
	var request *state.RecoveryRequest
	var admitted state.Receipt
	var pending bool
	if r.LocalReviewer == "" {
		live, ok := db.(*state.Store)
		if !ok {
			db.Close()
			return zero, state.ErrInvalid
		}
		rec, err := live.ReadRootReviewedDiscardAdmission(ctx, r)
		if err != nil {
			db.Close()
			return zero, err
		}
		admitted = rec
		pending = rec.State == "DISPATCHING" || rec.State == "UNKNOWN"
		request = &r
	}
	var prior state.RecoveryRecord
	var pe error
	if pending {
		pe = state.ErrNotFound
	} else {
		prior, pe = db.ReplayRecovery(ctx, r)
	}
	ce := db.Close()
	if ce != nil {
		return zero, ce
	}
	if pe == nil {
		if prior.Disposition != "DISCARDED" {
			return zero, state.ErrConflict
		}
		return prior, nil
	}
	if !errors.Is(pe, state.ErrNotFound) {
		return zero, pe
	}
	checkAuthority := func() error {
		if r.LocalReviewer != "" {
			return nil
		}
		db, e := state.OpenNetworkAuditReadOnly(nativePeerRootInstalledDB)
		if e != nil {
			return e
		}
		defer db.Close()
		return db.RequireReviewedRecoveryActor(ctx, r.ActorID, r.TokenID)
	}
	if e = checkAuthority(); e != nil {
		return zero, e
	}
	var j discardCreateJournal
	e = discardJournalRead(r.OriginalID, "intent", &j)
	if errors.Is(e, os.ErrNotExist) {
		// A missing intent alone is not evidence of no prior dispatch.
		for _, stage := range []string{"delete-dispatch", "delete-native", "verified"} {
			if _, err := os.Lstat(discardJournalPath(r.OriginalID, stage)); !errors.Is(err, os.ErrNotExist) {
				return zero, discardBlock("DISCARD_ORPHAN_JOURNAL_UNVERIFIED")
			}
		}
		o, e := observeDiscardCreateForRequest(ctx, p, r.OriginalID, "", request)
		if e != nil {
			if request != nil {
				return zero, state.PreDispatchError{Class: "DISCARD_REVIEW_BLOCKED"}
			}
			return zero, e
		}
		if o.review.ReviewSHA256 != r.DiscardReviewSHA256 {
			if request != nil {
				return zero, state.PreDispatchError{Class: "DISCARD_REVIEW_CHANGED"}
			}
			return zero, discardBlock("DISCARD_REVIEW_CHANGED")
		}
		j = discardCreateJournal{Schema: 1, Project: r.Layer, Bridge: o.root.Bridge, HostSHA256: o.root.HostSHA256, GuardSHA256: o.root.GuardSHA256,
			OriginalID: r.OriginalID, OriginalSHA256: o.original.OriginalSHA256, NativeID: o.original.Original.NativeID, UUID: o.review.UUID, Name: o.original.Original.Intent.Name,
			Reviewer: discardReviewer(r), KeySHA256: nativePrepareStateDigest("discard-key-v1", r.Key), ReviewSHA256: r.DiscardReviewSHA256, NativePresence: o.review.NativePresence, NativeSHA256: o.nativeSHA}
		if request != nil {
			j.RecoveryID, j.TrackingID, j.LedgerKeySHA256 = admitted.ID, admitted.TrackingID, reviewedLedgerKey(r.Key)
		}
		if e = checkAuthority(); e != nil {
			return zero, e
		}
		if e = discardJournalWrite(r.OriginalID, "intent", j); e != nil {
			return zero, e
		}
	} else if e != nil {
		return zero, discardBlock("DISCARD_ORIGINAL_JOURNAL_UNVERIFIED")
	}
	if !discardJournalMatches(j, r) || j.HostSHA256 != root.HostSHA256 || j.GuardSHA256 != root.GuardSHA256 || j.Bridge != root.Bridge {
		return zero, discardBlock("DISCARD_ORIGINAL_REVIEW_OR_KEY_CHANGED")
	}
	if request != nil && (j.RecoveryID != admitted.ID || j.TrackingID != admitted.TrackingID || j.LedgerKeySHA256 != reviewedLedgerKey(r.Key)) {
		return zero, discardBlock("DISCARD_REVIEWED_RECEIPT_CHANGED")
	}
	check := func() (discardCreateEvidence, error) {
		o, e := observeDiscardCreateForRequest(ctx, p, r.OriginalID, j.UUID, request)
		if e != nil {
			return o, e
		}
		if o.original.OriginalSHA256 != j.OriginalSHA256 || o.original.Original.NativeID != j.NativeID || o.review.UUID != j.UUID || o.original.Original.Intent.Name != j.Name {
			return o, discardBlock("DISCARD_ORIGINAL_CHANGED")
		}
		return o, nil
	}
	return completeReviewedDiscard(j, check, checkAuthority, func() error {
		if e := checkAuthority(); e != nil {
			return e
		}
		if offlineLocalReview(ctx) {
			return verifyOfflineRepairStopped(ctx, p)
		}
		return nil
	}, func(stage string, v any) error {
		return discardJournalRead(r.OriginalID, stage, v)
	}, func(stage string, v any) error {
		return discardJournalWrite(r.OriginalID, stage, v)
	}, settle)
}

// completeReviewedDiscard owns the post-admission journal state machine.
// ApplyDiscardCreate supplies the fixed protected journal and freshly
// authenticated native observations. The callbacks are internal, not a
// CLI/MCP selector; isolated unit tests can exercise uncertain settlement
// without modifying an installed ledger or its schema.
func completeReviewedDiscard(j discardCreateJournal, check func() (discardCreateEvidence, error), checkAuthority, authorizeDispatch func() error, read func(string, any) error, write func(string, any) error, settle func(state.DiscardCreateProof) (state.RecoveryRecord, error)) (state.RecoveryRecord, error) {
	var zero state.RecoveryRecord
	var verified state.DiscardCreateProof
	ve := read("verified", &verified)
	if ve != nil && !errors.Is(ve, os.ErrNotExist) {
		return zero, discardBlock("DISCARD_VERIFIED_JOURNAL_UNVERIFIED")
	}
	o, e := check()
	if e != nil {
		return zero, e
	}
	if o.review.NativePresence == "PRESENT" {
		if ve == nil || j.NativePresence != "PRESENT" || o.nativeSHA != j.NativeSHA256 {
			return zero, discardBlock("DISCARD_NATIVE_PREIMAGE_CHANGED")
		}
		var dispatch, nativeDelete string
		de := read("delete-native", &nativeDelete)
		ds := read("delete-dispatch", &dispatch)
		if !errors.Is(de, os.ErrNotExist) || !errors.Is(ds, os.ErrNotExist) {
			return zero, discardBlock("DISCARD_PRIOR_DELETE_UNRESOLVED: inspect original; no native replay")
		}
		// Persist the dispatch boundary before the native request. A lost
		// acknowledgement or crash must never permit a second DELETE.
		if e = authorizeDispatch(); e != nil {
			return zero, e
		}
		if e = write("delete-dispatch", j.ReviewSHA256); e != nil {
			return zero, e
		}
		// Fresh exact identity, stopped quarantine, no dependencies, no
		// other active native operation. Never retry the original Create.
		op, e := o.client.DeleteInstance(j.Name)
		if e != nil || op == nil || op.Get().ID == "" {
			return zero, discardBlock("DISCARD_DELETE_ACK_UNVERIFIED: resume same reviewed key")
		}
		if e = write("delete-native", op.Get().ID); e != nil {
			return zero, e
		}
		if e = op.Wait(); e != nil {
			return zero, discardBlock("DISCARD_DELETE_OUTCOME_UNVERIFIED: resume same reviewed key")
		}
	}
	for i := 0; i < 2; i++ {
		o, e = check()
		if e != nil {
			return zero, e
		}
		if o.review.NativePresence != "ABSENT" {
			return zero, discardBlock("DISCARD_NATIVE_POSTSTATE_UNVERIFIED")
		}
	}
	proof := state.DiscardCreateProof{Project: j.Project, Bridge: j.Bridge, OriginalID: j.OriginalID, OriginalSHA256: j.OriginalSHA256, NativeID: j.NativeID, UUID: j.UUID, ReviewSHA256: j.ReviewSHA256,
		EvidenceSHA256: nativePrepareStateDigest("discard-verified-v1", j, o.nativeSHA), AbsenceVerified: true}
	if ve == nil {
		if proof != verified {
			return zero, discardBlock("DISCARD_VERIFIED_WITNESS_CHANGED")
		}
	} else if e = write("verified", proof); e != nil {
		return zero, e
	}
	if e = checkAuthority(); e != nil {
		return zero, e
	}
	return settle(proof)
}
