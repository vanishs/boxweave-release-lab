package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// VolumeIntent is the canonical typed intent; the native name is derived
// from the immutable original ID, never from a caller-selected host path.
type VolumeIntent struct {
	Description *string `json:"description,omitempty"`
	ExpiresAt   string  `json:"expires_at,omitempty"`
	Name        string  `json:"name,omitempty"`
	VolumeID    string  `json:"volume_id,omitempty"`
	BoxID       string  `json:"box_id,omitempty"`
	Path        string  `json:"path,omitempty"`
	SizeGiB     int64   `json:"size_gib,omitempty"`
	ReadOnly    bool    `json:"readonly,omitempty"`
	SnapshotID  string  `json:"snapshot_id,omitempty"`
}

type VolumeAttachment struct {
	BoxID    string `json:"box_id"`
	Name     string `json:"-"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"readonly"`
}

type OwnedVolume struct {
	ID         string            `json:"volume_id"`
	Name       string            `json:"name"`
	Project    string            `json:"project"`
	Pool       string            `json:"pool"`
	CreatedAt  string            `json:"native_created_at"`
	Attachment *VolumeAttachment `json:"attachment,omitempty"`
}

type VolumeIdentityEvidence struct {
	Pool      string `json:"pool"`
	CreatedAt string `json:"created_at"`
}

var volumeLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)

func ValidVolumeName(name string) bool   { return volumeLabelPattern.MatchString(name) }
func volumeClaim(id string) string       { return "volume:" + id }
func volumeNameClaim(name string) string { return "volume-name:" + name }

func IsVolumeAction(action string) bool {
	switch action {
	case "volume_create", "volume_copy", "volume_resize", "volume_update", "volume_snapshot_update", "volume_attach", "volume_detach", "volume_delete", volumeSnapshotCreate, "volume_snapshot_delete", "volume_snapshot_restore":
		return true
	}
	return false
}

func synchronousVolumeAction(action string) bool {
	return action == "volume_create" || action == "volume_resize" || action == "volume_update" || action == "volume_snapshot_update" || action == "volume_delete" || action == "volume_snapshot_restore"
}

const volumeCreatedPrefix = "VOL_CREATED:"
const volumePreparedPrefix = "VOL_PREPARED:"
const volumeSyncAck = "VOL_NATIVE_SYNC_ACK"

const ownedVolumeSelect = `SELECT o.id,o.layer,json_extract(o.safe_intent,'$.name'),e.safe_detail
 FROM operations o JOIN operation_events e ON e.operation_id=o.id
 WHERE o.action IN ('volume_create','volume_copy') AND o.state='SUCCEEDED'
 AND ((o.action='volume_create' AND o.native_operation_id='' AND EXISTS(SELECT 1 FROM operation_events a WHERE a.operation_id=o.id AND a.state='VERIFYING' AND a.safe_detail='VOL_NATIVE_SYNC_ACK')) OR (o.action='volume_copy' AND length(o.native_operation_id)=36))
 AND json_valid(o.safe_intent) AND e.state='VERIFYING' AND substr(e.safe_detail,1,12)='VOL_CREATED:'
 AND NOT EXISTS(SELECT 1 FROM operations d WHERE d.layer=o.layer AND d.action='volume_delete'
 AND d.state='SUCCEEDED' AND d.resource_key='volume:'||o.id AND json_valid(d.safe_intent)
 AND json_extract(d.safe_intent,'$.volume_id')=o.id
 AND EXISTS(SELECT 1 FROM operation_events a WHERE a.operation_id=d.id AND a.state='VERIFYING' AND a.safe_detail='VOL_NATIVE_SYNC_ACK'))`

