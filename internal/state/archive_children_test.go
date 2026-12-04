package state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

func TestArchiveChildAndExportLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	const project = "L0"
	const box = "12345678-1234-1234-1234-123456789abc"
	const nid = "abcdef12-1234-1234-1234-123456789abc"
	const stamp = "2026-11-30T00:00:00Z"
	if e = s.RegisterOwnedBox(ctx, box, project, "archive-lab", box); e != nil {
		t.Fatal(e)
	}
	admit := func(action, key string, in ArchiveChildIntent) (Receipt, error) {
		b, e := json.Marshal(in)
		if e != nil {
			return Receipt{}, e
		}
		return s.AdmitScoped(ctx, Admission{Layer: project, ActorID: tok.ID, TokenID: tok.ID, Key: "archive-child-test-" + key, Action: action, SafeIntent: b, BoxUUID: in.BoxID, Incarnation: in.BoxID, ResourceKey: "box:archive-lab", RequestID: "archive-test"})
	}
	create := func(kind string) Receipt {
		t.Helper()
		r, e := admit(kind+"_create", kind+"-create", ArchiveChildIntent{BoxID: box, Name: "fixture"})
		if e != nil {
			t.Fatal(e)
		}
		if e = s.Claim(ctx, r.ID); e != nil {
			t.Fatal(e)
		}
		if e = s.NativeAck(ctx, r.ID, nid); e != nil {
			t.Fatal(e)
		}
		if e = s.RecordArchiveChildIdentity(ctx, r.ID, nid, stamp); e != nil {
			t.Fatal(e)
		}
		if e = s.Verified(ctx, r.ID); e != nil {
			t.Fatal(e)
		}
		a, e := s.OwnedArchiveChild(ctx, project, box, kind, r.ID)
		if e != nil || a.CreatedAt != stamp || a.Name != "fixture" {
			t.Fatal(a, e)
		}
		return r
	}
	snap := create("snapshot")
	if _, e = s.OwnedArchiveChild(ctx, project, box, "backup", snap.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("cross-kind ownership", e)
	}
	update := ArchiveChildIntent{BoxID: box, ChildID: snap.ID, ExpiresAt: "2027-12-01T00:00:00Z"}
	u, e := admit("snapshot_update", "snapshot-update", update)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, u.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.LifecyclePinnedNIC(ctx, u.ID, OwnedBox{UUID: box, Incarnation: box, Project: project, Name: "archive-lab"}); e != nil {
		t.Fatal(e)
	}
	if e = s.NativeAck(ctx, u.ID, nid); e != nil {
		t.Fatal(e)
	}
	if e = s.Verified(ctx, u.ID); e != nil {
		t.Fatal(e)
	}
	replay, e := admit("snapshot_update", "snapshot-update", update)
	if e != nil || !replay.Duplicate || replay.ID != u.ID {
		t.Fatal(replay, e)
	}
	original, e := s.OwnedArchiveChild(ctx, project, box, "snapshot", snap.ID)
	if e != nil || original.ExpiresAt != "" || original.CreatedAt != stamp {
		t.Fatal(original, e)
	}
	backup := create("backup")
	list, _, e := s.ListArchiveChildren(ctx, project, box, "backup", "", 0)
	if e != nil || len(list) != 1 || list[0].ID != backup.ID {
		t.Fatal(list, e)
	}
	r, e := admit("backup_export", "export", ArchiveChildIntent{BoxID: box, ChildID: backup.ID})
	if e != nil {
		t.Fatal(e)
	}
	payload := bytes.Repeat([]byte("archive fixture"), 100)
	if e = (Worker{Store: s}).SubmitBackupExport(r.ID, func(ctx context.Context, w io.WriteSeeker) (int64, error) {
		n, e := w.Write(payload)
		return int64(n), e
	}); e != nil {
		t.Fatal(e)
	}
	waitTransferTest(t, s, r.ID, "SUCCEEDED")
	a, e := s.Artifact(ctx, project, r.ID)
	if e != nil || a.State != "SEALED" || a.SourceBackupID != backup.ID || a.SourceBoxID != box || a.SHA256 != hashTransferBytes(payload) {
		t.Fatal(a, e)
	}
	page, e := s.ReadArtifactRange(ctx, project, r.ID, 0, 0)
	if e != nil || !page.EOF || !bytes.Equal(page.Data, payload) {
		t.Fatal("export range", e)
	}
	d, e := admit("backup_delete", "delete", ArchiveChildIntent{BoxID: box, ChildID: backup.ID})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, d.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.NativeAck(ctx, d.ID, nid); e != nil {
		t.Fatal(e)
	}
	if e = s.Verified(ctx, d.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.OwnedArchiveChild(ctx, project, box, "backup", backup.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("deleted backup exposed", e)
	}
	if _, e = s.Artifact(ctx, project, r.ID); e != nil {
		t.Fatal("artifact lost with backup", e)
	}
	if _, e = s.db.Exec("UPDATE owned_boxes SET state='DELETED' WHERE uuid=?", box); e != nil {
		t.Fatal(e)
	}
	if _, e = s.OwnedArchiveChild(ctx, project, box, "snapshot", snap.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("deleted box child exposed", e)
	}
	if _, e = s.Artifact(ctx, project, r.ID); e != nil {
		t.Fatal("artifact lost with source", e)
	}
	arts, _, e := s.ListArtifacts(ctx, project, "", 0)
	if e != nil || len(arts) != 1 || arts[0].ID != r.ID {
		t.Fatal(arts, e)
	}
	del, e := s.AdmitArtifact(ctx, Admission{Layer: project, ActorID: tok.ID, TokenID: tok.ID, Key: "artifact-export-delete", RequestID: "test"}, "artifact_delete", ArtifactIntent{ArtifactID: r.ID})
	if e != nil {
		t.Fatal(e)
	}
	if e = (Worker{Store: s}).SubmitArtifact(del.ID, nil); e != nil {
		t.Fatal(e)
	}
	waitTransferTest(t, s, del.ID, "SUCCEEDED")
	if _, e = s.Artifact(ctx, project, r.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("deleted artifact", e)
	}
}
