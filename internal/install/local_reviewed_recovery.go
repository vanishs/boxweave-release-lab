package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"github.com/vanishs/boxweave/internal/state"
	"golang.org/x/sys/unix"
)

type offlineLocalReviewKey struct{}

func offlineLocalReview(ctx context.Context) bool {
	v, _ := ctx.Value(offlineLocalReviewKey{}).(bool)
	return v
}

func offlineRepairStaticEvidence(i DiagnosticInstallation) bool {
	return i.Candidate == "SCOPED_V2" && i.Manifest == "VERIFIED" && i.InstalledIdentity == "VERIFIED" && i.RootJournal == "PRESENT" && i.RootProof == "VERIFIED" && i.StaticContract == "VERIFIED" && i.ScopedArtifacts == "PRESENT" && i.Dependencies == "OBSERVED" && i.GuardUnit == "ACTIVE" && i.Runtime != "VERIFIED"
}

func offlineRepairServiceState(v map[string]string, path string) bool {
	_, jobObserved := v["Job"]
	return jobObserved && v["LoadState"] == "loaded" && v["FragmentPath"] == path && (v["ActiveState"] == "inactive" || v["ActiveState"] == "failed") && v["MainPID"] == "0" && v["ControlPID"] == "0" && v["Job"] == ""
}

func verifyOfflineRepairStopped(ctx context.Context, p Plan) error {
	props := []string{"LoadState", "FragmentPath", "ActiveState", "MainPID", "ControlPID", "Job"}
	first := diagnosticSystemd(ctx, "boxweave.service", props...)
	if !offlineRepairServiceState(first, p.UnitPath) || !reflect.DeepEqual(first, diagnosticSystemd(ctx, "boxweave.service", props...)) {
		return errors.New("LOCAL_RECOVERY_CONTROLLER_NOT_PROVEN_STOPPED")
	}
	if diagnosticUnitState(diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState")) != "ACTIVE" || diagnosticUnitState(diagnosticSystemd(ctx, scopedGuardUnitName, "LoadState", "ActiveState")) != "ACTIVE" {
		return errors.New("LOCAL_RECOVERY_INCUS_OR_GUARD_UNAVAILABLE")
	}
	return nil
}

// A CLI invocation never starts/stops a service. If the controller is
// already stopped, hold the exact existing serve lock so startup recovery
// cannot race the cold observations or the restricted settlement worker.
// Online and remote callers retain the established live witness path.
func EnterLocalReviewedRecovery(ctx context.Context, p Plan) (context.Context, func(), error) {
	noop := func() {}
	if e := forwardFixed(p); e != nil {
		return ctx, noop, e
	}
	if e := CheckForwardFence(); e != nil {
		return ctx, noop, e
	}
	svc := diagnosticSystemd(ctx, "boxweave.service", "LoadState", "ActiveState")
	if diagnosticUnitState(svc) == "ACTIVE" {
		return ctx, noop, nil
	}
	if e := verifyOfflineRepairStopped(ctx, p); e != nil {
		return ctx, noop, e
	}
	uid, _, e := ServiceIdentity(p)
	if e != nil {
		return ctx, noop, e
	}
	path := filepath.Join(p.StateDir, "ledger.sqlite.serve.lock")
	fd, e := unix.Open(path, unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e != nil {
		return ctx, noop, errors.New("LOCAL_RECOVERY_EXISTING_SERVE_LOCK_UNVERIFIED")
	}
	f := os.NewFile(uintptr(fd), path)
	var st, again unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0777 != 0600 || st.Uid != uint32(uid) || st.Nlink != 1 || unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil || unix.Lstat(path, &again) != nil || again.Dev != st.Dev || again.Ino != st.Ino || again.Nlink != 1 {
		f.Close()
		return ctx, noop, errors.New("LOCAL_RECOVERY_SERVE_LOCK_BUSY_OR_UNVERIFIED")
	}
	if e = verifyOfflineRepairStopped(ctx, p); e != nil {
		f.Close()
		return ctx, noop, e
	}
	return context.WithValue(ctx, offlineLocalReviewKey{}, true), func() { f.Close() }, nil
}

type reviewedRepairLedger interface {
	scopedLifecycleLedger
	Close() error
	ReadRootProjectRepairLedger(context.Context, string, *state.ProjectRepairRequest) (state.MaintenanceLedger, error)
	ReadRootDiscardCreate(context.Context, string, string, string, string) (state.DiscardCreateOriginal, error)
	ReplayRecovery(context.Context, state.RecoveryRequest) (state.RecoveryRecord, error)
}

func openReviewedRepairLedger(ctx context.Context, p Plan) (reviewedRepairLedger, error) {
	if !offlineLocalReview(ctx) {
		return state.OpenNetworkAuditReadOnly(nativePeerRootInstalledDB)
	}
	if e := verifyOfflineRepairStopped(ctx, p); e != nil {
		return nil, e
	}
	return state.OpenColdReviewedRecovery(ctx, nativePeerRootInstalledDB)
}
