package control

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
)

func TestP3WorkflowSchemaClosedModes(t *testing.T) {
	_, ts, token, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := mcp.NewClient(&mcp.Implementation{Name: "p3-schema-test", Version: "1"}, nil)
	ses, e := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: token}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ses.Close()
	u := "00000000-0000-4000-8000-000000000000"
	k := "p3-schema-only-test-0001"
	uri := "boxweave://boxes/" + u + "/" + u + "/fs/tmp/x"
	type example struct {
		name  string
		args  map[string]any
		valid bool
	}
	cases := []example{
		{"box_file_list", map[string]any{"box_id": u, "path": "/tmp", "limit": 0}, true},
		{"box_file_list", map[string]any{"mode": "list", "box_id": u, "path": "/tmp", "limit": 1}, true},
		{"box_file_list", map[string]any{"mode": "stat", "box_id": u, "path": "/tmp"}, true},
		{"box_file_list", map[string]any{"mode": "tree", "box_id": u, "path": "/tmp", "depth": 2}, true},
		{"box_file_list", map[string]any{"mode": "batch_stat", "box_id": u, "paths": []string{"/tmp/a"}}, true},
		{"box_file_list", map[string]any{"mode": "list", "box_id": u, "path": "/tmp", "limit": 0}, false},
		{"box_file_list", map[string]any{"mode": "stat", "box_id": u, "path": "/tmp", "limit": 0}, false},
		{"box_file_list", map[string]any{"mode": "tree", "box_id": u, "path": "/tmp", "cursor": ""}, false},
		{"box_file_list", map[string]any{"mode": "batch_stat", "box_id": u, "paths": []string{}}, false},
		{"box_file_read", map[string]any{"box_id": u, "path": "/tmp/x", "length": 0}, true},
		{"box_file_read", map[string]any{"mode": "bytes", "box_id": u, "path": "/tmp/x", "offset": 0}, true},
		{"box_file_read", map[string]any{"mode": "text", "box_id": u, "path": "/tmp/x"}, true},
		{"box_file_read", map[string]any{"mode": "text", "box_id": u, "path": "/tmp/x", "include_resource_links": true}, true},
		{"box_file_read", map[string]any{"box_id": u, "path": "/tmp/x", "include_resource_links": false}, true},
		{"box_file_read", map[string]any{"mode": "batch", "items": []any{map[string]any{"mode": "text", "uri": uri, "include_resource_links": true}}}, false},
		{"box_file_read", map[string]any{"mode": "digest", "uri": uri, "include_resource_links": "true"}, false},
		{"box_file_read", map[string]any{"mode": "text", "uri": uri}, true},
		{"box_file_read", map[string]any{"mode": "lines", "uri": uri, "first_line": 2, "line_count": 1}, true},
		{"box_file_read", map[string]any{"mode": "lines", "box_id": u, "path": "/tmp/x", "first_line": 2, "line_count": 1}, true},
		{"box_file_read", map[string]any{"mode": "text", "uri": uri, "box_id": u, "path": "/tmp/x"}, false},
		{"box_file_read", map[string]any{"mode": "text", "uri": uri + "?x=1"}, false},
		{"box_file_read", map[string]any{"mode": "lines", "uri": uri, "first_line": 2, "start_line": 2, "line_count": 1}, false},
		{"box_file_read", map[string]any{"mode": "lines", "uri": uri, "first_line": 2}, false},
		{"box_file_read", map[string]any{"mode": "batch", "items": []any{map[string]any{"mode": "batch", "items": []any{}}}}, false},
		{"box_file_read", map[string]any{"mode": "batch", "items": []any{map[string]any{"mode": "text", "uri": uri, "box_id": u, "path": "/tmp/x"}}}, false},
		{"box_file_read", map[string]any{"mode": "batch", "items": []any{map[string]any{"mode": "head", "uri": uri, "offset": 0}}}, false},
		{"box_file_read", map[string]any{"mode": "batch", "items": []any{map[string]any{"mode": "text", "uri": uri}}, "paths": []string{"/tmp/x"}}, false},

		{"box_file_read", map[string]any{"mode": "lines", "box_id": u, "path": "/tmp/x", "start_line": 2, "line_count": 3}, true},
		{"box_file_read", map[string]any{"mode": "head", "box_id": u, "path": "/tmp/x"}, true},
		{"box_file_read", map[string]any{"mode": "tail", "box_id": u, "path": "/tmp/x"}, true},
		{"box_file_read", map[string]any{"mode": "batch_read", "box_id": u, "paths": []string{"/tmp/a"}}, true},
		{"box_file_read", map[string]any{"mode": "batch", "box_id": u, "paths": []string{"/tmp/a"}}, true},
		{"box_file_read", map[string]any{"mode": "preview", "box_id": u, "path": "/tmp/x", "hunks": []any{map[string]any{"before": "old", "after": ""}}}, true},
		{"box_file_read", map[string]any{"mode": "preview", "box_id": u, "path": "/tmp/x", "hunks": []any{map[string]any{"before": "old"}}}, false},
		{"box_file_read", map[string]any{"mode": "preview", "box_id": u, "path": "/tmp/x", "hunks": []any{map[string]any{"before": "", "after": "new"}}}, false},
		{"box_file_read", map[string]any{"mode": "preview", "box_id": u, "path": "/tmp/x", "hunks": []any{map[string]any{"before": "old", "after": "new", "path": "/tmp/y"}}}, false},
		{"box_file_read", map[string]any{"mode": "preview", "box_id": u, "path": "/tmp/x", "hunks": []any{map[string]any{"before": "old", "after": "new"}}, "offset": 0}, false},
		{"box_file_read", map[string]any{"mode": "preview", "box_id": u, "path": "/tmp/x", "hunks": []any{map[string]any{"before": "old", "after": "old"}}}, false},
		{"box_file_read", map[string]any{"mode": "digest", "box_id": u, "path": "/tmp/x", "byte_budget": 10}, true},
		{"box_file_read", map[string]any{"mode": "bytes", "box_id": u, "path": "/tmp/x", "length": 0}, false},
		{"box_file_read", map[string]any{"mode": "text", "box_id": u, "path": "/tmp/x", "offset": -1}, false},
		{"box_file_read", map[string]any{"mode": "lines", "box_id": u, "path": "/tmp/x", "start_line": 0}, false},
		{"box_file_read", map[string]any{"mode": "head", "box_id": u, "path": "/tmp/x", "offset": 0}, false},
		{"box_file_read", map[string]any{"mode": "tail", "box_id": u, "path": "/tmp/x", "line_count": 101}, false},
		{"box_file_read", map[string]any{"mode": "batch_read", "box_id": u, "paths": []string{}}, false},
		{"box_file_read", map[string]any{"mode": "batch_read", "box_id": u, "paths": []string{"/tmp/a"}, "path": ""}, false},
		{"box_file_read", map[string]any{"mode": "digest", "box_id": u, "path": "/tmp/x", "byte_budget": 0}, false},
		{"box_file_search", map[string]any{"mode": "regex", "box_id": u, "path": "/tmp", "query": "^hello"}, true},
		{"box_file_search", map[string]any{"mode": "filename", "box_id": u, "path": "/tmp", "query": "x"}, true},
		{"box_file_search", map[string]any{"mode": "regex", "box_id": u, "path": "/tmp", "query": "["}, false},
		{"box_file_search", map[string]any{"mode": "text", "box_id": u, "path": "/tmp", "query": "", "limit": 1}, false},
		{"box_file_search", map[string]any{"mode": "filename", "box_id": u, "path": "/tmp", "query": "x", "limit": 101}, false},
		{"box_file_apply", map[string]any{"mode": "mkdir", "box_id": u, "path": "/tmp/x", "idempotency_key": k}, true},
		{"box_file_apply", map[string]any{"mode": "mkdir", "box_id": u, "path": "/tmp/x", "idempotency_key": k, "content_base64": ""}, false},
		{"box_file_apply", map[string]any{"mode": "batch_create", "box_id": u, "idempotency_key": k, "items": []any{map[string]any{"mode": "mkdir", "path": "/tmp/x"}, map[string]any{"mode": "create", "path": "/tmp/x/y", "content_base64": "YQ=="}}}, true},
		{"box_file_apply", map[string]any{"mode": "batch_create", "box_id": u, "idempotency_key": k, "items": []any{map[string]any{"mode": "mkdir", "path": "/tmp/x", "content_base64": ""}}}, false},
		{"box_file_apply", map[string]any{"mode": "batch_create", "box_id": u, "idempotency_key": k, "items": []any{map[string]any{"mode": "create", "path": "/tmp/x", "host_path": "/tmp/y"}}}, false},
		{"box_file_apply", map[string]any{"mode": "create", "box_id": u, "path": "/tmp/x", "idempotency_key": k, "content_text": "", "permissions": 0}, true},
		{"box_file_apply", map[string]any{"mode": "create", "box_id": u, "path": "/tmp/x", "idempotency_key": k, "content_text": "", "content_base64": ""}, false},
		{"box_file_apply", map[string]any{"mode": "create", "box_id": u, "path": "/tmp/x", "idempotency_key": k, "permissions": 512}, false},
		{"box_file_apply", map[string]any{"mode": "batch_create", "box_id": u, "idempotency_key": k, "items": []any{map[string]any{"mode": "create", "path": "/tmp/x", "content_text": "hi", "permissions": 384}}}, true},
		{"box_file_read", map[string]any{"mode": "bytes", "box_id": u, "path": "/tmp/x", "format": "text"}, true},
		{"box_file_read", map[string]any{"mode": "text", "box_id": u, "path": "/tmp/x", "format": "base64"}, false},
		{"box_file_search", map[string]any{"mode": "text", "box_id": u, "path": "/tmp", "query": "hi", "include": []string{"*.txt"}, "exclude": []string{"skip.txt"}, "min_size": 0, "max_size": 10, "type": "file"}, true},
		{"box_file_search", map[string]any{"mode": "text", "box_id": u, "path": "/tmp", "query": "hi", "include": []string{"["}}, false},
		{"box_file_search", map[string]any{"mode": "filename", "box_id": u, "path": "/tmp", "query": "hi", "min_size": 2, "max_size": 1}, false},
		{"artifact_apply", map[string]any{"action": "from_file", "source_box_id": u, "source_path": "/tmp/x", "idempotency_key": k}, true},
		{"artifact_apply", map[string]any{"action": "from_file", "source_box_id": u, "source_path": "/tmp/x", "idempotency_key": k, "size": 0}, false},
	}
	// Each list/search branch accepts only a top-level boolean preference.
	// Valid calls reach the normal ownership refusal; invalid types must
	// be rejected before any native lookup.
	for _, tc := range append([]example(nil), cases...) {
		if !tc.valid || (tc.name != "box_file_list" && tc.name != "box_file_search") {
			continue
		}
		for _, v := range []any{false, true, "true", 1, nil} {
			args := map[string]any{}
			for k, value := range tc.args {
				args[k] = value
			}
			args["include_resource_links"] = v
			_, valid := v.(bool)
			cases = append(cases, example{tc.name, args, valid})
		}
	}
	for _, tc := range cases {
		r, e := ses.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if e != nil {
			if tc.valid {
				t.Fatalf("valid mode %v transport %v", tc.args, e)
			}
			continue
		}
		if r == nil || !r.IsError {
			t.Fatalf("unexpected effect/response for nonexistent box %v: %+v", tc.args, r)
		}
		b, e := json.Marshal(r.Meta["io.boxweave.error"])
		if e != nil {
			t.Fatal(e)
		}
		var f struct {
			Code string `json:"code"`
		}
		if e = json.Unmarshal(b, &f); e != nil {
			t.Fatal(e)
		}
		if tc.valid && f.Code != "BOX_NOT_FOUND_OR_NOT_OWNED" {
			t.Fatalf("valid shape not reaching owned preflight %v: %s", tc.args, b)
		}
		if !tc.valid && f.Code != "INVALID_INPUT" {
			t.Fatalf("invalid shape not rejected %v: %s", tc.args, b)
		}
	}
	// A valid mixed batch has per-item failures for absent owned identities,
	// not a schema rejection, and never reveals a foreign Box.
	mixed, err := ses.CallTool(ctx, &mcp.CallToolParams{Name: "box_file_read", Arguments: map[string]any{
		"include_resource_links": true, "mode": "batch", "items": []any{map[string]any{"mode": "text", "uri": uri}, map[string]any{"mode": "lines", "box_id": u, "path": "/tmp/x", "first_line": 1, "line_count": 2}},
	}})
	if err != nil || mixed == nil || mixed.IsError {
		t.Fatalf("valid mixed batch not accepted: %+v %v", mixed, err)
	}
	raw, err := json.Marshal(mixed.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Complete bool
		Items    []struct {
			Index int
			Error string
		}
	}
	if err = json.Unmarshal(raw, &out); err != nil || out.Complete || len(out.Items) != 2 || out.Items[0].Index != 0 || out.Items[1].Index != 1 || out.Items[0].Error != "FILE_UNAVAILABLE" || out.Items[1].Error != "FILE_UNAVAILABLE" {
		t.Fatalf("unexpected batch outcome: %s %v", raw, err)
	}
}

