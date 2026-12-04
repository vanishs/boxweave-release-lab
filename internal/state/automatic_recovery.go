package state

import (
	"context"
	"database/sql"
	"time"
)

const automaticRecoveryActor = "controller:auto-reconcile"

// Initial scope: ordinary final native operations and complete Root
// lifecycle/peer witnesses. Never automatic adoption, discard, policy
// repair, historical readiness, GC, or recovery-of-recovery.
func AutomaticRecoveryEligible(t RecoveryTarget) bool {
	if t.State != "UNKNOWN" || t.Released || t.DependentDelete || !SafeDiagnosticProject(t.Layer) {
		return false
	}
	if t.NativeID == "" && t.Action != "box_peer_set" {
		return false
	}
	switch t.Action {
	case "box_create", "box_delete":
		return t.ScopedLifecycle
	case "box_peer_set":
		return t.ScopedPeer
	case "box_exec":
		return t.OwnedState == "OWNED" && t.UUID != "" && t.Incarnation == t.UUID
	case "box_start", "box_restart", "box_stop", "box_update":
		return t.OwnedState == "OWNED" && t.UUID != "" && t.Incarnation == t.UUID && t.LifecyclePinStatus == "PINNED"
	default:
		return false
	}
}

// A reviewed maintenance intent binds the history; do not change it in
// the background while its receipt awaits settlement.
func automaticRecoveryBarrier(ctx context.Context, tx *sql.Tx, project string) error {
	var n int
	e := tx.QueryRowContext(ctx, `SELECT count(*) FROM operations WHERE layer=? AND action='operation_recover' AND state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN','OBSERVING')`, project).Scan(&n)
	if e != nil {
		return e
	}
	if n != 0 {
		return ErrResourceLocked
	}
	return nil
}

// Keyset scan advances even across unprovable originals. A complete pass
// wraps on the next tick, so a permanently blocked row cannot starve others.
func (s *Store) AutomaticRecoveryCandidates(ctx context.Context, project, after string, cutoff time.Time, limit int) ([]string, error) {
	if !SafeDiagnosticProject(project) || (after != "" && !validHexID(after)) || limit < 1 || limit > 16 {
		return nil, ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = automaticRecoveryBarrier(ctx, tx, project); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id FROM operations WHERE layer=? AND id>? AND state='UNKNOWN' AND (native_operation_id!='' OR action='box_peer_set') AND updated_at<=? AND action IN ('box_create','box_delete','box_peer_set','box_exec','box_start','box_restart','box_stop','box_update') ORDER BY id LIMIT ?`, project, after, cutoff.UnixNano(), limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if e = rows.Close(); e != nil {
		return nil, e
	}
	return ids, tx.Commit()
}

// No public selector can choose automatic authority. The controller uses
// the same proof/transaction as explicit reconcile, with a separate actor
// namespace and deterministic key, never the original user's credential.
func (s *Store) CommitAutomaticRecovery(ctx context.Context, t RecoveryTarget, p RecoveryProof) (RecoveryRecord, error) {
	r := RecoveryRequest{Layer: t.Layer, OriginalID: t.ID, Key: "auto-reconcile-" + t.ID, LocalReviewer: "automatic-reconcile"}
	return s.commitScopedRecovery(ctx, r, t, p, true)
}
