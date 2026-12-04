package state

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestC10MetadataLedgerRecovery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, tok, e := s.IssueToken(ctx, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	layer := "user-1001"
	created := "2026-11-30T00:00:00Z"
	desc := ""
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	admit := func(action, key, claim string, in VolumeIntent) (Receipt, error) {
		raw, e := json.Marshal(in)
		must(e)
		return s.AdmitScoped(ctx, Admission{Layer: layer, ActorID: tok.ID, TokenID: tok.ID, Key: key, Action: action, RequestID: key, ResourceKey: claim, SafeIntent: raw})
	}
	v, e := admit("volume_create", "c10-create-original", "volume-name:c10", VolumeIntent{Name: "c10", SizeGiB: 1})
	must(e)
	must(s.Claim(ctx, v.ID))
	must(s.RecordVolumePreparation(ctx, v.ID, "pool"))
	must(s.RecordVolumeSyncAck(ctx, v.ID))
	must(s.RecordVolumeIdentity(ctx, v.ID, "", VolumeIdentityEvidence{Pool: "pool", CreatedAt: created}))
	must(s.Verified(ctx, v.ID))
	sn, e := admit("volume_snapshot_create", "c10-snapshot-original", volumeClaim(v.ID), VolumeIntent{VolumeID: v.ID, ExpiresAt: "2027-12-01T00:00:00Z"})
	must(e)
	must(s.Claim(ctx, sn.ID))
	must(s.NativeAck(ctx, sn.ID, rNative))
	must(s.RecordVolumeSnapshotIdentity(ctx, sn.ID, rNative, created))
	must(s.Verified(ctx, sn.ID))
	for _, tc := range []struct {
		action, key string
		intent      VolumeIntent
	}{
		{"volume_update", "c10-volume-update-original", VolumeIntent{VolumeID: v.ID, Description: &desc}},
		{"volume_snapshot_update", "c10-snapshot-update-original", VolumeIntent{VolumeID: v.ID, SnapshotID: sn.ID, Description: &desc, ExpiresAt: "2027-12-02T00:00:00Z"}},
	} {
		r, e := admit(tc.action, tc.key, volumeClaim(v.ID), tc.intent)
		must(e)
		must(s.Claim(ctx, r.ID))
		must(s.RecordVolumePolicy(ctx, r.ID, strings.Repeat("a", 64)))
		must(s.RecordVolumeSyncAck(ctx, r.ID))
		must(s.Unknown(ctx, r.ID, "VERIFYING", "TEST_METADATA_ACK_LOST"))
		a, e := s.ReadRecoveryTarget(ctx, layer, r.ID)
		must(e)
		b, e := s.ReadRecoveryTarget(ctx, layer, r.ID)
		must(e)
		if a != b || !a.Volume.DescriptionPresent || a.Volume.DescriptionValue != "" || !a.Volume.SyncAck || a.Volume.Intent.Description != nil {
			t.Fatal("not value-stable", a.Volume, b.Volume)
		}
		req := RecoveryRequest{Layer: layer, ActorID: tok.ID, TokenID: tok.ID, OriginalID: r.ID, Key: tc.key + "-recover"}
		proof := RecoveryProof{Kind: RecoverySettle, Reason: "VOLUME_TERMINAL_NO_REPLAY", Fingerprint: strings.Repeat("b", 64), Volume: a.Volume}
		wrong := proof
		wrong.Volume.DescriptionPresent = false
		if _, e = s.CommitScopedRecovery(ctx, req, a, wrong); !errors.Is(e, ErrResourceLocked) {
			t.Fatal("changed proof accepted", e)
		}
		settled, e := s.CommitScopedRecovery(ctx, req, a, proof)
		must(e)
		if settled.Disposition != "SETTLED" {
			t.Fatal(settled)
		}
		again, e := admit(tc.action, tc.key, volumeClaim(v.ID), tc.intent)
		must(e)
		if !again.Duplicate || again.ID != r.ID {
			t.Fatal(again)
		}
	}
	for _, bad := range []struct {
		action string
		intent VolumeIntent
	}{
		{"volume_update", VolumeIntent{VolumeID: v.ID}},
		{"volume_update", VolumeIntent{VolumeID: v.ID, Description: &desc, ExpiresAt: "2027-12-01T00:00:00Z"}},
		{"volume_snapshot_update", VolumeIntent{VolumeID: v.ID, SnapshotID: sn.ID}},
		{"volume_snapshot_update", VolumeIntent{VolumeID: v.ID, SnapshotID: sn.ID, ExpiresAt: "bad"}},
		{"volume_snapshot_create", VolumeIntent{VolumeID: v.ID, Description: &desc}},
	} {
		if _, e = admit(bad.action, "c10-refused-"+bad.action, volumeClaim(v.ID), bad.intent); !errors.Is(e, ErrInvalid) {
			t.Fatal(bad.action, e)
		}
	}
}
