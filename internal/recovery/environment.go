package recovery

import (
	"context"
	"encoding/json"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

func (s Service) observeEnvironmentRecovery(ctx context.Context, t state.RecoveryTarget, v View) (View, state.RecoveryProof) {
	block := func() (View, state.RecoveryProof) {
		return finishRecoveryObservation(v, state.RecoveryBlocked, "ENVIRONMENT_ORIGINAL_UNVERIFIED")
	}
	n, ok := s.Native.(interface {
		ObservePublishedImage(context.Context, string, string) (native.OwnedImageIdentity, error)
		VerifyOwnedImageAbsent(context.Context, string, native.OwnedImageIdentity) error
		VerifyRebuiltBox(context.Context, string, string, string, string, native.PinnedImageChoice) error
		VerifyPinnedDeleteNIC(context.Context, string, string, string, string, string, string, string) error
	})
	if !ok || t.NativeID == "" {
		return block()
	}
	op, err := s.Native.NativeOperation(ctx, t.NativeID)
	if err != nil || op == nil || op.ID != t.NativeID || op.StatusCode != api.Success {
		return block()
	}
	e := t.Environment
	switch t.Action {
	case "image_publish", "image_import", "image_promote":
		if e.ImageID != t.ID || (t.Action == "image_publish" && t.OwnedState != "OWNED") || ((t.Action == "image_import" || t.Action == "image_promote") && (t.UUID != "" || t.Incarnation != "")) {
			return block()
		}
		var image native.OwnedImageIdentity
		var err error
		var options native.ImagePublicationOptions
		if t.Action == "image_publish" && json.Unmarshal([]byte(t.SafeIntent), &options) != nil {
			return block()
		}
		if !options.Valid() {
			return block()
		}
		if options.Description != nil || options.ExpiresAt != nil || options.CompressionAlgorithm != "" {
			observer, ok := s.Native.(interface {
				ObservePublishedImageWithOptions(context.Context, string, string, native.ImagePublicationOptions) (native.OwnedImageIdentity, error)
			})
			if !ok {
				return block()
			}
			image, err = observer.ObservePublishedImageWithOptions(ctx, t.NativeID, t.ID, options)
		} else {
			image, err = n.ObservePublishedImage(ctx, t.NativeID, t.ID)
		}
		if err != nil || image.PublicationID != t.ID || (t.Action == "image_promote" && (!native.ValidCatalogPromotion(e.CatalogAlias, e.SourceFingerprint) || image.Fingerprint == e.SourceFingerprint)) {
			return block()
		}
		e.Fingerprint = image.Fingerprint
	case "image_delete":
		if n.VerifyOwnedImageAbsent(ctx, t.NativeID, native.OwnedImageIdentity{PublicationID: e.ImageID, Fingerprint: e.Fingerprint}) != nil {
			return block()
		}
	case "box_rebuild":
		if t.OwnedState != "OWNED" || e.Policy == "" {
			return block()
		}
		choice := native.PinnedImageChoice{Fingerprint: e.Fingerprint, CatalogAlias: e.CatalogAlias}
		if e.ImageID != "" {
			choice.Owned = &native.OwnedImageIdentity{PublicationID: e.ImageID, Fingerprint: e.Fingerprint}
		}
		if n.VerifyRebuiltBox(ctx, t.Name, t.UUID, t.NativeID, e.Policy, choice) != nil {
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
	out, proof := finishRecoveryObservation(v, state.RecoverySettle, "ENVIRONMENT_TERMINAL_NO_REPLAY")
	proof.NativeID, proof.UUID, proof.Fingerprint = t.NativeID, t.UUID, e.Fingerprint
	proof.Environment, proof.LifecycleBinding = e, t.LifecycleBinding
	return out, proof
}
