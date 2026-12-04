package state

import (
	"context"
	"encoding/json"
	"os"
	"time"
)

// RecoverArtifactRanges only observes existing private stages during exclusive
// startup recovery. An incomplete or mismatched prefix remains UNKNOWN.
func (s *Store) RecoverArtifactRanges(ctx context.Context) error {
	s.artifactMu.Lock()
	defer s.artifactMu.Unlock()
	rows, e := s.db.QueryContext(ctx, `SELECT layer,id,safe_intent FROM operations WHERE action='artifact_chunk' AND state='UNKNOWN' LIMIT ?`, ArtifactMaxObjects)
	if e != nil {
		return e
	}
	type item struct {
		layer, id string
		in        ArtifactIntent
	}
	var all []item
	for rows.Next() {
		var x item
		var raw []byte
		if e = rows.Scan(&x.layer, &x.id, &raw); e != nil {
			rows.Close()
			return e
		}
		if json.Unmarshal(raw, &x.in) != nil || !x.in.valid("artifact_chunk") {
			rows.Close()
			return ErrState
		}
		all = append(all, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, x := range all {
		if ctx.Err() != nil {
			return nil
		}
		if e = s.recoverArtifactRange(ctx, x.layer, x.id, x.in); e != nil {
			return e
		}
	}
	return nil
}

func (s *Store) recoverArtifactRange(ctx context.Context, layer, id string, in ArtifactIntent) error {
	a, e := s.Artifact(ctx, layer, in.ArtifactID)
	if e != nil {
		return e
	}
	if a.State != "UNKNOWN" || a.Final != nil || a.PendingRange == nil || a.PendingRange.OperationID != id || a.VerifiedBytes != in.Offset {
		return nil
	}
	root, e := s.openArtifactDirectory(false)
	if e != nil {
		return nil
	}
	defer root.Close()
	f, e := openTransferStage(root, a.ID, a.identity, os.O_RDWR)
	if e != nil {
		return nil
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil
	}
	if st.Size() != in.Offset && st.Size() != in.Offset+in.Size {
		return nil
	}
	rows, e := s.db.QueryContext(ctx, `SELECT safe_intent FROM operations WHERE layer=? AND resource_key=? AND action='artifact_chunk' AND state='SUCCEEDED' ORDER BY rowid`, layer, artifactClaim(a.ID))
	if e != nil {
		return e
	}
	var prefix int64
	for rows.Next() {
		var raw []byte
		var r ArtifactIntent
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return e
		}
		if json.Unmarshal(raw, &r) != nil || !r.valid("artifact_chunk") || r.ArtifactID != a.ID || r.Offset != prefix || r.Size > in.Offset-prefix || !verifyArtifactRange(ctx, f, r) {
			rows.Close()
			return nil
		}
		prefix += r.Size
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if prefix != in.Offset {
		return nil
	}
	next, detail, class := "FAILED", "ARTIFACT_RANGE_RESTART_NO_EFFECT_VERIFIED", "ARTIFACT_RANGE_RESTART_NO_EFFECT_VERIFIED"
	if st.Size() == in.Offset+in.Size {
		if !verifyArtifactRange(ctx, f, in) {
			return nil
		}
		next, detail, class = "SUCCEEDED", artifactRangeEvidence, ""
	}
	if ctx.Err() != nil || f.Sync() != nil {
		return nil
	}
	after, e := f.Stat()
	if e != nil || after.Size() != st.Size() {
		return nil
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	now, e := readArtifact(ctx, tx, layer, a.ID)
	if e != nil || now.State != "UNKNOWN" || now.identity != a.identity || now.VerifiedBytes != prefix || now.PendingRange == nil || *now.PendingRange != *a.PendingRange {
		return ErrState
	}
	var raw []byte
	if e = tx.QueryRowContext(ctx, `SELECT safe_intent FROM operations WHERE id=? AND layer=? AND action='artifact_chunk' AND state='UNKNOWN' AND native_operation_id=''`, id, layer).Scan(&raw); e != nil {
		return e
	}
	var current ArtifactIntent
	if json.Unmarshal(raw, &current) != nil || current != in {
		return ErrState
	}
	t := time.Now().UnixNano()
	if e = oneTransferRow(tx.ExecContext(ctx, `UPDATE operations SET state=?,error_class=?,updated_at=? WHERE id=? AND state='UNKNOWN'`, next, class, t, id)); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,?,?)`, id, t, next, detail); e != nil {
		return e
	}
	return tx.Commit()
}
func verifyArtifactRange(ctx context.Context, f *os.File, r ArtifactIntent) bool {
	if ctx.Err() != nil || r.Size <= 0 || r.Size > ArtifactChunkBytes {
		return false
	}
	b := make([]byte, r.Size)
	n, e := f.ReadAt(b, r.Offset)
	return e == nil && int64(n) == r.Size && hashTransferBytes(b) == r.SHA256
}