func TestP3BatchAggregateAndIntent(t *testing.T) {
	a := base64.StdEncoding.EncodeToString(make([]byte, native.MaxGuestFileBytes))
	items := []fileApplyItem{{Mode: "mkdir", Path: "/tmp/d"}, {Mode: "create", Path: "/tmp/d/f", ContentBase64: a}}
	intent, data, e := prepareFileBatch(items)
	if e != nil {
		t.Fatal(e)
	}
	if len(data[1]) != native.MaxGuestFileBytes || intent[1].Bytes != len(data[1]) || len(intent[1].SHA256) != 64 {
		t.Fatal("incorrect intent")
	}
	raw, _ := json.Marshal(intent)
	if strings.Contains(string(raw), a) {
		t.Fatal("raw bytes in intent")
	}
	items = append(items, fileApplyItem{Mode: "create", Path: "/tmp/d/extra", ContentBase64: "YQ=="})
	if _, _, e = prepareFileBatch(items); e == nil {
		t.Fatal("aggregate limit ignored")
	}
}
func TestP3SearchEncodedResponseBound(t *testing.T) {
	w := fileWalk{limit: 100, rows: []workflowMap{}}
	for i := 0; i < 100; i++ {
		if !w.appendRow(workflowMap{"path": "x", "text": strings.Repeat("<", 65536)}, nil) {
			break
		}
	}
	if w.reason != "response_budget" || len(w.rows) >= 100 || w.wire > (512<<10)-8192 {
		t.Fatalf("wire budget: %d %s", w.wire, w.reason)
	}
}

