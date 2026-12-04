package install

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestForwardCandidateModeWithRestrictiveUmask(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "candidate")
	prev := syscall.Umask(0077)
	err := writeForwardCandidate(path, []byte("exact approved bytes"))
	syscall.Umask(prev)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0555 {
		t.Fatal("restricted actor cannot execute exact candidate", st, err)
	}
	if err = writeForwardCandidate(path, []byte("other")); err == nil {
		t.Fatal("overwrote original")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "exact approved bytes" {
		t.Fatal("candidate changed")
	}
}
