package state

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func TestTransferPlanBounds(t *testing.T) {
	for _, tc := range []struct {
		size, chunk, attempts int64
		ok                    bool
	}{
		{0, TransferChunkBytes, 1, true},
		{1, TransferChunkBytes, 1, true},
		{TransferChunkBytes + 1, TransferChunkBytes, 1, false},
		{TransferChunkBytes + 1, TransferChunkBytes, 2, true},
		{TransferMaxBytes, TransferChunkBytes, TransferMaxAttempts, true},
		{TransferMaxBytes, 32 << 10, TransferMaxAttempts, true},
		{TransferMaxBytes, (32 << 10) - 1, TransferMaxAttempts, false},
		{TransferMaxBytes + 1, TransferChunkBytes, TransferMaxAttempts, false},
		{1, 0, TransferMaxAttempts, false},
		{1, TransferChunkBytes + 1, TransferMaxAttempts, false},
		{1, 1, TransferMaxAttempts + 1, false},
		{-1, 1, 1, false},
	} {
		if got := validTransferPlan(tc.size, tc.chunk, tc.attempts); got != tc.ok {
			t.Fatalf("%+v: got %v", tc, got)
		}
	}
}

func TestTransferBlockedReasons(t *testing.T) {
	ctx := context.Background()
	s, tok, b := s3OwnedFileFixture(t)
	data := []byte("reason")
	check := func(begin Receipt, reason string, next bool) *TransferProgress {
		t.Helper()
		p, e := s.ReadTransferProgress(ctx, b.Project, begin)
		if e != nil || p == nil || p.BlockedReason != reason || (p.NextRange != nil) != next {
			t.Fatalf("want %s next=%v got %+v %v", reason, next, p, e)
		}
		return p
	}
	begin := admitTransferTest(t, s, b, tok, "reason-begin", TransferRequest{Mode: "begin", Destination: TransferRef{b.UUID, "/tmp/p5-reason"}, Size: int64(len(data)), SHA256: hashTransferBytes(data)})
	check(begin, "STAGE_NOT_READY", false)
	w := Worker{Store: s}
	if e := w.SubmitFileTransfer(begin.ID, nil, nil, nil); e != nil {
		t.Fatal(e)
	}
	begin = waitTransferTest(t, s, begin.ID, "SUCCEEDED")
	check(begin, "", true)
	mismatch := begin
	mismatch.UpdatedAt++
	check(mismatch, "SNAPSHOT_MISMATCH", false)
	req := TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: int64(len(data)), SHA256: hashTransferBytes(data)}
	chunk := admitTransferTest(t, s, b, tok, "reason-chunk", req)
	if p := check(begin, "RANGE_PENDING", false); p.PendingRange.OperationID != chunk.ID {
		t.Fatal(p)
	}
	if e := w.SubmitFileTransfer(chunk.ID, data, nil, nil); e != nil {
		t.Fatal(e)
	}
	waitTransferTest(t, s, chunk.ID, "SUCCEEDED")
	check(begin, "AWAITING_COMMIT", false)
	final := admitTransferTest(t, s, b, tok, "reason-final", TransferRequest{Mode: "commit", TransferID: begin.ID})
	check(begin, "FINAL_OPERATION_PENDING", false)
	if e := s.CancelQueued(ctx, b.Project, final.ID); e != nil {
		t.Fatal(e)
	}
	check(begin, "AWAITING_COMMIT", false)
	if _, e := s.db.ExecContext(ctx, "UPDATE file_transfers SET expires_at=? WHERE begin_operation_id=?", time.Now().Add(-time.Second).UnixNano(), begin.ID); e != nil {
		t.Fatal(e)
	}
	check(begin, "TRANSFER_EXPIRED", false)
	if e := s.CollectFileTransfers(ctx, time.Now()); e != nil {
		t.Fatal(e)
	}
	check(begin, "STAGE_RELEASED", false)
}

