package native

import (
	"context"
	"io"
	"net/http"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

type ArchiveChild struct {
	ID        string
	Kind      string
	CreatedAt string
}

func (a ArchiveChild) name() string { return "bw-" + a.Kind + "-" + a.ID }
func (a ArchiveChild) valid() bool {
	if !publicationIDPattern.MatchString(a.ID) || (a.Kind != "snapshot" && a.Kind != "backup") {
		return false
	}
	if a.CreatedAt != "" {
		_, e := time.Parse(time.RFC3339Nano, a.CreatedAt)
		return e == nil
	}
	return true
}
func archiveNameMatches(actual, box, name string) bool {
	return actual == name || actual == box+"/"+name
}
func archiveCapability(c incus.InstanceServer, project, kind string) error {
	p, _, e := c.GetProject(project)
	if e != nil {
		return e
	}
	if p == nil || p.Name != project {
		return ErrNotOwned
	}
	key := "restricted.snapshots"
	if kind == "backup" {
		key = "restricted.backups"
	}
	if p.Config["restricted"] == "true" && p.Config[key] != "allow" {
		if kind == "backup" {
			return ErrProjectBackupDenied
		}
		return ErrProjectSnapshotDenied
	}
	return nil
}
func archiveRootOnly(inst *api.Instance) bool {
	if inst == nil || inst.Type != "container" || inst.Status != "Stopped" || inst.Stateful || !nicPrivate(inst.ExpandedDevices) {
		return false
	}
	roots := 0
	for _, d := range inst.ExpandedDevices {
		if d["type"] == "disk" {
			if d["path"] != "/" || d["pool"] == "" || d["source"] != "" {
				return false
			}
			roots++
		}
	}
	return roots == 1
}

type ArchiveChildObservation struct {
	Architecture     string     `json:"architecture,omitempty"`
	LastUsedAt       *time.Time `json:"last_used_at,omitempty"`
	Ephemeral        *bool      `json:"ephemeral,omitempty"`
	CreatedAt        string     `json:"-"`
	ExpiresAt        *time.Time `json:"observed_expires_at,omitempty"`
	Description      *string    `json:"description,omitempty"`
	Stateful         *bool      `json:"stateful,omitempty"`
	InstanceOnly     *bool      `json:"instance_only,omitempty"`
	OptimizedStorage *bool      `json:"optimized_storage,omitempty"`
	SizeBytes        *int64     `json:"size_bytes,omitempty"`
	SizeStatus       string     `json:"size_status,omitempty"`
}

func readArchiveChild(c incus.InstanceServer, box string, a ArchiveChild) (string, error) {
	obs, err := readArchiveChildObservation(c, box, a)
	return obs.CreatedAt, err
}
func readArchiveChildObservation(c incus.InstanceServer, box string, a ArchiveChild) (ArchiveChildObservation, error) {
	if !a.valid() {
		return ArchiveChildObservation{}, ErrNotOwned
	}
	if a.Kind == "snapshot" {
		v, _, e := c.GetInstanceSnapshot(box, a.name())
		if api.StatusErrorCheck(e, http.StatusNotFound) {
			return ArchiveChildObservation{}, ErrNotOwned
		}
		if e != nil {
			return ArchiveChildObservation{}, e
		}
		return projectArchiveSnapshot(box, a, v, c.HasExtension("snapshot_disk_usage"))
	}
	v, _, e := c.GetInstanceBackup(box, a.name())
	if api.StatusErrorCheck(e, http.StatusNotFound) {
		return ArchiveChildObservation{}, ErrNotOwned
	}
	if e != nil {
		return ArchiveChildObservation{}, e
	}
	return projectArchiveBackup(box, a, v)
}
func projectArchiveSnapshot(box string, a ArchiveChild, v *api.InstanceSnapshot, sizeSupported bool) (ArchiveChildObservation, error) {
	var out ArchiveChildObservation
	var created time.Time
	if v == nil || !archiveNameMatches(v.Name, box, a.name()) || v.Stateful {
		return ArchiveChildObservation{}, ErrNotOwned
	}
	created = v.CreatedAt
	out.ExpiresAt = optionalNativeTime(v.ExpiresAt)
	out.Description = &v.Description
	out.Stateful = &v.Stateful
	out.Architecture = v.Architecture
	out.LastUsedAt = optionalNativeTime(v.LastUsedAt)
	out.Ephemeral = &v.Ephemeral
	out.SizeStatus = "unavailable"
	if sizeSupported && v.Size >= 0 {
		out.SizeBytes = &v.Size
		out.SizeStatus = "native_reported"
	}
	if created.IsZero() {
		return ArchiveChildObservation{}, ErrUnverified
	}
	actual := created.UTC().Format(time.RFC3339Nano)
	if a.CreatedAt != "" && actual != a.CreatedAt {
		return ArchiveChildObservation{}, ErrNotOwned
	}
	out.CreatedAt = actual
	return out, nil
}

func projectArchiveBackup(box string, a ArchiveChild, v *api.InstanceBackup) (ArchiveChildObservation, error) {
	var out ArchiveChildObservation
	var created time.Time
	if v == nil || !archiveNameMatches(v.Name, box, a.name()) || !v.InstanceOnly || v.OptimizedStorage {
		return ArchiveChildObservation{}, ErrNotOwned
	}
	created = v.CreatedAt
	out.ExpiresAt = optionalNativeTime(v.ExpiresAt)
	out.InstanceOnly = &v.InstanceOnly
	out.OptimizedStorage = &v.OptimizedStorage
	if created.IsZero() {
		return ArchiveChildObservation{}, ErrUnverified
	}
	actual := created.UTC().Format(time.RFC3339Nano)
	if a.CreatedAt != "" && actual != a.CreatedAt {
		return ArchiveChildObservation{}, ErrNotOwned
	}
	out.CreatedAt = actual
	return out, nil
}
func archiveChildAbsent(c incus.InstanceServer, box string, a ArchiveChild) error {
	var e error
	if a.Kind == "snapshot" {
		_, _, e = c.GetInstanceSnapshot(box, a.name())
	} else {
		_, _, e = c.GetInstanceBackup(box, a.name())
	}
	if api.StatusErrorCheck(e, http.StatusNotFound) {
		return nil
	}
	if e != nil {
		return e
	}
	return ErrNotOwned
}
func (r Reader) ObserveArchiveChild(ctx context.Context, box, uuid string, a ArchiveChild) (string, error) {
	c, _, _, e := r.confinedExactBox(ctx, box, uuid)
	if e != nil {
		return "", e
	}
	return readArchiveChild(c, box, a)
}
func (r Reader) ObserveArchiveChildMetadata(ctx context.Context, box, uuid string, a ArchiveChild) (ArchiveChildObservation, error) {
	c, _, _, e := r.confinedExactBox(ctx, box, uuid)
	if e != nil {
		return ArchiveChildObservation{}, e
	}
	return readArchiveChildObservation(c, box, a)
}
func (r Reader) ApplyArchiveChild(ctx context.Context, box, uuid, action string, a ArchiveChild, expires *time.Time, policy string) (string, error) {
	if !a.valid() {
		return "", ErrNativeUnsupported
	}
	c, inst, etag, e := r.confinedExactBox(ctx, box, uuid)
	if e != nil {
		return "", e
	}
	if e = archiveCapability(c, r.Project, a.Kind); e != nil {
		return "", e
	}
	var op incus.Operation
	switch action {
	case "create":
		if a.CreatedAt != "" || !archiveRootOnly(inst) {
			return "", ErrNativeUnsupported
		}
		if e = archiveChildAbsent(c, box, a); e != nil {
			return "", e
		}
		if a.Kind == "snapshot" {
			op, e = c.CreateInstanceSnapshot(box, api.InstanceSnapshotsPost{Name: a.name(), Stateful: false, ExpiresAt: expires})
		} else {
			in := api.InstanceBackupsPost{Name: a.name(), InstanceOnly: true, RootOnly: true, OptimizedStorage: false, CompressionAlgorithm: "gzip"}
			if expires != nil {
				in.ExpiresAt = *expires
			}
			op, e = c.CreateInstanceBackup(box, in)
		}
	case "update":
		if a.Kind != "snapshot" || a.CreatedAt == "" || expires == nil || !expires.After(time.Now()) || expires.Nanosecond() != 0 || !c.HasExtension("snapshot_expiry") {
			return "", ErrNativeUnsupported
		}
		snap, tag, err := c.GetInstanceSnapshot(box, a.name())
		if err != nil {
			return "", err
		}
		if snap == nil || !archiveNameMatches(snap.Name, box, a.name()) || snap.Stateful || snap.CreatedAt.UTC().Format(time.RFC3339Nano) != a.CreatedAt || tag == "" {
			return "", ErrNotOwned
		}
		put := snap.Writable()
		put.ExpiresAt = *expires
		op, e = c.UpdateInstanceSnapshot(box, a.name(), put, tag)
	case "delete", "restore":
		if a.CreatedAt == "" {
			return "", ErrNativeUnsupported
		}
		if _, e = readArchiveChild(c, box, a); e != nil {
			return "", e
		}
		if action == "delete" {
			if a.Kind == "snapshot" {
				op, e = c.DeleteInstanceSnapshot(box, a.name())
			} else {
				op, e = c.DeleteInstanceBackup(box, a.name())
			}
		} else {
			if a.Kind != "snapshot" || !archiveRootOnly(inst) || !c.HasExtension("instance_snapshot_disk_only_restore") || policy == "" || rebuildPolicyDigest(inst) != policy {
				return "", ErrNativeUnsupported
			}
			put := inst.Writable()
			put.Restore = a.name()
			put.DiskOnly = true
			op, e = c.UpdateInstance(box, put, etag)
		}
	default:
		return "", ErrNativeUnsupported
	}
	if op != nil {
		id, err := environmentNativeID(op)
		if e != nil {
			return id, e
		}
		return id, err
	}
	if e != nil {
		return "", e
	}
	return "", ErrUnverified
}
func (r Reader) PrepareSnapshotRestore(ctx context.Context, box, uuid string) (string, error) {
	_, inst, _, e := r.confinedExactBox(ctx, box, uuid)
	if e != nil {
		return "", e
	}
	if !archiveRootOnly(inst) {
		return "", ErrNativeUnsupported
	}
	return rebuildPolicyDigest(inst), nil
}
func (r Reader) VerifyArchiveChild(ctx context.Context, box, uuid, action, nativeID string, a ArchiveChild, policy string) (string, error) {
	return r.VerifyArchiveChildWithExpiry(ctx, box, uuid, action, nativeID, a, policy, nil)
}
func (r Reader) VerifyArchiveChildWithExpiry(ctx context.Context, box, uuid, action, nativeID string, a ArchiveChild, policy string, expiry *time.Time) (string, error) {
	final, e := r.ObserveUntilFinal(ctx, nativeID)
	if e != nil {
		return "", e
	}
	if final == nil || final.ID != nativeID || final.StatusCode != api.Success {
		return "", ErrUnverified
	}
	c, inst, _, e := r.confinedExactBox(ctx, box, uuid)
	if e != nil {
		return "", e
	}
	switch action {
	case "delete":
		return "", archiveChildAbsent(c, box, a)
	case "restore":
		if !archiveRootOnly(inst) || rebuildPolicyDigest(inst) != policy {
			return "", ErrUnverified
		}
	}
	obs, e := readArchiveChildObservation(c, box, a)
	if e != nil {
		return "", e
	}
	if expiry != nil && (obs.ExpiresAt == nil || !obs.ExpiresAt.Equal(*expiry)) {
		return "", ErrUnverified
	}
	return obs.CreatedAt, nil
}

func (r Reader) ExportArchiveBackup(ctx context.Context, box, uuid string, a ArchiveChild, writer io.WriteSeeker) (int64, error) {
	if a.Kind != "backup" || a.CreatedAt == "" || writer == nil {
		return 0, ErrNativeUnsupported
	}
	c, _, _, e := r.confinedExactBox(ctx, box, uuid)
	if e != nil {
		return 0, e
	}
	if _, e = readArchiveChild(c, box, a); e != nil {
		return 0, e
	}
	reply, e := c.GetInstanceBackupFile(box, a.name(), &incus.BackupFileRequest{BackupFile: writer})
	if e != nil {
		return 0, e
	}
	if reply == nil || reply.Size <= 0 {
		return 0, ErrUnverified
	}
	if _, e = readArchiveChild(c, box, a); e != nil {
		return 0, e
	}
	return reply.Size, nil
}
