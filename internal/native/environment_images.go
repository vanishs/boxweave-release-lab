package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

const imagePublicationKey = "boxweave.publication"

var publicationIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var imageFingerprintPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// OwnedImageIdentity is the native half of an owned-image ledger record.
// The caller must supply it from the durable original, never from MCP input
// or an untrusted native property alone. A fingerprint is not an owner ID.
type OwnedImageIdentity struct {
	PublicationID string `json:"publication_id"`
	Fingerprint   string `json:"fingerprint"`
}

func (i OwnedImageIdentity) valid() bool {
	return publicationIDPattern.MatchString(i.PublicationID) && imageFingerprintPattern.MatchString(i.Fingerprint)
}

func (i OwnedImageIdentity) matches(image *api.Image) bool {
	return i.valid() && image != nil && image.Fingerprint == i.Fingerprint &&
		image.Type == "container" && !image.Public && !image.AutoUpdate &&
		image.Properties[imagePublicationKey] == i.PublicationID
}

func privateImageProject(c incus.InstanceServer, project string) error {
	p, _, err := c.GetProject(project)
	if err != nil {
		return err
	}
	if p == nil || p.Name != project || p.Config["features.images"] != "true" {
		return fmt.Errorf("independent project image namespace unavailable: %w", ErrNativeUnsupported)
	}
	return nil
}

func resolveOwnedImage(c incus.InstanceServer, project string, identity OwnedImageIdentity) (*api.Image, error) {
	if !identity.valid() {
		return nil, ErrNotOwned
	}
	if err := privateImageProject(c, project); err != nil {
		return nil, err
	}
	return readOwnedImage(c, identity)
}
func readOwnedImage(c incus.InstanceServer, identity OwnedImageIdentity) (*api.Image, error) {
	if !identity.valid() {
		return nil, ErrNotOwned
	}
	image, _, err := c.GetImage(identity.Fingerprint)
	if api.StatusErrorCheck(err, http.StatusNotFound) {
		return nil, ErrNotOwned
	}
	if err != nil {
		return nil, err
	}
	if !identity.matches(image) {
		return nil, ErrNotOwned
	}
	return image, nil
}

// ImagePublicationOptions applies only to native JSON publication, not image upload.
type ImagePublicationOptions struct {
	Description          *string    `json:"description,omitempty"`
	ExpiresAt            *time.Time `json:"expires_at,omitempty"`
	CompressionAlgorithm string     `json:"compression_algorithm,omitempty"`
}

func (o ImagePublicationOptions) Valid() bool {
	return (o.Description == nil || len(*o.Description) <= 512) &&
		(o.ExpiresAt == nil || o.ExpiresAt.After(time.Unix(0, 0)) && o.ExpiresAt.Nanosecond() == 0) &&
		(o.CompressionAlgorithm == "" || o.CompressionAlgorithm == "gzip")
}
func (o ImagePublicationOptions) matches(i *api.Image) bool {
	if !o.Valid() || i == nil {
		return false
	}
	desc, ok := i.Properties["description"]
	return (o.Description == nil || ok && desc == *o.Description || *o.Description == "" && desc == "") &&
		(o.ExpiresAt == nil || i.ExpiresAt.Equal(*o.ExpiresAt))
}