func scanOwnedVolume(row interface{ Scan(...any) error }) (OwnedVolume, error) {
	var out OwnedVolume
	var detail string
	err := row.Scan(&out.ID, &out.Project, &out.Name, &detail)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnedVolume{}, ErrNotFound
	}
	if err != nil {
		return OwnedVolume{}, err
	}
	var ev VolumeIdentityEvidence
	if !validHexID(out.ID) || !ValidVolumeName(out.Name) || !strings.HasPrefix(detail, volumeCreatedPrefix) ||
		json.Unmarshal([]byte(strings.TrimPrefix(detail, volumeCreatedPrefix)), &ev) != nil || !ValidVolumeName(ev.Pool) {
		return OwnedVolume{}, ErrResourceLocked
	}
	if _, err = time.Parse(time.RFC3339Nano, ev.CreatedAt); err != nil {
		return OwnedVolume{}, ErrResourceLocked
	}
	out.Pool, out.CreatedAt = ev.Pool, ev.CreatedAt
	return out, nil
}

func readVolumeAttachment(ctx context.Context, q credentialRowQuery, project, id string) (*VolumeAttachment, error) {
	var action, raw, uuid, inc string
	err := q.QueryRowContext(ctx, `SELECT action,safe_intent,box_uuid,incarnation FROM operations
 WHERE layer=? AND action IN ('volume_attach','volume_detach') AND state='SUCCEEDED'
 AND json_valid(safe_intent) AND json_extract(safe_intent,'$.volume_id')=? ORDER BY rowid DESC LIMIT 1`, project, id).Scan(&action, &raw, &uuid, &inc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var in VolumeIntent
	if json.Unmarshal([]byte(raw), &in) != nil || in.VolumeID != id || in.BoxID != uuid || uuid != inc {
		return nil, ErrResourceLocked
	}
	if action == "volume_detach" {
		return nil, nil
	}
	box, err := readEnvironmentBox(ctx, q, project, uuid)
	if err != nil {
		return nil, err
	}
	if box.Incarnation != inc {
		return nil, ErrResourceLocked
	}
	if box.State == "DELETED" {
		return nil, nil
	}
	if box.State != "OWNED" || in.Path == "" {
		return nil, ErrResourceLocked
	}
	return &VolumeAttachment{BoxID: uuid, Name: box.Name, Path: in.Path, ReadOnly: in.ReadOnly}, nil
}

func readOwnedVolume(ctx context.Context, q credentialRowQuery, project, id string) (OwnedVolume, error) {
	if project == "" || !validHexID(id) {
		return OwnedVolume{}, ErrInvalid
	}
	v, err := scanOwnedVolume(q.QueryRowContext(ctx, ownedVolumeSelect+" AND o.layer=? AND o.id=?", project, id))
	if err != nil {
		return OwnedVolume{}, err
	}
	v.Attachment, err = readVolumeAttachment(ctx, q, project, id)
	return v, err
}

func (s *Store) OwnedVolume(ctx context.Context, project, id string) (OwnedVolume, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return OwnedVolume{}, err
	}
	defer tx.Rollback()
	v, err := readOwnedVolume(ctx, tx, project, id)
	if err != nil {
		return OwnedVolume{}, err
	}
	return v, tx.Commit()
}