func TestTransferRecoveryRechecksPriorPrefix(t *testing.T) {
	for _, kind := range []string{"intact", "corrupt", "no_effect"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, tok, b := s3OwnedFileFixture(t)
			data := bytes.Repeat([]byte("r"), int(TransferDefaultChunkBytes+7))
			begin := beginTransferTest(t, s, b, tok, "p5-prefix-begin", int64(len(data)), hashTransferBytes(data))
			w := Worker{Store: s}
			first := data[:TransferDefaultChunkBytes]
			rec := admitTransferTest(t, s, b, tok, "p5-prefix-first", TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: int64(len(first)), SHA256: hashTransferBytes(first)})
			if e := w.SubmitFileTransfer(rec.ID, first, nil, nil); e != nil {
				t.Fatal(e)
			}
			waitTransferTest(t, s, rec.ID, "SUCCEEDED")
			tail := data[TransferDefaultChunkBytes:]
			req := TransferRequest{Mode: "chunk", TransferID: begin.ID, Offset: TransferDefaultChunkBytes, Size: int64(len(tail)), SHA256: hashTransferBytes(tail)}
			pending := admitTransferTest(t, s, b, tok, "p5-prefix-pending", req)
			if e := s.Claim(ctx, pending.ID); e != nil {
				t.Fatal(e)
			}
			tr, e := readTransfer(ctx, s.db, b.Project, begin.ID)
			if e != nil {
				t.Fatal(e)
			}
			if kind != "no_effect" {
				if e = s.writeTransferRange(ctx, tr.StageID, tr.Identity, req.Offset, tail, req.SHA256); e != nil {
					t.Fatal(e)
				}
			}
			if kind == "corrupt" {
				root, e := s.openTransferDirectory(false)
				if e != nil {
					t.Fatal(e)
				}
				f, e := openTransferStage(root, tr.StageID, tr.Identity, os.O_RDWR)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = f.WriteAt([]byte("X"), 0); e != nil {
					t.Fatal(e)
				}
				if e = f.Sync(); e != nil {
					t.Fatal(e)
				}
				f.Close()
				root.Close()
			}
			if _, e = s.Recover(ctx); e != nil {
				t.Fatal(e)
			}
			if e = s.RecoverFileTransfers(ctx); e != nil {
				t.Fatal(e)
			}
			p, e := s.ReadTransferProgress(ctx, b.Project, begin)
			if e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "intact":
				waitTransferTest(t, s, pending.ID, "SUCCEEDED")
				if p.State != "OPEN" || p.VerifiedPrefixBytes != int64(len(data)) || p.BlockedReason != "AWAITING_COMMIT" {
					t.Fatal(p)
				}
			case "no_effect":
				waitTransferTest(t, s, pending.ID, "FAILED")
				if p.State != "OPEN" || p.VerifiedPrefixBytes != TransferDefaultChunkBytes || p.NextRange == nil || p.NextRange.Offset != TransferDefaultChunkBytes {
					t.Fatal(p)
				}
			case "corrupt":
				waitTransferTest(t, s, pending.ID, "UNKNOWN")
				if p.State != "UNKNOWN" || p.BlockedReason != "EFFECT_UNVERIFIED" || p.StageReleased || p.NextRange != nil || p.PendingRange == nil {
					t.Fatal(p)
				}
			}
		})
	}
}

func TestTransferDispatchRevocationFence(t *testing.T) {
	for _, kind := range []string{"revoke", "expire", "after_dispatch"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, tok, b := s3OwnedFileFixture(t)
			begin := beginTransferTest(t, s, b, tok, "p5-auth-begin", 0, hashTransferBytes(nil))
			rec := admitTransferTest(t, s, b, tok, "p5-auth-commit", TransferRequest{Mode: "commit", TransferID: begin.ID})
			if kind == "after_dispatch" {
				e := (Worker{Store: s}).SubmitFileTransfer(rec.ID, nil, nil, func(_ context.Context, _ OwnedBox, _ TransferRef, _ io.Reader, _ int64, _ string) error {
					return s.RevokeToken(ctx, tok.ID)
				})
				if e != nil {
					t.Fatal(e)
				}
				waitTransferTest(t, s, rec.ID, "SUCCEEDED")
				return
			}
			if e := s.Claim(ctx, rec.ID); e != nil {
				t.Fatal(e)
			}
			if e := s.CheckFileTransferDispatch(ctx, rec.ID); e != nil {
				t.Fatal(e)
			}
			if kind == "revoke" {
				if e := s.RevokeToken(ctx, tok.ID); e != nil {
					t.Fatal(e)
				}
			} else {
				if _, e := s.db.ExecContext(ctx, "UPDATE credentials SET expires_at=? WHERE id=?", time.Now().Add(-time.Second).Unix(), tok.ID); e != nil {
					t.Fatal(e)
				}
			}
			if e := s.CheckFileTransferDispatch(ctx, rec.ID); !errors.Is(e, ErrRevoked) {
				t.Fatal(e)
			}
			if e := s.FailPreDispatch(ctx, rec.ID, "AUTH_REVOKED_BEFORE_DISPATCH"); e != nil {
				t.Fatal(e)
			}
			waitTransferTest(t, s, rec.ID, "FAILED")
			p, e := s.ReadTransferProgress(ctx, b.Project, begin)
			if e != nil || p.State != "OPEN" || p.StageReleased || p.Final != nil {
				t.Fatal(p, e)
			}
		})
	}
}

