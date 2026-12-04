package control

import (
	"context"
	"errors"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
	"net/http"
	"regexp"
	"slices"
	"time"
)

var observationBoxID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type boxListItem struct {
	BoxID      string           `json:"box_id"`
	Status     string           `json:"status"`
	Box        *native.BoxState `json:"box,omitempty"`
	Metrics    map[string]any   `json:"metrics,omitempty"`
	ObservedAt *time.Time       `json:"observed_at,omitempty"`
}

func (s *Service) recheckBox(ctx context.Context, p RequestPrincipal, b state.OwnedBox) error {
	current, e := s.readOwnedLedgerFor(ctx, p, b.UUID)
	if e != nil {
		return e
	}
	if current != b || p.Layer != s.Native.Project || b.Incarnation == "" {
		return native.ErrNotOwned
	}
	return nil
}
func observationFailure(e error) string {
	if errors.Is(e, native.ErrNotOwned) || errors.Is(e, state.ErrNotFound) || api.StatusErrorCheck(e, http.StatusNotFound) {
		return "NOT_FOUND_OR_NOT_OWNED"
	}
	if errors.Is(e, native.ErrNativeUnsupported) {
		return "UNSUPPORTED"
	}
	return "UNAVAILABLE"
}
func (s *Service) listObservedBoxes(ctx context.Context, req *mcp.CallToolRequest, in listBoxesInput) (*mcp.CallToolResult, listBoxesResult, error) {
	var out listBoxesResult
	p, e := s.requestPrincipal(req)
	if e != nil {
		return nil, out, e
	}
	if p.Layer != s.Native.Project {
		return nil, out, native.ErrNotOwned
	}
	if in.Name != "" && !validBoxName.MatchString(in.Name) || !slices.Contains([]string{"", "Running", "Stopped", "Frozen", "Error"}, in.Status) || in.Limit < 0 || in.Limit > state.MaxBoxListPage || len(in.BoxIDs) > 16 {
		return nil, out, state.ErrInvalid
	}
	explicit := len(in.BoxIDs) > 0
	if explicit && (in.Name != "" || in.Status != "" || in.After != "" || in.Limit != 0) {
		return nil, out, state.ErrInvalid
	}
	seen := map[string]bool{}
	for _, id := range in.BoxIDs {
		if !observationBoxID.MatchString(id) || seen[id] {
			return nil, out, state.ErrInvalid
		}
		seen[id] = true
	}
	opt := explicit || in.Metrics || in.Status != "" || in.Name != ""
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out.TrackingID, e = newTrackingID()
	if e != nil {
		return nil, out, e
	}
	out.Boxes = []native.BoxState{}
	var records []state.OwnedBox
	if explicit {
		for _, id := range in.BoxIDs {
			b, err := s.readOwnedLedgerFor(ctx, p, id)
			if err != nil && !errors.Is(err, state.ErrNotFound) {
				return nil, out, err
			}
			if err != nil {
				b = state.OwnedBox{UUID: id}
			}
			records = append(records, b)
		}
	} else {
		records, out.NextCursor, e = s.Store.ListOwnedBoxesNamed(ctx, p.Layer, in.After, in.Limit, in.Name)
		if e != nil {
			return nil, out, e
		}
	}
	var session *native.BoxObservationSession
	for _, b := range records {
		item := boxListItem{BoxID: b.UUID, Status: "NOT_FOUND_OR_NOT_OWNED"}
		if b.Incarnation != "" {
			if session == nil {
				session, e = s.Native.NewBoxObservationSession(ctx)
				if e != nil {
					return nil, out, e
				}
			}
			var observed native.BoxState
			var now time.Time
			if in.Metrics {
				full, err := session.Full(b.Name, b.UUID)
				e = err
				if e == nil {
					observed = full.Box
					now = full.ObservedAt
					item.Metrics = boxMetrics(full.InstanceFull)
				} else if observationFailure(e) != "NOT_FOUND_OR_NOT_OWNED" && ctx.Err() == nil {
					coverage := observationFailure(e)
					observed, e = session.Basic(b.Name, b.UUID)
					now = time.Now().UTC()
					if e == nil {
						item.Metrics = map[string]any{"source": "INCUS_INSTANCE_FULL", "coverage": coverage}
					}
				}
			} else {
				observed, e = session.Basic(b.Name, b.UUID)
				now = time.Now().UTC()
			}
			if e == nil {
				e = s.recheckBox(ctx, p, b)
			}
			if e != nil {
				if !opt || ctx.Err() != nil {
					return nil, out, e
				}
				item.Status = observationFailure(e)
				item.Metrics = nil
			} else {
				item.Status = "OBSERVED"
				item.ObservedAt = &now
				item.Box = &observed
				if in.Status != "" && observed.NativeState != in.Status {
					continue
				}
				out.Boxes = append(out.Boxes, observed)
			}
		}
		if opt {
			out.Items = append(out.Items, item)
		}
	}
	if opt {
		out.Scanned = len(records)
		out.Coverage = "BOUNDED_SCAN"
		if explicit {
			out.Coverage = "EXPLICIT_IDS"
		}
	}
	return privateReadReply(ctx, s, p.TokenID, out)
}

