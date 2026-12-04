package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/state"
	"golang.org/x/sys/unix"
)

func forwardLedger(ctx context.Context, p Plan, cold bool, review ForwardUpgradeReview) (state.MaintenanceLedger, string, error) {
	var zero state.MaintenanceLedger
	s, err := state.OpenDiagnosticSnapshot(ctx, filepath.Join(p.StateDir, "ledger.sqlite"))
	if err != nil {
		return zero, "", err
	}
	defer s.Close()
	if cold && s.Capture != "SQLITE_EXCLUSIVE_COLD_COPY" {
		return zero, "", errors.New("UPGRADE_COLD_LEDGER_REQUIRED")
	}
	l, err := s.ReadScopedMaintenanceLedger(ctx, p.Project)
	// Claims are durable history, not a count of live locks. The exact
	// original states and claim lineage are verified by ForwardUpgradeDigest.
	if err != nil || !forwardRetainableCreate(l, review.RetainedCreateID) || l.ForeignRows != 0 ||
		l.OrphanBindings != 0 || l.OrphanFences != 0 || len(l.LegacyPending) != 0 || len(l.LegacyCompactions) != 0 {
		return zero, "", errors.New("UPGRADE_LEDGER_UNSETTLED_OR_SCOPE_UNVERIFIED")
	}
	if review.RetainedCreateID != "" {
		proof, bridge, e := forwardReadAbsentCreate(ctx, p, review.RetainedCreateID)
		if e != nil || proof != review.RetainedCreateSHA {
			return zero, "", errors.New("UPGRADE_RETAINED_CREATE_EVIDENCE_CHANGED_OR_UNVERIFIED")
		}
		digest, e := s.ForwardUpgradeDigestRetainingCreate(ctx, p.Project, bridge, review.RetainedCreateID, proof)
		return l, digest, e
	}
	digest, err := s.ForwardUpgradeDigest(ctx)
	return l, digest, err
}

// No broad UNKNOWN exception: the existing discard proof supports a single
// protected, acknowledged, plain pre-lifecycle Create. All other originals
// remain blockers, including an in-flight reviewed recovery.
func forwardRetainableCreate(l state.MaintenanceLedger, id string) bool {
	if id == "" {
		return len(l.Originals) == 0
	}
	if len(l.Originals) != 1 || !scopedLifecycleID.MatchString(id) {
		return false
	}
	o := l.Originals[0]
	return o.ID == id && o.Action == "box_create" && o.State == "UNKNOWN" &&
		o.NativeReceipt && o.Claims > 0 && o.ClaimProtection == "RETAINED"
}

// Read-only counterpart of the absent branch of observeDiscardCreate.
// The upgrade coordinator has its own exact source/target identity contract:
// this does not weaken currentProjectRepairScope or authorize a repair.
func forwardReadAbsentCreate(ctx context.Context, p Plan, id string) (string, string, error) {
	block := func() (string, string, error) {
		return "", "", errors.New("UPGRADE_RETAINED_CREATE_ABSENCE_UNVERIFIED")
	}
	if !scopedLifecycleID.MatchString(id) ||
		diagnosticUnitState(diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState")) != "ACTIVE" {
		return block()
	}
	r, _, err := nativePeerFreshVerifiedPlan()
	if err != nil || r.Project != p.Project || nativePeerFreshQuarantineReceipt(r) != nil {
		return block()
	}
	if _, err = nativePeerFreshGuardCurrent(ctx, r.Project, r.Bridge); err != nil {
		return block()
	}
	path, err := scopedLifecyclePath(id)
	if err != nil {
		return block()
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return block()
	}
	for _, stage := range []string{"intent", "delete-dispatch", "delete-native", "verified"} {
		if _, err = os.Lstat(discardJournalPath(id, stage)); !errors.Is(err, os.ErrNotExist) {
			return block()
		}
	}
	db, err := state.OpenNetworkAuditReadOnly(filepath.Join(p.StateDir, "ledger.sqlite"))
	if err != nil {
		return block()
	}
	defer db.Close()
	orig, err := db.ReadRootDiscardCreate(ctx, r.Project, r.Bridge, id, "")
	if err != nil {
		return block()
	}
	c, err := prepareClient(ctx)
	if err != nil {
		return block()
	}
	c = c.UseProject("default")
	own := c.UseProject(r.Project)
	if nativeScopedRecoveryIdle(ctx, own, orig.Original.NativeID) != nil {
		return block()
	}
	name := orig.Original.Intent.Name
	pf, _, nw, err := nativePeerFreshQuarantineRead(ctx, c, r, "")
	if err != nil || nativeScopedLifecycleInventory(ctx, c, db, r, nw, "", "", "") != nil {
		return block()
	}
	pool := pf.Devices["root"]["pool"]
	if pool == "" {
		return block()
	}
	for i := 0; i < 2; i++ {
		if _, _, err = own.GetInstance(name); !api.StatusErrorCheck(err, http.StatusNotFound) {
			return block()
		}
		if _, _, err = own.GetStoragePoolVolume(pool, "container", name); !api.StatusErrorCheck(err, http.StatusNotFound) {
			return block()
		}
		if discardNativeReferences(c, r, orig.Original, "", false) != nil ||
			nativeScopedRecoveryIdle(ctx, own, orig.Original.NativeID) != nil {
			return block()
		}
	}
	last, err := db.ReadRootDiscardCreate(ctx, r.Project, r.Bridge, id, "")
	if err != nil || !reflect.DeepEqual(last, orig) {
		return block()
	}
	if _, err = nativePeerFreshGuardCurrent(ctx, r.Project, r.Bridge); err != nil {
		return block()
	}
	return orig.OriginalSHA256, r.Bridge, nil
}

