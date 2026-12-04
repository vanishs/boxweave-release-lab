package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const scopedGuardUnitName = "boxweave-scoped-guard.service"
const scopedGuardUnitPath = "/etc/systemd/system/" + scopedGuardUnitName
const scopedLifecycleUnitName = "boxweave-scoped-lifecycle.service"
const scopedLifecycleUnitPath = "/etc/systemd/system/" + scopedLifecycleUnitName
const scopedIncusDropIn = "/etc/systemd/system/incus.service.d/50-boxweave-scoped-guard.conf"

const scopedGuardUnitText = "[Unit]\nDescription=BoxWeave scoped initial guard before native autostart\nAfter=nftables.service\nBefore=incus.service incus-startup.service\n\n[Service]\nType=oneshot\nExecStart=/usr/local/bin/boxweave native-scoped-guard-boot\nRemainAfterExit=yes\nUMask=0077\n"
const scopedLifecycleUnitText = "[Unit]\nDescription=BoxWeave scoped lifecycle Root verifier\nRequires=incus.service boxweave-scoped-guard.service\nAfter=incus.service boxweave-scoped-guard.service\n\n[Service]\nType=simple\nExecStart=/usr/local/bin/boxweave native-scoped-lifecycle-serve\nRestart=on-failure\nRestartSec=3s\nUMask=0077\n"
const scopedIncusDropInText = "[Unit]\nRequires=boxweave-scoped-guard.service\nAfter=boxweave-scoped-guard.service\n"

func NativeScopedFreshReview(ctx context.Context) (NativePeerFreshGuardReview, error) {
	if err := scopedFreshEffectiveAbsent(); err != nil {
		return NativePeerFreshGuardReview{}, err
	}
	if err := verifyScopedPrerequisiteExecutables(); err != nil {
		return NativePeerFreshGuardReview{}, err
	}
	return nativePeerFreshGuardReview(ctx)
}

// The network Guard is the Incus boot prerequisite. Failure to initialize
// an unrelated controller coordination inode must not prevent Incus boot
// once the complete scoped network policy is independently restored.
// The controller's own admission checks still refuse a missing/invalid gate.
func scopedGuardBootSteps(restore, gate func() error, reportGateFailure func(error)) error {
	if err := restore(); err != nil {
		return err
	}
	if err := gate(); err != nil {
		reportGateFailure(err)
	}
	return nil
}

func NativeScopedGuardBoot(ctx context.Context) error {
	return scopedGuardBootSteps(func() error {
		if err := CheckScopedGuardDegraded(); err != nil {
			return err // Never retry a possibly dispatched degraded boot.
		}
		r, initial, err := nativePeerFreshVerifiedPlan()
		if err != nil {
			return err
		}
		if err = nativePeerFreshQuarantineReceipt(r); err != nil {
			return err
		}
		current, _, err := scopedPeerBootCurrent(nativePeerFreshJournalDir, 0, r, initial, "")
		if err != nil {
			// No native write has been attempted. The independently verified
			// no-grant initial policy is strictly more restrictive than any
			// valid current policy for this exact scope.
			fmt.Fprintln(os.Stderr, "SCOPED_GUARD_POLICY_UNAVAILABLE:", err)
			return scopedGuardDegradedBoot(ctx, initial)
		}
		return nativePeerFreshGuardRestorePlan(ctx, current)
	}, func() error {
		if err := CheckScopedGuardDegraded(); err != nil {
			return err
		}
		return ensureForwardGate()
	}, func(err error) {
		fmt.Fprintln(os.Stderr, "UPGRADE_COORDINATION_GATE_UNAVAILABLE:", err)
	})
}

