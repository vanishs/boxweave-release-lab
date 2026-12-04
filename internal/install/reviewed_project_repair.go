package install

import (
	"context"
	"errors"
	"os"

	"github.com/vanishs/boxweave/internal/state"
)

// No raw Project configuration or native authority travels over the socket.
type ReviewedProjectRepairResult struct {
	ReceiptID      string `json:"operation_id"`
	TrackingID     string `json:"tracking_id"`
	ReviewSHA256   string `json:"review_sha256"`
	EvidenceSHA256 string `json:"evidence_sha256"`
}

type reviewedProjectRepairJournal struct {
	Schema                                                           int
	Project, ReceiptID, TrackingID, ActorID, KeySHA256, ReviewSHA256 string
	HostSHA256, GuardSHA256, IdentitySHA256, LedgerSHA256            string
	InstalledSHA256, TagSHA256, BeforeSHA256, AfterSHA256            string
	LedgerKeySHA256                                                  string
}

func projectRepairJournalMatches(j reviewedProjectRepairJournal, r state.ProjectRepairRequest, receipt state.Receipt) bool {
	if j.Schema != 1 || j.Project != r.Layer || j.ReceiptID != receipt.ID || j.TrackingID != receipt.TrackingID || j.ActorID != r.ActorID || j.KeySHA256 != nativePrepareStateDigest("project-repair-key-v1", r.Key) || j.ReviewSHA256 != r.ReviewSHA256 || j.BeforeSHA256 == j.AfterSHA256 {
		return false
	}
	for _, h := range []string{j.HostSHA256, j.GuardSHA256, j.IdentitySHA256, j.LedgerSHA256, j.InstalledSHA256, j.TagSHA256, j.BeforeSHA256, j.AfterSHA256} {
		if !nativePeerGuardSHA256Valid(h) {
			return false
		}
	}
	return true
}

func projectRepairScopeMatches(j reviewedProjectRepairJournal, o projectRepairEvidence) bool {
	return o.client != nil && o.review.Reason == "" && o.hostSHA == j.HostSHA256 && o.guardSHA == j.GuardSHA256 && o.installedSHA == j.InstalledSHA256 && o.ledgerSHA == j.LedgerSHA256
}

// Use the same native scope, policy and reviewed preimage as local CLI.
// The Root-owned immutable intent and dispatch marker precede the single
// synchronous Incus UpdateProject call. Resume observes; it never resends an
// already-dispatched request, including when its native response was lost.
func ApplyReviewedProjectPolicy(ctx context.Context, p Plan, r state.ProjectRepairRequest, receipt state.Receipt) (ReviewedProjectRepairResult, error) {
	var zero ReviewedProjectRepairResult
	if os.Geteuid() != 0 || p.Project != r.Layer || state.ValidateProjectRepairRequest(r) != nil || !scopedLifecycleID.MatchString(receipt.ID) {
		return zero, state.ErrInvalid
	}
	gate, e := openForwardGate(true)
	if e != nil {
		return zero, e
	}
	defer gate.Close()
	if e = waitReviewedRequestGate(ctx, gate); e != nil {
		return zero, e
	}
	checkAdmission := func() error {
		db, e := state.OpenNetworkAuditReadOnly(nativePeerRootInstalledDB)
		if e != nil {
			return e
		}
		defer db.Close()
		got, e := db.ReadRootProjectRepairAdmission(ctx, r)
		if e != nil {
			return e
		}
		if got.ID != receipt.ID || got.TrackingID != receipt.TrackingID || (got.State != "DISPATCHING" && got.State != "UNKNOWN") {
			return state.ErrConflict
		}
		return nil
	}
	if e = checkAdmission(); e != nil {
		return zero, e
	}
	if _, _, e = currentProjectRepairScope(ctx, p); e != nil {
		return zero, e
	}
	const intentStage = "project-repair-intent"
	const dispatchStage = "project-repair-dispatch"
	const verifiedStage = "project-repair-verified"
	var j reviewedProjectRepairJournal
	e = discardJournalRead(receipt.ID, intentStage, &j)
	if errors.Is(e, os.ErrNotExist) {
		for _, stage := range []string{dispatchStage, verifiedStage} {
			if _, e = os.Lstat(discardJournalPath(receipt.ID, stage)); !errors.Is(e, os.ErrNotExist) {
				return zero, errors.New("PROJECT_REPAIR_ORPHAN_JOURNAL_UNVERIFIED")
			}
		}
		o := observeProjectRepairForRequest(ctx, p, &r, false)
		if !o.review.Repairable || o.review.ReviewSHA256 != r.ReviewSHA256 {
			return zero, state.PreDispatchError{Class: "PROJECT_REPAIR_PREIMAGE_CHANGED_OR_BLOCKED"}
		}
		j = reviewedProjectRepairJournal{Schema: 1, Project: r.Layer, ReceiptID: receipt.ID, TrackingID: receipt.TrackingID, ActorID: r.ActorID, KeySHA256: nativePrepareStateDigest("project-repair-key-v1", r.Key), LedgerKeySHA256: reviewedLedgerKey(r.Key), ReviewSHA256: r.ReviewSHA256, HostSHA256: o.hostSHA, GuardSHA256: o.guardSHA, IdentitySHA256: o.identitySHA, LedgerSHA256: o.ledgerSHA, InstalledSHA256: o.installedSHA, TagSHA256: nativePrepareStateDigest("project-policy-etag-v1", o.tag), BeforeSHA256: nativePrepareStateDigest("project-policy-config-v1", o.before), AfterSHA256: nativePrepareStateDigest("project-policy-config-v1", o.after)}
		if !projectRepairJournalMatches(j, r, receipt) {
			return zero, state.ErrConflict
		}
		if e = checkAdmission(); e != nil {
			return zero, e
		}
		if e = discardJournalWrite(receipt.ID, intentStage, j); e != nil {
			return zero, e
		}
	} else if e != nil {
		return zero, e
	}
	if !projectRepairJournalMatches(j, r, receipt) || j.LedgerKeySHA256 != reviewedLedgerKey(r.Key) {
		return zero, state.ErrConflict
	}
	return completeReviewedProjectRepair(j, r, receipt, func(proveMatch bool) projectRepairEvidence {
		return observeProjectRepairForRequest(ctx, p, &r, proveMatch)
	}, checkAdmission, func(stage string, v any) error {
		return discardJournalRead(receipt.ID, stage, v)
	}, func(stage string, v any) error {
		return discardJournalWrite(receipt.ID, stage, v)
	})
}

