package install

import (
	"strings"
	"testing"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/state"
)

func forwardTestIdentity(v, hash string) ForwardUpgradeIdentity {
	return ForwardUpgradeIdentity{Build: BuildIdentity{Version: v, Commit: strings.Repeat("a", 40),
		ForwardBaseline: ForwardBaseline, StateSchema: ForwardStateSchema}, SHA256: strings.Repeat(hash, 64)}
}

func TestForwardUpgradeTransition(t *testing.T) {
	for _, c := range []struct{ old, next, result string }{
		{"1.0.0-rc.9", "1.0.0-rc.10", "FORWARD"},
		{"1.0.0-rc.10", "1.0.0", "FORWARD"},
		{"1.0.0", "1.0.1", "FORWARD"},
		{"1.0.0", "1.0.0-rc.10", "UPGRADE_DOWNGRADE_UNSUPPORTED"},
		{"1.0.0-rc.10", "1.0.0-rc.9", "UPGRADE_DOWNGRADE_UNSUPPORTED"},
		{"1.0.0+one", "1.0.0+two", "UPGRADE_EQUAL_VERSION_DIFFERENT_BUILD"},
		{"1.0.0", "1.0.0", "UPGRADE_EQUAL_VERSION_DIFFERENT_BUILD"},
		{"01.0.0", "1.0.1", "UPGRADE_INVALID_SOURCE_VERSION"},
		{"1.0.0", "latest", "UPGRADE_INVALID_TARGET_VERSION"},
	} {
		t.Run(c.old+"_"+c.next, func(t *testing.T) {
			got, err := forwardUpgradeTransition(forwardTestIdentity(c.old, "a"), forwardTestIdentity(c.next, "b"))
			if err != nil {
				got = err.Error()
			}
			if got != c.result {
				t.Fatal(got, c.result)
			}
		})
	}
	a := forwardTestIdentity("1.0.0", "a")
	if got, err := forwardUpgradeTransition(a, a); err != nil || got != "EXACT_NOOP" {
		t.Fatal(got, err)
	}
	b := forwardTestIdentity("1.0.1", "b")
	for _, mutate := range []func(*ForwardUpgradeIdentity){
		func(v *ForwardUpgradeIdentity) { v.Build.ForwardBaseline = "" },
		func(v *ForwardUpgradeIdentity) { v.Build.StateSchema = 7 },
		func(v *ForwardUpgradeIdentity) { v.Build.Commit = "unverified" },
		func(v *ForwardUpgradeIdentity) { v.SHA256 = "wrong" },
	} {
		x := b
		mutate(&x)
		if _, err := forwardUpgradeTransition(a, x); err == nil || !strings.Contains(err.Error(), "UPGRADE_UNSUPPORTED_BASELINE") {
			t.Fatal(x, err)
		}
	}
}

func TestForwardReviewDigestBindsExactIdentity(t *testing.T) {
	r := ForwardUpgradeReview{Schema: 1, Baseline: ForwardBaseline, Project: "user-1002",
		HostSHA256: strings.Repeat("a", 64), Source: forwardTestIdentity("1.0.0", "a"),
		Target: forwardTestIdentity("1.0.1", "b"), UnitSHA256: strings.Repeat("c", 64),
		ManifestSHA: strings.Repeat("d", 64), Transition: "FORWARD"}
	before := forwardReviewDigest(r)
	r.Pending, r.OwnedBoxes = 1, 2
	r.Blockers = []string{"busy"}
	if forwardReviewDigest(r) != before {
		t.Fatal("dynamic evidence must be independently rechecked")
	}
	for _, mutate := range []func(*ForwardUpgradeReview){
		func(v *ForwardUpgradeReview) { v.Project = "user-1003" },
		func(v *ForwardUpgradeReview) { v.HostSHA256 = "other" },
		func(v *ForwardUpgradeReview) { v.ManifestSHA = "other" },
		func(v *ForwardUpgradeReview) { v.Target.SHA256 = "other" },
		func(v *ForwardUpgradeReview) { v.UnitSHA256 = "other" },
	} {
		x := r
		mutate(&x)
		if forwardReviewDigest(x) == before {
			t.Fatal("review failed to bind immutable identity")
		}
	}
}

func TestForwardNativeOperationInventory(t *testing.T) {
	final := api.Operation{StatusCode: api.Success}
	running := api.Operation{StatusCode: api.Running, Metadata: map[string]any{"secret": "private-value"}}
	if err := forwardOperationInventoryError([]api.Operation{final}); err != nil {
		t.Fatal(err)
	}
	if err := forwardOperationInventoryError([]api.Operation{final, running}); err == nil ||
		!strings.Contains(err.Error(), "UPGRADE_NATIVE_OPERATIONS_ACTIVE: count=1") ||
		strings.Contains(err.Error(), "private-value") {
		t.Fatal(err)
	}
	if err := forwardOperationInventoryError(make([]api.Operation, 8193)); err == nil ||
		err.Error() != "UPGRADE_NATIVE_OPERATION_INVENTORY_UNVERIFIED" {
		t.Fatal(err)
	}
}

