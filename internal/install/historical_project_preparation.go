package install

import (
	"context"
	"errors"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/state"
	"path/filepath"
	"reflect"
)

// The exact historical preparation must differ only by the supported
// capabilities introduced after the original preparation. An arbitrary
// drifted Project or an installation without a preimage is not migration.
func historicalPreparationPolicy(pre scopedRetirementPreimage, actual api.ProjectPut) bool {
	current := nativePrepareProject(pre.BeforeProject)
	return forwardRecordedProjectValid(pre.BeforeProject, pre.AfterProject) &&
		!reflect.DeepEqual(pre.AfterProject, current) &&
		(reflect.DeepEqual(actual, pre.AfterProject) || reflect.DeepEqual(actual, current))
}

// Only a host-local stopped-controller upgrade coordinator may use this
// route. Never changes the installed executable identity requirement of
// normal CLI/MCP user-level recovery, or authorizes an old writer.
func historicalProjectPreparationIdentity(ctx context.Context, p Plan, m Manifest, i DiagnosticInstallation, self string) (string, error) {
	if !offlineLocalReview(ctx) || m.ServiceActive || m.RestartRequired || m.ForwardBaseline != ForwardBaseline || m.ScopedPeerMode != nativePeerFreshMode ||
		state.SchemaVersion != ForwardStateSchema || self != p.ExpectedDigest || self == m.BinarySHA256 || !offlineRepairStaticEvidence(i) ||
		verifyOfflineRepairStopped(ctx, p) != nil {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_OFFLINE_SCOPE_UNVERIFIED")
	}
	source, e := verifiedSourceBuild(p, p.BinaryPath)
	if e != nil || source.Version != m.Version || source.Commit != m.BuildCommit {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_SOURCE_UNVERIFIED")
	}
	target, e := forwardCandidate(p)
	if e != nil {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_CANDIDATE_UNVERIFIED")
	}
	from := ForwardUpgradeIdentity{Build: source, SHA256: m.BinarySHA256}
	if tr, e := forwardUpgradeTransition(from, target); e != nil || tr != "FORWARD" {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_FORWARD_REQUIRED")
	}
	r, _, e := nativePeerFreshVerifiedPlan()
	if e != nil || r.Project != p.Project || nativePeerFreshQuarantineReceipt(r) != nil {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_ORIGINAL_UNVERIFIED")
	}
	pre, e := scopedForwardPreimageRead(r)
	if e != nil || !historicalPreparationPolicy(pre, pre.AfterProject) {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_ORIGINAL_UNVERIFIED")
	}
	// The static installed manifest must still be exact after the candidate
	// probe. Existing guard/topology/ledger checks remain in shared observer.
	uid, _, e := ServiceIdentity(p)
	if e != nil {
		return "", e
	}
	raw, _, e := diagnosticReadFile(filepath.Join(p.StateDir, "install-manifest.json"), uint32(uid), true, 65536)
	if e != nil {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_SOURCE_UNVERIFIED")
	}
	again, e := Status(p)
	if e != nil || again != m || verifyOfflineRepairStopped(ctx, p) != nil {
		return "", errors.New("PROJECT_REPAIR_HISTORICAL_SOURCE_CHANGED")
	}
	return nativePrepareStateDigest("historical-project-preparation-v1", r, pre, from, target, diagnosticHash(raw)), nil
}
