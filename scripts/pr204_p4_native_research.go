//go:build ignore

// P4 R0.2 native snapshot and portable backup research on the dedicated disposable CI VM.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/peerscope"
)

const markerPath = "/root/pr204-p4-marker"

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
	fmt.Printf("PR204_P4_NATIVE_ORIGINAL %s %s\n", label, id)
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

// Export is confined to one temporary file with a hard byte budget.
type cappedFile struct {
	file    *os.File
	written int64
}

func (f *cappedFile) Write(p []byte) (int, error) {
	const capBytes = 2 << 30
	if int64(len(p)) > capBytes-f.written {
		return 0, fmt.Errorf("research backup byte budget exceeded")
	}
	n, err := f.file.Write(p)
	f.written += int64(n)
	return n, err
}

func (f *cappedFile) Seek(offset int64, whence int) (int64, error) {
	return f.file.Seek(offset, whence)
}

// Inspect only archive metadata and path presence; never extract archive entries.
func inspectArchive(f *os.File) {
	_, err := f.Seek(0, io.SeekStart)
	must(err)
	z, err := gzip.NewReader(f)
	must(err)
	defer z.Close()
	tr := tar.NewReader(io.LimitReader(z, 8<<30))
	var index, config, marker bool
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		must(err)
		n := strings.TrimPrefix(h.Name, "./")
		switch n {
		case "backup/index.yaml":
			require(!index && h.Size <= 1<<20, "invalid backup index")
			index = true
		case "backup/container/backup.yaml":
			require(!config && h.Size <= 1<<20, "invalid backup config")
			config = true
		case "backup/container/rootfs/root/pr204-p4-marker":
			marker = true
		}
		require(!strings.HasPrefix(n, "backup/snapshots/") && !strings.HasPrefix(n, "backup/volumes/"), "unexpected dependent data in root-only backup")
	}
	require(index && marker, "backup index/root marker missing")
	fmt.Printf("PR204_P4_NATIVE_ARCHIVE index=%t backup_yaml=%t root_marker=%t\n", index, config, marker)
	_, err = f.Seek(0, io.SeekStart)
	must(err)
}

