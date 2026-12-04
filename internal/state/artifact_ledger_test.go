package state

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArtifactDurableLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	admission := func(key string) Admission {
		return Admission{Layer: "L0", ActorID: tok.ID, TokenID: tok.ID, Key: "artifact-test-" + key, RequestID: "artifact-test"}
	}
	admit := func(key, action string, i ArtifactIntent) (Receipt, error) {
		return s.AdmitArtifact(ctx, admission(key), action, i)
	}
	run := func(key, action string, i ArtifactIntent, data []byte) Receipt {
		t.Helper()
		r, e := admit(key, action, i)
		if e != nil {
			t.Fatal(e)
		}
		if e = (Worker{Store: s}).SubmitArtifact(r.ID, data); e != nil {
			t.Fatal(e)
		}
		return waitTransferTest(t, s, r.ID, "SUCCEEDED")
	}
	data := bytes.Repeat([]byte("m"), int(ArtifactChunkBytes)+17)
	begin := ArtifactIntent{Kind: "instance_backup", Size: int64(len(data)), SHA256: hashTransferBytes(data)}
	r := run("begin", "artifact_begin", begin, nil)
	a, e := s.Artifact(ctx, "L0", r.ID)
	if e != nil || a.State != "OPEN" || a.Size != int64(len(data)) {
		t.Fatal(a, e)
	}
	if _, e = s.Artifact(ctx, "foreign", r.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("foreign", e)
	}
	if _, e = s.ReadArtifactRange(ctx, "L0", r.ID, 0, 1); e == nil {
		t.Fatal("unsealed read")
	}
	if _, e = admit("commit-early", "artifact_commit", ArtifactIntent{ArtifactID: r.ID}); e == nil {
		t.Fatal("incomplete commit")
	}
	if _, e = admit("gap", "artifact_chunk", ArtifactIntent{ArtifactID: r.ID, Offset: 1, Size: 1, SHA256: hashTransferBytes(data[:1])}); e == nil {
		t.Fatal("gap admitted")
	}
	first := ArtifactIntent{ArtifactID: r.ID, Size: ArtifactChunkBytes, SHA256: hashTransferBytes(data[:ArtifactChunkBytes])}
	c := run("chunk-first", "artifact_chunk", first, data[:ArtifactChunkBytes])
	dup, e := admit("chunk-first", "artifact_chunk", first)
	if e != nil || !dup.Duplicate || dup.ID != c.ID {
		t.Fatal(dup, e)
	}
	last := ArtifactIntent{ArtifactID: r.ID, Offset: ArtifactChunkBytes, Size: 17, SHA256: hashTransferBytes(data[ArtifactChunkBytes:])}
	run("chunk-last", "artifact_chunk", last, data[ArtifactChunkBytes:])
	run("commit", "artifact_commit", ArtifactIntent{ArtifactID: r.ID}, nil)
	a, e = s.Artifact(ctx, "L0", r.ID)
	if e != nil || a.State != "SEALED" || a.VerifiedBytes != a.Size {
		t.Fatal(a, e)
	}
	range1, e := s.ReadArtifactRange(ctx, "L0", r.ID, 0, 0)
	if e != nil || range1.EOF || !bytes.Equal(range1.Data, data[:ArtifactChunkBytes]) {
		t.Fatal("range1", e)
	}
	range2, e := s.ReadArtifactRange(ctx, "L0", r.ID, range1.NextOffset, 0)
	if e != nil || !range2.EOF || !bytes.Equal(range2.Data, data[ArtifactChunkBytes:]) {
		t.Fatal("range2", e)
	}
	list, _, e := s.ListArtifacts(ctx, "L0", "", 0)
	if e != nil || len(list) != 1 || list[0].ID != r.ID {
		t.Fatal(list, e)
	}
	run("delete", "artifact_delete", ArtifactIntent{ArtifactID: r.ID}, nil)
	if _, e = s.Artifact(ctx, "L0", r.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("deleted", e)
	}
	if _, e = os.Lstat(filepath.Join(s.artifactDirectory(), r.ID)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("bytes retained", e)
	}
	r = run("begin-abort", "artifact_begin", begin, nil)
	run("abort", "artifact_abort", ArtifactIntent{ArtifactID: r.ID}, nil)
	if _, e = s.Artifact(ctx, "L0", r.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("aborted", e)
	}
}

func TestArtifactReservationAndUnknown(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	a := func(k string) Admission {
		return Admission{Layer: "L0", ActorID: tok.ID, TokenID: tok.ID, Key: "artifact-quota-" + k, RequestID: "test"}
	}
	in := ArtifactIntent{Kind: "image", Size: ArtifactMaxBytes, SHA256: hashTransferBytes([]byte("fake"))}
	var first Receipt
	for i := 0; i < int(ArtifactMaxReservedBytes/ArtifactMaxBytes); i++ {
		r, e := s.AdmitArtifact(ctx, a(fmt.Sprint(i)), "artifact_begin", in)
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			first = r
		}
	}
	if _, e = s.AdmitArtifact(ctx, a("over"), "artifact_begin", in); !errors.Is(e, ErrResourceLocked) {
		t.Fatal("quota", e)
	}
	if e = s.Claim(ctx, first.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Recover(ctx); e != nil {
		t.Fatal(e)
	}
	r, e := s.Get(ctx, first.ID)
	if e != nil || r.State != "UNKNOWN" {
		t.Fatal(r, e)
	}
	dup, e := s.AdmitArtifact(ctx, a("0"), "artifact_begin", in)
	if e != nil || !dup.Duplicate || dup.ID != first.ID {
		t.Fatal(dup, e)
	}
}
