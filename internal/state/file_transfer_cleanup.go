package state

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const transferCleanupIntent = "FILE_STAGE_CLEANUP_INTENT"
const transferCleanupDone = "FILE_STAGE_CLEANUP_VERIFIED"

// Terminal stage bytes are released only after exact inode proof, durable
// cleanup intent, unlink, directory sync, and independent absence proof.
// No cleanup of UNKNOWN, an unproven orphan, or an active transfer.
func (s *Store) releaseTerminalTransferStage(ctx context.Context, id, layer string) error {
	s.transferCleanupMu.Lock()
	defer s.transferCleanupMu.Unlock()
	t, e := readTransfer(ctx, s.db, layer, id)
	if e != nil {
		return e
	}
	if t.Released {
		return nil
	}
	if t.State != "COMMITTED" && t.State != "ABORTED" && t.State != "EXPIRED" {
		return ErrState
	}
	if t.BeginState != "SUCCEEDED" || t.Identity.Device == "" || t.Identity.Inode == "" {
		return ErrState
	}
	root, e := s.openTransferDirectory(false)
	if e != nil {
		return e
	}
	defer root.Close()
	var n int
	if e = s.db.QueryRowContext(ctx, "SELECT count(*) FROM operation_events WHERE operation_id=? AND safe_detail=?", id, transferCleanupIntent).Scan(&n); e != nil {
		return e
	}
	if n > 1 {
		return ErrState
	}
	f, e := openTransferStage(root, t.StageID, t.Identity, os.O_RDONLY)
	if e == nil {
		if e = f.Close(); e != nil {
			return e
		}
		if n == 0 {
			if _, e = s.db.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED',?)", id, time.Now().UnixNano(), transferCleanupIntent); e != nil {
				return e
			}
		}
		if e = root.Remove(t.StageID); e != nil {
			return e
		}
	} else if !errors.Is(e, os.ErrNotExist) || n != 1 {
		return ErrState
	}
	if _, e = root.Lstat(t.StageID); !errors.Is(e, os.ErrNotExist) {
		return ErrState
	}
	if e = syncTransferDirectory(root); e != nil {
		return e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET stage_released=1 WHERE begin_operation_id=? AND state=? AND stage_released=0 AND stage_id=?", id, t.State, t.StageID)); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED',?)", id, time.Now().UnixNano(), transferCleanupDone); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	return s.removeEmptyTransferDirectoryLocked(ctx)
}

func (s *Store) expireTransfer(ctx context.Context, id, layer string, now int64) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	t, e := readTransfer(ctx, tx, layer, id)
	if e != nil {
		return e
	}
	if t.State != "OPEN" || t.BeginState != "SUCCEEDED" || t.Released || t.Expires > now {
		return nil
	}
	p, e := transferPrefix(ctx, tx, t)
	if e != nil {
		return e
	}
	if p.Pending != nil {
		return nil
	}
	if e = oneTransferRow(tx.ExecContext(ctx, "UPDATE file_transfers SET state='EXPIRED' WHERE begin_operation_id=? AND state='OPEN' AND stage_released=0", id)); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED','FILE_STAGE_EXPIRED')", id, now); e != nil {
		return e
	}
	return tx.Commit()
}

// Bounded maintenance: preserve all history, and never turn UNKNOWN into
// an expiry merely because the wall clock advanced.
func (s *Store) CollectFileTransfers(ctx context.Context, now time.Time) error {
	rows, e := s.db.QueryContext(ctx, `SELECT t.begin_operation_id,o.layer,t.state FROM file_transfers t JOIN operations o ON o.id=t.begin_operation_id WHERE t.stage_released=0 AND (t.state IN ('COMMITTED','ABORTED','EXPIRED') OR (t.state='OPEN' AND t.expires_at<=?)) ORDER BY t.expires_at LIMIT ?`, now.UnixNano(), TransferMaxStages)
	if e != nil {
		return e
	}
	type item struct{ id, layer, state string }
	var list []item
	for rows.Next() {
		var x item
		if e = rows.Scan(&x.id, &x.layer, &x.state); e != nil {
			rows.Close()
			return e
		}
		list = append(list, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	var result error
	for _, x := range list {
		if x.state == "OPEN" {
			if e = s.expireTransfer(ctx, x.id, x.layer, now.UnixNano()); e != nil {
				result = errors.Join(result, e)
				continue
			}
			t, e := readTransfer(ctx, s.db, x.layer, x.id)
			if e != nil {
				result = errors.Join(result, e)
				continue
			}
			if t.State != "EXPIRED" {
				continue
			}
		}
		result = errors.Join(result, s.releaseTerminalTransferStage(ctx, x.id, x.layer))
	}
	s.transferCleanupMu.Lock()
	defer s.transferCleanupMu.Unlock()
	return errors.Join(result, s.removeEmptyTransferDirectoryLocked(ctx))
}

// Remove only the empty, verified controller-private directory after the
// reservation is durably released. Orphans are never erased.
func (s *Store) removeEmptyTransferDirectoryLocked(ctx context.Context) error {
	var count int
	if e := s.db.QueryRowContext(ctx, "SELECT count(*) FROM file_transfers WHERE stage_released=0").Scan(&count); e != nil {
		return e
	}
	if count != 0 {
		return nil
	}
	root, e := s.openTransferDirectory(false)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	f, e := root.Open(".")
	if e != nil {
		root.Close()
		return e
	}
	entries, e := f.ReadDir(1)
	f.Close()
	root.Close()
	if len(entries) != 0 {
		return ErrState
	}
	if e != nil && !errors.Is(e, io.EOF) {
		return e
	}
	if e = os.Remove(s.transferDirectory()); e != nil {
		return e
	}
	parent, e := os.Open(filepath.Dir(s.transferDirectory()))
	if e != nil {
		return e
	}
	defer parent.Close()
	return parent.Sync()
}
