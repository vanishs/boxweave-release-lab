package native

import (
	"context"
	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"io"
)

// BoxObservationSession shares the confined connection within one read request.
// Every returned instance is independently identified.
type BoxObservationSession struct {
	client  incus.InstanceServer
	project string
	config  api.ConfigMap
}

func (r Reader) NewBoxObservationSession(ctx context.Context) (*BoxObservationSession, error) {
	status, c := r.readConfined(ctx)
	if e := strictStatus(status); e != nil {
		return nil, e
	}
	return &BoxObservationSession{client: c, project: r.Project, config: status.projectConfig}, nil
}
func (s *BoxObservationSession) exact(name, uuid string) (*api.Instance, error) {
	if !safeName.MatchString(name) || uuid == "" {
		return nil, ErrNotOwned
	}
	inst, _, e := s.client.GetInstance(name)
	if e != nil {
		return nil, e
	}
	if inst == nil || inst.Name != name || inst.Config["volatile.uuid"] != uuid || (inst.Project != "" && inst.Project != s.project) {
		return nil, ErrNotOwned
	}
	return inst, nil
}
func (s *BoxObservationSession) Basic(name, uuid string) (BoxState, error) {
	inst, e := s.exact(name, uuid)
	if e != nil {
		return BoxState{}, e
	}
	return observedBoxState(s.project, name, uuid, inst), nil
}

// ForwardPresence observes all requested devices on the same exact instance.
// It is not dispatch or packet evidence.
func (s *BoxObservationSession) ForwardPresence(name, uuid string, specs []ForwardSpec) ([]bool, error) {
	out := make([]bool, len(specs))
	if len(specs) == 0 {
		return out, nil
	}
	inst, e := s.exact(name, uuid)
	if e != nil {
		return nil, e
	}
	return forwardPresenceForInstance(inst, specs)
}

func forwardPresenceForInstance(inst *api.Instance, specs []ForwardSpec) ([]bool, error) {
	out := make([]bool, len(specs))
	if len(specs) == 0 {
		return out, nil
	}
	if !nicPrivate(inst.ExpandedDevices) {
		return nil, ErrNotOwned
	}
	for i, f := range specs {
		if f.Validate() != nil {
			continue
		}
		local, l := inst.Devices[f.Device]
		expanded, x := inst.ExpandedDevices[f.Device]
		out[i] = l && x && exactForwardDevice(local, f) && exactForwardDevice(expanded, f)
	}
	return out, nil
}
func (s *BoxObservationSession) Full(name, uuid string) (BoxFullObservation, error) {
	return readExactBoxFull(s.client, s.project, name, uuid)
}

// ArchiveChild is a read-only child observation on this request's scoped
// client. It checks the parent before reading the exact managed child.
func (s *BoxObservationSession) ArchiveChild(name, uuid string, a ArchiveChild) (ArchiveChildObservation, error) {
	if _, e := s.Basic(name, uuid); e != nil {
		return ArchiveChildObservation{}, e
	}
	return readArchiveChildObservation(s.client, name, a)
}

// ArchiveSamples reuses exact same-point full observations when available.
// Otherwise bracket the native child reads with exact parent observations.
// It is a read-only projection, never a mutation or authorization witness.
type ArchiveSample struct {
	Observation ArchiveChildObservation
	Err         error
}

func (s *BoxObservationSession) ArchiveSamples(name, uuid string, children []ArchiveChild, full BoxFullObservation) ([]ArchiveSample, bool, error) {
	out := make([]ArchiveSample, len(children))
	if len(children) == 0 {
		return out, false, nil
	}
	f := full.InstanceFull
	exact := f != nil && f.Name == name && f.Config["volatile.uuid"] == uuid && (f.Project == "" || f.Project == s.project) && full.Box.UUID == uuid && full.Box.Project == s.project
	checked := false
	allFull := exact
	for i, a := range children {
		if !a.valid() || a.CreatedAt == "" {
			out[i].Err = ErrNotOwned
			continue
		}
		found := false
		if exact && (a.Kind != "backup" || s.client.HasExtension("container_backup")) {
			if a.Kind == "snapshot" {
				for j := range f.Snapshots {
					v := &f.Snapshots[j]
					if archiveNameMatches(v.Name, name, a.name()) {
						if found {
							out[i] = ArchiveSample{Err: ErrUnverified}
							break
						}
						found = true
						out[i].Observation, out[i].Err = projectArchiveSnapshot(name, a, v, s.client.HasExtension("snapshot_disk_usage"))
					}
				}
			} else {
				for j := range f.Backups {
					v := &f.Backups[j]
					if archiveNameMatches(v.Name, name, a.name()) {
						if found {
							out[i] = ArchiveSample{Err: ErrUnverified}
							break
						}
						found = true
						out[i].Observation, out[i].Err = projectArchiveBackup(name, a, v)
					}
				}
			}
		}
		if found {
			continue
		}
		allFull = false
		if !checked {
			if _, e := s.exact(name, uuid); e != nil {
				return nil, false, e
			}
			checked = true
		}
		out[i].Observation, out[i].Err = readArchiveChildObservation(s.client, name, a)
	}
	// Caller performs its final exact parent and credential check for the full response.
	return out, allFull, nil
}

