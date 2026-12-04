package install

import (
	"github.com/lxc/incus/v7/shared/api"
	"testing"
)

func TestHistoricalPreparationPolicyExactOnly(t *testing.T) {
	before := api.ProjectPut{Config: api.ConfigMap{"restricted": "true", "features.networks": "false", "restricted.networks.access": "incusbr-1001"}}
	current := nativePrepareProject(before)
	old := nativePrepareProject(before)
	delete(old.Config, "restricted.snapshots")
	delete(old.Config, "restricted.backups")
	p := scopedRetirementPreimage{BeforeProject: before, AfterProject: old}
	if !historicalPreparationPolicy(p, old) || !historicalPreparationPolicy(p, current) {
		t.Fatal("exact historical prefix/current poststate refused")
	}
	drift := nativePrepareProject(before)
	drift.Config["restricted.devices.gpu"] = "allow"
	if historicalPreparationPolicy(p, drift) {
		t.Fatal("unrelated drift accepted")
	}
	partial := nativePrepareProject(before)
	delete(partial.Config, "restricted.snapshots")
	if historicalPreparationPolicy(p, partial) {
		t.Fatal("partial unsupported historical transform accepted")
	}
	p.AfterProject = current
	if historicalPreparationPolicy(p, current) {
		t.Fatal("nonhistorical record treated as migration")
	}
}
