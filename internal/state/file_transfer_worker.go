package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

type TransferCopyEffect func(context.Context, OwnedBox, TransferRef, OwnedBox, TransferRef) (int64, string, error)
type TransferPublishEffect func(context.Context, OwnedBox, TransferRef, io.Reader, int64, string) error

func (s *Store) transferOriginalForWorker(ctx context.Context, id string) (transferOriginal, error) {
	var i transferOriginal
	var raw []byte
	e := s.db.QueryRowContext(ctx, "SELECT safe_intent FROM operations WHERE id=? AND action='box_file_transfer' AND state IN ('ADMITTED','DISPATCHING')", id).Scan(&raw)
	if e != nil {
		return i, e
	}
	if json.Unmarshal(raw, &i) != nil || !i.Request.valid() {
		return i, ErrState
	}
	return i, nil
}

// CheckFileTransferDispatch is a read-only fence immediately before the
// first native mutation. Claim protects the original; this rechecks the
// exact credential after potentially slow stage verification/native setup.
// Once dispatched, later revocation cannot undo the effect.
func (s *Store) CheckFileTransferDispatch(ctx context.Context, id string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var actor, token, layer, box, inc string
	var raw []byte
	e = tx.QueryRowContext(ctx, "SELECT actor_id,token_id,layer,box_uuid,incarnation,safe_intent FROM operations WHERE id=? AND action='box_file_transfer' AND state='DISPATCHING' AND native_operation_id=''", id).Scan(&actor, &token, &layer, &box, &inc, &raw)
	if e != nil {
		return e
	}
	var i transferOriginal
	if json.Unmarshal(raw, &i) != nil || !i.Request.valid() ||
		(i.Request.Mode != "copy" && i.Request.Mode != "commit" && i.Request.Mode != "from_artifact") ||
		i.Destination.Project != layer || i.Destination.UUID != box || i.Destination.Incarnation != inc {
		return ErrState
	}
	active, e := activeCredentialForActor(ctx, tx, actor, token)
	if e != nil {
		return e
	}
	if !active {
		return ErrRevoked
	}
	if e = verifyTransferOwnedTx(ctx, tx, i.Destination); e != nil {
		return e
	}
	if i.Request.Mode == "copy" {
		if e = verifyTransferOwnedTx(ctx, tx, i.Source); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func transferDispatchDenied(e error) error {
	if errors.Is(e, ErrRevoked) {
		return PreDispatchError{Class: "AUTH_REVOKED_BEFORE_DISPATCH"}
	}
	return PreDispatchError{Class: "FILE_TRANSFER_DISPATCH_FENCE_DENIED"}
}

// The transient closure contains at most one bounded chunk. It cannot
// reconstitute an old request after a restart; Recover settles originals.
func (w Worker) SubmitFileTransfer(id string, data []byte, copyEffect TransferCopyEffect, publishEffect TransferPublishEffect) error {
	if w.Store == nil {
		return ErrInvalid
	}
	s := w.Store
	i, e := s.transferOriginalForWorker(context.Background(), id)
	if e != nil {
		return e
	}
	r := i.Request
	if r.Mode == "chunk" && (int64(len(data)) != r.Size || hashTransferBytes(data) != r.SHA256) {
		return ErrInvalid
	}
	if r.Mode != "chunk" && len(data) != 0 {
		return ErrInvalid
	}
	if r.Mode == "copy" && copyEffect == nil || (r.Mode == "commit" || r.Mode == "from_artifact") && publishEffect == nil {
		return ErrInvalid
	}
	data = append([]byte(nil), data...)
	go func() {
		budget := w.Budget
		if budget <= 0 {
			budget = 2 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), budget)
		defer cancel()
		if s.Claim(ctx, id) != nil {
			return
		}
		fail := func(e error) {
			var denied PreDispatchError
			if errors.As(e, &denied) && denied.Class != "" {
				_ = s.FailPreDispatch(context.Background(), id, denied.Class)
			} else {
				class := "FILE_TRANSFER_EFFECT_UNVERIFIED"
				if errors.Is(e, context.DeadlineExceeded) || errors.Is(e, context.Canceled) || ctx.Err() != nil {
					class = "FILE_TRANSFER_INTERRUPTED_EFFECT_UNVERIFIED"
				}
				_ = s.Unknown(context.Background(), id, "DISPATCHING", class)
			}
		}
		t := transferRecord{}
		identity := transferStageIdentity{}
		detail := "VERIFIED_FILE_TRANSFER_" + r.Mode
		if r.Mode != "copy" && r.Mode != "from_artifact" {
			target := r.TransferID
			if r.Mode == "begin" {
				target = id
			}
			var e error
			t, e = readTransfer(ctx, s.db, i.Destination.Project, target)
			if e != nil {
				fail(e)
				return
			}
			if t.Original.Destination != i.Destination {
				fail(ErrState)
				return
			}
		}
		var e error
		switch r.Mode {
		case "copy":
			var size int64
			var hash string
			if e = s.CheckFileTransferDispatch(ctx, id); e != nil {
				e = transferDispatchDenied(e)
				break
			}
			size, hash, e = copyEffect(ctx, i.Source, r.Source, i.Destination, r.Destination)
			if e == nil {
				if size < 0 || size > TransferMaxBytes || !validTransferHex(hash, 64) {
					e = ErrState
				} else {
					detail = fmt.Sprintf("VERIFIED_SFTP_COPY:%d:%s", size, hash)
				}
			}
		case "from_artifact":
			var f *os.File
			var obj Artifact
			f, obj, e = s.openArtifactForFileTransfer(ctx, i.Destination.Project, r.ArtifactID, id)
			if e != nil {
				e = transferDispatchDenied(e)
				break
			}
			if e = s.CheckFileTransferDispatch(ctx, id); e != nil {
				e = transferDispatchDenied(e)
			} else {
				e = publishEffect(ctx, i.Destination, r.Destination, f, obj.Size, obj.SHA256)
				if e == nil {
					detail = fmt.Sprintf("VERIFIED_SFTP_ARTIFACT:%d:%s", obj.Size, obj.SHA256)
				}
			}
			_ = f.Close()
		case "begin":
			if t.State != "RESERVED" || t.BeginState != "DISPATCHING" {
				e = ErrState
				break
			}
			identity, e = s.createTransferStage(t.StageID)
		case "chunk":
			if t.State != "OPEN" || t.BeginState != "SUCCEEDED" {
				e = ErrState
				break
			}
			e = s.writeTransferRange(ctx, t.StageID, t.Identity, r.Offset, data, r.SHA256)
		case "commit":
			if t.State != "FINALIZING" || t.FinalID != id || t.FinalKind != "commit" {
				e = ErrState
				break
			}
			var f *os.File
			f, e = s.verifyTransferStage(ctx, t.StageID, t.Identity, t.Total, t.Hash)
			if e == nil {
				if e = s.CheckFileTransferDispatch(ctx, id); e != nil {
					e = transferDispatchDenied(e)
				} else {
					e = publishEffect(ctx, i.Destination, t.Original.Request.Destination, f, t.Total, t.Hash)
				}
				_ = f.Close()
			}
		case "abort":
			if t.State != "FINALIZING" || t.FinalID != id || t.FinalKind != "abort" {
				e = ErrState
				break
			}
			var root *os.Root
			root, e = s.openTransferDirectory(false)
			if e == nil {
				var f *os.File
				f, e = openTransferStage(root, t.StageID, t.Identity, os.O_RDONLY)
				if e == nil {
					e = f.Close()
				}
				_ = root.Close()
			}
		}
		if e != nil {
			fail(e)
			return
		}
		if e = s.finishTransfer(context.Background(), id, i, t, identity, detail); e != nil {
			fail(e)
			return
		}
		// Stage release is separately durable, never implied by final success.
		if r.Mode == "commit" || r.Mode == "abort" {
			_ = s.releaseTerminalTransferStage(context.Background(), t.ID, i.Destination.Project)
		}
	}()
	return nil
}