// PublishExactBoxImage dispatches a private image publication from a stopped
// exact Box. Higher layers must already hold its lifecycle claim and journal
// the publication ID. No alias is created and no unknown effect is retried.
func (r Reader) PublishExactBoxImage(ctx context.Context, name, uuid, publicationID string) (string, error) {
	return r.PublishExactBoxImageWithOptions(ctx, name, uuid, publicationID, ImagePublicationOptions{})
}
func (r Reader) PublishExactBoxImageWithOptions(ctx context.Context, name, uuid, publicationID string, options ImagePublicationOptions) (string, error) {
	return r.publishExactArchiveImage(ctx, name, uuid, publicationID, nil, options)
}
func (r Reader) PublishExactSnapshotImage(ctx context.Context, name, uuid, publicationID string, snapshot ArchiveChild) (string, error) {
	return r.PublishExactSnapshotImageWithOptions(ctx, name, uuid, publicationID, snapshot, ImagePublicationOptions{})
}
func (r Reader) PublishExactSnapshotImageWithOptions(ctx context.Context, name, uuid, publicationID string, snapshot ArchiveChild, options ImagePublicationOptions) (string, error) {
	if snapshot.Kind != "snapshot" || snapshot.CreatedAt == "" {
		return "", ErrNativeUnsupported
	}
	return r.publishExactArchiveImage(ctx, name, uuid, publicationID, &snapshot, options)
}
func (r Reader) publishExactArchiveImage(ctx context.Context, name, uuid, publicationID string, snapshot *ArchiveChild, options ImagePublicationOptions) (string, error) {

	if !options.Valid() || !publicationIDPattern.MatchString(publicationID) {
		return "", ErrNativeUnsupported
	}
	c, inst, etag, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return "", err
	}
	if inst.Status != "Stopped" || inst.Type != "container" {
		return "", ErrNativeUnsupported
	}
	if err := privateImageProject(c, r.Project); err != nil {
		return "", err
	}
	images, err := c.GetImages()
	if err != nil {
		return "", err
	}
	for _, image := range images {
		if image.Properties[imagePublicationKey] == publicationID {
			return "", ErrNotOwned
		}
	}
	fresh, freshETag, err := c.GetInstance(name)
	if err != nil {
		return "", err
	}
	if fresh == nil || fresh.Config["volatile.uuid"] != uuid ||
		(fresh.Project != "" && fresh.Project != r.Project) || freshETag != etag || fresh.Status != "Stopped" {
		return "", ErrNotOwned
	}
	source := &api.ImagesPostSource{Type: "instance", Name: name}
	if snapshot != nil {
		if _, e := readArchiveChild(c, name, *snapshot); e != nil {
			return "", e
		}
		source.Type = "snapshot"
		source.Name = name + "/" + snapshot.name()
	}
	put := api.ImagePut{Properties: map[string]string{imagePublicationKey: publicationID}}
	if options.Description != nil {
		put.Properties["description"] = *options.Description
	}
	if options.ExpiresAt != nil {
		put.ExpiresAt = *options.ExpiresAt
	}
	if options.CompressionAlgorithm != "" && !c.HasExtension("image_compression_algorithm") {
		return "", ErrNativeUnsupported
	}
	op, err := c.CreateImage(api.ImagesPost{
		ImagePut: put, CompressionAlgorithm: options.CompressionAlgorithm, Source: source,
	}, nil)
	if err != nil {
		return "", err
	}
	return environmentNativeID(op)
}

func environmentNativeID(op incus.Operation) (string, error) {
	if op == nil {
		return "", ErrUnverified
	}
	id := op.Get().ID
	if id == "" {
		return "", ErrUnverified
	}
	return id, nil
}

func publishedImageIdentity(final *api.Operation, nativeID, publicationID string) (OwnedImageIdentity, error) {
	if final == nil || nativeID == "" || final.ID != nativeID || final.StatusCode != api.Success {
		return OwnedImageIdentity{}, ErrUnverified
	}
	fingerprint, _ := final.Metadata["fingerprint"].(string)
	identity := OwnedImageIdentity{PublicationID: publicationID, Fingerprint: fingerprint}
	if !identity.valid() {
		return OwnedImageIdentity{}, ErrUnverified
	}
	return identity, nil
}

// ObservePublishedImage joins the exact original native receipt to the
// actual private image. It cannot adopt a cache entry based on a name or a
// caller-supplied fingerprint. Persist the returned identity atomically with
// successful original settlement before making it selectable.
func (r Reader) ObservePublishedImage(ctx context.Context, nativeID, publicationID string) (OwnedImageIdentity, error) {
	return r.ObservePublishedImageWithOptions(ctx, nativeID, publicationID, ImagePublicationOptions{})
}
func (r Reader) ObservePublishedImageWithOptions(ctx context.Context, nativeID, publicationID string, options ImagePublicationOptions) (OwnedImageIdentity, error) {
	final, err := r.ObserveUntilFinal(ctx, nativeID)
	if err != nil {
		return OwnedImageIdentity{}, err
	}
	identity, err := publishedImageIdentity(final, nativeID, publicationID)
	if err != nil {
		return OwnedImageIdentity{}, err
	}
	c, err := r.confined(ctx)
	if err != nil {
		return OwnedImageIdentity{}, err
	}
	image, err := resolveOwnedImage(c, r.Project, identity)
	if err != nil {
		return OwnedImageIdentity{}, err
	}
	if !options.matches(image) {
		return OwnedImageIdentity{}, ErrUnverified
	}
	return identity, nil
}