// ForwardNativeWitness separates persistent scope from runtime continuity.
// The original is never rebased. A different kernel boot epoch may explain
// PID and known runtime-field changes, but never a changed structural digest.
type ForwardNativeWitness struct {
	BootSHA256       string `json:"boot_sha256"`
	StructureSHA256  string `json:"structure_sha256"`
	RuntimeSHA256    string `json:"runtime_sha256"`
	BootPowerMatches bool   `json:"boot_power_matches"`
}

var forwardBootIDPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func forwardBootEpoch() (string, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	id := strings.TrimSpace(string(raw))
	if err != nil || !forwardBootIDPattern.MatchString(id) {
		return "", errors.New("UPGRADE_BOOT_EPOCH_UNVERIFIED")
	}
	return diagnosticHash([]byte(id)), nil
}

func (w ForwardNativeWitness) valid() bool {
	return validRetirementReviewSHA(w.BootSHA256) &&
		validRetirementReviewSHA(w.StructureSHA256) && validRetirementReviewSHA(w.RuntimeSHA256)
}

func forwardNativeMatches(before, now ForwardNativeWitness) bool {
	if !before.valid() || !now.valid() || before.StructureSHA256 != now.StructureSHA256 {
		return false
	}
	if before.BootSHA256 == now.BootSHA256 {
		return before == now
	}
	return now.BootPowerMatches
}

func forwardStructuralInstance(v api.Instance) api.Instance {
	v.Config = maps.Clone(v.Config)
	v.ExpandedConfig = maps.Clone(v.ExpandedConfig)
	for _, k := range []string{"volatile.last_state.power", "volatile.eth0.host_name"} {
		delete(v.Config, k)
		delete(v.ExpandedConfig, k)
	}
	v.LastUsedAt = time.Time{}
	v.Status, v.StatusCode = "", 0
	return v
}

func forwardExpectedBootPower(v api.Instance) bool {
	switch v.Config["boot.autostart"] {
	case "true":
		return v.Status == "Running"
	case "false":
		return v.Status == "Stopped"
	default:
		return false
	}
}

// Report only bounded counts and fixed reasons, never native operation metadata
// (which can contain WebSocket credentials, command arguments or environment).
func forwardActiveOperationsError(count int) error {
	if count == 0 {
		return nil
	}
	return fmt.Errorf("UPGRADE_NATIVE_OPERATIONS_ACTIVE: count=%d; inspect incus operation list for the reviewed Project; finish the operation and retry or resume the original", count)
}

func forwardOperationInventoryError(ops []api.Operation) error {
	if len(ops) > 8192 {
		return errors.New("UPGRADE_NATIVE_OPERATION_INVENTORY_UNVERIFIED")
	}
	count := 0
	for _, op := range ops {
		if !op.StatusCode.IsFinal() {
			count++
		}
	}
	return forwardActiveOperationsError(count)
}

// Review is advisory; do not start Incus through socket activation. Use only
// the exact already-verified Project. The fenced native witness remains final.
func forwardReviewNativeOperations(ctx context.Context, p Plan) error {
	if diagnosticUnitState(diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState")) != "ACTIVE" {
		return errors.New("UPGRADE_NATIVE_OPERATION_INVENTORY_UNVERIFIED")
	}
	c, err := prepareClient(ctx)
	if err != nil {
		return errors.New("UPGRADE_NATIVE_OPERATION_INVENTORY_UNVERIFIED")
	}
	ops, err := c.UseProject(p.Project).GetOperations()
	if err != nil {
		return errors.New("UPGRADE_NATIVE_OPERATION_INVENTORY_UNVERIFIED")
	}
	return forwardOperationInventoryError(ops)
}

