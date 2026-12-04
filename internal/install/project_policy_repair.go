package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/state"
)

type ProjectPolicySetting struct {
	Key        string `json:"key"`
	Actual     string `json:"actual"`
	Expected   string `json:"expected"`
	Present    bool   `json:"present"`
	Repairable bool   `json:"repairable"`
}

type ProjectPolicyReview struct {
	Project      string                 `json:"project"`
	State        string                 `json:"state"`
	Reason       string                 `json:"reason,omitempty"`
	Settings     []ProjectPolicySetting `json:"settings,omitempty"`
	Repairable   bool                   `json:"repairable"`
	ReviewSHA256 string                 `json:"review_sha256,omitempty"`
}

func scopedProjectScopeMatches(config api.ConfigMap, bridge string) bool {
	for k, v := range scopedProjectScope(bridge) {
		if config[k] != v {
			return false
		}
	}
	return true
}

func projectPolicySettings(config api.ConfigMap, bridge string) ([]ProjectPolicySetting, bool, bool) {
	scope, caps := scopedProjectScope(bridge), scopedProjectCapabilities()
	keys := make([]string, 0, len(scope)+len(caps))
	for k := range scope {
		keys = append(keys, k)
	}
	for k := range caps {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]ProjectPolicySetting, 0, len(keys))
	drift, unsafe := false, false
	for _, k := range keys {
		expected, cap := caps[k]
		if !cap {
			expected = scope[k]
		}
		actual, present := config[k]
		if actual != expected {
			drift = true
			unsafe = unsafe || !cap
		}
		out = append(out, ProjectPolicySetting{Key: k, Actual: actual, Expected: expected, Present: present, Repairable: cap && actual != expected})
	}
	return out, drift, unsafe
}

type projectRepairEvidence struct {
	review                                                  ProjectPolicyReview
	client                                                  incus.InstanceServer
	before, after                                           api.ProjectPut
	tag                                                     string
	hostSHA, guardSHA, identitySHA, ledgerSHA, installedSHA string
}

func currentProjectRepairScope(ctx context.Context, p Plan) (nativePeerFreshJournalRecord, string, error) {
	var zero nativePeerFreshJournalRecord
	if err := forwardFixed(p); err != nil {
		return zero, "", errors.New("PROJECT_REPAIR_ROOT_SCOPE_UNVERIFIED")
	}
	if CheckForwardFence() != nil {
		return zero, "", errors.New("PROJECT_REPAIR_UPGRADE_IN_PROGRESS")
	}
	i := ObserveDiagnosticInstallation(ctx, p, filepath.Join(p.StateDir, "ledger.sqlite"))
	m, err := Status(p)
	self, se := sha("/proc/self/exe")
	historical := p.SourceBinary != ""
	if err != nil || se != nil || !historical && self != m.BinarySHA256 || i.RootProof != "VERIFIED" || i.InstalledIdentity != "VERIFIED" || i.StaticContract != "VERIFIED" {
		return zero, "", errors.New("PROJECT_REPAIR_CURRENT_INSTALLATION_UNVERIFIED")
	}
	identity := i.IdentitySHA256
	if historical {
		var e error
		identity, e = historicalProjectPreparationIdentity(ctx, p, m, i, self)
		if e != nil {
			return zero, "", e
		}
	} else if offlineLocalReview(ctx) {
		if !offlineRepairStaticEvidence(i) || verifyOfflineRepairStopped(ctx, p) != nil || VerifyScopedGCReviewIdentity(p, m) != nil {
			return zero, "", errors.New("PROJECT_REPAIR_OFFLINE_INSTALLATION_UNVERIFIED")
		}
		m.ServiceActive = false
		identity = nativePrepareStateDigest("local-offline-repair-v1", m)
	} else if i.Mode != "SCOPED_V2" || i.Runtime != "VERIFIED" || identity == "" {
		return zero, "", errors.New("PROJECT_REPAIR_CURRENT_INSTALLATION_UNVERIFIED")
	}
	if diagnosticUnitState(diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState")) != "ACTIVE" {
		return zero, "", errors.New("PROJECT_REPAIR_INCUS_INACTIVE")
	}
	r, _, err := nativePeerFreshVerifiedPlan()
	if err != nil || r.Project != p.Project || nativePeerFreshQuarantineReceipt(r) != nil {
		return zero, "", errors.New("PROJECT_REPAIR_ROOT_JOURNAL_UNVERIFIED")
	}
	if _, err = nativePeerFreshGuardCurrent(ctx, r.Project, r.Bridge); err != nil {
		return zero, "", errors.New("PROJECT_REPAIR_GUARD_UNVERIFIED")
	}
	return r, identity, nil
}

