package recovery

import (
	"context"

	"github.com/vanishs/boxweave/internal/state"
)

// Only an already proven SETTLE reaches the shared writer. Failed or
// incomplete observations leave the original and recovery history alone.
func (s Service) AutomaticReconcile(ctx context.Context, id string) (bool, error) {
	if s.Store == nil || s.ReadStore != nil || s.Native == nil {
		return false, state.ErrInvalid
	}
	t, e := s.Store.ReadRecoveryTarget(ctx, s.Layer, id)
	if e != nil {
		return false, e
	}
	if !state.AutomaticRecoveryEligible(t) {
		return false, nil
	}
	_, p := s.observe(ctx, t, "")
	if e = ctx.Err(); e != nil {
		return false, e
	}
	if p.Kind != state.RecoverySettle {
		return false, nil
	}
	rec, e := s.Store.CommitAutomaticRecovery(ctx, t, p)
	if e != nil {
		return false, e
	}
	return rec.Disposition == "SETTLED" && !rec.Receipt.Duplicate, nil
}
