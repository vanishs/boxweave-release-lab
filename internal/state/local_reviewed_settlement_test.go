package state

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPR211LocalReviewedProjectSettlementAfterRevocation(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	r := ProjectRepairRequest{Layer: p1Project, ActorID: tok.ID, TokenID: tok.ID, Key: "pr211-local-settle-project", ReviewSHA256: strings.Repeat("a", 64)}
	rec, e := s.AdmitReviewedProjectRepair(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.RevokeToken(ctx, tok.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AdmitReviewedProjectRepair(ctx, r); !errors.Is(e, ErrRevoked) {
		t.Fatal(e)
	}
	o, e := s.readLocalReviewedTarget(ctx, r.Layer, rec.ID)
	if e != nil {
		t.Fatal(e)
	}
	p := LocalReviewedSettlement{Target: o, Reviewer: "local-test", ReviewSHA256: strings.Repeat("b", 64), EvidenceSHA256: strings.Repeat("c", 64), Outcome: "PROJECT_POLICY_REPAIRED"}
	stale := p
	stale.Target.RowSHA256 = strings.Repeat("d", 64)
	if _, e = s.CommitLocalReviewedSettlement(ctx, stale); !errors.Is(e, ErrConflict) {
		t.Fatal("stale accepted", e)
	}
	final, e := s.CommitLocalReviewedSettlement(ctx, p)
	if e != nil || final.ID != rec.ID || final.TrackingID != rec.TrackingID || final.State != "SUCCEEDED" {
		t.Fatal(final, e)
	}
	var who string
	if e = s.db.QueryRow("SELECT reviewer FROM recovery_audit WHERE operation_id=? AND decision='LOCAL_REVIEWED_SETTLEMENT'", rec.ID).Scan(&who); e != nil || who != "host-local:local-test" {
		t.Fatal(who, e)
	}
	if _, e = s.AdmitReviewedProjectRepair(ctx, r); !errors.Is(e, ErrRevoked) {
		t.Fatal("actor reactivated", e)
	}
}

func TestPR211LocalReviewedDiscardSettlementAfterRevocation(t *testing.T) {
	ctx := context.Background()
	s, orig, in, _ := p1CreateFixture(t, true)
	if e := s.Unknown(ctx, orig.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
		t.Fatal(e)
	}
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	r := RecoveryRequest{Layer: in.Project, OriginalID: orig.ID, ActorID: tok.ID, TokenID: tok.ID, Key: "pr211-local-settle-discard", DiscardReviewSHA256: strings.Repeat("a", 64)}
	rec, e := s.AdmitReviewedDiscard(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.RevokeToken(ctx, tok.ID); e != nil {
		t.Fatal(e)
	}
	o, e := s.readLocalReviewedTarget(ctx, r.Layer, rec.ID)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	d, e := readDiscardCreateWithReservationTx(ctx, tx, in.Project, in.Bridge, orig.ID, p1UUID, rec.ID)
	tx.Rollback()
	if e != nil {
		t.Fatal(e)
	}
	p := LocalReviewedSettlement{Target: o, Reviewer: "local-test", ReviewSHA256: strings.Repeat("b", 64), EvidenceSHA256: strings.Repeat("c", 64), Outcome: "DISCARDED", Discard: &DiscardCreateProof{Project: in.Project, Bridge: in.Bridge, OriginalID: orig.ID, OriginalSHA256: d.OriginalSHA256, NativeID: d.Original.NativeID, UUID: p1UUID, ReviewSHA256: r.DiscardReviewSHA256, EvidenceSHA256: strings.Repeat("c", 64), AbsenceVerified: true}}
	final, e := s.CommitLocalReviewedSettlement(ctx, p)
	if e != nil || final.ID != rec.ID || final.TrackingID != rec.TrackingID || final.State != "SUCCEEDED" {
		t.Fatal(final, e)
	}
	p1AssertOriginal(t, s, orig.ID, "FAILED", "fixture-native-create")
	var who string
	if e = s.db.QueryRow("SELECT reviewer FROM recovery_audit WHERE operation_id=? AND decision='RECOVERY_DISCARDED'", orig.ID).Scan(&who); e != nil || who != "host-local:local-test" {
		t.Fatal(who, e)
	}
	if _, e = s.AdmitReviewedDiscard(ctx, r); !errors.Is(e, ErrRevoked) {
		t.Fatal("actor reactivated", e)
	}
}

func TestPR211ColdReviewedTakeoverAfterReopen(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("local root observation fixture")
	}
	for _, kind := range []string{"PROJECT_REPAIR", "DISCARD_CREATE"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, original, in, _ := p1CreateFixture(t, true)
			if e := s.Unknown(ctx, original.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
				t.Fatal(e)
			}
			_, actor, e := s.IssueToken(ctx, time.Hour)
			if e != nil {
				t.Fatal(e)
			}
			review := strings.Repeat("a", 64)
			proj := ProjectRepairRequest{Layer: in.Project, ActorID: actor.ID, TokenID: actor.ID, Key: "pr211-cold-takeover-project", ReviewSHA256: review}
			discard := RecoveryRequest{Layer: in.Project, OriginalID: original.ID, ActorID: actor.ID, TokenID: actor.ID, Key: "pr211-cold-takeover-discard", DiscardReviewSHA256: review}
			var rec Receipt
			if kind == "PROJECT_REPAIR" {
				rec, e = s.AdmitReviewedProjectRepair(ctx, proj)
			} else {
				rec, e = s.AdmitReviewedDiscard(ctx, discard)
			}
			if e != nil || rec.State != "DISPATCHING" {
				t.Fatal(rec, e)
			}
			if e = s.RevokeToken(ctx, actor.ID); e != nil {
				t.Fatal(e)
			}
			// Exercise actual startup reconciliation in a disposable store,
			// not a fabricated SQL state or installed service interruption.
			var seq int
			var dbName, path string
			if e = s.db.QueryRow("PRAGMA database_list").Scan(&seq, &dbName, &path); e != nil {
				t.Fatal(e)
			}
			if e = s.Close(); e != nil {
				t.Fatal(e)
			}
			reopened, e := OpenExistingRecovery(path)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = reopened.Recover(ctx); e != nil {
				reopened.Close()
				t.Fatal(e)
			}
			recovered, e := reopened.Get(ctx, rec.ID)
			if e != nil || recovered.State != "UNKNOWN" || recovered.TrackingID != rec.TrackingID {
				reopened.Close()
				t.Fatal(recovered, e)
			}
			if e = reopened.Close(); e != nil {
				t.Fatal(e)
			}
			before := d1Contents(t, filepath.Dir(path))
			cold, e := OpenColdReviewedRecovery(ctx, path)
			if e != nil {
				t.Fatal(e)
			}
			defer cold.Close()
			target, e := cold.ReadRootLocalReviewedTarget(ctx, in.Project, rec.ID)
			if e != nil || target.Kind != kind || target.State != "UNKNOWN" || target.TrackingID != rec.TrackingID || target.ActorID != actor.ID {
				t.Fatal(target, e)
			}
			if _, e = cold.ReadRootLocalReviewedTarget(ctx, "user-9999", rec.ID); !errors.Is(e, ErrNotFound) {
				t.Fatal("foreign scope accepted", e)
			}
			// Synthetic native witness: this exercises settlement and exact
			// reservation projection only, not actual native poststate proof.
			settle := LocalReviewedSettlement{Target: target, Reviewer: "cold-fixture", ReviewSHA256: strings.Repeat("b", 64), EvidenceSHA256: strings.Repeat("c", 64), Outcome: "PROJECT_POLICY_REPAIRED"}
			if kind == "PROJECT_REPAIR" {
				if _, err := cold.ReadLocalReviewedDiscardOriginal(ctx, target, in.Bridge, original.ID, p1UUID); !errors.Is(err, ErrConflict) {
					t.Fatal("Project repair receipt used for discard observation", err)
				}
				l, err := cold.ReadLocalReviewedProjectLedger(ctx, target)
				if err != nil || len(l.Originals) != 1 || l.Originals[0].ID != original.ID {
					t.Fatal(l, err)
				}
				d, err := cold.ReadLocalReviewedProjectPendingCreate(ctx, target, in.Bridge, original.ID, p1UUID)
				if err != nil || d.Original.NativeID != "fixture-native-create" {
					t.Fatal("Project repair pending Create observation", d, err)
				}
				if _, err := cold.ReadLocalReviewedProjectPendingCreate(ctx, target, in.Bridge, strings.Repeat("f", 32), p1UUID); !errors.Is(err, ErrConflict) {
					t.Fatal("Project repair observed a different original", err)
				}
			} else {
				if _, err := cold.ReadLocalReviewedProjectLedger(ctx, target); !errors.Is(err, ErrConflict) {
					t.Fatal("Discard receipt used for Project observation", err)
				}
				if _, err := cold.ReadLocalReviewedProjectPendingCreate(ctx, target, in.Bridge, original.ID, p1UUID); !errors.Is(err, ErrConflict) {
					t.Fatal("Discard receipt used for Project pending Create observation", err)
				}
				if _, err := cold.ReadLocalReviewedDiscardOriginal(ctx, target, in.Bridge, strings.Repeat("f", 32), p1UUID); !errors.Is(err, ErrConflict) {
					t.Fatal("Discard receipt used for different original", err)
				}
				d, err := cold.ReadLocalReviewedDiscardOriginal(ctx, target, in.Bridge, original.ID, p1UUID)
				if err != nil {
					t.Fatal(err)
				}
				settle.Outcome = "DISCARDED"
				settle.Discard = &DiscardCreateProof{Project: in.Project, Bridge: in.Bridge, OriginalID: original.ID, OriginalSHA256: d.OriginalSHA256, NativeID: d.Original.NativeID, UUID: p1UUID, ReviewSHA256: review, EvidenceSHA256: settle.EvidenceSHA256, AbsenceVerified: true}
			}
			if e = cold.Close(); e != nil {
				t.Fatal(e)
			}
			if !reflect.DeepEqual(before, d1Contents(t, filepath.Dir(path))) {
				t.Fatal("cold observation changed source")
			}
			worker, e := OpenExistingRecovery(path)
			if e != nil {
				t.Fatal(e)
			}
			defer worker.Close()
			stale := settle
			stale.Target.RowSHA256 = strings.Repeat("d", 64)
			if _, e = worker.CommitLocalReviewedSettlement(ctx, stale); !errors.Is(e, ErrConflict) {
				t.Fatal("stale target accepted", e)
			}
			got, e := worker.CommitLocalReviewedSettlement(ctx, settle)
			if e != nil || got.ID != rec.ID || got.TrackingID != rec.TrackingID || got.State != "SUCCEEDED" {
				t.Fatal(got, e)
			}
			if _, e = worker.CommitLocalReviewedSettlement(ctx, settle); !errors.Is(e, ErrConflict) {
				t.Fatal("terminal receipt settled twice", e)
			}
			var audit int
			if e = worker.db.QueryRow("SELECT count(*) FROM recovery_audit WHERE operation_id=? AND decision='LOCAL_REVIEWED_SETTLEMENT'", rec.ID).Scan(&audit); e != nil || audit != 1 {
				t.Fatal("wrong settlement audit count", audit, e)
			}
			if kind == "PROJECT_REPAIR" {
				if _, e = worker.AdmitReviewedProjectRepair(ctx, proj); !errors.Is(e, ErrRevoked) {
					t.Fatal("revoked actor regained authority", e)
				}
				p1AssertOriginal(t, worker, original.ID, "UNKNOWN", "fixture-native-create")
			} else {
				if _, e = worker.AdmitReviewedDiscard(ctx, discard); !errors.Is(e, ErrRevoked) {
					t.Fatal("revoked actor regained authority", e)
				}
				p1AssertOriginal(t, worker, original.ID, "FAILED", "fixture-native-create")
			}
		})
	}
}