// The private post-admission state machine retains the exact reviewed
// preimage and never repeats a dispatched native update. Production calls
// only with fixed journal paths and independently verified observations.
func completeReviewedProjectRepair(j reviewedProjectRepairJournal, r state.ProjectRepairRequest, receipt state.Receipt, observe func(bool) projectRepairEvidence, checkAdmission func() error, read func(string, any) error, write func(string, any) error) (ReviewedProjectRepairResult, error) {
	var zero ReviewedProjectRepairResult
	const dispatchStage = "project-repair-dispatch"
	const verifiedStage = "project-repair-verified"
	var dispatch string
	de := read(dispatchStage, &dispatch)
	if de != nil && !errors.Is(de, os.ErrNotExist) {
		return zero, de
	}
	var verified ReviewedProjectRepairResult
	ve := read(verifiedStage, &verified)
	if ve != nil && !errors.Is(ve, os.ErrNotExist) {
		return zero, ve
	}
	if de == nil && dispatch != j.ReviewSHA256 {
		return zero, state.ErrConflict
	}
	if errors.Is(de, os.ErrNotExist) {
		if ve == nil {
			return zero, state.ErrConflict
		}
		o := observe(false)
		if !projectRepairScopeMatches(j, o) || !o.review.Repairable || nativePrepareStateDigest("project-policy-etag-v1", o.tag) != j.TagSHA256 || nativePrepareStateDigest("project-policy-config-v1", o.before) != j.BeforeSHA256 || nativePrepareStateDigest("project-policy-config-v1", o.after) != j.AfterSHA256 {
			return zero, errors.New("PROJECT_REPAIR_APPROVED_PREIMAGE_CHANGED")
		}
		if e := checkAdmission(); e != nil {
			return zero, e
		}
		if e := write(dispatchStage, j.ReviewSHA256); e != nil {
			return zero, e
		}
		if e := o.client.UpdateProject(j.Project, o.after, o.tag); e != nil {
			return zero, errors.New("PROJECT_REPAIR_EFFECT_UNVERIFIED")
		}
	}
	// The initial review bound the controller epoch. After immutable approval,
	// a restarted controller must prove the same installed binary/manifest,
	// ledger, native identity and exact poststate, not the obsolete PID.
	// Even with a completed receipt, independently reobserve exact current
	// policy, native topology and original ledger. MATCH alone is not proof.
	for i := 0; i < 2; i++ {
		o := observe(true)
		if !projectRepairScopeMatches(j, o) || o.review.State != "MATCH" || nativePrepareStateDigest("project-policy-config-v1", o.before) != j.AfterSHA256 {
			return zero, errors.New("PROJECT_REPAIR_POSTSTATE_UNVERIFIED")
		}
	}
	out := ReviewedProjectRepairResult{ReceiptID: receipt.ID, TrackingID: receipt.TrackingID, ReviewSHA256: r.ReviewSHA256, EvidenceSHA256: nativePrepareStateDigest("project-repair-verified-v1", j)}
	if ve == nil {
		if verified != out {
			return zero, state.ErrConflict
		}
	} else if e := write(verifiedStage, out); e != nil {
		return zero, e
	}
	return out, nil
}

