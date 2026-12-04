package state

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vanishs/boxweave/internal/peerscope"
)

func n3ScopedOwnedFixture(t *testing.T) (*Store, OwnedBox, string) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	const project = "user-1001"
	const bridge = "incusbr-1001"
	var box OwnedBox
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("n3-history-%d", i)
		uuid := fmt.Sprintf("11111111-1111-4111-8111-%012d", i)
		intent := ScopedCreateIntent{Schema: 2, Project: project, Bridge: bridge, Name: name, CPU: 1, MemoryMiB: 256, DiskGiB: 2, Options: json.RawMessage("{}")}
		raw, _ := json.Marshal(intent)
		a := Admission{Layer: project, ActorID: tok.ID, TokenID: tok.ID, Key: "n3-create-history-" + name, RequestID: name, Action: "box_create", ResourceKey: "box:" + name, SafeIntent: raw}
		rec, e := s.AdmitScoped(ctx, a)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.Claim(ctx, rec.ID); e != nil {
			t.Fatal(e)
		}
		b := VerifiedCreateBinding{bridge, peerscope.QuarantineACL, fmt.Sprintf("02:16:3e:11:22:%02x", i), fmt.Sprintf("10.43.18.%d", i+10), fmt.Sprintf("fd43:18::%d", i+10)}
		ok, e := s.StageCreateBinding(ctx, rec.ID, project, name, b)
		if e != nil || !ok {
			t.Fatal(ok, e)
		}
		if e = s.NativeAck(ctx, rec.ID, "native-create-"+name); e != nil {
			t.Fatal(e)
		}
		b.ACL, e = peerscope.ACLName(project, bridge, uuid)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.FinalizeVerifiedScopedCreate(ctx, rec.ID, project, name, uuid, b); e != nil {
			t.Fatal(e)
		}
		if i == 1 {
			box, e = s.OwnedBox(ctx, project, uuid)
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	return s, box, tok.ID
}
func n3DeleteOwned(t *testing.T, s *Store, box OwnedBox, tokenID string) Receipt {
	t.Helper()
	ctx := context.Background()
	const project = "user-1001"
	raw, _ := json.Marshal(struct {
		BoxID string `json:"box_id"`
	}{box.UUID})
	del, e := s.AdmitScoped(ctx, Admission{Layer: project, ActorID: tokenID, TokenID: tokenID, Key: "n3-history-delete-" + box.Name, RequestID: "delete", Action: "box_delete", CleanupDependencies: true, ResourceKey: "box:" + box.Name, BoxUUID: box.UUID, Incarnation: box.Incarnation, SafeIntent: raw})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, del.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.NativeAck(ctx, del.ID, "native-delete-history"); e != nil {
		t.Fatal(e)
	}
	if e = s.FinalizeVerifiedScopedDelete(ctx, del.ID, box); e != nil {
		t.Fatal(e)
	}
	return del
}
func n3RetiredFixture(t *testing.T) (*Store, OwnedBox, Receipt) {
	t.Helper()
	s, box, token := n3ScopedOwnedFixture(t)
	return s, box, n3DeleteOwned(t, s, box, token)
}
func TestPR178N3ScopedRetiredHistory(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ name, sql string }{
		{"valid", ""},
		{"missing-delete-event", "DELETE FROM operation_events WHERE safe_detail='SCOPED_DELETE_ACL_ABSENT_ATOMIC'"},
		{"legacy-delete-event", "UPDATE operation_events SET safe_detail='NATIVE_DELETE_ATOMIC' WHERE safe_detail='SCOPED_DELETE_ACL_ABSENT_ATOMIC'"},
		{"missing-fence", "DELETE FROM network_address_fences WHERE state='RELEASED' AND family='ipv6'"},
		{"foreign-fence-original", "UPDATE network_address_fences SET operation_id='forged' WHERE state='RELEASED'"},
		{"missing-binding", "DELETE FROM network_bindings WHERE state='RELEASED'"},
		{"shared-historical-acl", "UPDATE network_bindings SET acl='bw-legacy' WHERE state='RELEASED'"},
		{"wrong-historical-claim", "DELETE FROM operation_resource_claims WHERE operation_id=(SELECT deleted_by_operation_id FROM owned_boxes WHERE state='DELETED')"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, b, del := n3RetiredFixture(t)
			if tc.sql != "" {
				if _, e := s.db.Exec(tc.sql); e != nil {
					t.Fatal(e)
				}
			}
			ledger, e := s.ReadCompleteScopedNetworkAuditLedger(ctx, b.Project, "incusbr-1001")
			if tc.sql != "" {
				if e == nil {
					t.Fatal("unverified retired history accepted", ledger)
				}
				return
			}
			if e != nil || len(ledger.Boxes) != 2 || len(ledger.Retired) != 1 || ledger.Retired[0].UUID != b.UUID || ledger.Retired[0].DeleteID != del.ID {
				t.Fatal(ledger, e)
			}
		})
	}
}