func forwardNativeObservationError(n MaintenanceNative, owned int) error {
	if n.Evidence.State != "OBSERVED" || !validRetirementReviewSHA(n.forwardStructureSHA256) {
		return errors.New("UPGRADE_NATIVE_WITNESS_UNVERIFIED")
	}
	if err := forwardActiveOperationsError(n.ActiveOperations); err != nil {
		return err
	}
	if n.Unowned != 0 || len(n.OwnedUnverified) != 0 || len(n.OwnedMatched) != owned {
		return errors.New("UPGRADE_NATIVE_OWNERSHIP_UNVERIFIED")
	}
	if n.ProjectConfig != "AFTER" || n.ProfileConfig != "AFTER" ||
		n.BridgeConfig != "RECORDED_PREIMAGE_MATCH" || n.BridgeConsumers != "OWNED_REFERENCES_ONLY" ||
		n.BaseACLConfig != "RECORDED_PREIMAGE_MATCH" {
		return errors.New("UPGRADE_NATIVE_TOPOLOGY_UNVERIFIED")
	}
	if n.BoxACLReferences != "OBSERVED" || n.ForwardReferences != "OBSERVED" {
		return errors.New("UPGRADE_NATIVE_REFERENCES_UNVERIFIED")
	}
	return nil
}

