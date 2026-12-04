package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type transferRecord struct {
	ID, StageID, Hash, State        string
	Total, Chunk, Attempts, Expires int64
	Identity                        transferStageIdentity
	Released                        bool
	FinalID, FinalKind              string
	Original                        transferOriginal
	BeginState                      string
	Updated                         int64
}

func readTransfer(ctx context.Context, q credentialRowQuery, layer, id string) (transferRecord, error) {
	var t transferRecord
	var raw []byte
	var box, incarnation string
	e := q.QueryRowContext(ctx, `SELECT t.begin_operation_id,t.stage_id,t.total_bytes,t.sha256,t.chunk_bytes,t.max_range_attempts,t.expires_at,t.state,COALESCE(t.stage_device,''),COALESCE(t.stage_inode,''),t.stage_released,COALESCE(t.final_operation_id,''),COALESCE(t.final_kind,''),o.safe_intent,o.state,o.updated_at,o.box_uuid,o.incarnation FROM file_transfers t JOIN operations o ON o.id=t.begin_operation_id WHERE o.layer=? AND o.action='box_file_transfer' AND t.begin_operation_id=?`, layer, id).Scan(&t.ID, &t.StageID, &t.Total, &t.Hash, &t.Chunk, &t.Attempts, &t.Expires, &t.State, &t.Identity.Device, &t.Identity.Inode, &t.Released, &t.FinalID, &t.FinalKind, &raw, &t.BeginState, &t.Updated, &box, &incarnation)
	if errors.Is(e, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if e != nil {
		return t, e
	}
	if json.Unmarshal(raw, &t.Original) != nil || t.Original.Request.Mode != "begin" || !t.Original.Request.valid() || t.Original.Destination.Project != layer || t.Original.Destination.UUID != box || t.Original.Destination.Incarnation != incarnation || t.Original.Destination.UUID != t.Original.Request.Destination.BoxID || t.Total != t.Original.Request.Size || t.Hash != t.Original.Request.SHA256 || !validTransferPlan(t.Total, t.Chunk, t.Attempts) {
		return transferRecord{}, ErrState
	}
	chunk, attempts := t.Original.Request.plan()
	if t.Chunk != chunk || t.Attempts != attempts {
		return transferRecord{}, ErrState
	}
	return t, nil
}

func (s *Store) TransferDestination(ctx context.Context, layer, id string) (OwnedBox, error) {
	t, e := readTransfer(ctx, s.db, layer, id)
	return t.Original.Destination, e
}

func verifyTransferOwnedTx(ctx context.Context, tx *sql.Tx, b OwnedBox) error {
	var n int
	e := tx.QueryRowContext(ctx, "SELECT count(*) FROM owned_boxes WHERE uuid=? AND incarnation=? AND name=? AND project=? AND state='OWNED'", b.UUID, b.Incarnation, b.Name, b.Project).Scan(&n)
	if e != nil {
		return e
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}

func stageTransferAdmissionTx(ctx context.Context, tx *sql.Tx, a Admission, id string) error {
	if a.Transfer == nil {
		if a.Action == "box_file_transfer" {
			return ErrInvalid
		}
		return nil
	}
	i := *a.Transfer
	r := i.Request
	if e := verifyTransferOwnedTx(ctx, tx, i.Destination); e != nil {
		return e
	}
	if r.Mode == "copy" {
		return verifyTransferOwnedTx(ctx, tx, i.Source)
	}
	if r.Mode == "from_artifact" {
		obj, e := readArtifact(ctx, tx, a.Layer, r.ArtifactID)
		if e != nil {
			return e
		}
		if obj.State != "SEALED" || obj.Kind != "file" || obj.Size > TransferMaxBytes {
			return ErrState
		}
		return nil
	}
	if r.Mode == "begin" {
		chunk, attempts := r.plan()
		if !validTransferPlan(r.Size, chunk, attempts) {
			return ErrInvalid
		}
		var n, reserved int64
		e := tx.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(total_bytes),0) FROM file_transfers WHERE stage_released=0").Scan(&n, &reserved)
		if e != nil {
			return e
		}
		if n >= TransferMaxStages || reserved < 0 || reserved > TransferMaxReservedBytes-r.Size {
			return ErrResourceLocked
		}
		stage, e := newID()
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO file_transfers(begin_operation_id,stage_id,total_bytes,sha256,chunk_bytes,max_range_attempts,expires_at,state) VALUES(?,?,?,?,?,?,?,'RESERVED')`, id, stage, r.Size, r.SHA256, chunk, attempts, time.Now().Add(time.Hour).UnixNano())
		return e
	}
	t, e := readTransfer(ctx, tx, a.Layer, r.TransferID)
	if e != nil {
		return e
	}
	if t.Original.Destination != i.Destination || t.State != "OPEN" || t.BeginState != "SUCCEEDED" || t.Released || time.Now().UnixNano() >= t.Expires {
		return ErrState
	}
	progress, e := transferPrefix(ctx, tx, t)
	if e != nil {
		return e
	}
	if progress.Pending != nil {
		return ErrResourceLocked
	}
	switch r.Mode {
	case "chunk":
		if progress.Attempts >= t.Attempts || r.Offset != progress.Prefix || r.Size != min(t.Chunk, t.Total-progress.Prefix) || r.Size <= 0 {
			return ErrInvalid
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO file_transfer_ranges(begin_operation_id,operation_id,byte_offset,byte_length,sha256,state) VALUES(?,?,?,?,?,'PENDING')`, t.ID, id, r.Offset, r.Size, r.SHA256)
	case "commit", "abort":
		if r.Mode == "commit" && progress.Prefix != t.Total {
			return ErrState
		}
		_, e = tx.ExecContext(ctx, `UPDATE file_transfers SET state='FINALIZING',final_operation_id=?,final_kind=? WHERE begin_operation_id=? AND state='OPEN'`, id, r.Mode, t.ID)
	default:
		return ErrInvalid
	}
	return e
}