func scopedFreshEffectiveAbsent() error {
	if os.Geteuid() != 0 {
		return errors.New("scoped fresh install requires local root")
	}
	if err := nativePeerFreshPathsAbsent(os.Lstat); err != nil {
		return err
	}
	if _, err := os.Lstat(controllerProtectionPath); !errors.Is(err, os.ErrNotExist) {
		return errors.New("existing or unverified controller protection artifact")
	}
	for _, unit := range []string{"boxweave.service", filepath.Base(nativePeerRootUnitPath), nativeRetirementUnitName, scopedGuardUnitName, scopedLifecycleUnitName} {
		out, err := exec.Command("systemctl", "show", "-p", "LoadState", "--value", unit).Output()
		if err != nil || strings.TrimSpace(string(out)) != "not-found" {
			return errors.New("existing or unverified effective service: " + unit)
		}
	}
	return nil
}
func scopedFreshPrepare(p Plan, m Manifest, build BuildIdentity) error {
	if p.RetirementTarget != nil || p.User != "boxweave" || !nativePeerGuardSHA256Valid(p.ScopedFreshReviewSHA) {
		return errors.New("scoped fresh requires exact reviewed dedicated installation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r, err := NativeScopedFreshReview(ctx)
	if err != nil {
		return err
	}
	if r.Project != p.Project || r.ReviewSHA256 != p.ScopedFreshReviewSHA {
		return errors.New("scoped fresh reviewed scope changed")
	}
	if _, err = nativePeerFreshGuardApply(ctx, r.ReviewSHA256, true, func(d *os.File, origin nativePeerFreshJournalRecord) error {
		return writeFreshStageIntent(d, origin, r, m, build)
	}); err != nil {
		return err
	}
	return nativePeerFreshQuarantineSetup(ctx)
}
func scopedWriteExclusive(path, body string) error {
	parent := filepath.Dir(path)
	// The public systemd unit directory has an explicit intended mode.
	// A restrictive installer umask must not make its newly created
	// directory unobservable to the service user. Never change an
	// existing directory or private journal permissions.
	created := false
	if err := os.Mkdir(parent, 0755); err == nil {
		created = true
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	physical, err := filepath.EvalSymlinks(parent)
	if err != nil || physical != parent {
		return errors.New("untrusted scoped unit parent")
	}
	st, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys.Uid != 0 || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return errors.New("unsafe scoped unit parent")
	}
	if created {
		// Only the new root-owned, non-symlink systemd directory.
		if err := os.Chmod(parent, 0755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if err == nil {
		// These fixed public systemd fragments contain no secrets.
		// Match the exact maintenance contract even under umask 0077.
		// Change only the newly and exclusively created descriptor.
		err = f.Chmod(0644)
	}
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	d, err := os.Open(parent)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// CheckScopedServeMode prevents an installed scoped journal from silently
// entering the legacy controller, including when an operator omits the flag.
func CheckScopedServeMode() error {
	if e := CheckScopedDrainFence(); e != nil {
		return e
	}
	if err := refuseScopedRetirementInProgress(); err != nil {
		return err
	}
	st, err := os.Lstat(nativePeerFreshJournalDir)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("scoped installation journal missing")
	}
	if err != nil {
		return err
	}
	owner, ok := st.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != 0 || !st.IsDir() || st.Mode().Perm() != 0700 {
		return errors.New("scoped journal requires scoped controller mode")
	}
	return nil
}

func refuseScopedLegacy() error {
	return refuseScopedLegacyPaths(os.Lstat)
}

func refuseScopedLegacyPaths(lstat func(string) (fs.FileInfo, error)) error {
	for _, path := range []string{nativePeerFreshJournalDir, scopedGuardUnitPath,
		scopedLifecycleUnitPath, scopedIncusDropIn, scopedLifecycleSocket, scopedRetirementFence, retirementPurgeFence, ScopedDrainFence} {
		if info, err := lstat(path); info != nil || !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("scoped fresh evidence exists or cannot be inspected: %s; legacy maintenance unsupported", path)
		}
	}
	return nil
}
func scopedStageUnits() error {
	for _, u := range []struct{ path, body string }{{scopedGuardUnitPath, scopedGuardUnitText}, {scopedLifecycleUnitPath, scopedLifecycleUnitText}, {scopedIncusDropIn, scopedIncusDropInText}} {
		if err := scopedWriteExclusive(u.path, u.body); err != nil {
			return err
		}
	}
	return nil
}
func verifyScopedInstalled(m Manifest) error {
	if m.ScopedPeerMode == "" {
		return refuseScopedLegacy()
	}
	if m.ScopedPeerMode != nativePeerFreshMode || m.RetirementUnitSHA256 != "" {
		return errors.New("unexpected scoped installer identity")
	}
	r, _, err := nativePeerFreshVerifiedPlan()
	if err != nil {
		return err
	}
	if r.Project != m.Project {
		return errors.New("scoped installer project mismatch")
	}
	if err = nativePeerFreshQuarantineReceipt(r); err != nil {
		return err
	}
	for _, u := range []struct{ path, body string }{{scopedGuardUnitPath, scopedGuardUnitText}, {scopedLifecycleUnitPath, scopedLifecycleUnitText}, {scopedIncusDropIn, scopedIncusDropInText}} {
		st, err := os.Lstat(u.path)
		if err != nil {
			return err
		}
		own, ok := st.Sys().(*syscall.Stat_t)
		if !ok || own.Uid != 0 || own.Nlink != 1 || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 {
			return errors.New("untrusted scoped unit")
		}
		body, err := os.ReadFile(u.path)
		if err != nil || string(body) != u.body {
			return errors.New("scoped unit identity changed")
		}
	}
	return nil
}
func activateScopedGuard() error {
	if err := runLocal("systemctl", "start", scopedGuardUnitName); err != nil {
		return err
	}
	for _, prop := range []string{"Requires", "After"} {
		raw, err := exec.Command("systemctl", "show", "-p", prop, "--value", "incus.service").Output()
		if err != nil {
			return err
		}
		found := false
		for _, v := range strings.Fields(string(raw)) {
			if v == scopedGuardUnitName {
				found = true
			}
		}
		if !found {
			return errors.New("effective Incus boot guard dependency missing")
		}
	}
	return nil
}
func observeScopedInstalled(m Manifest) error {
	if m.ScopedPeerMode == "" {
		return nil
	}
	if err := verifyScopedInstalled(m); err != nil {
		return err
	}
	for _, name := range []string{scopedGuardUnitName, scopedLifecycleUnitName} {
		if err := runLocal("systemctl", "is-active", "--quiet", name); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, _, err := nativePeerFreshVerifiedPlan()
	if err != nil {
		return err
	}
	_, err = nativePeerFreshGuardCurrent(ctx, r.Project, r.Bridge)
	return err
}
