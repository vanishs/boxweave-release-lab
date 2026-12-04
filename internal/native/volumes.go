package native

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/lxc/incus/v7/shared/units"
)

const managedVolumeKey = "user.boxweave.volume"

type VolumeIdentity struct {
	ID        string
	Pool      string
	CreatedAt string
}

type VolumeAttachment struct {
	BoxID, Name, Path string
	ReadOnly          bool
}

type VolumeObservation struct {
	Type                string                       `json:"type,omitempty"`
	ConfiguredSizeBytes *int64                       `json:"configured_size_bytes,omitempty"`
	AttachmentState     string                       `json:"attachment_state,omitempty"`
	Description         *string                      `json:"description,omitempty"`
	ContentType         string                       `json:"content_type,omitempty"`
	Size                string                       `json:"configured_size,omitempty"`
	Usage               *api.StorageVolumeStateUsage `json:"usage,omitempty"`
	UsageStatus         string                       `json:"usage_status"`
	Available           bool                         `json:"available"`
}

func volumeNativeName(id string) string { return "bw-vol-" + id }

func validVolumeIdentity(v VolumeIdentity) bool {
	if !publicationIDPattern.MatchString(v.ID) || !safeName.MatchString(v.Pool) {
		return false
	}
	if v.CreatedAt != "" {
		_, err := time.Parse(time.RFC3339Nano, v.CreatedAt)
		return err == nil
	}
	return true
}

func volumeNamespace(c incus.InstanceServer, project string) error {
	p, _, err := c.GetProject(project)
	if err != nil {
		return err
	}
	if p == nil || p.Name != project || p.Config["features.storage.volumes"] != "true" {
		return fmt.Errorf("independent storage volume namespace unavailable: %w", ErrNativeUnsupported)
	}
	return nil
}

func (r Reader) VolumePool(ctx context.Context) (string, error) {
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	if err = volumeNamespace(c, r.Project); err != nil {
		return "", err
	}
	profile, _, err := c.GetProfile("default")
	if err != nil {
		return "", err
	}
	for _, d := range profile.Devices {
		if d["type"] == "disk" && d["path"] == "/" && safeName.MatchString(d["pool"]) {
			pool, _, err := c.GetStoragePool(d["pool"])
			if err != nil {
				return "", err
			}
			if StoragePoolReady(pool) {
				return d["pool"], nil
			}
		}
	}
	return "", ErrNativeUnsupported
}

func exactVolume(c incus.InstanceServer, project string, identity VolumeIdentity) (*api.StorageVolume, string, error) {
	if !validVolumeIdentity(identity) {
		return nil, "", ErrNotOwned
	}
	if err := volumeNamespace(c, project); err != nil {
		return nil, "", err
	}
	return readExactVolume(c, project, identity)
}
func readExactVolume(c incus.InstanceServer, project string, identity VolumeIdentity) (*api.StorageVolume, string, error) {
	if !validVolumeIdentity(identity) {
		return nil, "", ErrNotOwned
	}
	v, etag, err := c.GetStoragePoolVolume(identity.Pool, "custom", volumeNativeName(identity.ID))
	if api.StatusErrorCheck(err, http.StatusNotFound) {
		return nil, "", ErrNotOwned
	}
	if err != nil {
		return nil, "", err
	}
	if v == nil || v.Name != volumeNativeName(identity.ID) || v.Project != project || v.Type != "custom" ||
		v.ContentType != "filesystem" || v.Config[managedVolumeKey] != identity.ID ||
		v.Config["dependent"] == "true" || v.Config["migration.follow_instance"] == "true" ||
		(identity.CreatedAt != "" && v.CreatedAt.UTC().Format(time.RFC3339Nano) != identity.CreatedAt) {
		return nil, "", ErrNotOwned
	}
	return v, etag, nil
}

func volumeDisk(identity VolumeIdentity, attachment VolumeAttachment) map[string]string {
	disk := map[string]string{"type": "disk", "pool": identity.Pool, "source": volumeNativeName(identity.ID), "path": attachment.Path}
	if attachment.ReadOnly {
		disk["readonly"] = "true"
	}
	return disk
}

func SafeVolumeMountPath(p string) bool {
	return SafeGuestFilePath(p) && !strings.ContainsAny(p, "\t")
}

