package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

var validBoxName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

type workLabels struct {
	WorkRef  string `json:"work_ref,omitempty"`
	AgentRef string `json:"agent_ref,omitempty"`
}

type mutationBase struct {
	IdempotencyKey string `json:"idempotency_key"`
	workLabels
}

type createBoxInput struct {
	Description *string `json:"description,omitempty" jsonschema:"Optional Box description; up to 512 UTF-8 bytes. Empty clears the description."`
	native.InstanceOptions
	IdempotencyKey   string `json:"idempotency_key"`
	Name             string `json:"name"`
	CPU              int    `json:"cpu,omitempty"`
	MemoryMiB        int64  `json:"memory_mib,omitempty"`
	DiskGiB          int64  `json:"disk_gib,omitempty"`
	Image            string `json:"image,omitempty"`
	ImageID          string `json:"image_id,omitempty"`
	ArtifactID       string `json:"artifact_id,omitempty"`
	cloneSourceID    string
	cloneSnapshotID  string
	importArtifactID string
	Start            *bool  `json:"start,omitempty"`
	Nesting          bool   `json:"security.nesting,omitempty" jsonschema:"Incus nesting; independent of LXC AppArmor generated-profile nesting. Does not automatically authorize safe recursive Incus."`
	Internet         *bool  `json:"internet,omitempty"`
	WorkRef          string `json:"work_ref,omitempty"`
	AgentRef         string `json:"agent_ref,omitempty"`
}

type boxIdentityInput struct {
	BoxID string `json:"box_id"`
}

type listBoxesInput struct {
	Name    string   `json:"name,omitempty" jsonschema:"Exact owned Box name; filtered before pagination."`
	Status  string   `json:"status,omitempty" jsonschema:"Observed native status Running, Stopped, Frozen or Error; scan continuation can occur on an empty page."`
	BoxIDs  []string `json:"box_ids,omitempty" jsonschema:"Up to 16 distinct exact Box UUIDs; cannot combine with name, status, limit or cursor."`
	Metrics bool     `json:"metrics,omitempty" jsonschema:"Include per-item metrics and coverage; unavailable metrics do not imply missing Box."`
	Limit   int      `json:"limit,omitempty" jsonschema:"Page size 1..100; omission defaults to 20."`
	After   string   `json:"cursor,omitempty"`
}

