package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// A local reviewer settles an existing remote receipt, never impersonates
// its actor or reconstructs its secret idempotency key.
type LocalReviewedTarget struct {
	Project, ID, TrackingID, ActorID, KeySHA256, Kind, OriginalID, ReviewSHA256, State, RowSHA256 string
}
type LocalReviewedSettlement struct {
	Target                                          LocalReviewedTarget
	Reviewer, ReviewSHA256, EvidenceSHA256, Outcome string
	Discard                                         *DiscardCreateProof
}

func readLocalReviewedTarget(ctx context.Context, tx *sql.Tx, project, id string) (LocalReviewedTarget, error) {
	var o LocalReviewedTarget
	if !SafeDiagnosticProject(project) || !validHexID(id) {
		return o, ErrInvalid
	}
	var action, resource, token, hash, native, uuid, inc, detail string
	var raw []byte
	var created, updated int64
	e := tx.QueryRowContext(ctx, `SELECT tracking_id,actor_id,token_id,key_digest,action,intent_digest,safe_intent,resource_key,state,native_operation_id,box_uuid,incarnation,created_at,updated_at,
 COALESCE((SELECT safe_detail FROM operation_events WHERE operation_id=o.id ORDER BY seq DESC LIMIT 1),'') FROM operations o WHERE layer=? AND id=?`, project, id).Scan(&o.TrackingID, &o.ActorID, &token, &o.KeySHA256, &action, &hash, &raw, &resource, &o.State, &native, &uuid, &inc, &created, &updated, &detail)
	if errors.Is(e, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	if e != nil {
		return o, e
	}
	if action != "operation_recover" || !validHexID(o.ActorID) || !validHexID(token) || !validHexID(o.TrackingID) || !scopedPeerSHA(o.KeySHA256) || !reviewedDiscardPending(o.State) || native != "" || uuid != "" || inc != "" || hash != admissionIntentDigest(Admission{Action: action, SafeIntent: raw}, nil) {
		return o, ErrConflict
	}
	o.Project, o.ID = project, id
	var p projectRepairIntent
	if resource == projectRepairResource(project) {
		if json.Unmarshal(raw, &p) != nil || !scopedPeerSHA(p.ReviewSHA256) {
			return o, ErrConflict
		}
		canonical, _ := json.Marshal(p)
		if string(canonical) != string(raw) {
			return o, ErrConflict
		}
		o.Kind, o.ReviewSHA256 = "PROJECT_REPAIR", p.ReviewSHA256
	} else {
		var in struct {
			Original string `json:"original_operation_id"`
			Review   string `json:"discard_create_review_sha256"`
		}
		if json.Unmarshal(raw, &in) != nil || !validHexID(in.Original) || in.Original == id || !scopedPeerSHA(in.Review) || resource != "recovery:"+in.Original {
			return o, ErrConflict
		}
		canonical, _ := json.Marshal(in)
		if string(canonical) != string(raw) {
			return o, ErrConflict
		}
		o.Kind, o.OriginalID, o.ReviewSHA256 = "DISCARD_CREATE", in.Original, in.Review
	}
	var n int
	if e = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM operation_resource_claims WHERE operation_id=?)+(SELECT count(*) FROM recovery_audit WHERE operation_id=?)`, id, id).Scan(&n); e != nil || n != 0 {
		return o, ErrConflict
	}
	var event string
	if o.Kind == "PROJECT_REPAIR" {
		event = "REVIEWED_PROJECT_REPAIR_ROOT_HANDOFF"
	} else {
		event = "REVIEWED_DISCARD_ROOT_HANDOFF"
	}
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM operation_events WHERE operation_id=? AND state='DISPATCHING' AND safe_detail=?", id, event).Scan(&n); e != nil || n != 1 {
		return o, ErrConflict
	}
	b, _ := json.Marshal([]any{o, token, hash, string(raw), resource, created, updated, detail})
	o.RowSHA256 = digest(string(b))
	return o, nil
}
func (s *Store) readLocalReviewedTarget(ctx context.Context, project, id string) (LocalReviewedTarget, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return LocalReviewedTarget{}, e
	}
	defer tx.Rollback()
	o, e := readLocalReviewedTarget(ctx, tx, project, id)
	if e != nil {
		return o, e
	}
	return o, tx.Commit()
}
func (s *Store) ReadRootLocalReviewedTarget(ctx context.Context, project, id string) (LocalReviewedTarget, error) {
	if !s.IsNetworkAuditReadOnly() {
		return LocalReviewedTarget{}, ErrInvalid
	}
	return s.readLocalReviewedTarget(ctx, project, id)
}
func (s *ColdReviewedRecovery) ReadRootLocalReviewedTarget(ctx context.Context, project, id string) (LocalReviewedTarget, error) {
	return s.snapshot.store.readLocalReviewedTarget(ctx, project, id)
}

func (s *ColdReviewedRecovery) ReadLocalReviewedProjectLedger(ctx context.Context, o LocalReviewedTarget) (MaintenanceLedger, error) {
	tx, e := s.snapshot.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return MaintenanceLedger{}, e
	}
	defer tx.Rollback()
	got, e := readLocalReviewedTarget(ctx, tx, o.Project, o.ID)
	if e != nil || got != o || o.Kind != "PROJECT_REPAIR" {
		return MaintenanceLedger{}, ErrConflict
	}
	l, e := readMaintenanceLedgerForReview(ctx, tx, o.Project, o.ID)
	if e != nil {
		return l, e
	}
	return l, tx.Commit()
}
func (s *ColdReviewedRecovery) ReadLocalReviewedDiscardOriginal(ctx context.Context, o LocalReviewedTarget, bridge, id, uuid string) (DiscardCreateOriginal, error) {
	tx, e := s.snapshot.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return DiscardCreateOriginal{}, e
	}
	defer tx.Rollback()
	got, e := readLocalReviewedTarget(ctx, tx, o.Project, o.ID)
	if e != nil || got != o || o.Kind != "DISCARD_CREATE" || o.OriginalID != id {
		return DiscardCreateOriginal{}, ErrConflict
	}
	p, e := readDiscardCreateWithReservationTx(ctx, tx, o.Project, bridge, id, uuid, o.ID)
	if e != nil {
		return p, e
	}
	return p, tx.Commit()
}

// ReadLocalReviewedProjectPendingCreate is observation only. A Project repair
// may have exactly one pending quarantine Create in its reviewed ledger.
// It cannot use the discard-specific reservation or authorize a discard.
func (s *ColdReviewedRecovery) ReadLocalReviewedProjectPendingCreate(ctx context.Context, o LocalReviewedTarget, bridge, id, uuid string) (DiscardCreateOriginal, error) {
	tx, e := s.snapshot.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return DiscardCreateOriginal{}, e
	}
	defer tx.Rollback()
	got, e := readLocalReviewedTarget(ctx, tx, o.Project, o.ID)
	if e != nil || got != o || o.Kind != "PROJECT_REPAIR" {
		return DiscardCreateOriginal{}, ErrConflict
	}
	l, e := readMaintenanceLedgerForReview(ctx, tx, o.Project, o.ID)
	if e != nil || l.ForeignRows != 0 || len(l.Originals) != 1 || l.Originals[0].ID != id || l.Originals[0].Action != "box_create" || l.Originals[0].State != "UNKNOWN" {
		return DiscardCreateOriginal{}, ErrConflict
	}
	p, e := readDiscardCreateWithReservationTx(ctx, tx, o.Project, bridge, id, uuid, o.ID)
	if e != nil {
		return p, e
	}
	return p, tx.Commit()
}

// Only a restricted local worker with a kernel-authenticated Root peer
// invokes this commit. It consumes the exact current receipt fingerprint;
// the original remote credential is neither checked nor reactivated.
func (s *Store) CommitLocalReviewedSettlement(ctx context.Context, p LocalReviewedSettlement) (Receipt, error) {
	var zero Receipt
	if !safeReviewer.MatchString(p.Reviewer) || !scopedPeerSHA(p.ReviewSHA256) || !scopedPeerSHA(p.EvidenceSHA256) {
		return zero, ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return zero, e
	}
	defer tx.Rollback()
	o, e := readLocalReviewedTarget(ctx, tx, p.Target.Project, p.Target.ID)
	if e != nil || o != p.Target {
		return zero, ErrConflict
	}
	now := time.Now().UnixNano()
	next, class, detail := "SUCCEEDED", "", ""
	switch p.Outcome {
	case "NO_NATIVE_DISPATCH":
		if p.Discard != nil {
			return zero, ErrInvalid
		}
		next, class, detail = "FAILED", "LOCAL_REVIEW_NO_NATIVE_DISPATCH", "BLOCKED:LOCAL_REVIEW_NO_NATIVE_DISPATCH"
	case "PROJECT_POLICY_REPAIRED":
		if o.Kind != "PROJECT_REPAIR" || p.Discard != nil {
			return zero, ErrInvalid
		}
		detail = "PROJECT_POLICY_REPAIRED:" + p.EvidenceSHA256
	case "DISCARDED":
		d := p.Discard
		if o.Kind != "DISCARD_CREATE" || d == nil || !d.AbsenceVerified || d.Project != o.Project || d.OriginalID != o.OriginalID || d.ReviewSHA256 != o.ReviewSHA256 || !scopedPeerSHA(d.EvidenceSHA256) || !scopedPeerSHA(d.OriginalSHA256) {
			return zero, ErrInvalid
		}
		original, e := readDiscardCreateWithReservationTx(ctx, tx, d.Project, d.Bridge, d.OriginalID, d.UUID, o.ID)
		if e != nil || original.OriginalSHA256 != d.OriginalSHA256 || original.Original.NativeID != d.NativeID {
			return zero, ErrConflict
		}
		res, e := tx.ExecContext(ctx, "UPDATE operations SET state='FAILED',error_class=?,updated_at=? WHERE id=? AND layer=? AND state='UNKNOWN' AND native_operation_id=?", discardedCreateReason, now, d.OriginalID, d.Project, d.NativeID)
		if e != nil {
			return zero, e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return zero, ErrConflict
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'FAILED',?)", d.OriginalID, now, discardedCreateReason); e != nil {
			return zero, e
		}
		b, _ := json.Marshal(d)
		if _, e = tx.ExecContext(ctx, "INSERT INTO recovery_audit(operation_id,at,reviewer,decision,evidence_digest) VALUES(?,?,?,?,?)", d.OriginalID, now, "host-local:"+p.Reviewer, "RECOVERY_DISCARDED", digest(string(b))); e != nil {
			return zero, e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE operations SET box_uuid=?,incarnation=? WHERE id=?", d.UUID, d.UUID, o.ID); e != nil {
			return zero, e
		}
		detail = "DISCARDED:" + discardedCreateReason
	default:
		return zero, ErrInvalid
	}
	res, e := tx.ExecContext(ctx, "UPDATE operations SET state=?,error_class=?,updated_at=? WHERE id=? AND state=?", next, class, now, o.ID, o.State)
	if e != nil {
		return zero, e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return zero, ErrConflict
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,?,?)", o.ID, now, next, detail); e != nil {
		return zero, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO recovery_audit(operation_id,at,reviewer,decision,evidence_digest) VALUES(?,?,?,?,?)", o.ID, now, "host-local:"+p.Reviewer, "LOCAL_REVIEWED_SETTLEMENT", p.ReviewSHA256); e != nil {
		return zero, e
	}
	if e = tx.Commit(); e != nil {
		return zero, e
	}
	return s.Get(ctx, o.ID)
}
