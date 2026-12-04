package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestForwardAdmissionAndLifetimeLocksAreIndependent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gate")
	root, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	life, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer life.Close()
	if err = unix.Flock(int(life.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	request, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = forwardRequestLock(request, false); err != nil {
		t.Fatal(err)
	}
	if forwardRequestLock(root, true) == nil {
		t.Fatal("active request was not fenced")
	}
	request.Close()
	if err = forwardRequestLock(root, true); err != nil {
		t.Fatal(err)
	}
	late, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Close()
	if forwardRequestLock(late, false) == nil {
		t.Fatal("late request crossed exclusive drain")
	}
	if unix.Flock(int(root.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
		t.Fatal("live writer was not fenced")
	}
	life.Close()
	if err = unix.Flock(int(root.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
}

func TestPR211ReviewedRequestGateWaitsForReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gate")
	root, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	reader, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	if e = forwardRequestLock(reader, false); e != nil {
		t.Fatal(e)
	}
	cancelled, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if e = waitReviewedRequestGate(cancelled, root); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal("reader lock bypassed", e)
	}
	done := make(chan error, 1)
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	go func() { done <- waitReviewedRequestGate(ctx, root) }()
	select {
	case e := <-done:
		t.Fatal("acquired while reader held lock", e)
	case <-time.After(80 * time.Millisecond):
	}
	reader.Close()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	late, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer late.Close()
	if forwardRequestLock(late, false) == nil {
		t.Fatal("late reader crossed reviewed gate")
	}
}
