package state

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransferPrivateStageAndExactIdentity(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	id := strings.Repeat("a", 32)
	identity, e := s.createTransferStage(id)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.createTransferStage(id); !errors.Is(e, os.ErrExist) {
		t.Fatal("exclusive stage", e)
	}
	first := bytes.Repeat([]byte("x"), int(TransferDefaultChunkBytes))
	last := []byte("final")
	if e = s.writeTransferRange(ctx, id, identity, 0, first, hashTransferBytes(first)); e != nil {
		t.Fatal(e)
	}
	if e = s.writeTransferRange(ctx, id, identity, 0, first, hashTransferBytes(first)); e == nil {
		t.Fatal("overlap accepted")
	}
	if e = s.writeTransferRange(ctx, id, identity, int64(len(first))+1, last, hashTransferBytes(last)); e == nil {
		t.Fatal("gap accepted")
	}
	if e = s.writeTransferRange(ctx, id, identity, int64(len(first)), last, hashTransferBytes(last)); e != nil {
		t.Fatal(e)
	}
	all := append(first, last...)
	f, e := s.verifyTransferStage(ctx, id, identity, int64(len(all)), hashTransferBytes(all))
	if e != nil {
		t.Fatal(e)
	}
	got, e := io.ReadAll(f)
	f.Close()
	if e != nil || !bytes.Equal(got, all) {
		t.Fatal("stage mismatch", e)
	}
	if _, e = s.verifyTransferStage(ctx, id, identity, int64(len(all)), hashTransferBytes(first)); e == nil {
		t.Fatal("wrong digest accepted")
	}
	if _, e = s.verifyTransferStage(ctx, id, transferStageIdentity{identity.Device, "999999999"}, int64(len(all)), hashTransferBytes(all)); e == nil {
		t.Fatal("wrong identity accepted")
	}
	p := filepath.Join(s.transferDirectory(), id)
	if e = os.Link(p, p+".alias"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.verifyTransferStage(ctx, id, identity, int64(len(all)), hashTransferBytes(all)); e == nil {
		t.Fatal("hardlink accepted")
	}
}

func TestTransferSchema8FreshExact(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if e := s.validateExistingSchemaContext(ctx); e != nil {
		t.Fatal(e)
	}
	var v, n int
	if e := s.db.QueryRow("SELECT version FROM schema_version").Scan(&v); e != nil || v != 8 {
		t.Fatal(v, e)
	}
	if e := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('file_transfers','file_transfer_ranges','file_transfer_live_offset','file_transfer_one_pending','file_transfer_ranges_by_begin')").Scan(&n); e != nil || n != 5 {
		t.Fatal(n, e)
	}
	if _, e := s.db.Exec("UPDATE schema_version SET version=7"); e != nil {
		t.Fatal(e)
	}
	if e := s.validateExistingSchemaContext(ctx); e == nil {
		t.Fatal("schema 7 accepted")
	}
}
