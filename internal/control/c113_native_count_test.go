package control

import (
	"context"
	"encoding/json"

	"fmt"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestC113NativeCounts(t *testing.T) {
	if os.Getenv("C113_COUNT_LAB") != "1" {
		t.Skip("dedicated synthetic Unix lab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	dir, e := os.MkdirTemp("", "p7-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "i.sock")
	ln, e := net.Listen("unix", socket)
	if e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	counts := map[string]int{}
	connections := 0
	wrong := false
	replaceAfterFirst := false
	replaceVolumePath := ""
	copyPath := ""
	operationMeta := map[string]any{}
	children := map[string]any{}
	withoutFull := false
	uid := "b2c122c0-a9f4-4a2f-a63e-3982247e359e"
	dev := map[string]any{"root": map[string]string{"type": "disk", "path": "/", "pool": "default", "size": "4GiB"}, "eth0": map[string]string{"type": "nic", "network": "bwtest", "security.acls": "acltest", "security.acls.default.ingress.action": "reject", "security.acls.default.egress.action": "reject", "security.ipv4_filtering": "true", "security.ipv6_filtering": "true", "security.mac_filtering": "true"}}
	cfg := map[string]string{"volatile.uuid": uid, "limits.cpu": "1", "limits.memory": "512MiB"}
	instance := map[string]any{"name": "p7-fixture", "project": testScopedProject, "type": "container", "status": "Stopped", "config": cfg, "expanded_config": cfg, "devices": dev, "expanded_devices": dev}
	srv := &http.Server{ConnState: func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			mu.Lock()
			connections++
			mu.Unlock()
		}
	}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.Method+" "+r.URL.Path]++
		bad := wrong || (replaceAfterFirst && r.URL.Path == "/1.0/instances/p7-fixture" && counts["GET /1.0/instances/p7-fixture"] > 1)
		noFull := withoutFull
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", "fixture-etag")
		var data any
		switch r.URL.Path {
		case "/1.0":
			data = map[string]any{"api_version": "1.0", "api_extensions": []string{"projects", "projects_restrictions", "container_exec_recording", "instance_get_full", "instances", "storage", "container_backup", "storage_api_volume_snapshots"}, "auth": "trusted", "environment": map[string]any{"server_version": "7.7.0"}}
			if noFull {
				data.(map[string]any)["api_extensions"] = []string{"projects", "projects_restrictions", "container_exec_recording", "instances", "storage", "container_backup", "storage_api_volume_snapshots"}
			}
		case "/1.0/projects":
			data = []string{"/1.0/projects/" + testScopedProject}
		case "/1.0/projects/" + testScopedProject:
			data = map[string]any{"name": testScopedProject, "config": map[string]string{"restricted": "true", "features.storage.volumes": "true", "features.images": "true"}}
		case "/1.0/profiles/default":
			data = map[string]any{"name": "default", "config": map[string]string{}, "devices": dev}
		case "/1.0/storage-pools/default":
			data = map[string]any{"name": "default", "status": "Created", "driver": "dir"}
		case "/1.0/images/aliases/boxweave-default", "/1.0/images/aliases/boxweave-ubuntu-24.04":
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": "not found", "error_code": 404})
			return
		case "/1.0/instances/p7-fixture":
			if r.URL.Query().Get("project") != testScopedProject {
				t.Errorf("missing scope: %s", r.URL)
			}
			if bad {
				z := map[string]any{}
				for k, v := range instance {
					z[k] = v
				}
				z["config"] = map[string]string{"volatile.uuid": "foreign"}
				data = z
			} else {
				data = instance
			}
		case "/1.0/instances/p7-fixture2":
			if r.URL.Query().Get("project") != testScopedProject {
				t.Errorf("missing scope: %s", r.URL)
			}
			z := map[string]any{}
			for k, v := range instance {
				z[k] = v
			}
			z["name"] = "p7-fixture2"
			z["config"] = map[string]string{"volatile.uuid": "b2c122c0-a9f4-4a2f-a63e-3982247e359a"}
			data = z
		default:
			if strings.HasPrefix(r.URL.Path, "/1.0/operations/") {
				data = operationMeta
				break
			}
			if r.Method == "PUT" && r.URL.Path == copyPath {
				var put api.StorageVolumePut
				if r.Header.Get("If-Match") != "fixture-etag" || json.NewDecoder(r.Body).Decode(&put) != nil {
					t.Error("conditional copy PUT invalid")
					w.WriteHeader(412)
					return
				}
				v := children[copyPath].(map[string]any)
				v["description"] = put.Description
				data = map[string]any{}
				break
			}
			if v, ok := children[r.URL.Path]; ok {
				data = v
				if r.URL.Path == replaceVolumePath && counts["GET "+r.URL.Path] > 1 {
					z := map[string]any{}
					for k, v := range v.(map[string]any) {
						z[k] = v
					}
					z["created_at"] = "2026-11-29T00:00:00Z"
					data = z
				}
				break
			}
			if !strings.Contains(r.URL.Path, "/images/") && !strings.Contains(r.URL.Path, "/snapshots/") {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": "not found", "error_code": 404})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"type": "sync", "status": "Success", "status_code": 200, "metadata": data})
	})}
	go srv.Serve(ln)
	defer srv.Close()
	st, e := state.Open(filepath.Join(dir, "state.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	raw, tok, e := st.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	if e = st.RegisterOwnedBox(ctx, uid, testScopedProject, "p7-fixture", uid); e != nil {
		t.Fatal(e)
	}
	svc := &Service{Store: st, Native: native.Reader{Socket: socket, Project: testScopedProject}, BuildVersion: "p7-probe", BuildCommit: "baseline", Listener: "127.0.0.1:18650"}
	ts := httptest.NewServer(svc.Handler())
	defer ts.Close()
	cli := mcp.NewClient(&mcp.Implementation{Name: "p7", Version: "1"}, nil)
	sess, e := cli.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: raw}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer sess.Close()
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	reset := func() { mu.Lock(); counts = map[string]int{}; connections = 0; mu.Unlock() }

	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	opt := os.Getenv("C113_OPT") != "0"
	total := func(label string, old, new int) {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, v := range counts {
			n += v
		}
		t.Logf("%s requests=%d counts=%v", label, n, counts)
		want := old
		if opt {
			want = new
		}
		if n != want {
			t.Fatalf("%s got=%d want=%d", label, n, want)
		}
	}
	const stamp = "2026-11-30T00:00:00Z"
	const nid = "abcdef12-1234-1234-1234-123456789abc"
	for i, kind := range []string{"snapshot", "snapshot", "backup"} {
		key := fmt.Sprintf("c112-count-%s-%d", kind, i)
		raw, e := json.Marshal(state.ArchiveChildIntent{BoxID: uid, Name: key})
		must(e)
		r, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: kind + "_create", SafeIntent: raw, BoxUUID: uid, Incarnation: uid, ResourceKey: "box:p7-fixture", RequestID: key})
		must(e)
		must(st.Claim(ctx, r.ID))
		must(st.NativeAck(ctx, r.ID, nid))
		must(st.RecordArchiveChildIdentity(ctx, r.ID, nid, stamp))
		must(st.Verified(ctx, r.ID))
		name := "bw-" + kind + "-" + r.ID
		row := map[string]any{"name": name, "created_at": stamp, "expires_at": "2027-01-01T00:00:00Z", "description": "fixture", "architecture": "x86_64", "stateful": false, "instance_only": true, "optimized_storage": false}
		section := kind + "s"
		mu.Lock()
		xs, _ := instance[section].([]map[string]any)
		instance[section] = append(xs, row)
		children["/1.0/instances/p7-fixture/"+section+"/"+name] = row
		mu.Unlock()
	}
	reset()
	result := call("box_get", map[string]any{"box_id": uid, "view": "snapshots"})
	if result.IsError {
		t.Fatal(result)
	}
	b, _ := json.Marshal(result.StructuredContent)
	var bv getBoxResult
	must(json.Unmarshal(b, &bv))
	if len(bv.ArchiveChildren) != 2 || !bv.ArchiveChildren[0].Available || !bv.ArchiveChildren[1].Available {
		t.Fatal(string(b))
	}
	total("standalone two box snapshots", 14, 13)
	volumeAdmit := func(action, key, claim string, in state.VolumeIntent, extra ...string) state.Receipt {
		raw, e := json.Marshal(in)
		must(e)
		r, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: action, SafeIntent: raw, BoxUUID: in.BoxID, Incarnation: in.BoxID, ResourceKey: claim, ResourceKeys: extra, RequestID: key})
		must(e)
		must(st.Claim(ctx, r.ID))
		return r
	}

	for i := 0; i < 3; i++ {
		key := fmt.Sprintf("c113-image-original-%d", i)
		r, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: "image_publish", RequestID: key, ResourceKey: "box:p7-fixture", BoxUUID: uid, Incarnation: uid, SafeIntent: []byte(`{"source_box_id":"` + uid + `"}`)})
		must(e)
		must(st.Claim(ctx, r.ID))
		must(st.NativeAck(ctx, r.ID, nid))
		fp := strings.Repeat(string(rune('a'+i)), 64)
		must(st.FinalizePublishedImage(ctx, r.ID, nid, fp))
		if i < 2 {
			children["/1.0/images/"+fp] = map[string]any{"fingerprint": fp, "type": "container", "properties": map[string]string{"boxweave.publication": r.ID}, "size": 1234}
		}
	}
	reset()
	ir := call("image_list", map[string]any{"mode": "owned", "limit": 20})
	if ir.IsError {
		t.Fatal(ir)
	}
	b, _ = json.Marshal(ir.StructuredContent)
	var iv imageListResult
	must(json.Unmarshal(b, &iv))
	n := 0
	for _, v := range iv.Images {
		if v.Available {
			n++
		}
	}
	if len(iv.Images) != 3 || n != 2 {
		t.Fatal(string(b))
	}
	total("three owned images including missing", 30, 11)
	reset()
	ir = call("image_list", map[string]any{"mode": "owned", "limit": 1})
	if ir.IsError {
		t.Fatal(ir)
	}
	b, _ = json.Marshal(ir.StructuredContent)
	iv = imageListResult{}
	must(json.Unmarshal(b, &iv))
	if len(iv.Images) != 1 || iv.NextCursor == "" {
		t.Fatal(string(b))
	}
	total("image page one", 10, 9)
	v := volumeAdmit("volume_create", "c112-volume-create", "volume-name:countvol", state.VolumeIntent{Name: "countvol", SizeGiB: 1})
	must(st.RecordVolumePreparation(ctx, v.ID, "default"))
	must(st.RecordVolumeSyncAck(ctx, v.ID))
	must(st.RecordVolumeIdentity(ctx, v.ID, "", state.VolumeIdentityEvidence{Pool: "default", CreatedAt: stamp}))
	must(st.Verified(ctx, v.ID))
	a := volumeAdmit("volume_attach", "c112-volume-attach", "volume:"+v.ID, state.VolumeIntent{VolumeID: v.ID, BoxID: uid, Path: "/mnt/countvol"}, "box:p7-fixture")
	must(st.RecordVolumePolicy(ctx, a.ID, strings.Repeat("b", 64)))
	must(st.NativeAck(ctx, a.ID, nid))
	must(st.Verified(ctx, a.ID))
	volName := "bw-vol-" + v.ID
	mu.Lock()
	dev[volName] = map[string]string{"type": "disk", "pool": "default", "source": volName, "path": "/mnt/countvol"}
	children["/1.0/storage-pools/default/volumes/custom/"+volName] = map[string]any{"name": volName, "project": testScopedProject, "type": "custom", "content_type": "filesystem", "created_at": stamp, "config": map[string]string{"user.boxweave.volume": v.ID, "size": "1GiB"}, "used_by": []string{"/1.0/instances/p7-fixture?project=" + testScopedProject}}
	mu.Unlock()

	d := volumeAdmit("volume_create", "c113-volume-detached", "volume-name:countdetached", state.VolumeIntent{Name: "countdetached", SizeGiB: 1})
	must(st.RecordVolumePreparation(ctx, d.ID, "default"))
	must(st.RecordVolumeSyncAck(ctx, d.ID))
	must(st.RecordVolumeIdentity(ctx, d.ID, "", state.VolumeIdentityEvidence{Pool: "default", CreatedAt: stamp}))
	must(st.Verified(ctx, d.ID))
	dn := "bw-vol-" + d.ID
	path := "/1.0/storage-pools/default/volumes/custom/" + dn
	children[path] = map[string]any{"name": dn, "project": testScopedProject, "type": "custom", "content_type": "filesystem", "created_at": stamp, "config": map[string]string{"user.boxweave.volume": d.ID, "size": "1GiB"}}
	reset()
	vr := call("volume_list", map[string]any{"mode": "list", "limit": 20})
	if vr.IsError {
		t.Fatal(vr)
	}
	b, _ = json.Marshal(vr.StructuredContent)
	var vs volumeListResult
	must(json.Unmarshal(b, &vs))
	if len(vs.Volumes) != 2 || !vs.Volumes[0].Available || !vs.Volumes[1].Available {
		t.Fatal(string(b))
	}
	total("two volumes one attached", 21, 11)
	reset()
	vr = call("volume_list", map[string]any{"mode": "list", "box_id": uid})
	if vr.IsError {
		t.Fatal(vr)
	}
	total("box-filtered volume list", 29, 12)
	reset()
	vr = call("volume_list", map[string]any{"mode": "detail", "volume_id": d.ID})
	if vr.IsError {
		t.Fatal(vr)
	}
	total("one volume detail", 10, 9)
	for i := 0; i < 3; i++ {
		key := fmt.Sprintf("c113-volsnap-original-%d", i)
		sn := volumeAdmit("volume_snapshot_create", key, "volume:"+d.ID, state.VolumeIntent{VolumeID: d.ID})
		must(st.NativeAck(ctx, sn.ID, nid))
		must(st.RecordVolumeSnapshotIdentity(ctx, sn.ID, nid, stamp))
		must(st.Verified(ctx, sn.ID))
		name := "bw-volsnap-" + sn.ID
		if i < 2 {
			children[path+"/snapshots/"+name] = map[string]any{"name": name, "created_at": stamp, "content_type": "filesystem", "description": "snapshot", "config": map[string]string{"user.boxweave.volume": d.ID, "size": "1GiB"}}
		}
	}
	reset()
	vr = call("volume_list", map[string]any{"mode": "snapshots", "volume_id": d.ID, "limit": 20})
	if vr.IsError {
		t.Fatal(vr)
	}
	b, _ = json.Marshal(vr.StructuredContent)
	vs = volumeListResult{}
	must(json.Unmarshal(b, &vs))
	n = 0
	for _, v := range *vs.Snapshots {
		if v.Available {
			n++
		}
	}
	if len(*vs.Snapshots) != 3 || n != 2 {
		t.Fatal(string(b))
	}
	total("three volume snapshots including missing", 43, 13)
	reset()
	vr = call("volume_list", map[string]any{"mode": "snapshots", "volume_id": d.ID, "limit": 1})
	if vr.IsError {
		t.Fatal(vr)
	}
	b, _ = json.Marshal(vr.StructuredContent)
	vs = volumeListResult{}
	must(json.Unmarshal(b, &vs))
	if len(*vs.Snapshots) != 1 || vs.NextCursor == "" {
		t.Fatal(string(b))
	}
	total("volume snapshot page one", 21, 11)
	reset()
	if !call("volume_list", map[string]any{"mode": "snapshots", "volume_id": strings.Repeat("0", 32)}).IsError {
		t.Fatal("unknown volume accepted")
	}
	total("unknown volume", 0, 0)
	// Test native completion verification using exact identical HTTP fixtures.
	target := native.VolumeIdentity{ID: d.ID, Pool: "default"}
	copyPath = path
	volumeRow := children[path].(map[string]any)
	volumeRow["description"] = "inherited"
	operationMeta = map[string]any{"id": nid, "status_code": 200, "class": "task"}
	finalize := func(desc *string, size string) (string, error) {
		if newer, ok := any(svc.Native).(interface {
			FinalizeCopiedVolume(context.Context, native.VolumeIdentity, string, *string, string) (string, error)
		}); ok {
			return newer.FinalizeCopiedVolume(ctx, target, nid, desc, size)
		}
		created, e := svc.Native.FinalizeCopiedVolumeDescription(ctx, target, nid, desc)
		if e != nil {
			return "", e
		}
		obs, e := svc.Native.ObserveVolume(ctx, target, nil, false)
		if e != nil || obs.Size != size {
			return "", native.ErrUnverified
		}
		return created, nil
	}
	reset()
	at, e := finalize(nil, "1GiB")
	must(e)
	if at != stamp {
		t.Fatal(at)
	}
	total("copy final verification omitted description", 29, 19)
	same := "inherited"
	reset()
	at, e = finalize(&same, "1GiB")
	must(e)
	if at != stamp {
		t.Fatal(at)
	}
	total("copy final verification matching description", 39, 19)
	if counts["PUT "+path] != 0 {
		t.Fatal("redundant PUT")
	}
	empty := ""
	reset()
	at, e = finalize(&empty, "1GiB")
	must(e)
	if at != stamp || volumeRow["description"] != "" {
		t.Fatal(at, volumeRow)
	}
	total("copy final verification corrective PUT", 42, 22)
	if counts["PUT "+path] != 1 {
		t.Fatal("expected exact corrective PUT")
	}
	reset()
	if _, e = finalize(nil, "2GiB"); e == nil {
		t.Fatal("wrong copy size accepted")
	}
	total("copy final verification size mismatch", 29, 19)

	// Snapshot expiry must be proved by the same exact poststate, not intent.
	expiry, _ := time.Parse(time.RFC3339, "2027-01-01T00:00:00Z")
	var snapID string
	for key, row := range children {
		if strings.HasPrefix(key, path+"/snapshots/") {
			snapID = strings.TrimPrefix(key, path+"/snapshots/bw-volsnap-")
			row.(map[string]any)["expires_at"] = expiry.Format(time.RFC3339)
			break
		}
	}
	snap := native.VolumeSnapshotIdentity{ID: snapID}
	parent := native.VolumeIdentity{ID: d.ID, Pool: "default", CreatedAt: stamp}
	operationMeta = map[string]any{"id": nid, "status_code": 200, "class": "task", "description": "Creating storage volume snapshot", "resources": map[string][]string{"storage_volume_snapshots": {path + "/snapshots/bw-volsnap-" + snapID}}}
	verifyVol := func(exp *time.Time) (string, error) {
		if newer, ok := any(svc.Native).(interface {
			VerifyVolumeSnapshotWithExpiry(context.Context, native.VolumeIdentity, native.VolumeSnapshotIdentity, string, string, *time.Time) (string, error)
		}); ok {
			return newer.VerifyVolumeSnapshotWithExpiry(ctx, parent, snap, "create", nid, exp)
		}
		at, e := svc.Native.VerifyVolumeSnapshot(ctx, parent, snap, "create", nid)
		if e != nil {
			return "", e
		}
		obs, e := svc.Native.ObserveVolumeSnapshotMetadata(ctx, parent, native.VolumeSnapshotIdentity{ID: snap.ID, CreatedAt: at})
		if e != nil || obs.ObservedExpiresAt == nil || !obs.ObservedExpiresAt.Equal(*exp) {
			return "", native.ErrUnverified
		}
		return at, nil
	}
	reset()
	at, e = verifyVol(&expiry)
	must(e)
	if at != stamp {
		t.Fatal(at)
	}
	total("volume snapshot expiry verification", 31, 20)
	wrongExpiry := expiry.Add(time.Hour)
	reset()
	if _, e = verifyVol(&wrongExpiry); e == nil {
		t.Fatal("wrong expiry accepted")
	}
	total("volume snapshot expiry mismatch", 31, 20)
	var boxSnap native.ArchiveChild
	for key := range children {
		if strings.HasPrefix(key, "/1.0/instances/p7-fixture/snapshots/bw-snapshot-") {
			boxSnap = native.ArchiveChild{ID: strings.TrimPrefix(key, "/1.0/instances/p7-fixture/snapshots/bw-snapshot-"), Kind: "snapshot", CreatedAt: stamp}
			break
		}
	}
	operationMeta = map[string]any{"id": nid, "status_code": 200, "class": "task"}
	verifyBox := func(exp *time.Time) (string, error) {
		if newer, ok := any(svc.Native).(interface {
			VerifyArchiveChildWithExpiry(context.Context, string, string, string, string, native.ArchiveChild, string, *time.Time) (string, error)
		}); ok {
			return newer.VerifyArchiveChildWithExpiry(ctx, "p7-fixture", uid, "update", nid, boxSnap, "", exp)
		}
		at, e := svc.Native.VerifyArchiveChild(ctx, "p7-fixture", uid, "update", nid, boxSnap, "")
		if e != nil {
			return "", e
		}
		obs, e := svc.Native.ObserveArchiveChildMetadata(ctx, "p7-fixture", uid, boxSnap)
		if e != nil || obs.ExpiresAt == nil || !obs.ExpiresAt.Equal(*exp) {
			return "", native.ErrUnverified
		}
		return at, nil
	}
	reset()
	at, e = verifyBox(&expiry)
	must(e)
	if at != stamp {
		t.Fatal(at)
	}
	total("box snapshot expiry verification", 29, 19)
	reset()
	if _, e = verifyBox(&wrongExpiry); e == nil {
		t.Fatal("wrong archive expiry accepted")
	}
	total("box snapshot expiry mismatch", 29, 19)

	// Continue keyset pages and reject foreign/replaced native identities.
	ir = call("image_list", map[string]any{"mode": "owned", "limit": 1})
	b, _ = json.Marshal(ir.StructuredContent)
	iv = imageListResult{}
	must(json.Unmarshal(b, &iv))
	firstID := iv.Images[0].ID
	cursor := iv.NextCursor
	ir = call("image_list", map[string]any{"mode": "owned", "limit": 2, "cursor": cursor})
	b, _ = json.Marshal(ir.StructuredContent)
	iv = imageListResult{}
	must(json.Unmarshal(b, &iv))
	if len(iv.Images) != 2 || iv.NextCursor != "" {
		t.Fatal(string(b))
	}
	for _, row := range iv.Images {
		if row.ID == firstID {
			t.Fatal("repeated image page", row)
		}
	}
	if !call("image_list", map[string]any{"mode": "detail", "image_id": strings.Repeat("0", 32)}).IsError {
		t.Fatal("foreign image accepted")
	}
	mu.Lock()
	imageRow := children["/1.0/images/"+strings.Repeat("a", 64)].(map[string]any)
	imageRow["properties"] = map[string]string{"boxweave.publication": strings.Repeat("f", 32)}
	mu.Unlock()
	ir = call("image_list", map[string]any{"mode": "owned"})
	b, _ = json.Marshal(ir.StructuredContent)
	iv = imageListResult{}
	must(json.Unmarshal(b, &iv))
	n = 0
	for _, row := range iv.Images {
		if row.Available {
			n++
		} else if row.ImageObservation != nil {
			t.Fatal("unowned native image metadata leaked", row)
		}
	}
	if n != 1 {
		t.Fatal(string(b))
	}
	mu.Lock()
	snapRow := children[path+"/snapshots/bw-volsnap-"+snapID].(map[string]any)
	snapRow["config"] = map[string]string{"user.boxweave.volume": strings.Repeat("f", 32)}
	mu.Unlock()
	vr = call("volume_list", map[string]any{"mode": "snapshots", "volume_id": d.ID})
	b, _ = json.Marshal(vr.StructuredContent)
	vs = volumeListResult{}
	must(json.Unmarshal(b, &vs))
	n = 0
	for _, row := range *vs.Snapshots {
		if row.Available {
			n++
		}
	}
	if n != 1 {
		t.Fatal(string(b))
	}
	mu.Lock()
	volumeRow["project"] = "foreign-project"
	mu.Unlock()
	vr = call("volume_list", map[string]any{"mode": "detail", "volume_id": d.ID})
	b, _ = json.Marshal(vr.StructuredContent)
	vs = volumeListResult{}
	must(json.Unmarshal(b, &vs))
	if len(vs.Volumes) != 1 || vs.Volumes[0].Available || vs.Volumes[0].Attachment != nil {
		t.Fatal(string(b))
	}
	mu.Lock()
	volumeRow["project"] = testScopedProject
	mu.Unlock()

	reset()
	mu.Lock()
	replaceVolumePath = path
	mu.Unlock()
	if opt && !call("volume_list", map[string]any{"mode": "snapshots", "volume_id": d.ID}).IsError {
		t.Fatal("replaced parent accepted")
	}
}
