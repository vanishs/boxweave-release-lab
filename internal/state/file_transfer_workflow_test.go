package state

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func transferTestAdmission(box OwnedBox, tok Token, key string) Admission {
	return Admission{Layer: box.Project, ActorID: tok.ID, TokenID: tok.ID, Key: "p4-transfer-" + key, RequestID: "p4-test"}
}
func waitTransferTest(t *testing.T, s *Store, id, want string) Receipt {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		rec, e := s.Get(context.Background(), id)
		if e != nil {
			t.Fatal(e)
		}
		if rec.State == want {
			return rec
		}
		if rec.State == "FAILED" || rec.State == "UNKNOWN" || rec.State == "SUCCEEDED" || rec.State == "CANCELLED" || time.Now().After(deadline) {
			t.Fatalf("want %s: %+v", want, rec)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
func admitTransferTest(t *testing.T, s *Store, b OwnedBox, tok Token, key string, r TransferRequest) Receipt {
	t.Helper()
	rec, e := s.AdmitFileTransfer(context.Background(), transferTestAdmission(b, tok, key), r, OwnedBox{}, b)
	if e != nil {
		t.Fatal(e)
	}
	return rec
}
func beginTransferTest(t *testing.T, s *Store, b OwnedBox, tok Token, key string, size int64, hash string) Receipt {
	t.Helper()
	r := TransferRequest{Mode: "begin", Destination: TransferRef{b.UUID, "/tmp/p4-test"}, Size: size, SHA256: hash}
	rec := admitTransferTest(t, s, b, tok, key, r)
	if e := (Worker{Store: s}).SubmitFileTransfer(rec.ID, nil, nil, nil); e != nil {
		t.Fatal(e)
	}
	return waitTransferTest(t, s, rec.ID, "SUCCEEDED")
}
func TestTransferDurablePrefixTakeoverAndCommit(t *testing.T) {
	ctx := context.Background()
	s, tok, b := s3OwnedFileFixture(t)
	_, other, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	data := bytes.Repeat([]byte("p"), int(5*TransferDefaultChunkBytes))
	begin := beginTransferTest(t, s, b, tok, "begin", int64(len(data)), hashTransferBytes(data))
	w := Worker{Store: s}
	for i := int64(0); i < 5; i++ {
		chunk := data[i*TransferDefaultChunkBytes : (i+1)*TransferDefaultChunkBytes]
		req := TransferRequest{Mode: "chunk", TransferID: begin.ID, Offset: i * TransferDefaultChunkBytes, Size: int64(len(chunk)), SHA256: hashTransferBytes(chunk)}
		actor := tok
		if i >= 3 {
			actor = other
		}
		key := fmt.Sprintf("range-%d", i)
		rec := admitTransferTest(t, s, b, actor, key, req)
		if e = w.SubmitFileTransfer(rec.ID, chunk, nil, nil); e != nil {
			t.Fatal(e)
		}
		waitTransferTest(t, s, rec.ID, "SUCCEEDED")
		replay, dup, e := s.ReplayFileTransfer(ctx, transferTestAdmission(b, actor, key), req)
		if e != nil || !dup || replay.ID != rec.ID {
			t.Fatal("replay", replay, dup, e)
		}
		if i == 2 {
			p, e := s.ReadTransferProgress(ctx, b.Project, begin)
			if e != nil || p.VerifiedPrefixBytes != 3*TransferDefaultChunkBytes || p.NextRange == nil || p.NextRange.Offset != 3*TransferDefaultChunkBytes || !p.SnapshotMatchesOperation {
				t.Fatal("60 percent", p, e)
			}
			if _, e = s.AdmitFileTransfer(ctx, transferTestAdmission(b, other, "overlap"), req, OwnedBox{}, b); e == nil {
				t.Fatal("overlap accepted")
			}
		}
	}
	commit := admitTransferTest(t, s, b, other, "commit", TransferRequest{Mode: "commit", TransferID: begin.ID})
	published := false
	publish := func(_ context.Context, dst OwnedBox, ref TransferRef, r io.Reader, size int64, hash string) error {
		got, e := io.ReadAll(r)
		if e != nil || dst != b || ref.Path != "/tmp/p4-test" || size != int64(len(data)) || hash != hashTransferBytes(data) || !bytes.Equal(data, got) {
			return ErrState
		}
		published = true
		return nil
	}
	if e = w.SubmitFileTransfer(commit.ID, nil, nil, publish); e != nil {
		t.Fatal(e)
	}
	waitTransferTest(t, s, commit.ID, "SUCCEEDED")
	if !published {
		t.Fatal("not published")
	}
	if e = s.CollectFileTransfers(ctx, time.Now()); e != nil {
		t.Fatal(e)
	}
	p, e := s.ReadTransferProgress(ctx, b.Project, begin)
	if e != nil || p.State != "COMMITTED" || !p.StageReleased || p.Final == nil || p.Final.OperationID != commit.ID || p.NextRange != nil {
		t.Fatal(p, e)
	}
	if _, e = os.Lstat(s.transferDirectory()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("stage dir retained", e)
	}
}

func TestTransferRestartExactPartialAndNoEffect(t *testing.T) {
	for _, kind := range []string{"verified", "partial", "no_effect"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, tok, b := s3OwnedFileFixture(t)
			data := []byte("restart-proof")
			begin := beginTransferTest(t, s, b, tok, "restart-begin", int64(len(data)), hashTransferBytes(data))
			r := TransferRequest{Mode: "chunk", TransferID: begin.ID, Size: int64(len(data)), SHA256: hashTransferBytes(data)}
			chunk := admitTransferTest(t, s, b, tok, "restart-chunk", r)
			if e := s.Claim(ctx, chunk.ID); e != nil {
				t.Fatal(e)
			}
			tr, e := readTransfer(ctx, s.db, b.Project, begin.ID)
			if e != nil {
				t.Fatal(e)
			}
			if kind == "verified" {
				if e = s.writeTransferRange(ctx, tr.StageID, tr.Identity, 0, data, r.SHA256); e != nil {
					t.Fatal(e)
				}
			}
			if kind == "partial" {
				root, e := s.openTransferDirectory(false)
				if e != nil {
					t.Fatal(e)
				}
				f, e := openTransferStage(root, tr.StageID, tr.Identity, os.O_RDWR)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = f.WriteAt(data[:2], 0); e != nil {
					t.Fatal(e)
				}
				f.Sync()
				f.Close()
				root.Close()
			}
			// Reopen the actual SQLite and private stage after the original lost ACK.
			db := strings.TrimSuffix(s.ExecArchiveDir(), ".exec-archive")
			s.Close()
			s, e = Open(db)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			if _, e = s.Recover(ctx); e != nil {
				t.Fatal(e)
			}
			waitTransferTest(t, s, chunk.ID, "UNKNOWN")
			if e = s.RecoverFileTransfers(ctx); e != nil {
				t.Fatal(e)
			}
			p, e := s.ReadTransferProgress(ctx, b.Project, begin)
			if e != nil {
				t.Fatal(e)
			}
			want := "SUCCEEDED"
			if kind == "partial" {
				want = "UNKNOWN"
				if p.State != "UNKNOWN" || p.NextRange != nil || p.StageReleased {
					t.Fatal(p)
				}
			} else if kind == "no_effect" {
				want = "FAILED"
				if p.State != "OPEN" || p.VerifiedPrefixBytes != 0 || p.NextRange == nil {
					t.Fatal(p)
				}
			} else if p.State != "OPEN" || p.VerifiedPrefixBytes != int64(len(data)) || p.PendingRange != nil {
				t.Fatal(p)
			}
			waitTransferTest(t, s, chunk.ID, want)
		})
	}
}

