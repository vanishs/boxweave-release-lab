package state

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPR211ProjectRepairReservationProjection(t *testing.T) {
	ctx := context.Background()
	s, original, in, _ := p1CreateFixture(t, true)
	if e := s.Unknown(ctx, original.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
		t.Fatal(e)
	}
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	snapshot := func(r *ProjectRepairRequest) MaintenanceLedger {
		t.Helper()
		tx, e := s.db.BeginTx(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		l, e := readProjectRepairLedgerTx(ctx, tx, in.Project, r)
		if e != nil {
			t.Fatal(e)
		}
		return l
	}
	before := snapshot(nil)
	req := ProjectRepairRequest{Layer: in.Project, ActorID: tok.ID, TokenID: tok.ID, Key: "pr211-project-repair-key", ReviewSHA256: strings.Repeat("a", 64)}
	rec, e := s.AdmitReviewedProjectRepair(ctx, req)
	if e != nil || rec.State != "DISPATCHING" || rec.Duplicate {
		t.Fatal(rec, e)
	}
	projected := snapshot(&req)
	if before.ObservationDigest() != projected.ObservationDigest() {
		t.Fatal("admission changed exact reviewed digest", before.ObservationDigest(), projected.ObservationDigest(), before, projected)
	}
	if len(snapshot(nil).Originals) != 2 {
		t.Fatal("normal maintenance view lost reservation")
	}
	dup, e := s.AdmitReviewedProjectRepair(ctx, req)
	if e != nil || !dup.Duplicate || dup.ID != rec.ID {
		t.Fatal(dup, e)
	}
	changed := req
	changed.ReviewSHA256 = strings.Repeat("b", 64)
	if _, e = s.AdmitReviewedProjectRepair(ctx, changed); !errors.Is(e, ErrConflict) {
		t.Fatal("review key conflict lost", e)
	}
	changed = req
	changed.Key = "pr211-second-project-repair-key"
	if _, e = s.AdmitReviewedProjectRepair(ctx, changed); !errors.Is(e, ErrResourceLocked) {
		t.Fatal("concurrent repair admitted", e)
	}
	a := Admission{Layer: in.Project, ActorID: tok.ID, TokenID: tok.ID, Key: "pr211-blocked-project-mutation", Action: "box_exec", SafeIntent: []byte("{}"), RequestID: "fixture"}
	var blocker AdmissionBlock
	if _, e = s.AdmitScoped(ctx, a); !errors.As(e, &blocker) || blocker.OriginalID != rec.ID {
		t.Fatal("real project policy conflict not preserved", blocker, e)
	}
	if _, e = s.Recover(ctx); e != nil {
		t.Fatal(e)
	}
	dup, e = s.AdmitReviewedProjectRepair(ctx, req)
	if e != nil || dup.ID != rec.ID || dup.State != "UNKNOWN" {
		t.Fatal(dup, e)
	}
	if got := snapshot(&req).ObservationDigest(); got != before.ObservationDigest() {
		t.Fatal("same exact review changed after restart", got)
	}
	navigation, e := s.ReadRecoveryNavigation(ctx, in.Project, rec.ID)
	if e != nil || navigation.NextAction.Mode != "project_repair_apply" {
		t.Fatal(navigation, e)
	}
	if _, e = s.FinishReviewedProjectRepair(ctx, req, rec.ID, "PROJECT_POLICY_REPAIRED", ""); !errors.Is(e, ErrInvalid) {
		t.Fatal("unverified finish", e)
	}
	final, e := s.FinishReviewedProjectRepair(ctx, req, rec.ID, "PROJECT_POLICY_REPAIRED", strings.Repeat("c", 64))
	if e != nil || final.State != "SUCCEEDED" || final.TrackingID != rec.TrackingID {
		t.Fatal(final, e)
	}
	p1AssertOriginal(t, s, original.ID, "UNKNOWN", "fixture-native-create")
	dup, e = s.AdmitReviewedProjectRepair(ctx, req)
	if e != nil || dup.ID != rec.ID || dup.State != "SUCCEEDED" || !dup.Duplicate {
		t.Fatal(dup, e)
	}
}

func TestPR211ProjectRepairProjectionRejectsWrongActor(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, a, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	_, b, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	r := ProjectRepairRequest{Layer: p1Project, ActorID: a.ID, TokenID: a.ID, Key: "pr211-projection-actor-key", ReviewSHA256: strings.Repeat("a", 64)}
	if _, e = s.AdmitReviewedProjectRepair(ctx, r); e != nil {
		t.Fatal(e)
	}
	bad := r
	bad.TokenID = b.ID
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	_, e = readProjectRepairLedgerTx(ctx, tx, p1Project, &bad)
	tx.Rollback()
	if !errors.Is(e, ErrRevoked) {
		t.Fatal("wrong actor could project out reservation", e)
	}
	if e = s.RevokeToken(ctx, a.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AdmitReviewedProjectRepair(ctx, r); !errors.Is(e, ErrRevoked) {
		t.Fatal("revoked replay allowed", e)
	}
}
