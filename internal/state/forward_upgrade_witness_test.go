package state

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestForwardWitnessLogicalStateAndCredentialContinuity(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ledger.sqlite")
	read := func() string {
		t.Helper()
		s, err := OpenDiagnosticSnapshot(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		v, err := s.ForwardUpgradeDigest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(v) != 64 {
			t.Fatal("missing state witness")
		}
		return v
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	before := read()
	if read() != before {
		t.Fatal("cold read changed witness")
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.IssueToken(ctx, time.Hour); err != nil {
		s.Close()
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after == before || read() != after {
		t.Fatal("credential row was not bound or witness unstable")
	}
}

func TestForwardWitnessRetainsExactUnknownCreate(t *testing.T) {
	ctx := context.Background()
	s, orig, in, _ := p1CreateFixture(t, true)
	if err := s.Unknown(ctx, orig.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := readDiscardCreateTx(ctx, tx, in.Project, in.Bridge, orig.ID, "")
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	// The fixture is isolated; exercise the same logical read transaction
	// directly. The installed coordinator always supplies a private snapshot.
	snap := &DiagnosticSnapshot{store: s}
	if _, err = snap.ForwardUpgradeDigest(ctx); err == nil {
		t.Fatal("ordinary upgrade accepted UNKNOWN")
	}
	read := func() (string, error) {
		return snap.ForwardUpgradeDigestRetainingCreate(ctx, in.Project, in.Bridge, orig.ID, proof.OriginalSHA256)
	}
	first, err := read()
	if err != nil || len(first) != 64 {
		t.Fatal(first, err)
	}
	if _, err = snap.ForwardUpgradeDigestRetainingCreate(ctx, in.Project, in.Bridge, orig.ID, strings.Repeat("a", 64)); err == nil {
		t.Fatal("wrong proof accepted")
	}
	second, err := read()
	if err != nil || second != first {
		t.Fatal("witness changed", second, err)
	}
	p1AssertOriginal(t, s, orig.ID, "UNKNOWN", proof.Original.NativeID)
}

func TestForwardWitnessReadinessTimeoutTerminal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "ledger.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, tok, err := s.IssueToken(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	box := "11111111-1111-4111-8111-111111111111"
	if err = s.RegisterOwnedBox(ctx, box, "user-1001", "bw-ready", box); err != nil {
		t.Fatal(err)
	}
	intent, err := NormalizeReadinessIntent(ReadinessIntent{BoxID: box, Checks: []string{"running"}, TimeoutSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		t.Fatal(err)
	}
	snap := &DiagnosticSnapshot{store: s}
	before, err := snap.ForwardUpgradeDigest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.AdmitScoped(ctx, Admission{Layer: "user-1001", ActorID: tok.ID, TokenID: tok.ID, Key: "forward-timeout-regression-key", Action: ReadinessAction, BoxUUID: box, Incarnation: box, ResourceKey: "box:bw-ready", SafeIntent: raw, RequestID: "fixture"})
	if err != nil || r.State != "OBSERVING" {
		t.Fatal(r, err)
	}
	if _, err = snap.ForwardUpgradeDigest(ctx); err == nil {
		t.Fatal("active readiness observation accepted")
	}
	if err = s.SaveReadiness(ctx, r.ID, "OBSERVING", "TIMED_OUT", "READINESS_DEADLINE_ELAPSED", NewReadinessSample(intent)); err != nil {
		t.Fatal(err)
	}
	after, err := snap.ForwardUpgradeDigest(ctx)
	if err != nil || len(after) != 64 || after == before {
		t.Fatal("terminal timeout must be retained in witness", after, err)
	}
	rec, err := s.Get(ctx, r.ID)
	if err != nil || rec.State != "TIMED_OUT" {
		t.Fatal("original timeout changed", rec, err)
	}
}

func TestForwardPersistentBlockersIndependentDomains(t *testing.T) {
	ctx := context.Background()
	s, op, _, _, _ := setupS2ExecGCTest(t)
	now := time.Now()
	// Age only the isolated fixture, then use the production GC admission.
	if _, err := s.db.ExecContext(ctx, "UPDATE exec_outputs SET observed_at=? WHERE operation_id=?", now.Add(-8*24*time.Hour).UnixNano(), op); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PrepareExecGC(ctx, op, "stdout", now); err != nil {
		t.Fatal(err)
	}
	_, tok, err := s.IssueToken(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	uuid := "11111111-1111-4111-8111-111111111111"
	if err = s.RegisterOwnedBox(ctx, uuid, "L0", "bw-transfer-test", uuid); err != nil {
		t.Fatal(err)
	}
	b, err := s.OwnedBox(ctx, "L0", uuid)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("fixture")
	begin := beginTransferTest(t, s, b, tok, "forward-begin", int64(len(data)), hashTransferBytes(data))
	chunk := admitTransferTest(t, s, b, tok, "forward-chunk", TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: int64(len(data)), SHA256: hashTransferBytes(data)})
	snap := &DiagnosticSnapshot{store: s}
	blockers, err := snap.ReviewForwardPersistentWork(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, v := range blockers {
		got[v.Domain] = v.Count
	}
	for _, domain := range []string{"operations", "file_transfer_ranges", "exec_output_gc"} {
		if got[domain] != 1 {
			t.Fatal("missing independent blocker", domain, blockers)
		}
	}
	if _, err = snap.ForwardUpgradeDigest(ctx); err == nil || !strings.Contains(err.Error(), "operations") || !strings.Contains(err.Error(), "file_transfer_ranges") || !strings.Contains(err.Error(), "exec_output_gc") {
		t.Fatal(err)
	}
	if err = (Worker{Store: s}).SubmitFileTransfer(chunk.ID, data, nil, nil); err != nil {
		t.Fatal(err)
	}
	waitTransferTest(t, s, chunk.ID, "SUCCEEDED")
	blockers, err = snap.ReviewForwardPersistentWork(ctx)
	if err != nil || len(blockers) != 1 || blockers[0].Domain != "exec_output_gc" {
		t.Fatal(blockers, err)
	}
	if err = s.FinishExecGC(ctx, op, "stdout", "EXPIRED"); err != nil {
		t.Fatal(err)
	}
	blockers, err = snap.ReviewForwardPersistentWork(ctx)
	if err != nil || len(blockers) != 0 {
		t.Fatal(blockers, err)
	}
	if _, err = snap.ForwardUpgradeDigest(ctx); err != nil {
		t.Fatal(err)
	}
}
