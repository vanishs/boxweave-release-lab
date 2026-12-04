package state

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// The reviewed request reserves its ordinary actor/idempotency namespace and
// tracking ID before the Root helper can perform any native effect. A crash
// leaves an exact UNKNOWN reservation; the caller must explicitly resume the
// same reviewed intent. It is never an ordinary worker replay.
func reviewedDiscardPending(status string) bool {
	return status == "DISPATCHING" || status == "UNKNOWN"
}

func readReviewedDiscardReservation(ctx context.Context, q credentialRowQuery, r RecoveryRequest, a Admission) (Receipt, error) {
	return readReviewedReservation(ctx, q, a, "recovery:"+r.OriginalID)
}

func readReviewedReservation(ctx context.Context, q credentialRowQuery, a Admission, expectedResource string) (Receipt, error) {
	var out Receipt
	var hash, resource string
	var raw []byte
	e := q.QueryRowContext(ctx, `SELECT id,tracking_id,state,native_operation_id,work_ref,agent_ref,action,box_uuid,incarnation,error_class,created_at,updated_at,intent_digest,resource_key,safe_intent
	FROM operations WHERE layer=? AND actor_id=? AND key_digest=?`, a.Layer, a.ActorID, digest(a.Key)).
		Scan(&out.ID, &out.TrackingID, &out.State, &out.NativeOperationID, &out.WorkRef, &out.AgentRef, &out.Action, &out.BoxUUID, &out.Incarnation, &out.ErrorClass, &out.CreatedAt, &out.UpdatedAt, &hash, &resource, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if e != nil {
		return out, e
	}
	if out.Action != "operation_recover" || hash != admissionIntentDigest(a, nil) || string(raw) != string(a.SafeIntent) || resource != expectedResource ||
		(a.WorkRef != "" && out.WorkRef != a.WorkRef) || (a.AgentRef != "" && out.AgentRef != a.AgentRef) {
		return Receipt{}, ErrConflict
	}
	if reviewedDiscardPending(out.State) && (out.NativeOperationID != "" || out.BoxUUID != "" || out.Incarnation != "") {
		return Receipt{}, ErrConflict
	}
	out.Duplicate = true
	out.NextAction = nextAction(out.State, out.Action, out.ID)
	decorateOperationResources(&out, raw)
	return out, nil
}

func (s *Store) AdmitReviewedDiscard(ctx context.Context, r RecoveryRequest) (Receipt, error) {
	var zero Receipt
	if r.LocalReviewer != "" || r.DiscardReviewSHA256 == "" {
		return zero, ErrInvalid
	}
	a, e := recoveryAdmission(r)
	if e != nil {
		return zero, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return zero, e
	}
	defer tx.Rollback()
	if e = recoveryAuthorized(ctx, tx, r, a); e != nil {
		return zero, e
	}
	if prior, e := readReviewedDiscardReservation(ctx, tx, r, a); e == nil {
		return prior, tx.Commit()
	} else if !errors.Is(e, ErrNotFound) {
		return zero, e
	}
	if e = projectRepairAdmissionBarrier(ctx, tx, r.Layer); e != nil {
		return zero, e
	}
	t, e := readRecoveryTarget(ctx, tx, r.Layer, r.OriginalID)
	if e != nil {
		return zero, e
	}
	if t.Action != "box_create" || t.State != "UNKNOWN" || !t.ScopedLifecycle || !t.CreatePinStaged || t.Released || t.UUID != "" || t.Incarnation != "" {
		return zero, ErrResourceLocked
	}
	var busy int
	// At most one unresolved discard attempt for an original, independent
	// of the caller's actor/key. Other existing work is checked by Root.
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM operations WHERE layer=? AND action='operation_recover' AND resource_key=? AND state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN','OBSERVING')", r.Layer, "recovery:"+r.OriginalID).Scan(&busy); e != nil || busy != 0 {
		return zero, ErrResourceLocked
	}
	id, e := newID()
	if e != nil {
		return zero, e
	}
	tracking, e := newID()
	if e != nil {
		return zero, e
	}
	now := time.Now().UnixNano()
	if _, e = tx.ExecContext(ctx, `INSERT INTO operations(id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,work_ref,agent_ref,resource_key,box_uuid,incarnation,state,error_class,created_at,updated_at)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,'','','DISPATCHING','',?,?)`, id, tracking, id, a.Layer, a.ActorID, a.TokenID, digest(a.Key), a.Action, admissionIntentDigest(a, nil), a.SafeIntent, a.WorkRef, a.AgentRef, "recovery:"+r.OriginalID, now, now); e != nil {
		return zero, e
	}
	for _, event := range []struct{ state, detail string }{{"ADMITTED", "REVIEWED_DISCARD_ADMITTED"}, {"DISPATCHING", "REVIEWED_DISCARD_ROOT_HANDOFF"}} {
		if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,?,?)", id, now, event.state, event.detail); e != nil {
			return zero, e
		}
	}
	out, e := readReviewedDiscardReservation(ctx, tx, r, a)
	if e != nil {
		return zero, e
	}
	out.Duplicate = false
	return out, tx.Commit()
}

