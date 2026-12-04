package control

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/state"
)

// RequestPrincipal is the only handler-facing identity, derived from the
// SDK-verified Bearer request. Never use client labels or stable OAuth Grant
// IDs as independently revocable access credentials.
type RequestPrincipal struct {
	ActorID string
	TokenID string
	Layer   string
}

// requestPrincipal deliberately has no historical UserID-only fallback.
// OAuth refresh keeps ActorID stable while issuing a new TokenID.
func (s *Service) requestPrincipal(req *mcp.CallToolRequest) (RequestPrincipal, error) {
	if req == nil {
		return RequestPrincipal{}, errors.New("UNAUTHENTICATED")
	}
	return s.principalFromExtra(req.Extra)
}

func (s *Service) principalFromExtra(extra *mcp.RequestExtra) (RequestPrincipal, error) {
	if extra == nil || extra.TokenInfo == nil {
		return RequestPrincipal{}, errors.New("UNAUTHENTICATED")
	}
	info := extra.TokenInfo
	raw, present := info.Extra["token_id"]
	tokenID, ok := raw.(string)
	if !present || !ok || !validPrincipalID(info.UserID) || !validPrincipalID(tokenID) {
		return RequestPrincipal{}, errors.New("UNAUTHENTICATED")
	}
	if s == nil || s.Native.Project == "" || s.Store == nil {
		return RequestPrincipal{}, errors.New("CONTROLLER_NOT_CONFIGURED")
	}
	return RequestPrincipal{ActorID: info.UserID, TokenID: tokenID, Layer: s.Native.Project}, nil
}

func validPrincipalID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}

const operationGetMaxBatch = 16

type operationGetInput struct {
	OperationID  string   `json:"operation_id,omitempty"`
	OperationIDs []string `json:"operation_ids,omitempty"`
	Sections     []string `json:"sections,omitempty" jsonschema:"Omit for the original full view; select receipt, diagnostic, recovery, readiness, transfer."`
	WaitMS       int      `json:"wait_ms,omitempty"`
}

type operationGetView struct {
	TransferProgress        *state.TransferProgress   `json:"transfer_progress,omitempty"`
	TransferProgressError   string                    `json:"transfer_progress_error,omitempty"`
	Operation               *state.Receipt            `json:"operation,omitempty"`
	Readiness               *state.ReadinessResult    `json:"readiness,omitempty"`
	Diagnostic              *operationDiagnostic      `json:"diagnostic,omitempty"`
	Recovery                *state.RecoveryNavigation `json:"recovery_navigation,omitempty"`
	RecoverySnapshotMatches *bool                     `json:"recovery_snapshot_matches_operation,omitempty"`
}

type operationGetItem struct {
	OperationID string            `json:"operation_id"`
	Status      string            `json:"status"`
	Result      *operationGetView `json:"result,omitempty"`
}

type operationGetResult struct {
	TrackingID  string `json:"tracking_id"`
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	OperationID string `json:"operation_id,omitempty"`
	operationGetView
	Items []operationGetItem `json:"items,omitempty"`
}

func (in operationGetInput) validate() error {
	if in.WaitMS < 0 || in.WaitMS > 20000 || (in.OperationID != "") == (len(in.OperationIDs) != 0) || len(in.OperationIDs) > operationGetMaxBatch {
		return state.ErrInvalid
	}
	ids := in.OperationIDs
	if in.OperationID != "" {
		ids = []string{in.OperationID}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !validPrincipalID(id) || seen[id] {
			return state.ErrInvalid
		}
		seen[id] = true
	}
	seen = map[string]bool{}
	for _, section := range in.Sections {
		if !slices.Contains([]string{"receipt", "diagnostic", "recovery", "readiness", "transfer"}, section) || seen[section] {
			return state.ErrInvalid
		}
		seen[section] = true
	}
	return nil
}
func (in operationGetInput) wants(section string) bool {
	return len(in.Sections) == 0 || slices.Contains(in.Sections, section)
}

