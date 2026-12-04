package control

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

type imageListInput struct {
	Mode    string `json:"mode"`
	ImageID string `json:"image_id,omitempty"`
	Alias   string `json:"alias,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type environmentImageView struct {
	*native.ImageObservation
	state.OwnedImage
	Available bool `json:"available"`
}

type imageListResult struct {
	TrackingID string                     `json:"tracking_id"`
	Images     []environmentImageView     `json:"images,omitempty"`
	Catalog    []native.ImageCatalogEntry `json:"catalog,omitempty"`
	NextCursor string                     `json:"next_cursor,omitempty"`
}

type imageApplyInput struct {
	CatalogAlias         string  `json:"catalog_alias,omitempty"`
	SourceFingerprint    string  `json:"source_fingerprint,omitempty"`
	Description          *string `json:"description,omitempty" jsonschema:"Publish only: description, up to 512 UTF-8 bytes."`
	ExpiresAt            string  `json:"expires_at,omitempty" jsonschema:"Publish only: RFC3339 expiry, whole seconds."`
	CompressionAlgorithm string  `json:"compression_algorithm,omitempty" jsonschema:"Publish only: gzip, or omit for native default."`
	ArtifactID           string  `json:"artifact_id,omitempty"`
	SnapshotID           string  `json:"snapshot_id,omitempty"`
	mutationBase
	Action      string  `json:"action"`
	SourceBoxID string  `json:"source_box_id,omitempty"`
	ImageID     string  `json:"image_id,omitempty"`
	Alias       *string `json:"alias,omitempty"`
}

type cloneBoxInput struct {
	SnapshotID string `json:"snapshot_id,omitempty"`
	createBoxInput
	SourceBoxID string `json:"source_box_id"`
}

type rebuildBoxInput struct {
	mutationBase
	BoxID   string `json:"box_id"`
	Image   string `json:"image,omitempty"`
	ImageID string `json:"image_id,omitempty"`
}

type environmentImageIntent struct {
	CatalogAlias      string `json:"catalog_alias,omitempty"`
	SourceFingerprint string `json:"source_fingerprint,omitempty"`
	native.ImagePublicationOptions
	ImportArtifactID string `json:"import_artifact_id,omitempty"`
	SnapshotID       string `json:"snapshot_id,omitempty"`
	SourceBoxID      string `json:"source_box_id,omitempty"`
	ImageID          string `json:"image_id,omitempty"`
	BoxID            string `json:"box_id,omitempty"`
	Image            string `json:"image,omitempty"`
	Alias            string `json:"alias,omitempty"`
}

func nativeImageIdentity(i state.OwnedImage) native.OwnedImageIdentity {
	return native.OwnedImageIdentity{PublicationID: i.ID, Fingerprint: i.Fingerprint}
}

// The same canonical admission is used for exact replay before native
// preflight and for the transactional resource reservation.
func (s *Service) admitEnvironment(ctx context.Context, req *mcp.CallToolRequest, action, key, boxID, resource, work, agent string, intent any, claims []string) (state.Receipt, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return state.Receipt{}, err
	}
	work, agent, err = boundedWorkLabels(req, work, agent)
	if err != nil {
		return state.Receipt{}, err
	}
	b, err := safeIntentJSON(action, intent)
	if err != nil {
		return state.Receipt{}, err
	}
	requestID, err := newTrackingID()
	if err != nil {
		return state.Receipt{}, err
	}
	return s.admitNetwork(ctx, state.Admission{
		Layer: principal.Layer, ActorID: principal.ActorID, TokenID: principal.TokenID, Key: key, Action: action,
		BoxUUID: boxID, Incarnation: boxID, ResourceKey: resource, ResourceKeys: claims,
		WorkRef: work, AgentRef: agent, SafeIntent: b, RequestID: requestID,
	})
}

func (s *Service) registerEnvironmentTools(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "image_list", Description: "List scoped local catalog aliases or durable owned private images; mode=catalog/owned/detail; detail accepts image_id or controller-local alias. The image_id is the verified publication original ID. No foreign or raw native properties.", Annotations: readToolAnnotations()}, s.listEnvironmentImages)
	addStrictTool(server, &mcp.Tool{Name: "image_apply", Description: "Publish an exact stopped Box root filesystem or owned snapshot privately (source_box_id, optional snapshot_id), import a sealed portable image or root-only instance backup artifact (action=import, artifact_id), promote a pinned local catalog image (action=promote, catalog_alias, source_fingerprint), export an owned native unified gzip or split SquashFS image to a sealed artifact (action=export, image_id), delete an owned image (image_id), or set/clear a controller-local alias (action=alias, image_id, alias; empty alias clears). Poll operation_get; verified publish/import/promote receipts include image_id. Image contents may include guest credentials.", Annotations: mutationAnnotations(true)}, s.applyEnvironmentImage)
	addStrictTool(server, &mcp.Tool{Name: "box_clone", Description: "Clone a stopped owned Box root filesystem or an owned snapshot (optional snapshot_id) into a fresh Box with independent identity, network and resource defaults. No attached volumes, snapshots or grants are inherited. The verified private intermediate image is retained under the original Operation ID. Guest filesystem identity and credentials are copied as data, not rewritten. Internet defaults to false.", Annotations: mutationAnnotations(true)},
		func(ctx context.Context, req *mcp.CallToolRequest, in cloneBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
			in.cloneSourceID = in.SourceBoxID
			in.cloneSnapshotID = in.SnapshotID
			return s.createEnvironmentBox(ctx, req, in.createBoxInput, true)
		})
	addStrictTool(server, &mcp.Tool{Name: "box_rebuild", Description: "Replace the root filesystem of an exact stopped Box from an owned image_id or a local catalog alias (image). Destructive: old root data is lost. Retains the Box UUID and independently verifies retained configuration and network binding. Does not delete snapshots or start the Box.", Annotations: mutationAnnotations(true)}, s.rebuildEnvironmentBox)
}

func (s *Service) listEnvironmentImages(ctx context.Context, req *mcp.CallToolRequest, in imageListInput) (*mcp.CallToolResult, imageListResult, error) {
	var out imageListResult
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return nil, out, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out.TrackingID, err = newTrackingID()
	if err != nil {
		return nil, out, err
	}
	switch in.Mode {
	case "catalog":
		if in.ImageID != "" || in.Alias != "" {
			return nil, out, state.ErrInvalid
		}
		out.Catalog, out.NextCursor, err = s.Native.ListLocalImageCatalog(ctx, in.Cursor, in.Limit)
	case "owned", "detail":
		var records []state.OwnedImage
		if in.Mode == "detail" {
			if (in.ImageID == "") == (in.Alias == "") || in.Cursor != "" || in.Limit != 0 {
				return nil, out, state.ErrInvalid
			}
			var image state.OwnedImage
			if in.Alias != "" {
				image, err = s.Store.OwnedImageByAlias(ctx, principal.Layer, in.Alias)
			} else {
				image, err = s.Store.OwnedImage(ctx, principal.Layer, in.ImageID)
			}
			records = []state.OwnedImage{image}
		} else {
			if in.ImageID != "" || in.Alias != "" {
				return nil, out, state.ErrInvalid
			}
			records, out.NextCursor, err = s.Store.ListOwnedImages(ctx, principal.Layer, in.Cursor, in.Limit)
		}
		if err != nil {
			return nil, out, err
		}
		out.Images = make([]environmentImageView, 0, len(records))
		if len(records) == 0 {
			break
		}
		session, e := s.Native.NewBoxObservationSession(ctx)
		if e != nil {
			return nil, out, e
		}
		for _, image := range records {
			obs, e := session.Image(nativeImageIdentity(image))
			if e != nil && !errors.Is(e, native.ErrNotOwned) {
				return nil, out, e
			}
			available := e == nil && (image.OriginalState == "SUCCEEDED" || image.OriginalState == "FAILED")
			view := environmentImageView{OwnedImage: image, Available: available}
			if available {
				view.ImageObservation = &obs
			}
			out.Images = append(out.Images, view)
		}
	default:
		return nil, out, state.ErrInvalid
	}
	if err != nil {
		return nil, out, err
	}
	return privateReadReply(ctx, s, principal.TokenID, out)
}

func (s *Service) applyEnvironmentImage(ctx context.Context, req *mcp.CallToolRequest, in imageApplyInput) (*mcp.CallToolResult, state.Receipt, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	if (in.Action != "promote" && (in.CatalogAlias != "" || in.SourceFingerprint != "")) || (in.Action != "import" && in.ArtifactID != "") {
		return nil, state.Receipt{}, state.ErrInvalid
	}
	options := native.ImagePublicationOptions{Description: in.Description, CompressionAlgorithm: in.CompressionAlgorithm}
	if in.ExpiresAt != "" {
		expiry, e := time.Parse(time.RFC3339, in.ExpiresAt)
		if e != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		expiry = expiry.UTC()
		options.ExpiresAt = &expiry
	}
	if !options.Valid() || in.Action != "publish" && (options.Description != nil || options.ExpiresAt != nil || options.CompressionAlgorithm != "") {
		return nil, state.Receipt{}, state.ErrInvalid
	}
	switch in.Action {
	case "import":
		if in.ArtifactID == "" || in.SourceBoxID != "" || in.SnapshotID != "" || in.ImageID != "" || in.Alias != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		r, err := s.admitEnvironment(ctx, req, "image_import", in.IdempotencyKey, "", "artifact:"+in.ArtifactID, in.WorkRef, in.AgentRef, environmentImageIntent{ImportArtifactID: in.ArtifactID}, []string{"artifact:" + in.ArtifactID})
		if err != nil {
			return nil, r, err
		}
		var nativeID string
		effect := func(ctx context.Context) (string, error) {
			obj, e := s.Store.Artifact(ctx, principal.Layer, in.ArtifactID)
			if e != nil {
				return "", state.PreDispatchError{Class: "OWNED_ARTIFACT_UNVERIFIED"}
			}
			f, e := s.Store.OpenArtifactForImport(ctx, principal.Layer, in.ArtifactID, r.ID)
			if e != nil {
				return "", state.PreDispatchError{Class: "OWNED_ARTIFACT_UNVERIFIED"}
			}
			defer f.Close()
			nativeID, e = s.publishArtifactImage(ctx, f, r.ID, obj)
			return nativeID, preflightNative(e)
		}
		verify := func(ctx context.Context) error {
			identity, e := s.Native.ObservePublishedImage(ctx, nativeID, r.ID)
			if e != nil {
				return e
			}
			if e = s.Store.FinalizePublishedImage(ctx, r.ID, nativeID, identity.Fingerprint); e != nil {
				return e
			}
			return state.ErrVerifiedImageCommitted
		}
		r, err = s.submitNative(r, effect, verify)
		return &mcp.CallToolResult{}, r, err
	case "promote":
		if !native.ValidCatalogPromotion(in.CatalogAlias, in.SourceFingerprint) || in.SnapshotID != "" || in.SourceBoxID != "" || in.ImageID != "" || in.Alias != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		r, err := s.admitEnvironment(ctx, req, "image_promote", in.IdempotencyKey, "", "image:catalog:"+in.SourceFingerprint, in.WorkRef, in.AgentRef, environmentImageIntent{CatalogAlias: in.CatalogAlias, SourceFingerprint: in.SourceFingerprint}, nil)
		if err != nil {
			return nil, r, err
		}
		var nativeID string
		effect := func(ctx context.Context) (string, error) {
			var e error
			nativeID, e = s.Native.PromoteLocalImage(ctx, in.CatalogAlias, in.SourceFingerprint, r.ID)
			if nativeID != "" {
				return nativeID, e
			}
			return "", preflightNative(e)
		}
		verify := func(ctx context.Context) error {
			identity, e := s.Native.ObservePublishedImage(ctx, nativeID, r.ID)
			if e != nil {
				return e
			}
			if identity.Fingerprint == in.SourceFingerprint {
				return state.ErrState
			}
			if e = s.Store.FinalizePublishedImage(ctx, r.ID, nativeID, identity.Fingerprint); e != nil {
				return e
			}
			return state.ErrVerifiedImageCommitted
		}
		r, err = s.submitNative(r, effect, verify)
		return &mcp.CallToolResult{}, r, err
	case "export":
		if in.SnapshotID != "" || in.SourceBoxID != "" || in.ImageID == "" || in.Alias != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		r, err := s.admitEnvironment(ctx, req, "image_export", in.IdempotencyKey, "", "image:"+in.ImageID, in.WorkRef, in.AgentRef, environmentImageIntent{ImageID: in.ImageID}, nil)
		if err != nil {
			return nil, r, err
		}
		if !r.Duplicate {
			var provenance state.ImageExportProvenance
			err = s.worker().SubmitImageExport(r.ID, func(ctx context.Context, writer io.WriteSeeker) (int64, error) {
				image, e := s.Store.OwnedImage(ctx, principal.Layer, in.ImageID)
				if e != nil {
					return 0, e
				}
				n, format, e := s.Native.ExportExactOwnedImage(ctx, nativeImageIdentity(image), writer)
				if e == nil {
					provenance = state.ImageExportProvenance{Format: format, SourceFingerprint: image.Fingerprint}
				}
				return n, e
			}, func(ctx context.Context, f io.ReadSeeker) (state.ImageExportProvenance, error) {
				return provenance, native.VerifyImageExport(ctx, f, provenance.Format, provenance.SourceFingerprint)
			})
		}
		return &mcp.CallToolResult{}, r, err
	case "publish":
		if in.SourceBoxID == "" || in.ImageID != "" || in.Alias != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		box, err := s.Store.EnvironmentBoxHistory(ctx, principal.Layer, in.SourceBoxID)
		if err != nil {
			return nil, state.Receipt{}, err
		}
		r, err := s.admitEnvironment(ctx, req, "image_publish", in.IdempotencyKey, box.UUID, "box:"+box.Name, in.WorkRef, in.AgentRef, environmentImageIntent{SourceBoxID: box.UUID, SnapshotID: in.SnapshotID, ImagePublicationOptions: options}, nil)
		if err != nil {
			return nil, r, err
		}
		var nativeID string
		effect := func(ctx context.Context) (string, error) {
			if err := s.verifyLifecyclePin(ctx, r.ID, box); err != nil {
				return "", state.PreDispatchError{Class: "LIFECYCLE_PIN_UNVERIFIED"}
			}
			var id string
			var err error
			if in.SnapshotID != "" {
				snap, e := s.Store.OwnedArchiveChild(ctx, principal.Layer, box.UUID, "snapshot", in.SnapshotID)
				if e != nil {
					return "", state.PreDispatchError{Class: "OWNED_SNAPSHOT_UNVERIFIED"}
				}
				id, err = s.Native.PublishExactSnapshotImageWithOptions(ctx, box.Name, box.UUID, r.ID, native.ArchiveChild{ID: snap.ID, Kind: "snapshot", CreatedAt: snap.CreatedAt}, options)
			} else {
				id, err = s.Native.PublishExactBoxImageWithOptions(ctx, box.Name, box.UUID, r.ID, options)
			}
			nativeID = id
			return id, preflightNative(err)
		}
		verify := func(ctx context.Context) error {
			identity, err := s.Native.ObservePublishedImageWithOptions(ctx, nativeID, r.ID, options)
			if err != nil {
				return err
			}
			if err = s.Store.FinalizePublishedImage(ctx, r.ID, nativeID, identity.Fingerprint); err != nil {
				return err
			}
			return state.ErrVerifiedImageCommitted
		}
		r, err = s.submitNative(r, effect, verify)
		return &mcp.CallToolResult{}, r, err
	case "alias":
		if in.SnapshotID != "" || in.SourceBoxID != "" || in.ImageID == "" || in.Alias == nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		r, err := s.admitEnvironment(ctx, req, "image_alias", in.IdempotencyKey, "", "image:"+in.ImageID, in.WorkRef, in.AgentRef, environmentImageIntent{ImageID: in.ImageID, Alias: *in.Alias}, nil)
		return &mcp.CallToolResult{}, r, err
	case "delete":
		if in.SnapshotID != "" || in.SourceBoxID != "" || in.ImageID == "" || in.Alias != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		r, err := s.admitEnvironment(ctx, req, "image_delete", in.IdempotencyKey, "", "image:"+in.ImageID, in.WorkRef, in.AgentRef, environmentImageIntent{ImageID: in.ImageID}, nil)
		if err != nil {
			return nil, r, err
		}
		var nativeID string
		var identity native.OwnedImageIdentity
		effect := func(ctx context.Context) (string, error) {
			image, err := s.Store.OwnedImage(ctx, principal.Layer, in.ImageID)
			if err != nil {
				return "", state.PreDispatchError{Class: "OWNED_IMAGE_UNVERIFIED"}
			}
			identity = nativeImageIdentity(image)
			id, err := s.Native.DeleteExactOwnedImage(ctx, identity)
			nativeID = id
			return id, preflightNative(err)
		}
		verify := func(ctx context.Context) error {
			return s.Native.VerifyOwnedImageAbsent(ctx, nativeID, identity)
		}
		r, err = s.submitNative(r, effect, verify)
		return &mcp.CallToolResult{}, r, err
	default:
		return nil, state.Receipt{}, state.ErrInvalid
	}
}

func (s *Service) rebuildEnvironmentBox(ctx context.Context, req *mcp.CallToolRequest, in rebuildBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	if in.BoxID == "" || (in.Image == "") == (in.ImageID == "") ||
		(in.Image != "" && (!native.ValidImageChoice(in.Image) || strings.HasPrefix(in.Image, "images:"))) {
		return nil, state.Receipt{}, state.ErrInvalid
	}
	box, err := s.Store.EnvironmentBoxHistory(ctx, principal.Layer, in.BoxID)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	var claims []string
	if in.ImageID != "" {
		claims = append(claims, "image:"+in.ImageID)
	}
	r, err := s.admitEnvironment(ctx, req, "box_rebuild", in.IdempotencyKey, box.UUID, "box:"+box.Name, in.WorkRef, in.AgentRef, environmentImageIntent{BoxID: box.UUID, ImageID: in.ImageID, Image: in.Image}, claims)
	if err != nil {
		return nil, r, err
	}
	var nativeID, policy string
	var choice native.PinnedImageChoice
	effect := func(ctx context.Context) (string, error) {
		if err := s.verifyLifecyclePin(ctx, r.ID, box); err != nil {
			return "", state.PreDispatchError{Class: "LIFECYCLE_PIN_UNVERIFIED"}
		}
		var err error
		policy, err = s.Native.PrepareRebuild(ctx, box.Name, box.UUID)
		if err != nil {
			return "", preflightNative(err)
		}
		if in.ImageID != "" {
			image, err := s.Store.OwnedImage(ctx, principal.Layer, in.ImageID)
			if err != nil {
				return "", state.PreDispatchError{Class: "OWNED_IMAGE_UNVERIFIED"}
			}
			identity := nativeImageIdentity(image)
			choice = native.PinnedImageChoice{Fingerprint: identity.Fingerprint, Owned: &identity}
		} else {
			choice, err = s.Native.PinLocalImage(ctx, strings.TrimPrefix(in.Image, "local:"))
			if err != nil {
				return "", preflightNative(err)
			}
		}
		if err = s.Store.RecordRebuildPreparation(ctx, r.ID, choice.Fingerprint, policy); err != nil {
			return "", state.PreDispatchError{Class: "REBUILD_PREPARATION_UNVERIFIED"}
		}
		id, err := s.Native.RebuildExactBoxFromImage(ctx, box.Name, box.UUID, policy, choice)
		nativeID = id
		return id, preflightNative(err)
	}
	verify := func(ctx context.Context) error {
		if err := s.Native.VerifyRebuiltBox(ctx, box.Name, box.UUID, nativeID, policy, choice); err != nil {
			return err
		}
		return s.verifyLifecyclePin(ctx, r.ID, box)
	}
	r, err = s.submitNative(r, effect, verify)
	return &mcp.CallToolResult{}, r, err
}

// Split re-publication is restricted to verified controller-produced native
// image exports. Uploaded artifacts still use the existing checked projector.
func (s *Service) publishArtifactImage(ctx context.Context, f io.ReadSeeker, id string, obj state.Artifact) (string, error) {
	if obj.Format == native.ImageFormatSplit {
		if obj.Kind != "image" || obj.SourceImageID == "" || obj.SourceFingerprint == "" {
			return "", native.ErrNativeUnsupported
		}
		return s.Native.PublishVerifiedSplitImage(ctx, f, id, obj.SourceFingerprint)
	}
	return s.Native.PublishPortableRootImage(ctx, f, id, obj.Kind)
}