// Root independently verifies exact stable actor, live credential, intent,
// key and receipt. The pending row is not a native identity or evidence.
func (s *Store) ReadRootReviewedDiscardAdmission(ctx context.Context, r RecoveryRequest) (Receipt, error) {
	if s == nil || !s.IsNetworkAuditReadOnly() || r.LocalReviewer != "" || r.DiscardReviewSHA256 == "" {
		return Receipt{}, ErrInvalid
	}
	a, e := recoveryAdmission(r)
	if e != nil {
		return Receipt{}, e
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return Receipt{}, e
	}
	defer tx.Rollback()
	if e = recoveryAuthorized(ctx, tx, r, a); e != nil {
		return Receipt{}, e
	}
	out, e := readReviewedDiscardReservation(ctx, tx, r, a)
	if e != nil {
		return Receipt{}, e
	}
	return out, tx.Commit()
}

// Only the independently verified admission can be excluded from the
// discard's idle-project check. No other claim or original is released.
func (s *Store) ReadRootDiscardCreateForRequest(ctx context.Context, r RecoveryRequest, bridge, uuid string) (DiscardCreateOriginal, error) {
	var zero DiscardCreateOriginal
	if s == nil || !s.IsNetworkAuditReadOnly() || r.LocalReviewer != "" || r.DiscardReviewSHA256 == "" {
		return zero, ErrInvalid
	}
	a, e := recoveryAdmission(r)
	if e != nil {
		return zero, e
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return zero, e
	}
	defer tx.Rollback()
	if e = recoveryAuthorized(ctx, tx, r, a); e != nil {
		return zero, e
	}
	rec, e := readReviewedDiscardReservation(ctx, tx, r, a)
	if e != nil {
		return zero, e
	}
	if !reviewedDiscardPending(rec.State) {
		return zero, ErrState
	}
	p, e := readDiscardCreateWithReservationTx(ctx, tx, r.Layer, bridge, r.OriginalID, uuid, rec.ID)
	if e != nil {
		return zero, e
	}
	return p, tx.Commit()
}

// RefuseReviewedDiscardBeforeEffect consumes only an exact Root-attested
// no-effect refusal. It does not change the original or release its claims.
// Authorization was checked before admission and by Root; revocation after
// the refusal must not prevent recording its verified outcome.
func (s *Store) RefuseReviewedDiscardBeforeEffect(ctx context.Context, r RecoveryRequest, id, reason string) error {
	if r.LocalReviewer != "" || r.DiscardReviewSHA256 == "" || (reason != "DISCARD_REVIEW_CHANGED" && reason != "DISCARD_REVIEW_BLOCKED") {
		return ErrInvalid
	}
	a, e := recoveryAdmission(r)
	if e != nil {
		return e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rec, e := readReviewedDiscardReservation(ctx, tx, r, a)
	if e != nil {
		return e
	}
	if rec.ID != id {
		return ErrConflict
	}
	if !reviewedDiscardPending(rec.State) {
		return ErrState
	}
	now := time.Now().UnixNano()
	res, e := tx.ExecContext(ctx, "UPDATE operations SET state='FAILED',error_class=?,updated_at=? WHERE id=? AND state IN ('DISPATCHING','UNKNOWN')", reason, now, id)
	if e != nil {
		return e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return ErrConflict
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'FAILED',?)", id, now, "BLOCKED:"+reason); e != nil {
		return e
	}
	return tx.Commit()
}
