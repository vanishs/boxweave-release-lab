package install

import "testing"

func TestControllerProtectionProspectiveOrderAndEffect(t *testing.T) {
	base := []byte("[Service]\nNoNewPrivileges=true\nExecStart=/usr/local/bin/boxweave\n")
	files := []string{"/run/systemd/system/service.d/zzz-lxc-service.conf"}
	original := [][]byte{[]byte("[Service]\nNoNewPrivileges=no\n")}
	actual := map[string]string{"NoNewPrivileges": "no"}
	overlays, effective, err := prospectiveControllerProtection(files, original, actual)
	if err != nil || actual["NoNewPrivileges"] != "no" || len(original) != 1 {
		t.Fatal(err, actual, original)
	}
	if _, err = forwardOverlayEffect(base, overlays, effective); err != nil {
		t.Fatal(err)
	}
	if _, err = forwardOverlayEffect(base, overlays, actual); err == nil {
		t.Fatal("unrestored actual state accepted")
	}
	if _, _, err = prospectiveControllerProtection([]string{"/etc/systemd/system/boxweave.service.d/zzzzz-local.conf"}, original, actual); err == nil {
		t.Fatal("later local policy silently overridden")
	}
	for _, raw := range []string{"[Service]\nNoNewPrivileges=no\nExecStart=/bin/true\n", "[Service]\nNoNewPrivileges=no\nPrivateNetwork=yes\n", "[Service]\nNoNewPrivileges=no\nLoadCredential=x:/file\n"} {
		o, e, err := prospectiveControllerProtection(files, [][]byte{[]byte(raw)}, actual)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = forwardOverlayEffect(base, o, e); err == nil {
			t.Fatal("unrelated changed policy accepted", raw)
		}
	}
}

func TestControllerProtectionActualProcessFlag(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"Name:\tprobe\nNoNewPrivs:\t1\nSeccomp:\t2\n", true},
		{"NoNewPrivs:\t0\n", false},
		{"NoNewPrivs:\t1\nNoNewPrivs:\t1\n", false},
		{"Seccomp:\t2\n", false},
	} {
		if (verifyNoNewPrivileges([]byte(tc.raw)) == nil) != tc.want {
			t.Fatal(tc)
		}
	}
}
