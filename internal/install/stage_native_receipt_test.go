package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagePendingQuarantineIntent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journal")
	d, err := nativePeerFreshJournalCreateAt(dir, uint32(os.Geteuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	origin := nativePeerFreshJournalRecord{Schema: 1, Mode: nativePeerFreshMode, HostSHA256: strings.Repeat("a", 64),
		Project: "user-1001", Bridge: "incusbr0", NativeSHA256: strings.Repeat("b", 64), GuardSHA256: strings.Repeat("c", 64),
		IPv4CIDR: "10.20.30.1/24", IPv6CIDR: "fd42::1/64", Status: "INITIAL_GUARD_VERIFIED"}
	if err := stagePendingQuarantineIntent(dir, uint32(os.Geteuid()), origin); err == nil {
		t.Fatal("missing original intent admitted")
	}
	intent := origin
	intent.Status = "QUARANTINE_DISPATCH_UNKNOWN"
	if err := nativePeerFreshJournalWrite(d, intent); err != nil {
		t.Fatal(err)
	}
	if err := stagePendingQuarantineIntent(dir, uint32(os.Geteuid()), origin); err != nil {
		t.Fatal(err)
	}
	wrong := origin
	wrong.NativeSHA256 = strings.Repeat("d", 64)
	if err := stagePendingQuarantineIntent(dir, uint32(os.Geteuid()), wrong); err == nil {
		t.Fatal("foreign original admitted")
	}
	path := filepath.Join(dir, "quarantine-verified.json")
	if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stagePendingQuarantineIntent(dir, uint32(os.Geteuid()), origin); err == nil {
		t.Fatal("existing corrupt receipt admitted")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "damaged" {
		t.Fatal("existing receipt changed")
	}
}