// Compare UsedBy to the exact expected owned Box and the derived device,
// not to a caller-controlled name. Unknown/profile/snapshot use is refused.
func volumeAttachmentMatches(c incus.InstanceServer, project string, v *api.StorageVolume, identity VolumeIdentity, expected *VolumeAttachment) error {
	if expected == nil {
		if len(v.UsedBy) != 0 {
			return ErrNativeDependents
		}
		return nil
	}
	if len(v.UsedBy) != 1 || !safeName.MatchString(expected.Name) || !SafeVolumeMountPath(expected.Path) {
		return ErrNativeDependents
	}
	u, err := url.Parse(v.UsedBy[0])
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != "/1.0/instances/"+expected.Name ||
		(u.Query().Get("project") != "" && u.Query().Get("project") != project) {
		return ErrNativeDependents
	}
	inst, _, err := c.GetInstance(expected.Name)
	if err != nil {
		return err
	}
	device := volumeNativeName(identity.ID)
	want := volumeDisk(identity, *expected)
	if inst == nil || inst.Config["volatile.uuid"] != expected.BoxID || (inst.Project != "" && inst.Project != project) ||
		!maps.Equal(inst.Devices[device], want) || !maps.Equal(inst.ExpandedDevices[device], want) {
		return ErrNotOwned
	}
	return nil
}

func volumeSizeMatches(value string, gib int64) bool {
	bytes, err := units.ParseByteSizeString(value)
	return err == nil && gib > 0 && bytes == gib*1024*1024*1024
}

func (r Reader) ObserveVolume(ctx context.Context, identity VolumeIdentity, expected *VolumeAttachment, usage bool) (VolumeObservation, error) {
	out := VolumeObservation{AttachmentState: "unverified"}
	c, err := r.confined(ctx)
	if err != nil {
		return out, err
	}
	return observeVolume(c, r.Project, identity, expected, usage)
}
func observeVolume(c incus.InstanceServer, project string, identity VolumeIdentity, expected *VolumeAttachment, usage bool) (VolumeObservation, error) {
	out := VolumeObservation{AttachmentState: "unverified"}
	v, _, err := exactVolume(c, project, identity)
	if err != nil {
		return out, err
	}
	return observedVolume(c, project, v, identity, expected, usage)
}
func observedVolume(c incus.InstanceServer, project string, v *api.StorageVolume, identity VolumeIdentity, expected *VolumeAttachment, usage bool) (VolumeObservation, error) {
	out := VolumeObservation{AttachmentState: "unverified"}
	if err := volumeAttachmentMatches(c, project, v, identity, expected); err != nil {
		return out, err
	}
	out.Available, out.Size, out.UsageStatus = true, v.Config["size"], "not_requested"
	out.Description, out.ContentType = &v.Description, v.ContentType
	out.Type = v.Type
	if n, e := units.ParseByteSizeString(out.Size); e == nil && n > 0 {
		out.ConfiguredSizeBytes = &n
	}
	out.AttachmentState = "detached"
	if expected != nil {
		out.AttachmentState = "attached"
	}
	if usage {
		out.UsageStatus = "unavailable"
		if c.HasExtension("storage_volume_state") {
			s, e := c.GetStoragePoolVolumeState(identity.Pool, "custom", v.Name)
			if e == nil && s != nil && s.Usage != nil {
				out.Usage, out.UsageStatus = s.Usage, "native_reported"
			}
		}
	}
	return out, nil
}

