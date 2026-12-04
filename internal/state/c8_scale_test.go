package state

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestC8OperationScale(t *testing.T) {
	if os.Getenv("C8_SCALE") != "1" {
		t.Skip("opt-in 50000-row synthetic history")
	}
	s := newStore(t)
	ctx := context.Background()
	_, a, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	stmt, e := tx.PrepareContext(ctx, `INSERT INTO operations(id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,box_uuid,incarnation,state,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if e != nil {
		t.Fatal(e)
	}
	box := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	v := strings.Repeat("c", 32)
	var want []string
	for i := 1; i <= 50000; i++ {
		id := fmt.Sprintf("%032x", i)
		layer := "L0"
		if i%5 == 0 {
			layer = "L1"
		}
		action := "box_exec"
		uuid := other
		raw := "{}"
		if i%7 == 0 {
			action = "box_create"
			raw = `{"clone_source_id":"` + other + `"}`
		}
		if i%11 == 0 {
			action = "box_file_transfer"
			raw = `{"request":{"source":{"box_id":"` + other + `"},"destination":{"box_id":"` + other + `"}}}`
		}
		if i%13 == 0 {
			action = "volume_attach"
			raw = `{"volume_id":"` + v + `"}`
		}
		if i >= 49000 && i%37 == 0 {
			if i%2 == 0 {
				uuid = box
				action = "box_exec"
				raw = "{}"
			} else {
				action = "box_create"
				raw = `{"clone_source_id":"` + box + `"}`
			}
			if layer == "L0" {
				want = append(want, id)
			}
		}
		if _, e = stmt.ExecContext(ctx, id, id, id, layer, a.ID, a.ID, id, action, id, []byte(raw), uuid, uuid, "SUCCEEDED", i, i); e != nil {
			t.Fatal(e)
		}
	}
	stmt.Close()
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	q := OperationQuery{Layer: "L0", Requester: a.ID, BoxID: box, Limit: 20}
	var timings []time.Duration
	for i := 0; i < 9; i++ {
		start := time.Now()
		p, e := s.ListOperations(ctx, q)
		if e != nil {
			t.Fatal(e)
		}
		timings = append(timings, time.Since(start))
		if len(p.Operations) != 20 || p.NextCursor == "" {
			t.Fatalf("page %d cursor=%v", len(p.Operations), p.NextCursor != "")
		}
		for j, r := range p.Operations {
			if r.ID != want[j] {
				t.Fatalf("got %s want %s", r.ID, want[j])
			}
		}
		q2 := q
		q2.Cursor = p.NextCursor
		p2, e := s.ListOperations(ctx, q2)
		if e != nil || len(p2.Operations) != len(want)-20 || p2.NextCursor != "" {
			t.Fatalf("second page %+v %v", p2, e)
		}
		for j, r := range p2.Operations {
			if r.ID != want[j+20] {
				t.Fatal("second page mismatch")
			}
		}
	}
	sort.Slice(timings, func(i, j int) bool { return timings[i] < timings[j] })
	t.Logf("50000 full ListOperations first page median=%s matched=%d samples=%v", timings[4], len(want), timings)
}