func TestP3ReadPageAndPreviewCoverage(t *testing.T) {
	data := []byte("old\r\n")
	page := native.GuestFilePage{Data: data, Size: int64(len(data)), Ended: true, WholeFile: true, PageSHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	out := workflowMap{}
	if err := addReadPageFields(out, page, true); err != nil || out["text"] != "old\r\n" || out["covered_bytes"] != len(data) {
		t.Fatalf("text page: %+v %v", out, err)
	}
	if out["complete"] != true {
		t.Fatal("whole text not marked complete")
	}
	if _, ok := out["data_base64"]; ok {
		t.Fatal("text page duplicated base64")
	}
	out = workflowMap{}
	if err := addReadPageFields(out, page, false); err != nil || out["data_base64"] != base64.StdEncoding.EncodeToString(data) {
		t.Fatalf("bytes page: %+v %v", out, err)
	}
	hunks := []literalPreviewHunk{{Before: "old", After: "new"}}
	preview, err := previewReadPage(page, hunks)
	if err != nil || preview.BaseSHA256 != page.PageSHA256 || preview.ProposedSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("new\r\n"))) || string(page.Data) != "old\r\n" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	partial := page
	partial.WholeFile = false
	if _, err := previewReadPage(partial, hunks); err == nil {
		t.Fatal("partial preview accepted")
	}
	bad := page
	bad.PageSHA256 = strings.Repeat("0", 64)
	if _, err := previewReadPage(bad, hunks); err == nil {
		t.Fatal("unverified digest accepted")
	}
	bad.Data = []byte{0xff}
	if err := addReadPageFields(workflowMap{}, bad, true); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
}
