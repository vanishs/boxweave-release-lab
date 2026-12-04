package native

import (
	"context"
	"errors"
	"testing"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

func TestP1GuestFileSessionState(t *testing.T) {
	newInstance := func() *api.Instance {
		return &api.Instance{
			Status: "Stopped", StatusCode: api.Stopped, Type: "container",
			ExpandedDevices: api.DevicesMap{
				"root": {"type": "disk", "path": "/", "pool": "default"},
				"eth0": {"type": "nic", "network": "lab"},
			},
			ExpandedConfig: api.ConfigMap{},
		}
	}
	initial, err := selectGuestFileSessionState(newInstance(), true)
	if err != nil || initial.power != "Stopped" || initial.pool != "default" {
		t.Fatalf("candidate state: %+v %v", initial, err)
	}
	if _, err := selectGuestFileSessionState(newInstance(), false); !errors.Is(err, ErrNativeUnsupported) {
		t.Fatalf("uncertified selector must refuse stopped: %v", err)
	}
	for _, tc := range []struct {
		version, driver, status, pool string
		supported                     bool
	}{
		{"7.7", "dir", "Created", "default", true},
		{"7.5", "dir", "Created", "default", true},
		{"7.6", "dir", "Created", "default", true},
		{"7.7.1", "dir", "Created", "default", true},
		{"7.7", "btrfs", "Created", "default", true},
		{"7.8", "zfs", "Created", "default", true},
		{"7.4", "dir", "Created", "default", false},
		{"", "dir", "Created", "default", false},
		{"7.7", "", "Created", "default", false},
		{"7.7", "dir", "Pending", "default", false},
		{"7.7", "dir", "Created", "other", false},
	} {
		server := &api.Server{}
		server.Environment.ServerVersion = tc.version
		sdk := &p1StoppedScopeFixture{server: server, pool: &api.StoragePool{Name: tc.pool, Driver: tc.driver, Status: tc.status}}
		got, err := observeGuestFileSessionState(context.Background(), sdk, newInstance())
		if tc.supported {
			expected := initial
			expected.version, expected.driver = tc.version, tc.driver
			if err != nil || !got.matches(expected) {
				t.Fatalf("eligible observation: %+v %v", got, err)
			}
			changed := got
			changed.driver = "changed"
			if got.matches(changed) {
				t.Fatal("storage driver changed during session")
			}
			changed = got
			changed.version = "changed"
			if got.matches(changed) {
				t.Fatal("server version changed during session")
			}
		} else if !errors.Is(err, ErrNativeUnsupported) {
			t.Fatalf("unverified scope admitted: %+v %v", tc, err)
		}
		if sdk.poolQueries != 1 {
			t.Fatal("native pool observation omitted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := observeGuestFileSessionState(ctx, nil, newInstance()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preflight: %v", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*api.Instance)
	}{
		{"wrong-code", func(i *api.Instance) { i.StatusCode = api.Starting }},
		{"starting", func(i *api.Instance) { i.Status = "Starting" }},
		{"stopping", func(i *api.Instance) { i.Status = "Stopping" }},
		{"frozen", func(i *api.Instance) { i.Status = "Frozen" }},
		{"saved-state", func(i *api.Instance) { i.Stateful = true }},
		{"ephemeral", func(i *api.Instance) { i.Ephemeral = true }},
		{"vm", func(i *api.Instance) { i.Type = "virtual-machine" }},
		{"extra-mount", func(i *api.Instance) {
			i.ExpandedDevices["data"] = map[string]string{"type": "disk", "path": "/data", "pool": "default"}
		}},
		{"custom-config", func(i *api.Instance) { i.ExpandedConfig["raw.lxc"] = "fixture" }},
		{"privileged", func(i *api.Instance) { i.ExpandedConfig["security.privileged"] = "true" }},
		{"missing-pool", func(i *api.Instance) { delete(i.ExpandedDevices["root"], "pool") }},
		{"missing-root", func(i *api.Instance) { delete(i.ExpandedDevices, "root") }},
		{"extra-device", func(i *api.Instance) { i.ExpandedDevices["extra"] = map[string]string{"type": "unix-char"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := newInstance()
			tc.mutate(i)
			if _, err := selectGuestFileSessionState(i, true); !errors.Is(err, ErrNativeUnsupported) {
				t.Fatalf("unsupported fixture admitted: %v", err)
			}
		})
	}
	for _, state := range []string{"Running", "Ready"} {
		i := newInstance()
		i.Status = state
		s, err := selectGuestFileSessionState(i, false)
		if err != nil || s.power != "Running" || initial.matches(s) {
			t.Fatalf("running normalization or state transition: %+v %v", s, err)
		}
	}
	next := initial
	next.start = time.Unix(100, 0)
	if initial.matches(next) {
		t.Fatal("new start epoch accepted")
	}
	next = initial
	next.pool = "other"
	if initial.matches(next) || !initial.matches(initial) {
		t.Fatal("pool identity mismatch")
	}
}

func TestP1StoppedGuestFilePoolEvidence(t *testing.T) {
	p := &api.StoragePool{Name: "default", Driver: "dir", Status: "Created"}
	if !stoppedGuestFilePoolSupported("7.7", "default", p) {
		t.Fatal("tested scope not recognized")
	}
	for _, version := range []string{"", "7.4", "invalid"} {
		if stoppedGuestFilePoolSupported(version, "default", p) {
			t.Fatalf("unverified version %s", version)
		}
	}
	if stoppedGuestFilePoolSupported("7.7", "other", p) || stoppedGuestFilePoolSupported("7.7", "default", nil) {
		t.Fatal("pool identity not checked")
	}
	for _, version := range []string{"7.5", "7.6", "7.7.1", "7.8"} {
		for _, driver := range []string{"dir", "btrfs", "zfs", "lvm", "ceph"} {
			p.Driver = driver
			if !stoppedGuestFilePoolSupported(version, "default", p) {
				t.Fatalf("ready pool should reach native SFTP: %s/%s", version, driver)
			}
		}
	}
	p.Driver = ""
	if stoppedGuestFilePoolSupported("7.7", "default", p) {
		t.Fatal("missing storage identity accepted")
	}
	p.Driver, p.Status = "dir", "Pending"
	if stoppedGuestFilePoolSupported("7.7", "default", p) {
		t.Fatal("unready storage accepted")
	}
}

// Embed the official interface so unexpected native calls fail the test.
type p1StoppedScopeFixture struct {
	incus.InstanceServer
	server      *api.Server
	pool        *api.StoragePool
	poolQueries int
}

func (s *p1StoppedScopeFixture) GetServer() (*api.Server, string, error) { return s.server, "", nil }
func (s *p1StoppedScopeFixture) GetStoragePool(name string) (*api.StoragePool, string, error) {
	s.poolQueries++
	if name != "default" {
		return nil, "", ErrUnverified
	}
	return s.pool, "", nil
}
