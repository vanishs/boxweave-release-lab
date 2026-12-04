package state

import (
	"context"
	"encoding/json"
	"github.com/vanishs/boxweave/internal/peerscope"
	"strings"
	"testing"
	"time"
)

func TestC5RootCreateArtifactKind(t *testing.T) {
	for _, kind := range []string{"image", "instance_backup"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s := newStore(t)
			_, tok, e := s.IssueToken(ctx, time.Hour)
			if e != nil {
				t.Fatal(e)
			}
			const project = "user-1001"
			const bridge = "incusbr-1001"
			a := Admission{Layer: project, ActorID: tok.ID, TokenID: tok.ID, RequestID: "c5-root-import"}
			data := []byte("fixture")
			run := func(key, action string, in ArtifactIntent, data []byte) Receipt {
				a.Key = "c5-root-import-" + key
				r, e := s.AdmitArtifact(ctx, a, action, in)
				if e != nil {
					t.Fatal(e)
				}
				if e = (Worker{Store: s}).SubmitArtifact(r.ID, data); e != nil {
					t.Fatal(e)
				}
				return waitTransferTest(t, s, r.ID, "SUCCEEDED")
			}
			ar := run("begin", "artifact_begin", ArtifactIntent{Kind: kind, Size: int64(len(data)), SHA256: hashTransferBytes(data)}, nil)
			run("chunk", "artifact_chunk", ArtifactIntent{ArtifactID: ar.ID, Size: int64(len(data)), SHA256: hashTransferBytes(data)}, data)
			run("commit", "artifact_commit", ArtifactIntent{ArtifactID: ar.ID}, nil)
			in := ScopedCreateIntent{Schema: 2, Project: project, Bridge: bridge, Name: "c5-import", CPU: 1, MemoryMiB: 512, DiskGiB: 5, Options: json.RawMessage("{}"), ImportArtifactID: ar.ID}
			a.Key = "c5-root-create-original"
			a.Action = "box_create"
			a.ResourceKey = "box:" + in.Name
			a.ResourceKeys = []string{artifactClaim(ar.ID)}
			a.SafeIntent, _ = json.Marshal(in)
			r, e := s.AdmitScoped(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			if e = s.Claim(ctx, r.ID); e != nil {
				t.Fatal(e)
			}
			if e = s.RecordClonePublicationAck(ctx, r.ID, rNative); e != nil {
				t.Fatal(e)
			}
			fp := strings.Repeat("c", 64)
			if e = s.RecordClonePublishedImage(ctx, r.ID, rNative, fp); e != nil {
				t.Fatal(e)
			}
			pin := VerifiedCreateBinding{bridge, peerscope.QuarantineACL, "02:16:3e:11:22:33", "10.243.18.11", "fd43:18::11"}
			if ok, e := s.StageCreateBinding(ctx, r.ID, project, in.Name, pin); e != nil || !ok {
				t.Fatal(ok, e)
			}
			if e = s.NativeAck(ctx, r.ID, "native-create-original"); e != nil {
				t.Fatal(e)
			}
			tx, e := s.db.BeginTx(ctx, nil)
			if e != nil {
				t.Fatal(e)
			}
			proof, e := readScopedCreateOriginalTx(ctx, tx, r.ID, project, bridge)
			tx.Rollback()
			if e != nil || proof.ImageFingerprint != fp {
				t.Fatal(proof, e)
			}
		})
	}
}
