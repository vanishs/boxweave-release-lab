package control

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

func TestMCPUXExecBoundsAndRedaction(t *testing.T) {
	_, ts, token, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	client, err := activityMCPClient(ctx, ts.URL, &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: token}})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	tools, err := client.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 37 {
		t.Fatalf("discovery: %v", err)
	}
	var found bool
	for _, tool := range tools.Tools {
		if tool.Name == "box_exec" {
			raw, _ := json.Marshal(tool.InputSchema)
			s := string(raw)
			if !strings.Contains(s, "\"maxLength\":65536") || !strings.Contains(s, "\"maxItems\":64") || !strings.Contains(s, "262144") {
				t.Fatalf("missing bounds: %s", s)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no box_exec")
	}
	for _, tc := range []struct {
		field string
		args  map[string]any
	}{
		{"argv", map[string]any{"argv": []string{"secret-" + strings.Repeat("x", native.MaxExecArgBytes)}}},
		{"argv", map[string]any{"argv": []string{strings.Repeat("é", native.MaxExecArgBytes/2+1)}}},
		{"argv", map[string]any{"argv": []string{strings.Repeat("x", native.MaxExecArgBytes), strings.Repeat("x", native.MaxExecArgBytes), strings.Repeat("x", native.MaxExecArgBytes), strings.Repeat("x", native.MaxExecArgBytes), "x"}}},
		{"timeout_ms", map[string]any{"argv": []string{"true"}, "timeout_ms": 999}},
		{"cwd", map[string]any{"argv": []string{"true"}, "cwd": "not-absolute"}},
	} {
		tc.args["box_id"] = "b2c122c0-a9f4-4a2f-a63e-3982247e359e"
		tc.args["idempotency_key"] = "mcp-ux-invalid-original-01"
		res, e := client.CallTool(ctx, &mcp.CallToolParams{Name: "box_exec", Arguments: tc.args})
		if e != nil || res == nil || !res.IsError {
			t.Fatalf("invalid argument admitted: %v", e)
		}
		raw, _ := json.Marshal(res.Meta["io.boxweave.error"])
		var f ToolFailure
		if json.Unmarshal(raw, &f) != nil || f.Code != "INVALID_INPUT" || f.Admission != "NOT_ADMITTED" || f.Field != tc.field || strings.Contains(string(raw), "secret-") {
			t.Fatalf("wrong safe error: %s", raw)
		}
	}
}

func TestMCPUXResourceIDs(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	uuid := "b2c122c0-a9f4-4a2f-a63e-3982247e359e"
	for _, tc := range []struct{ action, field, value string }{
		{"box_create", "box_id", uuid}, {"image_publish", "image_id", id}, {"image_import", "image_id", id},
		{"volume_create", "volume_id", id}, {"volume_copy", "volume_id", id},
		{"snapshot_create", "snapshot_id", id}, {"backup_create", "backup_id", id}, {"backup_export", "artifact_id", id}, {"artifact_begin", "artifact_id", id},
	} {
		for _, status := range []string{"SUCCEEDED", "ADMITTED", "UNKNOWN", "FAILED"} {
			r := withResourceIDs(state.Receipt{ID: id, Action: tc.action, State: status, BoxUUID: uuid})
			raw, _ := json.Marshal(r)
			var m map[string]any
			json.Unmarshal(raw, &m)
			if status == "SUCCEEDED" && m[tc.field] != tc.value || status != "SUCCEEDED" && m[tc.field] != nil {
				t.Fatalf("%s %s: %s", tc.action, status, raw)
			}
		}
	}
	r := withResourceIDs(state.Receipt{ID: id, Action: "volume_delete", State: "SUCCEEDED"})
	if r.VolumeID != "" {
		t.Fatal("delete is not creation")
	}
}

func TestMCPUXOutputLossless(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		want string
	}{{[]byte("hello\n"), "text"}, {[]byte("é"), "text"}, {nil, "text"}, {[]byte{0xc3}, "base64"}, {[]byte{0xff, 0}, "base64"}} {
		b, p, f, reason := outputEncoding(tc.data, "text")
		if f != tc.want {
			t.Fatalf("format %q", f)
		}
		if f == "text" {
			if p == nil || *p != string(tc.data) || b != "" || reason != "" {
				t.Fatal("text changed")
			}
		} else {
			if p != nil || b != base64.StdEncoding.EncodeToString(tc.data) || reason != "PAGE_NOT_VALID_UTF8" {
				t.Fatal("binary changed")
			}
		}
		b, p, f, reason = outputEncoding(tc.data, "")
		if p != nil || f != "" || reason != "" || b != base64.StdEncoding.EncodeToString(tc.data) {
			t.Fatal("legacy contract changed")
		}
	}
}
