package control

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/state"
)

const automaticRecoveryInterval = time.Minute
const automaticRecoveryGrace = 2 * time.Minute

// Incus terminal receipts are transient. Make one bounded, read-only
// attempt after the worker has returned from its native effect/verifier;
// the durable periodic scan is a fallback, not a replay of that worker.
func (s *Service) reconcileRecentOriginal(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	t, e := s.Store.ReadRecoveryTarget(ctx, s.Native.Project, id)
	if e != nil || !state.AutomaticRecoveryEligible(t) {
		return
	}
	switch t.Action {
	case "box_exec", "box_start", "box_restart", "box_stop", "box_update":
	default:
		return // complete Root journals are handled by the slower scan
	}
	release, e := install.AcquireForwardRequest()
	if e != nil {
		return
	}
	defer release()
	if install.CheckOfflineRetirementFence() != nil || install.CheckScopedRetirementFence() != nil {
		return
	}
	settled, e := s.recoveryObserver(s.Native.Project).AutomaticReconcile(ctx, id)
	if e == nil && settled {
		slog.InfoContext(ctx, "automatic_recovery_settled", "operation_id", id)
	}
}

func (s *Service) automaticRecoveryLoop(ctx context.Context) {
	ticker := time.NewTicker(automaticRecoveryInterval)
	defer ticker.Stop()
	cursor := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Same maintenance admission gate as HTTP and retention. No
			// independent host scheduler, native dispatch, or recovery approval.
			func() {
				release, e := install.AcquireForwardRequest()
				if e != nil {
					return
				}
				defer release()
				if install.CheckOfflineRetirementFence() != nil || install.CheckScopedRetirementFence() != nil {
					return
				}
				work, cancel := context.WithTimeout(ctx, 40*time.Second)
				defer cancel()
				ids, e := s.Store.AutomaticRecoveryCandidates(work, s.Native.Project, cursor, time.Now().Add(-automaticRecoveryGrace), 8)
				if e != nil {
					return
				}
				if len(ids) == 0 {
					cursor = ""
					return
				}
				observer := s.recoveryObserver(s.Native.Project)
				for _, id := range ids {
					if work.Err() != nil {
						return
					}
					attempt, stop := context.WithTimeout(work, 12*time.Second)
					settled, e := observer.AutomaticReconcile(attempt, id)
					stop()
					cursor = id
					if e != nil {
						if !errors.Is(e, state.ErrResourceLocked) && !errors.Is(e, state.ErrConflict) && !errors.Is(e, state.ErrNotFound) && work.Err() == nil {
							slog.DebugContext(work, "automatic_recovery_deferred", "operation_id", id)
						}
						continue
					}
					if settled {
						slog.InfoContext(work, "automatic_recovery_settled", "operation_id", id)
					}
				}
				if len(ids) < 8 {
					cursor = ""
				}
			}()
		}
	}
}
