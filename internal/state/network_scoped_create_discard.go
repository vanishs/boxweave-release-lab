package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const discardedCreateReason = "CREATE_DISCARDED_BY_LOCAL_REVIEW"

// DiscardCreateOriginal is a private, current-schema proof. The original
// prospective address claims are retained forever as historical holds.
// No successful Create, Delete, owned Box or synthetic UUID is invented.
type DiscardCreateOriginal struct {
	Original       ScopedCreateOriginalProof
	OriginalSHA256 string
}

type DiscardCreateProof struct {
	Project, Bridge, OriginalID, OriginalSHA256, NativeID, UUID, ReviewSHA256, EvidenceSHA256 string
	AbsenceVerified                                                                           bool
}

func readDiscardCreateTx(ctx context.Context, tx *sql.Tx, project, bridge, id, uuid string) (DiscardCreateOriginal, error) {
	return readDiscardCreateWithReservationTx(ctx, tx, project, bridge, id, uuid, "")
}

// reservation is derived only from the exact authenticated reviewed admission
// in this same transaction. It is never an arbitrary caller-supplied exclusion.
func readDiscardCreateWithReservationTx(ctx context.Context, tx *sql.Tx, project, bridge, id, uuid, reservation string) (DiscardCreateOriginal, error) {
	var zero DiscardCreateOriginal
	if uuid != "" && !validActivityBoxID(uuid) {
		return zero, ErrInvalid
	}
	p, e := readScopedCreateOriginalTxAuthority(ctx, tx, id, project, bridge, "UNKNOWN", true)
	if e != nil {
		return zero, discardOriginalError("DISCARD_CREATE_INTENT_OR_RESERVATION_UNVERIFIED", e)
	}
	// Clone and import can leave independent image/artifact effects. A
	// pre-lifecycle discard cannot settle those without their own proof.
	if p.Intent.CloneSourceID != "" || p.Intent.CloneSourceName != "" || p.Intent.CloneSnapshotID != "" || p.Intent.ImportArtifactID != "" {
		return zero, ErrResourceLocked
	}
	o, e := readDiagnosticOriginalTxAuthority(ctx, tx, project, id, false)
	if e != nil || o.Target.State != "UNKNOWN" || !o.Target.ScopedLifecycle || !o.Target.CreatePinStaged || o.Target.Released || o.Target.UUID != "" || o.Target.Incarnation != "" {
		return zero, discardOriginalError("DISCARD_CREATE_DIAGNOSTIC_ORIGINAL_UNVERIFIED", ErrResourceLocked)
	}
	if _, e = checkGenericRecoveryScopeTx(ctx, tx, o.Target, ""); e != nil {
		return zero, discardOriginalError("DISCARD_CREATE_CONFLICT_SCOPE_UNVERIFIED", e)
	}
	b := p.Quarantine
	if uuid != "" {
		reserved, err := discardedCreateUUIDReserved(ctx, tx, uuid)
		if err != nil || reserved {
			return zero, ErrResourceLocked
		}
	}
	var count int
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"SELECT COUNT(*) FROM operations WHERE layer=? AND id!=? AND id!=? AND state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN','OBSERVING')", []any{project, id, reservation}},
		{"SELECT COUNT(*) FROM owned_boxes WHERE (project=? AND name=? AND state='OWNED') OR (?!='' AND uuid=?)", []any{project, p.Intent.Name, uuid, uuid}},
		{"SELECT COUNT(*) FROM network_bindings WHERE (bridge=? AND (mac=? OR ipv4=? OR ipv6=?)) OR (?!='' AND box_uuid=?)", []any{bridge, b.MAC, b.IPv4, b.IPv6, uuid, uuid}},
		{"SELECT COUNT(*) FROM network_address_fences WHERE operation_id=? OR (bridge=? AND address IN (?,?)) OR (?!='' AND box_uuid=?)", []any{id, bridge, b.IPv4, b.IPv6, uuid, uuid}},
		{"SELECT COUNT(*) FROM forward_claims WHERE operation_id=? OR (?!='' AND box_uuid=?)", []any{id, uuid, uuid}},
		{"SELECT COUNT(*) FROM peer_grants WHERE operation_id=? OR (?!='' AND (source_uuid=? OR target_uuid=?))", []any{id, uuid, uuid, uuid}},
	} {
		if e = tx.QueryRowContext(ctx, q.sql, q.args...).Scan(&count); e != nil || count != 0 {
			return zero, ErrResourceLocked
		}
	}
	for _, key := range b.reservationKeys()[:3] {
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_resource_claims WHERE resource_key=?", key).Scan(&count); e != nil || count != 1 {
			return zero, ErrResourceLocked
		}
	}
	return DiscardCreateOriginal{Original: p, OriginalSHA256: o.Digest}, nil
}

func (s *Store) ReadRootDiscardCreate(ctx context.Context, project, bridge, id, uuid string) (DiscardCreateOriginal, error) {
	if s == nil || !s.IsNetworkAuditReadOnly() {
		return DiscardCreateOriginal{}, ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return DiscardCreateOriginal{}, e
	}
	defer tx.Rollback()
	p, e := readDiscardCreateTx(ctx, tx, project, bridge, id, uuid)
	if e != nil {
		return DiscardCreateOriginal{}, e
	}
	return p, tx.Commit()
}

