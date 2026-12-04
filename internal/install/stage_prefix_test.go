package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStagePrefixDirectoryAndBinaryPublication(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-owned fixture")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "state")
	if err := stageRecoverDirectory(dir, os.Geteuid(), os.Getegid(), 0700); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(dir)
	if err != nil || before.Mode().Perm() != 0700 {
		t.Fatal("directory mode", err)
	}
	if err = stageRecoverDirectory(dir, 0, 0, 0755); err == nil {
		t.Fatal("replaced existing directory")
	}
	after, err := os.Stat(dir)
	if err != nil || !os.SameFile(before, after) || after.Mode().Perm() != 0700 {
		t.Fatal("directory identity changed")
	}
	alias := filepath.Join(parent, "alias")
	if err = os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	if err = stageRecoverDirectory(alias, 0, 0, 0700); err == nil {
		t.Fatal("replaced directory symlink")
	}
	path := filepath.Join(parent, "binary")
	if err = stageRecoveryPublishMode(path, []byte("exact candidate"), 0755); err != nil {
		t.Fatal(err)
	}
	if err = stageRecoveryPublishMode(path, []byte("different"), 0755); err == nil {
		t.Fatal("replaced binary")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "exact candidate" {
		t.Fatal("candidate changed")
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0755 {
		t.Fatal("binary mode", err)
	}
	if err = stageRecoveryPublishMode(filepath.Join(alias, "foreign"), []byte("bad"), 0755); err == nil {
		t.Fatal("followed parent symlink")
	}
}
