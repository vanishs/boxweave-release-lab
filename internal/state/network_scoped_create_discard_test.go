package state

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPR211DiscardCreateAtomicRetainsAddressHistory(t *testing.T) {
	ctx := context.Background()
	s, orig, in, pin := p1CreateFixture(t, true)
	if e := s.Unknown(ctx, orig.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
		t.Fatal(e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := readDiscardCreateTx(ctx, tx, in.Project, in.Bridge, orig.ID, p1UUID)
	tx.Rollback()
	if e != nil {
		t.Fatal(e)
	}
	r := RecoveryRequest{Layer: in.Project, OriginalID: orig.ID, LocalReviewer: "local-root", Key: "pr211-reviewed-discard-key", DiscardReviewSHA256: strings.Repeat("a", 64)}
	p := DiscardCreateProof{Project: in.Project, Bridge: in.Bridge, OriginalID: orig.ID, OriginalSHA256: proof.OriginalSHA256, NativeID: proof.Original.NativeID, UUID: p1UUID, ReviewSHA256: r.DiscardReviewSHA256, EvidenceSHA256: strings.Repeat("b", 64), AbsenceVerified: true}
	bad := p
	bad.AbsenceVerified = false
	if _, e = s.CommitDiscardCreate(ctx, r, bad); e == nil {
		t.Fatal("unverified absence accepted")
	}
	bad = p
	bad.OriginalSHA256 = strings.Repeat("c", 64)
	if _, e = s.CommitDiscardCreate(ctx, r, bad); e == nil {
		t.Fatal("stale review accepted")
	}
	if _, e = s.db.Exec("CREATE TRIGGER discard_abort BEFORE INSERT ON recovery_audit WHEN NEW.decision='RECOVERY_DISCARDED' BEGIN SELECT RAISE(ABORT,'fault'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitDiscardCreate(ctx, r, p); e == nil {
		t.Fatal("atomic fault not observed")
	}
	p1AssertOriginal(t, s, orig.ID, "UNKNOWN", p.NativeID)
	if _, e = s.db.Exec("DROP TRIGGER discard_abort"); e != nil {
		t.Fatal(e)
	}
	out, e := s.CommitDiscardCreate(ctx, r, p)
	if e != nil || out.Disposition != "DISCARDED" {
		t.Fatal(out, e)
	}
	p1AssertOriginal(t, s, orig.ID, "FAILED", p.NativeID)
	replay, e := s.CommitDiscardCreate(ctx, r, p)
	if e != nil || !replay.Receipt.Duplicate || replay.Receipt.ID != out.Receipt.ID {
		t.Fatal(replay, e)
	}
	reserved, e := discardedCreateUUIDReserved(ctx, s.db, p1UUID)
	if e != nil || !reserved {
		t.Fatal("discarded UUID was not reserved", reserved, e)
	}
	capacity, e := s.ReadScopedIdentityCapacity(ctx, in.Project)
	if e != nil || capacity.PendingCreates != 0 || capacity.DiscardedCreates != 1 || capacity.Owned != 0 {
		t.Fatal(capacity, e)
	}
	holds, e := s.ReadScopedCreateAddressHolds(ctx, in.Project, in.Bridge)
	if e != nil || !holds.IPs[netip.MustParseAddr(pin.IPv4)] || !holds.IPs[netip.MustParseAddr(pin.IPv6)] || !holds.MACs[pin.MAC] {
		t.Fatal(holds, e)
	}
	var count int
	if e = s.db.QueryRow("SELECT count(*) FROM owned_boxes").Scan(&count); e != nil || count != 0 {
		t.Fatal(count, e)
	}
}

func TestPR211AuthenticatedDiscardSettlement(t *testing.T) {
	ctx := context.Background()
	s, orig, in, _ := p1CreateFixture(t, true)
	if e := s.Unknown(ctx, orig.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
		t.Fatal(e)
	}
	_, actor, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	_, revoked, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.RevokeToken(ctx, revoked.ID); e != nil {
		t.Fatal(e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := readDiscardCreateTx(ctx, tx, in.Project, in.Bridge, orig.ID, p1UUID)
	tx.Rollback()
	if e != nil {
		t.Fatal(e)
	}
	req := RecoveryRequest{Layer: in.Project, OriginalID: orig.ID, ActorID: actor.ID, TokenID: actor.ID, Key: "pr211-mcp-discard-key", DiscardReviewSHA256: strings.Repeat("a", 64)}
	p := DiscardCreateProof{Project: in.Project, Bridge: in.Bridge, OriginalID: orig.ID, OriginalSHA256: proof.OriginalSHA256, NativeID: proof.Original.NativeID, UUID: p1UUID, ReviewSHA256: req.DiscardReviewSHA256, EvidenceSHA256: strings.Repeat("b", 64), AbsenceVerified: true}
	if e = ValidateDiscardCreateRequest(req); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitDiscardCreate(ctx, req, p); !errors.Is(e, ErrNotFound) {
		t.Fatal("unadmitted MCP discard committed", e)
	}
	admitted, e := s.AdmitReviewedDiscard(ctx, req)
	if e != nil || admitted.State != "DISPATCHING" || admitted.Duplicate {
		t.Fatal(admitted, e)
	}
	repeated, e := s.AdmitReviewedDiscard(ctx, req)
	if e != nil || !repeated.Duplicate || repeated.ID != admitted.ID {
		t.Fatal(repeated, e)
	}
	changed := req
	changed.DiscardReviewSHA256 = strings.Repeat("c", 64)
	if _, e = s.AdmitReviewedDiscard(ctx, changed); !errors.Is(e, ErrConflict) {
		t.Fatal("different review reused key", e)
	}
	changed = req
	changed.Key = "pr211-mcp-second-discard-key"
	if _, e = s.AdmitReviewedDiscard(ctx, changed); !errors.Is(e, ErrResourceLocked) {
		t.Fatal("second unresolved discard admitted", e)
	}
	if _, e = s.Recover(ctx); e != nil {
		t.Fatal(e)
	}
	repeated, e = s.AdmitReviewedDiscard(ctx, req)
	if e != nil || repeated.State != "UNKNOWN" || repeated.ID != admitted.ID {
		t.Fatal(repeated, e)
	}
	if _, e = s.CommitScopedRecovery(ctx, req, RecoveryTarget{}, RecoveryProof{}); !errors.Is(e, ErrInvalid) {
		t.Fatal("ordinary reconcile accepted discard", e)
	}
	bad := req
	bad.ActorID = revoked.ID
	bad.TokenID = revoked.ID
	if _, e = s.CommitDiscardCreate(ctx, bad, p); !errors.Is(e, ErrRevoked) {
		t.Fatal("revoked discard accepted", e)
	}
	bad = req
	bad.ActorID = revoked.ID
	if _, e = s.CommitDiscardCreate(ctx, bad, p); !errors.Is(e, ErrRevoked) {
		t.Fatal("mismatched actor accepted", e)
	}
	bad = req
	bad.LocalReviewer = "local-root"
	if _, e = s.CommitDiscardCreate(ctx, bad, p); !errors.Is(e, ErrInvalid) {
		t.Fatal("mixed authority accepted", e)
	}
	p1AssertOriginal(t, s, orig.ID, "UNKNOWN", p.NativeID)
	out, e := s.CommitDiscardCreate(ctx, req, p)
	if e != nil || out.Disposition != "DISCARDED" || out.Receipt.ID != admitted.ID || out.Receipt.TrackingID != admitted.TrackingID {
		t.Fatal(out, e)
	}
	var reviewer string
	if e = s.db.QueryRow("SELECT reviewer FROM recovery_audit WHERE operation_id=? AND decision='RECOVERY_DISCARDED'", orig.ID).Scan(&reviewer); e != nil || reviewer != actor.ID {
		t.Fatal(reviewer, e)
	}
	old, e := s.ReplayRecovery(ctx, req)
	if e != nil || !old.Receipt.Duplicate || old.Receipt.ID != out.Receipt.ID {
		t.Fatal(old, e)
	}
	if e = s.RevokeToken(ctx, actor.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitDiscardCreate(ctx, req, p); !errors.Is(e, ErrRevoked) {
		t.Fatal("revoked replay accepted", e)
	}
	p1AssertOriginal(t, s, orig.ID, "FAILED", p.NativeID)
}
