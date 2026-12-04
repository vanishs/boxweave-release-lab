package install

import (
	"context"
	"errors"

	"github.com/vanishs/boxweave/internal/state"
)

// The fixed paths and version are derived from the installed manifest, not
// remote arguments. Status requires a nonempty version and verifies binary,
// unit and installed contracts after reading that manifest.
func fixedReviewedInstalledPlan(project string) (Plan, error) {
	p := Plan{User: "boxweave", StateDir: "/var/lib/boxweave", BinaryPath: "/usr/local/bin/boxweave", UnitPath: "/etc/systemd/system/boxweave.service", Project: project, Socket: "/var/lib/incus/unix.socket.user"}
	m, e := ReadManifest(p)
	if e != nil {
		return Plan{}, errors.New("REVIEW_INSTALLED_SCOPE_UNVERIFIED")
	}
	p.Version = m.Version
	if _, e = Status(p); e != nil {
		return Plan{}, errors.New("REVIEW_INSTALLED_SCOPE_UNVERIFIED")
	}
	return p, nil
}

// The wire carries only current actor credentials and a fixed review selector.
// No caller-selected project, path, settings, native command or effect.
func nativeScopedReviewedPlan(ctx context.Context, db *state.Store, project string, req NativePeerRootRequest) (NativePeerRootResponse, error) {
	var zero NativePeerRootResponse
	if (req.ReviewMode != "project_repair_plan" && req.ReviewMode != "discard_create_plan") || nativePeerRootValidateRequest(req) != nil {
		return zero, state.ErrInvalid
	}
	if err := db.RequireReviewedRecoveryActor(ctx, req.ActorID, req.TokenID); err != nil {
		return zero, err
	}
	p, e := fixedReviewedInstalledPlan(project)
	if e != nil {
		return zero, e
	}
	out := NativePeerRootResponse{Status: "REVIEW_OBSERVED"}
	switch req.ReviewMode {
	case "project_repair_plan":
		r := ReviewProjectPolicy(ctx, p)
		out.ProjectPolicy = &r
	case "discard_create_plan":
		t, e := db.ReadRecoveryTarget(ctx, project, req.OperationID)
		if e != nil {
			return zero, e
		}
		if t.Action != "box_create" || t.State != "UNKNOWN" || !t.ScopedLifecycle {
			return zero, state.ErrInvalid
		}
		r := ReviewDiscardCreate(ctx, p, req.OperationID)
		out.DiscardCreate = &r
	default:
		return zero, state.ErrInvalid
	}
	if e = db.RequireReviewedRecoveryActor(ctx, req.ActorID, req.TokenID); e != nil {
		return zero, e
	}
	return out, nil
}

func NativeScopedReviewedPlanCall(ctx context.Context, mode, id, actor, token string) (*ProjectPolicyReview, *DiscardCreateReview, error) {
	if mode != "project_repair_plan" && mode != "discard_create_plan" {
		return nil, nil, state.ErrInvalid
	}
	out, e := nativeScopedRootCall(ctx, NativePeerRootRequest{OperationID: id, ReviewMode: mode, ActorID: actor, TokenID: token})
	if e != nil {
		return nil, nil, e
	}
	if out.Error != "" || out.Status != "REVIEW_OBSERVED" || out.Recovery != nil || out.ProjectRepair != nil || out.ScopedPeer != nil || out.ScopedLifecycle != nil || out.ScopedLifecycleRecovery != nil {
		return nil, nil, errors.New("REVIEW_ROOT_OBSERVATION_UNVERIFIED")
	}
	if mode == "project_repair_plan" && out.ProjectPolicy != nil && out.DiscardCreate == nil {
		return out.ProjectPolicy, nil, nil
	}
	if mode == "discard_create_plan" && out.DiscardCreate != nil && out.ProjectPolicy == nil && out.DiscardCreate.OriginalID == id {
		return nil, out.DiscardCreate, nil
	}
	return nil, nil, errors.New("REVIEW_ROOT_REPLY_MISMATCH")
}

func (r NativePeerRootRequest) discardRequest(project string) state.RecoveryRequest {
	return state.RecoveryRequest{Layer: project, OriginalID: r.OperationID, ActorID: r.ActorID, TokenID: r.TokenID, Key: r.Key, DiscardReviewSHA256: r.ReviewSHA256, WorkRef: r.WorkRef, AgentRef: r.AgentRef}
}

