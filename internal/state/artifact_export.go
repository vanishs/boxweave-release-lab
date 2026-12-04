package state

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"os"
	"time"
)

// Export has no native Operation ID. Reserve the maximum before reading
// the native stream; only a fully synced and read-back digest seals it.
const artifactExportEvidence = "ARTIFACT_EXPORT:"

type ImageExportProvenance struct {
	Format            string `json:"format,omitempty"`
	SourceFingerprint string `json:"source_fingerprint,omitempty"`
}

func (p ImageExportProvenance) valid(digest string) bool {
	return validImageFingerprint(p.SourceFingerprint) && ((p.Format == "incus_unified_gzip" && p.SourceFingerprint == digest) || p.Format == "incus_split_squashfs_v1")
}

type artifactExportRecord struct {
	ImageExportProvenance
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Device string `json:"device"`
	Inode  string `json:"inode"`
}

func reserveArtifactBytes(ctx context.Context, tx *sql.Tx, project string, requested int64) error {
	var count int
	var size int64
	e := tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(CASE WHEN b.action='artifact_begin' THEN CAST(json_extract(b.safe_intent,'$.size') AS INTEGER)
 WHEN b.state='SUCCEEDED' THEN COALESCE((SELECT CAST(json_extract(substr(e.safe_detail,17),'$.size') AS INTEGER) FROM operation_events e
 WHERE e.operation_id=b.id AND e.state='SUCCEEDED' AND substr(e.safe_detail,1,16)='ARTIFACT_EXPORT:'),?)
 ELSE CASE WHEN b.action='artifact_from_file' THEN ? ELSE ? END END),0)
 FROM operations b WHERE b.layer=? AND b.action IN ('artifact_begin','backup_export','artifact_from_file','image_export')
 AND b.state NOT IN ('FAILED','CANCELLED') AND NOT EXISTS(
 SELECT 1 FROM operations d JOIN operation_events e ON e.operation_id=d.id
 WHERE d.layer=b.layer AND d.resource_key='artifact:'||b.id AND d.action IN ('artifact_abort','artifact_delete')
 AND d.state='SUCCEEDED' AND e.state='SUCCEEDED' AND e.safe_detail='ARTIFACT_REMOVED')`, ArtifactMaxBytes, TransferMaxBytes, ArtifactMaxBytes, project).Scan(&count, &size)
	if e != nil {
		return e
	}
	if count >= ArtifactMaxObjects || size < 0 || size > ArtifactMaxReservedBytes || requested <= 0 || requested > ArtifactMaxReservedBytes-size {
		return ErrResourceLocked
	}
	return nil
}

type boundedArchiveWriter struct {
	ctx   context.Context
	f     *os.File
	n     int64
	limit int64
	h     hash.Hash
}

func (w *boundedArchiveWriter) Write(b []byte) (int, error) {
	if e := w.ctx.Err(); e != nil {
		return 0, e
	}
	limit := w.limit
	if limit == 0 {
		limit = ArtifactMaxBytes
	}
	if int64(len(b)) > limit-w.n {
		return 0, ErrInvalid
	}
	n, e := w.f.Write(b)
	w.n += int64(n)
	if w.h != nil {
		_, _ = w.h.Write(b[:n])
	}
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	return n, e
}

// The Incus SDK export is sequential. Allow only no-op position queries.
func (w *boundedArchiveWriter) Seek(offset int64, whence int) (int64, error) {
	if (whence == io.SeekCurrent && offset == 0) || (whence == io.SeekStart && offset == w.n) || (whence == io.SeekEnd && offset == 0) {
		return w.n, nil
	}
	return 0, ErrInvalid
}

type BackupExportEffect func(context.Context, io.WriteSeeker) (int64, error)

// Image export seals only after validation of the actual portable archive.
func (w Worker) SubmitImageExport(id string, effect BackupExportEffect, validate func(context.Context, io.ReadSeeker) (ImageExportProvenance, error)) error {
	if validate == nil {
		return ErrInvalid
	}
	return w.submitArtifactExportValidated(id, "image_export", ArtifactMaxBytes, effect, validate)
}

func (w Worker) SubmitBackupExport(id string, effect BackupExportEffect) error {
	return w.submitArtifactExport(id, "backup_export", ArtifactMaxBytes, effect)
}

func (w Worker) SubmitFileArtifact(id string, effect BackupExportEffect) error {
	return w.submitArtifactExport(id, "artifact_from_file", TransferMaxBytes, effect)
}
func (w Worker) submitArtifactExport(id, action string, limit int64, effect BackupExportEffect) error {
	return w.submitArtifactExportValidated(id, action, limit, effect, nil)
}
func (w Worker) submitArtifactExportValidated(id, action string, limit int64, effect BackupExportEffect, validate func(context.Context, io.ReadSeeker) (ImageExportProvenance, error)) error {
	if w.Store == nil || effect == nil {
		return ErrInvalid
	}
	r, e := w.Store.Get(context.Background(), id)
	if e != nil {
		return e
	}
	if r.Action != action || r.State != "ADMITTED" {
		return ErrState
	}
	go w.executeArtifactExport(id, action, limit, effect, validate)
	return nil
}
func (w Worker) executeArtifactExport(id, action string, limit int64, effect BackupExportEffect, validate func(context.Context, io.ReadSeeker) (ImageExportProvenance, error)) {
	s := w.Store
	budget := w.Budget
	if budget <= 0 {
		budget = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	if s.Claim(ctx, id) != nil {
		return
	}
	defer s.lockArtifact(id)()
	e := func() (result error) {
		root, e := s.openArtifactDirectory(true)
		if e != nil {
			return e
		}
		defer root.Close()
		identity, e := createPrivateStage(root, id)
		if e != nil {
			return e
		}
		// A read-only image export has no native mutation. If validation
		// fails before settlement, remove only our exact private stage.
		// A failed or uncertain database commit is not a cleanup warrant.
		settling := false
		if action == "image_export" {
			defer func() {
				if result == nil || settling {
					return
				}
				cleanup, err := openTransferStage(root, id, identity, os.O_RDONLY)
				if err != nil {
					return
				}
				if err = cleanup.Close(); err != nil {
					return
				}
				if err = root.Remove(id); err != nil {
					return
				}
				if _, err = root.Lstat(id); !errors.Is(err, os.ErrNotExist) {
					return
				}
				if err = syncTransferDirectory(root); err != nil {
					return
				}
				if err = s.transition(context.Background(), id, "DISPATCHING", "FAILED", "", "IMAGE_EXPORT_STAGE_DISCARDED"); err == nil {
					result = nil
				}
			}()
		}
		f, e := openTransferStage(root, id, identity, os.O_RDWR)
		if e != nil {
			return e
		}
		defer f.Close()
		writer := &boundedArchiveWriter{ctx: ctx, f: f, limit: limit, h: sha256.New()}
		reported, e := effect(ctx, writer)
		if e != nil {
			return e
		}
		if reported < 0 || (reported == 0 && action != "artifact_from_file") || reported != writer.n || reported > limit {
			return ErrState
		}
		if e = f.Sync(); e != nil {
			return e
		}
		// The streaming writer already hashes every accepted byte. Reopen
		// the exact stage and independently verify its size and complete digest
		// once, rather than hashing the same staged bytes twice.
		digest := hex.EncodeToString(writer.h.Sum(nil))
		if e = f.Close(); e != nil {
			return e
		}
		verified, e := verifyPrivateStage(ctx, root, id, identity, reported, digest, limit)
		if e != nil {
			return e
		}
		defer verified.Close()
		var provenance ImageExportProvenance
		if validate != nil {
			provenance, e = validate(ctx, verified)
			if e != nil {
				return e
			}
			if !provenance.valid(digest) {
				return ErrState
			}
		}
		if e = verified.Close(); e != nil {
			return e
		}
		raw, e := json.Marshal(artifactExportRecord{ImageExportProvenance: provenance, Size: reported, SHA256: digest, Device: identity.Device, Inode: identity.Inode})
		if e != nil {
			return e
		}
		settling = true
		return s.finishArtifact(ctx, id, action, artifactExportEvidence+string(raw))
	}()
	if e != nil {
		_ = s.Unknown(context.Background(), id, "DISPATCHING", "ARTIFACT_EXPORT_EFFECT_UNVERIFIED")
	}
}
