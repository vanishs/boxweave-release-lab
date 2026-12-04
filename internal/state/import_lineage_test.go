package state

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/vanishs/boxweave/internal/peerscope"
)

func TestP4ImportRetiredLineage(t *testing.T) {
	ctx := context.Background()
	s, source, token := n3ScopedOwnedFixture(t)
	project := source.Project
	base := func(key string) Admission {
		return Admission{Layer: project, ActorID: token, TokenID: token, Key: "p4-import-test-" + key, RequestID: key}
	}
	runArtifact := func(key, action string, in ArtifactIntent, data []byte) Receipt {
		t.Helper()
		r, e := s.AdmitArtifact(ctx, base(key), action, in)
		if e != nil {
			t.Fatal(e)
		}
		if e = (Worker{Store: s}).SubmitArtifact(r.ID, data); e != nil {
			t.Fatal(e)
		}
		return waitTransferTest(t, s, r.ID, "SUCCEEDED")
	}
	data := []byte("test archive")
	digest := hashTransferBytes(data)
	a := runArtifact("begin", "artifact_begin", ArtifactIntent{Kind: "instance_backup", Size: int64(len(data)), SHA256: digest}, nil)
	runArtifact("chunk", "artifact_chunk", ArtifactIntent{ArtifactID: a.ID, Size: int64(len(data)), SHA256: digest}, data)
	runArtifact("commit", "artifact_commit", ArtifactIntent{ArtifactID: a.ID}, nil)
	const name = "p4-import-target"
	const uuid = "22222222-2222-4222-8222-000000000004"
	const child = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const bridge = "incusbr-1001"
	in := ScopedCreateIntent{Schema: 2, Project: project, Bridge: bridge, Name: name, CPU: 1, MemoryMiB: 256, DiskGiB: 2, Options: json.RawMessage("{}"), ImportArtifactID: a.ID}
	raw, _ := json.Marshal(in)
	adm := base("create")
	adm.Action = "box_create"
	adm.ResourceKey = "box:" + name
	adm.ResourceKeys = []string{artifactClaim(a.ID)}
	adm.SafeIntent = raw
	r, e := s.AdmitScoped(ctx, adm)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, r.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AdmitArtifact(ctx, base("delete-blocked"), "artifact_delete", ArtifactIntent{ArtifactID: a.ID}); e == nil {
		t.Fatal("consumer did not hold artifact")
	}
	f, e := s.OpenArtifactForImport(ctx, project, a.ID, r.ID)
	if e != nil {
		t.Fatal(e)
	}
	got, e := io.ReadAll(f)
	f.Close()
	if e != nil || string(got) != string(data) {
		t.Fatal("sealed content mismatch", e)
	}
	if e = s.RecordClonePublicationAck(ctx, r.ID, child); e != nil {
		t.Fatal(e)
	}
	if e = s.RecordClonePublishedImage(ctx, r.ID, child, strings.Repeat("a", 64)); e != nil {
		t.Fatal(e)
	}
	pin := VerifiedCreateBinding{bridge, peerscope.QuarantineACL, "02:16:3e:22:33:44", "10.43.18.44", "fd43:18::44"}
	ok, e := s.StageCreateBinding(ctx, r.ID, project, name, pin)
	if e != nil || !ok {
		t.Fatal(ok, e)
	}
	if e = s.NativeAck(ctx, r.ID, uuid); e != nil {
		t.Fatal(e)
	}
	pin.ACL, e = peerscope.ACLName(project, bridge, uuid)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.FinalizeVerifiedScopedCreate(ctx, r.ID, project, name, uuid, pin); e != nil {
		t.Fatal(e)
	}
	image, e := s.OwnedImage(ctx, project, r.ID)
	if e != nil || image.SourceArtifactID != a.ID || image.SourceBoxID != "" {
		t.Fatal(image, e)
	}
	box, e := s.OwnedBox(ctx, project, uuid)
	if e != nil {
		t.Fatal(e)
	}
	n3DeleteOwned(t, s, box, token)
	del := base("image-delete")
	del.Action = "image_delete"
	del.ResourceKey = imageClaim(r.ID)
	del.SafeIntent = []byte(`{"image_id":"` + r.ID + `"}`)
	dr, e := s.AdmitScoped(ctx, del)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, dr.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.NativeAck(ctx, dr.ID, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"); e != nil {
		t.Fatal(e)
	}
	if e = s.Verified(ctx, dr.ID); e != nil {
		t.Fatal(e)
	}
	imageAdm := base("standalone-image")
	imageAdm.Action = "image_import"
	imageAdm.ResourceKey = artifactClaim(a.ID)
	imageAdm.ResourceKeys = []string{artifactClaim(a.ID)}
	imageAdm.SafeIntent = []byte(`{"import_artifact_id":"` + a.ID + `"}`)
	ir, e := s.AdmitScoped(ctx, imageAdm)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Claim(ctx, ir.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AdmitArtifact(ctx, base("image-delete-blocked"), "artifact_delete", ArtifactIntent{ArtifactID: a.ID}); e == nil {
		t.Fatal("image consumer did not hold artifact")
	}
	fd, e := s.OpenArtifactForImport(ctx, project, a.ID, ir.ID)
	if e != nil {
		t.Fatal(e)
	}
	fd.Close()
	const imNative = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	if e = s.NativeAck(ctx, ir.ID, imNative); e != nil {
		t.Fatal(e)
	}
	if e = s.FinalizePublishedImage(ctx, ir.ID, imNative, strings.Repeat("c", 64)); e != nil {
		t.Fatal(e)
	}
	ii, e := s.OwnedImage(ctx, project, ir.ID)
	if e != nil || ii.SourceArtifactID != a.ID || ii.SourceBoxID != "" {
		t.Fatal(ii, e)
	}
	runArtifact("artifact-delete", "artifact_delete", ArtifactIntent{ArtifactID: a.ID}, nil)
	if ii, e = s.OwnedImage(ctx, project, ir.ID); e != nil || ii.SourceArtifactID != a.ID {
		t.Fatal(ii, e)
	}

	ledger, e := s.ReadCompleteScopedNetworkAuditLedger(ctx, project, bridge)
	if e != nil || len(ledger.Retired) != 1 || len(ledger.Boxes) != 3 {
		t.Fatal(ledger, e)
	}
}
