package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

// Expected metadata digest binds the exact writable state to the original
// before dispatch. No raw storage configuration is returned over MCP.
type volumeMetadataWitness struct {
	ParentConfig        api.ConfigMap
	ParentDescription   string
	SnapshotConfig      api.ConfigMap
	SnapshotDescription string
	SnapshotExpiry      string
}

func metadataExpiry(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func (w volumeMetadataWitness) digest() string {
	raw, _ := json.Marshal(w)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func volumeMetadata(c incus.InstanceServer, project string, volume VolumeIdentity, snap *VolumeSnapshotIdentity) (volumeMetadataWitness, *api.StorageVolume, *api.StorageVolumeSnapshot, string, error) {
	var w volumeMetadataWitness
	if volume.CreatedAt == "" {
		return w, nil, nil, "", ErrNotOwned
	}
	v, etag, err := exactVolume(c, project, volume)
	if err != nil {
		return w, nil, nil, "", err
	}
	if err = volumeAttachmentMatches(c, project, v, volume, nil); err != nil {
		return w, nil, nil, "", err
	}
	w.ParentConfig, w.ParentDescription = v.Config, v.Description
	if snap == nil {
		return w, v, nil, etag, nil
	}
	if snap.CreatedAt == "" {
		return w, nil, nil, "", ErrNotOwned
	}
	item, tag, err := readExactVolumeSnapshot(c, volume, *snap)
	if err != nil {
		return w, nil, nil, "", err
	}
	w.SnapshotConfig, w.SnapshotDescription, w.SnapshotExpiry = item.Config, item.Description, metadataExpiry(item.ExpiresAt)
	return w, v, item, tag, nil
}

// Only the description and optional future snapshot expiry may change.
// Prepare records the expected metadata hash before the synchronous SDK PUT.
func (r Reader) ChangeVolumeMetadata(ctx context.Context, volume VolumeIdentity, snap *VolumeSnapshotIdentity, description *string, expiry *time.Time, prepare func(string) error) error {
	if prepare == nil || description == nil && expiry == nil || description != nil && len(*description) > 512 || expiry != nil && (snap == nil || !expiry.After(time.Now()) || expiry.Nanosecond() != 0) {
		return ErrNativeUnsupported
	}
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	if snap != nil {
		if !c.HasExtension("storage_api_volume_snapshots") || expiry != nil && !c.HasExtension("custom_volume_snapshot_expiry") {
			return ErrNativeUnsupported
		}
		if err = archiveCapability(c, r.Project, "snapshot"); err != nil {
			return err
		}
	}
	w, v, item, etag, err := volumeMetadata(c, r.Project, volume, snap)
	if err != nil {
		return err
	}
	if etag == "" {
		return ErrNativeUnsupported
	}
	if snap == nil {
		put := v.Writable()
		put.Description = *description
		w.ParentDescription = *description
		if err = prepare(w.digest()); err != nil {
			return err
		}
		return c.UpdateStoragePoolVolume(volume.Pool, "custom", v.Name, put, etag)
	}
	put := item.Writable()
	if description != nil {
		put.Description = *description
		w.SnapshotDescription = *description
	}
	if expiry != nil {
		put.ExpiresAt = expiry
		w.SnapshotExpiry = metadataExpiry(expiry)
	}
	if err = prepare(w.digest()); err != nil {
		return err
	}
	return c.UpdateStoragePoolVolumeSnapshot(volume.Pool, "custom", v.Name, snap.name(), put, etag)
}

func (r Reader) VerifyVolumeMetadata(ctx context.Context, volume VolumeIdentity, snap *VolumeSnapshotIdentity, policy string) error {
	if !imageFingerprintPattern.MatchString(policy) {
		return ErrUnverified
	}
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	w, _, _, _, err := volumeMetadata(c, r.Project, volume, snap)
	if err != nil {
		return err
	}
	if w.digest() != policy {
		return ErrUnverified
	}
	return nil
}
