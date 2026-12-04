package recovery

import (
	"context"
	"strings"
	"time"

	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

func (s Service) observeVolumeRecovery(ctx context.Context, t state.RecoveryTarget, v View) (View, state.RecoveryProof) {
	block := func() (View, state.RecoveryProof) {
		return finishRecoveryObservation(v, state.RecoveryBlocked, "VOLUME_ORIGINAL_UNVERIFIED")
	}
	n, ok := s.Native.(interface {
		VerifyNewVolume(context.Context, native.VolumeIdentity, string, int64) (string, error)
		ObserveVolume(context.Context, native.VolumeIdentity, *native.VolumeAttachment, bool) (native.VolumeObservation, error)
		VerifyVolumeSize(context.Context, native.VolumeIdentity, int64) error
		VerifyVolumeAbsent(context.Context, native.VolumeIdentity) error
		VerifyVolumeAttachment(context.Context, native.VolumeIdentity, native.VolumeAttachment, bool, string, string) error
		VerifyPinnedDeleteNIC(context.Context, string, string, string, string, string, string, string) error
	})
	if !ok {
		return block()
	}
	e := t.Volume
	sync := t.Action == "volume_create" || t.Action == "volume_resize" || t.Action == "volume_update" || t.Action == "volume_snapshot_update" || t.Action == "volume_delete" || t.Action == "volume_snapshot_restore"
	if sync && (!e.SyncAck || t.NativeID != "") || !sync && t.NativeID == "" {
		return block()
	}
	source := native.VolumeIdentity{ID: e.Intent.VolumeID, Pool: e.Pool, CreatedAt: e.CreatedAt}
	createdAt := ""
	switch t.Action {
	case "volume_create", "volume_copy":
		if e.TargetPool == "" {
			return block()
		}
		target := native.VolumeIdentity{ID: t.ID, Pool: e.TargetPool}
		var err error
		createdAt, err = n.VerifyNewVolume(ctx, target, t.NativeID, e.Intent.SizeGiB)
		if err != nil || createdAt == "" {
			return block()
		}
		if t.Action == "volume_copy" || e.DescriptionPresent {
			obs, err := n.ObserveVolume(ctx, target, nil, false)
			if err != nil || t.Action == "volume_copy" && (e.CopySize == "" || obs.Size != e.CopySize) || e.DescriptionPresent && (obs.Description == nil || *obs.Description != e.DescriptionValue) {
				return block()
			}
		}
	case "volume_snapshot_create", "volume_snapshot_restore", "volume_snapshot_delete":
		verifier, ok := s.Native.(interface {
			VerifyVolumeSnapshot(context.Context, native.VolumeIdentity, native.VolumeSnapshotIdentity, string, string) (string, error)
		})
		if !ok {
			return block()
		}
		action := strings.TrimPrefix(t.Action, "volume_snapshot_")
		snapshot := native.VolumeSnapshotIdentity{ID: e.Intent.SnapshotID, CreatedAt: e.SnapshotCreatedAt}
		if action == "create" {
			snapshot.ID = t.ID
		}
		at, err := verifier.VerifyVolumeSnapshot(ctx, source, snapshot, action, t.NativeID)
		if err != nil {
			return block()
		}
		if action == "create" {
			if e.Intent.ExpiresAt != "" {
				observer, ok := s.Native.(interface {
					ObserveVolumeSnapshotMetadata(context.Context, native.VolumeIdentity, native.VolumeSnapshotIdentity) (native.VolumeSnapshotObservation, error)
				})
				if !ok {
					return block()
				}
				expected, err := time.Parse(time.RFC3339, e.Intent.ExpiresAt)
				if err != nil {
					return block()
				}
				obs, err := observer.ObserveVolumeSnapshotMetadata(ctx, source, native.VolumeSnapshotIdentity{ID: t.ID, CreatedAt: at})
				if err != nil || obs.ObservedExpiresAt == nil || !obs.ObservedExpiresAt.Equal(expected) {
					return block()
				}
			}
			createdAt = at
		}
	case "volume_update", "volume_snapshot_update":
		verifier, ok := s.Native.(interface {
			VerifyVolumeMetadata(context.Context, native.VolumeIdentity, *native.VolumeSnapshotIdentity, string) error
		})
		if !ok || e.Policy == "" {
			return block()
		}
		var snap *native.VolumeSnapshotIdentity
		if t.Action == "volume_snapshot_update" {
			snap = &native.VolumeSnapshotIdentity{ID: e.Intent.SnapshotID, CreatedAt: e.SnapshotCreatedAt}
		}
		if verifier.VerifyVolumeMetadata(ctx, source, snap, e.Policy) != nil {
			return block()
		}
	case "volume_resize":
		if n.VerifyVolumeSize(ctx, source, e.Intent.SizeGiB) != nil {
			return block()
		}
	case "volume_delete":
		if n.VerifyVolumeAbsent(ctx, source) != nil {
			return block()
		}
	case "volume_attach", "volume_detach":
		box := native.VolumeAttachment{BoxID: t.UUID, Name: t.Name, Path: e.Intent.Path, ReadOnly: e.Intent.ReadOnly}
		if t.Action == "volume_detach" {
			box.Path, box.ReadOnly = e.PriorPath, e.PriorReadOnly
		}
		if e.Policy == "" || n.VerifyVolumeAttachment(ctx, source, box, t.Action == "volume_attach", e.Policy, t.NativeID) != nil {
			return block()
		}
		if t.LifecyclePinStatus == "PINNED" {
			pin := t.LifecycleBinding
			if n.VerifyPinnedDeleteNIC(ctx, t.Name, t.UUID, pin.Bridge, pin.ACL, pin.MAC, pin.IPv4, pin.IPv6) != nil {
				return block()
			}
		} else if t.LifecyclePinStatus != "LEGACY_UNPINNED" {
			return block()
		}
	default:
		return block()
	}
	v.NativeObservation, v.EvidenceSource = "ORIGINAL_TERMINAL_POSTSTATE_VERIFIED", "SQLITE_AND_NATIVE"
	out, proof := finishRecoveryObservation(v, state.RecoverySettle, "VOLUME_TERMINAL_NO_REPLAY")
	proof.NativeID, proof.UUID = t.NativeID, t.UUID
	proof.Volume, proof.VolumeCreatedAt, proof.LifecycleBinding = e, createdAt, t.LifecycleBinding
	proof.Fingerprint = state.ScopedLifecycleOriginalSHA256(struct {
		Evidence  state.VolumeRecoveryEvidence
		CreatedAt string
	}{e, createdAt})
	return out, proof
}
