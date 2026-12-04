package state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
)

func TestC4FileArtifactRoundTrip(t *testing.T) {
	ctx := context.Background()
	for _, data := range [][]byte{nil, []byte("text \xe4\xbd\xa0\xe5\xa5\xbd"), {0, 255, 128, 1}, bytes.Repeat([]byte("data"), 2<<20)} {
		s, tok, b := s3OwnedFileFixture(t)
		i := ArtifactIntent{SourceBoxID: b.UUID, SourcePath: "/tmp/c4"}
		raw, _ := json.Marshal(i)
		a := transferTestAdmission(b, tok, "artifact-file-export")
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
			n, e := dst.Write(data)
			return int64(n), e
		}); e != nil {
			t.Fatal(e)
		}
		r = waitTransferTest(t, s, r.ID, "SUCCEEDED")
		obj, e := s.Artifact(ctx, b.Project, r.ID)
		if e != nil || obj.Kind != "file" || obj.State != "SEALED" || obj.Size != int64(len(data)) || obj.SHA256 != hashTransferBytes(data) {
			t.Fatal(obj, e)
		}
		dup, e := s.AdmitScoped(ctx, a)
		if e != nil || !dup.Duplicate || dup.ID != r.ID {
			t.Fatal(dup, e)
		}
		tr := TransferRequest{Mode: "from_artifact", ArtifactID: r.ID, Destination: TransferRef{b.UUID, "/tmp/target"}}
		rec := admitTransferTest(t, s, b, tok, "artifact-file-import", tr)
		del := ArtifactIntent{ArtifactID: r.ID}
		if _, e = s.AdmitArtifact(ctx, transferTestAdmission(b, tok, "artifact-delete-busy"), "artifact_delete", del); e == nil {
			t.Fatal("deleted claimed artifact")
		}
		if e = w.SubmitFileTransfer(rec.ID, nil, nil, func(_ context.Context, d OwnedBox, ref TransferRef, src io.Reader, n int64, hash string) error {
			got, e := io.ReadAll(src)
			if e != nil || d != b || ref != tr.Destination || n != obj.Size || hash != obj.SHA256 || !bytes.Equal(got, data) {
				return ErrState
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
		waitTransferTest(t, s, rec.ID, "SUCCEEDED")
		dup, e = s.AdmitScoped(ctx, a)
		if e != nil || !dup.Duplicate {
			t.Fatal(dup, e)
		}
		if _, e = s.Artifact(ctx, "foreign", r.ID); !errors.Is(e, ErrNotFound) {
			t.Fatal("foreign", e)
		}
		dr, e := s.AdmitArtifact(ctx, transferTestAdmission(b, tok, "artifact-delete-after"), "artifact_delete", del)
		if e != nil {
			t.Fatal(e)
		}
		if e = w.SubmitArtifact(dr.ID, nil); e != nil {
			t.Fatal(e)
		}
		waitTransferTest(t, s, dr.ID, "SUCCEEDED")
	}
}
