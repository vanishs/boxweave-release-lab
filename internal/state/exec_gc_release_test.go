package state

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReviewedExecGCReleaseTransactionAndParity(t *testing.T) {
	for _, observation := range []string{"NATIVE_PRESENT", "NATIVE_MISSING"} {
		t.Run(observation, func(t *testing.T) {
			ctx := context.Background()
			s, op, actor, uuid, _ := setupS2ExecGCTest(t)
			now := time.Now()
			if _, e := s.db.Exec("UPDATE exec_outputs SET observed_at=? WHERE operation_id=?", now.Add(-8*24*time.Hour).UnixNano(), op); e != nil {
				t.Fatal(e)
			}
			if _, e := s.PrepareExecGC(ctx, op, "stdout", now); e != nil {
				t.Fatal(e)
			}
			if e := s.FinishExecGC(ctx, op, "stdout", "REVIEW_REQUIRED"); e != nil {
				t.Fatal(e)
			}
			target, e := s.ReadRecoveryTarget(ctx, "L0", op)
			if e != nil {
				t.Fatal(e)
			}
			gc, e := s.ExecGCReviewInspect(ctx, op, "stdout")
			if e != nil {
				t.Fatal(e)
			}
			r := RecoveryRequest{Layer: "L0", ActorID: actor, TokenID: actor, OriginalID: op, Stream: "stdout", Key: "gc-review-parity-original-key"}
			navBefore, e := s.ReadRecoveryNavigation(ctx, "L0", op)
			if e != nil || navBefore.Disposition != "GC_REVIEW_REQUIRED" || navBefore.NextAction.Stream != "stdout" || navBefore.NextAction.Mode != "gc_release_plan" {
				t.Fatal(navBefore, e)
			}
			r.GCReviewSHA256 = ExecGCReleaseReviewDigest(actor, gc, observation)
			proof := RecoveryProof{Kind: RecoveryGCRelease, Reason: "GC_REVIEWED_RELEASE_NO_NATIVE_RETRY", GCReview: gc, GCObservation: observation, Fingerprint: r.GCReviewSHA256}
			_, other, e := s.IssueToken(ctx, time.Hour)
			if e != nil {
				t.Fatal(e)
			}
			cases := []struct {
				name   string
				change func(*RecoveryRequest, *RecoveryProof)
			}{
				{"other actor", func(r *RecoveryRequest, p *RecoveryProof) { r.ActorID = other.ID; r.TokenID = other.ID }},
				{"foreign project", func(r *RecoveryRequest, p *RecoveryProof) { r.Layer = "foreign" }},
				{"wrong stream", func(r *RecoveryRequest, p *RecoveryProof) { r.Stream = "stderr" }},
				{"wrong digest", func(r *RecoveryRequest, p *RecoveryProof) { r.GCReviewSHA256 = digest("wrong") }},
				{"stale native observation", func(r *RecoveryRequest, p *RecoveryProof) {
					if observation == "NATIVE_PRESENT" {
						p.GCObservation = "NATIVE_MISSING"
					} else {
						p.GCObservation = "NATIVE_PRESENT"
					}
				}},
				{"stale row", func(r *RecoveryRequest, p *RecoveryProof) {
					p.GCReview.DecidedAt++
					r.GCReviewSHA256 = ExecGCReleaseReviewDigest(actor, p.GCReview, observation)
				}},
				{"no approval", func(r *RecoveryRequest, p *RecoveryProof) { r.GCReviewSHA256 = "" }},
				{"wrong token", func(r *RecoveryRequest, p *RecoveryProof) { r.TokenID = other.ID }},
				{"ordinary reconcile proof", func(r *RecoveryRequest, p *RecoveryProof) { p.Kind = RecoveryApproval }},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					rr, pp := r, proof
					tc.change(&rr, &pp)
					if _, e := s.CommitScopedRecovery(ctx, rr, target, pp); e == nil {
						t.Fatal("invalid approval accepted")
					}
				})
			}
			if _, e = s.db.Exec("CREATE TRIGGER test_gc_release_atomic_failure BEFORE INSERT ON recovery_audit WHEN NEW.decision='RECOVERY_GC_RELEASED' BEGIN SELECT RAISE(ABORT,'test fault'); END"); e != nil {
				t.Fatal(e)
			}
			if _, e = s.CommitScopedRecovery(ctx, r, target, proof); e == nil {
				t.Fatal("failed audit committed")
			}
			if st, e := s.ExecGCStreamState(ctx, op, "stdout"); e != nil || st != "REVIEW_REQUIRED" {
				t.Fatal("claim escaped rollback", st, e)
			}
			if _, e = s.ReplayRecovery(ctx, r); !errors.Is(e, ErrNotFound) {
				t.Fatal("receipt escaped rollback", e)
			}
			if _, e = s.db.Exec("DROP TRIGGER test_gc_release_atomic_failure"); e != nil {
				t.Fatal(e)
			}
			record, e := s.CommitScopedRecovery(ctx, r, target, proof)
			if e != nil || record.Disposition != "GC_RELEASED" || record.Receipt.State != "SUCCEEDED" || record.Receipt.ID == op {
				t.Fatal(record, e)
			}
			duplicate, e := s.ReplayRecovery(ctx, r)
			if e != nil || !duplicate.Receipt.Duplicate || duplicate.Receipt.ID != record.Receipt.ID {
				t.Fatal("lost response", duplicate, e)
			}
			again, e := s.CommitScopedRecovery(ctx, r, target, proof)
			if e != nil || !again.Receipt.Duplicate || again.Receipt.ID != record.Receipt.ID {
				t.Fatal("repeated request", again, e)
			}
			changed := r
			changed.GCReviewSHA256 = digest("other review")
			if _, e = s.ReplayRecovery(ctx, changed); !errors.Is(e, ErrConflict) {
				t.Fatal("key changed review", e)
			}
			fresh := r
			fresh.Key = "gc-release-new-key-after-original"
			if _, e = s.CommitScopedRecovery(ctx, fresh, target, proof); e == nil {
				t.Fatal("new release accepted")
			}
			if st, e := s.ExecGCStreamState(ctx, op, "stdout"); e != nil || st != "REVIEWED_RELEASED" {
				t.Fatal(st, e)
			}
			if st, e := s.ExecGCStreamState(ctx, op, "stderr"); e != nil || st != "" {
				t.Fatal("sibling changed", st, e)
			}
			if ids, e := s.ExecGCCandidates(ctx, now, 16); e != nil || len(ids) != 0 {
				t.Fatal("native retry eligible", ids, e)
			}
			if after, e := s.ReadRecoveryTarget(ctx, "L0", op); e != nil || after != target {
				t.Fatal("original changed", after, e)
			}
			nav, e := s.ReadRecoveryNavigation(ctx, "L0", record.Receipt.ID)
			if e != nil || nav.Original == nil || nav.Original.Disposition != "GC_RELEASED" || nav.Original.ReviewSHA256 != r.GCReviewSHA256 {
				t.Fatal(nav, e)
			}
			nav, e = s.ReadRecoveryNavigation(ctx, "L0", op)
			if e != nil || len(nav.Recent) != 1 || nav.Recent[0].OperationID != record.Receipt.ID || nav.Disposition == "RECOVERY_SETTLED" {
				t.Fatal(nav, e)
			}
			var count int
			if e = s.db.QueryRow("SELECT count(*) FROM exec_output_gc_audit WHERE operation_id=? AND event='REVIEWED_RELEASED'", op).Scan(&count); e != nil || count != 1 {
				t.Fatal(count, e)
			}
			if _, e = s.AdmitScoped(ctx, Admission{Layer: "L0", ActorID: actor, TokenID: actor, Key: "new-op-after-gc-review-release", RequestID: "gc-parity-new-operation", Action: "box_stop", SafeIntent: []byte("{}"), BoxUUID: uuid, Incarnation: uuid, ResourceKey: "box:" + gc.Name}); e != nil {
				t.Fatal("new business operation still locked", e)
			}
			if e = s.RevokeToken(ctx, actor); e != nil {
				t.Fatal(e)
			}
			if _, e = s.ReplayRecovery(ctx, r); !errors.Is(e, ErrRevoked) {
				t.Fatal("revoked receipt replay", e)
			}
		})
	}
}

