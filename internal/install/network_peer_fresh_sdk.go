package install

import (
	"context"
	"errors"
	"github.com/vanishs/boxweave/internal/native"
	"os"
	"os/user"
	"reflect"
	"slices"
	"strings"

	incus "github.com/lxc/incus/v7/client"
)

func nativePeerFreshSDKSnapshot(ctx context.Context, root incus.InstanceServer, project, bridge string) (nativePeerFreshEvidence, error) {
	var zero nativePeerFreshEvidence
	if root == nil || !strings.HasPrefix(project, "user-") || bridge != "incusbr-"+strings.TrimPrefix(project, "user-") {
		return zero, errors.New("exact dedicated native project/bridge required")
	}
	root = root.UseProject("default")
	server, _, err := root.GetServer()
	if err != nil || server == nil || !native.CompatibleIncusVersion(server.Environment.ServerVersion) {
		return zero, errors.New("unsupported or unverified Incus daemon version")
	}
	for _, extension := range []string{"projects", "projects_restrictions", "container_exec_recording", "network_acl"} {
		if !slices.Contains(server.APIExtensions, extension) {
			return zero, errors.New("required Incus API extension unavailable: " + extension)
		}
	}
	// Fresh controller admission is distinct from new-daemon bridge resizing.
	// Verify an exclusive target bridge and reject actual conflicting resources.
	scope, err := inspectScopedIPv4(ctx, root, project, bridge, false)
	if err != nil {
		return zero, err
	}
	if !freshIPv4Disjoint(scope.Prefix, scope.Blocked) {
		return zero, errors.New("fresh bridge overlaps another native network or host route")
	}
	names, err := root.GetNetworkACLNames()
	if err != nil {
		return zero, err
	}
	names, err = scopedReservedACLNames(names)
	if err != nil {
		return zero, err
	}
	slices.Sort(names)
	if err = nativePeerFreshACLInventory(names); err != nil {
		return zero, err
	}
	if err = nativePeerBridgeKernelNoLivePorts(ctx, bridge); err != nil {
		return zero, err
	}
	nw, tag, err := root.GetNetwork(bridge)
	if err != nil || nw == nil || tag != scope.ETag || !reflect.DeepEqual(nw.Writable(), scope.Before) {
		return zero, errors.New("fresh native bridge changed during admission")
	}
	pr, ptag, err := root.GetProject(project)
	if err != nil || pr == nil || ptag == "" || pr.Config["restricted"] != "true" ||
		pr.Config["features.networks"] != "false" || pr.Config["restricted.networks.access"] != bridge {
		return zero, errors.New("fresh native project evidence unavailable")
	}
	pf, ftag, err := root.UseProject(project).GetProfile("default")
	if err != nil || pf == nil || ftag == "" || len(pf.UsedBy) != 0 ||
		pf.Devices["eth0"]["network"] != bridge || nativePrepareProfileEligible(pf.Devices, NativePrepareTarget{Network: bridge}) != nil {
		return zero, errors.New("fresh default profile evidence unavailable or modified")
	}
	poolName := pf.Devices["root"]["pool"]
	if !safePrereqName.MatchString(poolName) || pf.Devices["root"]["type"] != "disk" || pf.Devices["root"]["path"] != "/" {
		return zero, errors.New("owned default profile root storage pool not configured")
	}
	pool, poolTag, err := root.GetStoragePool(poolName)
	if err != nil || !native.StoragePoolReady(pool) || pool.Name != poolName || pool.Driver == "" || poolTag == "" {
		return zero, errors.New("selected native storage pool unavailable or unverified")
	}
	v6Digest, err := nativePeerFreshIPv6Snapshot(ctx, root, bridge, nw.Config["ipv6.address"])
	if err != nil {
		return zero, err
	}
	// Label only, no shared ACL is created or adopted.
	guard, err := nativePeerFreshInitialGuard(NativePrepareTarget{Project: project, Network: bridge, ACL: "bw-fresh-initial-guard"}, nw)
	if err != nil {
		return zero, err
	}
	return nativePeerFreshEvidence{Project: project, Bridge: bridge, Guard: guard, IPv4CIDR: nw.Config["ipv4.address"], IPv6CIDR: nw.Config["ipv6.address"],
		IncusVersion: server.Environment.ServerVersion, StoragePool: pool.Name, StorageDriver: pool.Driver,
		NativeSHA256: nativePrepareStateDigest(nativePeerFreshMode, scope.Before, scope.ETag, scope.Blocked, pr, ptag, pf, ftag, names, v6Digest,
			server.Environment.ServerVersion, pool.Writable(), pool.Name, pool.Driver, pool.Status, poolTag)}, nil
}

// No installed caller: full IPv6/global nft provenance, guarded setup
// locking, durable mode metadata and boot ordering still required.
func nativePeerFreshCollectReadOnly(ctx context.Context, upgrade bool) (nativePeerFreshEvidence, error) {
	var zero nativePeerFreshEvidence
	if upgrade {
		return zero, errors.New("scoped Peer v2 requires fresh installation; existing upgrade unsupported")
	}
	if os.Geteuid() != 0 || ctx == nil {
		return zero, errors.New("fresh scoped admission requires local root")
	}
	return nativePeerFreshAdmission(ctx, false, os.Lstat, nativePeerFreshRootSnapshot)
}

func nativePeerFreshRootSnapshot(ctx context.Context) (nativePeerFreshEvidence, error) {
	var zero nativePeerFreshEvidence
	if err := nativeServiceActorReady(); err != nil {
		return zero, err
	}
	u, err := user.Lookup("boxweave")
	if err != nil || u.Uid == "0" {
		return zero, errors.New("dedicated service identity missing")
	}
	root, err := prepareClient(ctx)
	if err != nil {
		return zero, err
	}
	pf, _, err := root.UseProject("user-" + u.Uid).GetProfile("default")
	group, gerr := user.LookupGroup("incus")
	if err != nil || pf == nil || gerr != nil || !native.SafePerUserProfileConfig(pf.Config, u.Uid, group.Gid) {
		return zero, errors.New("unsafe fresh restricted profile identity")
	}
	return nativePeerFreshSDKSnapshot(ctx, root, "user-"+u.Uid, "incusbr-"+u.Uid)
}
