package diagnostic

import (
	"github.com/vanishs/boxweave/internal/install"
	"strings"
	"testing"
)

func TestStagedInstallationNavigationNotHealth(t *testing.T) {
	for _, state := range []string{"STAGED", "REVIEW_READY", "BLOCKED"} {
		r := NewReport("user-1001")
		r.Installation = install.DiagnosticInstallation{Mode: "UNVERIFIED", ServiceUnit: "INACTIVE", ActivationPending: true, StageRecovery: &install.StageRecoveryReview{State: state}}
		r.ClassifyInstallation()
		out := Summarize(r, 0)
		if out.Status == "HEALTHY_OBSERVED" {
			t.Fatal(state)
		}
		joined := strings.Join(out.Next, "\n")
		switch state {
		case "STAGED":
			if !strings.Contains(joined, "install-activate") || len(r.Issues) != 1 || r.Issues[0].Code != "INSTALL_ACTIVATION_PENDING" {
				t.Fatal(r.Issues, joined)
			}
		case "REVIEW_READY":
			if !strings.Contains(joined, "recover --install-stage --plan") || len(r.Issues) != 1 || r.Issues[0].Code != "INSTALL_STAGE_RECOVERY_AVAILABLE" {
				t.Fatal(r.Issues, joined)
			}
		default:
			if strings.Contains(joined, "sudo boxweave install-activate") || !strings.Contains(joined, "stage_recovery.reason") {
				t.Fatal(joined)
			}
		}
	}
}
