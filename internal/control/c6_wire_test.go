package control

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestC6StrictWireAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	addStrictTool(server, &mcp.Tool{Name: "volume_apply"}, func(_ context.Context, _ *mcp.CallToolRequest, in volumeApplyInput) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"action": in.Action, "snapshot_id": in.SnapshotID, "readonly": in.ReadOnly, "expires_at": in.ExpiresAt, "description": in.Description}, nil
	})
	addStrictTool(server, &mcp.Tool{Name: "box_snapshot_apply"}, func(_ context.Context, _ *mcp.CallToolRequest, in snapshotApplyInput) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"expires_at": in.ExpiresAt}, nil
	})
	addStrictTool(server, &mcp.Tool{Name: "volume_list"}, func(_ context.Context, _ *mcp.CallToolRequest, in volumeListInput) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"mode": in.Mode}, nil
	})
	addStrictTool(server, &mcp.Tool{Name: "box_start"}, func(_ context.Context, _ *mcp.CallToolRequest, in startBoxInput) (*mcp.CallToolResult, map[string]any, error) {
		out := map[string]any{}
		if in.Mode != nil {
			out["mode"] = *in.Mode
		}
		return nil, out, nil
	})
	ct, st := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	const id = "00000000000000000000000000000001"
	const key = "test-c6-wire-admission"
	for _, tc := range []struct {
		tool  string
		args  map[string]any
		field string
		want  any
	}{
		{"volume_apply", map[string]any{"action": "snapshot_create", "volume_id": id, "idempotency_key": key}, "action", "snapshot_create"},
		{"volume_apply", map[string]any{"action": "snapshot_restore", "volume_id": id, "snapshot_id": id, "idempotency_key": key}, "snapshot_id", id},
		{"volume_apply", map[string]any{"action": "snapshot_delete", "volume_id": id, "snapshot_id": id, "idempotency_key": key}, "action", "snapshot_delete"},
		{"volume_apply", map[string]any{"action": "update", "volume_id": id, "description": "", "idempotency_key": key}, "action", "update"},
		{"volume_apply", map[string]any{"action": "snapshot_update", "volume_id": id, "snapshot_id": id, "expires_at": "2027-12-01T00:00:00Z", "idempotency_key": key}, "expires_at", "2027-12-01T00:00:00Z"},
		{"box_snapshot_apply", map[string]any{"action": "update", "box_id": id, "snapshot_id": id, "expires_at": "2027-12-01T00:00:00Z", "idempotency_key": key}, "expires_at", "2027-12-01T00:00:00Z"},
		{"volume_apply", map[string]any{"action": "attach", "volume_id": id, "box_id": id, "path": "/mnt/data", "readonly": true, "idempotency_key": key}, "readonly", true},
		{"volume_list", map[string]any{"mode": "snapshots", "volume_id": id}, "mode", "snapshots"},
		{"box_start", map[string]any{"box_id": id, "idempotency_key": key, "mode": "restart"}, "mode", "restart"},
		{"box_start", map[string]any{"box_id": id, "idempotency_key": key}, "mode", nil},
	} {
		res, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if e != nil || res == nil || res.IsError {
			t.Fatalf("%s %v rejected at SDK boundary: %v %+v", tc.tool, tc.args, e, res)
		}
		got, ok := res.StructuredContent.(map[string]any)
		if !ok || got[tc.field] != tc.want {
			t.Fatalf("handler did not receive %s: %+v", tc.field, res.StructuredContent)
		}
	}
	res, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: "volume_apply", Arguments: map[string]any{"action": "unrecognized", "idempotency_key": key}})
	if e == nil && (res == nil || !res.IsError) {
		t.Fatal("unknown action accepted")
	}
}
