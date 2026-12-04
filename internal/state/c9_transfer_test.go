package state

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

func TestC9LargeChunkRestart(t *testing.T) {
	for _, kind := range []string{"verified", "partial", "no_effect", "corrupt_prefix"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, tok, b := s3OwnedFileFixture(t)
			w := Worker{Store: s}
			data := bytes.Repeat([]byte{42}, int(2*TransferChunkBytes))
			begin := admitTransferTest(t, s, b, tok, "c9-large-begin", TransferRequest{Mode: "begin", Destination: TransferRef{b.UUID, "/tmp/c9"}, Size: int64(len(data)), SHA256: hashTransferBytes(data), ChunkBytes: TransferChunkBytes, MaxRangeAttempts: 4})
			if e := w.SubmitFileTransfer(begin.ID, nil, nil, nil); e != nil {
				t.Fatal(e)
			}
			begin = waitTransferTest(t, s, begin.ID, "SUCCEEDED")
			p, e := s.ReadTransferProgress(ctx, b.Project, begin)
			if e != nil || p.ChunkBytes != TransferChunkBytes || p.RemainingRanges != 2 || p.NextRange.Length != TransferChunkBytes {
				t.Fatal(p, e)
			}
			first := data[:TransferChunkBytes]
			tail := data[TransferChunkBytes:]
			req := TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: TransferChunkBytes, SHA256: hashTransferBytes(first)}
			r := admitTransferTest(t, s, b, tok, "c9-large-first", req)
			if e = w.SubmitFileTransfer(r.ID, first, nil, nil); e != nil {
				t.Fatal(e)
			}
			waitTransferTest(t, s, r.ID, "SUCCEEDED")
			req.Offset = TransferChunkBytes
			req.SHA256 = hashTransferBytes(tail)
			pending := admitTransferTest(t, s, b, tok, "c9-large-pending", req)
			if e = s.Claim(ctx, pending.ID); e != nil {
				t.Fatal(e)
			}
			tr, e := readTransfer(ctx, s.db, b.Project, begin.ID)
			if e != nil {
				t.Fatal(e)
			}
			if kind == "verified" || kind == "corrupt_prefix" {
				if e = s.writeTransferRange(ctx, tr.StageID, tr.Identity, req.Offset, tail, req.SHA256); e != nil {
					t.Fatal(e)
				}
			}
			if kind == "partial" || kind == "corrupt_prefix" {
				root, e := s.openTransferDirectory(false)
				if e != nil {
					t.Fatal(e)
				}
				f, e := openTransferStage(root, tr.StageID, tr.Identity, os.O_RDWR)
				if e != nil {
					t.Fatal(e)
				}
				if kind == "partial" {
					_, e = f.WriteAt(tail[:12345], req.Offset)
				} else {
					_, e = f.WriteAt([]byte{99}, 0)
				}
				if e != nil {
					t.Fatal(e)
				}
				if e = f.Sync(); e != nil {
					t.Fatal(e)
				}
				f.Close()
				root.Close()
			}
			db := strings.TrimSuffix(s.ExecArchiveDir(), ".exec-archive")
			s.Close()
			s, e = Open(db)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			w.Store = s
			if _, e = s.Recover(ctx); e != nil {
				t.Fatal(e)
			}
			if e = s.RecoverFileTransfers(ctx); e != nil {
				t.Fatal(e)
			}
			p, e = s.ReadTransferProgress(ctx, b.Project, begin)
			if e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "partial", "corrupt_prefix":
				waitTransferTest(t, s, pending.ID, "UNKNOWN")
				if p.State != "UNKNOWN" || p.StageReleased || p.NextRange != nil {
					t.Fatal(p)
				}
				return
			case "no_effect":
				waitTransferTest(t, s, pending.ID, "FAILED")
				if p.State != "OPEN" || p.VerifiedPrefixBytes != TransferChunkBytes || p.NextRange == nil || p.NextRange.Offset != TransferChunkBytes {
					t.Fatal(p)
				}
				retry := admitTransferTest(t, s, b, tok, "c9-large-proven-retry", req)
				if e = w.SubmitFileTransfer(retry.ID, tail, nil, nil); e != nil {
					t.Fatal(e)
				}
				waitTransferTest(t, s, retry.ID, "SUCCEEDED")
			case "verified":
				waitTransferTest(t, s, pending.ID, "SUCCEEDED")
				if p.State != "OPEN" || p.VerifiedPrefixBytes != int64(len(data)) || p.RemainingRanges != 0 {
					t.Fatal(p)
				}
			}
			final := admitTransferTest(t, s, b, tok, "c9-large-commit", TransferRequest{Mode: "commit", TransferID: begin.ID})
			if e = w.SubmitFileTransfer(final.ID, nil, nil, func(_ context.Context, _ OwnedBox, _ TransferRef, r io.Reader, n int64, h string) error {
				got, e := io.ReadAll(r)
				if e != nil || n != int64(len(data)) || h != hashTransferBytes(data) || !bytes.Equal(got, data) {
					return ErrState
				}
				return nil
			}); e != nil {
				t.Fatal(e)
			}
			waitTransferTest(t, s, final.ID, "SUCCEEDED")
		})
	}
}
