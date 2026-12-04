package state

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestP3BatchOrderedEvidenceAndStop(t *testing.T) {
	for _, kind := range []string{"success", "collision", "uncertain", "journal_fault", "revoked"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, token, box := s3OwnedFileFixture(t)
			a := Admission{Layer: box.Project, ActorID: token.ID, TokenID: token.ID, Key: "p3-batch-original-" + kind, RequestID: "p3-test", Action: "box_file_apply", SafeIntent: []byte(`{"mode":"batch_create","items":[{}, {}, {}]}`), ResourceKey: "box:" + box.Name, BoxUUID: box.UUID, Incarnation: box.Incarnation}
			r, e := s.AdmitScoped(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			if kind == "journal_fault" {
				_, e = s.db.Exec(`CREATE TRIGGER p3_batch_event_fault BEFORE INSERT ON operation_events WHEN NEW.safe_detail='SFTP_BATCH_ITEM:01:VERIFIED' BEGIN SELECT RAISE(ABORT,'injected'); END`)
				if e != nil {
					t.Fatal(e)
				}
			}
			var calls atomic.Int32
			effects := make([]func(context.Context) error, 3)
			for i := range effects {
				effects[i] = func(context.Context) error {
					n := calls.Add(1)
					if n != int32(i+1) {
						return errors.New("out of order")
					}
					if i == 0 && kind == "revoked" {
						return s.RevokeToken(ctx, token.ID)
					}
					if i == 1 {
						if kind == "collision" {
							return PreDispatchError{Class: "TARGET_EXISTS"}
						}
						if kind == "uncertain" {
							return errors.New("lost response")
						}
					}
					return nil
				}
			}
			if e = (Worker{Store: s, Budget: time.Second}).SubmitGuestFileBatch(r.ID, box, effects); e != nil {
				t.Fatal(e)
			}
			want := "SUCCEEDED"
			wantCalls := int32(3)
			if kind == "revoked" {
				want = "FAILED"
				wantCalls = 1
			}
			if kind == "collision" {
				want = "FAILED"
				wantCalls = 2
			}
			if kind == "uncertain" || kind == "journal_fault" {
				want = "UNKNOWN"
				wantCalls = 2
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				got, e := s.Get(ctx, r.ID)
				if e != nil {
					t.Fatal(e)
				}
				if got.State == want {
					if got.NativeOperationID != "" {
						t.Fatal("invented native receipt")
					}
					break
				}
				if got.State == "SUCCEEDED" || got.State == "UNKNOWN" || got.State == "FAILED" || time.Now().After(deadline) {
					t.Fatalf("want %s got %+v", want, got)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if calls.Load() != wantCalls {
				t.Fatalf("ran subsequent item: %d", calls.Load())
			}
			rows, e := s.db.QueryContext(ctx, "SELECT safe_detail FROM operation_events WHERE operation_id=? AND safe_detail LIKE 'SFTP_BATCH_ITEM:%' ORDER BY seq", r.ID)
			if e != nil {
				t.Fatal(e)
			}
			var events []string
			for rows.Next() {
				var x string
				if e = rows.Scan(&x); e != nil {
					t.Fatal(e)
				}
				events = append(events, x)
			}
			rows.Close()
			wantEvents := []string{"SFTP_BATCH_ITEM:00:ATTEMPT", "SFTP_BATCH_ITEM:00:VERIFIED", "SFTP_BATCH_ITEM:01:ATTEMPT"}
			switch kind {
			case "revoked":
				wantEvents = wantEvents[:2]
			case "success":
				wantEvents = append(wantEvents, "SFTP_BATCH_ITEM:01:VERIFIED", "SFTP_BATCH_ITEM:02:ATTEMPT", "SFTP_BATCH_ITEM:02:VERIFIED")
			case "collision":
				wantEvents = append(wantEvents, "SFTP_BATCH_ITEM:01:REFUSED_NO_EFFECT")
			case "uncertain":
				wantEvents = append(wantEvents, "SFTP_BATCH_ITEM:01:UNVERIFIED")
			}
			if fmt.Sprint(events) != fmt.Sprint(wantEvents) {
				t.Fatalf("events %v want %v", events, wantEvents)
			}
			if kind == "revoked" {
				return
			}
			replay, e := s.Replay(ctx, a)
			if e != nil || !replay.Duplicate || replay.ID != r.ID {
				t.Fatalf("original replay lost %+v %v", replay, e)
			}
			a.Key += "-new"
			a.RequestID = "new"
			_, e = s.AdmitScoped(ctx, a)
			if want == "UNKNOWN" && !errors.Is(e, ErrResourceLocked) {
				t.Fatalf("unknown lock not retained: %v", e)
			}
			if want != "UNKNOWN" && e != nil {
				t.Fatalf("settled batch lock retained: %v", e)
			}
		})
	}
}