func volumeMustBeAbsent(c incus.InstanceServer, identity VolumeIdentity) error {
	_, _, err := c.GetStoragePoolVolume(identity.Pool, "custom", volumeNativeName(identity.ID))
	if api.StatusErrorCheck(err, http.StatusNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrNotOwned
}

func (r Reader) CreateVolume(ctx context.Context, identity VolumeIdentity, size int64) error {
	return r.CreateVolumeWithDescription(ctx, identity, size, nil)
}
func (r Reader) CreateVolumeWithDescription(ctx context.Context, identity VolumeIdentity, size int64, description *string) error {
	desc := ""
	if description != nil {
		if len(*description) > 512 {
			return ErrNativeUnsupported
		}
		desc = *description
	}
	if !validVolumeIdentity(identity) || identity.CreatedAt != "" || size < 1 || size > 2048 {
		return ErrNativeUnsupported
	}
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	if err = volumeNamespace(c, r.Project); err != nil {
		return err
	}
	if err = volumeMustBeAbsent(c, identity); err != nil {
		return err
	}
	return c.CreateStoragePoolVolume(identity.Pool, api.StorageVolumesPost{
		Name: volumeNativeName(identity.ID), Type: "custom", ContentType: "filesystem",
		StorageVolumePut: api.StorageVolumePut{Description: desc, Config: api.ConfigMap{managedVolumeKey: identity.ID, "size": fmt.Sprintf("%dGiB", size)}},
	})
}

func (r Reader) CopyVolume(ctx context.Context, source, target VolumeIdentity) (string, error) {
	return r.CopyVolumeWithDescription(ctx, source, target, nil)
}
func (r Reader) CopyVolumeWithDescription(ctx context.Context, source, target VolumeIdentity, description *string) (string, error) {
	desc := "BoxWeave independent filesystem volume"
	if description != nil {
		if len(*description) > 512 {
			return "", ErrNativeUnsupported
		}
		desc = *description
	}
	if !validVolumeIdentity(target) || target.CreatedAt != "" || source.Pool != target.Pool || source.ID == target.ID {
		return "", ErrNativeUnsupported
	}
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	v, _, err := exactVolume(c, r.Project, source)
	if err != nil {
		return "", err
	}
	if err = volumeAttachmentMatches(c, r.Project, v, source, nil); err != nil {
		return "", err
	}
	if err = volumeMustBeAbsent(c, target); err != nil {
		return "", err
	}
	// The SDK builds its target config from the passed StorageVolume;
	// supply a fresh ownership marker, not the source marker or snapshots.
	config := api.ConfigMap{managedVolumeKey: target.ID}
	for _, key := range []string{"size", "volatile.idmap.last", "volatile.idmap.next", "security.shifted", "security.unmapped"} {
		if value := v.Config[key]; value != "" {
			config[key] = value
		}
	}
	v.Config, v.Description = config, desc
	remote, err := c.CopyStoragePoolVolume(target.Pool, c, source.Pool, *v, &incus.StoragePoolVolumeCopyArgs{Name: volumeNativeName(target.ID), VolumeOnly: true})
	if err != nil {
		return "", err
	}
	if remote == nil {
		return "", ErrUnverified
	}
	op, err := remote.GetTarget()
	if err != nil {
		return "", err
	}
	if op == nil || op.ID == "" {
		return "", ErrUnverified
	}
	return op.ID, nil
}

// FinalizeCopiedVolumeDescription runs only within the live original copy's
// verification phase, after terminal native success. Recovery remains read-only.
func (r Reader) FinalizeCopiedVolumeDescription(ctx context.Context, target VolumeIdentity, nativeID string, description *string) (string, error) {
	return r.finalizeCopiedVolume(ctx, target, nativeID, description, nil)
}
func (r Reader) FinalizeCopiedVolume(ctx context.Context, target VolumeIdentity, nativeID string, description *string, copiedSize string) (string, error) {
	return r.finalizeCopiedVolume(ctx, target, nativeID, description, &copiedSize)
}
func (r Reader) finalizeCopiedVolume(ctx context.Context, target VolumeIdentity, nativeID string, description *string, copiedSize *string) (string, error) {
	if nativeID == "" || target.CreatedAt != "" || description != nil && len(*description) > 512 {
		return "", ErrUnverified
	}
	final, err := r.ObserveUntilFinal(ctx, nativeID)
	if err != nil {
		return "", err
	}
	if final == nil || final.ID != nativeID || final.StatusCode != api.Success {
		return "", ErrUnverified
	}
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	v, etag, err := exactVolume(c, r.Project, target)
	if err != nil {
		return "", err
	}
	if v.CreatedAt.IsZero() || len(v.UsedBy) != 0 || copiedSize != nil && v.Config["size"] != *copiedSize {
		return "", ErrUnverified
	}
	target.CreatedAt = v.CreatedAt.UTC().Format(time.RFC3339Nano)
	if description != nil {
		if err = correctCopiedVolumeDescription(c, r.Project, target, v, etag, *description); err != nil {
			return "", err
		}
	}
	return target.CreatedAt, nil
}

func finalizeCopiedVolumeDescription(c incus.InstanceServer, project string, target VolumeIdentity, description string) error {
	v, etag, err := exactVolume(c, project, target)
	if err != nil {
		return err
	}
	if err = volumeAttachmentMatches(c, project, v, target, nil); err != nil {
		return err
	}
	return correctCopiedVolumeDescription(c, project, target, v, etag, description)
}
func correctCopiedVolumeDescription(c incus.InstanceServer, project string, target VolumeIdentity, v *api.StorageVolume, etag, description string) error {
	if v.Description == description {
		return nil
	}
	if etag == "" {
		return ErrUnverified
	}
	// Incus local copy may inherit the source description when the requested
	// description is empty. Correct only the exact new independent volume.
	created := v.CreatedAt.UTC().Format(time.RFC3339Nano)
	if v.CreatedAt.IsZero() {
		return ErrUnverified
	}
	put := v.Writable()
	put.Description = description
	if err := c.UpdateStoragePoolVolume(target.Pool, "custom", v.Name, put, etag); err != nil {
		return err
	}
	target.CreatedAt = created
	after, _, err := exactVolume(c, project, target)
	if err != nil {
		return err
	}
	if after.Description != description || len(after.UsedBy) != 0 || !maps.Equal(after.Config, v.Config) {
		return ErrUnverified
	}
	return nil
}

func (r Reader) VerifyNewVolume(ctx context.Context, target VolumeIdentity, nativeID string, size int64) (string, error) {
	return r.VerifyNewVolumeWithDescription(ctx, target, nativeID, size, nil)
}
func (r Reader) VerifyNewVolumeWithDescription(ctx context.Context, target VolumeIdentity, nativeID string, size int64, description *string) (string, error) {
	if nativeID != "" {
		final, err := r.ObserveUntilFinal(ctx, nativeID)
		if err != nil {
			return "", err
		}
		if final == nil || final.ID != nativeID || final.StatusCode != api.Success {
			return "", ErrUnverified
		}
	}
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	v, _, err := exactVolume(c, r.Project, target)
	if err != nil {
		return "", err
	}
	if description != nil && v.Description != *description || len(v.UsedBy) != 0 || (size != 0 && !volumeSizeMatches(v.Config["size"], size)) {
		return "", ErrUnverified
	}
	return v.CreatedAt.UTC().Format(time.RFC3339Nano), nil
}

func (r Reader) ResizeVolume(ctx context.Context, identity VolumeIdentity, size int64) error {
	if size < 1 || size > 2048 {
		return ErrNativeUnsupported
	}
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	v, etag, err := exactVolume(c, r.Project, identity)
	if err != nil {
		return err
	}
	if err = volumeAttachmentMatches(c, r.Project, v, identity, nil); err != nil {
		return err
	}
	old, err := units.ParseByteSizeString(v.Config["size"])
	if err != nil || old <= 0 || size*1024*1024*1024 <= old {
		return ErrNativeUnsupported
	}
	put := v.Writable()
	put.Config["size"] = fmt.Sprintf("%dGiB", size)
	return c.UpdateStoragePoolVolume(identity.Pool, "custom", v.Name, put, etag)
}

func (r Reader) VerifyVolumeSize(ctx context.Context, identity VolumeIdentity, size int64) error {
	obs, err := r.ObserveVolume(ctx, identity, nil, false)
	if err != nil {
		return err
	}
	if !volumeSizeMatches(obs.Size, size) {
		return ErrUnverified
	}
	return nil
}

func (r Reader) DeleteVolume(ctx context.Context, identity VolumeIdentity) error {
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	v, _, err := exactVolume(c, r.Project, identity)
	if err != nil {
		return err
	}
	if err = volumeAttachmentMatches(c, r.Project, v, identity, nil); err != nil {
		return err
	}
	snapshots, err := c.GetStoragePoolVolumeSnapshotNames(identity.Pool, "custom", v.Name)
	if err != nil {
		return err
	}
	if len(snapshots) != 0 {
		return ErrNativeDependents
	}
	return c.DeleteStoragePoolVolume(identity.Pool, "custom", v.Name)
}

func (r Reader) VerifyVolumeAbsent(ctx context.Context, identity VolumeIdentity) error {
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	if err = volumeNamespace(c, r.Project); err != nil {
		return err
	}
	return volumeMustBeAbsent(c, identity)
}

// The policy digest removes only the one managed device and its volatile
// per-device runtime keys. Other device/config changes are not accepted.
func volumeAttachmentDigest(inst *api.Instance, device string) string {
	if inst == nil {
		return ""
	}
	x := *inst
	x.Devices = maps.Clone(inst.Devices)
	x.ExpandedDevices = maps.Clone(inst.ExpandedDevices)
	x.Config = maps.Clone(inst.Config)
	x.ExpandedConfig = maps.Clone(inst.ExpandedConfig)
	delete(x.Devices, device)
	delete(x.ExpandedDevices, device)
	for _, config := range []api.ConfigMap{x.Config, x.ExpandedConfig} {
		for k := range config {
			if strings.HasPrefix(k, "volatile."+device+".") {
				delete(config, k)
			}
		}
	}
	return rebuildPolicyDigest(&x)
}

func (r Reader) PrepareVolumeAttachment(ctx context.Context, identity VolumeIdentity, box VolumeAttachment, prior *VolumeAttachment) (string, error) {
	c, inst, _, err := r.confinedExactBox(ctx, box.Name, box.BoxID)
	if err != nil {
		return "", err
	}
	if inst.Type != "container" || (inst.Status != "Stopped" && inst.Status != "Running") || !nicPrivate(inst.ExpandedDevices) {
		return "", ErrNativeUnsupported
	}
	v, _, err := exactVolume(c, r.Project, identity)
	if err != nil {
		return "", err
	}
	if err = volumeAttachmentMatches(c, r.Project, v, identity, prior); err != nil {
		return "", err
	}
	device := volumeNativeName(identity.ID)
	if prior == nil {
		if !SafeVolumeMountPath(box.Path) || inst.ExpandedDevices[device] != nil {
			return "", ErrNativeUnsupported
		}
		for _, d := range inst.ExpandedDevices {
			p := d["path"]
			if d["type"] == "disk" && p != "" && p != "/" && (p == box.Path || strings.HasPrefix(p, box.Path+"/") || strings.HasPrefix(box.Path, p+"/")) {
				return "", ErrNativeDependents
			}
		}
	}
	return volumeAttachmentDigest(inst, device), nil
}

func (r Reader) ChangeVolumeAttachment(ctx context.Context, identity VolumeIdentity, box VolumeAttachment, prior *VolumeAttachment, policy string) (string, error) {
	checked, err := r.PrepareVolumeAttachment(ctx, identity, box, prior)
	if err != nil {
		return "", err
	}
	if policy == "" || checked != policy {
		return "", ErrNotOwned
	}
	c, inst, etag, err := r.confinedExactBox(ctx, box.Name, box.BoxID)
	if err != nil {
		return "", err
	}
	device := volumeNativeName(identity.ID)
	if volumeAttachmentDigest(inst, device) != policy || (prior == nil && inst.ExpandedDevices[device] != nil) ||
		(prior != nil && !maps.Equal(inst.Devices[device], volumeDisk(identity, *prior))) {
		return "", ErrNotOwned
	}
	put := inst.Writable()
	put.Devices = maps.Clone(inst.Devices)
	if put.Devices == nil {
		put.Devices = api.DevicesMap{}
	}
	if prior == nil {
		put.Devices[device] = volumeDisk(identity, box)
	} else {
		delete(put.Devices, device)
	}
	op, err := c.UpdateInstance(box.Name, put, etag)
	if err != nil {
		return "", err
	}
	return environmentNativeID(op)
}

func (r Reader) VerifyVolumeAttachment(ctx context.Context, identity VolumeIdentity, box VolumeAttachment, attached bool, policy, nativeID string) error {
	final, err := r.ObserveUntilFinal(ctx, nativeID)
	if err != nil {
		return err
	}
	if final == nil || final.ID != nativeID || final.StatusCode != api.Success {
		return ErrUnverified
	}
	c, inst, _, err := r.confinedExactBox(ctx, box.Name, box.BoxID)
	if err != nil {
		return err
	}
	device := volumeNativeName(identity.ID)
	if volumeAttachmentDigest(inst, device) != policy || !nicPrivate(inst.ExpandedDevices) {
		return ErrUnverified
	}
	v, _, err := exactVolume(c, r.Project, identity)
	if err != nil {
		return err
	}
	var expected *VolumeAttachment
	if attached {
		expected = &box
	} else if inst.Devices[device] != nil || inst.ExpandedDevices[device] != nil {
		return ErrUnverified
	}
	return volumeAttachmentMatches(c, r.Project, v, identity, expected)
}