// Regression for P2: retiring an image-created Box must not prevent the
// next clone deletion, and retiring the images must not erase lineage.
func TestP2RetiredEnvironmentCreateLineage(t *testing.T) {
	ctx := context.Background()
	s, source, token := n3ScopedOwnedFixture(t)
	const bridge = "incusbr-1001"
	project := source.Project
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	admit := func(action, name, resource, uuid string, raw []byte, claims []string) Receipt {
		t.Helper()
		r, err := s.AdmitScoped(ctx, Admission{Layer: project, ActorID: token, TokenID: token, Key: "p2-retired-" + name, RequestID: name, Action: action, ResourceKey: resource, ResourceKeys: claims, BoxUUID: uuid, Incarnation: uuid, SafeIntent: raw})
		must(err)
		must(s.Claim(ctx, r.ID))
		return r
	}
	pub := admit("image_publish", "publish", "box:"+source.Name, source.UUID, []byte(`{"source_box_id":"`+source.UUID+`"}`), nil)
	must(s.NativeAck(ctx, pub.ID, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"))
	must(s.FinalizePublishedImage(ctx, pub.ID, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", strings.Repeat("a", 64)))
	create := func(i int, clone bool) (OwnedBox, string) {
		t.Helper()
		name := fmt.Sprintf("p2-retired-target-%d", i)
		uuid := fmt.Sprintf("22222222-2222-4222-8222-%012d", i)
		in := ScopedCreateIntent{Schema: 2, Project: project, Bridge: bridge, Name: name, CPU: 1, MemoryMiB: 256, DiskGiB: 2, Options: json.RawMessage("{}")}
		claims := []string{imageClaim(pub.ID)}
		if clone {
			in.CloneSourceID, in.CloneSourceName = source.UUID, source.Name
			claims = []string{"box:" + source.Name}
		} else {
			in.ImageID = pub.ID
		}
		raw, err := json.Marshal(in)
		must(err)
		r := admit("box_create", name, "box:"+name, "", raw, claims)
		if clone {
			const child = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
			must(s.RecordClonePublicationAck(ctx, r.ID, child))
			must(s.RecordClonePublishedImage(ctx, r.ID, child, strings.Repeat("b", 64)))
		}
		pin := VerifiedCreateBinding{bridge, peerscope.QuarantineACL, fmt.Sprintf("02:16:3e:22:33:%02x", i), fmt.Sprintf("10.43.18.%d", i+40), fmt.Sprintf("fd43:18::%d", i+40)}
		ok, err := s.StageCreateBinding(ctx, r.ID, project, name, pin)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		must(s.NativeAck(ctx, r.ID, uuid))
		pin.ACL, err = peerscope.ACLName(project, bridge, uuid)
		must(err)
		must(s.FinalizeVerifiedScopedCreate(ctx, r.ID, project, name, uuid, pin))
		box, err := s.OwnedBox(ctx, project, uuid)
		must(err)
		return box, r.ID
	}
	imageBox, imageCreate := create(1, false)
	cloneBox, cloneCreate := create(2, true)
	n3DeleteOwned(t, s, source, token)
	n3DeleteOwned(t, s, imageBox, token)
	// This next Delete failed on the previous five-claim-only reader.
	n3DeleteOwned(t, s, cloneBox, token)
	for i, imageID := range []string{pub.ID, cloneCreate} {
		r := admit("image_delete", fmt.Sprintf("delete-image-%d", i), imageClaim(imageID), "", []byte(`{"image_id":"`+imageID+`"}`), nil)
		must(s.NativeAck(ctx, r.ID, fmt.Sprintf("cccccccc-cccc-4ccc-8ccc-%012d", i+1)))
		must(s.Verified(ctx, r.ID))
	}
	check := func() {
		t.Helper()
		ledger, err := s.ReadCompleteScopedNetworkAuditLedger(ctx, project, bridge)
		if err != nil || len(ledger.Retired) != 3 || len(ledger.Boxes) != 2 {
			t.Fatal(ledger, err)
		}
	}
	check()
	// Reject missing or surplus claims and missing child evidence. Each
	// negative is isolated in a transaction and rolled back afterward.
	for _, tc := range []struct {
		query string
		args  []any
	}{
		{"DELETE FROM operation_resource_claims WHERE operation_id=? AND resource_key=?", []any{imageCreate, imageClaim(pub.ID)}},
		{"INSERT INTO operation_resource_claims(operation_id,layer,resource_key) VALUES(?,?,?)", []any{imageCreate, project, "image:" + cloneCreate}},
		{"DELETE FROM operation_resource_claims WHERE operation_id=? AND resource_key=?", []any{cloneCreate, "box:" + source.Name}},
		{"DELETE FROM operation_events WHERE operation_id=? AND safe_detail LIKE 'ENV_CLONE_ACK:%'", []any{cloneCreate}},
	} {
		tx, err := s.db.BeginTx(ctx, nil)
		must(err)
		_, err = tx.ExecContext(ctx, tc.query, tc.args...)
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		_, err = readCompleteScopedNetworkAuditLedgerModeTx(ctx, tx, project, bridge, true)
		tx.Rollback()
		if err == nil {
			t.Fatal("invalid retained environment lineage accepted", tc.query)
		}
	}
	check()
}
