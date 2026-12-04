package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Comparable evidence from the immutable original and currently held ledger
// claims. Never accept this structure from wire input.
type VolumeRecoveryEvidence struct {
	Intent                                  VolumeIntent
	Pool, CreatedAt, PriorBoxID, PriorName  string
	PriorPath, TargetPool, CopySize, Policy string
	SnapshotCreatedAt                       string
	DescriptionValue                        string
	DescriptionPresent                      bool
	SyncAck, PriorReadOnly                  bool
}

const volumeCopySizePrefix = "VOL_COPY_SIZE:"
const volumePolicyPrefix = "VOL_POLICY:"

func (s *Store) recordVolumePreparationEvent(ctx context.Context, id, action, detail, prefix string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operations WHERE id=? AND action=? AND state='DISPATCHING' AND native_operation_id=''", id, action).Scan(&n); err != nil || n != 1 {
		return ErrState
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,?)=?", id, len(prefix), prefix).Scan(&n); err != nil || n != 0 {
		return ErrState
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'DISPATCHING',?)", id, time.Now().UnixNano(), detail); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordVolumeCopySize(ctx context.Context, id, size string) error {
	if size == "" || len(size) > 64 || strings.ContainsAny(size, "\x00\r\n") {
		return ErrInvalid
	}
	return s.recordVolumePreparationEvent(ctx, id, "volume_copy", volumeCopySizePrefix+size, volumeCopySizePrefix)
}

func (s *Store) RecordVolumePolicy(ctx context.Context, id, policy string) error {
	if !validImageFingerprint(policy) {
		return ErrInvalid
	}
	r, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if r.Action != "volume_attach" && r.Action != "volume_detach" && r.Action != "volume_update" && r.Action != "volume_snapshot_update" {
		return ErrState
	}
	return s.recordVolumePreparationEvent(ctx, id, r.Action, volumePolicyPrefix+policy, volumePolicyPrefix)
}

func readVolumePreparedValue(ctx context.Context, q credentialRowQuery, id, prefix string) (string, error) {
	var raw string
	var n int
	err := q.QueryRowContext(ctx, "SELECT COALESCE(MAX(safe_detail),''),COUNT(*) FROM operation_events WHERE operation_id=? AND state='DISPATCHING' AND substr(safe_detail,1,?)=?", id, len(prefix), prefix).Scan(&raw, &n)
	if err != nil {
		return "", err
	}
	if n > 1 {
		return "", ErrResourceLocked
	}
	return strings.TrimPrefix(raw, prefix), nil
}

func readVolumeRecoveryEvidence(ctx context.Context, q credentialRowQuery, t RecoveryTarget) (VolumeRecoveryEvidence, error) {
	var out VolumeRecoveryEvidence
	if json.Unmarshal([]byte(t.SafeIntent), &out.Intent) != nil {
		return VolumeRecoveryEvidence{}, nil
	}
	if out.Intent.Description != nil {
		out.DescriptionPresent = true
		out.DescriptionValue = *out.Intent.Description
		out.Intent.Description = nil
	}
	if t.Action != "volume_create" {
		v, err := readOwnedVolume(ctx, q, t.Layer, out.Intent.VolumeID)
		if errors.Is(err, ErrNotFound) {
			return VolumeRecoveryEvidence{}, nil
		}
		if err != nil {
			return out, err
		}
		out.Pool, out.CreatedAt = v.Pool, v.CreatedAt
		if v.Attachment != nil {
			out.PriorBoxID, out.PriorName, out.PriorPath, out.PriorReadOnly = v.Attachment.BoxID, v.Attachment.Name, v.Attachment.Path, v.Attachment.ReadOnly
		}
	}
	if out.Intent.SnapshotID != "" {
		snap, err := readVolumeSnapshot(ctx, q, t.Layer, out.Intent.VolumeID, out.Intent.SnapshotID)
		if err != nil {
			return out, err
		}
		out.SnapshotCreatedAt = snap.CreatedAt
	}
	var err error
	out.TargetPool, err = readVolumePreparedValue(ctx, q, t.ID, volumePreparedPrefix)
	if err != nil {
		return out, err
	}
	out.CopySize, err = readVolumePreparedValue(ctx, q, t.ID, volumeCopySizePrefix)
	if err != nil {
		return out, err
	}
	out.Policy, err = readVolumePreparedValue(ctx, q, t.ID, volumePolicyPrefix)
	if err != nil {
		return out, err
	}
	var n int
	err = q.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND state='VERIFYING' AND safe_detail=?", t.ID, volumeSyncAck).Scan(&n)
	if err != nil {
		return out, err
	}
	out.SyncAck = n == 1
	return out, nil
}