func (s *Store) ListOwnedVolumes(ctx context.Context, project, after string, limit int) ([]OwnedVolume, string, error) {
	return s.ListOwnedVolumesAttached(ctx, project, after, limit, "")
}
func (s *Store) ListOwnedVolumesAttached(ctx context.Context, project, after string, limit int, boxID string) ([]OwnedVolume, string, error) {
	if project == "" || (after != "" && !validHexID(after)) || limit < 0 || limit > 50 || (boxID != "" && !validActivityBoxID(boxID)) {
		return nil, "", ErrInvalid
	}
	if limit == 0 {
		limit = 20
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	query := ownedVolumeSelect + " AND o.layer=? AND o.id>?"
	args := []any{project, after}
	if boxID != "" {
		query += ` AND EXISTS (SELECT 1 FROM operations a WHERE a.rowid=(SELECT a2.rowid FROM operations a2 WHERE a2.layer=o.layer AND a2.action IN ('volume_attach','volume_detach') AND a2.state='SUCCEEDED' AND json_valid(a2.safe_intent) AND json_extract(a2.safe_intent,'$.volume_id')=o.id ORDER BY a2.rowid DESC LIMIT 1) AND a.action='volume_attach' AND a.box_uuid=? )`
		args = append(args, boxID)
	}
	query += " ORDER BY o.id LIMIT ?"
	args = append(args, limit+1)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	out := make([]OwnedVolume, 0, limit)
	next := ""
	for rows.Next() {
		v, e := scanOwnedVolume(rows)
		if e != nil {
			rows.Close()
			return nil, "", e
		}
		if len(out) == limit {
			next = out[len(out)-1].ID
			break
		}
		out = append(out, v)
	}
	err = rows.Err()
	ce := rows.Close()
	if err != nil {
		return nil, "", err
	}
	if ce != nil {
		return nil, "", ce
	}
	for i := range out {
		out[i].Attachment, err = readVolumeAttachment(ctx, tx, project, out[i].ID)
		if err != nil {
			return nil, "", err
		}
	}
	return out, next, tx.Commit()
}

func validateVolumeAdmissionTx(ctx context.Context, tx *sql.Tx, a Admission, claims []string) error {
	if !IsVolumeAction(a.Action) {
		return nil
	}
	var in VolumeIntent
	if json.Unmarshal(a.SafeIntent, &in) != nil || in.ReadOnly && a.Action != "volume_attach" {
		return ErrInvalid
	}
	if a.Action == "volume_snapshot_delete" || a.Action == "volume_snapshot_restore" || a.Action == "volume_snapshot_update" {
		if !validHexID(in.SnapshotID) {
			return ErrInvalid
		}
	} else if in.SnapshotID != "" {
		return ErrInvalid
	}
	want := []string{}
	isNew := a.Action == "volume_create" || a.Action == "volume_copy"
	if in.Description != nil && ((!isNew && a.Action != "volume_update" && a.Action != "volume_snapshot_update") || len(*in.Description) > 512) {
		return ErrInvalid
	}
	if a.Action == "volume_update" && in.Description == nil || a.Action == "volume_snapshot_update" && in.Description == nil && in.ExpiresAt == "" {
		return ErrInvalid
	}
	if in.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, in.ExpiresAt)
		if err != nil || t.IsZero() || t.UTC().Format(time.RFC3339) != in.ExpiresAt || (a.Action != volumeSnapshotCreate && a.Action != "volume_snapshot_update") {
			return ErrInvalid
		}
	}
	if isNew {
		if !ValidVolumeName(in.Name) || a.ResourceKey != volumeNameClaim(in.Name) || in.BoxID != "" || in.Path != "" {
			return ErrInvalid
		}
		if a.Action == "volume_create" && (in.VolumeID != "" || in.SizeGiB < 1 || in.SizeGiB > 2048) || a.Action == "volume_copy" && in.SizeGiB != 0 {
			return ErrInvalid
		}
		want = append(want, volumeNameClaim(in.Name))
		var exists int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM ("+ownedVolumeSelect+" AND o.layer=? AND json_extract(o.safe_intent,'$.name')=?) LIMIT 1", a.Layer, in.Name).Scan(&exists)
		if err == nil {
			return ErrConflict
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	} else if in.Name != "" {
		return ErrInvalid
	}
	if a.Action != "volume_create" {
		v, err := readOwnedVolume(ctx, tx, a.Layer, in.VolumeID)
		if err != nil {
			return err
		}
		if in.SnapshotID != "" {
			if _, err := readVolumeSnapshot(ctx, tx, a.Layer, v.ID, in.SnapshotID); err != nil {
				return err
			}
		}
		want = append(want, volumeClaim(v.ID))
		if !isNew && a.ResourceKey != volumeClaim(v.ID) {
			return ErrInvalid
		}
		switch a.Action {
		case "volume_attach", "volume_detach":
			if !validActivityBoxID(in.BoxID) || in.BoxID != a.BoxUUID || in.BoxID != a.Incarnation || in.SizeGiB != 0 {
				return ErrInvalid
			}
			box, err := readEnvironmentBox(ctx, tx, a.Layer, in.BoxID)
			if err != nil {
				return err
			}
			if box.State != "OWNED" || box.Incarnation != box.UUID {
				return ErrNotFound
			}
			want = append(want, "box:"+box.Name)
			if a.Action == "volume_attach" && (v.Attachment != nil || in.Path == "") || a.Action == "volume_detach" && (v.Attachment == nil || v.Attachment.BoxID != in.BoxID || in.Path != "") {
				return ErrDependencyReview
			}
		default:
			if in.BoxID != "" || in.Path != "" {
				return ErrInvalid
			}
			if v.Attachment != nil {
				return ErrDependencyReview
			}
			if a.Action == "volume_resize" && (in.SizeGiB < 1 || in.SizeGiB > 2048) || a.Action != "volume_resize" && in.SizeGiB != 0 {
				return ErrInvalid
			}
		}
	}
	if a.Action != "volume_attach" && a.Action != "volume_detach" && (a.BoxUUID != "" || a.Incarnation != "") {
		return ErrInvalid
	}
	slices.Sort(want)
	if !slices.Equal(want, claims) {
		return ErrInvalid
	}
	return nil
}

