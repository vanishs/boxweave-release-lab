package install

import "testing"

func TestPR211OfflineRepairRequiresExactInactiveService(t *testing.T) {
	p := "/etc/systemd/system/boxweave.service"
	valid := map[string]string{"LoadState": "loaded", "FragmentPath": p, "ActiveState": "inactive", "MainPID": "0", "ControlPID": "0", "Job": ""}
	if !offlineRepairServiceState(valid, p) {
		t.Fatal("inactive service refused")
	}
	for _, tc := range []struct{ key, value string }{{"MainPID", "24"}, {"ControlPID", "26"}, {"Job", "123"}, {"ActiveState", "activating"}, {"ActiveState", "active"}, {"FragmentPath", "/tmp/other.service"}, {"LoadState", "not-found"}} {
		x := map[string]string{}
		for k, v := range valid {
			x[k] = v
		}
		x[tc.key] = tc.value
		if offlineRepairServiceState(x, p) {
			t.Fatal("unproved stopped controller accepted", tc)
		}
	}
	delete(valid, "Job")
	if offlineRepairServiceState(valid, p) {
		t.Fatal("missing job observation accepted")
	}
}
