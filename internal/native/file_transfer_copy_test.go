package native

import (
	"bytes"
	"context"
	"errors"
	"github.com/pkg/sftp"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestTransferExclusiveProtocol(t *testing.T) {
	dir := t.TempDir()
	// A private local SFTP fixture exercises the real wire protocol without
	// advertising a product Tool or connecting to a shared daemon.
	a, b := net.Pipe()
	srv, e := sftp.NewServer(a)
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan struct{})
	go func() { defer close(done); defer srv.Close(); _ = srv.Serve() }()
	defer func() { _ = a.Close(); _ = b.Close(); <-done }()
	c, e := sftp.NewClientPipe(b, b)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	ctx := context.Background()
	verify := func() error { return nil }
	p := filepath.Join(dir, "new")
	payload := bytes.Repeat([]byte{7, 8, 9}, 128<<10)
	authorized := 0
	got, e := publishGuestObserved(ctx, c, p, int64(len(payload)), bytes.NewReader(payload), "", verify, verify, func() error {
		authorized++
		return nil
	})
	if e != nil || got.Bytes != int64(len(payload)) || authorized != 1 {
		t.Fatalf("publish %+v %v", got, e)
	}
	data, e := os.ReadFile(p)
	if e != nil || !bytes.Equal(data, payload) {
		t.Fatal("independent readback mismatch")
	}
	if _, e = publishGuestObserved(ctx, c, p, 1, bytes.NewReader([]byte{1}), "", verify, verify, verify); !errors.Is(e, ErrGuestFileExists) {
		t.Fatal(e)
	}
	data, e = os.ReadFile(p)
	if e != nil || !bytes.Equal(data, payload) {
		t.Fatal("collision changed bytes")
	}
	missing := filepath.Join(dir, "missing")
	deny := func() error { return ErrUnverified }
	if _, e = publishGuestObserved(ctx, c, missing, 1, bytes.NewReader([]byte{1}), "", deny, verify, verify); !errors.Is(e, ErrGuestFilePreDispatchDenied) {
		t.Fatal(e)
	}
	if _, e = os.Lstat(missing); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("preflight effect")
	}
	denied := filepath.Join(dir, "auth-denied")
	revoked := errors.New("fixture credential revoked")
	if _, e = publishGuestObserved(ctx, c, denied, 1, bytes.NewReader([]byte{1}), "", verify, verify, func() error {
		return revoked
	}); !errors.Is(e, ErrGuestFilePreDispatchDenied) || !errors.Is(e, revoked) {
		t.Fatal("lost pre-dispatch authorization refusal", e)
	}
	if _, e = os.Lstat(denied); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("denied authorization created target", e)
	}
	if _, e = publishGuestObserved(ctx, c, denied, 1, bytes.NewReader([]byte{1}), "", verify, verify, nil); !errors.Is(e, ErrGuestFilePreDispatchDenied) {
		t.Fatal("missing fence accepted", e)
	}
	if _, e = os.Lstat(denied); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("missing fence created target", e)
	}
	partial := filepath.Join(dir, "partial")
	if _, e = publishGuestObserved(ctx, c, partial, 2, bytes.NewReader([]byte{1}), "", verify, verify, verify); !errors.Is(e, ErrUnverified) {
		t.Fatal(e)
	}
	if _, e = os.Lstat(partial); e != nil {
		t.Fatal("ambiguous target evidence not retained", e)
	}
}
