package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/blang/semver/v4"
	"github.com/vanishs/boxweave/internal/state"
)

// ForwardBaseline is the first explicitly supported clean-install lineage.
// Keep it unchanged only while the state schema, unit, privileged-helper
// protocol, root policy and persisted receipt formats remain compatible.
// Older RCs (even Schema 8) are not enrolled retrospectively.
const ForwardBaseline = "scoped-v2-schema8-forward-v2"
const ForwardStateSchema = 8

type ForwardUpgradeIdentity struct {
	Build  BuildIdentity `json:"build"`
	SHA256 string        `json:"sha256"`
}

type ForwardUpgradeReview struct {
	Schema             int                              `json:"schema"`
	Baseline           string                           `json:"baseline"`
	HostSHA256         string                           `json:"host_sha256"`
	Project            string                           `json:"project"`
	Source             ForwardUpgradeIdentity           `json:"source"`
	Target             ForwardUpgradeIdentity           `json:"target"`
	UnitSHA256         string                           `json:"unit_sha256"`
	UnitOverlaySHA256  string                           `json:"unit_overlay_sha256,omitempty"`
	ManifestSHA        string                           `json:"manifest_sha256"`
	Transition         string                           `json:"transition"`
	ReviewSHA256       string                           `json:"review_sha256"`
	Ready              bool                             `json:"ready"`
	Blockers           []string                         `json:"blockers"`
	OwnedBoxes         int                              `json:"owned_boxes"`
	Pending            int                              `json:"pending_originals"`
	PersistentBlockers []state.ForwardPersistentBlocker `json:"persistent_blockers,omitempty"`
	RetainedCreateID   string                           `json:"retained_create_id,omitempty"`
	RetainedCreateSHA  string                           `json:"retained_create_sha256,omitempty"`
}

func forwardUpgradeTransition(from, to ForwardUpgradeIdentity) (string, error) {
	for _, v := range []ForwardUpgradeIdentity{from, to} {
		if v.Build.ForwardBaseline != ForwardBaseline || v.Build.StateSchema != ForwardStateSchema ||
			!exactBuildCommit.MatchString(v.Build.Commit) || !validRetirementReviewSHA(v.SHA256) {
			return "", errors.New("UPGRADE_UNSUPPORTED_BASELINE: fresh compatible baseline required")
		}
	}
	old, err := semver.Parse(from.Build.Version)
	if err != nil {
		return "", errors.New("UPGRADE_INVALID_SOURCE_VERSION")
	}
	next, err := semver.Parse(to.Build.Version)
	if err != nil {
		return "", errors.New("UPGRADE_INVALID_TARGET_VERSION")
	}
	if from == to {
		return "EXACT_NOOP", nil
	}
	if next.LT(old) {
		return "", errors.New("UPGRADE_DOWNGRADE_UNSUPPORTED")
	}
	if !next.GT(old) {
		return "", errors.New("UPGRADE_EQUAL_VERSION_DIFFERENT_BUILD")
	}
	if from.SHA256 == to.SHA256 {
		return "", errors.New("UPGRADE_INCONSISTENT_BUILD_IDENTITY")
	}
	return "FORWARD", nil
}

// Read the root-reviewed bytes and probe a private immutable temporary copy
// as the restricted service actor. No source path is executed as root. The
// exact digest is checked before the copy is made; no approval is inferred.
func forwardCandidate(p Plan) (ForwardUpgradeIdentity, error) {
	var zero ForwardUpgradeIdentity
	if !filepath.IsAbs(p.SourceBinary) || filepath.Clean(p.SourceBinary) != p.SourceBinary ||
		!validRetirementReviewSHA(p.ExpectedDigest) {
		return zero, errors.New("UPGRADE_EXACT_CANDIDATE_AND_SHA256_REQUIRED")
	}
	raw, _, err := diagnosticReadFile(p.SourceBinary, 0, false, 128<<20)
	if err != nil || diagnosticHash(raw) != p.ExpectedDigest {
		return zero, errors.New("UPGRADE_CANDIDATE_DIGEST_OR_IDENTITY_UNVERIFIED")
	}
	dir, err := os.MkdirTemp("/tmp", "boxweave-forward-review-")
	if err != nil {
		return zero, err
	}
	defer os.RemoveAll(dir)
	// Directory is root-owned and not writable to the service identity.
	if err = os.Chmod(dir, 0755); err != nil {
		return zero, err
	}
	candidate := filepath.Join(dir, "candidate")
	if err = writeForwardCandidate(candidate, raw); err != nil {
		return zero, err
	}
	build, err := verifiedSourceBuild(p, candidate)
	if err != nil {
		return zero, err
	}
	return ForwardUpgradeIdentity{Build: build, SHA256: p.ExpectedDigest}, nil
}

