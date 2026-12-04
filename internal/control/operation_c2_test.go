package control

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/state"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestC2BatchAndResourceWire(t *testing.T) {
	st, srv, raw, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tok, e := st.VerifyToken(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	box := "a1234567-1234-4234-8234-123456789abc"
	rec, e := st.AdmitScoped(ctx, state.Admission{Layer: testScopedProject, ActorID: tok.ID, TokenID: tok.ID, Key: "c2-batch-wire-0001", RequestID: "batch", Action: "box_exec", BoxUUID: box, Incarnation: box, SafeIntent: []byte("{}")})
	if e != nil {
		t.Fatal(e)
	}
	foreign, e := st.AdmitScoped(ctx, state.Admission{Layer: "foreign", ActorID: tok.ID, TokenID: tok.ID, Key: "c2-batch-wire-0002", RequestID: "batch", Action: "box_exec", BoxUUID: "b1234567-1234-4234-8234-123456789abc", Incarnation: "b1234567-1234-4234-8234-123456789abc", SafeIntent: []byte("{}")})
	if e != nil {
		t.Fatal(e)
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "c2-wire", Version: "1"}, nil)
	sess, e := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: raw}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer sess.Close()
	call := func(name string, args map[string]any) []byte {
		t.Helper()
		r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if e != nil || r == nil || r.IsError {
			t.Fatalf("%s %+v %v", name, r, e)
		}
		b, e := json.Marshal(r.StructuredContent)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	var out operationGetResult
	if e = json.Unmarshal(call("operation_get", map[string]any{"operation_ids": []string{rec.ID, foreign.ID, strings.Repeat("e", 32)}, "sections": []string{"receipt"}}), &out); e != nil {
		t.Fatal(e)
	}
	if len(out.Items) != 3 || out.Items[0].Status != "FOUND" || out.Items[0].Result == nil || out.Items[0].Result.Operation == nil || out.Items[0].Result.Diagnostic != nil || len(out.Items[0].Result.Operation.Resources) != 1 || out.Items[1].Status != "NOT_FOUND_OR_NOT_AUTHORIZED" || out.Items[2].Status != out.Items[1].Status {
		t.Fatalf("batch %+v", out.Items)
	}
	got := string(call("operation_list", map[string]any{"box_id": box}))
	if !strings.Contains(got, rec.ID) || strings.Contains(got, foreign.ID) {
		t.Fatal(got)
	}
	for _, args := range []map[string]any{{"operation_ids": []string{rec.ID, rec.ID}}, {"operation_id": rec.ID, "operation_ids": []string{rec.ID}}, {"operation_id": rec.ID, "sections": []string{"other"}}} {
		r, e := sess.CallTool(ctx, &mcp.CallToolParams{Name: "operation_get", Arguments: args})
		if e == nil && r != nil && !r.IsError {
			t.Fatalf("accepted invalid %v", args)
		}
	}
}
