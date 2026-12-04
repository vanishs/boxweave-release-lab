package state

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Compare against the previous exact typed UNION predicate, not a generic
// resource claim lookup. This covers every existing relation and malformed JSON.
func TestC8HistoricalPredicateEquivalence(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, a, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	box := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	id := strings.Repeat("c", 32)
	n := 0
	seed := func(layer, action, uuid, state string, raw []byte) string {
		t.Helper()
		n++
		key := fmt.Sprintf("%032x", n)
		_, e := s.db.ExecContext(ctx, `INSERT INTO operations(id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,box_uuid,incarnation,state,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, key, key, key, layer, a.ID, a.ID, key, action, key, raw, uuid, uuid, state, n/3+1, n/3+1)
		if e != nil {
			t.Fatal(e)
		}
		return key
	}
	cases := map[string][]string{"box": {box, other}, "transfer": {id}}
	for _, r := range operationRelations {
		target := id
		if r.kind == "box" {
			target = box
		}
		cases[r.kind] = append(cases[r.kind], target)
		raw := []byte("{}")
		if !r.created {
			var v any = target
			parts := strings.Split(r.path, ".")
			for i := len(parts) - 1; i >= 0; i-- {
				v = map[string]any{parts[i]: v}
			}
			raw, _ = json.Marshal(v)
		}
		k := seed("L0", r.action, box, "SUCCEEDED", raw)
		f := seed("L0", r.action, other, "FAILED", raw)
		foreign := seed("L1", r.action, box, "SUCCEEDED", raw)
		seed("L0", "wrong_action", other, "SUCCEEDED", raw)
		seed("L0", r.action, other, "SUCCEEDED", []byte("malformed-json"))
		if r.created {
			cases[r.kind] = append(cases[r.kind], k, f, foreign)
		}
	}
	k := seed("L0", "box_file_transfer", box, "SUCCEEDED", []byte(`{"request":{"mode":"begin","transfer_id":"`+id+`"}}`))
	cases["transfer"] = append(cases["transfer"], k)
	old := func(kind, id string) (string, []any) {
		var p []string
		var args []any
		if kind == "box" {
			p = append(p, "SELECT id FROM operations WHERE layer=? AND box_uuid=?")
			args = append(args, "L0", id)
		}
		for _, r := range operationRelations {
			if r.kind != kind {
				continue
			}
			if r.created {
				p = append(p, "SELECT id FROM operations WHERE layer=? AND action=? AND state='SUCCEEDED' AND id=?")
			} else {
				p = append(p, "SELECT id FROM operations WHERE layer=? AND action=? AND json_extract(CASE WHEN json_valid(safe_intent) THEN safe_intent ELSE '{}' END, '$."+r.path+"')=?")
			}
			args = append(args, "L0", r.action, id)
		}
		if kind == "transfer" {
			p = append(p, "SELECT id FROM operations WHERE layer=? AND action='box_file_transfer' AND state='SUCCEEDED' AND id=? AND json_extract(CASE WHEN json_valid(safe_intent) THEN safe_intent ELSE '{}' END,'$.request.mode')='begin'")
			args = append(args, "L0", id)
		}
		return "id IN (" + strings.Join(p, " UNION ") + ")", args
	}
	for kind, ids := range cases {
		for _, target := range ids {
			pred, args := old(kind, target)
			rows, e := s.db.QueryContext(ctx, "SELECT id FROM operations WHERE layer='L0' AND "+pred+" ORDER BY created_at,id", args...)
			if e != nil {
				t.Fatal(e)
			}
			want := []string{}
			for rows.Next() {
				var v string
				if e = rows.Scan(&v); e != nil {
					t.Fatal(e)
				}
				want = append(want, v)
			}
			e = rows.Err()
			rows.Close()
			if e != nil {
				t.Fatal(e)
			}
			q := OperationQuery{Layer: "L0", Requester: a.ID, ResourceType: kind, ResourceID: target, Limit: 7}
			got := []string{}
			for {
				p, e := s.ListOperations(ctx, q)
				if e != nil {
					t.Fatal(e)
				}
				for _, r := range p.Operations {
					got = append(got, r.ID)
				}
				if p.NextCursor == "" {
					break
				}
				q.Cursor = p.NextCursor
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s %s got=%v want=%v", kind, target, got, want)
			}
		}
	}
}
