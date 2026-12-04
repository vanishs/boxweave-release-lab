package control

import (
	"context"
	"github.com/vanishs/boxweave/internal/install"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/recovery"
	"github.com/vanishs/boxweave/internal/state"
)

type operationRecoverInput struct {
	OperationID    string `json:"operation_id"`
	Mode           string `json:"mode"`
	Stream         string `json:"stream,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	WorkRef        string `json:"work_ref,omitempty"`
	AgentRef       string `json:"agent_ref,omitempty"`
	ReviewSHA256   string `json:"review_sha256,omitempty"`
}

type operationRecoverResult struct {
	recovery.Result
	ProjectPolicy   *install.ProjectPolicyReview `json:"project_policy,omitempty"`
	DiscardCreate   *install.DiscardCreateReview `json:"discard_create,omitempty"`
	ReviewedAttempt *state.Receipt               `json:"reviewed_attempt,omitempty"`
	GCRelease       *recovery.GCReleaseReview    `json:"gc_release,omitempty"`
}

func (s *Service) registerRecoveryTool(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "operation_recover",
		Description: "Inspect an exact authorized original Operation. Scoped Create/Delete require the durable original native ID, completed Root lifecycle journal and independent final poststate; incomplete effects remain UNKNOWN. Pinned lifecycle recovery verifies the exact durable NIC tuple. Scoped Peer requires the completed original Root journal and independent policy proof. Forward recovery requires exact original native success and dependency proof. mode=inspect is read-only; mode=reconcile requires its own idempotency_key and returns a separate durable recovery receipt. Historical unsupported originals remain review-only. Optional stream inspects original Exec GC. gc_release_plan is read-only and binds exact stream, Actor and native observation; gc_release_apply with the same review_sha256 and its own idempotency_key explicitly approves releasing only this GC claim despite uncertain original DELETE. Never retries DELETE or infers expiry; returns a durable recovery receipt. mode=project_repair_plan (operation_id empty) and mode=discard_create_plan inspect exact installed policy or an abandoned Create through the authenticated Root observer, with no approval or mutation. mode=project_repair_apply (operation_id empty) applies only the exact reviewed installed policy capabilities with review_sha256 and its own idempotency_key; returns a durable reviewed_attempt. mode=discard_create_apply explicitly authorizes abandonment of the exact reviewed Create with review_sha256 and its own idempotency_key; returns a durable reviewed_attempt, not completion. Repeat the identical reviewed request after UNKNOWN to resume observation/settlement, not native replay. No original replay, adoption or blanket unlock.",
		Annotations: mutationAnnotations(false)},
		func(ctx context.Context, req *mcp.CallToolRequest, in operationRecoverInput) (*mcp.CallToolResult, operationRecoverResult, error) {
			principal, e := s.requestPrincipal(req)
			if e != nil {
				return nil, operationRecoverResult{}, e
			}
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			svc := s.recoveryObserver(principal.Layer)
			var out recovery.Result
			if in.Mode == "gc_release_plan" {
				if in.ReviewSHA256 != "" || in.IdempotencyKey != "" || in.WorkRef != "" || in.AgentRef != "" {
					return nil, operationRecoverResult{}, state.ErrInvalid
				}
				r, e := svc.ReviewGCRelease(ctx, principal.ActorID, in.OperationID, in.Stream)
				if e != nil {
					return nil, operationRecoverResult{}, e
				}
				result := operationRecoverResult{GCRelease: &r}
				result.View = recovery.View{OriginalID: r.OperationID, OriginalAction: "box_exec", OriginalState: "SUCCEEDED", BoxID: r.BoxID, GCStream: r.Stream, ClaimProtection: "GC_REVIEW_RETAINED", Disposition: "REVIEWED_PLAN", NativeObservation: r.NativeObservation, EvidenceSource: "SQLITE_AND_NATIVE"}
				result.NextAction = &state.NextAction{Kind: "REVIEW_APPROVAL_REQUIRED", Tool: "operation_recover", OperationID: r.OperationID, Mode: "gc_release_apply", Stream: r.Stream}
				return privateReadReply(ctx, s, principal.TokenID, result)
			}
			if in.Mode == "gc_release_apply" {
				result, e := svc.ApplyGCRelease(ctx, state.RecoveryRequest{Layer: principal.Layer, ActorID: principal.ActorID, TokenID: principal.TokenID, OriginalID: in.OperationID, Stream: in.Stream, Key: in.IdempotencyKey, WorkRef: in.WorkRef, AgentRef: in.AgentRef, GCReviewSHA256: in.ReviewSHA256})
				if e != nil {
					return nil, operationRecoverResult{}, e
				}
				result.NextAction = &state.NextAction{Kind: "READ_OPERATION", Tool: "operation_get", OperationID: result.Recovery.Receipt.ID}
				return privateReadReply(ctx, s, principal.TokenID, operationRecoverResult{Result: result})
			}
			if in.Mode == "project_repair_apply" {
				var result operationRecoverResult
				if in.OperationID != "" || in.Stream != "" || in.ReviewSHA256 == "" {
					return nil, result, state.ErrInvalid
				}
				done, ok := ctx.Value(reviewedRequestDoneKey{}).(<-chan struct{})
				if !ok || done == nil {
					return nil, result, state.ErrInvalid
				}
				r := state.ProjectRepairRequest{Layer: principal.Layer, ActorID: principal.ActorID, TokenID: principal.TokenID, Key: in.IdempotencyKey, ReviewSHA256: in.ReviewSHA256, WorkRef: in.WorkRef, AgentRef: in.AgentRef}
				attempt, e := s.Store.AdmitReviewedProjectRepair(ctx, r)
				if e != nil {
					return nil, result, e
				}
				if !attempt.Duplicate || attempt.State == "UNKNOWN" {
					s.submitReviewedProjectRepair(done, r, attempt)
				}
				result.ReviewedAttempt = &attempt
				result.View = recovery.View{Disposition: "REVIEWED_PROJECT_REPAIR_REQUEST", NativeObservation: "READ_OPERATION_RECEIPT", EvidenceSource: "SQLITE_DURABLE", ClaimProtection: "SHARED_POLICY_UNTIL_VERIFIED"}
				result.NextAction = &state.NextAction{Kind: "READ_OPERATION", Tool: "operation_get", OperationID: attempt.ID}
				return privateReadReply(ctx, s, principal.TokenID, result)
			}
			if in.Mode == "discard_create_apply" {
				var result operationRecoverResult
				if in.Stream != "" || in.ReviewSHA256 == "" {
					return nil, result, state.ErrInvalid
				}
				done, ok := ctx.Value(reviewedRequestDoneKey{}).(<-chan struct{})
				if !ok || done == nil {
					return nil, result, state.ErrInvalid
				}
				r := state.RecoveryRequest{Layer: principal.Layer, ActorID: principal.ActorID, TokenID: principal.TokenID, OriginalID: in.OperationID, Key: in.IdempotencyKey, DiscardReviewSHA256: in.ReviewSHA256, WorkRef: in.WorkRef, AgentRef: in.AgentRef}
				attempt, e := s.Store.AdmitReviewedDiscard(ctx, r)
				if e != nil {
					return nil, result, e
				}
				if !attempt.Duplicate || attempt.State == "UNKNOWN" {
					s.submitReviewedDiscard(done, r, attempt)
				}
				result.ReviewedAttempt = &attempt
				result.View = recovery.View{OriginalID: in.OperationID, OriginalAction: "box_create", Disposition: "REVIEWED_DISCARD_REQUEST", NativeObservation: "READ_OPERATION_RECEIPT", EvidenceSource: "SQLITE_DURABLE", ClaimProtection: "UNCHANGED_UNTIL_VERIFIED"}
				result.NextAction = &state.NextAction{Kind: "READ_OPERATION", Tool: "operation_get", OperationID: attempt.ID}
				return privateReadReply(ctx, s, principal.TokenID, result)
			}
			if in.ReviewSHA256 != "" {
				return nil, operationRecoverResult{}, state.ErrInvalid
			}
			if in.Mode == "project_repair_plan" || in.Mode == "discard_create_plan" {
				var result operationRecoverResult
				if in.Stream != "" || in.IdempotencyKey != "" || in.WorkRef != "" || in.AgentRef != "" {
					return nil, result, state.ErrInvalid
				}
				policy, discard, e := install.NativeScopedReviewedPlanCall(ctx, in.Mode, in.OperationID, principal.ActorID, principal.TokenID)
				if e != nil {
					return nil, result, e
				}
				result.ProjectPolicy, result.DiscardCreate = policy, discard
				result.View = recovery.View{OriginalID: in.OperationID, Disposition: "REVIEWED_PLAN", NativeObservation: "ROOT_REVIEW", EvidenceSource: "ROOT_AND_NATIVE", ClaimProtection: "UNCHANGED"}
				if policy != nil {
					result.View.Reason = policy.Reason
				}
				if discard != nil {
					result.View.OriginalAction = "box_create"
					result.View.OriginalState = "UNKNOWN"
					result.View.Reason = discard.Reason
				}
				return privateReadReply(ctx, s, principal.TokenID, result)
			}
			switch in.Mode {
			case "inspect":
				if in.IdempotencyKey != "" || in.WorkRef != "" || in.AgentRef != "" {
					return nil, operationRecoverResult{}, state.ErrInvalid
				}
				out, e = svc.Inspect(ctx, in.OperationID, in.Stream)
			case "reconcile":
				out, e = svc.Reconcile(ctx, state.RecoveryRequest{Layer: principal.Layer, ActorID: principal.ActorID, TokenID: principal.TokenID, OriginalID: in.OperationID, Key: in.IdempotencyKey, Stream: in.Stream, WorkRef: in.WorkRef, AgentRef: in.AgentRef})
			default:
				return nil, operationRecoverResult{}, state.ErrInvalid
			}
			if e != nil {
				return nil, operationRecoverResult{}, e
			}
			next := state.NextAction{Kind: "READ_ORIGINAL", Tool: "operation_get", OperationID: out.View.OriginalID}
			if out.Recovery == nil {
				switch out.View.Disposition {
				case "SAFE_RECOVER":
					next = state.NextAction{Kind: "RECONCILE_ORIGINAL", Tool: "operation_recover", OperationID: out.View.OriginalID, Mode: "reconcile"}
				case state.RecoveryApproval:
					next = state.NextAction{Kind: "LOCAL_REVIEW_REQUIRED"}
					if in.Stream != "" && out.View.Reason == "GC_RELEASE_REQUIRES_APPROVAL_NO_EXPIRY_INFERENCE" {
						next = state.NextAction{Kind: "REVIEW_GC_RELEASE", Tool: "operation_recover", OperationID: in.OperationID, Mode: "gc_release_plan", Stream: in.Stream}
					}
				case state.RecoveryBlocked:
					next = state.NextAction{Kind: "READ_EVIDENCE", Tool: "box_activity_get", OperationID: out.View.OriginalID, View: "evidence"}
				}
			} else {
				next = state.NextAction{Kind: "READ_ORIGINAL", Tool: "operation_get", OperationID: out.View.OriginalID}
			}
			out.NextAction = &next
			return privateReadReply(ctx, s, principal.TokenID, operationRecoverResult{Result: out})
		})
}

// Recovery witnesses are mutually exclusive. A Scoped controller must not
// fall back to the historical PRS socket for a legacy original.
func (s *Service) recoveryObserver(layer string) recovery.Service {
	svc := recovery.Service{Store: s.Store, Native: s.Native, Layer: layer}
	svc.ScopedPeerWitness = install.NativeScopedPeerRecoverCall
	svc.ScopedLifecycleWitness = install.NativeScopedLifecycleRecoverCall
	return svc
}
