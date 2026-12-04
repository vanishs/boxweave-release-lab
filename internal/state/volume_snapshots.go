package state

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type OwnedVolumeSnapshot struct {
	ID        string `json:"snapshot_id"`
	VolumeID  string `json:"volume_id"`
	CreatedAt string `json:"native_created_at"`
}

const volumeSnapshotCreate = "volume_snapshot_create"
const volumeSnapshotPrefix = "VOL_SNAPSHOT:"

const ownedVolumeSnapshotSelect = `SELECT o.id, o.native_operation_id, substr(e.safe_detail,14)
 FROM operations o JOIN operation_events e ON e.operation_id=o.id
 WHERE o.layer=? AND o.resource_key='volume:'||? AND o.action='volume_snapshot_create'
 AND o.state='SUCCEEDED' AND e.state='VERIFYING' AND substr(e.safe_detail,1,13)='VOL_SNAPSHOT:'
 AND NOT EXISTS(SELECT 1 FROM operations d WHERE d.layer=o.layer AND d.resource_key=o.resource_key
 AND d.action='volume_snapshot_delete' AND d.state='SUCCEEDED'
 AND json_extract(CASE WHEN json_valid(d.safe_intent) THEN d.safe_intent ELSE '{}' END,'$.snapshot_id')=o.id)`

func scanOwnedVolumeSnapshot(row interface{ Scan(...any) error }, volumeID string) (OwnedVolumeSnapshot, error) {
	out := OwnedVolumeSnapshot{VolumeID: volumeID}
	var nativeID string
	if err := row.Scan(&out.ID, &nativeID, &out.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return OwnedVolumeSnapshot{}, ErrNotFound
		}
		return OwnedVolumeSnapshot{}, err
	}
	if !validHexID(out.ID) || !validEnvironmentNativeID(nativeID) || !validVolumeSnapshotTime(out.CreatedAt) {
		return OwnedVolumeSnapshot{}, ErrResourceLocked
	}
	return out, nil
}

func validVolumeSnapshotTime(value string) bool {
	t, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && !t.IsZero() && t.UTC().Format(time.RFC3339Nano) == value
}

func readVolumeSnapshot(ctx context.Context, q credentialRowQuery, project, volumeID, id string) (OwnedVolumeSnapshot, error) {
	if project == "" || !validHexID(volumeID) || !validHexID(id) {
		return OwnedVolumeSnapshot{}, ErrInvalid
	}
	return scanOwnedVolumeSnapshot(q.QueryRowContext(ctx, ownedVolumeSnapshotSelect+" AND o.id=?", project, volumeID, id), volumeID)
}

func (s *Store) OwnedVolumeSnapshot(ctx context.Context, project, volumeID, id string) (OwnedVolumeSnapshot, error) {
	return readVolumeSnapshot(ctx, s.db, project, volumeID, id)
}

func (s *Store) ListOwnedVolumeSnapshots(ctx context.Context, project, volumeID, after string, limit int) ([]OwnedVolumeSnapshot, string, error) {
	if project == "" || !validHexID(volumeID) || after != "" && !validHexID(after) || limit < 0 || limit > 50 {
		return nil, "", ErrInvalid
	}
	if limit == 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, ownedVolumeSnapshotSelect+" AND o.id>? ORDER BY o.id LIMIT ?", project, volumeID, after, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]OwnedVolumeSnapshot, 0, limit)
	for rows.Next() {
		snap, err := scanOwnedVolumeSnapshot(rows, volumeID)
		if err != nil {
			return nil, "", err
		}
		if len(out) == limit {
			return out, out[len(out)-1].ID, nil
		}
		out = append(out, snap)
	}
	return out, "", rows.Err()
}

func recordVolumeSnapshotIdentity(ctx context.Context, tx *sql.Tx, id, created string, now int64) error {
	if !validVolumeSnapshotTime(created) {
		return ErrInvalid
	}
	detail := volumeSnapshotPrefix + created
	var existing, matching int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN state='VERIFYING' AND safe_detail=? THEN 1 ELSE 0 END),0)
 FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,13)='VOL_SNAPSHOT:'`, detail, id).Scan(&existing, &matching)
	if err != nil || existing > 1 || existing != matching {
		return ErrResourceLocked
	}
	if existing == 1 {
		return nil
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'VERIFYING',?)", id, now, detail)
	return err
}

func (s *Store) RecordVolumeSnapshotIdentity(ctx context.Context, id, nativeID, created string) error {
	if !validEnvironmentNativeID(nativeID) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operations WHERE id=? AND native_operation_id=? AND action=? AND state='VERIFYING'", id, nativeID, volumeSnapshotCreate).Scan(&n); err != nil || n != 1 {
		return ErrState
	}
	if err = recordVolumeSnapshotIdentity(ctx, tx, id, created, time.Now().UnixNano()); err != nil {
		return err
	}
	return tx.Commit()
}
