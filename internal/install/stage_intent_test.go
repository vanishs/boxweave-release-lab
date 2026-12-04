package install

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageIntentBindsOriginalCandidateAndReview(t *testing.T) {
	e := pr178FreshEvidence(t)
	r := nativePeerFreshGuardReviewFrom(strings.Repeat("c", 64), e)
	o := nativePeerFreshJournalRecord{Schema: 1, Mode: r.Mode, HostSHA256: r.HostSHA256, Project: r.Project, Bridge: r.Bridge, NativeSHA256: r.NativeSHA256, GuardSHA256: r.GuardSHA256, IPv4CIDR: r.IPv4CIDR, IPv6CIDR: r.IPv6CIDR, Status: "DISPATCH_UNKNOWN"}
	p := Plan{User: "boxweave", Project: r.Project, Socket: "/var/lib/incus/unix.socket.user", StateDir: "/var/lib/boxweave", BinaryPath: "/usr/local/bin/boxweave", UnitPath: "/etc/systemd/system/boxweave.service"}
	b := BuildIdentity{Version: "1.0.0-dev.test", Commit: strings.Repeat("a", 40), ForwardBaseline: ForwardBaseline, StateSchema: ForwardStateSchema}
	m := Manifest{Schema: manifestSchema, Version: b.Version, BuildCommit: b.Commit, ForwardBaseline: ForwardBaseline, ScopedPeerMode: nativePeerFreshMode, Project: p.Project, ServiceUser: p.User, Socket: p.Socket, StateDir: p.StateDir, BinaryPath: p.BinaryPath, RestartRequired: true, UnitSHA256: diagnosticHash([]byte(unit(p))), BinarySHA256: strings.Repeat("d", 64)}
	i := freshStageIntent{1, o, r, m, b}
	if !freshStageIntentMatches(i, o, p) {
		t.Fatal("exact original refused")
	}
	for _, change := range []func(*freshStageIntent){
		func(i *freshStageIntent) { i.NativeReview.NativeSHA256 = strings.Repeat("e", 64) },
		func(i *freshStageIntent) { i.NativeReview.ReviewSHA256 = strings.Repeat("e", 64) },
		func(i *freshStageIntent) { i.Manifest.BuildCommit = strings.Repeat("b", 40) },
		func(i *freshStageIntent) { i.Manifest.RestartRequired = false },
		func(i *freshStageIntent) { i.Build.StateSchema = 1 },
	} {
		bad := i
		change(&bad)
		if freshStageIntentMatches(bad, o, p) {
			t.Fatal("invalid original accepted")
		}
	}
	d, err := nativePeerFreshJournalCreateAt(filepath.Join(t.TempDir(), "journal"), uint32(os.Geteuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = writeFreshStageIntent(d, o, r, m, b); err != nil {
		t.Fatal(err)
	}
	if err = writeFreshStageIntent(d, o, r, m, b); err == nil {
		t.Fatal("overwrote original intent")
	}
	raw, err := os.ReadFile(filepath.Join(d.Name(), freshStageIntentName))
	if err != nil {
		t.Fatal(err)
	}
	var got freshStageIntent
	if json.Unmarshal(raw, &got) != nil || got != i {
		t.Fatal("original differs", got)
	}
}
func TestStageRecoverManifestNoOverwrite(t *testing.T) {
	d := t.TempDir()
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	p := Plan{StateDir: d}
	m := Manifest{Version: "original"}
	if err := stageRecoverManifest(p, m, os.Geteuid(), os.Getegid()); err != nil {
		t.Fatal(err)
	}
	m.Version = "new"
	if err := stageRecoverManifest(p, m, os.Geteuid(), os.Getegid()); err == nil {
		t.Fatal("overwrote original")
	}
	raw, err := os.ReadFile(manifestPath(p))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "original") {
		t.Fatal(string(raw))
	}
	// Existing finalized installation is never treated as a missing prefix.
}