// No mutation authority is derived from an arbitrary wire request. Root
// requires the exact prior durable admission and independently rebuilds the
// fixed installed scope. The executor is the same reviewed CLI path.
func nativeScopedReviewedDiscardApply(ctx context.Context, db *state.Store, project string, req NativePeerRootRequest, execute ScopedReviewedDiscardExecutor) (NativePeerRootResponse, error) {
	var zero NativePeerRootResponse
	if execute == nil || req.ReviewMode != "discard_create_apply" || nativePeerRootValidateRequest(req) != nil {
		return zero, state.ErrInvalid
	}
	r := req.discardRequest(project)
	admitted, e := db.ReadRootReviewedDiscardAdmission(ctx, r)
	if e != nil {
		return zero, e
	}
	if admitted.ID != req.RecoveryID {
		return zero, state.ErrConflict
	}
	if admitted.State != "DISPATCHING" && admitted.State != "UNKNOWN" && admitted.State != "SUCCEEDED" {
		return zero, state.ErrState
	}
	p, e := fixedReviewedInstalledPlan(project)
	if e != nil {
		return zero, e
	}
	rec, e := execute(ctx, p, r)
	if e != nil {
		var pre state.PreDispatchError
		if errors.As(e, &pre) && (pre.Class == "DISCARD_REVIEW_CHANGED" || pre.Class == "DISCARD_REVIEW_BLOCKED") {
			return NativePeerRootResponse{Status: "REVIEW_REFUSED_NO_EFFECT", Error: pre.Class}, nil
		}
		// Do not expose arbitrary SDK, filesystem or ledger errors.
		return zero, errors.New("DISCARD_REVIEWED_EFFECT_UNVERIFIED")
	}
	if rec.Receipt.ID != admitted.ID || rec.Receipt.TrackingID != admitted.TrackingID || rec.OriginalID != r.OriginalID || rec.Disposition != "DISCARDED" || rec.Receipt.State != "SUCCEEDED" {
		return zero, state.ErrConflict
	}
	return NativePeerRootResponse{Status: "REVIEW_COMMITTED", Recovery: &rec}, nil
}

func NativeScopedReviewedDiscardCall(ctx context.Context, r state.RecoveryRequest, receipt state.Receipt) (state.RecoveryRecord, error) {
	var zero state.RecoveryRecord
	if r.LocalReviewer != "" || state.ValidateDiscardCreateRequest(r) != nil {
		return zero, state.ErrInvalid
	}
	out, e := nativeScopedRootCall(ctx, NativePeerRootRequest{OperationID: r.OriginalID, ReviewMode: "discard_create_apply", ActorID: r.ActorID, TokenID: r.TokenID, RecoveryID: receipt.ID, ReviewSHA256: r.DiscardReviewSHA256, Key: r.Key, WorkRef: r.WorkRef, AgentRef: r.AgentRef})
	if e != nil {
		return zero, e
	}
	if out.ScopedPeer != nil || out.ScopedLifecycle != nil || out.ScopedLifecycleRecovery != nil || out.ProjectPolicy != nil || out.DiscardCreate != nil || out.ProjectRepair != nil {
		return zero, errors.New("DISCARD_ROOT_REPLY_MISMATCH")
	}
	if out.Status == "REVIEW_REFUSED_NO_EFFECT" && out.Recovery == nil && (out.Error == "DISCARD_REVIEW_CHANGED" || out.Error == "DISCARD_REVIEW_BLOCKED") {
		return zero, state.PreDispatchError{Class: out.Error}
	}
	if out.Status != "REVIEW_COMMITTED" || out.Error != "" || out.Recovery == nil || out.Recovery.Receipt.ID != receipt.ID || out.Recovery.Receipt.TrackingID != receipt.TrackingID || out.Recovery.OriginalID != r.OriginalID || out.Recovery.Disposition != "DISCARDED" || out.Recovery.Receipt.State != "SUCCEEDED" {
		return zero, errors.New("DISCARD_ROOT_REPLY_UNVERIFIED")
	}
	return *out.Recovery, nil
}
