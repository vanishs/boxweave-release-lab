package control

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/state"
)

func TestTransferMCPBlockedReasonAndOriginalReplay(t *testing.T) {
	st, ts, raw, other := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tok, e := st.VerifyToken(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	const uuid = "00000000-0000-4000-8000-000000000021"
	p1bSeedScopedCreate(t, ctx, st, tok, testScopedProject, "incusbr-1001", "p5-transfer", uuid, "02:16:3e:00:00:21", "10.243.18.21", "fd43:18::21", "p5-scoped-fixture-create")
	box, e := st.OwnedBox(ctx, testScopedProject, uuid)
	if e != nil {
		t.Fatal(e)
	}
	a := state.Admission{Layer: testScopedProject, ActorID: tok.ActorID, TokenID: tok.ID, Key: "p5-http-begin-original", RequestID: "p5-http"}
	data := []byte("bounded fixture")
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	begin, e := st.AdmitFileTransfer(ctx, a, state.TransferRequest{Mode: "begin", Destination: state.TransferRef{BoxID: uuid, Path: "/tmp/p5-test"}, Size: int64(len(data)), SHA256: hash}, state.OwnedBox{}, box)
	if e != nil {
		t.Fatal(e)
	}
	if e = (state.Worker{Store: st}).SubmitFileTransfer(begin.ID, nil, nil, nil); e != nil {
		t.Fatal(e)
	}
	for {
		begin, e = st.Get(ctx, begin.ID)
		if e != nil {
			t.Fatal(e)
		}
		if begin.State == "SUCCEEDED" {
			break
		}
		if begin.State != "ADMITTED" && begin.State != "DISPATCHING" {
			t.Fatal(begin)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	a.Key = "p5-http-chunk-original"
	req := state.TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: int64(len(data)), SHA256: hash}
	pending, e := st.AdmitFileTransfer(ctx, a, req, state.OwnedBox{}, box)
	if e != nil {
		t.Fatal(e)
	}
	connect := func(token string) *mcp.ClientSession {
		t.Helper()
		ses, e := activityMCPClient(ctx, ts.URL, &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: token}})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { ses.Close() })
		return ses
	}
	ses := connect(other)
	got, e := ses.CallTool(ctx, &mcp.CallToolParams{Name: "operation_get", Arguments: map[string]any{"operation_id": begin.ID}})
	if e != nil || got == nil || got.IsError {
		t.Fatal(got, e)
	}
	b, e := json.Marshal(got.StructuredContent)
	if e != nil {
		t.Fatal(e)
	}
	var out operationGetResult
	if e = json.Unmarshal(b, &out); e != nil || out.TransferProgress == nil || out.TransferProgress.BlockedReason != "RANGE_PENDING" || out.TransferProgress.NextRange != nil || out.TransferProgress.PendingRange.OperationID != pending.ID || out.Operation.ID != begin.ID {
		t.Fatal(string(b), e)
	}
	owner := connect(raw)
	args := map[string]any{"mode": "chunk", "transfer_id": begin.ID, "offset": 0, "content_base64": base64.StdEncoding.EncodeToString(data), "sha256": hash, "idempotency_key": a.Key}
	got, e = owner.CallTool(ctx, &mcp.CallToolParams{Name: "box_file_transfer", Arguments: args})
	if e != nil || got == nil || got.IsError {
		t.Fatal(got, e)
	}
	b, e = json.Marshal(got.StructuredContent)
	if e != nil {
		t.Fatal(e)
	}
	var replay state.Receipt
	if e = json.Unmarshal(b, &replay); e != nil || replay.ID != pending.ID || !replay.Duplicate {
		t.Fatal(string(b), e)
	}
	args["content_base64"] = "YQ=="
	got, e = owner.CallTool(ctx, &mcp.CallToolParams{Name: "box_file_transfer", Arguments: args})
	if e == nil && got != nil && !got.IsError {
		t.Fatal("bad bytes accepted")
	}
	still, e := st.Get(ctx, pending.ID)
	if e != nil || still.State != "ADMITTED" {
		t.Fatal(still, e)
	}
}
