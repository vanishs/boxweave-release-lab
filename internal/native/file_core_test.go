package native

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

type fileInfoFixture struct {
	name string
	size int64
	mode os.FileMode
}

func (i fileInfoFixture) Name() string       { return i.name }
func (i fileInfoFixture) Size() int64        { return i.size }
func (i fileInfoFixture) Mode() os.FileMode  { return i.mode }
func (i fileInfoFixture) ModTime() time.Time { return time.Unix(100, 0) }
func (i fileInfoFixture) IsDir() bool        { return i.mode.IsDir() }
func (i fileInfoFixture) Sys() any           { return nil }

type lstatFixture map[string]os.FileInfo

func (f lstatFixture) Lstat(p string) (os.FileInfo, error) {
	if i := f[p]; i != nil {
		return i, nil
	}
	return nil, os.ErrNotExist
}

func TestP1PathComponents(t *testing.T) {
	f := lstatFixture{"/tmp": fileInfoFixture{name: "tmp", mode: os.ModeDir},
		"/tmp/a":    fileInfoFixture{name: "a", mode: os.ModeSymlink},
		"/tmp/file": fileInfoFixture{name: "file", size: 3}}
	if err := verifyGuestComponents(f, "/tmp/a/child", "file", true); !errors.Is(err, ErrNativeUnsupported) {
		t.Fatal(err)
	}
	if err := verifyGuestComponents(f, "/tmp/a", "file", false); !errors.Is(err, ErrNativeUnsupported) {
		t.Fatal(err)
	}
	if err := verifyGuestComponents(f, "/tmp/a", "file", true); !errors.Is(err, ErrGuestFileExists) {
		t.Fatal(err)
	}
	if err := verifyGuestComponents(f, "/tmp/new", "file", true); err != nil {
		t.Fatal(err)
	}
	if err := verifyGuestComponents(f, "/tmp/missing/new", "file", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	i, err := inspectGuestComponents(f, "/tmp/a", "metadata", false)
	if err != nil || guestFileType(i) != "symlink" {
		t.Fatal(i, err)
	}
}

func TestP1SessionStateAndCancellation(t *testing.T) {
	if !guestFileStateAllowed("Running") {
		t.Fatal("legacy Running denied")
	}
	if !guestFileStateAllowed("Stopped") {
		t.Fatal("certified stopped state denied")
	}
	for _, s := range []string{"Starting", "Stopping", "Frozen", "Error", ""} {
		if guestFileStateAllowed(s) {
			t.Fatal(s)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	a, b := net.Pipe()
	defer b.Close()
	cleanup := watchGuestFileConnection(ctx, a)
	defer cleanup()
	cancel()
	_ = b.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := b.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("connection not promptly closed: %v", err)
	}
	cleanup()
}

func TestP1DirectoryCoverage(t *testing.T) {
	a := fileInfoFixture{name: "a", size: 1}
	z := fileInfoFixture{name: "z", mode: os.ModeDir}
	for _, tc := range []struct {
		infos    []os.FileInfo
		limit    int
		wire     bool
		complete bool
		covered  int
		reason   string
	}{
		{[]os.FileInfo{z, a}, 2, false, true, 2, ""},
		{[]os.FileInfo{z, a}, 1, false, false, 1, "entry_budget"},
		{[]os.FileInfo{a}, 2, true, false, 1, "wire_budget"},
		{[]os.FileInfo{a, a}, 2, false, false, 2, "invalid_metadata"},
		{[]os.FileInfo{fileInfoFixture{name: "bad/name"}}, 2, false, false, 1, "invalid_metadata"},
	} {
		got := observeGuestDirectory(tc.infos, tc.limit, tc.wire)
		if got.Complete != tc.complete || got.CoveredEntries != tc.covered || got.IncompleteReason != tc.reason {
			t.Fatalf("%+v", got)
		}
		if tc.complete && got.Entries[0].Name != "a" {
			t.Fatal(got)
		}
	}
}

func TestP1DigestCoverage(t *testing.T) {
	for _, n := range []int64{0, 2, 6, 10} {
		reader := strings.NewReader("abcdef")
		out, err := digestGuestPrefix(reader, 6, n)
		want := min(n, 6)
		if err != nil || out.CoveredBytes != want || out.Complete != (want == 6) || out.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("abcdef"[:want]))) || reader.Len() != 6-int(want) {
			t.Fatalf("%+v %v", out, err)
		}
	}
	if _, err := digestGuestPrefix(strings.NewReader("a"), 2, 2); !errors.Is(err, ErrUnverified) {
		t.Fatal(err)
	}
	if _, err := digestGuestPrefix(strings.NewReader("a"), 1, MaxGuestScanBytes+1); !errors.Is(err, ErrNativeUnsupported) {
		t.Fatal(err)
	}
}
