//go:build ignore

// P3 R0.2 native-only volume research on the dedicated disposable CI VM.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/peerscope"
)

const markerPath = "/mnt/pr204-data/marker"

func require(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func settle(ctx context.Context, c incus.InstanceServer, op incus.Operation, err error, label string) api.Operation {
	must(err)
	require(op != nil, "missing original operation")
	id := op.Get().ID
	require(id != "", "missing native receipt")
	fmt.Printf("PR204_P3_NATIVE_ORIGINAL %s %s\n", label, id)
	for ctx.Err() == nil {
		final, _, err := c.GetOperation(id)
		must(err)
		require(final.ID == id, "native operation identity drift")
		if final.StatusCode.IsFinal() {
			require(final.StatusCode == api.Success, fmt.Sprintf("%s native failure: %s", label, final.Err))
			return *final
		}
		time.Sleep(400 * time.Millisecond)
	}
	panic("original operation not settled; no retry or automatic cleanup")
}

func instance(c incus.InstanceServer, name, project, uuid string) *api.Instance {
	x, _, err := c.GetInstance(name)
	must(err)
	require(x.Name == name && x.Status == "Stopped" && (x.Project == "" || x.Project == project), "unexpected fixture identity/state")
	require(x.Config["volatile.uuid"] != "" && (uuid == "" || x.Config["volatile.uuid"] == uuid), "fixture UUID mismatch")
	require(x.ExpandedDevices["eth0"]["security.acls"] == peerscope.QuarantineACL, "fixture must remain quarantined")
	return x
}

func putMarker(c incus.InstanceServer, name, marker string) {
	must(c.CreateInstanceFile(name, markerPath, incus.InstanceFileArgs{
		Content: bytes.NewReader([]byte(marker)), UID: 0, GID: 0, Mode: 0600, Type: "file", WriteMode: "overwrite",
	}))
}

func checkMarker(c incus.InstanceServer, name, marker string) {
	body, info, err := c.GetInstanceFile(name, markerPath)
	must(err)
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, 1024))
	must(err)
	require(info.Type == "file" && string(data) == marker, "root file content mismatch")
}

