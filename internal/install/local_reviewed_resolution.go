package install

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/vanishs/boxweave/internal/state"
)

func reviewedLedgerKey(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }

type localReviewedTargetKey struct{}

func localReviewedTarget(ctx context.Context) (state.LocalReviewedTarget, bool) {
	v, ok := ctx.Value(localReviewedTargetKey{}).(state.LocalReviewedTarget)
	return v, ok
}

type LocalReviewedResolution struct {
	Project      string `json:"project"`
	OperationID  string `json:"operation_id"`
	OriginalID   string `json:"original_operation_id,omitempty"`
	Kind         string `json:"kind,omitempty"`
	State        string `json:"state"`
	Outcome      string `json:"outcome,omitempty"`
	Reason       string `json:"reason,omitempty"`
	ReviewSHA256 string `json:"review_sha256,omitempty"`
}

func localNoJournal(id string, stages ...string) bool {
	for _, stage := range stages {
		if _, e := os.Lstat(discardJournalPath(id, stage)); !errors.Is(e, os.ErrNotExist) {
			return false
		}
	}
	return true
}

// Local recovery here is strictly observation/settlement. In particular,
// it never invokes UpdateProject/DeleteInstance or uses the prior credential.
func observeLocalReviewedResolution(ctx context.Context, p Plan, id string) (LocalReviewedResolution, state.LocalReviewedSettlement, error) {
	view := LocalReviewedResolution{Project: p.Project, OperationID: id, State: "BLOCKED"}
	var out state.LocalReviewedSettlement
	if !offlineLocalReview(ctx) || !scopedLifecycleID.MatchString(id) {
		return view, out, errors.New("LOCAL_REVIEW_REQUIRES_STOPPED_CONTROLLER")
	}
	root, _, e := currentProjectRepairScope(ctx, p)
	if e != nil {
		return view, out, e
	}
	db, e := state.OpenColdReviewedRecovery(ctx, nativePeerRootInstalledDB)
	if e != nil {
		return view, out, e
	}
	target, e := db.ReadRootLocalReviewedTarget(ctx, p.Project, id)
	ce := db.Close()
	if e != nil {
		return view, out, e
	}
	if ce != nil {
		return view, out, ce
	}
	view.Kind, view.OriginalID = target.Kind, target.OriginalID
	out.Target = target
	ctx = context.WithValue(ctx, localReviewedTargetKey{}, target)
	switch target.Kind {
	case "PROJECT_REPAIR":
		const intent = "project-repair-intent"
		const dispatch = "project-repair-dispatch"
		const verified = "project-repair-verified"
		if localNoJournal(id, intent, dispatch, verified) {
			out.Outcome = "NO_NATIVE_DISPATCH"
			out.EvidenceSHA256 = nativePrepareStateDigest("no-project-dispatch-v1", target)
			break
		}
		var j reviewedProjectRepairJournal
		if e = discardJournalRead(id, intent, &j); e != nil {
			return view, out, e
		}
		if j.Schema != 1 || j.Project != target.Project || j.ReceiptID != id || j.TrackingID != target.TrackingID || j.ActorID != target.ActorID || j.ReviewSHA256 != target.ReviewSHA256 || j.LedgerKeySHA256 != target.KeySHA256 || j.HostSHA256 != root.HostSHA256 || j.GuardSHA256 != root.GuardSHA256 || j.BeforeSHA256 == j.AfterSHA256 {
			return view, out, state.ErrConflict
		}
		for _, h := range []string{j.KeySHA256, j.InstalledSHA256, j.LedgerSHA256, j.IdentitySHA256, j.TagSHA256, j.BeforeSHA256, j.AfterSHA256} {
			if !nativePeerGuardSHA256Valid(h) {
				return view, out, state.ErrConflict
			}
		}
		if localNoJournal(id, dispatch, verified) {
			out.Outcome = "NO_NATIVE_DISPATCH"
			out.EvidenceSHA256 = nativePrepareStateDigest("no-project-dispatch-v1", target, j)
			break
		}
		var marker string
		if e = discardJournalRead(id, dispatch, &marker); e != nil || marker != target.ReviewSHA256 {
			return view, out, errors.New("PROJECT_REPAIR_DISPATCH_UNVERIFIED")
		}
		for n := 0; n < 2; n++ {
			o := observeProjectRepairForRequest(ctx, p, nil, true)
			if !projectRepairScopeMatches(j, o) || o.review.State != "MATCH" || nativePrepareStateDigest("project-policy-config-v1", o.before) != j.AfterSHA256 {
				return view, out, errors.New("PROJECT_REPAIR_POSTSTATE_UNVERIFIED")
			}
		}
		out.Outcome = "PROJECT_POLICY_REPAIRED"
		out.EvidenceSHA256 = nativePrepareStateDigest("project-repair-verified-v1", j)
		var v ReviewedProjectRepairResult
		if e = discardJournalRead(id, verified, &v); e == nil {
			if v != (ReviewedProjectRepairResult{ReceiptID: id, TrackingID: target.TrackingID, ReviewSHA256: target.ReviewSHA256, EvidenceSHA256: out.EvidenceSHA256}) {
				return view, out, state.ErrConflict
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return view, out, e
		}
	case "DISCARD_CREATE":
		oid := target.OriginalID
		if localNoJournal(oid, "intent", "delete-dispatch", "delete-native", "verified") {
			out.Outcome = "NO_NATIVE_DISPATCH"
			out.EvidenceSHA256 = nativePrepareStateDigest("no-discard-dispatch-v1", target)
			break
		}
		var j discardCreateJournal
		if e = discardJournalRead(oid, "intent", &j); e != nil {
			return view, out, e
		}
		if j.Schema != 1 || j.Project != target.Project || j.Bridge != root.Bridge || j.HostSHA256 != root.HostSHA256 || j.GuardSHA256 != root.GuardSHA256 || j.OriginalID != oid || j.RecoveryID != id || j.TrackingID != target.TrackingID || j.Reviewer != "mcp:"+target.ActorID || j.LedgerKeySHA256 != target.KeySHA256 || j.ReviewSHA256 != target.ReviewSHA256 || !nativePeerGuardSHA256Valid(j.KeySHA256) || !nativePeerGuardSHA256Valid(j.OriginalSHA256) || !nativePeerGuardSHA256Valid(j.NativeSHA256) || j.NativeID == "" || !safePrereqName.MatchString(j.Name) {
			return view, out, state.ErrConflict
		}
		if j.NativePresence == "PRESENT" {
			var marker string
			if j.UUID == "" || discardJournalRead(oid, "delete-dispatch", &marker) != nil || marker != j.ReviewSHA256 {
				return view, out, errors.New("DISCARD_PRIOR_DISPATCH_UNVERIFIED")
			}
		} else if j.NativePresence != "ABSENT" || !localNoJournal(oid, "delete-dispatch", "delete-native") {
			return view, out, state.ErrConflict
		}
		var o discardCreateEvidence
		for n := 0; n < 2; n++ {
			o, e = observeDiscardCreateForRequest(ctx, p, oid, j.UUID, nil)
			if e != nil || o.review.NativePresence != "ABSENT" || o.original.OriginalSHA256 != j.OriginalSHA256 || o.original.Original.NativeID != j.NativeID || o.original.Original.Intent.Name != j.Name || o.review.UUID != j.UUID {
				return view, out, errors.New("DISCARD_NATIVE_ABSENCE_UNVERIFIED")
			}
		}
		proof := state.DiscardCreateProof{Project: j.Project, Bridge: j.Bridge, OriginalID: oid, OriginalSHA256: j.OriginalSHA256, NativeID: j.NativeID, UUID: j.UUID, ReviewSHA256: j.ReviewSHA256, EvidenceSHA256: nativePrepareStateDigest("discard-verified-v1", j, o.nativeSHA), AbsenceVerified: true}
		var v state.DiscardCreateProof
		if e = discardJournalRead(oid, "verified", &v); e == nil {
			if v != proof {
				return view, out, state.ErrConflict
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return view, out, e
		}
		out.Outcome, out.Discard, out.EvidenceSHA256 = "DISCARDED", &proof, proof.EvidenceSHA256
	default:
		return view, out, state.ErrInvalid
	}
	out.ReviewSHA256 = nativePrepareStateDigest("local-reviewed-resolution-v1", root.HostSHA256, root.GuardSHA256, target, out.Outcome, out.EvidenceSHA256)
	view.State, view.Outcome, view.ReviewSHA256 = "REVIEW_READY", out.Outcome, out.ReviewSHA256
	return view, out, nil
}

func ReviewLocalReviewedResolution(ctx context.Context, p Plan, id string) LocalReviewedResolution {
	v, _, e := observeLocalReviewedResolution(ctx, p, id)
	if e != nil {
		v.Reason = e.Error()
	}
	return v
}

func ApplyLocalReviewedResolution(ctx context.Context, p Plan, id, reviewer, approved string, settle func(state.LocalReviewedSettlement) (state.Receipt, error)) (state.Receipt, error) {
	if settle == nil || !nativePeerGuardSHA256Valid(approved) || !offlineLocalReview(ctx) {
		return state.Receipt{}, state.ErrInvalid
	}
	gate, e := openForwardGate(true)
	if e != nil {
		return state.Receipt{}, e
	}
	defer gate.Close()
	if e = forwardRequestLock(gate, true); e != nil {
		return state.Receipt{}, e
	}
	v, q, e := observeLocalReviewedResolution(ctx, p, id)
	if e != nil {
		return state.Receipt{}, e
	}
	if v.ReviewSHA256 != approved {
		return state.Receipt{}, errors.New("LOCAL_REVIEW_CHANGED")
	}
	if e = verifyOfflineRepairStopped(ctx, p); e != nil {
		return state.Receipt{}, e
	}
	q.Reviewer = reviewer
	return settle(q)
}