// The exact immutable copy must be executable by the restricted actor,
// even when the root installer runs with umask 0077. Keep creation
// exclusive and set the final mode only after all reviewed bytes are written.
func writeForwardCandidate(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Chmod(0555)
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	return ce
}

func forwardReviewDigest(r ForwardUpgradeReview) string {
	// Bind exact installed identity and target, not a changing count or a
	// transient observation. The execution phase must re-observe quiescence.
	if r.RetainedCreateID != "" || r.RetainedCreateSHA != "" {
		return nativePrepareStateDigest("boxweave-forward-review-retained-create-v1", r.Schema, r.Baseline,
			r.HostSHA256, r.Project, r.Source, r.Target, r.UnitSHA256, r.ManifestSHA, r.Transition,
			r.UnitOverlaySHA256, r.RetainedCreateID, r.RetainedCreateSHA)
	}
	if r.UnitOverlaySHA256 != "" {
		return nativePrepareStateDigest("boxweave-forward-review-overlay-v1", r.Schema, r.Baseline, r.HostSHA256, r.Project, r.Source, r.Target, r.UnitSHA256, r.ManifestSHA, r.Transition, r.UnitOverlaySHA256)
	}
	return nativePrepareStateDigest("boxweave-forward-review-v1", r.Schema, r.Baseline,
		r.HostSHA256, r.Project, r.Source, r.Target, r.UnitSHA256, r.ManifestSHA, r.Transition)
}