// Read the exact pending pre-lifecycle Create, if any. Only the incident's
// stopped quarantine shape is accepted; do not adopt an unrelated instance.
func projectRepairPending(ctx context.Context, c incus.InstanceServer, db reviewedRepairLedger, r nativePeerFreshJournalRecord, request *state.ProjectRepairRequest) (string, string, error) {
	// The pinned Root audit connection already supplies a read-only
	// transaction. Do not run the standalone DB file-copy collector in a
	// process with an open SQLite source connection.
	var l state.MaintenanceLedger
	var err error
	local, settling := localReviewedTarget(ctx)
	if settling {
		cold, ok := db.(*state.ColdReviewedRecovery)
		if !ok || request != nil || local.Kind != "PROJECT_REPAIR" {
			return "", "", state.ErrInvalid
		}
		l, err = cold.ReadLocalReviewedProjectLedger(ctx, local)
	} else {
		l, err = db.ReadRootProjectRepairLedger(ctx, r.Project, request)
	}
	if err != nil || l.ForeignRows != 0 {
		return "", "", errors.New("PROJECT_REPAIR_LEDGER_UNVERIFIED")
	}
	pending := ""
	pendingSHA := ""
	if len(l.Originals) > 1 {
		return "", "", errors.New("PROJECT_REPAIR_ORIGINALS_BUSY_OR_UNPROVED")
	}
	for _, o := range l.Originals {
		if o.State != "UNKNOWN" || o.Action != "box_create" || pending != "" {
			return "", "", errors.New("PROJECT_REPAIR_ORIGINALS_BUSY_OR_UNPROVED")
		}
		readOriginal := func(uuid string) (state.DiscardCreateOriginal, error) {
			if settling {
				return db.(*state.ColdReviewedRecovery).ReadLocalReviewedProjectPendingCreate(ctx, local, r.Bridge, o.ID, uuid)
			}
			if request != nil {
				live, ok := db.(*state.Store)
				if !ok {
					return state.DiscardCreateOriginal{}, state.ErrInvalid
				}
				return live.ReadRootProjectRepairPendingCreate(ctx, *request, r.Bridge, o.ID, uuid)
			}
			return db.ReadRootDiscardCreate(ctx, r.Project, r.Bridge, o.ID, uuid)
		}
		proof, e := readOriginal("")
		if e != nil {
			return "", "", errors.New(state.DiscardOriginalFailureClass(e))
		}
		p := proof.Original
		path, e := scopedLifecyclePath(o.ID)
		if e != nil {
			return "", "", e
		}
		if _, e = os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
			return "", "", errors.New("PROJECT_REPAIR_PENDING_ROOT_EFFECT_UNVERIFIED")
		}
		own := c.UseProject(r.Project)
		if e = nativeScopedRecoveryIdle(ctx, own, p.NativeID); e != nil {
			return "", "", errors.New("PROJECT_REPAIR_PENDING_NATIVE_IDLE_UNVERIFIED")
		}
		inst, tag, e := own.GetInstance(p.Intent.Name)
		if api.StatusErrorCheck(e, 404) {
			if e = discardNativeReferences(c, r, p, "", false); e != nil {
				return "", "", e
			}
			pendingSHA = nativePrepareStateDigest(proof.OriginalSHA256, "ABSENT")
			continue
		}
		if e != nil || inst == nil || tag == "" || nativeScopedCreateBindingCheck(inst, p, p.Quarantine.ACL, false, false) != nil || !(inst.LastUsedAt.IsZero() || inst.LastUsedAt.Unix() == 0) {
			return "", "", errors.New("PROJECT_REPAIR_PENDING_INSTANCE_UNVERIFIED")
		}
		again, e := readOriginal(inst.Config["volatile.uuid"])
		if e != nil || !reflect.DeepEqual(again, proof) {
			return "", "", errors.New("PROJECT_REPAIR_PENDING_IDENTITY_UNVERIFIED")
		}
		if e = discardNativeReferences(c, r, p, inst.Config["volatile.uuid"], true); e != nil {
			return "", "", e
		}
		pending = p.Intent.Name
		pendingSHA = nativePrepareStateDigest(proof.OriginalSHA256, tag, inst.Writable())
	}
	return pending, nativePrepareStateDigest(l.ObservationDigest(), pendingSHA), nil
}