func TestTransferPinnedRangeAndBlockedAttempts(t *testing.T) {
	ctx := context.Background()
	s, tok, b := s3OwnedFileFixture(t)
	data := []byte("seven!!")
	begin := admitTransferTest(t, s, b, tok, "p5-small-begin", TransferRequest{Mode: "begin", Destination: TransferRef{b.UUID, "/tmp/p5-small"}, Size: int64(len(data)), SHA256: hashTransferBytes(data), ChunkBytes: 4, MaxRangeAttempts: 2})
	if e := (Worker{Store: s}).SubmitFileTransfer(begin.ID, nil, nil, nil); e != nil {
		t.Fatal(e)
	}
	begin = waitTransferTest(t, s, begin.ID, "SUCCEEDED")
	p, e := s.ReadTransferProgress(ctx, b.Project, begin)
	if e != nil || p.NextRange == nil || p.NextRange.Length != 4 || p.ChunkBytes != 4 {
		t.Fatal(p, e)
	}
	first := data[:4]
	req := TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: 4, SHA256: hashTransferBytes(first)}
	r := admitTransferTest(t, s, b, tok, "p5-small-first", req)
	if e = s.CancelQueued(ctx, b.Project, r.ID); e != nil {
		t.Fatal(e)
	}
	r = admitTransferTest(t, s, b, tok, "p5-small-again", req)
	if e = s.CancelQueued(ctx, b.Project, r.ID); e != nil {
		t.Fatal(e)
	}
	p, e = s.ReadTransferProgress(ctx, b.Project, begin)
	if e != nil || p.BlockedReason != "RANGE_ATTEMPTS_EXHAUSTED" || p.NextRange != nil || p.VerifiedPrefixBytes != 0 {
		t.Fatal(p, e)
	}
	if _, e = s.AdmitFileTransfer(ctx, transferTestAdmission(b, tok, "p5-small-refuse"), req, OwnedBox{}, b); e == nil {
		t.Fatal("attempt budget ignored")
	}
	// Stale ownership must not supply an actionable range even for an OPEN stage.
	if _, e = s.db.ExecContext(ctx, "UPDATE owned_boxes SET state='DELETED' WHERE uuid=?", b.UUID); e != nil {
		t.Fatal(e)
	}
	p, e = s.ReadTransferProgress(ctx, b.Project, begin)
	if e != nil || p.BlockedReason != "DESTINATION_NOT_OWNED" || p.NextRange != nil {
		t.Fatal(p, e)
	}
}

func TestTransferCopyDispatchFence(t *testing.T) {
	ctx := context.Background()
	s, tok, b := s3OwnedFileFixture(t)
	r := TransferRequest{Mode: "copy", Source: TransferRef{b.UUID, "/tmp/src"}, Destination: TransferRef{b.UUID, "/tmp/dst"}}
	rec, e := s.AdmitFileTransfer(ctx, transferTestAdmission(b, tok, "p5-copy-guard"), r, b, b)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, rec.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.CheckFileTransferDispatch(ctx, rec.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.RevokeToken(ctx, tok.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.CheckFileTransferDispatch(ctx, rec.ID); !errors.Is(e, ErrRevoked) {
		t.Fatal(e)
	}
	if e = s.FailPreDispatch(ctx, rec.ID, "AUTH_REVOKED_BEFORE_DISPATCH"); e != nil {
		t.Fatal(e)
	}
	waitTransferTest(t, s, rec.ID, "FAILED")
}
