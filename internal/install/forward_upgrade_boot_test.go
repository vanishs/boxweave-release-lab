package install

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lxc/incus/v7/shared/api"
)

func TestForwardNativeMatchesBootEpoch(t *testing.T) {
	a := ForwardNativeWitness{BootSHA256: strings.Repeat("a", 64), StructureSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64)}
	if !forwardNativeMatches(a, a) {
		t.Fatal("unchanged exact witness refused")
	}
	b := a
	b.RuntimeSHA256 = strings.Repeat("d", 64)
	b.BootPowerMatches = true
	if forwardNativeMatches(a, b) {
		t.Fatal("same boot runtime drift accepted")
	}
	b.BootSHA256 = strings.Repeat("e", 64)
	if !forwardNativeMatches(a, b) {
		t.Fatal("verified different boot with identical structure refused")
	}
	b.BootPowerMatches = false
	if forwardNativeMatches(a, b) {
		t.Fatal("unexpected post-boot power accepted")
	}
	b.BootPowerMatches = true
	b.StructureSHA256 = strings.Repeat("f", 64)
	if forwardNativeMatches(a, b) {
		t.Fatal("changed structure accepted after reboot")
	}
	b.StructureSHA256 = a.StructureSHA256
	b.BootSHA256 = ""
	if forwardNativeMatches(a, b) {
		t.Fatal("missing epoch accepted")
	}
}

func TestForwardStructuralInstanceOnlyOmitsRuntimeFields(t *testing.T) {
	a := api.Instance{Name: "owned", Project: "user-1002", Status: "Stopped", LastUsedAt: time.Unix(1, 0),
		InstancePut: api.InstancePut{Config: api.ConfigMap{"boot.autostart": "true", "volatile.uuid": "owner",
			"volatile.uuid.generation": "generation", "volatile.eth0.host_name": "old", "volatile.last_state.power": "STOPPED",
			"volatile.idmap.current": "idmap", "user.boxweave.create_operation": "original"},
			Devices: api.DevicesMap{"root": {"type": "disk", "pool": "pool"}}}}
	b := a
	b.Config = api.ConfigMap{}
	for k, v := range a.Config {
		b.Config[k] = v
	}
	b.Config["volatile.eth0.host_name"], b.Config["volatile.last_state.power"] = "new", "RUNNING"
	b.Status, b.LastUsedAt = "Running", time.Unix(2, 0)
	if !reflect.DeepEqual(forwardStructuralInstance(a), forwardStructuralInstance(b)) || !forwardExpectedBootPower(b) || forwardExpectedBootPower(a) {
		t.Fatal("documented runtime fields or boot power not separated")
	}
	for _, k := range []string{"volatile.uuid", "volatile.uuid.generation", "volatile.idmap.current", "user.boxweave.create_operation", "boot.autostart"} {
		old := b.Config[k]
		b.Config[k] = "changed"
		if reflect.DeepEqual(forwardStructuralInstance(a), forwardStructuralInstance(b)) {
			t.Fatal("structural drift ignored", k)
		}
		b.Config[k] = old
	}
	b.Status, b.Config["boot.autostart"] = "Stopped", "false"
	if !forwardExpectedBootPower(b) {
		t.Fatal("explicit stopped boot policy refused")
	}
	delete(b.Config, "boot.autostart")
	if forwardExpectedBootPower(b) {
		t.Fatal("unknown boot policy accepted")
	}
}

func TestScopedGuardBootDoesNotDependOnControllerGate(t *testing.T) {
	failed := errors.New("failed")
	gateCalls, reports := 0, 0
	gate := func() error { gateCalls++; return failed }
	report := func(error) { reports++ }
	if err := scopedGuardBootSteps(func() error { return failed }, gate, report); err != failed || gateCalls != 0 || reports != 0 {
		t.Fatal("unverified network guard must still fail closed")
	}
	if err := scopedGuardBootSteps(func() error { return nil }, gate, report); err != nil || gateCalls != 1 || reports != 1 {
		t.Fatal("unrelated coordination failure blocked verified guard")
	}
}

func TestScopedDegradedBootRequiresAllProofsAndNoRetry(t *testing.T) {
	for _, failure := range []string{"eligible", "absent", "marker", "install", "verify", ""} {
		t.Run(failure, func(t *testing.T) {
			var calls []string
			step := func(name string) error {
				calls = append(calls, name)
				if name == failure {
					return errors.New("injected failure")
				}
				return nil
			}
			err := scopedGuardDegradedOnce(context.Background(), NativePeerGuardPlan{},
				func(context.Context) error { return step("eligible") },
				func(context.Context, NativePeerGuardPlan) error { return step("absent") },
				func() error { return step("marker") },
				func(context.Context, NativePeerGuardPlan) error { return step("install") },
				func(context.Context, NativePeerGuardPlan) error { return step("verify") })
			want := []string{"eligible", "absent", "marker", "install", "verify"}
			if failure != "" {
				for i, name := range want {
					if name == failure {
						want = want[:i+1]
						break
					}
				}
			}
			if (err == nil) != (failure == "") || !reflect.DeepEqual(calls, want) {
				t.Fatalf("unexpected boot effect sequence: %v, %v", calls, err)
			}
		})
	}
}