func TestReviewedExecGCReleaseRevocationBeforeCommit(t *testing.T) {
	ctx := context.Background()
	s, op, actor, _, _ := setupS2ExecGCTest(t)
	now := time.Now()
	if _, e := s.db.Exec("UPDATE exec_outputs SET observed_at=? WHERE operation_id=?", now.Add(-8*24*time.Hour).UnixNano(), op); e != nil {
		t.Fatal(e)
	}
	if _, e := s.PrepareExecGC(ctx, op, "stdout", now); e != nil {
		t.Fatal(e)
	}
	if e := s.FinishExecGC(ctx, op, "stdout", "REVIEW_REQUIRED"); e != nil {
		t.Fatal(e)
	}
	gc, e := s.ExecGCReviewInspect(ctx, op, "stdout")
	if e != nil {
		t.Fatal(e)
	}
	target, e := s.ReadRecoveryTarget(ctx, "L0", op)
	if e != nil {
		t.Fatal(e)
	}
	r := RecoveryRequest{Layer: "L0", ActorID: actor, TokenID: actor, OriginalID: op, Stream: "stdout", Key: "review-revoked-before-commit", GCReviewSHA256: ExecGCReleaseReviewDigest(actor, gc, "NATIVE_MISSING")}
	if e = s.RevokeToken(ctx, actor); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitScopedRecovery(ctx, r, target, RecoveryProof{Kind: RecoveryGCRelease, Reason: "GC_REVIEWED_RELEASE_NO_NATIVE_RETRY", GCReview: gc, GCObservation: "NATIVE_MISSING"}); !errors.Is(e, ErrRevoked) {
		t.Fatal(e)
	}
	if st, e := s.ExecGCStreamState(ctx, op, "stdout"); e != nil || st != "REVIEW_REQUIRED" {
		t.Fatal(st, e)
	}
}
