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

type importBoxInput struct {
	createBoxInput
	ArtifactID string `json:"artifact_id"`
}

type snapshotApplyInput struct {
	mutationBase
	Action     string `json:"action"`
	BoxID      string `json:"box_id"`
	SnapshotID string `json:"snapshot_id,omitempty"`
	Name       string `json:"name,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
}
type backupApplyInput struct {
	mutationBase
	Action    string `json:"action"`
	BoxID     string `json:"box_id"`
	BackupID  string `json:"backup_id,omitempty"`
	Name      string `json:"name,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}
type archiveChildView struct {
	Architecture string     `json:"architecture,omitempty"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	Ephemeral    *bool      `json:"ephemeral,omitempty"`
	state.OwnedArchiveChild
	ObservedExpiresAt *time.Time `json:"observed_expires_at,omitempty"`
	Description       *string    `json:"description,omitempty"`
	Stateful          *bool      `json:"stateful,omitempty"`
	InstanceOnly      *bool      `json:"instance_only,omitempty"`
	OptimizedStorage  *bool      `json:"optimized_storage,omitempty"`
	SizeBytes         *int64     `json:"size_bytes,omitempty"`
	SizeStatus        string     `json:"size_status,omitempty"`
	Available         bool       `json:"available"`
	Coverage          string     `json:"data_coverage"`
}

func (v *archiveChildView) setObservation(o native.ArchiveChildObservation) {
	v.ObservedExpiresAt = o.ExpiresAt
	v.Description = o.Description
	v.Stateful = o.Stateful
	v.Architecture = o.Architecture
	v.LastUsedAt = o.LastUsedAt
	v.Ephemeral = o.Ephemeral
	v.InstanceOnly = o.InstanceOnly
	v.OptimizedStorage = o.OptimizedStorage
	v.SizeBytes = o.SizeBytes
	v.SizeStatus = o.SizeStatus
}

func (s *Service) registerArchiveChildTools(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "box_import", Description: "Import a sealed portable instance_backup, unified gzip image, or verified native split image artifact as a new independent Box, by projecting only its root filesystem into a private image and using the ordinary scoped create workflow. Old instance configuration, native devices, snapshots, network grants and independent volume data are not imported. Guest root filesystem contents may include credentials and file metadata. New Box resource and network defaults; Internet defaults false. Intermediate owned image remains under the original operation_id.", Annotations: mutationAnnotations(true)}, func(ctx context.Context, req *mcp.CallToolRequest, in importBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
		if in.ArtifactID == "" {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		in.importArtifactID = in.ArtifactID
		return s.createEnvironmentBox(ctx, req, in.createBoxInput, false)
	})

	addStrictTool(server, &mcp.Tool{Name: "box_snapshot_apply", Description: "Create, delete or disk-only restore an owned stateless root snapshot of a stopped Box; update(snapshot_id,expires_at) changes only future expiry. Poll operation_get; verified create receipts include snapshot_id; name is a display label. Restore keeps current configuration and UUID. No attached volumes; view=snapshots on box_get lists managed snapshots.", Annotations: mutationAnnotations(true)}, func(ctx context.Context, req *mcp.CallToolRequest, in snapshotApplyInput) (*mcp.CallToolResult, state.Receipt, error) {
		return s.applyArchiveChild(ctx, req, "snapshot", in.Action, in.mutationBase, state.ArchiveChildIntent{BoxID: in.BoxID, ChildID: in.SnapshotID, Name: in.Name, ExpiresAt: in.ExpiresAt})
	})
	addStrictTool(server, &mcp.Tool{Name: "box_backup_apply", Description: "Create, export or delete an owned portable gzip root-only instance backup of a stopped Box. No snapshots or independent volume data. Poll operation_get; verified create receipts include backup_id and export receipts include independent sealed artifact_id; name is a display label. View=backups on box_get lists managed backups.", Annotations: mutationAnnotations(true)}, func(ctx context.Context, req *mcp.CallToolRequest, in backupApplyInput) (*mcp.CallToolResult, state.Receipt, error) {
		return s.applyArchiveChild(ctx, req, "backup", in.Action, in.mutationBase, state.ArchiveChildIntent{BoxID: in.BoxID, ChildID: in.BackupID, Name: in.Name, ExpiresAt: in.ExpiresAt})
	})
}
func (s *Service) applyArchiveChild(ctx context.Context, req *mcp.CallToolRequest, kind, action string, base mutationBase, in state.ArchiveChildIntent) (*mcp.CallToolResult, state.Receipt, error) {
	var zero state.Receipt
	p, e := s.requestPrincipal(req)
	if e != nil {
		return nil, zero, e
	}
	if action != "create" && action != "delete" && (kind != "snapshot" || action != "restore" && action != "update") && (kind != "backup" || action != "export") {
		return nil, zero, state.ErrInvalid
	}
	var expiry *time.Time
	if in.ExpiresAt != "" {
		t, e := time.Parse(time.RFC3339Nano, in.ExpiresAt)
		if e != nil {
			return nil, zero, state.ErrInvalid
		}
		t = t.UTC()
		in.ExpiresAt = t.Format(time.RFC3339Nano)
		expiry = &t
	}
	opAction := kind + "_" + action
	if !in.Valid(opAction) {
		return nil, zero, state.ErrInvalid
	}
	box, e := s.Store.EnvironmentBoxHistory(ctx, p.Layer, in.BoxID)
	if e != nil {
		return nil, zero, e
	}
	r, e := s.admitEnvironment(ctx, req, opAction, base.IdempotencyKey, box.UUID, "box:"+box.Name, base.WorkRef, base.AgentRef, in, nil)
	if e != nil {
		return nil, r, e
	}
	if action == "export" {
		if !r.Duplicate {
			e = s.worker().SubmitBackupExport(r.ID, func(ctx context.Context, writer io.WriteSeeker) (int64, error) {
				if e := s.verifyLifecyclePin(ctx, r.ID, box); e != nil {
					return 0, e
				}
				a, e := s.Store.OwnedArchiveChild(ctx, p.Layer, box.UUID, kind, in.ChildID)
				if e != nil {
					return 0, e
				}
				n, e := s.Native.ExportArchiveBackup(ctx, box.Name, box.UUID, native.ArchiveChild{ID: a.ID, Kind: kind, CreatedAt: a.CreatedAt}, writer)
				if e != nil {
					return 0, e
				}
				return n, s.verifyLifecyclePin(ctx, r.ID, box)
			})
		}
		return &mcp.CallToolResult{}, r, e
	}
	var a native.ArchiveChild
	var nativeID, policy string
	effect := func(ctx context.Context) (string, error) {
		if e := s.verifyLifecyclePin(ctx, r.ID, box); e != nil {
			return "", state.PreDispatchError{Class: "LIFECYCLE_PIN_UNVERIFIED"}
		}
		a = native.ArchiveChild{ID: r.ID, Kind: kind}
		if action != "create" {
			child, e := s.Store.OwnedArchiveChild(ctx, p.Layer, box.UUID, kind, in.ChildID)
			if e != nil {
				return "", state.PreDispatchError{Class: "OWNED_ARCHIVE_CHILD_UNVERIFIED"}
			}
			a.ID, a.CreatedAt = child.ID, child.CreatedAt
		} else if expiry != nil && !expiry.After(time.Now()) {
			return "", state.PreDispatchError{Class: "ARCHIVE_EXPIRY_IN_PAST"}
		}
		if action == "update" && (expiry == nil || !expiry.After(time.Now()) || expiry.Nanosecond() != 0) {
			return "", state.PreDispatchError{Class: "ARCHIVE_EXPIRY_INVALID"}
		}
		if action == "restore" {
			var e error
			policy, e = s.Native.PrepareSnapshotRestore(ctx, box.Name, box.UUID)
			if e != nil {
				return "", preflightNative(e)
			}
		}
		id, e := s.Native.ApplyArchiveChild(ctx, box.Name, box.UUID, action, a, expiry, policy)
		nativeID = id
		return id, preflightNative(e)
	}
	verify := func(ctx context.Context) error {
		var verifyExpiry *time.Time
		if action == "update" {
			if expiry == nil {
				return native.ErrUnverified
			}
			verifyExpiry = expiry
		}
		created, e := s.Native.VerifyArchiveChildWithExpiry(ctx, box.Name, box.UUID, action, nativeID, a, policy, verifyExpiry)
		if e != nil {
			return e
		}
		if e = s.verifyLifecyclePin(ctx, r.ID, box); e != nil {
			return e
		}

		if action == "create" {
			return s.Store.RecordArchiveChildIdentity(ctx, r.ID, nativeID, created)
		}
		return nil
	}
	r, e = s.submitNative(r, effect, verify)
	return &mcp.CallToolResult{}, r, e
}
func (s *Service) readArchiveChildren(ctx context.Context, req *mcp.CallToolRequest, p RequestPrincipal, in getBoxInput) (*mcp.CallToolResult, getBoxResult, error) {
	var out getBoxResult
	if in.Detail {
		return nil, out, state.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	box, e := s.readOwnedLedgerFor(ctx, p, in.BoxID)
	if e != nil {
		return nil, out, e
	}
	kind := strings.TrimSuffix(in.View, "s")
	rows, next, e := s.Store.ListArchiveChildren(ctx, p.Layer, box.UUID, kind, in.Cursor, in.Limit)
	if e != nil {
		return nil, out, e
	}
	session, e := s.Native.NewBoxObservationSession(ctx)
	if e != nil {
		return nil, out, e
	}
	out.Box, e = session.Basic(box.Name, box.UUID)
	if e != nil {
		return nil, out, e
	}
	out.TrackingID, e = newTrackingID()
	if e != nil {
		return nil, out, e
	}
	out.ArchiveChildren = make([]archiveChildView, 0, len(rows))
	out.NextCursor = next
	children := make([]native.ArchiveChild, 0, len(rows))
	for _, a := range rows {
		children = append(children, native.ArchiveChild{ID: a.ID, Kind: kind, CreatedAt: a.CreatedAt})
	}
	samples, _, e := session.ArchiveSamples(box.Name, box.UUID, children, native.BoxFullObservation{})
	if e != nil {
		return nil, out, e
	}
	for i, a := range rows {
		obs, err := samples[i].Observation, samples[i].Err
		if err != nil && !errors.Is(err, native.ErrNotOwned) {
			return nil, out, err
		}
		view := archiveChildView{OwnedArchiveChild: a, Available: err == nil, Coverage: "root_filesystem_only"}
		if err == nil {
			view.setObservation(obs)
		}
		out.ArchiveChildren = append(out.ArchiveChildren, view)
	}
	out.Attention = s.readAttention(ctx, p, box.UUID)
	if len(rows) > 0 {
		if _, e = session.Basic(box.Name, box.UUID); e != nil {
			return nil, out, e
		}
	}
	if e = s.recheckBox(ctx, p, box); e != nil {
		return nil, out, e
	}
	return privateReadReply(ctx, s, p.TokenID, out)
}
