package state

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOwnedImageAliasAndRecovery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, err := s.IssueToken(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const layer = "user-1001"
	if err = s.RegisterOwnedBox(ctx, rUUID, layer, "owned", rUUID); err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("a", 64)
	admit := func(action, key, resource, uuid, raw string) (Receipt, error) {
		return s.AdmitScoped(ctx, Admission{Layer: layer, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: action, RequestID: key, ResourceKey: resource, BoxUUID: uuid, Incarnation: uuid, SafeIntent: []byte(raw)})
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	publish := func(key string, recover bool) string {
		t.Helper()
		r, err := admit("image_publish", key, "box:owned", rUUID, `{"source_box_id":"`+rUUID+`"}`)
		must(err)
		must(s.Claim(ctx, r.ID))
		must(s.NativeAck(ctx, r.ID, rNative))
		if _, err = s.OwnedImage(ctx, layer, r.ID); !errors.Is(err, ErrNotFound) {
			t.Fatal("native acknowledgement adopted as ownership", err)
		}
		if recover {
			must(s.Unknown(ctx, r.ID, "VERIFYING", "TEST_LOST_ACK"))
			target, err := s.ReadRecoveryTarget(ctx, layer, r.ID)
			must(err)
			req := RecoveryRequest{Layer: layer, ActorID: tok.ID, TokenID: tok.ID, OriginalID: r.ID, Key: "recover-original-image-key"}
			proof := RecoveryProof{Kind: RecoverySettle, Reason: "ENVIRONMENT_TERMINAL_NO_REPLAY", NativeID: rNative, UUID: rUUID, Fingerprint: fp, Environment: EnvironmentRecoveryEvidence{ImageID: r.ID, Fingerprint: fp}}
			wrong := proof
			wrong.NativeID = rUUID
			if _, err = s.CommitScopedRecovery(ctx, req, target, wrong); !errors.Is(err, ErrResourceLocked) {
				t.Fatal("wrong native operation accepted", err)
			}
			got, err := s.CommitScopedRecovery(ctx, req, target, proof)
			must(err)
			if got.Disposition != "SETTLED" || got.Receipt.NativeOperationID != "" {
				t.Fatal(got)
			}
			again, err := s.CommitScopedRecovery(ctx, req, target, proof)
			must(err)
			if !again.Receipt.Duplicate || again.Receipt.ID != got.Receipt.ID {
				t.Fatal(again)
			}
		} else {
			must(s.FinalizePublishedImage(ctx, r.ID, rNative, fp))
		}
		image, err := s.OwnedImage(ctx, layer, r.ID)
		must(err)
		if image.Fingerprint != fp || image.NativeID != rNative || image.SourceBoxID != rUUID {
			t.Fatal(image)
		}
		if _, err = s.OwnedImage(ctx, "foreign", r.ID); !errors.Is(err, ErrNotFound) {
			t.Fatal("foreign image lookup", err)
		}
		return r.ID
	}
	first := publish("publish-image-original-one", true)
	second := publish("publish-image-original-two", false)
	alias := func(id, name, key string) (Receipt, error) {
		return admit("image_alias", key, imageClaim(id), "", `{"image_id":"`+id+`","alias":"`+name+`"}`)
	}
	a, err := alias(first, "owned-image", "alias-image-original-one")
	must(err)
	if a.State != "SUCCEEDED" || a.NativeOperationID != "" {
		t.Fatal(a)
	}
	again, err := alias(first, "owned-image", "alias-image-original-one")
	must(err)
	if !again.Duplicate || again.ID != a.ID {
		t.Fatal(again)
	}
	if _, err = alias(second, "owned-image", "alias-image-original-two"); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate alias accepted", err)
	}
	got, err := s.OwnedImageByAlias(ctx, layer, "owned-image")
	must(err)
	if got.ID != first || got.Alias != "owned-image" {
		t.Fatal(got)
	}
	_, err = alias(first, "", "alias-image-clear-original")
	must(err)
	if _, err = s.OwnedImageByAlias(ctx, layer, "owned-image"); !errors.Is(err, ErrNotFound) {
		t.Fatal("cleared alias retained", err)
	}
	_, err = alias(second, "owned-image", "alias-image-original-two")
	must(err)
	del, err := admit("image_delete", "delete-image-original-one", imageClaim(second), "", `{"image_id":"`+second+`"}`)
	must(err)
	if _, err = alias(second, "new-alias", "alias-during-delete-one"); err == nil {
		t.Fatal("alias changed while delete holds resource")
	}
	must(s.Claim(ctx, del.ID))
	must(s.NativeAck(ctx, del.ID, rNative))
	must(s.Unknown(ctx, del.ID, "VERIFYING", "TEST_LOST_DELETE_ACK"))
	target, err := s.ReadRecoveryTarget(ctx, layer, del.ID)
	must(err)
	req := RecoveryRequest{Layer: layer, ActorID: tok.ID, TokenID: tok.ID, OriginalID: del.ID, Key: "recover-original-delete-key"}
	proof := RecoveryProof{Kind: RecoverySettle, Reason: "ENVIRONMENT_TERMINAL_NO_REPLAY", NativeID: rNative, Fingerprint: fp, Environment: target.Environment}
	_, err = s.CommitScopedRecovery(ctx, req, target, proof)
	must(err)
	if _, err = s.OwnedImageByAlias(ctx, layer, "owned-image"); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted image alias retained", err)
	}
	if _, err = s.OwnedImage(ctx, layer, first); err != nil {
		t.Fatal("unrelated image disappeared", err)
	}
}