// Independent native read: no guest exec, native write, restart or repair.
// Existing full scoped lifecycle verifier proves exact owner and ACL policy;
// maintenance observation double-reads native topology and Forward references.
func forwardNative(ctx context.Context, p Plan, l state.MaintenanceLedger) (ForwardNativeWitness, error) {
	var zero ForwardNativeWitness
	boot, err := forwardBootEpoch()
	if err != nil {
		return zero, err
	}
	incus := diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState", "MainPID")
	guard := diagnosticSystemd(ctx, scopedGuardUnitName, "LoadState", "ActiveState", "ActiveEnterTimestampMonotonic")
	if diagnosticUnitState(incus) != "ACTIVE" || diagnosticUnitState(guard) != "ACTIVE" || incus["MainPID"] == "0" ||
		incus["MainPID"] == "" || guard["ActiveEnterTimestampMonotonic"] == "" {
		return zero, errors.New("UPGRADE_NATIVE_OR_GUARD_INACTIVE")
	}
	r, _, err := nativePeerFreshVerifiedPlan()
	if err != nil || r.Project != p.Project || nativePeerFreshQuarantineReceipt(r) != nil {
		return zero, errors.New("UPGRADE_NATIVE_ROOT_SCOPE_UNVERIFIED")
	}
	if _, err = nativePeerFreshGuardCurrent(ctx, r.Project, r.Bridge); err != nil {
		return zero, errors.New("UPGRADE_NATIVE_GUARD_UNVERIFIED")
	}
	pre, err := scopedForwardPreimageRead(r)
	if err != nil {
		return zero, errors.New("UPGRADE_NATIVE_RECORDED_PREIMAGE_UNVERIFIED")
	}
	c, err := prepareClient(ctx)
	if err != nil {
		return zero, errors.New("UPGRADE_NATIVE_CLIENT_UNVERIFIED")
	}
	c = c.UseProject("default")
	_, _, nw, err := nativePeerFreshQuarantineRead(ctx, c, r, "")
	if err != nil {
		return zero, errors.New("UPGRADE_NATIVE_QUARANTINE_UNVERIFIED")
	}
	db, err := state.OpenNetworkAuditReadOnly(filepath.Join(p.StateDir, "ledger.sqlite"))
	if err != nil {
		return zero, errors.New("UPGRADE_NATIVE_NETWORK_LEDGER_UNVERIFIED")
	}
	err = nativeScopedLifecycleInventory(ctx, c, db, r, nw, "", "", "")
	ce := db.Close()
	if err != nil || ce != nil {
		return zero, errors.New("UPGRADE_NATIVE_LIFECYCLE_INVENTORY_UNVERIFIED")
	}
	i := MaintenanceInstallation{Adapter: "EXACT_RUNNING_OBSERVER_BINARY", Mode: "SCOPED_V2", Preimage: me("OBSERVED", ""),
		bridge: r.Bridge, acl: pre.Quarantine.Name, beforeProject: pre.BeforeProject, afterProject: nativePrepareProject(pre.BeforeProject),
		beforeProfile: pre.BeforeProfile, afterProfile: pre.AfterProfile, bridgePut: &pre.Bridge}
	q := pre.Quarantine.NetworkACLPut
	i.aclPut = &q
	n := ObserveMaintenanceNative(ctx, p, i, &l)
	if err := forwardNativeObservationError(n, len(l.Boxes)); err != nil {
		return zero, err
	}
	// Identity continuity for already-running guests, not merely names.
	pids := map[string]int64{}
	for _, b := range l.Boxes {
		s, _, e := c.UseProject(p.Project).GetInstanceState(b.Name)
		if e != nil || s == nil || s.Status != n.OwnedPower[b.UUID] {
			return zero, errors.New("UPGRADE_INSTANCE_STATE_UNVERIFIED")
		}
		pids[b.UUID] = s.Pid
	}
	after, err := forwardBootEpoch()
	if err != nil || boot != after ||
		!reflect.DeepEqual(incus, diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState", "MainPID")) ||
		!reflect.DeepEqual(guard, diagnosticSystemd(ctx, scopedGuardUnitName, "LoadState", "ActiveState", "ActiveEnterTimestampMonotonic")) {
		return zero, errors.New("UPGRADE_NATIVE_EPOCH_CHANGED")
	}
	return ForwardNativeWitness{BootSHA256: boot, StructureSHA256: n.forwardStructureSHA256,
		RuntimeSHA256: nativePrepareStateDigest("forward-native-v2", n.Evidence.SHA256, incus["MainPID"],
			guard["ActiveEnterTimestampMonotonic"], pids), BootPowerMatches: n.forwardBootPowerMatches}, nil
}

// Preserve actual private external files, inode identity and root originals.
// SQLite main/WAL are represented by the logical validated snapshot instead;
// shm is transient, and the manifest is separately bound by the receipt.
func forwardFiles(ctx context.Context, p Plan) (string, error) {
	uid, _, err := ServiceIdentity(p)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, root := range []struct {
		path string
		uid  uint32
	}{{p.StateDir, uint32(uid)}, {nativePeerFreshJournalDir, 0}} {
		err = filepath.WalkDir(root.path, func(path string, entry os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			rel, e := filepath.Rel(root.path, path)
			if e != nil {
				return e
			}
			if root.path == p.StateDir && (rel == "install-manifest.json" || rel == "ledger.sqlite-wal" ||
				rel == "ledger.sqlite-shm" || rel == "ledger.sqlite.serve.lock") {
				return nil
			}
			info, e := entry.Info()
			if e != nil {
				return e
			}
			st, ok := info.Sys().(*syscall.Stat_t)
			if !ok || st.Uid != root.uid || info.Mode()&0077 != 0 ||
				!info.IsDir() && (!info.Mode().IsRegular() || st.Nlink != 1) {
				return errors.New("UPGRADE_EXTERNAL_STATE_UNVERIFIED")
			}
			fmt.Fprintf(h, "%s\x00%s\x00%d/%d/%d/%d/%d\n", root.path, rel, st.Dev, st.Ino, st.Uid, st.Gid, st.Mode)
			if info.IsDir() || root.path == p.StateDir && rel == "ledger.sqlite" {
				return nil
			}
			fd, e := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
			if e != nil {
				return e
			}
			f := os.NewFile(uintptr(fd), path)
			defer f.Close()
			a, e := f.Stat()
			if e != nil || !os.SameFile(info, a) {
				return errors.New("UPGRADE_EXTERNAL_STATE_CHANGED")
			}
			fmt.Fprintln(h, a.Size())
			if _, e = io.Copy(h, f); e != nil {
				return e
			}
			b, e := f.Stat()
			after, ae := os.Lstat(path)
			if e != nil || ae != nil || !os.SameFile(a, b) || !os.SameFile(a, after) ||
				a.Size() != b.Size() || !a.ModTime().Equal(b.ModTime()) || a.Mode() != b.Mode() {
				return errors.New("UPGRADE_EXTERNAL_STATE_CHANGED")
			}
			fmt.Fprintln(h)
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func forwardHelperIdentity(ctx context.Context, digest string) error {
	p := diagnosticSystemd(ctx, scopedLifecycleUnitName, "LoadState", "ActiveState", "MainPID")
	n, err := strconv.Atoi(p["MainPID"])
	if err != nil || n < 2 || diagnosticUnitState(p) != "ACTIVE" {
		return errors.New("UPGRADE_HELPER_INACTIVE")
	}
	path := filepath.Join("/proc", strconv.Itoa(n))
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	hash, err := sha(filepath.Join(path, "exe"))
	if !ok || owner.Uid != 0 || err != nil || hash != digest {
		return errors.New("UPGRADE_HELPER_IDENTITY_MISMATCH")
	}
	return nil
}
