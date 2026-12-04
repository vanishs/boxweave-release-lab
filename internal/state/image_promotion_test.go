package state

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestC5PromotionOriginalAndRecovery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, err := s.IssueToken(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	source, target := strings.Repeat("a", 64), strings.Repeat("b", 64)
	a := Admission{Layer: "user-1001", ActorID: tok.ID, TokenID: tok.ID, Key: "c5-promotion-original", RequestID: "c5-promotion", Action: "image_promote", ResourceKey: catalogImageClaim(source), SafeIntent: []byte(`{"catalog_alias":"ubuntu/noble","source_fingerprint":"` + source + `"}`)}
	r, err := s.AdmitScoped(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Claim(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeAck(ctx, r.ID, rNative); err != nil {
		t.Fatal(err)
	}
	if err = s.FinalizePublishedImage(ctx, r.ID, rNative, source); err == nil {
		t.Fatal("adopted original fingerprint")
	}
	if err = s.Unknown(ctx, r.ID, "VERIFYING", "C5_LOST_POSTREAD"); err != nil {
		t.Fatal(err)
	}
	t0, err := s.ReadRecoveryTarget(ctx, a.Layer, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if t0.Environment.SourceFingerprint != source || t0.Environment.CatalogAlias != "ubuntu/noble" {
		t.Fatal(t0.Environment)
	}
	req := RecoveryRequest{Layer: a.Layer, ActorID: tok.ID, TokenID: tok.ID, OriginalID: r.ID, Key: "c5-promotion-recover-original"}
	proof := RecoveryProof{Kind: RecoverySettle, Reason: "ENVIRONMENT_TERMINAL_NO_REPLAY", NativeID: rNative, Fingerprint: target, Environment: t0.Environment}
	proof.Environment.Fingerprint = target
	bad := proof
	bad.Environment.SourceFingerprint = strings.Repeat("c", 64)
	if _, err = s.CommitScopedRecovery(ctx, req, t0, bad); !errors.Is(err, ErrResourceLocked) {
		t.Fatal("wrong source accepted", err)
	}
	if _, err = s.CommitScopedRecovery(ctx, req, t0, proof); err != nil {
		t.Fatal(err)
	}
	obj, err := s.OwnedImage(ctx, a.Layer, r.ID)
	if err != nil || obj.Fingerprint != target || obj.SourceFingerprint != source || obj.SourceCatalogAlias != "ubuntu/noble" {
		t.Fatal(obj, err)
	}
	dup, err := s.AdmitScoped(ctx, a)
	if err != nil || !dup.Duplicate || dup.ID != r.ID {
		t.Fatal(dup, err)
	}
	if _, err = s.OwnedImage(ctx, "foreign", r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
