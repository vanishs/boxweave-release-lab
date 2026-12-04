package control

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/peerscope"
	"github.com/vanishs/boxweave/internal/state"
)

func (s *Service) admitScopedCreate(ctx context.Context, req *mcp.CallToolRequest, in createBoxInput, start, internet bool) (*mcp.CallToolResult, state.Receipt, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	if in.InstanceOptions.ValidateTuning() != nil || in.Description != nil && len(*in.Description) > 512 {
		return nil, state.Receipt{}, state.ErrInvalid
	}
	options, err := json.Marshal(in.InstanceOptions)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	in.InstanceOptions = in.InstanceOptions.ForCreate()
	intent := state.ScopedCreateIntent{Schema: 2, Project: s.Native.Project, Bridge: "incusbr-" + strings.TrimPrefix(s.Native.Project, "user-"),
		Name: in.Name, Start: start, Internet: internet, BootAutostart: *in.BootAutostart, CPU: in.CPU, MemoryMiB: in.MemoryMiB, DiskGiB: in.DiskGiB, Image: in.Image, ImageID: in.ImageID, Nesting: in.Nesting, Options: options, Description: in.Description}
	var source state.OwnedBox
	var claims []string
	if in.importArtifactID != "" {
		intent.ImportArtifactID = in.importArtifactID
		claims = append(claims, "artifact:"+in.importArtifactID)
	}
	if in.ImageID != "" {
		claims = append(claims, "image:"+in.ImageID)
	}
	if in.cloneSourceID != "" {
		source, err = s.Store.EnvironmentBoxHistory(ctx, principal.Layer, in.cloneSourceID)
		if err != nil {
			return nil, state.Receipt{}, err
		}
		intent.CloneSourceID, intent.CloneSourceName = source.UUID, source.Name
		intent.CloneSnapshotID = in.cloneSnapshotID
		claims = append(claims, "box:"+source.Name)
	}
	r, err := s.admitEnvironment(ctx, req, "box_create", in.IdempotencyKey, "", "box:"+in.Name, in.WorkRef, in.AgentRef, intent, claims)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	var nativeID string
	var reserved state.VerifiedCreateBinding
	var ownedImage *native.OwnedImageIdentity
	effect := func(ctx context.Context) (string, error) {
		if intent.CloneSourceID != "" || intent.ImportArtifactID != "" {
			if e := s.Native.CheckCreateTuningProject(ctx, in.InstanceOptions); e != nil {
				return "", preflightNative(e)
			}
		}
		if intent.ImageID != "" {
			image, e := s.Store.OwnedImage(ctx, principal.Layer, intent.ImageID)
			if e != nil {
				return "", state.PreDispatchError{Class: "OWNED_IMAGE_UNVERIFIED"}
			}
			identity := nativeImageIdentity(image)
			ownedImage = &identity
		}
		if intent.ImportArtifactID != "" {
			obj, e := s.Store.Artifact(ctx, principal.Layer, intent.ImportArtifactID)
			if e != nil {
				return "", state.PreDispatchError{Class: "SEALED_ARTIFACT_UNVERIFIED"}
			}
			f, e := s.Store.OpenArtifactForImport(ctx, principal.Layer, intent.ImportArtifactID, r.ID)
			if e != nil {
				return "", state.PreDispatchError{Class: "SEALED_ARTIFACT_UNVERIFIED"}
			}
			defer f.Close()
			id, e := s.publishArtifactImage(ctx, f, r.ID, obj)
			if e != nil {
				return id, preflightNative(e)
			}
			if e = s.Store.RecordClonePublicationAck(ctx, r.ID, id); e != nil {
				return id, state.VerificationUncertain{Class: "IMPORT_IMAGE_ACK_UNVERIFIED"}
			}
			identity, e := s.Native.ObservePublishedImage(ctx, id, r.ID)
			if e != nil {
				return "", state.VerificationUncertain{Class: "IMPORT_IMAGE_UNVERIFIED"}
			}
			if e = s.Store.RecordClonePublishedImage(ctx, r.ID, id, identity.Fingerprint); e != nil {
				return "", state.VerificationUncertain{Class: "IMPORT_IMAGE_LEDGER_UNVERIFIED"}
			}
			ownedImage = &identity
		}
		if intent.CloneSourceID != "" {
			var id string
			var e error
			if intent.CloneSnapshotID != "" {
				snap, err := s.Store.OwnedArchiveChild(ctx, principal.Layer, source.UUID, "snapshot", intent.CloneSnapshotID)
				if err != nil {
					return "", state.PreDispatchError{Class: "OWNED_SNAPSHOT_UNVERIFIED"}
				}
				id, e = s.Native.PublishExactSnapshotImage(ctx, source.Name, source.UUID, r.ID, native.ArchiveChild{ID: snap.ID, Kind: "snapshot", CreatedAt: snap.CreatedAt})
			} else {
				id, e = s.Native.PublishExactBoxImage(ctx, source.Name, source.UUID, r.ID)
			}
			if e != nil {
				return id, preflightNative(e)
			}
			if e = s.Store.RecordClonePublicationAck(ctx, r.ID, id); e != nil {
				// Preserve the acknowledged child ID if its event transaction
				// failed; no target Create was sent.
				return id, state.VerificationUncertain{Class: "CLONE_PUBLICATION_ACK_UNVERIFIED"}
			}
			identity, e := s.Native.ObservePublishedImage(ctx, id, r.ID)
			if e != nil {
				return "", state.VerificationUncertain{Class: "CLONE_PUBLICATION_UNVERIFIED"}
			}
			if e = s.Store.RecordClonePublishedImage(ctx, r.ID, id, identity.Fingerprint); e != nil {
				return "", state.VerificationUncertain{Class: "CLONE_PUBLICATION_LEDGER_UNVERIFIED"}
			}
			ownedImage = &identity
		}
		id, e := s.Native.CreateScopedQuarantined(ctx, native.InstanceAction{Description: in.Description, OperationID: r.ID, Name: in.Name, CPU: in.CPU, MemoryMiB: in.MemoryMiB, DiskGiB: in.DiskGiB, Image: in.Image, OwnedImage: ownedImage, Start: start, Internet: internet, Nesting: in.Nesting, Options: in.InstanceOptions},
			func(b native.VerifiedStaticPeerBinding) (bool, error) {
				ok, e := s.Store.StageCreateBinding(ctx, r.ID, intent.Project, intent.Name, state.VerifiedCreateBinding(b))
				if ok && e == nil {
					reserved = state.VerifiedCreateBinding(b)
				}
				return ok, e
			}, s.Store.ReadScopedCreateAddressHolds)
		nativeID = id
		return id, preflightNative(e)
	}
	verify := func(ctx context.Context) error {
		unknown := state.VerificationUncertain{Class: "SCOPED_CREATE_NATIVE_OR_ROOT_UNVERIFIED"}
		op, e := s.Native.ObserveUntilFinal(ctx, nativeID)
		if api.StatusErrorCheck(e, http.StatusNotFound) {
			if e = s.Native.OriginalOperationInactive(ctx, nativeID); e != nil {
				return unknown
			}
		} else if e != nil || op == nil || op.StatusCode != api.Success {
			return unknown
		}
		receipt, e := install.NativeScopedLifecycleCall(ctx, r.ID, "CREATE")
		if e != nil {
			return unknown
		}
		acl, e := peerscope.ACLName(intent.Project, intent.Bridge, receipt.UUID)
		if e != nil {
			return unknown
		}
		reserved.ACL = acl
		if receipt.Project != intent.Project || receipt.Name != in.Name || receipt.NativeID != nativeID || receipt.Binding != reserved || receipt.Start != start || receipt.Internet != internet || receipt.BootAutostart != intent.BootAutostart {
			return unknown
		}
		if ownedImage != nil {
			if e = s.Native.VerifyCreatedImage(ctx, in.Name, receipt.UUID, r.ID, *ownedImage); e != nil {
				return unknown
			}
		}
		if start {
			id, e := s.Native.SetPower(ctx, in.Name, receipt.UUID, "start")
			if e != nil {
				return unknown
			}
			op, e := s.Native.ObserveUntilFinal(ctx, id)
			if api.StatusErrorCheck(e, http.StatusNotFound) {
				if e = s.Native.OriginalOperationInactive(ctx, id); e != nil {
					return unknown
				}
			} else if e != nil || op == nil || op.StatusCode != api.Success {
				return unknown
			}
			deadline := time.Now().Add(10 * time.Second)
			verified := false
			for time.Now().Before(deadline) && ctx.Err() == nil {
				b, e := s.Native.ObserveOriginalCreateStaticPeerBinding(ctx, in.Name, receipt.UUID, r.ID)
				if e == nil && state.VerifiedCreateBinding(b) == receipt.Binding {
					verified = true
					break
				}
				select {
				case <-ctx.Done():
					return unknown
				case <-time.After(350 * time.Millisecond):
				}
			}
			if !verified {
				return unknown
			}
		}
		for i := 0; i < 2; i++ {
			got, e := s.Native.ObserveCreatedByOperation(ctx, in.Name, r.ID)
			if e != nil || got.UUID != receipt.UUID || got.Internet != internet || !exactCreateNativeShape(got, in) || got.NativeOptions["boot.autostart"] != strconv.FormatBool(intent.BootAutostart) || start && got.NativeState != "Running" && got.NativeState != "Ready" || !start && got.NativeState != "Stopped" {
				return unknown
			}
			if ownedImage != nil {
				if e = s.Native.VerifyCreatedImage(ctx, in.Name, receipt.UUID, r.ID, *ownedImage); e != nil {
					return unknown
				}
			}
			b := receipt.Binding
			if e = s.Native.VerifyPinnedDeleteNIC(ctx, in.Name, receipt.UUID, b.Bridge, b.ACL, b.MAC, b.IPv4, b.IPv6); e != nil {
				return unknown
			}
		}
		if e = s.Store.FinalizeVerifiedScopedCreate(ctx, r.ID, intent.Project, in.Name, receipt.UUID, receipt.Binding); e != nil {
			return unknown
		}
		return state.ErrVerifiedCreateCommitted
	}
	r, err = s.submitNative(r, effect, verify)
	return &mcp.CallToolResult{}, r, err
}