type operationListInput struct {
	WorkRef      string `json:"work_ref,omitempty"`
	AgentRef     string `json:"agent_ref,omitempty"`
	ActorID      string `json:"actor_id,omitempty"`
	BoxID        string `json:"box_id,omitempty"`
	ResourceType string `json:"resource_type,omitempty"`
	ResourceID   string `json:"resource_id,omitempty"`
	Action       string `json:"action,omitempty"`
	State        string `json:"state,omitempty"`
	SinceNS      int64  `json:"since_ns,omitempty"`
	UntilNS      int64  `json:"until_ns,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	Cursor       string `json:"cursor,omitempty"`
}

type operationListResult struct {
	TrackingID string              `json:"tracking_id"`
	Page       state.OperationPage `json:"page"`
}

func readToolAnnotations() *mcp.ToolAnnotations {
	destructive, openWorld := false, false
	return &mcp.ToolAnnotations{
		ReadOnlyHint: true, IdempotentHint: true,
		DestructiveHint: &destructive, OpenWorldHint: &openWorld,
	}
}

func (s *Service) operationGetView(ctx context.Context, principal RequestPrincipal, result state.Receipt, in operationGetInput) (operationGetView, error) {
	var view operationGetView
	if in.wants("receipt") {
		receipt := withResourceIDs(result)
		view.Operation = &receipt
	}
	if in.wants("readiness") {
		readiness, err := s.Store.Readiness(ctx, result)
		if err != nil {
			return view, err
		}
		view.Readiness = readiness
	}
	if in.wants("diagnostic") || in.wants("recovery") {
		diagnostic := s.readOperationDiagnostic(ctx, result, in.WaitMS > 0)
		navCtx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
		navigation, navErr := s.Store.ReadRecoveryNavigation(navCtx, principal.Layer, result.ID)
		cancel()
		matches := navErr == nil && navigation.UpdatedAt == result.UpdatedAt && navigation.OriginalState == result.State
		if navErr != nil {
			navigation = state.RecoveryNavigation{Source: "SQLITE_UNAVAILABLE", Disposition: "SQLITE_READ_UNVERIFIED", ClaimProtection: "UNVERIFIED", Recent: []state.RecoveryLink{}, ApprovalCapability: "TRUSTED_CLIENT_APPROVAL_UNAVAILABLE", OutputAvailability: "NOT_CHECKED"}
		}
		if !matches {
			navigation.NextAction = state.NextAction{Kind: "READ_OPERATION", Tool: "operation_get", OperationID: result.ID}
			diagnostic.NextAction = navigation.NextAction
		} else if result.State == "UNKNOWN" || result.Action == "operation_recover" {
			diagnostic.NextAction = navigation.NextAction
		}
		if in.wants("diagnostic") {
			view.Diagnostic = &diagnostic
		}
		if in.wants("recovery") {
			view.Recovery = &navigation
			view.RecoverySnapshotMatches = &matches
		}
	}
	if in.wants("transfer") && result.Action == "box_file_transfer" {
		transfer, err := s.Store.ReadTransferProgress(ctx, principal.Layer, result)
		if err != nil {
			view.TransferProgressError = "SQLITE_TRANSFER_PROGRESS_UNVERIFIED"
		} else {
			view.TransferProgress = transfer
		}
	}
	return view, nil
}

func (s *Service) registerOperationReadTools(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{
		Name:        "operation_get",
		Description: "Read an authorized original by operation_id or up to 16 distinct operation_ids with a shared wait budget and per-item results. Optional sections select receipt, diagnostic, recovery, readiness or transfer. Original single-ID default: durable state, native ID, next_action and typed durable diagnostic plus bounded recovery_navigation (follow original_link/recent_recoveries or next_action; inspect before reconciling); recorded output metadata is not live output availability. Receipt resources identify affected/source/created objects when available; created IDs require verified success. created_at_ns and updated_at_ns are exact decimal strings. Historical IDs are not live availability. Optional wait_ms (0..20000) only polls; it never cancels or retries. UNKNOWN may have dispatched native work: verify read-only post-state or request host review before further effects.",
		Annotations: readToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in operationGetInput) (*mcp.CallToolResult, operationGetResult, error) {
		principal, err := s.requestPrincipal(req)
		if err != nil {
			return nil, operationGetResult{}, err
		}
		if err := in.validate(); err != nil {
			return nil, operationGetResult{}, err
		}
		tracking, err := newTrackingID()
		if err != nil {
			return nil, operationGetResult{}, errors.New("TRACKING_UNAVAILABLE")
		}
		out := operationGetResult{TrackingID: tracking, Version: s.BuildVersion, Commit: s.BuildCommit}
		ids := in.OperationIDs
		single := in.OperationID != ""
		if single {
			ids = []string{in.OperationID}
		}
		receipts := make([]state.Receipt, len(ids))
		status := make([]string, len(ids))
		deadline := time.Now().Add(time.Duration(in.WaitMS) * time.Millisecond)
		for {
			pending := false
			for i, id := range ids {
				if status[i] != "" && (status[i] != "FOUND" || operationTerminal(receipts[i].State)) {
					continue
				}
				r, e := s.Store.GetScopedOperation(ctx, principal.Layer, principal.ActorID, id)
				if e != nil {
					if single || ctx.Err() != nil {
						return nil, operationGetResult{}, e
					}
					status[i] = "READ_UNVERIFIED"
					if errors.Is(e, state.ErrNotFound) {
						status[i] = "NOT_FOUND_OR_NOT_AUTHORIZED"
					}
					continue
				}
				receipts[i], status[i] = r, "FOUND"
				pending = pending || !operationTerminal(r.State)
			}
			remaining := time.Until(deadline)
			if !pending || in.WaitMS == 0 || remaining <= 0 {
				break
			}
			if remaining > 200*time.Millisecond {
				remaining = 200 * time.Millisecond
			}
			timer := time.NewTimer(remaining)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, operationGetResult{}, ctx.Err()
			case <-timer.C:
			}
		}
		for i, id := range ids {
			item := operationGetItem{OperationID: id, Status: status[i]}
			if status[i] == "FOUND" {
				view, e := s.operationGetView(ctx, principal, receipts[i], in)
				if e != nil {
					if single || ctx.Err() != nil {
						return nil, operationGetResult{}, e
					}
					item.Status = "READ_UNVERIFIED"
				} else {
					item.Result = &view
				}
				if single {
					out.operationGetView = view
					if len(in.Sections) > 0 {
						out.OperationID = id
					}
				}
			}
			if !single {
				out.Items = append(out.Items, item)
			}
		}
		return privateReadReply(ctx, s, principal.TokenID, out)
	})

	addStrictTool(server, &mcp.Tool{
		Name:        "operation_list",
		Description: "List authorized durable Operations by box_id, paired resource_type/resource_id, work_ref, agent_ref, actor, action, state or bounded time/cursor filters. Use after reconnect to find an original operation_id, then call operation_get. Empty results never prove an effect did not occur; client labels do not grant access.",
		Annotations: readToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in operationListInput) (*mcp.CallToolResult, operationListResult, error) {
		principal, err := s.requestPrincipal(req)
		if err != nil {
			return nil, operationListResult{}, err
		}
		tracking, err := newTrackingID()
		if err != nil {
			return nil, operationListResult{}, errors.New("TRACKING_UNAVAILABLE")
		}
		page, err := s.Store.ListOperations(ctx, state.OperationQuery{
			Layer: principal.Layer, Requester: principal.ActorID, ActorID: in.ActorID,
			WorkRef: in.WorkRef, AgentRef: in.AgentRef, BoxID: in.BoxID, ResourceType: in.ResourceType, ResourceID: in.ResourceID,
			Action: in.Action, State: in.State, SinceNS: in.SinceNS,
			UntilNS: in.UntilNS, Limit: in.Limit, Cursor: in.Cursor,
		})
		if err != nil {
			return nil, operationListResult{}, err
		}
		for i := range page.Operations {
			page.Operations[i] = withResourceIDs(page.Operations[i])
		}
		return privateReadReply(ctx, s, principal.TokenID, operationListResult{TrackingID: tracking, Page: page})
	})
}