func observeProjectRepair(ctx context.Context, p Plan) projectRepairEvidence {
	return observeProjectRepairForRequest(ctx, p, nil, false)
}

func observeProjectRepairForRequest(ctx context.Context, p Plan, request *state.ProjectRepairRequest, proveMatch bool) (out projectRepairEvidence) {
	out.review = ProjectPolicyReview{Project: p.Project, State: "UNVERIFIED", Reason: "PROJECT_REPAIR_SCOPE_UNVERIFIED"}
	r, identity, err := currentProjectRepairScope(ctx, p)
	if err != nil {
		out.review.Reason = err.Error()
		return
	}
	c, err := prepareClient(ctx)
	if err != nil {
		out.review.Reason = "PROJECT_REPAIR_NATIVE_UNVERIFIED"
		return
	}
	c = c.UseProject("default")
	own := c.UseProject(r.Project)
	pr, tag, err := own.GetProject(r.Project)
	if err != nil || pr == nil || pr.Name != r.Project || tag == "" {
		out.review.Reason = "PROJECT_REPAIR_PROJECT_IDENTITY_UNVERIFIED"
		return
	}
	if p.SourceBinary != "" {
		if request != nil {
			out.review.Reason = "PROJECT_REPAIR_HISTORICAL_LOCAL_ONLY"
			return
		}
		pre, e := scopedForwardPreimageRead(r)
		if e != nil || !historicalPreparationPolicy(pre, pr.Writable()) {
			out.review.Reason = "PROJECT_REPAIR_HISTORICAL_POLICY_NOT_EXACT"
			return
		}
	}
	settings, drift, unsafe := projectPolicySettings(pr.Config, r.Bridge)
	out.review.Settings = settings
	if !drift {
		out.review.State = "MATCH"
		out.review.Reason = ""
		if !proveMatch {
			return
		}
	} else {
		out.review.State = "DRIFT"
		out.review.Reason = "PROJECT_REPAIR_SCOPE_DRIFT_REQUIRES_MANUAL_REVIEW"
	}
	if unsafe {
		return
	}
	db, err := openReviewedRepairLedger(ctx, p)
	if err != nil {
		out.review.Reason = projectRepairLedgerOpenFailureClass(err)
		return
	}
	defer db.Close()
	if p.SourceBinary != "" {
		l, e := db.ReadRootProjectRepairLedger(ctx, r.Project, nil)
		if e != nil || len(l.Originals) != 0 || len(l.LegacyPending) != 0 || len(l.LegacyCompactions) != 0 || l.ForeignRows != 0 || l.OrphanBindings != 0 || l.OrphanFences != 0 {
			out.review.Reason = "PROJECT_REPAIR_HISTORICAL_LEDGER_UNSETTLED"
			return
		}
	}
	if forwardOperationInventoryErrorFromClient(own) != nil {
		out.review.Reason = "PROJECT_REPAIR_NATIVE_OPERATIONS_ACTIVE_OR_UNVERIFIED"
		return
	}
	pending, ledger, err := projectRepairPending(ctx, c, db, r, request)
	if err != nil {
		out.review.Reason = projectRepairPendingFailureClass(err)
		return
	}
	before := pr.Writable()
	pf, _, nw, err := nativePeerFreshQuarantineReadPolicy(ctx, c, r, pending, &before)
	if err != nil {
		out.review.Reason = "PROJECT_REPAIR_QUARANTINE_TOPOLOGY_UNVERIFIED"
		return
	}
	if p.SourceBinary != "" {
		pre, e := scopedForwardPreimageRead(r)
		if e != nil || !reflect.DeepEqual(pf.Writable(), pre.AfterProfile) || !reflect.DeepEqual(nw.Writable(), pre.Bridge) {
			out.review.Reason = "PROJECT_REPAIR_HISTORICAL_TOPOLOGY_NOT_EXACT"
			return
		}
	}
	if err = nativeScopedLifecycleInventory(ctx, c, db, r, nw, pending, "", ""); err != nil {
		out.review.Reason = "PROJECT_REPAIR_SCOPED_INVENTORY_UNVERIFIED"
		return
	}
	again, againTag, err := own.GetProject(r.Project)
	if err != nil || again == nil || againTag != tag || !reflect.DeepEqual(again.Writable(), before) || ctx.Err() != nil {
		out.review.Reason = "PROJECT_REPAIR_PREIMAGE_CHANGED"
		return
	}
	pendingAgain, ledgerAgain, err := projectRepairPending(ctx, c, db, r, request)
	if err != nil || pendingAgain != pending || ledgerAgain != ledger {
		out.review.Reason = "PROJECT_REPAIR_LEDGER_OR_NATIVE_CHANGED"
		return
	}
	out.client, out.before, out.after, out.tag = own, before, nativePrepareProject(before), tag
	m, err := Status(p)
	if err != nil {
		out.client = nil
		out.review.Reason = "PROJECT_REPAIR_CURRENT_INSTALLATION_UNVERIFIED"
		return
	}
	// Status includes a live service flag. The manifest identity witness
	// deliberately excludes that flag and the controller PID.
	m.ServiceActive = false
	out.installedSHA = nativePrepareStateDigest("project-repair-install-v1", m)
	out.hostSHA, out.guardSHA, out.identitySHA, out.ledgerSHA = r.HostSHA256, r.GuardSHA256, identity, ledger
	out.review.Repairable = drift
	out.review.Reason = ""
	if drift {
		out.review.ReviewSHA256 = nativePrepareStateDigest("boxweave-project-repair-v1", r.HostSHA256, r.GuardSHA256, identity, r.Project, tag, before, out.after, ledger)
	}
	return
}

