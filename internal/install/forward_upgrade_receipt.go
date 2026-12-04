package install

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// Receipt v2 distinguishes boot epochs from durable native structure. The
// pre-release v1 format is deliberately not converted or silently accepted.
const forwardReceiptSchema = 2

type ForwardUpgradeReceipt struct {
	// Derived by status only, never part of the persisted original receipt.
	CandidateState string                `json:"staged_candidate,omitempty"`
	RecoveryHint   string                `json:"recovery_hint,omitempty"`
	Schema         int                   `json:"schema"`
	Phase          string                `json:"phase"`
	Review         ForwardUpgradeReview  `json:"review"`
	SourceManifest Manifest              `json:"source_manifest"`
	NativeBefore   *ForwardNativeWitness `json:"native_before,omitempty"`
	NativeAfter    *ForwardNativeWitness `json:"native_after,omitempty"`
	LedgerSHA256   string                `json:"ledger_sha256,omitempty"`
	FilesSHA256    string                `json:"files_sha256,omitempty"`
}

func forwardTargetManifest(r ForwardUpgradeReceipt) Manifest {
	m := r.SourceManifest
	m.Version = r.Review.Target.Build.Version
	m.BuildCommit = r.Review.Target.Build.Commit
	m.BinarySHA256 = r.Review.Target.SHA256
	m.RestartRequired = false
	return m
}

func forwardManifestBytes(m Manifest) ([]byte, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	return append(b, '\n'), err
}

func validateForwardReceipt(r ForwardUpgradeReceipt) error {
	transition, err := forwardUpgradeTransition(r.Review.Source, r.Review.Target)
	if r.CandidateState != "" || r.RecoveryHint != "" || err != nil || transition != "FORWARD" || r.Schema != forwardReceiptSchema || r.Review.Schema != 1 ||
		r.Review.Baseline != ForwardBaseline || r.Review.Transition != transition ||
		r.Review.ReviewSHA256 != forwardReviewDigest(r.Review) ||
		!validRetirementReviewSHA(r.Review.HostSHA256) || !validRetirementReviewSHA(r.Review.ManifestSHA) ||
		!validRetirementReviewSHA(r.Review.UnitSHA256) ||
		(r.Review.UnitOverlaySHA256 != "" && !validRetirementReviewSHA(r.Review.UnitOverlaySHA256)) || r.SourceManifest.ForwardBaseline != ForwardBaseline ||
		r.SourceManifest.Schema != manifestSchema || r.SourceManifest.ScopedPeerMode != nativePeerFreshMode ||
		r.SourceManifest.Project != r.Review.Project || r.SourceManifest.Version != r.Review.Source.Build.Version ||
		r.SourceManifest.BuildCommit != r.Review.Source.Build.Commit || r.SourceManifest.BinarySHA256 != r.Review.Source.SHA256 ||
		r.SourceManifest.UnitSHA256 != r.Review.UnitSHA256 || r.SourceManifest.RestartRequired ||
		r.SourceManifest.ServiceUser != "boxweave" || r.SourceManifest.StateDir != "/var/lib/boxweave" ||
		r.SourceManifest.BinaryPath != "/usr/local/bin/boxweave" || r.SourceManifest.Socket != "/var/lib/incus/unix.socket.user" ||
		!slices.Contains([]string{"DRAINING", "SEALED", "ACTIVATING", "STARTING", "COMPLETE"}, r.Phase) {
		return errors.New("UPGRADE_RECEIPT_IDENTITY_UNVERIFIED")
	}
	if (r.Review.RetainedCreateID == "") != (r.Review.RetainedCreateSHA == "") ||
		r.Review.RetainedCreateID != "" && (!scopedLifecycleID.MatchString(r.Review.RetainedCreateID) ||
			!validRetirementReviewSHA(r.Review.RetainedCreateSHA) || r.Review.Pending != 1) {
		return errors.New("UPGRADE_RECEIPT_RETAINED_CREATE_INVALID")
	}
	if r.NativeBefore != nil && !r.NativeBefore.valid() {
		return errors.New("UPGRADE_RECEIPT_NATIVE_WITNESS_INVALID")
	}
	if r.Phase != "DRAINING" && (r.NativeBefore == nil ||
		!validRetirementReviewSHA(r.LedgerSHA256) || !validRetirementReviewSHA(r.FilesSHA256)) {
		return errors.New("UPGRADE_RECEIPT_SEALED_WITNESS_MISSING")
	}
	if r.Phase == "COMPLETE" {
		if r.NativeAfter == nil || r.NativeBefore == nil || !forwardNativeMatches(*r.NativeBefore, *r.NativeAfter) {
			return errors.New("UPGRADE_RECEIPT_POSTFLIGHT_WITNESS_MISSING_OR_CHANGED")
		}
	} else if r.NativeAfter != nil {
		return errors.New("UPGRADE_RECEIPT_PREMATURE_POSTFLIGHT_WITNESS")
	}
	return nil
}

func readForwardReceipt() (ForwardUpgradeReceipt, error) {
	var r ForwardUpgradeReceipt
	raw, st, err := diagnosticReadFile(forwardFencePath, 0, false, 65536)
	if err != nil {
		return r, err
	}
	if st.Mode().Perm() != 0644 || json.Unmarshal(raw, &r) != nil {
		return r, errors.New("UPGRADE_UNTRUSTED_RECEIPT")
	}
	return r, validateForwardReceipt(r)
}

// A root-owned, service-readable intent contains only digests and install
// identity, not credentials. Sync file before publication and parent after.
func writeForwardReceipt(r ForwardUpgradeReceipt) error {
	if err := validateForwardReceipt(r); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return forwardAtomicWrite(forwardFencePath, append(raw, '\n'), 0644, 0, 0)
}

func forwardSyncParent(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func forwardAtomicWrite(path string, data []byte, mode os.FileMode, uid, gid int) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".boxweave-forward-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chown(uid, gid); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return forwardSyncParent(path)
}
