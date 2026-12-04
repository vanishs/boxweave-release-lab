package state

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPR211ColdRecoveryReadOnlySource(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("local root observation fixture")
	}
	ctx := context.Background()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "ledger.sqlite")
	db, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	before := d1Contents(t, dir)
	cold, e := OpenColdReviewedRecovery(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = cold.ReadRootProjectRepairLedger(ctx, "user-1001", nil); e != nil {
		t.Fatal(e)
	}
	if _, e = cold.ReadRootProjectRepairLedger(ctx, "user-1001", &ProjectRepairRequest{}); e == nil {
		t.Fatal("cold witness granted remote authority")
	}
	if _, e = cold.snapshot.store.db.Exec("DELETE FROM credentials"); e == nil {
		t.Fatal("cold copy writable")
	}
	if e = cold.Close(); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, d1Contents(t, dir)) {
		t.Fatal("source files changed")
	}
}

func TestPR211ColdPendingCreateEvidenceParity(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("local root observation fixture")
	}
	ctx := context.Background()
	s, original, in, _ := p1CreateFixture(t, true)
	if e := s.Unknown(ctx, original.ID, "VERIFYING", "POSTCONDITION_UNVERIFIED"); e != nil {
		t.Fatal(e)
	}
	var seq int
	var name, path string
	if e := s.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); e != nil {
		t.Fatal(e)
	}
	live, e := OpenNetworkAuditReadOnly(path)
	if e != nil {
		t.Fatal(e)
	}
	want, e := live.ReadRootProjectRepairLedger(ctx, in.Project, nil)
	if e != nil {
		t.Fatal("live maintenance", e)
	}
	wantOriginal, e := live.ReadRootDiscardCreate(ctx, in.Project, in.Bridge, original.ID, p1UUID)
	if e != nil {
		t.Fatal("live original", e)
	}
	wantPolicy, e := live.ReadScopedTerminalPeerPolicy(ctx, in.Project, in.Bridge)
	if e != nil {
		t.Fatal("live policy", e)
	}
	wantNetwork, e := live.ReadNativeNetworkLedger(ctx, in.Project)
	if e != nil {
		t.Fatal("live network", e)
	}
	if e = live.Close(); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	before := d1Contents(t, filepath.Dir(path))
	cold, e := OpenColdReviewedRecovery(ctx, path)
	if e != nil {
		t.Fatal("cold open", e)
	}
	defer cold.Close()
	got, e := cold.ReadRootProjectRepairLedger(ctx, in.Project, nil)
	if e != nil || got.ObservationDigest() != want.ObservationDigest() {
		t.Fatal("cold maintenance parity", e)
	}
	gotOriginal, e := cold.ReadRootDiscardCreate(ctx, in.Project, in.Bridge, original.ID, p1UUID)
	if e != nil || !reflect.DeepEqual(gotOriginal, wantOriginal) {
		t.Fatal("cold original parity", e)
	}
	gotPolicy, e := cold.ReadScopedTerminalPeerPolicy(ctx, in.Project, in.Bridge)
	if e != nil || !reflect.DeepEqual(gotPolicy, wantPolicy) {
		t.Fatal("cold policy parity", e)
	}
	gotNetwork, e := cold.ReadNativeNetworkLedger(ctx, in.Project)
	if e != nil || !reflect.DeepEqual(gotNetwork, wantNetwork) {
		t.Fatal("cold network parity", e)
	}
	if e = cold.Close(); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, d1Contents(t, filepath.Dir(path))) {
		t.Fatal("source changed")
	}
}