// DeleteExactOwnedImage accepts only a ledger-proven identity; the higher
// layer holds the image claim and verifies consumers before dispatch.
func (r Reader) DeleteExactOwnedImage(ctx context.Context, identity OwnedImageIdentity) (string, error) {
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	if _, err = resolveOwnedImage(c, r.Project, identity); err != nil {
		return "", err
	}
	op, err := c.DeleteImage(identity.Fingerprint)
	if err != nil {
		return "", err
	}
	return environmentNativeID(op)
}

// VerifyOwnedImageAbsent never treats a missing original native receipt as
// success. A same-fingerprint image still present is not a settled delete.
func (r Reader) VerifyOwnedImageAbsent(ctx context.Context, nativeID string, identity OwnedImageIdentity) error {
	if !identity.valid() {
		return ErrNotOwned
	}
	final, err := r.ObserveUntilFinal(ctx, nativeID)
	if err != nil {
		return err
	}
	if final == nil || final.ID != nativeID || final.StatusCode != api.Success {
		return ErrUnverified
	}
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	if err = privateImageProject(c, r.Project); err != nil {
		return err
	}
	_, _, err = c.GetImage(identity.Fingerprint)
	if api.StatusErrorCheck(err, http.StatusNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrUnverified
}

// PinnedImageChoice is resolved before admission and persisted with the
// original intent. A catalog alias must still refer to the same fingerprint;
// an owned image must retain its independent publication identity.
type PinnedImageChoice struct {
	CatalogAlias string              `json:"catalog_alias,omitempty"`
	Fingerprint  string              `json:"fingerprint"`
	Owned        *OwnedImageIdentity `json:"owned,omitempty"`
}

func (p PinnedImageChoice) valid() bool {
	if !imageFingerprintPattern.MatchString(p.Fingerprint) {
		return false
	}
	if p.Owned != nil {
		return p.CatalogAlias == "" && p.Owned.valid() && p.Owned.Fingerprint == p.Fingerprint
	}
	return validImageAlias(p.CatalogAlias)
}

// PinLocalImage is the operator-managed local-catalog path. Remote catalog
// acquisition is separate from an already pinned destructive rebuild.
func (r Reader) PinLocalImage(ctx context.Context, alias string) (PinnedImageChoice, error) {
	if !validImageAlias(alias) {
		return PinnedImageChoice{}, ErrNativeUnsupported
	}
	c, err := r.confined(ctx)
	if err != nil {
		return PinnedImageChoice{}, err
	}
	source, found, err := localImageSource(c, alias)
	if err != nil {
		return PinnedImageChoice{}, err
	}
	if !found || !imageFingerprintPattern.MatchString(source.Fingerprint) {
		return PinnedImageChoice{}, ErrNativeUnsupported
	}
	return PinnedImageChoice{CatalogAlias: alias, Fingerprint: source.Fingerprint}, nil
}

func resolvePinnedImage(c incus.InstanceServer, project string, choice PinnedImageChoice) (*api.Image, error) {
	if !choice.valid() {
		return nil, ErrNativeUnsupported
	}
	if choice.Owned != nil {
		return resolveOwnedImage(c, project, *choice.Owned)
	}
	source, found, err := localImageSource(c, choice.CatalogAlias)
	if err != nil {
		return nil, err
	}
	if !found || source.Fingerprint != choice.Fingerprint {
		return nil, ErrNotOwned
	}
	image, _, err := c.GetImage(choice.Fingerprint)
	if err != nil {
		return nil, err
	}
	if image == nil || image.Type != "container" || image.Fingerprint != choice.Fingerprint {
		return nil, ErrNotOwned
	}
	return image, nil
}

// Only keys deliberately reset by Incus rebuildCommon or deferred by
// CreateInstanceFromImage/DeferTemplateApply are excluded. The
// exact UUID, create marker, all policy/device configuration and effective
// profile data stay in the digest; unexpected drift cannot be called success.
func rebuildStableConfig(config api.ConfigMap) api.ConfigMap {
	out := api.ConfigMap{}
	for key, value := range config {
		if strings.HasPrefix(key, "image.") {
			continue
		}
		switch key {
		case "volatile.base_image", "volatile.uuid.generation", "volatile.idmap.next", "volatile.last_state.idmap", "volatile.apply_template":
			continue
		}
		out[key] = value
	}
	return out
}

func rebuildPolicyDigest(inst *api.Instance) string {
	if inst == nil {
		return ""
	}
	writable := inst.InstancePut
	writable.Config = rebuildStableConfig(writable.Config)
	raw, err := json.Marshal(struct {
		Name, Project, Type string
		Put                 api.InstancePut
		ExpandedConfig      api.ConfigMap
		ExpandedDevices     api.DevicesMap
	}{inst.Name, inst.Project, inst.Type, writable, rebuildStableConfig(inst.ExpandedConfig), inst.ExpandedDevices})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// PrepareRebuild captures a secret-free policy digest for the original
// durable intent. The operation must later recheck it under a lifecycle lock.
func (r Reader) PrepareRebuild(ctx context.Context, name, uuid string) (string, error) {
	_, inst, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return "", err
	}
	if inst.Type != "container" || inst.Status != "Stopped" || inst.Stateful {
		return "", ErrNativeUnsupported
	}
	if !nicPrivate(inst.ExpandedDevices) {
		return "", ErrUnsafeNetwork
	}
	digest := rebuildPolicyDigest(inst)
	if digest == "" {
		return "", ErrUnverified
	}
	return digest, nil
}

// RebuildExactBoxFromImage replaces only the root filesystem of an exact
// stopped Box. It never starts the Box, deletes snapshots, or substitutes
// delete/create. The caller must persist the original choice and digest.
func (r Reader) RebuildExactBoxFromImage(ctx context.Context, name, uuid, policyDigest string, choice PinnedImageChoice) (string, error) {
	c, inst, etag, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return "", err
	}
	if !c.HasExtension("instances_rebuild") || inst.Type != "container" || inst.Status != "Stopped" || inst.Stateful {
		return "", ErrNativeUnsupported
	}
	if !nicPrivate(inst.ExpandedDevices) {
		return "", ErrUnsafeNetwork
	}
	if !imageFingerprintPattern.MatchString(policyDigest) || rebuildPolicyDigest(inst) != policyDigest {
		return "", ErrNotOwned
	}
	snapshots, err := c.GetInstanceSnapshotNames(name)
	if err != nil {
		return "", err
	}
	if len(snapshots) != 0 {
		// Native storage DeleteInstance refuses when volume snapshots exist.
		return "", fmt.Errorf("rebuild conflicts with existing snapshots: %w", ErrNativeDependents)
	}
	image, err := resolvePinnedImage(c, r.Project, choice)
	if err != nil {
		return "", err
	}
	// OCI rebuild explicitly refreshes image-derived policy, unlike the
	// normal Incus container image path. No silent policy substitution.
	if image.Properties["type"] == "oci" || inst.Config["image.type"] == "oci" {
		return "", fmt.Errorf("OCI rebuild may change instance configuration: %w", ErrNativeUnsupported)
	}
	fresh, freshETag, err := c.GetInstance(name)
	if err != nil {
		return "", err
	}
	if fresh == nil || fresh.Config["volatile.uuid"] != uuid || freshETag != etag ||
		fresh.Status != "Stopped" || rebuildPolicyDigest(fresh) != policyDigest {
		return "", ErrNotOwned
	}
	op, err := c.RebuildInstance(name, api.InstanceRebuildPost{
		Source: api.InstanceSource{Type: "image", Fingerprint: choice.Fingerprint},
	})
	if err != nil {
		return "", err
	}
	return environmentNativeID(op)
}