func (r NativePeerRootRequest) projectRepairRequest(project string) state.ProjectRepairRequest {
	return state.ProjectRepairRequest{Layer: project, ActorID: r.ActorID, TokenID: r.TokenID, Key: r.Key, ReviewSHA256: r.ReviewSHA256, WorkRef: r.WorkRef, AgentRef: r.AgentRef}
}

func nativeScopedReviewedProjectApply(ctx context.Context, db *state.Store, project string, req NativePeerRootRequest, execute ScopedReviewedProjectExecutor) (NativePeerRootResponse, error) {
	var zero NativePeerRootResponse
	if execute == nil || req.ReviewMode != "project_repair_apply" || nativePeerRootValidateRequest(req) != nil {
		return zero, state.ErrInvalid
	}
	r := req.projectRepairRequest(project)
	rec, e := db.ReadRootProjectRepairAdmission(ctx, r)
	if e != nil {
		return zero, e
	}
	if rec.ID != req.RecoveryID || (rec.State != "DISPATCHING" && rec.State != "UNKNOWN") {
		return zero, state.ErrConflict
	}
	p, e := fixedReviewedInstalledPlan(project)
	if e != nil {
		return zero, e
	}
	out, e := execute(ctx, p, r, rec)
	if e != nil {
		var pre state.PreDispatchError
		if errors.As(e, &pre) && pre.Class == "PROJECT_REPAIR_PREIMAGE_CHANGED_OR_BLOCKED" {
			return NativePeerRootResponse{Status: "REVIEW_REFUSED_NO_EFFECT", Error: pre.Class}, nil
		}
		return zero, errors.New("PROJECT_REPAIR_REVIEWED_EFFECT_UNVERIFIED")
	}
	if !reviewedProjectResultMatches(out, r, rec) {
		return zero, state.ErrConflict
	}
	return NativePeerRootResponse{Status: "REVIEW_COMMITTED", ProjectRepair: &out}, nil
}

func reviewedProjectResultMatches(out ReviewedProjectRepairResult, r state.ProjectRepairRequest, receipt state.Receipt) bool {
	return out.ReceiptID == receipt.ID && out.TrackingID == receipt.TrackingID && out.ReviewSHA256 == r.ReviewSHA256 && nativePeerGuardSHA256Valid(out.EvidenceSHA256)
}

func NativeScopedReviewedProjectCall(ctx context.Context, r state.ProjectRepairRequest, receipt state.Receipt) (ReviewedProjectRepairResult, error) {
	var zero ReviewedProjectRepairResult
	if state.ValidateProjectRepairRequest(r) != nil {
		return zero, state.ErrInvalid
	}
	out, e := nativeScopedRootCall(ctx, NativePeerRootRequest{ReviewMode: "project_repair_apply", ActorID: r.ActorID, TokenID: r.TokenID, RecoveryID: receipt.ID, ReviewSHA256: r.ReviewSHA256, Key: r.Key, WorkRef: r.WorkRef, AgentRef: r.AgentRef})
	if e != nil {
		return zero, e
	}
	if out.ScopedPeer != nil || out.ScopedLifecycle != nil || out.ScopedLifecycleRecovery != nil || out.ProjectPolicy != nil || out.DiscardCreate != nil || out.Recovery != nil {
		return zero, state.ErrConflict
	}
	if out.Status == "REVIEW_REFUSED_NO_EFFECT" && out.ProjectRepair == nil && out.Error == "PROJECT_REPAIR_PREIMAGE_CHANGED_OR_BLOCKED" {
		return zero, state.PreDispatchError{Class: out.Error}
	}
	if out.Status != "REVIEW_COMMITTED" || out.Error != "" || out.ProjectRepair == nil || !reviewedProjectResultMatches(*out.ProjectRepair, r, receipt) {
		return zero, errors.New("PROJECT_REPAIR_ROOT_REPLY_UNVERIFIED")
	}
	return *out.ProjectRepair, nil
}
