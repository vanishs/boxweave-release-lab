package install

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// A missing final receipt is not evidence of failure. This only admits the
// original durable quarantine intent; the caller must independently prove
// the complete native postimage. A present (including malformed) receipt
// is never replaced.
func stagePendingQuarantineIntent(dir string, uid uint32, origin nativePeerFreshJournalRecord) error {
	d, err := nativePeerFreshJournalOpenAt(dir, uid)
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err := os.Lstat(filepath.Join(dir, "quarantine-verified.json")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("STAGE_QUARANTINE_RECEIPT_NOT_ABSENT")
	}
	got, err := nativePeerFreshJournalRead(d, "QUARANTINE_DISPATCH_UNKNOWN")
	origin.Status = "QUARANTINE_DISPATCH_UNKNOWN"
	if err != nil || got != origin {
		return errors.New("STAGE_QUARANTINE_INTENT_UNVERIFIED")
	}
	return nil
}

// No native call in this path dispatches a mutation. The observed full
// postimage, original preimage and exact original intent are rechecked under
// the caller's maintenance lock immediately before no-replace publication.
func stageSettleQuarantineReceipt(ctx context.Context, p Plan, review StageRecoveryReview) error {
	r, _, err := nativePeerFreshVerifiedPlan()
	if err != nil || r.Project != p.Project {
		return errors.New("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
	}
	digest, err := stageRecoveryNative(ctx, p.Project, true)
	if err != nil || digest != review.NativeSHA256 || ctx.Err() != nil {
		return errors.New("STAGE_NATIVE_RECEIPT_REVIEW_CHANGED")
	}
	r.Status = "QUARANTINE_VERIFIED"
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return stageRecoveryPublishMode(filepath.Join(nativePeerFreshJournalDir, "quarantine-verified.json"), append(data, '\n'), 0600)
}