func TestForwardNativeObservationReasons(t *testing.T) {
	n := MaintenanceNative{
		Evidence: me("OBSERVED", ""), forwardStructureSHA256: strings.Repeat("a", 64),
		OwnedMatched: []string{"owned"}, ProjectConfig: "AFTER", ProfileConfig: "AFTER",
		BridgeConfig: "RECORDED_PREIMAGE_MATCH", BridgeConsumers: "OWNED_REFERENCES_ONLY",
		BaseACLConfig: "RECORDED_PREIMAGE_MATCH", BoxACLReferences: "OBSERVED", ForwardReferences: "OBSERVED",
	}
	if err := forwardNativeObservationError(n, 1); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mutate func(*MaintenanceNative)
		code   string
	}{
		{func(v *MaintenanceNative) { v.ActiveOperations = 1 }, "UPGRADE_NATIVE_OPERATIONS_ACTIVE: count=1"},
		{func(v *MaintenanceNative) { v.Evidence.State = "UNVERIFIED" }, "UPGRADE_NATIVE_WITNESS_UNVERIFIED"},
		{func(v *MaintenanceNative) { v.Unowned = 1 }, "UPGRADE_NATIVE_OWNERSHIP_UNVERIFIED"},
		{func(v *MaintenanceNative) { v.BridgeConfig = "DRIFT" }, "UPGRADE_NATIVE_TOPOLOGY_UNVERIFIED"},
		{func(v *MaintenanceNative) { v.ForwardReferences = "UNVERIFIED" }, "UPGRADE_NATIVE_REFERENCES_UNVERIFIED"},
	} {
		v := n
		tc.mutate(&v)
		if err := forwardNativeObservationError(v, 1); err == nil || !strings.HasPrefix(err.Error(), tc.code) {
			t.Fatalf("want %s, got %v", tc.code, err)
		}
	}
}

func TestForwardRetainedCreateReview(t *testing.T) {
	id := strings.Repeat("a", 32)
	o := state.MaintenanceOriginal{ID: id, Action: "box_create", State: "UNKNOWN", NativeReceipt: true, Claims: 5, ClaimProtection: "RETAINED"}
	l := state.MaintenanceLedger{Originals: []state.MaintenanceOriginal{o}}
	if !forwardRetainableCreate(l, id) || forwardRetainableCreate(l, "") || forwardRetainableCreate(l, strings.Repeat("b", 32)) {
		t.Fatal("exact retained original not enforced")
	}
	for _, mutate := range []func(*state.MaintenanceOriginal){
		func(v *state.MaintenanceOriginal) { v.State = "RUNNING" },
		func(v *state.MaintenanceOriginal) { v.Action = "box_delete" },
		func(v *state.MaintenanceOriginal) { v.NativeReceipt = false },
		func(v *state.MaintenanceOriginal) { v.Claims = 0 },
		func(v *state.MaintenanceOriginal) { v.ClaimProtection = "RELEASED" },
	} {
		v := o
		mutate(&v)
		if forwardRetainableCreate(state.MaintenanceLedger{Originals: []state.MaintenanceOriginal{v}}, id) {
			t.Fatal("unproved original accepted", v)
		}
	}
	l.Originals = append(l.Originals, o)
	if forwardRetainableCreate(l, id) {
		t.Fatal("multiple unsettled originals accepted")
	}
	r := ForwardUpgradeReview{RetainedCreateID: id, RetainedCreateSHA: strings.Repeat("c", 64)}
	before := forwardReviewDigest(r)
	r.RetainedCreateSHA = strings.Repeat("d", 64)
	if forwardReviewDigest(r) == before {
		t.Fatal("review did not bind retained proof")
	}
}

func TestForwardRecordedProjectCapabilityEvolution(t *testing.T) {
	for _, before := range []api.ProjectPut{
		{Config: api.ConfigMap{"restricted": "true", "features.networks": "false", "restricted.networks.access": "incusbr0"}},
		{Config: api.ConfigMap{"restricted": "true", "restricted.snapshots": "block", "restricted.backups": "block"}},
	} {
		current := nativePrepareProject(before)
		if !forwardRecordedProjectValid(before, current) {
			t.Fatal("current preparation refused")
		}
		old := nativePrepareProject(before)
		for _, key := range []string{"restricted.snapshots", "restricted.backups"} {
			if v, ok := before.Config[key]; ok {
				old.Config[key] = v
			} else {
				delete(old.Config, key)
			}
		}
		if !forwardRecordedProjectValid(before, old) {
			t.Fatal("exact historical preparation refused")
		}
		old.Config["restricted.snapshots"] = "allow"
		if forwardRecordedProjectValid(before, old) {
			t.Fatal("partial capability history accepted")
		}
		old.Config["restricted.backups"] = "allow"
		old.Config["restricted.devices.gpu"] = "allow"
		if forwardRecordedProjectValid(before, old) {
			t.Fatal("unrelated capability drift accepted")
		}
		if before.Config["restricted.snapshots"] == "allow" {
			t.Fatal("historical preimage mutated")
		}
	}
}
