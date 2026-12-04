package install

import (
	"github.com/lxc/incus/v7/shared/api"
	"testing"
)

func TestStageQuarantineNext(t *testing.T) {
	beforeP := api.ProjectPut{Config: api.ConfigMap{"restricted": "true"}}
	afterP := nativePrepareProject(beforeP)
	beforeF := api.ProfilePut{Devices: api.DevicesMap{"eth0": {"type": "nic", "network": "incusbr-1001"}}}
	afterF := nativePrepareProfile(NativePrepareTarget{Network: "incusbr-1001", Pool: "default", ACL: "bw-peer-quarantine"}, beforeF)
	pre := scopedRetirementPreimage{BeforeProject: beforeP, AfterProject: afterP, BeforeProfile: beforeF, AfterProfile: afterF}
	driftP := api.ProjectPut{Config: api.ConfigMap{"restricted": "false"}}
	driftF := api.ProfilePut{Devices: api.DevicesMap{"eth0": {"type": "nic", "network": "foreign"}}}
	for _, tc := range []struct {
		name string
		p    api.ProjectPut
		f    api.ProfilePut
		acl  bool
		want string
	}{
		{"before", beforeP, beforeF, false, "native_quarantine_acl"},
		{"acl", beforeP, beforeF, true, "native_project"},
		{"project", afterP, beforeF, true, "native_profile"},
		{"profile", afterP, afterF, true, "quarantine_receipt"},
		{"project_without_acl", afterP, beforeF, false, ""},
		{"profile_without_project", beforeP, afterF, true, ""},
		{"profile_without_acl", afterP, afterF, false, ""},
		{"project_drift", driftP, beforeF, true, ""},
		{"profile_drift", afterP, driftF, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := stageQuarantineNext(pre, tc.p, tc.f, tc.acl)
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Fatalf("got %q %v want %q", got, err, tc.want)
			}
		})
	}
	pre.BeforeProject = afterP
	if got, err := stageQuarantineNext(pre, afterP, beforeF, true); err != nil || got != "native_profile" {
		t.Fatalf("no-op project: %q %v", got, err)
	}
}