type boxSection struct {
	Source     string    `json:"source"`
	Coverage   string    `json:"coverage"`
	ObservedAt time.Time `json:"observed_at"`
	Data       any       `json:"data,omitempty"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

func (s *Service) readBoxSections(ctx context.Context, req *mcp.CallToolRequest, p RequestPrincipal, in getBoxInput) (*mcp.CallToolResult, getBoxResult, error) {
	var out getBoxResult
	if in.Detail || in.View != "" || in.Cursor != "" || in.Limit != 0 || in.SectionLimit < 0 || in.SectionLimit > 20 || len(in.Include) > 8 {
		return nil, out, state.ErrInvalid
	}
	limit := in.SectionLimit
	if limit == 0 {
		limit = 10
	}
	seen := map[string]bool{}
	for _, k := range in.Include {
		if !slices.Contains([]string{"metrics", "snapshots", "backups", "volumes", "peers", "forwards", "operations", "readiness"}, k) || seen[k] {
			return nil, out, state.ErrInvalid
		}
		seen[k] = true
	}
	for k, c := range in.SectionCursors {
		if !seen[k] || !slices.Contains([]string{"snapshots", "backups", "volumes", "peers", "forwards", "operations"}, k) || len(c) > 512 {
			return nil, out, state.ErrInvalid
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	b, e := s.readOwnedLedgerFor(ctx, p, in.BoxID)
	if e != nil {
		return nil, out, e
	}
	if p.Layer != s.Native.Project || b.Incarnation == "" {
		return nil, out, native.ErrNotOwned
	}
	session, e := s.Native.NewBoxObservationSession(ctx)
	if e != nil {
		return nil, out, e
	}
	var full native.BoxFullObservation
	var fullErr error
	if seen["metrics"] {
		full, fullErr = session.Full(b.Name, b.UUID)
	}
	if seen["metrics"] && fullErr == nil {
		out.Box = full.Box
		out.ObservedAt = &full.ObservedAt
	} else {
		if seen["metrics"] && observationFailure(fullErr) == "NOT_FOUND_OR_NOT_OWNED" {
			return nil, out, fullErr
		}
		out.Box, e = session.Basic(b.Name, b.UUID)
		if e != nil {
			return nil, out, e
		}
		now := time.Now().UTC()
		out.ObservedAt = &now
	}
	out.TrackingID, e = newTrackingID()
	if e != nil {
		return nil, out, e
	}
	out.Sections = map[string]boxSection{}
	for _, k := range in.Include {
		sec := boxSection{Source: "SQLITE_AND_INCUS", Coverage: "OBSERVED"}
		var err error
		if k == "metrics" {
			sec.Source = "INCUS_INSTANCE_FULL"
			err = fullErr
			if err == nil {
				m := boxMetrics(full.InstanceFull)
				sec.Data = m
				sec.Coverage = m["coverage"].(string)
				sec.ObservedAt = full.ObservedAt
			}
		} else {
			sec, err = s.readRelatedBoxSection(ctx, p, b, out.Box, session, full, k, in.SectionCursors[k], limit)
		}
		if err != nil {
			if errors.Is(err, state.ErrInvalid) || ctx.Err() != nil {
				return nil, out, err
			}
			sec.Coverage = observationFailure(err)
			sec.Data = nil
			sec.NextCursor = ""
		} else if sec.NextCursor != "" && sec.Coverage == "OBSERVED" {
			sec.Coverage = "PAGINATED"
		}
		if sec.ObservedAt.IsZero() {
			sec.ObservedAt = time.Now().UTC()
		}
		out.Sections[k] = sec
	}
	out.Attention = s.readAttention(ctx, p, b.UUID)
	if _, e = session.Basic(b.Name, b.UUID); e != nil {
		return nil, out, e
	}
	if e = s.recheckBox(ctx, p, b); e != nil {
		return nil, out, e
	}
	return privateReadReply(ctx, s, p.TokenID, out)
}

func (s *Service) readRelatedBoxSection(ctx context.Context, p RequestPrincipal, b state.OwnedBox, point native.BoxState, session *native.BoxObservationSession, full native.BoxFullObservation, k, cursor string, limit int) (boxSection, error) {
	sec := boxSection{Source: "SQLITE_AND_INCUS", Coverage: "OBSERVED"}
	var e error
	switch k {
	case "snapshots", "backups":
		kind := k[:len(k)-1]
		var rows []state.OwnedArchiveChild
		rows, sec.NextCursor, e = s.Store.ListArchiveChildren(ctx, p.Layer, b.UUID, kind, cursor, limit)
		if e != nil {
			break
		}
		children := make([]native.ArchiveChild, 0, len(rows))
		for _, a := range rows {
			children = append(children, native.ArchiveChild{ID: a.ID, Kind: kind, CreatedAt: a.CreatedAt})
		}
		samples, samePoint, err := session.ArchiveSamples(b.Name, b.UUID, children, full)
		if err != nil {
			e = err
			break
		}
		views := make([]archiveChildView, 0, len(rows))
		for i, a := range rows {
			sample := samples[i]
			v := archiveChildView{OwnedArchiveChild: a, Available: sample.Err == nil, Coverage: "root_filesystem_only"}
			if sample.Err == nil {
				v.setObservation(sample.Observation)
			} else {
				sec.Coverage = "PARTIAL"
			}
			views = append(views, v)
		}
		if samePoint {
			sec.Source = "SQLITE_AND_INCUS_INSTANCE_FULL"
			sec.ObservedAt = full.ObservedAt
		}

		sec.Data = views
	case "operations", "readiness":
		sec.Source = "SQLITE_SNAPSHOT"
		q := state.OperationQuery{Layer: p.Layer, Requester: p.ActorID, BoxID: b.UUID, Limit: limit, Cursor: cursor}
		if k == "readiness" {
			q.Action = state.ReadinessAction
			q.Limit = 1
		}
		var page state.OperationPage
		page, e = s.Store.ListOperations(ctx, q)
		if e != nil {
			break
		}
		for i := range page.Operations {
			page.Operations[i] = withResourceIDs(page.Operations[i])
		}
		if k == "operations" {
			sec.Data = page.Operations
			sec.NextCursor = page.NextCursor
		} else {
			sec.Source = "SQLITE_HISTORY_AND_INCUS_POINT"
			data := map[string]any{"guest_ready": point.GuestReady, "historical": true}
			if len(page.Operations) > 0 {
				data["operation"] = page.Operations[0]
				data["readiness"], e = s.Store.Readiness(ctx, page.Operations[0])
			}
			sec.Data = data
		}
	case "forwards":
		var rows []state.ForwardClaim
		rows, sec.NextCursor, e = s.Store.ListForwards(ctx, p.Layer, b.UUID, cursor, limit)
		if e != nil {
			break
		}
		specs := make([]native.ForwardSpec, 0, len(rows))
		for _, f := range rows {
			specs = append(specs, specForClaim(f))
		}
		present, err := session.ForwardPresenceFromFull(b.Name, b.UUID, specs, full)
		if len(specs) > 0 && full.InstanceFull != nil {
			sec.Source = "SQLITE_AND_INCUS_INSTANCE_FULL"
			sec.ObservedAt = full.ObservedAt
		}
		if err != nil {
			sec.Coverage = "PARTIAL"
		}
		views := make([]forwardView, 0, len(rows))
		for i, f := range rows {
			v := forwardView{ForwardClaim: f}
			v.NativeVerified = err == nil && present[i] && f.Incarnation == b.Incarnation && f.State == "CONFIRMED"
			if !v.NativeVerified {
				sec.Coverage = "PARTIAL"
			}
			views = append(views, v)
		}
		sec.Data = views
	case "volumes":
		var rows []state.OwnedVolume
		rows, sec.NextCursor, e = s.Store.ListOwnedVolumesAttached(ctx, p.Layer, cursor, limit, b.UUID)
		if e != nil {
			break
		}
		views := make([]volumeView, 0, len(rows))
		for _, v := range rows {
			if v.Attachment == nil || v.Attachment.BoxID != b.UUID {
				sec.Coverage = "PARTIAL"
				continue
			}
			obs, err := session.AttachedVolume(volumeIdentity(v), nativeVolumeAttachment(v.Attachment))
			if err != nil {
				sec.Coverage = "PARTIAL"
			}
			views = append(views, volumeView{OwnedVolume: v, VolumeObservation: obs})
		}
		sec.Data = views
	case "peers":
		sec.Source = "SQLITE_LEDGER_ONLY"
		sec.Coverage = "LEDGER_ONLY"
		sec.Data, sec.NextCursor, e = s.Store.ListBoxPeerDirections(ctx, p.Layer, b.UUID, cursor, limit)
	default:
		e = state.ErrInvalid
	}
	return sec, e
}
