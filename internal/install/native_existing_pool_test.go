package install

import "testing"

func TestNativeConfiguredRootPool(t *testing.T) {
	devices := map[string]map[string]string{
		"eth0": {"type": "nic", "network": "incusbr0"},
		"root": {"type": "disk", "path": "/", "pool": "existing-zfs"},
	}
	pool, err := nativeConfiguredRootPool(devices)
	if err != nil || pool != "existing-zfs" {
		t.Fatal(pool, err)
	}
	for _, bad := range []map[string]map[string]string{
		{},
		{"root": {"type": "disk", "path": "/", "source": "/host"}},
		{"root": {"type": "disk", "path": "/", "pool": "unsafe/name"}},
		{"root": {"type": "disk", "path": "/", "pool": "one"}, "duplicate": {"type": "disk", "path": "/", "pool": "two"}},
	} {
		if _, err := nativeConfiguredRootPool(bad); err == nil {
			t.Fatal("accepted ambiguous or unsafe root disk", bad)
		}
	}
}