// Native synchronous success is not an async operation and must never get
// a fabricated native ID. Persist the acknowledgement before verifying.
func (s *Store) RecordVolumeSyncAck(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var action string
	if err = tx.QueryRowContext(ctx, "SELECT action FROM operations WHERE id=? AND state='DISPATCHING' AND native_operation_id=''", id).Scan(&action); err != nil {
		return err
	}
	if !synchronousVolumeAction(action) {
		return ErrState
	}
	now := time.Now().UnixNano()
	res, err := tx.ExecContext(ctx, "UPDATE operations SET state='VERIFYING',updated_at=? WHERE id=? AND state='DISPATCHING' AND native_operation_id=''", now, id)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return ErrState
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'VERIFYING',?)", id, now, volumeSyncAck); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordVolumePreparation(ctx context.Context, id, pool string) error {
	if !validHexID(id) || !ValidVolumeName(pool) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operations WHERE id=? AND action IN ('volume_create','volume_copy') AND state='DISPATCHING' AND native_operation_id=''", id).Scan(&n); err != nil || n != 1 {
		return ErrState
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,13)='VOL_PREPARED:'", id).Scan(&n); err != nil || n != 0 {
		return ErrState
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'DISPATCHING',?)", id, time.Now().UnixNano(), volumePreparedPrefix+pool)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordVolumeIdentity(ctx context.Context, id, nativeID string, ev VolumeIdentityEvidence) error {
	if !validHexID(id) || !ValidVolumeName(ev.Pool) {
		return ErrInvalid
	}
	if _, err := time.Parse(time.RFC3339Nano, ev.CreatedAt); err != nil {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var action, stored string
	if err = tx.QueryRowContext(ctx, "SELECT action,native_operation_id FROM operations WHERE id=? AND action IN ('volume_create','volume_copy') AND state='VERIFYING'", id).Scan(&action, &stored); err != nil {
		return err
	}
	if stored != nativeID || (action == "volume_copy" && !validEnvironmentNativeID(nativeID)) || (action == "volume_create" && nativeID != "") {
		return ErrState
	}
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND state='DISPATCHING' AND safe_detail=?", id, volumePreparedPrefix+ev.Pool).Scan(&n); err != nil || n != 1 {
		return ErrState
	}
	if action == "volume_create" {
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND state='VERIFYING' AND safe_detail=?", id, volumeSyncAck).Scan(&n); err != nil || n != 1 {
			return ErrState
		}
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,12)='VOL_CREATED:'", id).Scan(&n); err != nil || n != 0 {
		return ErrState
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'VERIFYING',?)", id, time.Now().UnixNano(), volumeCreatedPrefix+string(raw))
	if err != nil {
		return err
	}
	return tx.Commit()
}
