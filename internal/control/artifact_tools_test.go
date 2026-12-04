package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/state"
)

func TestArtifactMCPRoundTrip(t *testing.T) {
	st, ts, token, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "p4-artifact-test", Version: "1"}, nil)
	sess, e := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: token}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer sess.Close()
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if e != nil || r == nil || r.IsError {
			t.Fatalf("%s: %+v %v", name, r, e)
		}
		for _, c := range r.Content {
			if _, ok := c.(*mcp.ResourceLink); ok {
				t.Fatal("artifact response must not attach redundant file links")
			}
		}
		return r
	}
	decode := func(r *mcp.CallToolResult, v any) {
		t.Helper()
		b, e := json.Marshal(r.StructuredContent)
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, v); e != nil {
			t.Fatal(e)
		}
	}
	apply := func(args map[string]any) state.Receipt {
		t.Helper()
		var r state.Receipt
		decode(call("artifact_apply", args), &r)
		if r.ID == "" {
			t.Fatal("no original")
		}
		for {
			got, e := st.Get(ctx, r.ID)
			if e != nil {
				t.Fatal(e)
			}
			switch got.State {
			case "SUCCEEDED":
				return r
			case "FAILED", "UNKNOWN", "CANCELLED":
				t.Fatalf("artifact original: %+v", got)
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	data := bytes.Repeat([]byte("artifact fixture"), 10000)
	h := sha256.Sum256(data)
	digest := hex.EncodeToString(h[:])
	begin := map[string]any{"action": "begin", "kind": "instance_backup", "size": len(data), "sha256": digest, "idempotency_key": "p4-artifact-mcp-begin"}
	id := apply(begin).ID
	if r := apply(begin); !r.Duplicate || r.ID != id {
		t.Fatal("begin replay mismatch")
	}
	chunk := map[string]any{"action": "chunk", "artifact_id": id, "offset": 0, "size": len(data), "sha256": digest, "content_base64": base64.StdEncoding.EncodeToString(data), "idempotency_key": "p4-artifact-mcp-chunk"}
	bad := map[string]any{}
	for k, v := range chunk {
		bad[k] = v
	}
	bad["sha256"] = "0000000000000000000000000000000000000000000000000000000000000000"
	if r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: "artifact_apply", Arguments: bad}); e == nil && r != nil && !r.IsError {
		t.Fatal("bad digest accepted")
	}
	c := apply(chunk)
	if r := apply(chunk); !r.Duplicate || r.ID != c.ID {
		t.Fatal("chunk replay mismatch")
	}
	apply(map[string]any{"action": "commit", "artifact_id": id, "idempotency_key": "p4-artifact-mcp-commit"})
	var out artifactReadResult
	decode(call("artifact_read", map[string]any{"mode": "detail", "artifact_id": id}), &out)
	if len(out.Artifacts) != 1 || out.Artifacts[0].State != "SEALED" {
		t.Fatal("not sealed", out)
	}
	var got []byte
	var offset int64
	for {
		out = artifactReadResult{}
		decode(call("artifact_read", map[string]any{"mode": "read", "artifact_id": id, "offset": offset}), &out)
		if out.Range == nil {
			t.Fatal("no range")
		}
		page, e := base64.StdEncoding.Strict().DecodeString(out.Range.ContentBase64)
		if e != nil {
			t.Fatal(e)
		}
		ph := sha256.Sum256(page)
		if hex.EncodeToString(ph[:]) != out.Range.SHA256 || out.Range.Offset != offset || out.Range.NextOffset != offset+int64(len(page)) {
			t.Fatal("range evidence mismatch")
		}
		got = append(got, page...)
		if out.Range.EOF {
			break
		}
		if out.Range.NextOffset <= offset {
			t.Fatal("stuck range")
		}
		offset = out.Range.NextOffset
	}
	if !bytes.Equal(got, data) {
		t.Fatal("range bytes mismatch")
	}
	apply(map[string]any{"action": "delete", "artifact_id": id, "idempotency_key": "p4-artifact-mcp-delete"})
	if r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: "artifact_read", Arguments: map[string]any{"mode": "detail", "artifact_id": id}}); e == nil && r != nil && !r.IsError {
		t.Fatal("deleted artifact exposed")
	}
}
