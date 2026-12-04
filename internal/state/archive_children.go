package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type ArchiveChildIntent struct {
	BoxID     string `json:"box_id"`
	ChildID   string `json:"child_id,omitempty"`
	Name      string `json:"name,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}
type OwnedArchiveChild struct {
	ID        string `json:"id"`
	BoxID     string `json:"box_id"`
	Kind      string `json:"kind"`
	Name      string `json:"name,omitempty"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"requested_expires_at,omitempty"`
}

func IsArchiveChildAction(action string) bool {
	switch action {
	case "snapshot_create", "snapshot_delete", "snapshot_restore", "snapshot_update", "backup_create", "backup_delete", "backup_export":
		return true
	}
	return false
}
func (i ArchiveChildIntent) Valid(action string) bool {
	if !validActivityBoxID(i.BoxID) || !IsArchiveChildAction(action) {
		return false
	}
	if strings.HasSuffix(action, "_create") {
		if i.ChildID != "" || len(i.Name) > 96 || (i.Name != "" && !validOwnedImageAlias(i.Name)) {
			return false
		}
		if i.ExpiresAt != "" {
			t, e := time.Parse(time.RFC3339Nano, i.ExpiresAt)
			if e != nil || t.IsZero() || t.UTC().Format(time.RFC3339Nano) != i.ExpiresAt {
				return false
			}
		}
		return true
	}
	if action == "snapshot_update" {
		t, e := time.Parse(time.RFC3339, i.ExpiresAt)
		return validHexID(i.ChildID) && i.Name == "" && e == nil && !t.IsZero() && t.UTC().Format(time.RFC3339) == i.ExpiresAt
	}
	return validHexID(i.ChildID) && i.Name == "" && i.ExpiresAt == ""
}

const archiveChildSelect = `SELECT o.id,o.box_uuid,o.action,o.safe_intent,o.native_operation_id,e.safe_detail
 FROM operations o JOIN operation_events e ON e.operation_id=o.id
 JOIN owned_boxes b ON b.uuid=o.box_uuid AND b.incarnation=o.incarnation AND b.project=o.layer AND b.state='OWNED'
 WHERE o.layer=? AND o.box_uuid=? AND o.action=? AND o.state='SUCCEEDED'
 AND e.state='VERIFYING' AND substr(e.safe_detail,1,14)='ARCHIVE_CHILD:'
 AND NOT EXISTS(SELECT 1 FROM operations d WHERE d.layer=o.layer AND d.box_uuid=o.box_uuid
 AND d.incarnation=o.incarnation AND d.action=replace(o.action,'_create','_delete') AND d.state='SUCCEEDED'
 AND json_extract(d.safe_intent,'$.child_id')=o.id)`

func scanArchiveChild(row interface{ Scan(...any) error }) (OwnedArchiveChild, error) {
	var a OwnedArchiveChild
	var action, nativeID, evidence string
	var raw []byte
	e := row.Scan(&a.ID, &a.BoxID, &action, &raw, &nativeID, &evidence)
	if errors.Is(e, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if e != nil {
		return a, e
	}
	var in ArchiveChildIntent
	if json.Unmarshal(raw, &in) != nil || !in.Valid(action) || in.BoxID != a.BoxID || !validEnvironmentNativeID(nativeID) {
		return a, ErrState
	}
	ack, created, ok := strings.Cut(strings.TrimPrefix(evidence, "ARCHIVE_CHILD:"), ":")
	t, e := time.Parse(time.RFC3339Nano, created)
	if !ok || ack != nativeID || e != nil || t.IsZero() {
		return a, ErrState
	}
	a.Kind = strings.TrimSuffix(action, "_create")
	a.Name = in.Name
	a.CreatedAt = created
	a.ExpiresAt = in.ExpiresAt
	return a, nil
}
func readArchiveChild(ctx context.Context, q credentialRowQuery, project, boxID, kind, id string) (OwnedArchiveChild, error) {
	if project == "" || !validActivityBoxID(boxID) || !validHexID(id) || (kind != "snapshot" && kind != "backup") {
		return OwnedArchiveChild{}, ErrInvalid
	}
	return scanArchiveChild(q.QueryRowContext(ctx, archiveChildSelect+" AND o.id=?", project, boxID, kind+"_create", id))
}
func (s *Store) OwnedArchiveChild(ctx context.Context, project, boxID, kind, id string) (OwnedArchiveChild, error) {
	return readArchiveChild(ctx, s.db, project, boxID, kind, id)
}
func (s *Store) ListArchiveChildren(ctx context.Context, project, boxID, kind, after string, limit int) ([]OwnedArchiveChild, string, error) {
	if project == "" || !validActivityBoxID(boxID) || (kind != "snapshot" && kind != "backup") || (after != "" && !validHexID(after)) || limit < 0 || limit > 50 {
		return nil, "", ErrInvalid
	}
	if limit == 0 {
		limit = 20
	}
	rows, e := s.db.QueryContext(ctx, archiveChildSelect+" AND o.id>? ORDER BY o.id LIMIT ?", project, boxID, kind+"_create", after, limit+1)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	out := make([]OwnedArchiveChild, 0, limit)
	next := ""
	for rows.Next() {
		a, e := scanArchiveChild(rows)
		if e != nil {
			return nil, "", e
		}
		if len(out) == limit {
			next = out[len(out)-1].ID
			break
		}
		out = append(out, a)
	}
	return out, next, rows.Err()
}
func validateArchiveChildAdmissionTx(ctx context.Context, tx *sql.Tx, a Admission) error {
	if !IsArchiveChildAction(a.Action) {
		return nil
	}
	var in ArchiveChildIntent
	if json.Unmarshal(a.SafeIntent, &in) != nil || !in.Valid(a.Action) || a.BoxUUID != in.BoxID || a.Incarnation != in.BoxID || len(a.ResourceKeys) != 0 {
		return ErrInvalid
	}
	box, e := readEnvironmentBox(ctx, tx, a.Layer, in.BoxID)
	if e != nil {
		return e
	}
	if box.State != "OWNED" || box.Incarnation != a.Incarnation || a.ResourceKey != "box:"+box.Name {
		return ErrNotFound
	}
	if !strings.HasSuffix(a.Action, "_create") {
		kind, _, _ := strings.Cut(a.Action, "_")
		_, e = readArchiveChild(ctx, tx, a.Layer, in.BoxID, kind, in.ChildID)
		if e == nil && a.Action == "backup_export" {
			e = reserveArtifactBytes(ctx, tx, a.Layer, ArtifactMaxBytes)
		}
	}
	return e
}
func (s *Store) RecordArchiveChildIdentity(ctx context.Context, id, nativeID, created string) error {
	t, e := time.Parse(time.RFC3339Nano, created)
	if e != nil || t.IsZero() || !validEnvironmentNativeID(nativeID) {
		return ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM operations WHERE id=? AND state='VERIFYING' AND native_operation_id=? AND action IN ('snapshot_create','backup_create')", id, nativeID).Scan(&n); e != nil || n != 1 {
		return ErrState
	}
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,14)='ARCHIVE_CHILD:'", id).Scan(&n); e != nil || n != 0 {
		return ErrState
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'VERIFYING',?)", id, time.Now().UnixNano(), "ARCHIVE_CHILD:"+nativeID+":"+created); e != nil {
		return e
	}
	return tx.Commit()
}