// CommitDiscardCreate is used only by the kernel-authenticated local Root
// worker after its separate durable native absence witness. Original and
// recovery receipt/audit settle in one SQLite transaction.
func (s *Store) CommitDiscardCreate(ctx context.Context, r RecoveryRequest, p DiscardCreateProof) (RecoveryRecord, error) {
	var zero RecoveryRecord
	if r.DiscardReviewSHA256 == "" || r.DiscardReviewSHA256 != p.ReviewSHA256 || r.Layer != p.Project || r.OriginalID != p.OriginalID ||
		!p.AbsenceVerified || !scopedPeerSHA(p.OriginalSHA256) || !scopedPeerSHA(p.EvidenceSHA256) || p.NativeID == "" || (p.UUID != "" && !validActivityBoxID(p.UUID)) {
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
	var reserved Receipt
	if r.LocalReviewer == "" {
		reserved, e = readReviewedDiscardReservation(ctx, tx, r, a)
		if e != nil {
			return zero, e
		}
		if reserved.State == "SUCCEEDED" || reserved.State == "FAILED" {
			prior, e := readRecoveryReplay(ctx, tx, r, a)
			if e != nil {
				return zero, e
			}
			return prior, tx.Commit()
		}
		if !reviewedDiscardPending(reserved.State) {
			return zero, ErrState
		}
	} else if prior, e := readRecoveryReplay(ctx, tx, r, a); e == nil {
		return prior, tx.Commit()
	} else if !errors.Is(e, ErrNotFound) {
		return zero, e
	}
	o, e := readDiscardCreateWithReservationTx(ctx, tx, p.Project, p.Bridge, p.OriginalID, p.UUID, reserved.ID)
	if e != nil || o.OriginalSHA256 != p.OriginalSHA256 || o.Original.NativeID != p.NativeID {
		return zero, ErrConflict
	}
	id, tracking := reserved.ID, reserved.TrackingID
	if id == "" {
		id, e = newID()
		if e != nil {
			return zero, e
		}
		tracking, e = newID()
		if e != nil {
			return zero, e
		}
	}
	now := time.Now().UnixNano()
	res, e := tx.ExecContext(ctx, "UPDATE operations SET state='FAILED',error_class=?,updated_at=? WHERE id=? AND layer=? AND state='UNKNOWN' AND native_operation_id=?", discardedCreateReason, now, p.OriginalID, p.Project, p.NativeID)
	if e != nil {
		return zero, e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return zero, ErrConflict
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'FAILED',?)", p.OriginalID, now, discardedCreateReason); e != nil {
		return zero, e
	}
	// Claims are no longer live because the original is terminal. Keep the
	// rows for audit and permanent MAC/IP exclusion (no address recycling).
	if reserved.ID == "" {
		if _, e = tx.ExecContext(ctx, `INSERT INTO operations(id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,work_ref,agent_ref,resource_key,box_uuid,incarnation,state,error_class,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'SUCCEEDED','',?,?)`, id, tracking, id, a.Layer, a.ActorID, a.TokenID, digest(a.Key), a.Action, admissionIntentDigest(a, nil), a.SafeIntent, a.WorkRef, a.AgentRef, "recovery:"+p.OriginalID, p.UUID, p.UUID, now, now); e != nil {
			return zero, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'ADMITTED','ROOT_REVIEWED_CREATE_DISCARD')", id, now); e != nil {
			return zero, e
		}
	} else {
		res, e = tx.ExecContext(ctx, "UPDATE operations SET state='SUCCEEDED',error_class='',box_uuid=?,incarnation=?,updated_at=? WHERE id=? AND state IN ('DISPATCHING','UNKNOWN')", p.UUID, p.UUID, now, id)
		if e != nil {
			return zero, e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return zero, ErrConflict
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED',?)", id, now, "DISCARDED:"+discardedCreateReason); e != nil {
		return zero, e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return zero, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO recovery_audit(operation_id,at,reviewer,decision,evidence_digest) VALUES(?,?,?,?,?)", p.OriginalID, now, a.ActorID, "RECOVERY_DISCARDED", digest(string(raw))); e != nil {
		return zero, e
	}
	rec, e := readRecoveryReplay(ctx, tx, r, a)
	if e != nil {
		return zero, e
	}
	rec.Receipt.Duplicate = false
	return rec, tx.Commit()
}

func ValidateDiscardCreateRequest(r RecoveryRequest) error {
	if r.DiscardReviewSHA256 == "" {
		return ErrInvalid
	}
	_, err := recoveryAdmission(r)
	return err
}

func discardedCreateUUIDReserved(ctx context.Context, q credentialRowQuery, uuid string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM operations
		WHERE action='operation_recover' AND state='SUCCEEDED' AND box_uuid=?
		AND json_valid(safe_intent) AND json_extract(safe_intent,'$.discard_create_review_sha256') IS NOT NULL`, uuid).Scan(&n)
	return n != 0, err
}

func (s *Store) DiscardedCreateUUIDReserved(ctx context.Context, uuid string) (bool, error) {
	if s == nil || !s.IsNetworkAuditReadOnly() || !validActivityBoxID(uuid) {
		return false, ErrInvalid
	}
	return discardedCreateUUIDReserved(ctx, s.db, uuid)
}

type discardOriginalProofError struct {
	code  string
	cause error
}

func (e discardOriginalProofError) Error() string { return e.code }
func (e discardOriginalProofError) Unwrap() error { return e.cause }
func discardOriginalError(code string, cause error) error {
	return discardOriginalProofError{code, cause}
}

// Return only fixed codes supplied by the checked ledger implementation.
func DiscardOriginalFailureClass(err error) string {
	var proof discardOriginalProofError
	if errors.As(err, &proof) {
		return proof.code
	}
	return "DISCARD_ORIGINAL_OR_CLAIMS_UNVERIFIED"
}