func main() {
	require(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted", "disposable CI VM required")
	require(len(os.Args) == 2 && os.Geteuid() != 0, "restricted service user required")
	project := os.Args[1]
	require(project == "user-"+strconv.Itoa(os.Geteuid()), "wrong service project")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	reader := native.Reader{Socket: "/var/lib/incus/unix.socket.user", Project: project}
	must(reader.Strict(ctx))
	base, err := incus.ConnectIncusUnixWithContext(ctx, reader.Socket, nil)
	must(err)
	c := base.UseProject(project)
	defer c.Disconnect()
	srv, _, err := c.GetServer()
	must(err)
	fmt.Printf("PR204_P4_NATIVE_ENV version=%s project=%s disk_only=%t backup_override=%t direct_backup=%t\n", srv.Environment.ServerVersion, project, c.HasExtension("instance_snapshot_disk_only_restore"), c.HasExtension("backup_override_config"), c.HasExtension("direct_backup"))
	profile, _, err := c.GetProfile("default")
	must(err)
	pool := profile.Devices["root"]["pool"]
	require(pool != "", "selected pool missing")
	const source = "pr204-p4-source"
	const target = "pr204-p4-import"
	const snapshot = "pr204-p4-snap"
	const backup = "pr204-p4-backup"
	for _, name := range []string{source, target} {
		_, _, err := c.GetInstance(name)
		require(api.StatusErrorCheck(err, http.StatusNotFound), "unexpected fixture instance")
	}
	img, _, err := c.GetImageAlias("boxweave-ubuntu-24.04")
	must(err)
	op, err := c.CreateInstance(api.InstancesPost{Name: source, Type: api.InstanceTypeContainer, Source: api.InstanceSource{Type: "image", Fingerprint: img.Target}, InstancePut: api.InstancePut{Profiles: []string{"default"}, Config: api.ConfigMap{"limits.cpu": "1", "limits.memory": "512MiB", "boot.autostart": "false", "user.p4-research": "before"}}})
	settle(ctx, c, op, err, "create-source")
	uuid := instance(c, source, project, "").Config["volatile.uuid"]
	putMarker(c, source, "snapshot-root")
	op, err = c.CreateInstanceSnapshot(source, api.InstanceSnapshotsPost{Name: snapshot, Stateful: false})
	settle(ctx, c, op, err, "snapshot-create")
	snap, _, err := c.GetInstanceSnapshot(source, snapshot)
	must(err)
	require(snap != nil && (snap.Name == snapshot || snap.Name == source+"/"+snapshot) && !snap.Stateful, "snapshot identity mismatch")
	fmt.Printf("PR204_P4_NATIVE_SNAPSHOT created=%s name=%s\n", snap.CreatedAt.UTC().Format(time.RFC3339Nano), snap.Name)
	putMarker(c, source, "changed-root")
	x, etag, err := c.GetInstance(source)
	must(err)
	put := x.Writable()
	put.Config["user.p4-research"] = "after"
	op, err = c.UpdateInstance(source, put, etag)
	settle(ctx, c, op, err, "change-current-config")
	x, etag, err = c.GetInstance(source)
	must(err)
	put = x.Writable()
	put.Restore, put.DiskOnly = snapshot, true
	op, err = c.UpdateInstance(source, put, etag)
	settle(ctx, c, op, err, "snapshot-restore-disk-only")
	x = instance(c, source, project, uuid)
	require(x.Config["user.p4-research"] == "after", "disk-only restore changed current config")
	checkMarker(c, source, "snapshot-root")
	fmt.Println("PR204_P4_NATIVE_DISK_ONLY=PASS")
	// A native snapshot backup may retain snapshot metadata; explicitly exclude it.
	op, err = c.CreateInstanceBackup(source, api.InstanceBackupsPost{Name: backup, InstanceOnly: true, RootOnly: true, OptimizedStorage: false, CompressionAlgorithm: "gzip"})
	settle(ctx, c, op, err, "backup-create")
	b, _, err := c.GetInstanceBackup(source, backup)
	must(err)
	require(b != nil && b.InstanceOnly && !b.OptimizedStorage, "backup coverage mismatch")
	f, err := os.CreateTemp("", "pr204-p4-native-*.tar.gz")
	must(err)
	defer f.Close()
	defer os.Remove(f.Name())
	writer := &cappedFile{file: f}
	reply, err := c.GetInstanceBackupFile(source, backup, &incus.BackupFileRequest{BackupFile: writer})
	must(err)
	require(reply != nil && reply.Size == writer.written && reply.Size > 0, "backup export size mismatch")
	must(f.Sync())
	inspectArchive(f)
	h := sha256.New()
	n, err := io.Copy(h, f)
	must(err)
	require(n == reply.Size, "backup readback size mismatch")
	fmt.Printf("PR204_P4_NATIVE_EXPORT bytes=%d sha256=%s\n", n, hex.EncodeToString(h.Sum(nil)))
	_, err = f.Seek(0, io.SeekStart)
	must(err)
	// This is the exact archive of the fixture created here, not uploaded or
	// arbitrary data. The source is detached, has only the quarantined default
	// NIC, and boot.autostart=false. Import stays stopped.
	instance(c, source, project, uuid)
	op, err = c.DeleteInstanceBackup(source, backup)
	settle(ctx, c, op, err, "backup-delete")
	op, err = c.DeleteInstanceSnapshot(source, snapshot)
	settle(ctx, c, op, err, "snapshot-delete")
	op, err = c.DeleteInstance(source)
	settle(ctx, c, op, err, "source-delete")
	_, _, err = c.GetInstance(source)
	require(api.StatusErrorCheck(err, http.StatusNotFound), "source still exists")
	op, err = c.CreateInstanceFromBackup(incus.InstanceBackupArgs{BackupFile: f, PoolName: pool, Name: target, Config: []string{"boot.autostart=false", "user.p4-research=imported", "volatile.uuid="}})
	settle(ctx, c, op, err, "backup-import")
	y := instance(c, target, project, "")
	require(y.Config["volatile.uuid"] != uuid && y.Config["user.p4-research"] == "imported" && y.Config["boot.autostart"] == "false", "import identity/config mismatch")
	require(len(y.ExpandedDevices) == 2, "unexpected imported device")
	checkMarker(c, target, "snapshot-root")
	snaps, err := c.GetInstanceSnapshotNames(target)
	must(err)
	require(len(snaps) == 0, "instance-only backup restored snapshots")
	fmt.Println("PR204_P4_NATIVE_IMPORT=PASS")
	instance(c, target, project, y.Config["volatile.uuid"])
	op, err = c.DeleteInstance(target)
	settle(ctx, c, op, err, "target-delete")
	_, _, err = c.GetInstance(target)
	require(api.StatusErrorCheck(err, http.StatusNotFound), "target still exists")
	fmt.Println("PR204_P4_R02=PASS")
}
