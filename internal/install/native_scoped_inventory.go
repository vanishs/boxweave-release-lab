package install

import (
	"errors"
	"net/netip"
	"slices"
	"strings"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

// A reserved BoxWeave ACL name is never treated as unrelated, even when
// detached. Other ACLs remain operator-owned and are not mutation targets.
func scopedReservedACLNames(names []string) ([]string, error) {
	seen := map[string]bool{}
	var reserved []string
	for _, name := range names {
		if name == "" || seen[name] {
			return nil, errors.New("ambiguous native ACL inventory")
		}
		seen[name] = true
		if strings.HasPrefix(name, "bw-") {
			reserved = append(reserved, name)
		}
	}
	return reserved, nil
}

// Select the exact target Project from the privileged global observation.
// Foreign resources are not owned; a foreign bridge attachment, duplicate
// owned UUID, or protected-prefix static NIC address is a real conflict.
// The caller must separately verify exact bridge UsedBy, ACLs, routes,
// kernel ports, leases, native UUID lineage and effective security policy.
func scopedInstancesFromInventory(all []api.Instance, project string, nw *api.Network) ([]api.Instance, error) {
	if !strings.HasPrefix(project, "user-") || nw == nil ||
		nw.Name != "incusbr-"+strings.TrimPrefix(project, "user-") {
		return nil, errors.New("unverified dedicated Project and bridge")
	}
	v4, e4 := netip.ParsePrefix(nw.Config["ipv4.address"])
	v6, e6 := netip.ParsePrefix(nw.Config["ipv6.address"])
	if e4 != nil || e6 != nil || !v4.Addr().Is4() || !v6.Addr().Is6() || v6.Addr().Is4In6() {
		return nil, errors.New("unverified scoped bridge prefixes")
	}
	seen := map[[2]string]bool{}
	ownedIDs := map[string]bool{}
	var owned []api.Instance
	for _, inst := range all {
		key := [2]string{inst.Project, inst.Name}
		if inst.Project == "" || inst.Name == "" || seen[key] {
			return nil, errors.New("ambiguous global native instance identity")
		}
		seen[key] = true
		if inst.Project != project {
			continue
		}
		uuid := inst.Config["volatile.uuid"]
		if uuid == "" || ownedIDs[uuid] {
			return nil, errors.New("missing or duplicated owned native UUID")
		}
		ownedIDs[uuid] = true
		owned = append(owned, inst)
	}
	for _, inst := range all {
		if inst.Project == project {
			continue
		}
		if ownedIDs[inst.Config["volatile.uuid"]] {
			return nil, errors.New("owned native UUID visible in foreign Project")
		}
		if inst.ExpandedDevices == nil {
			return nil, errors.New("foreign expanded device inventory unavailable")
		}
		for _, dev := range inst.ExpandedDevices {
			if dev["type"] != "nic" {
				continue
			}
			if dev["network"] == nw.Name || dev["parent"] == nw.Name {
				return nil, errors.New("foreign NIC references owned bridge")
			}
			for _, raw := range []string{dev["ipv4.address"], dev["ipv6.address"]} {
				if raw == "" || raw == "none" || raw == "auto" {
					continue
				}
				addr, err := netip.ParseAddr(raw)
				if err != nil || addr.Is4In6() {
					return nil, errors.New("unverified foreign static NIC address")
				}
				if v4.Contains(addr) || v6.Contains(addr) {
					return nil, errors.New("foreign NIC address overlaps owned bridge")
				}
			}
		}
	}
	return owned, nil
}

// Cross-check the all-Projects result with a second explicitly scoped native
// query. An incomplete or inconsistent observation never authorizes effects.
func nativeScopedInstances(c incus.InstanceServer, project string, nw *api.Network) ([]api.Instance, []api.Instance, error) {
	if c == nil {
		return nil, nil, errors.New("native instance inventory unavailable")
	}
	all, err := c.GetInstancesAllProjects(api.InstanceTypeAny)
	if err != nil {
		return nil, nil, err
	}
	owned, err := scopedInstancesFromInventory(all, project, nw)
	if err != nil {
		return nil, nil, err
	}
	names, err := c.UseProject(project).GetInstanceNames(api.InstanceTypeAny)
	if err != nil {
		return nil, nil, err
	}
	got := make([]string, 0, len(owned))
	for _, i := range owned {
		got = append(got, i.Name)
	}
	slices.Sort(got)
	slices.Sort(names)
	if !slices.Equal(got, names) {
		return nil, nil, errors.New("scoped and global native instance inventories differ")
	}
	return owned, all, nil
}
