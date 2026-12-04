package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStageRecoveryManifestContract(t *testing.T) {
	p := Plan{User: "boxweave", Project: "user-1001", Socket: "/var/lib/incus/unix.socket.user", StateDir: "/var/lib/boxweave", BinaryPath: "/usr/local/bin/boxweave", UnitPath: "/etc/systemd/system/boxweave.service"}
	m := Manifest{Schema: manifestSchema, Version: "1.0.0-dev.test", BuildCommit: "1234567890123456789012345678901234567890", ScopedPeerMode: nativePeerFreshMode,
		ForwardBaseline: ForwardBaseline, Project: p.Project, ServiceUser: p.User, StateDir: p.StateDir, BinaryPath: p.BinaryPath, Socket: p.Socket,
		RestartRequired: true, UnitSHA256: diagnosticHash([]byte(unit(p))), BinarySHA256: diagnosticHash([]byte("candidate"))}
	if !stageRecoveryManifestValid(m, p) {
		t.Fatal("exact Stage manifest refused")
	}
	for _, alter := range []func(*Manifest){
		func(x *Manifest) { x.RestartRequired = false }, func(x *Manifest) { x.ServiceActive = true },
		func(x *Manifest) { x.UnitSHA256 = "wrong" }, func(x *Manifest) { x.Project = "user-1002" },
		func(x *Manifest) { x.RetirementUnitSHA256 = x.BinarySHA256 }, func(x *Manifest) { x.ForwardBaseline = "old" },
	} {
		x := m
		alter(&x)
		if stageRecoveryManifestValid(x, p) {
			t.Fatal("unverified manifest accepted", x)
		}
	}
}
func TestStageRecoveryPublishNeverReplaces(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-owned local fixture")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "controller.service")
	if err := stageRecoveryPublish(path, []byte("exact")); err != nil {
		t.Fatal(err)
	}
	if err := stageRecoveryPublish(path, []byte("replacement")); err == nil {
		t.Fatal("replaced original")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "exact" {
		t.Fatal("original lost")
	}
	if err = os.Symlink(path, filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	if err = stageRecoveryPublish(filepath.Join(dir, "alias"), []byte("bad")); err == nil {
		t.Fatal("replaced symlink")
	}
}
