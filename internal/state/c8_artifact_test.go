package state

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestC8ArtifactIndependentProgress(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, tok, b := s3OwnedFileFixture(t)
	worker := Worker{Store: s}
	data := []byte("independent artifact")
	run := func(key, action string, in ArtifactIntent, p []byte) Receipt {
		t.Helper()
		r, e := s.AdmitArtifact(ctx, transferTestAdmission(b, tok, key), action, in)
		if e != nil {
			t.Fatal(e)
		}
		if e = worker.SubmitArtifact(r.ID, p); e != nil {
			t.Fatal(e)
		}
		return waitTransferTest(t, s, r.ID, "SUCCEEDED")
	}
	first := run("c8-begin", "artifact_begin", ArtifactIntent{Kind: "image", Size: int64(len(data)), SHA256: hashTransferBytes(data)}, nil)
	run("c8-chunk", "artifact_chunk", ArtifactIntent{ArtifactID: first.ID, Size: int64(len(data)), SHA256: hashTransferBytes(data)}, data)
	run("c8-seal", "artifact_commit", ArtifactIntent{ArtifactID: first.ID}, nil)
	// Block an actual export effect on a different artifact.
	raw, _ := json.Marshal(ArtifactIntent{SourceBoxID: b.UUID, SourcePath: "/tmp/c8"})
	a := transferTestAdmission(b, tok, "c8-blocked-export")
	a.Action = "artifact_from_file"
	a.SafeIntent = raw
	a.BoxUUID = b.UUID
	a.Incarnation = b.Incarnation
	a.ResourceKey = "box:" + b.Name
	r, e := s.AdmitScoped(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	if e = worker.SubmitFileArtifact(r.ID, func(c context.Context, dst io.WriteSeeker) (int64, error) {
		close(entered)
		select {
		case <-release:
		case <-c.Done():
			return 0, c.Err()
		}
		n, e := dst.Write(data)
		return int64(n), e
	}); e != nil {
		t.Fatal(e)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("export not entered")
	}
	done := make(chan error, 1)
	go func() {
		got, e := s.ReadArtifactRange(ctx, b.Project, first.ID, 0, 128)
		if e == nil && (!got.EOF || !bytes.Equal(got.Data, data)) {
			e = ErrState
		}
		done <- e
	}()
	select {
	case e = <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("unrelated sealed read blocked by export")
	}
	close(release)
	waitTransferTest(t, s, r.ID, "SUCCEEDED")
	obj, e := s.Artifact(ctx, b.Project, r.ID)
	if e != nil || obj.SHA256 != hashTransferBytes(data) {
		t.Fatal(obj, e)
	}
	t.Log("independent sealed read completed before blocked export released")
}

func TestC8ArtifactSameIDAndRecoveryBarrier(t *testing.T) {
	s := newStore(t)
	id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	release := s.lockArtifact(id)
	waiting := make(chan struct{})
	same := make(chan struct{})
	go func() { close(waiting); defer s.lockArtifact(id)(); close(same) }()
	<-waiting
	select {
	case <-same:
		t.Fatal("same artifact lock not held")
	case <-time.After(20 * time.Millisecond):
	}
	release()
	select {
	case <-same:
	case <-time.After(2 * time.Second):
		t.Fatal("same artifact did not resume")
	}
	s.artifactMu.Lock()
	started := make(chan struct{})
	next := make(chan struct{})
	go func() { close(started); defer s.lockArtifact(id)(); close(next) }()
	<-started
	select {
	case <-next:
		t.Fatal("startup recovery barrier not held")
	case <-time.After(20 * time.Millisecond):
	}
	s.artifactMu.Unlock()
	select {
	case <-next:
	case <-time.After(2 * time.Second):
		t.Fatal("recovery barrier did not release")
	}
}

// The streaming digest is not sufficient on its own. The exact stage must
// still be reopened and read back; corrupt bytes must never become SEALED.
func TestC8ArtifactExportCorruptReadback(t *testing.T) {
	ctx := context.Background()
	s, tok, b := s3OwnedFileFixture(t)
	raw, _ := json.Marshal(ArtifactIntent{SourceBoxID: b.UUID, SourcePath: "/tmp/c8-corrupt"})
	a := transferTestAdmission(b, tok, "c8-corrupt-export")
	a.Action = "artifact_from_file"
	a.SafeIntent = raw
	a.BoxUUID = b.UUID
	a.Incarnation = b.Incarnation
	a.ResourceKey = "box:" + b.Name
	r, e := s.AdmitScoped(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	w := Worker{Store: s}
	if e = w.SubmitFileArtifact(r.ID, func(_ context.Context, dst io.WriteSeeker) (int64, error) {
		n, e := dst.Write([]byte("expected"))
		if e != nil {
			return int64(n), e
		}
		// Test-only corruption of the stage after the writer hashed its bytes.
		_, e = dst.(*boundedArchiveWriter).f.WriteAt([]byte("X"), 0)
		return int64(n), e
	}); e != nil {
		t.Fatal(e)
	}
	waitTransferTest(t, s, r.ID, "UNKNOWN")
	if obj, e := s.Artifact(ctx, b.Project, r.ID); e == nil && obj.State == "SEALED" {
		t.Fatal("corrupt export sealed")
	}
	if _, e = s.ReadArtifactRange(ctx, b.Project, r.ID, 0, 1); e == nil {
		t.Fatal("unverified artifact bytes readable")
	}
}
