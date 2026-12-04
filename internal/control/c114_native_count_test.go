package control

import (
	"context"
	"encoding/json"

	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestC114NativeCounts(t *testing.T) {
	if os.Getenv("C114_COUNT_LAB") != "1" {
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
	replaceAfterOutput := false
	outputRead := false
	logs := map[string][]byte{}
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
		bad := wrong || (replaceAfterOutput && outputRead) || (replaceAfterFirst && r.URL.Path == "/1.0/instances/p7-fixture" && counts["GET /1.0/instances/p7-fixture"] > 1)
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
			if strings.Contains(r.URL.Path, "/logs/exec-output/") {
				if r.URL.Query().Get("project") != testScopedProject {
					t.Errorf("output missing project scope")
				}
				if content, ok := logs[r.URL.Path]; ok {
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Write(content)
					outputRead = true
					return
				}
			} else {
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
	opt := os.Getenv("C114_OPT") != "0"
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

	const nid = "abcdef12-1234-1234-1234-123456789abc"
	stdout := "/1.0/instances/p7-fixture/logs/exec-output/exec_" + nid + ".stdout"
	stderr := "/1.0/instances/p7-fixture/logs/exec-output/exec_" + nid + ".stderr"
	logs[stdout] = []byte("abcdefghij")
	logs[stderr] = []byte("ERR-123")
	r, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: "c114-exec-original-01", Action: "box_exec", RequestID: "execfixture", BoxUUID: uid, Incarnation: uid, ResourceKey: "box:p7-fixture", SafeIntent: []byte("{}")})
	must(e)
	must(st.Claim(ctx, r.ID))
	must(st.NativeAck(ctx, r.ID, nid))
	exit := 7
	must(st.SaveExecOutput(ctx, r.ID, stdout, stderr, &exit))
	must(st.Verified(ctx, r.ID))
	inspect := func(args map[string]any) operationOutputResult {
		args["operation_id"] = r.ID
		result := call("operation_output_get", args)
		if result.IsError {
			t.Fatal(result)
		}
		b, _ := json.Marshal(result.StructuredContent)
		var out operationOutputResult
		must(json.Unmarshal(b, &out))
		t.Logf("output structured bytes=%d", len(b))
		return out
	}
	page := func(p operationOutputPage, want string, offset int64, ended bool, source string) {
		if p.Text == nil || *p.Text != want || p.Offset != offset || p.NextOffset != offset+int64(len(want)) || p.Ended != ended || p.Source != source || p.ExitCode == nil || *p.ExitCode != 7 || p.CommandSuccess == nil || *p.CommandSuccess {
			t.Fatalf("bad page %+v", p)
		}
	}
	reset()
	out := inspect(map[string]any{"stream": "stdout", "format": "text", "limit": 4, "offset": 2})
	page(out.operationOutputPage, "cdef", 2, false, "native")
	total("stdout page", 18, 11)
	reset()
	out = inspect(map[string]any{"stream": "both", "format": "text", "limit": 3, "stdout_offset": 2, "stderr_offset": 4})
	if len(out.Streams) != 2 {
		t.Fatal(out)
	}
	page(out.Streams[0], "cde", 2, false, "native")
	page(out.Streams[1], "123", 4, true, "native")
	total("both independent offsets", 36, 13)
	reset()
	out = inspect(map[string]any{"stream": "both", "format": "text", "limit": 3, "tail": true})
	page(out.Streams[0], "hij", 7, true, "native")
	page(out.Streams[1], "123", 4, true, "native")
	for _, p := range out.Streams {
		if p.TailScope != "whole_stream" {
			t.Fatal(p)
		}
	}
	total("both tails", 36, 13)
	// Native 404 fallback retains independent stream coverage.
	must(svc.captureExecStream(ctx, r.ID, "stderr", stderr, func(_ context.Context, _ string, off, limit int64) ([]byte, bool, error) {
		return []byte("ERR-123"), true, nil
	}))
	mu.Lock()
	delete(logs, stderr)
	mu.Unlock()
	reset()
	out = inspect(map[string]any{"stream": "both", "format": "text", "limit": 3, "stdout_offset": 2, "stderr_offset": 4})
	page(out.Streams[0], "cde", 2, false, "native")
	page(out.Streams[1], "123", 4, true, "archive")
	total("both mixed native and archive", 36, 13)
	mu.Lock()
	logs[stderr] = []byte{0xff, 0, 0x61}
	mu.Unlock()
	reset()
	out = inspect(map[string]any{"stream": "both", "format": "text", "limit": 3})
	if out.Streams[1].Format != "base64" || out.Streams[1].FormatFallback == "" || out.Streams[1].ContentBase64 != "/wBh" {
		t.Fatal(out)
	}
	total("both binary fallback", 36, 13)
	reset()
	if opt {
		mu.Lock()
		replaceAfterOutput = true
		outputRead = false
		mu.Unlock()
		bad := call("operation_output_get", map[string]any{"operation_id": r.ID, "stream": "stdout", "format": "text"})
		if !bad.IsError {
			t.Fatal("replaced box output returned")
		}
		mu.Lock()
		replaceAfterOutput = false
		mu.Unlock()
	}
	// Seed confirmed claims in SQLite; actual device matching traverses SDK HTTP.
	const uid2 = "b2c122c0-a9f4-4a2f-a63e-3982247e359a"
	must(st.RegisterOwnedBox(ctx, uid2, testScopedProject, "p7-fixture2", uid2))
	ids := []string{}
	for i := 0; i < 4; i++ {
		box, name := uid, "p7-fixture"
		if i == 3 {
			box, name = uid2, "p7-fixture2"
		}
		port := 23001 + i
		key := fmt.Sprintf("c114-forward-original-%d", i)
		a, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: "port_forward_create", RequestID: key, BoxUUID: box, Incarnation: box, ResourceKey: "box:" + name, ResourceKeys: []string{"box:" + box, "listener:tcp:127.0.0.1:" + strconv.Itoa(port)}, SafeIntent: []byte("{}"), ForwardCreate: &state.ForwardCreateAdmission{Protocol: "tcp", HostBind: "127.0.0.1", HostPort: port, GuestPort: 8080}})
		must(e)
		must(st.Claim(ctx, a.ID))
		must(st.NativeAck(ctx, a.ID, nid))
		must(st.FinalizeVerifiedForward(ctx, a.ID, true))
		ids = append(ids, a.ID)
		mu.Lock()
		dev["bwpf-"+a.ID[:16]] = map[string]string{"type": "proxy", "bind": "host", "listen": "tcp:127.0.0.1:" + strconv.Itoa(port), "connect": "tcp:127.0.0.1:8080"}
		mu.Unlock()
	}
	forwards := func(args map[string]any) forwardListResult {
		result := call("port_forward_list", args)
		if result.IsError {
			t.Fatal(result)
		}
		b, _ := json.Marshal(result.StructuredContent)
		var out forwardListResult
		must(json.Unmarshal(b, &out))
		t.Logf("forward structured bytes=%d", len(b))
		return out
	}
	reset()
	f := forwards(map[string]any{"box_id": uid, "limit": 20})
	if len(f.Forwards) != 3 {
		t.Fatal(f)
	}
	for _, v := range f.Forwards {
		if !v.NativeVerified {
			t.Fatal(v)
		}
	}
	total("three forwards one box", 30, 10)
	reset()
	f = forwards(map[string]any{"limit": 20})
	if len(f.Forwards) != 4 {
		t.Fatal(f)
	}
	for _, v := range f.Forwards {
		if !v.NativeVerified {
			t.Fatal(v)
		}
	}
	total("four forwards two boxes", 40, 12)
	reset()
	f = forwards(map[string]any{"box_id": uid, "limit": 1})
	if len(f.Forwards) != 1 || f.NextCursor == "" {
		t.Fatal(f)
	}
	total("one forward page", 10, 10)
	rest := forwards(map[string]any{"box_id": uid, "limit": 2, "cursor": f.NextCursor})
	if len(rest.Forwards) != 2 || rest.NextCursor != "" {
		t.Fatal(rest)
	}
	mu.Lock()
	delete(dev, "bwpf-"+ids[0][:16])
	mu.Unlock()
	f = forwards(map[string]any{"box_id": uid})
	n := 0
	for _, v := range f.Forwards {
		if v.NativeVerified {
			n++
		}
	}
	if n != 2 {
		t.Fatal(f)
	}
	mu.Lock()
	wrong = true
	mu.Unlock()
	f = forwards(map[string]any{"box_id": uid})
	for _, v := range f.Forwards {
		if v.NativeVerified {
			t.Fatal("foreign incarnation accepted", v)
		}
	}
	mu.Lock()
	wrong = false
	mu.Unlock()
}
