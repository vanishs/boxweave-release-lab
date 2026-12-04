package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// This ephemeral root-owned marker is a refusal, not a policy approval.
// A cold boot may restore the independently reviewed initial no-grant policy
// if the later Peer history cannot be verified. It never restores a grant,
// changes a native ACL, replays an original, or repairs the policy journal.
const scopedGuardDegradedPath = "/run/boxweave-scoped-guard-degraded-v2"

func CheckScopedGuardDegraded() error {
	if _, err := os.Lstat(scopedGuardDegradedPath); !errors.Is(err, os.ErrNotExist) {
		return errors.New("SCOPED_GUARD_DEGRADED: original policy requires local review")
	}
	return nil
}

func scopedGuardColdBootEligible(ctx context.Context) error {
	if os.Geteuid() != 0 {
		return errors.New("SCOPED_GUARD_COLD_BOOT_ROOT_REQUIRED")
	}
	// A previously created gate might have live holders. Never unlink it,
	// assume they have exited, or enter this path on a live/manual restart.
	if _, err := os.Lstat(forwardGatePath); !errors.Is(err, os.ErrNotExist) {
		return errors.New("SCOPED_GUARD_COLD_BOOT_GATE_PRESENT")
	}
	if err := CheckScopedGuardDegraded(); err != nil {
		return err
	}
	for _, name := range []string{"incus.service", serviceName, scopedLifecycleUnitName} {
		o := diagnosticSystemd(ctx, name, "LoadState", "ActiveState", "MainPID", "Requires", "After")
		if o["LoadState"] != "loaded" || o["MainPID"] != "0" ||
			o["ActiveState"] != "inactive" && o["ActiveState"] != "failed" {
			return errors.New("SCOPED_GUARD_COLD_BOOT_SERVICE_UNVERIFIED:" + name)
		}
		if name == "incus.service" && (!slices.Contains(strings.Fields(o["Requires"]), scopedGuardUnitName) ||
			!slices.Contains(strings.Fields(o["After"]), scopedGuardUnitName)) {
			return errors.New("SCOPED_GUARD_COLD_BOOT_ORDER_UNVERIFIED")
		}
	}
	return ctx.Err()
}

// Each callback is an exact independently scoped root-local operation.
// A failed/uncertain kernel write keeps the marker and is never retried.
func scopedGuardDegradedOnce(ctx context.Context, plan NativePeerGuardPlan,
	eligible func(context.Context) error, absent nativePeerGuardWitness,
	mark func() error, install, verify nativePeerGuardWitness) error {
	if err := eligible(ctx); err != nil {
		return err
	}
	if err := absent(ctx, plan); err != nil {
		return err
	}
	if err := mark(); err != nil {
		return err
	}
	if err := install(ctx, plan); err != nil {
		return fmt.Errorf("SCOPED_GUARD_DEGRADED_KERNEL_UNCERTAIN: %w", err)
	}
	if err := verify(ctx, plan); err != nil {
		return fmt.Errorf("SCOPED_GUARD_DEGRADED_KERNEL_UNVERIFIED: %w", err)
	}
	return nil
}

func scopedGuardDegradedBoot(ctx context.Context, initial NativePeerGuardPlan) error {
	// The caller has just reverified the root-owned initial installation
	// and quarantine receipts. Only the original empty, no-grant guard
	// is eligible here; the independent readback proves every rule.
	err := scopedGuardDegradedOnce(ctx, initial, scopedGuardColdBootEligible,
		nativePeerFreshGuardAbsent, func() error {
			return scopedWriteExclusive(scopedGuardDegradedPath,
				"NO_GRANT_ONLY\n"+initial.DigestSHA256+"\n")
		}, nativePeerFreshGuardInstall, NativePeerGuardKernelReadback)
	if err == nil {
		fmt.Fprintln(os.Stderr, "SCOPED_GUARD_DEGRADED_NO_GRANT_VERIFIED: Incus boot allowed; BoxWeave remains fenced")
	}
	return err
}