func main() {
	require(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted", "disposable CI VM required")
	require(len(os.Args) == 2 && os.Geteuid() != 0, "restricted service user required")
	project := os.Args[1]
	require(project == "user-"+strconv.Itoa(os.Geteuid()), "wrong service project")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	reader := native.Reader{Socket: "/var/lib/incus/unix.socket.user", Project: project}
	must(reader.Strict(ctx))
	base, err := incus.ConnectIncusUnixWithContext(ctx, reader.Socket, nil)
	must(err)
	c := base.UseProject(project)
	defer c.Disconnect()
	p, _, err := c.GetProject(project)
	must(err)
	server, _, err := c.GetServer()
	must(err)
	fmt.Printf("PR204_P3_NATIVE_ENV version=%s project=%s features.storage.volumes=%s restricted.devices.disk=%s\n", server.Environment.ServerVersion, project, p.Config["features.storage.volumes"], p.Config["restricted.devices.disk"])
	require(p.Config["features.storage.volumes"] == "true", "independent storage namespace unavailable")
	profile, _, err := c.GetProfile("default")
	must(err)
	pool := profile.Devices["root"]["pool"]
	require(pool != "", "no selected pool")
	sp, _, err := c.GetStoragePool(pool)
	must(err)
	fmt.Printf("PR204_P3_NATIVE_POOL driver=%s state_extension=%t\n", sp.Driver, c.HasExtension("storage_volume_state"))
	const source = "pr204-p3-volume"
	const copyName = "pr204-p3-copy"
	const box = "pr204-p3-box"
	const marker = "independent-volume-data"
	const key = "user.boxweave.volume"
	for _, name := range []string{source, copyName} {
		_, _, e := c.GetStoragePoolVolume(pool, "custom", name)
		require(api.StatusErrorCheck(e, http.StatusNotFound), "unexpected fixture volume")
	}
	must(c.CreateStoragePoolVolume(pool, api.StorageVolumesPost{Name: source, Type: "custom", ContentType: "filesystem", StorageVolumePut: api.StorageVolumePut{Config: api.ConfigMap{key: "source", "size": "1GiB"}}}))
	v, etag, err := c.GetStoragePoolVolume(pool, "custom", source)
	must(err)
	require(v.Name == source && v.Project == project && v.Config[key] == "source" && len(v.UsedBy) == 0, "volume identity mismatch")
	fmt.Println("PR204_P3_NATIVE_CREATE_SYNC=PASS")
	alias, _, err := c.GetImageAlias("boxweave-ubuntu-24.04")
	must(err)
	makeBox := func() string {
		op, err := c.CreateInstance(api.InstancesPost{Name: box, Type: api.InstanceTypeContainer, Source: api.InstanceSource{Type: "image", Fingerprint: alias.Target}, InstancePut: api.InstancePut{Profiles: []string{"default"}, Config: api.ConfigMap{"limits.cpu": "1", "limits.memory": "512MiB", "boot.autostart": "false"}}})
		settle(ctx, c, op, err, "create-box")
		return instance(c, box, project, "").Config["volatile.uuid"]
	}
	uuid := makeBox()
	attach := func(name string, on bool) {
		x := instance(c, box, project, uuid)
		_, etag, err := c.GetInstance(box)
		must(err)
		put := x.Writable()
		if put.Devices == nil {
			put.Devices = api.DevicesMap{}
		}
		if on {
			put.Devices["data"] = map[string]string{"type": "disk", "pool": pool, "source": name, "path": "/mnt/pr204-data"}
		} else {
			delete(put.Devices, "data")
		}
		op, err := c.UpdateInstance(box, put, etag)
		settle(ctx, c, op, err, "attachment")
		vol, _, err := c.GetStoragePoolVolume(pool, "custom", name)
		must(err)
		require((len(vol.UsedBy) == 1) == on, "UsedBy attachment mismatch")
		fmt.Printf("PR204_P3_NATIVE_ATTACHMENT on=%t used_by_count=%d\n", on, len(vol.UsedBy))
	}
	power := func(action string) {
		op, err := c.UpdateInstanceState(box, api.InstanceStatePut{Action: action, Timeout: 30}, "")
		settle(ctx, c, op, err, action)
	}
	attach(source, true)
	power("start")
	putMarker(c, box, marker)
	checkMarker(c, box, marker)
	power("stop")
	attach(source, false)
	v, etag, err = c.GetStoragePoolVolume(pool, "custom", source)
	must(err)
	put := v.Writable()
	put.Config["size"] = "2GiB"
	if err = c.UpdateStoragePoolVolume(pool, "custom", source, put, etag); err != nil {
		fmt.Println("PR204_P3_NATIVE_RESIZE_UNSUPPORTED", err)
	} else {
		v, _, err = c.GetStoragePoolVolume(pool, "custom", source)
		must(err)
		require(v.Config["size"] == "2GiB", "resize config mismatch")
		fmt.Println("PR204_P3_NATIVE_RESIZE_SYNC=PASS configured size, not quota enforcement")
	}
	usage, err := c.GetStoragePoolVolumeState(pool, "custom", source)
	if err == nil && usage != nil && usage.Usage != nil {
		fmt.Printf("PR204_P3_NATIVE_USAGE used=%d total=%d\n", usage.Usage.Used, usage.Usage.Total)
	} else {
		fmt.Println("PR204_P3_NATIVE_USAGE_UNAVAILABLE", err)
	}
	v, _, err = c.GetStoragePoolVolume(pool, "custom", source)
	must(err)
	config := api.ConfigMap{key: "copy"}
	for _, k := range []string{"size", "volatile.idmap.last", "volatile.idmap.next", "security.shifted", "security.unmapped"} {
		if value := v.Config[k]; value != "" {
			config[k] = value
		}
	}
	v.Config = config
	remote, err := c.CopyStoragePoolVolume(pool, c, pool, *v, &incus.StoragePoolVolumeCopyArgs{Name: copyName, VolumeOnly: true})
	must(err)
	target, err := remote.GetTarget()
	must(err)
	require(target != nil && target.ID != "", "missing target receipt")
	fmt.Println("PR204_P3_NATIVE_COPY_ORIGINAL", target.ID)
	for {
		require(ctx.Err() == nil, "copy unresolved")
		o, _, err := c.GetOperation(target.ID)
		must(err)
		if o.StatusCode.IsFinal() {
			require(o.StatusCode == api.Success, o.Err)
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	cv, _, err := c.GetStoragePoolVolume(pool, "custom", copyName)
	must(err)
	require(cv.Project == project && cv.Config[key] == "copy" && len(cv.UsedBy) == 0, "copy marker/ownership mismatch")
	attach(copyName, true)
	power("start")
	checkMarker(c, box, marker)
	power("stop")
	attach(copyName, false)
	attach(source, true)
	power("start")
	checkMarker(c, box, marker)
	power("stop")
	// Delete the exact Box with independent volume still attached.
	instance(c, box, project, uuid)
	op, err := c.DeleteInstance(box)
	settle(ctx, c, op, err, "delete-box")
	v, _, err = c.GetStoragePoolVolume(pool, "custom", source)
	must(err)
	require(v.Config[key] == "source" && len(v.UsedBy) == 0, "independent volume not retained")
	uuid = makeBox()
	attach(source, true)
	power("start")
	checkMarker(c, box, marker)
	power("stop")
	attach(source, false)
	instance(c, box, project, uuid)
	op, err = c.DeleteInstance(box)
	settle(ctx, c, op, err, "delete-second-box")
	for _, item := range []struct{ name, marker string }{{source, "source"}, {copyName, "copy"}} {
		v, _, err := c.GetStoragePoolVolume(pool, "custom", item.name)
		must(err)
		require(v.Config[key] == item.marker && len(v.UsedBy) == 0, "cleanup identity drift")
		must(c.DeleteStoragePoolVolume(pool, "custom", item.name))
		_, _, err = c.GetStoragePoolVolume(pool, "custom", item.name)
		require(api.StatusErrorCheck(err, http.StatusNotFound), "volume still present")
	}
	fmt.Println("PR204_P3_R02=PASS")
}
