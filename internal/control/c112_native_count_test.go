package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func TestC112NativeCounts(t *testing.T) {
	if os.Getenv("C112_COUNT_LAB") != "1" {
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
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", "fixture-etag")
		var data any
		switch r.URL.Path {
		case "/1.0":
			data = map[string]any{"api_version": "1.0", "api_extensions": []string{"projects", "projects_restrictions", "container_exec_recording", "instance_get_full", "instances", "storage", "container_backup"}, "auth": "trusted", "environment": map[string]any{"server_version": "7.7.0"}}
			if noFull {
				data.(map[string]any)["api_extensions"] = []string{"projects", "projects_restrictions", "container_exec_recording", "instances", "storage", "container_backup"}
			}
		case "/1.0/projects":
			data = []string{"/1.0/projects/" + testScopedProject}
		case "/1.0/projects/" + testScopedProject:
			data = map[string]any{"name": testScopedProject, "config": map[string]string{"restricted": "true", "features.storage.volumes": "true"}}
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
			if v, ok := children[r.URL.Path]; ok {
				data = v
				break
			}
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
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
	opt := os.Getenv("C112_OPT") != "0"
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
	delay := int64(0)
	reset()
	e = svc.Native.CheckCreateTuningProject(ctx, native.InstanceOptions{BootDelay: &delay})
	if !errors.Is(e, native.ErrProjectLowlevelDenied) {
		t.Fatal(e)
	}
	total("clone/import tuning refusal", 10, 8)
	reset()
	_, e = svc.Native.Create(ctx, native.InstanceAction{Name: "p7-new", CPU: 1, MemoryMiB: 512, DiskGiB: 4, Nesting: true})
	if !errors.Is(e, native.ErrProjectNestingDenied) {
		t.Fatal(e)
	}
	total("create nesting refusal", 17, 8)
	reset()
	_, e = svc.Native.UpdateBox(ctx, "p7-fixture", uid, native.InstanceChanges{Options: native.InstanceOptions{BootDelay: &delay}})
	if !errors.Is(e, native.ErrProjectLowlevelDenied) {
		t.Fatal(e)
	}
	total("update tuning refusal", 12, 10)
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
	inspect := func(include []string) {
		r := call("box_get", map[string]any{"box_id": uid, "include": include})
		if r.IsError {
			t.Fatal(r)
		}
		b, _ := json.Marshal(r.StructuredContent)
		var agg struct{ Sections map[string]boxSection }
		must(json.Unmarshal(b, &agg))
		for k, want := range map[string]int{"snapshots": 2, "backups": 1} {
			sec := agg.Sections[k]
			rows, ok := sec.Data.([]any)
			if !ok || len(rows) != want {
				t.Fatal(k, string(b))
			}
			for _, row := range rows {
				if row.(map[string]any)["available"] != true {
					t.Fatal(row)
				}
			}
		}
	}
	reset()
	inspect([]string{"metrics", "snapshots", "backups"})
	total("aggregate full three children", 16, 10)
	reset()
	inspect([]string{"snapshots", "backups"})
	total("aggregate basic three children", 16, 15)
	// A populated volume section retains independent attachment verification.
	volumeAdmit := func(action, key, claim string, in state.VolumeIntent, extra ...string) state.Receipt {
		raw, e := json.Marshal(in)
		must(e)
		r, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: action, SafeIntent: raw, BoxUUID: in.BoxID, Incarnation: in.BoxID, ResourceKey: claim, ResourceKeys: extra, RequestID: key})
		must(e)
		must(st.Claim(ctx, r.ID))
		return r
	}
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
	reset()
	vr := call("box_get", map[string]any{"box_id": uid, "include": []string{"metrics", "volumes"}})
	if vr.IsError {
		t.Fatal(vr)
	}
	b, _ := json.Marshal(vr.StructuredContent)
	var agg struct{ Sections map[string]boxSection }
	must(json.Unmarshal(b, &agg))
	rows, ok := agg.Sections["volumes"].Data.([]any)
	if !ok || len(rows) != 1 || rows[0].(map[string]any)["available"] != true {
		t.Fatal(string(b))
	}
	total("aggregate one attached volume", 21, 12)
	// No InstanceFull extension: child observations still use direct SDK paths.
	mu.Lock()
	withoutFull = true
	mu.Unlock()
	reset()
	inspect([]string{"metrics", "snapshots", "backups"})
	total("unsupported full fallback", 16, 15)
	mu.Lock()
	withoutFull = false
	mu.Unlock()

	reset()
	mu.Lock()
	replaceAfterFirst = true
	mu.Unlock()
	if !call("box_get", map[string]any{"box_id": uid, "include": []string{"metrics", "snapshots", "backups"}}).IsError {
		t.Fatal("final identity replacement not refused")
	}
}
