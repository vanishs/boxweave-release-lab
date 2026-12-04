package state

import (
	"context"
	"errors"
	"testing"
)

func TestP1FileLifecycleStamp(t *testing.T) {
	ctx := context.Background()
	s, token, box := s3OwnedFileFixture(t)
	initial, err := s.FileLifecycleStamp(ctx, box)
	if err != nil || initial != 0 {
		t.Fatalf("initial stamp=%d err=%v", initial, err)
	}
	admit := func(action, key string) Receipt {
		t.Helper()
		r, err := s.AdmitScoped(ctx, Admission{
			Layer: box.Project, ActorID: token.ID, TokenID: token.ID,
			Key: key, RequestID: key, Action: action, SafeIntent: []byte("{}"),
			ResourceKey: "box:" + box.Name, BoxUUID: box.UUID, Incarnation: box.Incarnation,
		})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	assertBusy := func() {
		t.Helper()
		if _, err := s.FileLifecycleStamp(ctx, box); !errors.Is(err, ErrResourceLocked) {
			t.Fatalf("unresolved lifecycle not fenced: %v", err)
		}
	}
	// Non-lifecycle receipts are not a reason to prohibit a read.
	exec := admit("box_exec", "p1-file-stamp-exec-0001")
	if stamp, err := s.FileLifecycleStamp(ctx, box); stamp != initial || err != nil {
		t.Fatalf("unrelated exec changed stamp: %d %v", stamp, err)
	}
	if err := s.CancelQueued(ctx, box.Project, exec.ID); err != nil {
		t.Fatal(err)
	}
	// An unrelated exact Box lifecycle must not alter this Box's stamp.
	otherBox := box
	otherBox.UUID = "c0000000-0000-4000-8000-000000000813"
	otherBox.Incarnation = otherBox.UUID
	otherBox.Name = "s3-other-file-box"
	if _, err := s.db.ExecContext(ctx, "INSERT INTO owned_boxes (uuid,project,name,incarnation,state,created_at) VALUES (?,?,?,?,?,?)", otherBox.UUID, otherBox.Project, otherBox.Name, otherBox.Incarnation, "OWNED", 1); err != nil {
		t.Fatal(err)
	}
	otherOp, err := s.AdmitScoped(ctx, Admission{Layer: box.Project, ActorID: token.ID, TokenID: token.ID,
		Key: "p1-file-stamp-other-start-001", RequestID: "other", Action: "box_start", SafeIntent: []byte("{}"),
		ResourceKey: "box:" + otherBox.Name, BoxUUID: otherBox.UUID, Incarnation: otherBox.Incarnation})
	if err != nil {
		t.Fatal(err)
	}
	if stamp, err := s.FileLifecycleStamp(ctx, box); stamp != initial || err != nil {
		t.Fatalf("other Box altered stamp: %d %v", stamp, err)
	}
	if err := s.CancelQueued(ctx, box.Project, otherOp.ID); err != nil {
		t.Fatal(err)
	}
	first := admit("box_start", "p1-file-stamp-start-0001")
	assertBusy()
	if err := s.CancelQueued(ctx, box.Project, first.ID); err != nil {
		t.Fatal(err)
	}
	after, err := s.FileLifecycleStamp(ctx, box)
	if err != nil || after <= initial {
		t.Fatalf("completed overlapping lifecycle undetected: %d %v", after, err)
	}
	if again, err := s.FileLifecycleStamp(ctx, box); err != nil || again != after {
		t.Fatalf("idle stamp changed: %d %v", again, err)
	}
	for _, action := range []string{"box_stop", "box_delete", "box_update"} {
		next := admit(action, "p1-file-stamp-"+action+"-001")
		assertBusy()
		if err := s.CancelQueued(ctx, box.Project, next.ID); err != nil {
			t.Fatal(err)
		}
		afterNext, err := s.FileLifecycleStamp(ctx, box)
		if err != nil || afterNext <= after {
			t.Fatalf("%s: terminal event missed: %d %v", action, afterNext, err)
		}
		after = afterNext
	}
	other := box
	other.Incarnation = "stale"
	if _, err := s.FileLifecycleStamp(ctx, other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale incarnation accepted: %v", err)
	}
	pending := admit("box_stop", "p1-file-stamp-stop-unknown-01")
	if err := s.Claim(ctx, pending.ID); err != nil {
		t.Fatal(err)
	}
	assertBusy()
	if err := s.Unknown(ctx, pending.ID, "DISPATCHING", "FIXTURE_UNKNOWN"); err != nil {
		t.Fatal(err)
	}
	assertBusy()
}