func finishVolumeRecoveryTx(ctx context.Context, tx *sql.Tx, t RecoveryTarget, p RecoveryProof, stream string, now int64) error {
	if stream != "" || t.State != "UNKNOWN" || t.Released || p.NativeID != t.NativeID || p.UUID != t.UUID ||
		p.Reason != "VOLUME_TERMINAL_NO_REPLAY" || !validImageFingerprint(p.Fingerprint) || p.Volume != t.Volume {
		return ErrResourceLocked
	}
	e := t.Volume
	if synchronousVolumeAction(t.Action) {
		if !e.SyncAck || t.NativeID != "" {
			return ErrResourceLocked
		}
	} else if !validEnvironmentNativeID(t.NativeID) {
		return ErrResourceLocked
	}
	var expected []string
	newVolume := t.Action == "volume_create" || t.Action == "volume_copy"
	if newVolume {
		if !ValidVolumeName(e.Intent.Name) || t.Resource != volumeNameClaim(e.Intent.Name) || !ValidVolumeName(e.TargetPool) {
			return ErrResourceLocked
		}
		expected = append(expected, t.Resource)
	}
	if t.Action != "volume_create" {
		if !validHexID(e.Intent.VolumeID) || !ValidVolumeName(e.Pool) || e.CreatedAt == "" {
			return ErrResourceLocked
		}
		expected = append(expected, volumeClaim(e.Intent.VolumeID))
		if !newVolume && t.Resource != volumeClaim(e.Intent.VolumeID) {
			return ErrResourceLocked
		}
	}
	if t.Action == "volume_attach" || t.Action == "volume_detach" {
		if t.OwnedState != "OWNED" || t.UUID != t.Incarnation || t.UUID != e.Intent.BoxID || !validImageFingerprint(e.Policy) ||
			(t.LifecyclePinStatus != "PINNED" && t.LifecyclePinStatus != "LEGACY_UNPINNED") || p.LifecycleBinding != t.LifecycleBinding {
			return ErrResourceLocked
		}
		if t.Action == "volume_attach" && (e.PriorBoxID != "" || e.Intent.Path == "") ||
			t.Action == "volume_detach" && (e.PriorBoxID != t.UUID || e.PriorName != t.Name || e.PriorPath == "") {
			return ErrResourceLocked
		}
		expected = append(expected, "box:"+t.Name)
	} else if t.UUID != "" || t.Incarnation != "" || e.PriorBoxID != "" {
		return ErrResourceLocked
	}
	if (t.Action == "volume_update" || t.Action == "volume_snapshot_update") && !validImageFingerprint(e.Policy) {
		return ErrResourceLocked
	}
	if t.Action == "volume_copy" && (e.CopySize == "" || e.Pool != e.TargetPool) {
		return ErrResourceLocked
	}
	rows, err := tx.QueryContext(ctx, "SELECT resource_key,layer FROM operation_resource_claims WHERE operation_id=? ORDER BY resource_key", t.ID)
	if err != nil {
		return err
	}
	var actual []string
	for rows.Next() {
		var key, layer string
		if err = rows.Scan(&key, &layer); err != nil || layer != t.Layer {
			rows.Close()
			return ErrResourceLocked
		}
		actual = append(actual, key)
	}
	err = rows.Err()
	ce := rows.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	slices.Sort(expected)
	if !slices.Equal(expected, actual) {
		return ErrResourceLocked
	}
	var busy int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM operations o WHERE o.layer=? AND o.id<>? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN','OBSERVING')
 AND (o.action='box_peer_set' OR (?<>'' AND o.box_uuid=? AND o.incarnation=?) OR EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=o.id AND c.resource_key='delete-project:'||o.layer)
 OR EXISTS(SELECT 1 FROM operation_resource_claims c JOIN operation_resource_claims orig ON orig.operation_id=? AND c.layer=orig.layer AND c.resource_key=orig.resource_key WHERE c.operation_id=o.id))`, t.Layer, t.ID, t.UUID, t.UUID, t.Incarnation, t.ID).Scan(&busy); err != nil || busy != 0 {
		return ErrResourceLocked
	}
	if newVolume {
		if _, err = time.Parse(time.RFC3339Nano, p.VolumeCreatedAt); err != nil {
			return ErrResourceLocked
		}
		raw, err := json.Marshal(VolumeIdentityEvidence{Pool: e.TargetPool, CreatedAt: p.VolumeCreatedAt})
		if err != nil {
			return err
		}
		detail := volumeCreatedPrefix + string(raw)
		var existing, matching int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(CASE WHEN safe_detail=? AND state='VERIFYING' THEN 1 ELSE 0 END),0) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,12)='VOL_CREATED:'", detail, t.ID).Scan(&existing, &matching); err != nil || existing > 1 || existing != matching {
			return ErrResourceLocked
		}
		if existing == 0 {
			if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'VERIFYING',?)", t.ID, now, detail); err != nil {
				return err
			}
		}
	} else if t.Action == volumeSnapshotCreate {
		if err := recordVolumeSnapshotIdentity(ctx, tx, t.ID, p.VolumeCreatedAt, now); err != nil {
			return err
		}
	} else if p.VolumeCreatedAt != "" {
		return ErrResourceLocked
	}
	res, err := tx.ExecContext(ctx, "UPDATE operations SET state='SUCCEEDED',error_class='',updated_at=? WHERE id=? AND state='UNKNOWN' AND updated_at=?", now, t.ID, t.UpdatedAt)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED','VOLUME_TERMINAL_NO_REPLAY')", t.ID, now)
	return err
}
