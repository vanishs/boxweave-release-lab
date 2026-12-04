package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Independent archive limits, not the guest-file transfer policy.
const ArtifactMaxBytes int64 = 2 << 30
const ArtifactChunkBytes int64 = 1 << 20
const ArtifactMaxReservedBytes int64 = 8 << 30
const ArtifactMaxObjects = 16
const ArtifactMaxRanges = 8192

type ArtifactIntent struct {
	ChunkBytes       int64  `json:"chunk_bytes,omitempty"`
	MaxRangeAttempts int64  `json:"max_range_attempts,omitempty"`
	ArtifactID       string `json:"artifact_id,omitempty"`
	Kind             string `json:"kind,omitempty"`
	Size             int64  `json:"size,omitempty"`
	Offset           int64  `json:"offset,omitempty"`
	SHA256           string `json:"sha256,omitempty"`
	SourceBoxID      string `json:"source_box_id,omitempty"`
	SourcePath       string `json:"source_path,omitempty"`
}
type Artifact struct {
	ChunkBytes        int64          `json:"chunk_bytes,omitempty"`
	VerifiedRanges    int64          `json:"verified_ranges"`
	AttemptsRemaining int64          `json:"range_attempts_remaining"`
	NextRange         *TransferRange `json:"next_range,omitempty"`
	PendingRange      *TransferRange `json:"pending_range,omitempty"`
	Final             *TransferFinal `json:"final,omitempty"`
	BlockedReason     string         `json:"blocked_reason,omitempty"`
	attempts          int64
	maxAttempts       int64
	ID                string `json:"artifact_id"`
	Kind              string `json:"kind"`
	SourceBoxID       string `json:"source_box_id,omitempty"`
	SourceImageID     string `json:"source_image_id,omitempty"`
	SourceFingerprint string `json:"source_fingerprint,omitempty"`
	Format            string `json:"format,omitempty"`
	SourceBackupID    string `json:"source_backup_id,omitempty"`
	SourcePath        string `json:"source_path,omitempty"`
	Size              int64  `json:"size"`
	SHA256            string `json:"sha256"`
	VerifiedBytes     int64  `json:"verified_bytes"`
	State             string `json:"state"`
	identity          transferStageIdentity
	ranges            int
}

const artifactStageEvidence = "ARTIFACT_STAGE:"
const artifactRangeEvidence = "ARTIFACT_RANGE_VERIFIED"
const artifactSealEvidence = "ARTIFACT_SEALED"
const artifactRemoveEvidence = "ARTIFACT_REMOVED"

func IsArtifactAction(action string) bool {
	switch action {
	case "image_export", "artifact_from_file", "artifact_begin", "artifact_chunk", "artifact_commit", "artifact_abort", "artifact_delete":
		return true
	}
	return false
}
func (i ArtifactIntent) plan() (int64, int64) {
	chunk, attempts := i.ChunkBytes, i.MaxRangeAttempts
	if chunk == 0 {
		chunk = ArtifactChunkBytes
	}
	if attempts == 0 {
		attempts = ArtifactMaxRanges
	}
	return chunk, attempts
}
func (i ArtifactIntent) valid(action string) bool {
	if action != "artifact_begin" && (i.ChunkBytes != 0 || i.MaxRangeAttempts != 0) {
		return false
	}
	chunk, attempts := i.plan()
	if action == "artifact_begin" && (chunk <= 0 || chunk > ArtifactChunkBytes || attempts <= 0 || attempts > ArtifactMaxRanges || i.Size > chunk*attempts) {
		return false
	}
	if action == "artifact_from_file" {
		return i.ArtifactID == "" && i.Kind == "" && i.Size == 0 && i.Offset == 0 && i.SHA256 == "" && validActivityBoxID(i.SourceBoxID) && validTransferRef(TransferRef{i.SourceBoxID, i.SourcePath})
	}
	if i.SourceBoxID != "" || i.SourcePath != "" {
		return false
	}
	switch action {
	case "artifact_begin":
		return i.ArtifactID == "" && (i.Kind == "instance_backup" || i.Kind == "image") && i.Size > 0 && i.Size <= ArtifactMaxBytes && i.Offset == 0 && validTransferHex(i.SHA256, 64)
	case "artifact_chunk":
		return validHexID(i.ArtifactID) && i.Kind == "" && i.Size > 0 && i.Size <= ArtifactChunkBytes && i.Offset >= 0 && i.Offset <= ArtifactMaxBytes-i.Size && validTransferHex(i.SHA256, 64)
	case "artifact_commit", "artifact_abort", "artifact_delete":
		return validHexID(i.ArtifactID) && i.Kind == "" && i.Size == 0 && i.Offset == 0 && i.SHA256 == ""
	}
	return false
}
func artifactClaim(id string) string { return "artifact:" + id }

type artifactQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// The independent artifact ID is the successful begin original, not a path.
func readArtifact(ctx context.Context, q artifactQuery, project, id string) (Artifact, error) {
	var a Artifact
	if project == "" || !validHexID(id) {
		return a, ErrInvalid
	}
	var raw []byte
	var evidence, originalAction string
	var count int
	e := q.QueryRowContext(ctx, `SELECT o.safe_intent,e.safe_detail,o.action,
 (SELECT count(*) FROM operation_events x WHERE x.operation_id=o.id AND x.state='SUCCEEDED')
 FROM operations o JOIN operation_events e ON e.operation_id=o.id
 WHERE o.layer=? AND o.id=? AND o.action IN ('artifact_begin','backup_export','artifact_from_file','image_export') AND o.state='SUCCEEDED'
 AND o.native_operation_id='' AND e.state='SUCCEEDED' AND ((o.action='artifact_begin' AND substr(e.safe_detail,1,15)='ARTIFACT_STAGE:') OR (o.action IN ('backup_export','artifact_from_file','image_export') AND substr(e.safe_detail,1,16)='ARTIFACT_EXPORT:'))`, project, id).Scan(&raw, &evidence, &originalAction, &count)
	if errors.Is(e, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if e != nil {
		return a, e
	}
	if count != 1 {
		return a, ErrState
	}
	if originalAction == "backup_export" {
		var in ArchiveChildIntent
		var ex artifactExportRecord
		if json.Unmarshal(raw, &in) != nil || !in.Valid("backup_export") || json.Unmarshal([]byte(strings.TrimPrefix(evidence, artifactExportEvidence)), &ex) != nil || ex.Size <= 0 || ex.Size > ArtifactMaxBytes || !validTransferHex(ex.SHA256, 64) || ex.Device == "" || ex.Inode == "" {
			return a, ErrState
		}
		a = Artifact{ID: id, Kind: "instance_backup", Size: ex.Size, SHA256: ex.SHA256, VerifiedBytes: ex.Size, State: "SEALED", identity: transferStageIdentity{ex.Device, ex.Inode}, SourceBoxID: in.BoxID, SourceBackupID: in.ChildID}
	} else if originalAction == "image_export" {
		var in struct {
			ImageID string `json:"image_id"`
		}
		var ex artifactExportRecord
		if json.Unmarshal(raw, &in) != nil || !validHexID(in.ImageID) || json.Unmarshal([]byte(strings.TrimPrefix(evidence, artifactExportEvidence)), &ex) != nil || ex.Size <= 0 || ex.Size > ArtifactMaxBytes || !validTransferHex(ex.SHA256, 64) || ex.Device == "" || ex.Inode == "" {
			return a, ErrState
		}
		if !ex.ImageExportProvenance.valid(ex.SHA256) {
			return a, ErrState
		}
		a = Artifact{ID: id, Kind: "image", Format: ex.Format, SourceImageID: in.ImageID, SourceFingerprint: ex.SourceFingerprint, Size: ex.Size, SHA256: ex.SHA256, VerifiedBytes: ex.Size, State: "SEALED", identity: transferStageIdentity{ex.Device, ex.Inode}}
	} else if originalAction == "artifact_from_file" {
		var in ArtifactIntent
		var ex artifactExportRecord
		if json.Unmarshal(raw, &in) != nil || !in.valid(originalAction) || json.Unmarshal([]byte(strings.TrimPrefix(evidence, artifactExportEvidence)), &ex) != nil || ex.Size < 0 || ex.Size > TransferMaxBytes || !validTransferHex(ex.SHA256, 64) || ex.Device == "" || ex.Inode == "" {
			return a, ErrState
		}
		a = Artifact{ID: id, Kind: "file", SourceBoxID: in.SourceBoxID, SourcePath: in.SourcePath, Size: ex.Size, SHA256: ex.SHA256, VerifiedBytes: ex.Size, State: "SEALED", identity: transferStageIdentity{ex.Device, ex.Inode}}
	} else {
		var in ArtifactIntent
		if count != 1 || json.Unmarshal(raw, &in) != nil || !in.valid("artifact_begin") {
			return a, ErrState
		}
		dev, ino, ok := strings.Cut(strings.TrimPrefix(evidence, artifactStageEvidence), ":")
		if !ok || dev == "" || ino == "" {
			return a, ErrState
		}
		chunk, attempts := in.plan()
		a = Artifact{ChunkBytes: chunk, maxAttempts: attempts, ID: id, Kind: in.Kind, Size: in.Size, SHA256: in.SHA256, State: "OPEN", identity: transferStageIdentity{dev, ino}}
	}

	rows, e := q.QueryContext(ctx, `SELECT o.id,o.action,o.safe_intent,o.state,COALESCE(e.safe_detail,'')
 FROM operations o LEFT JOIN operation_events e ON e.operation_id=o.id AND e.state='SUCCEEDED'
 WHERE o.layer=? AND o.resource_key=? AND o.action IN ('artifact_chunk','artifact_commit','artifact_abort','artifact_delete')
 AND o.state IN ('SUCCEEDED','UNKNOWN','DISPATCHING','VERIFYING','RUNNING','ADMITTED','FAILED','CANCELLED') ORDER BY o.rowid`, project, artifactClaim(id))
	if e != nil {
		return Artifact{}, e
	}
	defer rows.Close()
	for rows.Next() {
		var op, action, state, detail string
		if e = rows.Scan(&op, &action, &raw, &state, &detail); e != nil {
			return Artifact{}, e
		}
		var child ArtifactIntent
		if json.Unmarshal(raw, &child) != nil || !child.valid(action) || child.ArtifactID != id {
			return Artifact{}, ErrState
		}
		if action == "artifact_chunk" {
			a.attempts++
			if a.maxAttempts <= 0 || a.attempts > a.maxAttempts || child.Size > a.ChunkBytes {
				return Artifact{}, ErrState
			}
		}
		if state == "FAILED" || state == "CANCELLED" {
			continue
		}
		if state != "SUCCEEDED" {
			if action == "artifact_chunk" {
				if a.PendingRange != nil || child.Offset != a.VerifiedBytes {
					return Artifact{}, ErrState
				}
				a.PendingRange = &TransferRange{OperationID: op, Offset: child.Offset, Length: child.Size}
			} else {
				a.Final = &TransferFinal{Kind: strings.TrimPrefix(action, "artifact_"), OperationID: op}
			}
			if state == "UNKNOWN" {
				a.State = "UNKNOWN"
			}
			continue
		}
		switch action {
		case "artifact_chunk":
			if a.State != "OPEN" || detail != artifactRangeEvidence || child.Offset != a.VerifiedBytes || child.Size > a.Size-a.VerifiedBytes || a.ranges >= ArtifactMaxRanges {
				return Artifact{}, ErrState
			}
			a.VerifiedBytes += child.Size
			a.ranges++
			a.VerifiedRanges++
		case "artifact_commit":
			if a.State != "OPEN" || detail != artifactSealEvidence || a.VerifiedBytes != a.Size {
				return Artifact{}, ErrState
			}
			a.State = "SEALED"
			a.Final = &TransferFinal{Kind: "commit", OperationID: op}
		case "artifact_abort", "artifact_delete":
			if detail != artifactRemoveEvidence || (action == "artifact_abort" && a.State != "OPEN") || (action == "artifact_delete" && a.State != "SEALED") {
				return Artifact{}, ErrState
			}
			a.State = "REMOVED"
		}
	}
	if e = rows.Err(); e != nil {
		return Artifact{}, e
	}
	if a.State == "REMOVED" {
		return Artifact{}, ErrNotFound
	}
	a.AttemptsRemaining = a.maxAttempts - a.attempts
	switch {
	case a.State == "UNKNOWN":
		a.BlockedReason = "EFFECT_UNVERIFIED"
	case a.PendingRange != nil:
		a.BlockedReason = "RANGE_PENDING"
	case a.State == "SEALED":
		a.BlockedReason = "SEALED"
	case a.Final != nil:
		a.BlockedReason = "FINAL_OPERATION_PENDING"
	case a.VerifiedBytes == a.Size:
		a.BlockedReason = "AWAITING_COMMIT"
	case a.AttemptsRemaining <= 0:
		a.BlockedReason = "RANGE_ATTEMPTS_EXHAUSTED"
	default:
		a.NextRange = &TransferRange{Offset: a.VerifiedBytes, Length: min(a.ChunkBytes, a.Size-a.VerifiedBytes)}
	}
	return a, nil
}
func validateArtifactAdmissionTx(ctx context.Context, tx *sql.Tx, a Admission) error {
	if !IsArtifactAction(a.Action) || a.Action == "image_export" {
		return nil
	}
	var in ArtifactIntent
	if json.Unmarshal(a.SafeIntent, &in) != nil || !in.valid(a.Action) {
		return ErrInvalid
	}
	if a.Action == "artifact_from_file" {
		if a.BoxUUID != in.SourceBoxID || a.Incarnation == "" || !strings.HasPrefix(a.ResourceKey, "box:") || len(a.ResourceKeys) != 0 {
			return ErrInvalid
		}
		if e := verifyTransferOwnedTx(ctx, tx, OwnedBox{UUID: a.BoxUUID, Incarnation: a.Incarnation, Name: strings.TrimPrefix(a.ResourceKey, "box:"), Project: a.Layer, State: "OWNED"}); e != nil {
			return e
		}
		return reserveArtifactBytes(ctx, tx, a.Layer, TransferMaxBytes)
	}
	if a.BoxUUID != "" || a.Incarnation != "" || len(a.ResourceKeys) != 0 {
		return ErrInvalid
	}
	if a.Action == "artifact_begin" {
		if a.ResourceKey != "" {
			return ErrInvalid
		}
		return reserveArtifactBytes(ctx, tx, a.Layer, in.Size)
	}
	if a.ResourceKey != artifactClaim(in.ArtifactID) {
		return ErrInvalid
	}
	obj, e := readArtifact(ctx, tx, a.Layer, in.ArtifactID)
	if e != nil {
		return e
	}
	switch a.Action {
	case "artifact_chunk":
		if obj.State != "OPEN" || obj.attempts >= obj.maxAttempts || in.Size > obj.ChunkBytes || in.Offset != obj.VerifiedBytes || in.Size > obj.Size-obj.VerifiedBytes {
			return ErrInvalid
		}
		if obj.Size-obj.VerifiedBytes-in.Size > (obj.maxAttempts-obj.attempts-1)*obj.ChunkBytes {
			return ErrInvalid
		}
	case "artifact_commit":
		if obj.State != "OPEN" || obj.VerifiedBytes != obj.Size {
			return ErrState
		}
	case "artifact_abort":
		if obj.State != "OPEN" {
			return ErrState
		}
	case "artifact_delete":
		if obj.State != "SEALED" {
			return ErrState
		}
	}
	return nil
}
func (s *Store) AdmitArtifact(ctx context.Context, a Admission, action string, in ArtifactIntent) (Receipt, error) {
	if !in.valid(action) {
		return Receipt{}, ErrInvalid
	}
	raw, e := json.Marshal(in)
	if e != nil {
		return Receipt{}, e
	}
	a.Action, a.SafeIntent = action, raw
	if action != "artifact_begin" {
		a.ResourceKey = artifactClaim(in.ArtifactID)
	}
	return s.AdmitScoped(ctx, a)
}
func (s *Store) Artifact(ctx context.Context, project, id string) (Artifact, error) {
	return readArtifact(ctx, s.db, project, id)
}
func (s *Store) ListArtifacts(ctx context.Context, project, after string, limit int) ([]Artifact, string, error) {
	if project == "" || (after != "" && !validHexID(after)) || limit < 0 || limit > 50 {
		return nil, "", ErrInvalid
	}
	if limit == 0 {
		limit = 20
	}
	rows, e := s.db.QueryContext(ctx, `SELECT o.id FROM operations o WHERE o.layer=? AND o.action IN ('artifact_begin','backup_export','artifact_from_file','image_export')
 AND o.state='SUCCEEDED' AND o.id>? AND NOT EXISTS(SELECT 1 FROM operations d WHERE d.layer=o.layer AND d.resource_key='artifact:'||o.id
 AND d.action IN ('artifact_abort','artifact_delete') AND d.state='SUCCEEDED') ORDER BY o.id LIMIT ?`, project, after, limit+1)
	if e != nil {
		return nil, "", e
	}
	var ids []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, "", e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, "", e
	}
	next := ""
	if len(ids) > limit {
		next = ids[limit-1]
		ids = ids[:limit]
	}
	out := make([]Artifact, 0, len(ids))
	for _, id := range ids {
		a, e := s.Artifact(ctx, project, id)
		if e != nil {
			return nil, "", e
		}
		out = append(out, a)
	}
	return out, next, nil
}