// VerifyRebuiltBox requires the original native success AND exact independent
// policy/base image postread. Same base image alone never proves a rebuild.
func (r Reader) VerifyRebuiltBox(ctx context.Context, name, uuid, nativeID, policyDigest string, choice PinnedImageChoice) error {
	if !choice.valid() || !imageFingerprintPattern.MatchString(policyDigest) {
		return ErrNativeUnsupported
	}
	final, err := r.ObserveUntilFinal(ctx, nativeID)
	if err != nil {
		return err
	}
	if final == nil || final.ID != nativeID || final.StatusCode != api.Success {
		return ErrUnverified
	}
	_, actual, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return err
	}
	if actual.Status != "Stopped" || actual.Config["volatile.base_image"] != choice.Fingerprint ||
		rebuildPolicyDigest(actual) != policyDigest || !nicPrivate(actual.ExpandedDevices) {
		return ErrUnverified
	}
	return nil
}

// ImageCatalogEntry is a local, operator-provided alias, not an owned image
// or authorization to mutate a cache entry.
// ImageMetadata is the allowlisted projection of the exact native image.
type ImageMetadata struct {
	Public      *bool      `json:"public,omitempty"`
	AutoUpdate  *bool      `json:"auto_update,omitempty"`
	Cached      *bool      `json:"cached,omitempty"`
	Description *string    `json:"description,omitempty"`
	Type        string     `json:"type,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UploadedAt  *time.Time `json:"uploaded_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

func optionalNativeTime(t time.Time) *time.Time {
	if t.IsZero() || !t.After(time.Unix(0, 0)) {
		return nil
	}
	v := t.UTC()
	return &v
}
func imageMetadata(i *api.Image) ImageMetadata {
	out := ImageMetadata{Type: i.Type, Public: &i.Public, AutoUpdate: &i.AutoUpdate, Cached: &i.Cached, CreatedAt: optionalNativeTime(i.CreatedAt), UploadedAt: optionalNativeTime(i.UploadedAt), LastUsedAt: optionalNativeTime(i.LastUsedAt), ExpiresAt: optionalNativeTime(i.ExpiresAt)}
	if d, ok := i.Properties["description"]; ok {
		out.Description = &d
	}
	return out
}

type ImageObservation struct {
	ImageMetadata
	SizeBytes    *int64 `json:"size_bytes,omitempty"`
	Architecture string `json:"architecture,omitempty"`
}

func (r Reader) ObserveOwnedImage(ctx context.Context, identity OwnedImageIdentity) (ImageObservation, error) {
	c, err := r.confined(ctx)
	if err != nil {
		return ImageObservation{}, err
	}
	i, err := resolveOwnedImage(c, r.Project, identity)
	if err != nil {
		return ImageObservation{}, err
	}
	return observedImage(i), nil
}
func observedImage(i *api.Image) ImageObservation {
	out := ImageObservation{ImageMetadata: imageMetadata(i), Architecture: i.Architecture}
	if i.Size > 0 {
		out.SizeBytes = &i.Size
	}
	return out
}

type ImageCatalogEntry struct {
	ImageMetadata
	Alias        string `json:"alias"`
	Fingerprint  string `json:"fingerprint"`
	Size         int64  `json:"size_bytes"`
	Architecture string `json:"architecture"`
}

func (r Reader) ListLocalImageCatalog(ctx context.Context, after string, limit int) ([]ImageCatalogEntry, string, error) {
	if limit < 0 || limit > 50 || (after != "" && !validImageAlias(after)) {
		return nil, "", ErrNativeUnsupported
	}
	if limit == 0 {
		limit = 20
	}
	c, err := r.confined(ctx)
	if err != nil {
		return nil, "", err
	}
	aliases, err := c.GetImageAliases()
	if err != nil {
		return nil, "", err
	}
	images, err := c.GetImages()
	if err != nil {
		return nil, "", err
	}
	byFingerprint := make(map[string]api.Image, len(images))
	for _, image := range images {
		if image.Type == "container" && imageFingerprintPattern.MatchString(image.Fingerprint) && image.Properties[imagePublicationKey] == "" {
			byFingerprint[image.Fingerprint] = image
		}
	}
	slices.SortFunc(aliases, func(a, b api.ImageAliasesEntry) int { return strings.Compare(a.Name, b.Name) })
	out := make([]ImageCatalogEntry, 0, limit)
	next := ""
	for _, alias := range aliases {
		image, ok := byFingerprint[alias.Target]
		if !ok || !validImageAlias(alias.Name) || alias.Name <= after {
			continue
		}
		if len(out) == limit {
			next = out[len(out)-1].Alias
			break
		}
		out = append(out, ImageCatalogEntry{ImageMetadata: imageMetadata(&image), Alias: alias.Name, Fingerprint: image.Fingerprint, Size: image.Size, Architecture: image.Architecture})
	}
	return out, next, nil
}

// VerifyOwnedImage checks the native counterpart of a ledger-owned resource.
func (r Reader) VerifyOwnedImage(ctx context.Context, identity OwnedImageIdentity) error {
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	_, err = resolveOwnedImage(c, r.Project, identity)
	return err
}

// VerifyCreatedImage independently checks the target's original marker and
// base fingerprint. The caller separately verifies the complete network
// binding and target resource configuration.
func (r Reader) VerifyCreatedImage(ctx context.Context, name, uuid, original string, image OwnedImageIdentity) error {
	c, inst, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return err
	}
	if inst.Config[createOperationKey] != original || inst.Config["volatile.base_image"] != image.Fingerprint {
		return ErrUnverified
	}
	_, err = resolveOwnedImage(c, r.Project, image)
	return err
}
