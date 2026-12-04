package state

import (
	"context"
	"os"
	"testing"
)

func TestC4ArtifactRangeRecovery(t *testing.T) {
	for _, scenario := range []string{"complete", "absent", "partial", "bad-prefix", "bad-range"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			s, tok, b := s3OwnedFileFixture(t)
			w := Worker{Store: s}
			data := []byte("abcdefg")
			run := func(key, action string, i ArtifactIntent, p []byte) Receipt {
				r, e := s.AdmitArtifact(ctx, transferTestAdmission(b, tok, key), action, i)
				if e != nil {
					t.Fatal(e)
				}
				if e = w.SubmitArtifact(r.ID, p); e != nil {
					t.Fatal(e)
				}
				return waitTransferTest(t, s, r.ID, "SUCCEEDED")
			}
			start := run("recover-begin", "artifact_begin", ArtifactIntent{Kind: "image", Size: 7, SHA256: hashTransferBytes(data), ChunkBytes: 4, MaxRangeAttempts: 3}, nil)
			first := ArtifactIntent{ArtifactID: start.ID, Size: 4, SHA256: hashTransferBytes(data[:4])}
			run("recover-first", "artifact_chunk", first, data[:4])
			in := ArtifactIntent{ArtifactID: start.ID, Offset: 4, Size: 3, SHA256: hashTransferBytes(data[4:])}
			r, e := s.AdmitArtifact(ctx, transferTestAdmission(b, tok, "recover-last"), "artifact_chunk", in)
			if e != nil {
				t.Fatal(e)
			}
			if e = s.Claim(ctx, r.ID); e != nil {
				t.Fatal(e)
			}
			a, e := s.Artifact(ctx, b.Project, start.ID)
			if e != nil || a.PendingRange == nil || a.NextRange != nil || a.AttemptsRemaining != 1 {
				t.Fatal(a, e)
			}
			root, e := s.openArtifactDirectory(false)
			if e != nil {
				t.Fatal(e)
			}
			f, e := openTransferStage(root, a.ID, a.identity, os.O_RDWR)
			if e != nil {
				t.Fatal(e)
			}
			switch scenario {
			case "complete":
				_, e = f.WriteAt(data[4:], 4)
			case "partial":
				_, e = f.WriteAt(data[4:5], 4)
			case "bad-prefix":
				_, e = f.WriteAt([]byte("x"), 0)
			case "bad-range":
				_, e = f.WriteAt([]byte("xxx"), 4)
			}
			if e != nil {
				t.Fatal(e)
			}
			f.Close()
			root.Close()
			if _, e = s.Recover(ctx); e != nil {
				t.Fatal(e)
			}
			if e = s.RecoverArtifactRanges(ctx); e != nil {
				t.Fatal(e)
			}
			got, e := s.Get(ctx, r.ID)
			if e != nil {
				t.Fatal(e)
			}
			a, e = s.Artifact(ctx, b.Project, start.ID)
			if e != nil {
				t.Fatal(e)
			}
			switch scenario {
			case "complete":
				if got.State != "SUCCEEDED" || a.State != "OPEN" || a.VerifiedBytes != 7 || a.BlockedReason != "AWAITING_COMMIT" {
					t.Fatal(got, a)
				}
			case "absent":
				if got.State != "FAILED" || a.State != "OPEN" || a.VerifiedBytes != 4 || a.NextRange == nil || a.NextRange.Offset != 4 {
					t.Fatal(got, a)
				}
			default:
				if got.State != "UNKNOWN" || a.State != "UNKNOWN" || a.NextRange != nil {
					t.Fatal(got, a)
				}
			}
		})
	}
}