func forwardOperationInventoryErrorFromClient(c incus.InstanceServer) error {
	ops, err := c.GetOperations()
	if err != nil {
		return err
	}
	return forwardOperationInventoryError(ops)
}

func ReviewProjectPolicy(ctx context.Context, p Plan) ProjectPolicyReview {
	return observeProjectRepair(ctx, p).review
}

// Root-local only. The exact reviewed preimage is reconstructed under the
// maintenance lock held by the CLI, and Incus enforces its ETag at update.
// A lost acknowledgement requires a fresh observation, not a blind replay.
func ApplyProjectPolicy(ctx context.Context, p Plan, digest string) (ProjectPolicyReview, error) {
	if !nativePeerGuardSHA256Valid(digest) {
		return ProjectPolicyReview{}, errors.New("PROJECT_REPAIR_REVIEW_REQUIRED")
	}
	gate, err := openForwardGate(true)
	if err != nil {
		return ProjectPolicyReview{}, err
	}
	defer gate.Close()
	if err = forwardRequestLock(gate, true); err != nil {
		return ProjectPolicyReview{}, errors.New("PROJECT_REPAIR_REQUESTS_BUSY")
	}
	o := observeProjectRepair(ctx, p)
	if !o.review.Repairable || o.review.ReviewSHA256 != digest {
		return o.review, errors.New("PROJECT_REPAIR_PREIMAGE_CHANGED_OR_BLOCKED")
	}
	if offlineLocalReview(ctx) {
		if err = verifyOfflineRepairStopped(ctx, p); err != nil {
			return o.review, err
		}
	}
	if err = o.client.UpdateProject(p.Project, o.after, o.tag); err != nil {
		return o.review, errors.New("PROJECT_REPAIR_EFFECT_UNCERTAIN: inspect Doctor before retry")
	}
	for n := 0; n < 2; n++ {
		pr, tag, err := o.client.GetProject(p.Project)
		if err != nil || pr == nil || tag == "" || !reflect.DeepEqual(pr.Writable(), o.after) {
			return o.review, errors.New("PROJECT_REPAIR_POSTSTATE_UNVERIFIED")
		}
	}
	post := ReviewProjectPolicy(ctx, p)
	if post.State != "MATCH" {
		return post, errors.New("PROJECT_REPAIR_POSTSTATE_UNVERIFIED")
	}
	return post, nil
}

