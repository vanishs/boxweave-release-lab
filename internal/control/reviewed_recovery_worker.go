package control

import (
	"context"
	"errors"
	"time"

	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/state"
)

// This channel comes from the real HTTP request lifetime, not MCP arguments.
// Root must not wait on an exclusive request byte held by the originating
// HTTP request. Return the durable receipt, release the shared byte, then
// invoke the existing sequential Root helper. No automatic native retries.
type reviewedRequestDoneKey struct{}

func (s *Service) submitReviewedDiscard(done <-chan struct{}, r state.RecoveryRequest, receipt state.Receipt) {
	if _, busy := s.reviewedDiscardInFlight.LoadOrStore(receipt.ID, struct{}{}); busy {
		return
	}
	go func() {
		defer s.reviewedDiscardInFlight.Delete(receipt.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 220*time.Second)
		defer cancel()
		select {
		case <-done:
		case <-ctx.Done():
			_ = s.Store.Unknown(context.Background(), receipt.ID, "DISPATCHING", "REVIEWED_DISCARD_HANDOFF_UNVERIFIED")
			return
		}
		call := s.reviewedDiscardCall
		if call == nil {
			call = install.NativeScopedReviewedDiscardCall
		}
		_, e := call(ctx, r, receipt)
		if e == nil {
			return
		}
		var pre state.PreDispatchError
		if errors.As(e, &pre) && s.Store.RefuseReviewedDiscardBeforeEffect(context.Background(), r, receipt.ID, pre.Class) == nil {
			return
		}
		// Lost reply, refused lock or uncertain native effect: preserve the
		// exact receipt. A terminal commit cannot be overwritten here.
		_ = s.Store.Unknown(context.Background(), receipt.ID, "DISPATCHING", "REVIEWED_DISCARD_EFFECT_UNVERIFIED")
	}()
}

func (s *Service) submitReviewedProjectRepair(done <-chan struct{}, r state.ProjectRepairRequest, receipt state.Receipt) {
	if _, busy := s.reviewedDiscardInFlight.LoadOrStore(receipt.ID, struct{}{}); busy {
		return
	}
	go func() {
		defer s.reviewedDiscardInFlight.Delete(receipt.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 220*time.Second)
		defer cancel()
		select {
		case <-done:
		case <-ctx.Done():
			_ = s.Store.Unknown(context.Background(), receipt.ID, "DISPATCHING", "REVIEWED_PROJECT_REPAIR_HANDOFF_UNVERIFIED")
			return
		}
		call := s.reviewedProjectCall
		if call == nil {
			call = install.NativeScopedReviewedProjectCall
		}
		out, e := call(ctx, r, receipt)
		if e == nil && out.ReceiptID == receipt.ID && out.TrackingID == receipt.TrackingID && out.ReviewSHA256 == r.ReviewSHA256 {
			if _, e = s.Store.FinishReviewedProjectRepair(context.Background(), r, receipt.ID, "PROJECT_POLICY_REPAIRED", out.EvidenceSHA256); e == nil {
				return
			}
		}
		var pre state.PreDispatchError
		if errors.As(e, &pre) && pre.Class == "PROJECT_REPAIR_PREIMAGE_CHANGED_OR_BLOCKED" {
			if _, e = s.Store.FinishReviewedProjectRepair(context.Background(), r, receipt.ID, pre.Class, ""); e == nil {
				return
			}
		}
		_ = s.Store.Unknown(context.Background(), receipt.ID, "DISPATCHING", "REVIEWED_PROJECT_REPAIR_EFFECT_UNVERIFIED")
	}()
}
