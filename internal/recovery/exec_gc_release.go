package recovery

import (
	"context"
	"errors"
	"github.com/vanishs/boxweave/internal/state"
)

type GCReleaseReview struct {
	OperationID       string `json:"operation_id"`
	Stream            string `json:"stream"`
	BoxID             string `json:"box_id"`
	NativeObservation string `json:"native_observation"`
	ReviewSHA256      string `json:"review_sha256"`
	State             string `json:"state"`
	NativeRetried     bool   `json:"native_retried"`
	ExpiryInferred    bool   `json:"expiry_inferred"`
}

func (s Service) observeGCReview(ctx context.Context, id, stream string) (state.RecoveryTarget, state.ExecGCReview, string, error) {
	var t state.RecoveryTarget
	var r state.ExecGCReview
	if s.Store == nil || s.ReadStore != nil || s.Native == nil || (stream != "stdout" && stream != "stderr") {
		return t, r, "", state.ErrInvalid
	}
	t, e := s.Store.ReadRecoveryTarget(ctx, s.Layer, id)
	if e != nil {
		return t, r, "", e
	}
	r, e = s.Store.ExecGCReviewInspect(ctx, id, stream)
	if e != nil {
		return t, r, "", e
	}
	if t.Action != "box_exec" || t.State != "SUCCEEDED" || t.OwnedState != "OWNED" || r.Project != s.Layer ||
		r.BoxUUID != t.UUID || r.Incarnation != t.Incarnation || r.Name != t.Name || r.NativeOperationID != t.NativeID {
		return t, r, "", state.ErrConflict
	}
	observed, e := ObserveGC(ctx, s.Native, r)
	return t, r, observed, e
}
func (s Service) ReviewGCRelease(ctx context.Context, actor, id, stream string) (GCReleaseReview, error) {
	_, r, obs, e := s.observeGCReview(ctx, id, stream)
	if e != nil {
		return GCReleaseReview{}, e
	}
	sha := state.ExecGCReleaseReviewDigest(actor, r, obs)
	if sha == "" {
		return GCReleaseReview{}, state.ErrInvalid
	}
	return GCReleaseReview{OperationID: id, Stream: stream, BoxID: r.BoxUUID, NativeObservation: obs, ReviewSHA256: sha, State: "REVIEW_READY"}, nil
}
func (s Service) ApplyGCRelease(ctx context.Context, r state.RecoveryRequest) (Result, error) {
	if s.Store == nil || s.ReadStore != nil || r.Layer != s.Layer || r.GCReviewSHA256 == "" || r.LocalReviewer != "" {
		return Result{}, state.ErrInvalid
	}
	record, e := s.Store.ReplayRecovery(ctx, r)
	if e == nil {
		if record.Disposition != "GC_RELEASED" {
			return Result{}, state.ErrConflict
		}
		t, e := s.Store.ReadRecoveryTarget(ctx, s.Layer, r.OriginalID)
		if e != nil {
			return Result{}, e
		}
		v := base(t, r.Stream)
		v.Disposition = record.Disposition
		v.Reason = record.Reason
		v.ClaimProtection = "GC_REVIEWED_RELEASED"
		v.NativeObservation = "NOT_REOBSERVED_REPLAY"
		return Result{View: v, Recovery: &record}, nil
	}
	if !errors.Is(e, state.ErrNotFound) {
		return Result{}, e
	}
	t, gc, obs, e := s.observeGCReview(ctx, r.OriginalID, r.Stream)
	if e != nil {
		return Result{}, e
	}
	if state.ExecGCReleaseReviewDigest(r.ActorID, gc, obs) != r.GCReviewSHA256 {
		return Result{}, state.ErrConflict
	}
	record, e = s.Store.CommitScopedRecovery(ctx, r, t, state.RecoveryProof{Kind: state.RecoveryGCRelease, Reason: "GC_REVIEWED_RELEASE_NO_NATIVE_RETRY", GCReview: gc, GCObservation: obs, Fingerprint: r.GCReviewSHA256})
	if e != nil {
		return Result{}, e
	}
	v := base(t, r.Stream)
	v.Disposition = record.Disposition
	v.Reason = record.Reason
	v.ClaimProtection = "GC_REVIEWED_RELEASED"
	v.NativeObservation = obs
	v.EvidenceSource = "SQLITE_AND_NATIVE"
	if record.Receipt.Duplicate {
		v.NativeObservation = "NOT_REOBSERVED_REPLAY"
		v.EvidenceSource = "SQLITE_DURABLE"
	}
	return Result{View: v, Recovery: &record}, nil
}
