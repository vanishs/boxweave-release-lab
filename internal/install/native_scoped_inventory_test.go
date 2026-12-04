package install

import (
	"slices"
	"testing"

	"github.com/lxc/incus/v7/shared/api"
)

func TestScopedInstanceInventoryForeignIsolation(t *testing.T) {
	nw := &api.Network{Name: "incusbr-1002", NetworkPut: api.NetworkPut{Config: api.ConfigMap{
		"ipv4.address": "10.25.2.1/24", "ipv6.address": "fd42:25:2::1/64",
	}}}
	makeInstance := func(project, name, uuid, net, parent, addr string) api.Instance {
		i := api.Instance{}
		i.Project, i.Name = project, name
		i.Config = api.ConfigMap{"volatile.uuid": uuid}
		i.ExpandedDevices = api.DevicesMap{"eth0": {"type": "nic", "network": net, "parent": parent, "ipv4.address": addr}}
		return i
	}
	owned := makeInstance("user-1002", "same", "owned", nw.Name, "", "10.25.2.3")
	foreign := makeInstance("default", "same", "foreign", "incusbr0", "", "10.25.3.3")
	got, err := scopedInstancesFromInventory([]api.Instance{foreign, owned}, "user-1002", nw)
	if err != nil || len(got) != 1 || got[0].Project != "user-1002" {
		t.Fatal(got, err)
	}
	if got, err = scopedInstancesFromInventory([]api.Instance{foreign}, "user-1002", nw); err != nil || len(got) != 0 {
		t.Fatal("foreign workload is not owned", got, err)
	}
	for _, bad := range []api.Instance{
		makeInstance("default", "foreign", "other", nw.Name, "", ""),
		makeInstance("default", "foreign", "other", "", nw.Name, ""),
		makeInstance("default", "foreign", "other", "incusbr0", "", "10.25.2.9"),
		makeInstance("default", "foreign", "owned", "incusbr0", "", ""),
		makeInstance("", "foreign", "other", "incusbr0", "", ""),
		owned,
	} {
		if _, err = scopedInstancesFromInventory([]api.Instance{owned, bad}, "user-1002", nw); err == nil {
			t.Fatal("accepted conflicting or ambiguous inventory", bad)
		}
	}
}

func TestScopedReservedACLNames(t *testing.T) {
	got, err := scopedReservedACLNames([]string{"unrelated", "bw-peer-quarantine", "operator", "bw-other"})
	if err != nil || !slices.Equal(got, []string{"bw-peer-quarantine", "bw-other"}) {
		t.Fatal(got, err)
	}
	for _, names := range [][]string{{""}, {"operator", "operator"}, {"bw-other", "bw-other"}} {
		if _, err = scopedReservedACLNames(names); err == nil {
			t.Fatal("ambiguous ACL inventory accepted", names)
		}
	}
}
