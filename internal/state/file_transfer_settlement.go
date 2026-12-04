package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

func oneTransferRow(result sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return ErrState
	}
	return nil
}

// Only called in the SAME transaction as a proven FAILED/CANCELLED original
// or a conservatively classified UNKNOWN effect. A stage is never adopted.
func settleTransferTransitionTx(ctx context.Context, tx *sql.Tx, id, next string) error {
	var action, layer string
	var raw []byte
	e := tx.QueryRowContext(ctx, "SELECT action,layer,safe_intent FROM operations WHERE id=?", id).Scan(&action, &layer, &raw)
	if e != nil {
		return e
	}
	if action != "box_file_transfer" {
		return nil
	}
	var i transferOriginal
	if json.Unmarshal(raw, &i) != nil || !i.Request.valid() {
		return ErrState
	}
	r := i.Request
	if r.Mode == "copy" || r.Mode == "from_artifact" {
		return nil
	}
	target := r.TransferID
	if r.Mode == "begin" {
		target = id
	}
	if next == "UNKNOWN" {
		return oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET state='UNKNOWN' WHERE begin_operation_id=? AND state IN ('RESERVED','OPEN','FINALIZING','UNKNOWN')", target))
	}
	if next != "FAILED" && next != "CANCELLED" {
		return nil
	}
	switch r.Mode {
	case "begin":
		return oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET state='FAILED',stage_released=1 WHERE begin_operation_id=? AND state='RESERVED' AND stage_inode IS NULL", id))
	case "chunk":
		return oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfer_ranges SET state='FAILED_NO_EFFECT' WHERE operation_id=? AND begin_operation_id=? AND state='PENDING'", id, target))
	case "commit", "abort":
		return oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET state='OPEN',final_operation_id=NULL,final_kind=NULL WHERE begin_operation_id=? AND state='FINALIZING' AND final_operation_id=?", target, id))
	}
	return ErrState
}

func (s *Store) finishTransfer(ctx context.Context, id string, i transferOriginal, t transferRecord, identity transferStageIdentity, detail string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var raw []byte
	if e = tx.QueryRowContext(ctx, `SELECT safe_intent FROM operations WHERE id=? AND action='box_file_transfer' AND state='DISPATCHING' AND layer=? AND box_uuid=? AND incarnation=? AND native_operation_id=''`, id, i.Destination.Project, i.Destination.UUID, i.Destination.Incarnation).Scan(&raw); e != nil {
		return e
	}
	var stored transferOriginal
	if json.Unmarshal(raw, &stored) != nil || stored != i {
		return ErrState
	}
	if e = verifyTransferOwnedTx(ctx, tx, i.Destination); e != nil {
		return e
	}
	r := i.Request
	switch r.Mode {
	case "copy":
		e = verifyTransferOwnedTx(ctx, tx, i.Source)
	case "from_artifact":
		var obj Artifact
		obj, e = readArtifact(ctx, tx, i.Destination.Project, r.ArtifactID)
		if e == nil && (obj.State != "SEALED" || obj.Kind != "file") {
			e = ErrState
		}
	case "begin":
		if identity.Device == "" || identity.Inode == "" {
			return ErrState
		}
		e = oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET state='OPEN',stage_device=?,stage_inode=? WHERE begin_operation_id=? AND state='RESERVED' AND stage_id=?", identity.Device, identity.Inode, id, t.StageID))
	case "chunk":
		e = oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfer_ranges SET state='VERIFIED' WHERE operation_id=? AND begin_operation_id=? AND state='PENDING'", id, t.ID))
	case "commit", "abort":
		next := "COMMITTED"
		if r.Mode == "abort" {
			next = "ABORTED"
		}
		e = oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET state=? WHERE begin_operation_id=? AND state='FINALIZING' AND final_operation_id=? AND final_kind=?", next, t.ID, id, r.Mode))
	default:
		return ErrState
	}
	if e != nil {
		return e
	}
	now := time.Now().UnixNano()
	if e = oneTransferRow(tx.ExecContext(ctx, "UPDATE operations SET state='SUCCEEDED',error_class='',updated_at=? WHERE id=? AND state='DISPATCHING'", now, id)); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED',?)", id, now, detail); e != nil {
		return e
	}
	return tx.Commit()
}