// ReviewForwardUpgrade is a bounded, non-mutating inspection. It deliberately
// does NOT authorize staging, stop services, acquire a mutation fence, change
// the ledger, or start recovery. An executor must revalidate this review and
// independently fence/verify every state writer and in-flight native effect.
func ReviewForwardUpgrade(ctx context.Context, p Plan) (ForwardUpgradeReview, error) {
	var r ForwardUpgradeReview
	if os.Geteuid() != 0 || !fixedMaintenancePlan(p, filepath.Join(p.StateDir, "ledger.sqlite")) ||
		state.SchemaVersion != ForwardStateSchema {
		return r, errors.New("UPGRADE_ROOT_FIXED_SCOPE_REQUIRED")
	}
	if err := safe(p); err != nil {
		return r, err
	}
	uid, _, err := ServiceIdentity(p)
	if err != nil || p.Project != fmt.Sprintf("user-%d", uid) {
		return r, errors.New("UPGRADE_SERVICE_IDENTITY_UNVERIFIED")
	}
	if err = CheckScopedRetirementFence(); err != nil {
		return r, err
	}
	if err = CheckForwardFence(); err != nil {
		return r, err
	}
	m, err := Status(p)
	if err != nil {
		return r, err
	}
	if m.ForwardBaseline != ForwardBaseline || m.ScopedPeerMode != nativePeerFreshMode || m.RestartRequired {
		return r, errors.New("UPGRADE_UNSUPPORTED_BASELINE: fresh compatible baseline required")
	}
	raw, _, err := diagnosticReadFile(p.BinaryPath, 0, false, 128<<20)
	if err != nil || diagnosticHash(raw) != m.BinarySHA256 {
		return r, errors.New("UPGRADE_INSTALLED_BINARY_UNVERIFIED")
	}
	source, err := verifiedSourceBuild(p, p.BinaryPath)
	if err != nil || source.Version != m.Version || source.Commit != m.BuildCommit {
		return r, errors.New("UPGRADE_INSTALLED_BUILD_UNVERIFIED")
	}
	target, err := forwardCandidate(p)
	if err != nil {
		return r, err
	}
	from := ForwardUpgradeIdentity{Build: source, SHA256: m.BinarySHA256}
	transition, err := forwardUpgradeTransition(from, target)
	if err != nil {
		return r, err
	}
	host, err := migrationHostDigest()
	if err != nil {
		return r, err
	}
	manifest, _, err := diagnosticReadFile(manifestPath(p), uint32(uid), true, 65536)
	if err != nil {
		return r, err
	}
	// Re-read the exact manifest after collecting the binary identity.
	current, err := ReadManifest(p)
	if err != nil || current.Version != m.Version || current.BinarySHA256 != m.BinarySHA256 ||
		current.BuildCommit != m.BuildCommit || current.UnitSHA256 != m.UnitSHA256 ||
		current.ForwardBaseline != ForwardBaseline {
		return r, errors.New("UPGRADE_INSTALLED_IDENTITY_CHANGED")
	}
	r = ForwardUpgradeReview{Schema: 1, Baseline: ForwardBaseline, HostSHA256: host,
		Project: p.Project, Source: from, Target: target, UnitSHA256: m.UnitSHA256,
		ManifestSHA: diagnosticHash(manifest), Transition: transition, Blockers: []string{}}
	if gate, gateErr := openForwardGate(false); gateErr != nil {
		r.Blockers = append(r.Blockers, "UPGRADE_COORDINATION_GATE_UNVERIFIED")
	} else {
		_ = gate.Close()
	}
	if !m.ServiceActive || observeInstalled(p, m) != nil || forwardHelperIdentity(ctx, m.BinarySHA256) != nil {
		r.Blockers = append(r.Blockers, "UPGRADE_INSTALLED_RUNTIME_UNVERIFIED")
	}
	var unitBlockers []string
	r.UnitOverlaySHA256, unitBlockers = forwardEffectiveUnits(ctx, p)
	r.Blockers = append(r.Blockers, unitBlockers...)
	snapshot, err := state.OpenDiagnosticSnapshot(ctx, filepath.Join(p.StateDir, "ledger.sqlite"))
	if err != nil {
		r.Blockers = append(r.Blockers, "UPGRADE_LEDGER_CAPTURE_UNVERIFIED")
	} else {
		ledger, readErr := snapshot.ReadScopedMaintenanceLedger(ctx, p.Project)
		var workErr error
		if r.Transition == "FORWARD" {
			r.PersistentBlockers, workErr = snapshot.ReviewForwardPersistentWork(ctx)
		}
		closeErr := snapshot.Close()
		if workErr != nil {
			r.Blockers = append(r.Blockers, "UPGRADE_PERSISTENT_WORK_UNVERIFIED")
		}
		if readErr != nil || closeErr != nil || ledger.ForeignRows != 0 || ledger.OrphanBindings != 0 || ledger.OrphanFences != 0 {
			r.Blockers = append(r.Blockers, "UPGRADE_LEDGER_SCOPE_UNVERIFIED")
		} else {
			r.OwnedBoxes, r.Pending = len(ledger.Boxes), len(ledger.Originals)
			if r.Transition == "FORWARD" && (len(ledger.LegacyPending) != 0 || len(ledger.LegacyCompactions) != 0) {
				r.Blockers = append(r.Blockers, "UPGRADE_LEGACY_PERSISTENT_WORK_UNSETTLED")
			}
			if r.Pending != 0 {
				// Only the exact new target coordinator understands this
				// receipt. Never let an older binary execute this exception.
				self, e := sha("/proc/self/exe")
				if r.Transition == "FORWARD" && len(r.Blockers) == 0 && e == nil && self == r.Target.SHA256 &&
					forwardRetainableCreate(ledger, ledger.Originals[0].ID) {
					id := ledger.Originals[0].ID
					proof, _, e := forwardReadAbsentCreate(ctx, p, id)
					if e == nil {
						r.RetainedCreateID, r.RetainedCreateSHA = id, proof
						l, _, e := forwardLedger(ctx, p, false, r)
						if e == nil {
							_, e = forwardNative(ctx, p, l)
						}
						if e != nil {
							r.Blockers = append(r.Blockers, e.Error())
						} else if len(r.PersistentBlockers) == 1 && r.PersistentBlockers[0].Domain == "operations" && r.PersistentBlockers[0].Count == 1 {
							r.PersistentBlockers = nil
						}
					} else {
						r.Blockers = append(r.Blockers, e.Error())
					}
				}
				if r.RetainedCreateID == "" {
					r.Blockers = append(r.Blockers, "UPGRADE_UNSETTLED_ORIGINALS: reconcile without replay; for a provably absent pre-lifecycle Create, review using the exact target binary")
				}
			}
		}
	}
	for _, b := range r.PersistentBlockers {
		r.Blockers = append(r.Blockers, fmt.Sprintf("UPGRADE_UNSETTLED_PERSISTENT_WORK: %s (count=%d)", b.Domain, b.Count))
	}
	// Native operations can exist without a BoxWeave original (for example,
	// an interactive Incus terminal). Observe them before creating a fence;
	// the executor must still independently verify quiescence after fencing.
	if r.Transition == "FORWARD" {
		if err := forwardReviewNativeOperations(ctx, p); err != nil {
			r.Blockers = append(r.Blockers, err.Error())
		}
	}
	if r.Transition == "FORWARD" {
		if _, err := forwardFiles(ctx, p); err != nil {
			r.Blockers = append(r.Blockers, "UPGRADE_EXTERNAL_STATE_UNVERIFIED")
		}
		if len(r.Blockers) == 0 && r.RetainedCreateID == "" {
			l, _, e := forwardLedger(ctx, p, false, r)
			if e == nil {
				_, e = forwardNative(ctx, p, l)
			}
			if e != nil {
				r.Blockers = append(r.Blockers, e.Error())
			}
		}
	}
	r.ReviewSHA256 = forwardReviewDigest(r)
	r.Ready = len(r.Blockers) == 0
	return r, nil
}
