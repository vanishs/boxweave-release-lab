package install

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestForwardOverlayEffects(t *testing.T) {
	base := []byte("[Service]\nNoNewPrivileges=true\nExecStart=/usr/local/bin/boxweave\n")
	effective := map[string]string{"NoNewPrivileges": "yes", "ProtectProc": "default", "ProcSubset": "all", "ProtectControlGroups": "no", "ProtectKernelTunables": "no", "PrivateNetwork": "no"}
	tests := []struct {
		name, overlay, want string
		reset               bool
	}{
		{"comment", "# harmless comment\n", "", false},
		{"metadata", "[Unit]\nDescription=Local display name\n", "", false},
		{"same scalar", "[Service]\nNoNewPrivileges=yes\n", "", false},
		{"lxc no-op subset", "[Service]\nProcSubset=all\nProtectProc=default\nProtectControlGroups=no\nProtectKernelTunables=no\nPrivateNetwork=no\nLoadCredential=\n", "", true},
		{"privilege change", "[Service]\nNoNewPrivileges=no\n", "UNIT_EFFECT_CHANGED:NoNewPrivileges", false},
		{"execution change", "[Service]\nExecStart=/bin/true\n", "UNIT_DIRECTIVE_REVIEW_REQUIRED", false},
		{"credential addition", "[Service]\nLoadCredential=x:/file\n", "UNIT_DIRECTIVE_REVIEW_REQUIRED", false},
		{"continued line", "[Unit]\nDescription=display \\\nExecStart=/bin/true\n", "UNIT_SYNTAX_REVIEW_REQUIRED", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reset, err := forwardOverlayEffect(base, [][]byte{[]byte(tt.overlay)}, effective)
			if reset != tt.reset || tt.want == "" && err != nil || tt.want != "" && (err == nil || err.Error() != tt.want) {
				t.Fatalf("want %q reset=%t, got %v reset=%t", tt.want, tt.reset, err, reset)
			}
		})
	}
	if _, err := forwardOverlayEffect(base, [][]byte{[]byte("[Service]\nNoNewPrivileges=no\n"), []byte("[Service]\nNoNewPrivileges=yes\n")}, effective); err != nil {
		t.Fatal(err)
	}
	effective["NoNewPrivileges"] = "no"
	if _, err := forwardOverlayEffect(base, [][]byte{[]byte("[Service]\nNoNewPrivileges=yes\n")}, effective); err == nil || !strings.Contains(err.Error(), "NoNewPrivileges") {
		t.Fatalf("effective mismatch not detected: %v", err)
	}
	if _, err := forwardOverlayEffect([]byte("[Service]\nLoadCredential=x:/file\n"), [][]byte{[]byte("[Service]\nLoadCredential=\n")}, effective); err == nil {
		t.Fatal("credential removal accepted")
	}
}

func TestForwardOverlayReviewBinding(t *testing.T) {
	r := ForwardUpgradeReview{Schema: 1, Baseline: ForwardBaseline}
	before := forwardReviewDigest(r)
	r.UnitOverlaySHA256 = strings.Repeat("a", 64)
	if before == forwardReviewDigest(r) {
		t.Fatal("overlay identity not bound")
	}
	before = forwardReviewDigest(r)
	r.UnitOverlaySHA256 = strings.Repeat("b", 64)
	if before == forwardReviewDigest(r) {
		t.Fatal("overlay change not bound")
	}
}

// Optional read-only witness on an installed nested development controller.
func TestForwardOverlayNestedObservation(t *testing.T) {
	if os.Getenv("BW_FORWARD_NESTED_OVERLAY_WITNESS") != "1" {
		t.Skip("not an installed nested fixture")
	}
	digest, blockers := forwardEffectiveUnits(context.Background(), Plan{UnitPath: "/etc/systemd/system/boxweave.service"})
	t.Logf("overlay digest=%s blockers=%v", digest, blockers)
	if digest == "" || len(blockers) != 1 || blockers[0] != "UPGRADE_EFFECTIVE_UNIT_REQUIRES_REVIEW:boxweave.service:UNIT_EFFECT_CHANGED:NoNewPrivileges" {
		t.Fatal("expected only the real control-service privilege difference on this fixture")
	}
}