func (s *BoxObservationSession) ForwardPresenceFromFull(name, uuid string, specs []ForwardSpec, full BoxFullObservation) ([]bool, error) {
	f := full.InstanceFull
	if f == nil {
		return s.ForwardPresence(name, uuid, specs)
	}
	if f.Name != name || f.Config["volatile.uuid"] != uuid || (f.Project != "" && f.Project != s.project) || full.Box.UUID != uuid || full.Box.Project != s.project {
		return nil, ErrNotOwned
	}
	return forwardPresenceForInstance(&f.Instance, specs)
}

// AttachedVolume observes the exact volume using this same scoped client.
// The independent UsedBy/device checks are retained.
func (s *BoxObservationSession) AttachedVolume(identity VolumeIdentity, expected *VolumeAttachment) (VolumeObservation, error) {
	return s.Volume(identity, expected, false)
}

// Image and Volume use only this read request's verified namespace.
func (s *BoxObservationSession) Image(identity OwnedImageIdentity) (ImageObservation, error) {
	if s.config["features.images"] != "true" {
		return ImageObservation{}, ErrNativeUnsupported
	}
	i, e := readOwnedImage(s.client, identity)
	if e != nil {
		return ImageObservation{}, e
	}
	return observedImage(i), nil
}
func (s *BoxObservationSession) Volume(identity VolumeIdentity, expected *VolumeAttachment, usage bool) (VolumeObservation, error) {
	out := VolumeObservation{AttachmentState: "unverified"}
	if s.config["features.storage.volumes"] != "true" {
		return out, ErrNativeUnsupported
	}
	v, _, e := readExactVolume(s.client, s.project, identity)
	if e != nil {
		return out, e
	}
	return observedVolume(s.client, s.project, v, identity, expected, usage)
}

// VolumeSnapshotSamples brackets independent snapshot identity reads with
// exact parent and attachment checks. No cached result crosses this request.
type VolumeSnapshotSample struct {
	Observation VolumeSnapshotObservation
	Err         error
}

func (s *BoxObservationSession) VolumeSnapshotSamples(v VolumeIdentity, expected *VolumeAttachment, snaps []VolumeSnapshotIdentity) ([]VolumeSnapshotSample, error) {
	if v.CreatedAt == "" {
		return nil, ErrNotOwned
	}
	if _, e := s.Volume(v, expected, false); e != nil {
		return nil, e
	}
	out := make([]VolumeSnapshotSample, len(snaps))
	for i, snap := range snaps {
		if snap.CreatedAt == "" {
			out[i].Err = ErrNotOwned
			continue
		}
		item, _, e := readExactVolumeSnapshot(s.client, v, snap)
		out[i].Err = e
		if e == nil {
			out[i].Observation = observedVolumeSnapshot(item)
		}
	}
	if len(snaps) > 0 {
		if _, e := s.Volume(v, expected, false); e != nil {
			return nil, e
		}
	}
	return out, nil
}

// RecordedOutput shares only the request-local scoped transport. The caller
// checks the exact owned Box before each stream and before returning native bytes.
func (s *BoxObservationSession) RecordedOutput(ctx context.Context, path string, offset, length int64) ([]byte, bool, error) {
	return readRecordedOutput(path, offset, length, func(p string) (io.ReadCloser, error) { return openScopedRecordedOutput(ctx, s.client, s.project, p) })
}
func (s *BoxObservationSession) RecordedOutputTail(ctx context.Context, path string, length int64) ([]byte, int64, bool, error) {
	return readRecordedOutputTail(path, length, func(p string) (io.ReadCloser, error) { return openScopedRecordedOutput(ctx, s.client, s.project, p) })
}

// VerifiedForwards preserves two exact parent observations, sharing them
// across all claims on this incarnation. Never used for dispatch.
func (s *BoxObservationSession) VerifiedForwards(name, uuid string, specs []ForwardSpec) ([]bool, error) {
	if _, e := s.exact(name, uuid); e != nil {
		return nil, e
	}
	return s.ForwardPresence(name, uuid, specs)
}
