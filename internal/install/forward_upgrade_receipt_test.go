package install

import (
	"strings"
	"testing"
)

func testForwardReceipt() ForwardUpgradeReceipt {
	from, to := forwardTestIdentity("1.0.0", "a"), forwardTestIdentity("1.0.1", "b")
	r := ForwardUpgradeReview{Schema: 1, Baseline: ForwardBaseline, HostSHA256: strings.Repeat("a", 64),
		Project: "user-1002", Source: from, Target: to, UnitSHA256: strings.Repeat("c", 64),
		ManifestSHA: strings.Repeat("d", 64), Transition: "FORWARD"}
	r.ReviewSHA256 = forwardReviewDigest(r)
	return ForwardUpgradeReceipt{Schema: forwardReceiptSchema, Phase: "DRAINING", Review: r, SourceManifest: Manifest{
		Schema: manifestSchema, ScopedPeerMode: nativePeerFreshMode, ForwardBaseline: ForwardBaseline,
		Version: from.Build.Version, BuildCommit: from.Build.Commit, BinarySHA256: from.SHA256,
		UnitSHA256: r.UnitSHA256, Project: r.Project, ServiceUser: "boxweave", StateDir: "/var/lib/boxweave",
		BinaryPath: "/usr/local/bin/boxweave", Socket: "/var/lib/incus/unix.socket.user"}}
}

func TestForwardReceiptValidation(t *testing.T) {
	r := testForwardReceipt()
	if err := validateForwardReceipt(r); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"SEALED", "ACTIVATING", "STARTING", "COMPLETE"} {
		x := r
		x.Phase = phase
		if validateForwardReceipt(x) == nil {
			t.Fatal("accepted unsealed receipt", phase)
		}
		x.NativeBefore = &ForwardNativeWitness{BootSHA256: strings.Repeat("a", 64), StructureSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64)}
		x.LedgerSHA256, x.FilesSHA256 = strings.Repeat("b", 64), strings.Repeat("c", 64)
		if phase == "COMPLETE" {
			if validateForwardReceipt(x) == nil {
				t.Fatal("accepted missing postflight witness")
			}
			w := *x.NativeBefore
			x.NativeAfter = &w
		}
		if err := validateForwardReceipt(x); err != nil {
			t.Fatal(phase, err)
		}
	}
	for _, change := range []func(*ForwardUpgradeReceipt){
		func(x *ForwardUpgradeReceipt) { x.Phase = "ROLLBACK" },
		func(x *ForwardUpgradeReceipt) { x.Schema = 1 },
		func(x *ForwardUpgradeReceipt) { x.Review.Target.Build.Version = "0.0.1" },
		func(x *ForwardUpgradeReceipt) { x.Review.Target.SHA256 = strings.Repeat("c", 64) },
		func(x *ForwardUpgradeReceipt) { x.SourceManifest.Project = "foreign" },
		func(x *ForwardUpgradeReceipt) { x.SourceManifest.StateDir = "/tmp/foreign" },
		func(x *ForwardUpgradeReceipt) { x.SourceManifest.BinarySHA256 = x.Review.Target.SHA256 },
	} {
		x := r
		change(&x)
		if validateForwardReceipt(x) == nil {
			t.Fatal("accepted changed original receipt", x)
		}
	}
	m := forwardTargetManifest(r)
	if m.Version != r.Review.Target.Build.Version || m.BinarySHA256 != r.Review.Target.SHA256 ||
		m.Project != r.SourceManifest.Project || m.UnitSHA256 != r.SourceManifest.UnitSHA256 ||
		m.StateDir != r.SourceManifest.StateDir || m.ForwardBaseline != r.SourceManifest.ForwardBaseline {
		t.Fatal("target manifest did not preserve scope")
	}
}
