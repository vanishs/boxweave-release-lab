package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/peerscope"
	"github.com/vanishs/boxweave/internal/state"
)

func TestPR211HTTPReviewedDiscardHandoffAndResume(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	st, e := state.Open(filepath.Join(dir, "ledger.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	raw, tok, e := st.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	project, bridge := "user-1001", "incusbr-1001"
	in := state.ScopedCreateIntent{Schema: 2, Project: project, Bridge: bridge, Name: "reviewed-alpha", CPU: 1, MemoryMiB: 1024, DiskGiB: 10, Options: json.RawMessage("{}")}
	payload, _ := json.Marshal(in)
	original, e := st.AdmitScoped(ctx, state.Admission{Layer: project, ActorID: tok.ID, TokenID: tok.ID, Key: "pr211-http-create-original", RequestID: "fixture", Action: "box_create", ResourceKey: "box:" + in.Name, SafeIntent: payload})
	if e != nil {
		t.Fatal(e)
	}
	if e = st.Claim(ctx, original.ID); e != nil {
		t.Fatal(e)
	}
	pin := state.VerifiedCreateBinding{Bridge: bridge, ACL: peerscope.QuarantineACL, MAC: "02:16:3e:11:22:33", IPv4: "10.243.18.11", IPv6: "fd43:18::11"}
	if ok, e := st.StageCreateBinding(ctx, original.ID, project, in.Name, pin); e != nil || !ok {
		t.Fatal(ok, e)
	}
	if e = st.NativeAck(ctx, original.ID, "fixture-native-create"); e != nil {
		t.Fatal(e)
	}
	if e = st.Unknown(ctx, original.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
		t.Fatal(e)
	}
	srv := &Service{Store: st, Native: native.Reader{Socket: filepath.Join(dir, "absent-incus.socket"), Project: project}, BuildVersion: "pr211-test", BuildCommit: "test-commit", Listener: "127.0.0.1:18650"}
	var calls atomic.Int32
	entered := make(chan state.Receipt, 2)
	release := make(chan struct{})
	srv.reviewedDiscardCall = func(c context.Context, r state.RecoveryRequest, rec state.Receipt) (state.RecoveryRecord, error) {
		// This seam replaces ONLY the real Root transport. The official
		// HTTP MCP handler, durable admission, request exit handoff,
		// duplicate suppression and uncertain receipt are exercised.
		if r.OriginalID != original.ID || r.ActorID != tok.ID || r.TokenID != tok.ID || r.DiscardReviewSHA256 != strings.Repeat("a", 64) {
			return state.RecoveryRecord{}, errors.New("wrong admitted tuple")
		}
		got, e := st.Get(c, rec.ID)
		if e != nil || got.TrackingID != rec.TrackingID {
			return state.RecoveryRecord{}, errors.New("receipt not durable")
		}
		n := calls.Add(1)
		entered <- got
		if n == 1 {
			select {
			case <-release:
			case <-c.Done():
			}
			return state.RecoveryRecord{}, errors.New("simulated lost Root response")
		}
		return state.RecoveryRecord{}, state.PreDispatchError{Class: "DISCARD_REVIEW_CHANGED"}
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	s, e := activityMCPClient(ctx, ts.URL, &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: raw}})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	args := map[string]any{"mode": "discard_create_apply", "operation_id": original.ID, "review_sha256": strings.Repeat("a", 64), "idempotency_key": "pr211-http-discard-key"}
	call := func() map[string]any {
		t.Helper()
		v, e := s.CallTool(ctx, &mcp.CallToolParams{Name: "operation_recover", Arguments: args})
		if e != nil || v == nil || v.IsError {
			t.Fatalf("reviewed MCP call refused: %+v %v", v, e)
		}
		return b4MCPData(t, v, e)["reviewed_attempt"].(map[string]any)
	}
	first := call()
	id := first["operation_id"].(string)
	select {
	case got := <-entered:
		if got.ID != id || got.State != "DISPATCHING" {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal("HTTP request did not hand off")
	}
	dup := call()
	if dup["operation_id"] != id || dup["duplicate"] != true {
		t.Fatal(dup)
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate dispatch")
	}
	close(release)
	wait := func(want string) state.Receipt {
		t.Helper()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			v, e := st.Get(ctx, id)
			if e != nil {
				t.Fatal(e)
			}
			if v.State == want {
				return v
			}
			select {
			case <-ctx.Done():
				t.Fatalf("state %s, want %s", v.State, want)
			case <-tick.C:
			}
		}
	}
	wait("UNKNOWN")
	navigation, e := st.ReadRecoveryNavigation(ctx, project, id)
	if e != nil || navigation.Original == nil || navigation.Original.OriginalID != original.ID || navigation.NextAction.Mode != "discard_create_apply" {
		t.Fatal(navigation, e)
	}
	// Allow the worker to release its in-process single-flight slot.
	for {
		if _, busy := srv.reviewedDiscardInFlight.Load(id); !busy {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker did not release")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if resumed := call(); resumed["operation_id"] != id || resumed["duplicate"] != true {
		t.Fatal(resumed)
	}
	select {
	case got := <-entered:
		if got.ID != id || got.State != "UNKNOWN" {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal("resume did not hand off")
	}
	if got := wait("FAILED"); got.ErrorClass != "DISCARD_REVIEW_CHANGED" {
		t.Fatal(got)
	}
	final := call()
	if final["operation_id"] != id || final["state"] != "FAILED" {
		t.Fatal(final)
	}
	if calls.Load() != 2 {
		t.Fatal("terminal replay dispatched")
	}
	got, e := st.Get(ctx, original.ID)
	if e != nil || got.State != "UNKNOWN" || got.NativeOperationID != "fixture-native-create" {
		t.Fatal(got, e)
	}
}

func TestPR211HTTPReviewedProjectRepairHandoffAndResume(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	st, e := state.Open(filepath.Join(dir, "ledger.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	raw, tok, e := st.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	project := "user-1001"
	srv := &Service{Store: st, Native: native.Reader{Socket: filepath.Join(dir, "absent-incus.socket"), Project: project}, BuildVersion: "pr211-test", BuildCommit: "test-commit", Listener: "127.0.0.1:18650"}
	var calls atomic.Int32
	entered := make(chan state.Receipt, 2)
	release := make(chan struct{})
	srv.reviewedProjectCall = func(c context.Context, r state.ProjectRepairRequest, rec state.Receipt) (install.ReviewedProjectRepairResult, error) {
		if r.Layer != project || r.ActorID != tok.ID || r.TokenID != tok.ID || r.ReviewSHA256 != strings.Repeat("a", 64) {
			return install.ReviewedProjectRepairResult{}, errors.New("wrong reviewed request")
		}
		got, e := st.Get(c, rec.ID)
		if e != nil || got.TrackingID != rec.TrackingID {
			return install.ReviewedProjectRepairResult{}, errors.New("no durable receipt")
		}
		n := calls.Add(1)
		entered <- got
		if n == 1 {
			select {
			case <-release:
			case <-c.Done():
			}
			return install.ReviewedProjectRepairResult{}, errors.New("simulated lost Root reply")
		}
		return install.ReviewedProjectRepairResult{ReceiptID: rec.ID, TrackingID: rec.TrackingID, ReviewSHA256: r.ReviewSHA256, EvidenceSHA256: strings.Repeat("b", 64)}, nil
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	s, e := activityMCPClient(ctx, ts.URL, &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: raw}})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	args := map[string]any{"mode": "project_repair_apply", "operation_id": "", "review_sha256": strings.Repeat("a", 64), "idempotency_key": "pr211-http-project-repair-key"}
	for _, bad := range []map[string]any{
		{"mode": "project_repair_apply", "operation_id": "", "review_sha256": strings.Repeat("a", 64)},
		{"mode": "project_repair_apply", "operation_id": strings.Repeat("a", 32), "review_sha256": strings.Repeat("a", 64), "idempotency_key": "pr211-wrong-operation-id"},
		{"mode": "project_repair_apply", "operation_id": "", "review_sha256": strings.Repeat("a", 64), "idempotency_key": "pr211-arbitrary-project", "project": "foreign"},
	} {
		v, e := s.CallTool(ctx, &mcp.CallToolParams{Name: "operation_recover", Arguments: bad})
		if e == nil && v != nil && !v.IsError {
			t.Fatal("unsafe reviewed repair accepted", bad)
		}
	}
	call := func() map[string]any {
		t.Helper()
		v, e := s.CallTool(ctx, &mcp.CallToolParams{Name: "operation_recover", Arguments: args})
		if e != nil || v == nil || v.IsError {
			t.Fatalf("reviewed repair refused: %+v %v", v, e)
		}
		return b4MCPData(t, v, e)["reviewed_attempt"].(map[string]any)
	}
	first := call()
	id := first["operation_id"].(string)
	select {
	case got := <-entered:
		if got.ID != id || got.State != "DISPATCHING" {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal("no HTTP handoff")
	}
	if dup := call(); dup["operation_id"] != id || dup["duplicate"] != true {
		t.Fatal(dup)
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate effect")
	}
	close(release)
	wait := func(want string) state.Receipt {
		t.Helper()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			v, e := st.Get(ctx, id)
			if e != nil {
				t.Fatal(e)
			}
			if v.State == want {
				if _, busy := srv.reviewedDiscardInFlight.Load(id); !busy {
					return v
				}
			}
			select {
			case <-ctx.Done():
				t.Fatalf("state %s, want %s", v.State, want)
			case <-tick.C:
			}
		}
	}
	wait("UNKNOWN")
	if resumed := call(); resumed["operation_id"] != id || resumed["duplicate"] != true {
		t.Fatal(resumed)
	}
	select {
	case got := <-entered:
		if got.ID != id || got.State != "UNKNOWN" {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal("no resume handoff")
	}
	if got := wait("SUCCEEDED"); got.NativeOperationID != "" {
		t.Fatal("invented native receipt", got)
	}
	if final := call(); final["operation_id"] != id || final["state"] != "SUCCEEDED" || final["duplicate"] != true {
		t.Fatal(final)
	}
	if calls.Load() != 2 {
		t.Fatal("terminal replay dispatched")
	}
}
