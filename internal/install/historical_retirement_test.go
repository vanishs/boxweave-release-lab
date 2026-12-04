package install

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/peerscope"
)

func TestHistoricalRetirementPreimageExactTransform(t *testing.T) {
	e := pr178FreshEvidence(t)
	r := nativePeerFreshJournalRecord{Schema: 1, Mode: nativePeerFreshMode, HostSHA256: strings.Repeat("c", 64), Project: e.Project, Bridge: e.Bridge, NativeSHA256: e.NativeSHA256, GuardSHA256: e.Guard.DigestSHA256, IPv4CIDR: e.IPv4CIDR, IPv6CIDR: e.IPv6CIDR, Status: "QUARANTINE_DISPATCH_UNKNOWN"}
	before := api.ProjectPut{Config: api.ConfigMap{"restricted": "true", "features.networks": "false", "restricted.networks.access": r.Bridge}}
	profile := api.ProfilePut{Devices: api.DevicesMap{"root": {"type": "disk", "path": "/", "pool": "default"}, "eth0": {"type": "nic", "name": "eth0", "network": r.Bridge}}}
	target := NativePrepareTarget{Project: r.Project, Pool: "default", Network: r.Bridge, ACL: peerscope.QuarantineACL}
	after := nativePrepareProfile(target, profile)
	after.Devices["eth0"]["security.acls.default.egress.action"] = "reject"
	nw := api.NetworkPut{Config: api.ConfigMap{"ipv4.address": r.IPv4CIDR, "ipv6.address": r.IPv6CIDR}}
	acl, err := nativePeerFreshQuarantinePolicy(r, &api.Network{Name: r.Bridge, Type: "bridge", Managed: true, Status: "Created", NetworkPut: nw})
	if err != nil {
		t.Fatal(err)
	}
	p := scopedRetirementPreimage{Schema: 1, Origin: r, BeforeProject: before, BeforeProfile: profile, AfterProject: nativePrepareProject(before), AfterProfile: after, Bridge: nw, Quarantine: acl}
	if !scopedRetirementPreimageValid(p, r) || !scopedHistoricalPreimageValid(p, r) {
		t.Fatal("current preimage refused")
	}
	delete(p.AfterProject.Config, "restricted.snapshots")
	delete(p.AfterProject.Config, "restricted.backups")
	if scopedRetirementPreimageValid(p, r) || !scopedHistoricalPreimageValid(p, r) {
		t.Fatal("historical record not independently distinguished")
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	current := nativePrepareProject(p.BeforeProject)
	if reflect.DeepEqual(current, p.AfterProject) || maintenanceConfig(current, p.BeforeProject, current) != "AFTER" {
		t.Fatal("incorrect current installed configuration")
	}
	for _, edit := range []func(*scopedRetirementPreimage){
		func(v *scopedRetirementPreimage) { v.AfterProject.Config["restricted.snapshots"] = "allow" },
		func(v *scopedRetirementPreimage) { v.AfterProject.Config["restricted.devices.gpu"] = "allow" },
		func(v *scopedRetirementPreimage) { v.AfterProfile.Devices["root"]["pool"] = "foreign" },
		func(v *scopedRetirementPreimage) { v.Origin.HostSHA256 = strings.Repeat("e", 64) },
	} {
		var bad scopedRetirementPreimage
		if json.Unmarshal(raw, &bad) != nil {
			t.Fatal("fixture")
		}
		edit(&bad)
		if scopedHistoricalPreimageValid(bad, r) {
			t.Fatal("foreign or partial history accepted")
		}
	}
	again, _ := json.Marshal(p)
	if string(again) != string(raw) {
		t.Fatal("original preimage mutated")
	}
}