func TestTransferQuotaCancellationExpiryAndRevoke(t *testing.T) {
	ctx := context.Background()
	s, tok, b := s3OwnedFileFixture(t)
	hash := hashTransferBytes([]byte("not yet uploaded"))
	var ids []Receipt
	for i := 0; i < int(TransferMaxReservedBytes/TransferMaxBytes); i++ {
		ids = append(ids, beginTransferTest(t, s, b, tok, fmt.Sprintf("quota-%d", i), TransferMaxBytes, hash))
	}
	r := TransferRequest{Mode: "begin", Destination: TransferRef{b.UUID, "/tmp/p4-quota"}, Size: 1, SHA256: hash}
	if _, e := s.AdmitFileTransfer(ctx, transferTestAdmission(b, tok, "quota-refused"), r, OwnedBox{}, b); !errors.Is(e, ErrResourceLocked) {
		t.Fatal(e)
	}
	if e := s.CollectFileTransfers(ctx, time.Now().Add(2*time.Hour)); e != nil {
		t.Fatal(e)
	}
	for _, id := range ids {
		p, e := s.ReadTransferProgress(ctx, b.Project, id)
		if e != nil || p.State != "EXPIRED" || !p.StageReleased {
			t.Fatal(p, e)
		}
	}
	rec := admitTransferTest(t, s, b, tok, "cancel", r)
	if e := s.CancelQueued(ctx, b.Project, rec.ID); e != nil {
		t.Fatal(e)
	}
	rec = waitTransferTest(t, s, rec.ID, "CANCELLED")
	p, e := s.ReadTransferProgress(ctx, b.Project, rec)
	if e != nil || p.State != "FAILED" || !p.StageReleased {
		t.Fatal(p, e)
	}
	rec = admitTransferTest(t, s, b, tok, "revoke", r)
	if e = s.RevokeToken(ctx, tok.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, rec.ID); !errors.Is(e, ErrRevoked) {
		t.Fatal(e)
	}
	rec = waitTransferTest(t, s, rec.ID, "FAILED")
	p, e = s.ReadTransferProgress(ctx, b.Project, rec)
	if e != nil || p.State != "FAILED" || !p.StageReleased {
		t.Fatal(p, e)
	}
}