type listBoxesResult struct {
	Items      []boxListItem     `json:"items,omitempty"`
	Scanned    int               `json:"scanned,omitempty"`
	Coverage   string            `json:"coverage,omitempty"`
	TrackingID string            `json:"tracking_id"`
	Boxes      []native.BoxState `json:"boxes"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

type getBoxInput struct {
	Include        []string          `json:"include,omitempty" jsonschema:"Distinct sections metrics, snapshots, backups, volumes, peers, forwards, operations, readiness. Incompatible with view, detail and legacy cursor/limit."`
	SectionCursors map[string]string `json:"section_cursors,omitempty" jsonschema:"Per included paginated section cursor returned by the prior request."`
	SectionLimit   int               `json:"section_limit,omitempty" jsonschema:"Per-section page limit 1..20; default 10."`
	Cursor         string            `json:"cursor,omitempty"`
	Limit          int               `json:"limit,omitempty"`
	BoxID          string            `json:"box_id"`
	View           string            `json:"view,omitempty" jsonschema:"metrics: scoped point sample; snapshots/backups: paginated managed root archive children. Omit for basic state."`
	Detail         bool              `json:"detail,omitempty" jsonschema:"Set true to include runtime State, Snapshots, and Backups; otherwise return basic instance information."`
}

type getBoxResult struct {
	Sections        map[string]boxSection `json:"sections,omitempty"`
	ArchiveChildren []archiveChildView    `json:"archive_children,omitempty"`
	NextCursor      string                `json:"next_cursor,omitempty"`
	TrackingID      string                `json:"tracking_id"`
	Box             native.BoxState       `json:"box"`
	InstanceFull    map[string]any        `json:"instance_full,omitempty"`
	Metrics         map[string]any        `json:"metrics,omitempty"`
	ObservedAt      *time.Time            `json:"observed_at,omitempty"`
	Attention       attentionSnapshot     `json:"attention"`
}

type operateBoxInput struct {
	BoxID          string `json:"box_id"`
	IdempotencyKey string `json:"idempotency_key"`
	WorkRef        string `json:"work_ref,omitempty"`
	AgentRef       string `json:"agent_ref,omitempty"`
}

type startBoxInput struct {
	operateBoxInput
	Mode *string `json:"mode,omitempty" jsonschema:"Omit or use start to start a stopped Box; restart explicitly restarts a running Box."`
}

type stopBoxInput struct {
	operateBoxInput
	TimeoutSeconds *int `json:"timeout_seconds,omitempty" jsonschema:"Positive graceful stop timeout in seconds, 1 through 600; omitted defaults to 30."`
}

type updateBoxInput struct {
	Description *string `json:"description,omitempty" jsonschema:"Optional Box description; up to 512 UTF-8 bytes. Empty clears the description."`
	native.InstanceOptions
	BoxID          string `json:"box_id"`
	IdempotencyKey string `json:"idempotency_key"`
	CPU            *int   `json:"cpu,omitempty"`
	MemoryMiB      *int64 `json:"memory_mib,omitempty"`
	DiskGiB        *int64 `json:"disk_gib,omitempty"`
	Nesting        *bool  `json:"security.nesting,omitempty" jsonschema:"Toggle Incus nesting. Changing it does not grant a recursive AppArmor or UID/GID delegation capability."`
	Internet       *bool  `json:"internet,omitempty"`
	WorkRef        string `json:"work_ref,omitempty"`
	AgentRef       string `json:"agent_ref,omitempty"`
}

type execBoxInput struct {
	BoxID          string            `json:"box_id"`
	IdempotencyKey string            `json:"idempotency_key"`
	Argv           []string          `json:"argv"`
	Cwd            string            `json:"cwd,omitempty"`
	GuestUID       uint32            `json:"guest_uid,omitempty"`
	GuestGID       uint32            `json:"guest_gid,omitempty"`
	Environment    map[string]string `json:"env,omitempty"`
	TimeoutMS      int               `json:"timeout_ms,omitempty"`
	WorkRef        string            `json:"work_ref,omitempty"`
	AgentRef       string            `json:"agent_ref,omitempty"`
}

func mutationAnnotations(destructive bool) *mcp.ToolAnnotations {
	openWorld := false
	return &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: false,
		DestructiveHint: &destructive, OpenWorldHint: &openWorld}
}

func boundedWorkLabels(req *mcp.CallToolRequest, work, agent string) (string, string, error) {
	if req != nil && req.Params != nil {
		meta := req.Params.GetMeta()
		for _, pair := range []struct {
			key  string
			dest *string
		}{
			{"io.boxweave.work_ref", &work}, {"io.boxweave.agent_ref", &agent},
		} {
			raw, exists := meta[pair.key]
			if !exists {
				continue
			}
			label, ok := raw.(string)
			if !ok || label == "" || !state.ValidCorrelationRef(label) {
				return "", "", state.ErrInvalid
			}
			if *pair.dest != "" && *pair.dest != label {
				return "", "", state.ErrConflict
			}
			*pair.dest = label
		}
	}
	if !state.ValidCorrelationRef(work) || !state.ValidCorrelationRef(agent) {
		return "", "", state.ErrInvalid
	}
	return work, agent, nil
}

func safeJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil || len(b) > 4096 {
		return nil, state.ErrInvalid
	}
	return b, nil
}

// The Box metadata/typed options use the durable Store's actual encoded
// intent budget. Other existing domains retain their previous budget.
func safeIntentJSON(action string, v any) ([]byte, error) {
	if action != "box_create" && action != "box_update" {
		return safeJSON(v)
	}
	b, err := json.Marshal(v)
	if err != nil || len(b) > 65536 {
		return nil, state.ErrInvalid
	}
	return b, nil
}

// replayNative checks an already accepted original before live Box inspection.
// This preserves exact idempotent receipts across verified deletion, native
// timeout, UNKNOWN and process restart without redispatch or name adoption.
func (s *Service) replayNative(ctx context.Context, req *mcp.CallToolRequest,
	action, key, boxID, work, agent string, intent any) (state.Receipt, bool, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return state.Receipt{}, false, err
	}
	if key == "" || boxID == "" {
		return state.Receipt{}, false, state.ErrInvalid
	}
	work, agent, err = boundedWorkLabels(req, work, agent)
	if err != nil {
		return state.Receipt{}, false, err
	}
	safe, err := safeIntentJSON(action, intent)
	if err != nil {
		return state.Receipt{}, false, err
	}
	rec, err := s.Store.Replay(ctx, state.Admission{
		Layer: principal.Layer, ActorID: principal.ActorID, TokenID: principal.TokenID,
		Key: key, Action: action, BoxUUID: boxID,
		Incarnation: boxID, SafeIntent: safe,
		WorkRef: work, AgentRef: agent,
	})
	if errors.Is(err, state.ErrNotFound) {
		return state.Receipt{}, false, nil
	}
	return rec, err == nil, err
}

func (s *Service) admitNative(ctx context.Context, req *mcp.CallToolRequest,
	action, key, boxUUID, incarnation, resourceKey, work, agent string, intent any) (state.Receipt, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return state.Receipt{}, err
	}
	if key == "" {
		return state.Receipt{}, state.ErrInvalid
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
		BoxUUID: boxUUID, Incarnation: incarnation, ResourceKey: resourceKey,
		WorkRef: work, AgentRef: agent, SafeIntent: b, RequestID: requestID, CleanupDependencies: action == "box_delete",
	})
}

func (s *Service) admitNetwork(ctx context.Context, a state.Admission) (state.Receipt, error) {
	return s.Store.AdmitScoped(ctx, a)
}

func (s *Service) worker() state.Worker {
	w := state.Worker{Store: s.Store, Budget: 15 * time.Minute}
	if s.automaticRecoveryEnabled {
		w.AfterExecute = s.reconcileRecentOriginal
	}
	return w
}

func preflightNative(err error) error {
	if err == nil {
		return nil
	}
	if class := native.ArchiveDenialClass(err); class != "" {
		return state.PreDispatchError{Class: class}
	}
	if class := native.CapabilityDenialClass(err); class != "" {
		return state.PreDispatchError{Class: class}
	}
	if errors.Is(err, native.ErrNativeExecQuotaLow) {
		return state.PreDispatchError{Class: "NATIVE_EXEC_SPOOL_QUOTA_HEADROOM_LOW"}
	}
	if errors.Is(err, native.ErrNativeUnsupported) ||
		errors.Is(err, native.ErrUnsafeNetwork) ||
		errors.Is(err, native.ErrNotOwned) ||
		errors.Is(err, native.ErrNativeDependents) {
		return state.PreDispatchError{Class: "SAFE_NATIVE_PREFLIGHT_DENIED"}
	}
	return err
}

func (s *Service) readOwnedLedger(ctx context.Context, req *mcp.CallToolRequest, uuid string) (state.OwnedBox, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return state.OwnedBox{}, err
	}
	return s.readOwnedLedgerFor(ctx, principal, uuid)
}

func (s *Service) readOwnedLedgerFor(ctx context.Context, principal RequestPrincipal, uuid string) (state.OwnedBox, error) {
	box, err := s.Store.OwnedBox(ctx, principal.Layer, uuid)
	if errors.Is(err, state.ErrNotFound) {
		// A missing/foreign UUID is deliberately indistinguishable. Do not
		// expose the backing Operation-store error as the user-facing Box type.
		return state.OwnedBox{}, fmt.Errorf("BOX_NOT_FOUND_OR_NOT_OWNED: %w", err)
	}
	if err != nil {
		return box, err
	}
	return box, nil
}

func (s *Service) readOwned(ctx context.Context, req *mcp.CallToolRequest, uuid string) (state.OwnedBox, error) {
	principal, err := s.requestPrincipal(req)
	if err != nil {
		return state.OwnedBox{}, err
	}
	return s.readOwnedFor(ctx, principal, uuid)
}

func (s *Service) readOwnedFor(ctx context.Context, principal RequestPrincipal, uuid string) (state.OwnedBox, error) {
	box, err := s.readOwnedLedgerFor(ctx, principal, uuid)
	if err != nil {
		return box, err
	}
	if _, _, err = s.Native.GetExactBox(ctx, box.Name, box.UUID); err != nil {
		return state.OwnedBox{}, err
	}
	return box, nil
}

func nativeDone(ctx context.Context, r native.Reader, nativeID string) error {
	op, err := r.ObserveUntilFinal(ctx, nativeID)
	if err != nil {
		return err
	}
	if op.StatusCode != api.Success {
		return native.ErrUnverified
	}
	return nil
}

// observeOriginalCreateSettled tolerates Incus post-create status propagation.
// It is read-only and never retries Create or Start. Foreign identity or
// unsafe NIC evidence refuses immediately; other transient observations get
// a bounded read window. A stable stopped guest is returned as a residual
// only after giving the requested startup a chance to settle.
// A postread must prove the requested native shape as well as the user
// marker and effective ACL. A native operation that left a same-name but
// differently sized/resourced guest is NOT considered a complete Create.
func exactCreateNativeShape(g native.BoxState, in createBoxInput) bool {
	return (in.Description == nil || g.Description == *in.Description) && g.CPU == strconv.Itoa(in.CPU) &&
		g.Memory == fmt.Sprintf("%dMiB", in.MemoryMiB) &&
		g.RootDiskSize == fmt.Sprintf("%dGiB", in.DiskGiB) &&
		g.Nesting == in.Nesting &&
		in.InstanceOptions.Matches(g.NativeOptions)
}

func (s *Service) observeOriginalCreateSettled(ctx context.Context, name, originalID string, start, internet, nativeFailed bool) (native.BoxState, error) {
	return settleOriginalCreateWithNativeFailure(ctx, 6*time.Second, func(readCtx context.Context) (native.BoxState, error) {
		return s.Native.ObserveCreatedByOperation(readCtx, name, originalID)
	}, start, internet, nativeFailed)
}

// The injected read-only observation makes the settle rules testable without
// inventing native operation replies or issuing additional mutations.
func settleOriginalCreate(ctx context.Context, budget time.Duration, observe func(context.Context) (native.BoxState, error), start, internet bool) (native.BoxState, error) {
	return settleOriginalCreateWithNativeFailure(ctx, budget, observe, start, internet, false)
}

// A terminal FAILED Incus Create operation must never be reconciled from an
// instantaneous Running observation: Incus can transiently report Running
// before a failed LXC start settles back to Stopped. Require two consistent
// STOPPED readbacks with the same native UUID, or leave the original UNKNOWN.
func settleOriginalCreateWithNativeFailure(ctx context.Context, budget time.Duration, observe func(context.Context) (native.BoxState, error), start, internet, nativeFailed bool) (native.BoxState, error) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var stopped native.BoxState
	for {
		observed, err := observe(ctx)
		if errors.Is(err, native.ErrNotOwned) || errors.Is(err, native.ErrUnsafeNetwork) {
			return native.BoxState{}, state.VerificationUncertain{Class: "NATIVE_CREATE_IDENTITY_OR_NIC_UNVERIFIED"}
		}
		if err == nil {
			if observed.Internet != internet {
				return native.BoxState{}, state.VerificationUncertain{Class: "NATIVE_CREATE_EGRESS_UNVERIFIED"}
			}
			if nativeFailed {
				if observed.NativeState == "Stopped" && observed.UUID != "" {
					if stopped.UUID != "" && stopped.UUID != observed.UUID {
						return native.BoxState{}, state.VerificationUncertain{Class: "NATIVE_CREATE_IDENTITY_OR_NIC_UNVERIFIED"}
					}
					if stopped.UUID == observed.UUID && stopped.UUID != "" {
						return observed, nil
					}
					stopped = observed
				} else {
					stopped = native.BoxState{}
				}
			} else {
				if (start && observed.NativeState == "Running") ||
					(!start && observed.NativeState == "Stopped") {
					return observed, nil
				}
				if start && observed.NativeState == "Stopped" {
					stopped = observed
				}
			}
		}
		timer := time.NewTimer(350 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			if stopped.UUID != "" {
				// Re-read the exact UUID after settling to reject name reuse.
				finalCtx, finalCancel := context.WithTimeout(context.Background(), 2*time.Second)
				final, err := observe(finalCtx)
				finalCancel()
				if err == nil && final.UUID == stopped.UUID && final.NativeState == "Stopped" &&
					final.Internet == internet {
					return final, nil
				}
			}
			return native.BoxState{}, state.VerificationUncertain{Class: "NATIVE_CREATE_POSTREAD_UNVERIFIED"}
		case <-timer.C:
		}
	}
}

func (s *Service) submitNative(r state.Receipt, effect state.NativeEffect, verify state.VerifyEffect) (state.Receipt, error) {
	if r.Duplicate {
		return r, nil
	}
	if err := s.worker().Submit(r.ID, effect, verify); err != nil {
		// Do not resubmit by creating a new native key if the first worker
		// scheduling attempt is uncertain. The persisted receipt remains.
		return r, err
	}
	return r, nil
}

// Verify existing pin before and after a mutation; no implicit change to
// network bindings or address fences during ordinary power/resource operations.
func (s *Service) verifyLifecyclePin(ctx context.Context, id string, box state.OwnedBox) error {
	pin, err := s.Store.LifecyclePinnedNIC(ctx, id, box)
	if err != nil {
		return err
	}
	if pin == nil {
		return nil
	}
	return s.Native.VerifyPinnedDeleteNIC(ctx, box.Name, box.UUID, pin.Bridge, pin.ACL, pin.MAC, pin.IPv4, pin.IPv6)
}
func (s *Service) registerBoxTools(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "box_create",
		Description: "Create one owned container with typed Incus/LXC options. Choose at most one source: image (supported local or official catalog choice), image_id (owned Image), or artifact_id (sealed portable archive); omission uses the default image. Defaults: 1 CPU, 1024 MiB, 10 GiB, start=true; internet=true for ordinary image creation, false for archive import. Poll operation_get for the created Box ID; use box_wait_ready for guest readiness. Never disable host AppArmor; nested Incus requires independently verified Project/AppArmor/UID/GID constraints.",
		Annotations: mutationAnnotations(true)},
		func(ctx context.Context, req *mcp.CallToolRequest, in createBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
			return s.createEnvironmentBox(ctx, req, in, false)
		})

	addStrictTool(server, &mcp.Tool{Name: "box_list",
		Description: "List owned Boxes with exact native identity. Filter by exact name or native status, or request up to 16 distinct box_ids; optional metrics. Pages default to 20, maximum 100. Follow next_cursor even on an empty filtered page.",
		Annotations: readToolAnnotations()},
		s.listObservedBoxes)

	addStrictTool(server, &mcp.Tool{Name: "box_get",
		Description: "Get exact locally owned Box UUID and independently observed native state; native Running is not guest readiness. attention lists bounded SQLite-visible blockers/dependencies, independent of live native state. Optional include selects metrics, snapshots, backups, volumes, peers, forwards, operations, readiness with independent section_limit/section_cursors; incompatible with view, detail and legacy cursor/limit. Optional view=metrics returns bounded counters; view=snapshots or backups lists managed root archive children (cursor/limit); views and detail=true are mutually exclusive. Optional detail=true returns native InstanceFull including potentially sensitive configuration, State, Snapshots and Backups. A missing or foreign UUID returns BOX_NOT_FOUND_OR_NOT_OWNED without revealing another Project.",
		Annotations: readToolAnnotations()},
		func(ctx context.Context, req *mcp.CallToolRequest, in getBoxInput) (*mcp.CallToolResult, getBoxResult, error) {
			principal, err := s.requestPrincipal(req)
			if err != nil {
				return nil, getBoxResult{}, err
			}
			if len(in.Include) > 0 {
				return s.readBoxSections(ctx, req, principal, in)
			}
			if in.SectionLimit != 0 || len(in.SectionCursors) != 0 {
				return nil, getBoxResult{}, state.ErrInvalid
			}
			if in.View == "snapshots" || in.View == "backups" {
				return s.readArchiveChildren(ctx, req, principal, in)
			}
			if in.Cursor != "" || in.Limit != 0 || (in.View != "" && (in.View != "metrics" || in.Detail)) {
				return nil, getBoxResult{}, state.ErrInvalid
			}
			if in.Detail || in.View == "metrics" {
				return s.readDetailedBox(ctx, req, principal, in.BoxID, in.View == "metrics")
			}
			box, err := s.readOwnedLedger(ctx, req, in.BoxID)
			if err != nil {
				return nil, getBoxResult{}, err
			}
			status, _, err := s.Native.GetExactBox(ctx, box.Name, box.UUID)
			if err != nil {
				return nil, getBoxResult{}, err
			}
			tracking, err := newTrackingID()
			if err != nil {
				return nil, getBoxResult{}, err
			}
			attention := s.readAttention(ctx, principal, box.UUID)
			current, err := s.readOwnedLedger(ctx, req, in.BoxID)
			if err != nil {
				return nil, getBoxResult{}, err
			}
			if current != box {
				return nil, getBoxResult{}, native.ErrNotOwned
			}
			return privateReadReply(ctx, s, principal.TokenID, getBoxResult{TrackingID: tracking, Box: status, Attention: attention})
		})

	addStrictTool(server, &mcp.Tool{Name: "box_start", Description: "Start one exact owned Box with verified private network preconditions; mode=restart explicitly restarts a running Box.", Annotations: mutationAnnotations(false)},
		func(ctx context.Context, req *mcp.CallToolRequest, in startBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
			action := "box_start"
			if in.Mode != nil {
				switch *in.Mode {
				case "start":
				case "restart":
					action = "box_restart"
				default:
					return nil, state.Receipt{}, state.ErrInvalid
				}
			}
			return s.operateBoxPower(ctx, req, in.operateBoxInput, action)
		})
	addStrictTool(server, &mcp.Tool{Name: "box_stop", Description: "Gracefully stop one exact owned running Box; timeout_seconds is 1..600 (default 30), distinct from boot.host_shutdown_timeout.", Annotations: mutationAnnotations(false)},
		func(ctx context.Context, req *mcp.CallToolRequest, in stopBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
			return s.operateBoxPowerTimeout(ctx, req, in.operateBoxInput, "box_stop", in.TimeoutSeconds)
		})

	addStrictTool(server, &mcp.Tool{Name: "box_update",
		Description: "Patch exact owned Box by presence-aware typed dotted Incus options; explicit false differs from omission. CPU 1..64, memory_mib 128..262144 and disk_gib 2..2048; invalid bounds are rejected before admission unless an original key is replayed. Mapping, AppArmor, and interception changes require safe stopped-instance capability; never permit privileged or raw config fallbacks.",
		Annotations: mutationAnnotations(true)},
		func(ctx context.Context, req *mcp.CallToolRequest, in updateBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
			if _, err := s.requestPrincipal(req); err != nil {
				return nil, state.Receipt{}, err
			}
			if in.Description == nil && in.Internet == nil && in.CPU == nil && in.MemoryMiB == nil &&
				in.DiskGiB == nil && in.Nesting == nil && in.InstanceOptions.IsZero() {
				return nil, state.Receipt{}, native.ErrNativeUnsupported
			}
			changes := native.InstanceChanges{Description: in.Description, CPU: in.CPU, MemoryMiB: in.MemoryMiB, DiskGiB: in.DiskGiB,
				Nesting: in.Nesting, Internet: in.Internet, Options: in.InstanceOptions}
			intent := struct {
				BoxID   string                 `json:"box_id"`
				Changes native.InstanceChanges `json:"changes"`
			}{in.BoxID, changes}
			original, already, err := s.replayNative(ctx, req, "box_update", in.IdempotencyKey,
				in.BoxID, in.WorkRef, in.AgentRef, intent)
			if err != nil {
				return nil, state.Receipt{}, err
			}
			if already {
				return &mcp.CallToolResult{}, original, nil
			}
			// Reject impossible native dimensions before admitting a durable
			// operation. Replay precedes this check so historical originals
			// (including failed ones) retain their exact idempotency receipt.
			if in.InstanceOptions.ValidateTuning() != nil || in.Description != nil && len(*in.Description) > 512 || in.CPU != nil && (*in.CPU < 1 || *in.CPU > 64) ||
				in.MemoryMiB != nil && (*in.MemoryMiB < 128 || *in.MemoryMiB > 262144) ||
				in.DiskGiB != nil && (*in.DiskGiB < 2 || *in.DiskGiB > 2048) {
				return nil, state.Receipt{}, state.ErrInvalid
			}
			box, err := s.readOwned(ctx, req, in.BoxID)
			if err != nil {
				return nil, state.Receipt{}, err
			}
			r, err := s.admitNative(ctx, req, "box_update", in.IdempotencyKey, box.UUID, box.Incarnation,
				"box:"+box.Name, in.WorkRef, in.AgentRef, struct {
					BoxID   string                 `json:"box_id"`
					Changes native.InstanceChanges `json:"changes"`
				}{in.BoxID, changes})
			if err != nil {
				return nil, state.Receipt{}, err
			}
			var nativeID string
			effect := func(ctx context.Context) (string, error) {
				if e := s.verifyLifecyclePin(ctx, r.ID, box); e != nil {
					return "", state.PreDispatchError{Class: "LIFECYCLE_PIN_UNVERIFIED"}
				}
				id, e := s.Native.UpdateBox(ctx, box.Name, box.UUID, changes)
				nativeID = id
				return id, preflightNative(e)
			}
			verify := func(ctx context.Context) error {
				if err := nativeDone(ctx, s.Native, nativeID); err != nil {
					return err
				}
				actual, _, err := s.Native.GetExactBox(ctx, box.Name, box.UUID)
				if err != nil {
					return err
				}
				if !native.InstanceChangesMatch(changes, actual) {
					return native.ErrUnverified
				}
				return s.verifyLifecyclePin(ctx, r.ID, box)
			}
			r, err = s.submitNative(r, effect, verify)
			return &mcp.CallToolResult{}, r, err
		})

	addStrictTool(server, &mcp.Tool{Name: "box_delete",
		Description: "Delete an exact owned Box. With confirmed Forward/Peer dependencies, the original reserves the Project and serially cleans exact linked child Operations before stopping and deleting; Confirmed Scoped Peer directions are cleaned automatically. Without dependencies the Box must already be STOPPED. Unknown or foreign dependencies refuse; never blindly retry UNKNOWN.",
		Annotations: mutationAnnotations(true)},
		s.operateBoxDelete)

	addStrictTool(server, &mcp.Tool{Name: "box_exec",
		Description: "Execute argv asynchronously INSIDE an exact owned guest, default UID/GID 0. 1..64 args, 64 KiB per arg, 256 KiB total argv; timeout_ms=0 or 1000..900000. For larger scripts upload a file. Poll operation_get for exit evidence; operation_output_get(stream=stdout/stderr/both, format=text) reads output; follow raw-byte next_offset per stream. Operation SUCCEEDED is not proof of guest exit 0.",
		Annotations: mutationAnnotations(true)},
		func(ctx context.Context, req *mcp.CallToolRequest, in execBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
			if _, err := s.requestPrincipal(req); err != nil {
				return nil, state.Receipt{}, err
			}
			if f, reason := native.ExecInputIssue(execSpec(in)); f != "" {
				return nil, state.Receipt{}, inputFieldFailure(f, reason)
			}
			canonical, _ := json.Marshal(struct {
				Argv []string          `json:"argv"`
				Cwd  string            `json:"cwd"`
				UID  uint32            `json:"uid"`
				GID  uint32            `json:"gid"`
				Env  map[string]string `json:"env"`
			}{in.Argv, in.Cwd, in.GuestUID, in.GuestGID, in.Environment})
			hash := sha256.Sum256(canonical)
			intent := struct {
				BoxID              string `json:"box_id"`
				GuestCommandDigest string `json:"guest_command_digest"`
				TimeoutMS          int    `json:"timeout_ms"`
			}{in.BoxID, hex.EncodeToString(hash[:]), in.TimeoutMS}
			original, already, err := s.replayNative(ctx, req, "box_exec", in.IdempotencyKey,
				in.BoxID, in.WorkRef, in.AgentRef, intent)
			if err != nil {
				return nil, state.Receipt{}, err
			}
			if already {
				return &mcp.CallToolResult{}, original, nil
			}
			box, err := s.readOwned(ctx, req, in.BoxID)
			if err != nil {
				return nil, state.Receipt{}, err
			}
			spec := execSpec(in)
			r, err := s.admitNative(ctx, req, "box_exec", in.IdempotencyKey, box.UUID, box.Incarnation,
				"box:"+box.Name, in.WorkRef, in.AgentRef, intent)
			if err != nil {
				return nil, state.Receipt{}, err
			}
			var nativeID string
			effect := func(ctx context.Context) (string, error) {
				id, e := s.Native.Exec(ctx, box.Name, box.UUID, spec)
				nativeID = id
				return id, preflightNative(e)
			}
			verify := func(ctx context.Context) error {
				final, err := s.Native.ObserveUntilFinal(ctx, nativeID)
				if err != nil {
					class := "EXEC_NATIVE_READ_UNVERIFIED"
					if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
						class = "EXEC_NATIVE_OBSERVATION_DEADLINE"
					} else if api.StatusErrorCheck(err, http.StatusNotFound) {
						class = "EXEC_NATIVE_RECEIPT_MISSING"
					}
					return state.VerificationUncertain{Class: class}
				}
				// The original Incus terminal result and its recorded log
				// paths must belong to this exact admitted guest/Operation.
				if final == nil || final.ID != nativeID {
					return state.VerificationUncertain{Class: "EXEC_NATIVE_IDENTITY_UNVERIFIED"}
				}
				// Incus 7.6 creates recorded logs BEFORE it calls Guest
				// Exec. An exact failed log-open with no Guest metadata is
				// a proven terminal pre-start native failure, not UNKNOWN.
				// Unclassified native failures stay UNKNOWN/fail-closed.
				if native.ExecRecordingQuotaPreStartFailure(final, box.Name, nativeID) {
					return state.VerifiedEffectFailure{Class: "NATIVE_EXEC_SPOOL_QUOTA_EXHAUSTED_PRESTART"}
				}
				out, err := native.ExecEvidenceFromFinal(final)
				if err != nil {
					return state.VerificationUncertain{Class: "EXEC_TERMINAL_EVIDENCE_UNVERIFIED"}
				}
				if !native.ExecEvidenceMatchesOriginal(out, box.Name, nativeID) {
					return state.VerificationUncertain{Class: "EXEC_TERMINAL_EVIDENCE_UNVERIFIED"}
				}
				if out.Exit == nil {
					return state.VerificationUncertain{Class: "EXEC_TERMINAL_EVIDENCE_UNVERIFIED"}
				}
				// Capture bounded private output while the original Exec claim still
				// protects the Box from concurrent Delete. A spool failure must
				// not erase an independently verified native terminal result.
				s.captureExecArchive(ctx, r.ID, out.StdoutPath, out.StderrPath)
				// The final native Exec receipt, Guest exit, paths and
				// BoxWeave SUCCEEDED event are ONE SQLite commit. Never
				// leave a separate output-row / final-state crash gap.
				if err := s.Store.FinalizeVerifiedExec(ctx, r.ID, box,
					nativeID, out.StdoutPath, out.StderrPath, *out.Exit); err != nil {
					return state.VerificationUncertain{Class: "EXEC_SQLITE_FINALIZATION_UNVERIFIED"}
				}
				return state.ErrVerifiedExecCommitted
			}
			r, err = s.submitNative(r, effect, verify)
			return &mcp.CallToolResult{}, r, err
		})
}

// Ensure the wire handler imports only ordinary typed SDK/native data and
// does not create an extra transport, host-shell endpoint or task service.
var _ = http.StatusNotFound

func (s *Service) operateBoxPower(ctx context.Context, req *mcp.CallToolRequest, in operateBoxInput, action string) (*mcp.CallToolResult, state.Receipt, error) {
	return s.operateBoxPowerTimeout(ctx, req, in, action, nil)
}
func (s *Service) operateBoxPowerTimeout(ctx context.Context, req *mcp.CallToolRequest, in operateBoxInput, action string, timeout *int) (*mcp.CallToolResult, state.Receipt, error) {
	if _, err := s.requestPrincipal(req); err != nil {
		return nil, state.Receipt{}, err
	}
	intent := struct {
		BoxID          string `json:"box_id"`
		TimeoutSeconds *int   `json:"timeout_seconds,omitempty"`
	}{in.BoxID, timeout}
	original, already, err := s.replayNative(ctx, req, action, in.IdempotencyKey,
		in.BoxID, in.WorkRef, in.AgentRef, intent)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	if already {
		return &mcp.CallToolResult{}, original, nil
	}
	seconds := 30
	if timeout != nil {
		if action != "box_stop" || *timeout < 1 || *timeout > 600 {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		seconds = *timeout
	}
	box, err := s.readOwned(ctx, req, in.BoxID)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	r, err := s.admitNative(ctx, req, action, in.IdempotencyKey, box.UUID, box.Incarnation,
		"box:"+box.Name, in.WorkRef, in.AgentRef, intent)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	power := "start"
	want := "Running"
	if action == "box_stop" {
		power = "stop"
		want = "Stopped"
	} else if action == "box_restart" {
		power = "restart"
	}
	var nativeID string
	effect := func(ctx context.Context) (string, error) {
		if e := s.verifyLifecyclePin(ctx, r.ID, box); e != nil {
			return "", state.PreDispatchError{Class: "LIFECYCLE_PIN_UNVERIFIED"}
		}
		boxStatus, _, e := s.Native.GetExactBox(ctx, box.Name, box.UUID)
		if e != nil {
			return "", preflightNative(e)
		}
		if power != "restart" && boxStatus.NativeState == want {
			return "", state.ErrNoNativeChange
		}
		id, e := s.Native.SetPowerWithTimeout(ctx, box.Name, box.UUID, power, seconds)
		nativeID = id
		return id, preflightNative(e)
	}
	verify := func(ctx context.Context) error {
		if power == "restart" {
			op, err := s.Native.ObserveUntilFinal(ctx, nativeID)
			if err != nil || !native.VerifiedRestartOperation(op, nativeID, box.Project, box.Name) {
				return native.ErrUnverified
			}
		} else if nativeID != "" {
			if err := nativeDone(ctx, s.Native, nativeID); err != nil {
				return err
			}
		}
		current, _, err := s.Native.GetExactBox(ctx, box.Name, box.UUID)
		if err != nil {
			return err
		}
		if current.NativeState != want {
			return native.ErrUnverified
		}
		return s.verifyLifecyclePin(ctx, r.ID, box)
	}
	r, err = s.submitNative(r, effect, verify)
	return &mcp.CallToolResult{}, r, err
}
func (s *Service) operateBoxDelete(ctx context.Context, req *mcp.CallToolRequest, in operateBoxInput) (*mcp.CallToolResult, state.Receipt, error) {
	if _, err := s.requestPrincipal(req); err != nil {
		return nil, state.Receipt{}, err
	}
	intent := struct {
		BoxID string `json:"box_id"`
	}{in.BoxID}
	original, already, err := s.replayNative(ctx, req, "box_delete", in.IdempotencyKey,
		in.BoxID, in.WorkRef, in.AgentRef, intent)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	if already {
		return &mcp.CallToolResult{}, original, nil
	}
	box, err := s.readOwned(ctx, req, in.BoxID)
	if err != nil {
		return nil, state.Receipt{}, err
	}
	r, err := s.admitNative(ctx, req, "box_delete", in.IdempotencyKey, box.UUID, box.Incarnation,
		"box:"+box.Name, in.WorkRef, in.AgentRef, struct {
			BoxID string `json:"box_id"`
		}{in.BoxID})
	if err != nil {
		return nil, state.Receipt{}, err
	}
	var nativeID string
	effect := func(ctx context.Context) (string, error) {
		id, e := s.executeDependentDelete(ctx, r.ID, box)
		nativeID = id
		return id, e
	}
	verify := func(ctx context.Context) error {
		if err := nativeDone(ctx, s.Native, nativeID); err != nil {
			return state.VerificationUncertain{Class: "SCOPED_DELETE_NATIVE_TERMINAL_UNVERIFIED"}
		}
		if err := s.Native.ConfirmDeleteAbsence(ctx, box.Name); err != nil {
			return state.VerificationUncertain{Class: "SCOPED_DELETE_NATIVE_ABSENCE_UNVERIFIED"}
		}
		return s.finalizeScopedDelete(ctx, r.ID, box, nativeID)
	}
	r, err = s.submitNative(r, effect, verify)
	return &mcp.CallToolResult{}, r, err
}

// finalizeScopedDelete verifies the original Root ACL receipt before tombstoning.
func (s *Service) finalizeScopedDelete(ctx context.Context, originalID string, box state.OwnedBox, nativeID string) error {
	receipt, e := install.NativeScopedLifecycleCall(ctx, originalID, "DELETE")
	if e != nil || receipt.Project != box.Project || receipt.Name != box.Name || receipt.UUID != box.UUID || receipt.NativeID != nativeID {
		return state.VerificationUncertain{Class: "SCOPED_DELETE_ROOT_ACL_UNVERIFIED"}
	}
	if e = s.Store.FinalizeVerifiedScopedDelete(ctx, originalID, box); e != nil {
		return state.VerificationUncertain{Class: "SCOPED_DELETE_TOMBSTONE_UNVERIFIED"}
	}
	return state.ErrVerifiedDeleteCommitted
}

func (s *Service) createEnvironmentBox(ctx context.Context, req *mcp.CallToolRequest, in createBoxInput, clone bool) (*mcp.CallToolResult, state.Receipt, error) {
	if in.ArtifactID != "" {
		if in.importArtifactID != "" && in.importArtifactID != in.ArtifactID {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		in.importArtifactID = in.ArtifactID
	}
	if !validBoxName.MatchString(in.Name) || !native.ValidImageChoice(in.Image) ||
		(in.Image != "" && in.ImageID != "") || (clone && (in.Image != "" || in.ImageID != "" || in.cloneSourceID == "")) || (in.importArtifactID != "" && (clone || in.Image != "" || in.ImageID != "" || in.cloneSourceID != "")) {
		return nil, state.Receipt{}, state.ErrInvalid
	}
	if in.CPU == 0 {
		in.CPU = 1
	}
	if in.MemoryMiB == 0 {
		in.MemoryMiB = 1024
	}
	if in.DiskGiB == 0 {
		in.DiskGiB = 10
	}
	if in.CPU < 1 || in.CPU > 64 || in.MemoryMiB < 128 || in.MemoryMiB > 262144 ||
		in.DiskGiB < 2 || in.DiskGiB > 2048 {
		return nil, state.Receipt{}, state.ErrInvalid
	}
	start, internet := true, !clone && in.importArtifactID == ""
	if in.Start != nil {
		start = *in.Start
	}
	if in.Internet != nil {
		internet = *in.Internet
	}
	return s.admitScopedCreate(ctx, req, in, start, internet)
}