func projectRepairPendingFailureClass(err error) string {
	if err == nil {
		return "PROJECT_REPAIR_PENDING_ORIGINAL_UNVERIFIED"
	}
	switch err.Error() {
	case "PROJECT_REPAIR_LEDGER_UNVERIFIED", "PROJECT_REPAIR_ORIGINALS_BUSY_OR_UNPROVED", "PROJECT_REPAIR_PENDING_ROOT_EFFECT_UNVERIFIED", "PROJECT_REPAIR_PENDING_NATIVE_IDLE_UNVERIFIED", "PROJECT_REPAIR_PENDING_INSTANCE_UNVERIFIED", "PROJECT_REPAIR_PENDING_IDENTITY_UNVERIFIED",
		"DISCARD_CREATE_INTENT_OR_RESERVATION_UNVERIFIED", "DISCARD_CREATE_CONFLICT_SCOPE_UNVERIFIED", "DISCARD_CREATE_DIAGNOSTIC_ORIGINAL_UNVERIFIED", "DISCARD_ORIGINAL_OR_CLAIMS_UNVERIFIED",
		"DISCARD_NATIVE_INVENTORY_UNVERIFIED", "DISCARD_NATIVE_IDENTITY_CONFLICT", "DISCARD_NATIVE_ADDRESS_CONFLICT", "DISCARD_NATIVE_FORWARD_REFERENCE", "DISCARD_NATIVE_IDENTITY_UNVERIFIED", "DISCARD_NATIVE_LEASES_UNVERIFIED", "DISCARD_NATIVE_LEASE_REFERENCE", "DISCARD_NATIVE_FORWARDS_UNVERIFIED", "DISCARD_NATIVE_UUID_UNVERIFIED", "DISCARD_NATIVE_ACL_ABSENCE_UNVERIFIED":
		return err.Error()
	}
	return "PROJECT_REPAIR_PENDING_ORIGINAL_UNVERIFIED"
}

// Report only bounded, stable error classes. An SDK/SQLite error can contain
// private paths or payloads; do not expose arbitrary error strings via MCP.
func projectRepairLedgerOpenFailureClass(err error) string {
	switch {
	case errors.Is(err, state.ErrDiagnosticMissing):
		return "PROJECT_REPAIR_LEDGER_CAPTURE_MISSING"
	case errors.Is(err, state.ErrDiagnosticUnsafe):
		return "PROJECT_REPAIR_LEDGER_CAPTURE_IDENTITY_UNVERIFIED"
	case errors.Is(err, state.ErrDiagnosticBusy):
		return "PROJECT_REPAIR_LEDGER_CAPTURE_BUSY"
	case errors.Is(err, state.ErrDiagnosticBound):
		return "PROJECT_REPAIR_LEDGER_CAPTURE_LIMIT"
	case errors.Is(err, state.ErrDiagnosticInvalid):
		return "PROJECT_REPAIR_LEDGER_CAPTURE_SCHEMA_UNVERIFIED"
	default:
		return "PROJECT_REPAIR_LEDGER_OPEN_UNVERIFIED"
	}
}
