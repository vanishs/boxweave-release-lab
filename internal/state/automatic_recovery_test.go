package state

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPR211AutomaticRecoveryAtomicAndIndependentActor(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	r, o := recoveryOriginalMode(t, s, "box_start", true)
	if e := s.RevokeToken(ctx, r.TokenID); e != nil {
		t.Fatal(e)
	}
	p := recoverProofWithPin(o)
	bad := p
	bad.Kind = RecoveryApproval
	if _, e := s.CommitAutomaticRecovery(ctx, o, bad); !errors.Is(e, ErrInvalid) {
		t.Fatal("approval accepted", e)
	}
	ids, e := s.AutomaticRecoveryCandidates(ctx, o.Layer, "", time.Now().Add(time.Minute), 8)
	if e != nil || len(ids) != 1 || ids[0] != o.ID {
		t.Fatal(ids, e)
	}
	ids, e = s.AutomaticRecoveryCandidates(ctx, o.Layer, o.ID, time.Now().Add(time.Minute), 8)
	if e != nil || len(ids) != 0 {
		t.Fatal(ids, e)
	}
	ids, e = s.AutomaticRecoveryCandidates(ctx, o.Layer, "", time.Now().Add(-time.Hour), 8)
	if e != nil || len(ids) != 0 {
		t.Fatal("grace not respected", ids, e)
	}
	stale := o
	stale.UpdatedAt--
	if _, e = s.CommitAutomaticRecovery(ctx, stale, p); !errors.Is(e, ErrConflict) {
		t.Fatal("stale proof accepted", e)
	}
	rec, e := s.CommitAutomaticRecovery(ctx, o, p)
	if e != nil || rec.Disposition != "SETTLED" || rec.Receipt.State != "SUCCEEDED" {
		t.Fatal(rec, e)
	}
	again, e := s.CommitAutomaticRecovery(ctx, o, p)
	if e != nil || again.Receipt.ID != rec.Receipt.ID || !again.Receipt.Duplicate {
		t.Fatal(again, e)
	}
	var actor, token string
	if e = s.db.QueryRow("SELECT actor_id,token_id FROM operations WHERE id=?", rec.Receipt.ID).Scan(&actor, &token); e != nil || actor != automaticRecoveryActor || token != "controller" {
		t.Fatal(actor, token, e)
	}
	var n int
	if e = s.db.QueryRow("SELECT count(*) FROM recovery_audit WHERE operation_id=? AND reviewer=? AND decision='RECOVERY_SETTLED'", o.ID, automaticRecoveryActor).Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	final, e := s.Get(ctx, o.ID)
	if e != nil || final.State != "SUCCEEDED" || final.TrackingID != o.TrackingID || final.NativeOperationID != o.NativeID {
		t.Fatal(final, e)
	}
	if _, e = s.ReplayRecovery(ctx, r); !errors.Is(e, ErrRevoked) {
		t.Fatal("original actor reactivated", e)
	}
}

func TestPR211AutomaticRecoveryScope(t *testing.T) {
	base := RecoveryTarget{Layer: "user-1001", State: "UNKNOWN", NativeID: "native", UUID: rUUID, Incarnation: rUUID, OwnedState: "OWNED", LifecyclePinStatus: "PINNED"}
	for _, action := range []string{"box_file_apply", "operation_recover", "box_wait_ready", "volume_attach", "artifact_apply", "image_apply", "box_create", "box_delete", "box_peer_set"} {
		o := base
		o.Action = action
		if AutomaticRecoveryEligible(o) {
			t.Fatal("unproved eligible", action)
		}
	}
	base.Action = "box_start"
	base.LifecyclePinStatus = "LEGACY_UNPINNED"
	if AutomaticRecoveryEligible(base) {
		t.Fatal("legacy lifecycle admitted")
	}
	base.LifecyclePinStatus = "PINNED"
	base.DependentDelete = true
	if AutomaticRecoveryEligible(base) {
		t.Fatal("dependent delete child admitted")
	}
}
