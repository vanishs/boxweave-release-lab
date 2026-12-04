package control

import (
	"context"
	"encoding/json"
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

func TestC3NativeObservationCounts(t *testing.T) {
	if os.Getenv("C3_COUNT_LAB") != "1" {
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
		bad := wrong
		noFull := withoutFull
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", "fixture-etag")
		var data any
		switch r.URL.Path {
		case "/1.0":
			data = map[string]any{"api_version": "1.0", "api_extensions": []string{"projects", "projects_restrictions", "container_exec_recording", "instance_get_full", "instances", "storage"}, "auth": "trusted", "environment": map[string]any{"server_version": "7.7.0"}}
			if noFull {
				data.(map[string]any)["api_extensions"] = []string{"projects", "projects_restrictions", "container_exec_recording", "instances", "storage"}
			}
		case "/1.0/projects":
			data = []string{"/1.0/projects/" + testScopedProject}
		case "/1.0/projects/" + testScopedProject:
			data = map[string]any{"name": testScopedProject, "config": map[string]string{"restricted": "true"}}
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
	raw, _, e := st.IssueToken(ctx, time.Hour)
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
	report := func(label string, want int) {
		mu.Lock()
		defer mu.Unlock()
		sum := 0
		for _, n := range counts {
			sum += n
		}
		t.Logf("%s requests=%d connections=%d counts=%v", label, sum, connections, counts)
		if counts["GET /1.0/instances/p7-fixture"] != want {
			t.Fatal("instance count")
		}
	}
	t.Logf("fixture native preflight: %+v", svc.Native.Read(ctx))
	report("preflight", 0)
	if e = svc.Native.Strict(ctx); e != nil {
		t.Fatal(e)
	}
	reset()
	start := time.Now()
	r := call("box_get", map[string]any{"box_id": uid})
	if r.IsError {
		t.Fatal(r)
	}
	rawResult, _ := json.Marshal(r.StructuredContent)
	if !strings.Contains(string(rawResult), uid) {
		t.Fatal(string(rawResult))
	}
	want := 1
	report("basic", want)
	mu.Lock()
	if counts["GET /1.0"] != 2 {
		t.Fatal("duplicate SDK connection initialization", counts)
	}
	mu.Unlock()
	t.Logf("basic structured bytes=%d elapsed=%s", len(rawResult), time.Since(start))
	reset()
	r = call("box_list", map[string]any{})
	if r.IsError {
		t.Fatal(r)
	}
	report("list one", 1)
	reset()
	r = call("box_get", map[string]any{"box_id": uid, "view": "metrics"})
	if r.IsError {
		t.Fatal(r)
	}
	report("metrics", 1)
	reset()
	r = call("box_get", map[string]any{"box_id": "b2c122c0-a9f4-4a2f-a63e-3982247e359f"})
	if !r.IsError {
		t.Fatal("missing accepted")
	}
	report("missing", 0)
	reset()
	mu.Lock()
	wrong = true
	mu.Unlock()
	r = call("box_get", map[string]any{"box_id": uid})
	if !r.IsError {
		t.Fatal("foreign native accepted")
	}
	report("replaced", 1)

	mu.Lock()
	wrong = false
	mu.Unlock()
	if e = st.RegisterOwnedBox(ctx, "b2c122c0-a9f4-4a2f-a63e-3982247e359a", testScopedProject, "p7-fixture2", "b2c122c0-a9f4-4a2f-a63e-3982247e359a"); e != nil {
		t.Fatal(e)
	}
	reset()
	r = call("box_list", map[string]any{})
	if r.IsError {
		t.Fatal(r)
	}
	report("list two", 1)
	mu.Lock()
	n := 0
	for _, x := range counts {
		n += x
	}
	other := counts["GET /1.0/instances/p7-fixture2"]
	mu.Unlock()
	expected := 10
	if n != expected || other != 1 {
		t.Fatal(n, other, expected)
	}
	rawResult, _ = json.Marshal(r.StructuredContent)
	t.Logf("list two structured bytes=%d", len(rawResult))
	reset()
	r = call("box_list", map[string]any{"limit": 100})
	if r.IsError {
		t.Fatal("limit 100 rejected", r)
	}
	report("list limit 100", 1)
	if !call("box_list", map[string]any{"limit": 101}).IsError {
		t.Fatal("limit 101 accepted")
	}

	reset()
	r = call("box_get", map[string]any{"box_id": uid, "include": []string{"metrics", "snapshots", "backups", "volumes", "peers", "forwards", "operations", "readiness"}, "section_limit": 1})
	if r.IsError {
		t.Fatal(r)
	}
	data, _ := json.Marshal(r.StructuredContent)
	var agg struct {
		Sections map[string]boxSection `json:"sections"`
	}
	if e = json.Unmarshal(data, &agg); e != nil || len(agg.Sections) != 8 {
		t.Fatal(string(data), e)
	}
	for k, v := range agg.Sections {
		if v.Source == "" || v.Coverage == "" || v.ObservedAt.IsZero() {
			t.Fatal(k, v)
		}
	}
	report("aggregate eight", 2)
	t.Logf("aggregate bytes=%d", len(data))
	reset()
	r = call("box_list", map[string]any{"box_ids": []string{uid, "b2c122c0-a9f4-4a2f-a63e-3982247e359a", "b2c122c0-a9f4-4a2f-a63e-3982247e359f"}, "metrics": true})
	if r.IsError {
		t.Fatal(r)
	}
	data, _ = json.Marshal(r.StructuredContent)
	var batch listBoxesResult
	if e = json.Unmarshal(data, &batch); e != nil || len(batch.Items) != 3 || len(batch.Boxes) != 2 || batch.Items[2].Status != "NOT_FOUND_OR_NOT_OWNED" {
		t.Fatal(string(data), e)
	}
	report("batch metrics", 1)
	reset()
	r = call("box_list", map[string]any{"name": "p7-fixture2", "limit": 1})
	data, _ = json.Marshal(r.StructuredContent)
	batch = listBoxesResult{}
	if r.IsError || json.Unmarshal(data, &batch) != nil || len(batch.Boxes) != 1 || batch.NextCursor != "" || batch.Boxes[0].Name != "p7-fixture2" {
		t.Fatal(string(data))
	}
	report("name before pagination", 0)
	reset()
	r = call("box_list", map[string]any{"status": "Running", "limit": 1})
	data, _ = json.Marshal(r.StructuredContent)
	batch = listBoxesResult{}
	if r.IsError || json.Unmarshal(data, &batch) != nil || len(batch.Boxes) != 0 || batch.NextCursor == "" || batch.Scanned != 1 {
		t.Fatal(string(data))
	}
	for _, a := range []map[string]any{
		{"box_id": uid, "include": []string{"metrics", "metrics"}},
		{"box_id": uid, "include": []string{"metrics"}, "detail": true},
		{"box_id": uid, "include": []string{"unknown"}},
		{"box_id": uid, "include": []string{"metrics"}, "section_cursors": map[string]string{"metrics": "x"}},
	} {
		if !call("box_get", a).IsError {
			t.Fatal("accepted invalid", a)
		}
	}
	if !call("box_list", map[string]any{"box_ids": []string{uid, uid}}).IsError {
		t.Fatal("duplicate accepted")
	}

	mu.Lock()
	withoutFull = true
	mu.Unlock()
	r = call("box_list", map[string]any{"box_ids": []string{uid}, "metrics": true})
	data, _ = json.Marshal(r.StructuredContent)
	batch = listBoxesResult{}
	if r.IsError || json.Unmarshal(data, &batch) != nil || len(batch.Items) != 1 || batch.Items[0].Status != "OBSERVED" || batch.Items[0].Metrics["coverage"] != "UNSUPPORTED" {
		t.Fatal(string(data))
	}
	r = call("box_get", map[string]any{"box_id": uid, "include": []string{"metrics", "operations"}})
	data, _ = json.Marshal(r.StructuredContent)
	agg.Sections = nil
	if r.IsError || json.Unmarshal(data, &agg) != nil || agg.Sections["metrics"].Coverage != "UNSUPPORTED" || agg.Sections["operations"].Coverage != "OBSERVED" {
		t.Fatal(string(data))
	}
	mu.Lock()
	withoutFull = false
	wrong = true
	mu.Unlock()
	r = call("box_list", map[string]any{"box_ids": []string{uid, "b2c122c0-a9f4-4a2f-a63e-3982247e359a"}})
	data, _ = json.Marshal(r.StructuredContent)
	batch = listBoxesResult{}
	if r.IsError || json.Unmarshal(data, &batch) != nil || len(batch.Items) != 2 || batch.Items[0].Status != "NOT_FOUND_OR_NOT_OWNED" || batch.Items[0].Box != nil || batch.Items[1].Status != "OBSERVED" {
		t.Fatal(string(data))
	}
}
