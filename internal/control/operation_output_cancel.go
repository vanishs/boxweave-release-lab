package control

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

type operationOutputInput struct {
	Format       string `json:"format,omitempty"`
	OperationID  string `json:"operation_id"`
	Stream       string `json:"stream"`
	Offset       int64  `json:"offset,omitempty"`
	StdoutOffset *int64 `json:"stdout_offset,omitempty"`
	StderrOffset *int64 `json:"stderr_offset,omitempty"`
	Tail         bool   `json:"tail,omitempty"`
	Limit        int64  `json:"limit,omitempty"`
}

type operationOutputResult struct {
	operationOutputPage
	Streams []operationOutputPage `json:"streams,omitempty"`
}
type operationOutputPage struct {
	Source            string  `json:"source,omitempty"`
	TailScope         string  `json:"tail_scope,omitempty"`
	Format            string  `json:"format,omitempty"`
	Text              *string `json:"text,omitempty"`
	FormatFallback    string  `json:"format_fallback,omitempty"`
	TrackingID        string  `json:"tracking_id"`
	OperationID       string  `json:"operation_id"`
	Stream            string  `json:"stream"`
	ContentBase64     string  `json:"content_base64"`
	Offset            int64   `json:"offset"`
	NextOffset        int64   `json:"next_offset"`
	Ended             bool    `json:"ended"`
	Truncated         bool    `json:"truncated"`
	Availability      string  `json:"availability"`
	UnavailableReason string  `json:"unavailable_reason,omitempty"`
	ExitCode          *int    `json:"exit_code,omitempty"`
	CommandSuccess    *bool   `json:"command_success,omitempty"`
}

type cancelOperationInput struct {
	TargetOperationID string `json:"target_operation_id"`
	IdempotencyKey    string `json:"idempotency_key"`
	WorkRef           string `json:"work_ref,omitempty"`
	AgentRef          string `json:"agent_ref,omitempty"`
}

type cancelOperationResult struct {
	TrackingID        string        `json:"tracking_id"`
	TargetOperationID string        `json:"target_operation_id"`
	CancelOperation   state.Receipt `json:"cancel_operation"`
}

func (s *Service) registerOperationOutputCancel(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{
		Name:        "operation_output_get",
		Description: "Read stdout, stderr or both (independent stdout_offset/stderr_offset); tail=true returns the end of a verified whole stream or explicitly bounded prefix. Read the original native box_exec stream up to 16MiB while the exact Box exists; recover a separately bounded 7-day private archive after Box Delete. Expiration, missing output and truncation are explicit; command_success uses the separately recorded exit_code. Use format=text for UTF-8 output (invalid byte pages fall back to base64); advance next_offset in raw bytes for pagination. Each stream is capped at 1MiB in the private archive.",
		Annotations: readToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in operationOutputInput) (*mcp.CallToolResult, operationOutputResult, error) {
		principal, err := s.requestPrincipal(req)
		if err != nil {
			return nil, operationOutputResult{}, err
		}
		var observation outputReadObservation
		if in.Stream != "both" {
			if in.StdoutOffset != nil || in.StderrOffset != nil || in.Tail && in.Offset != 0 {
				return nil, operationOutputResult{}, state.ErrInvalid
			}
			_, page, err := s.readOperationOutput(ctx, principal, in, &observation)
			if err != nil {
				return nil, operationOutputResult{}, err
			}
			if e := observation.recheck(ctx, s, principal); e != nil {
				return nil, operationOutputResult{}, e
			}
			return privateReadReply(ctx, s, principal.TokenID, operationOutputResult{operationOutputPage: page})
		}
		if in.Offset != 0 || in.Tail && (in.StdoutOffset != nil || in.StderrOffset != nil) {
			return nil, operationOutputResult{}, state.ErrInvalid
		}
		result := operationOutputResult{}
		for _, stream := range []string{"stdout", "stderr"} {
			sub := in
			sub.Stream = stream
			off := in.StdoutOffset
			if stream == "stderr" {
				off = in.StderrOffset
			}
			if off != nil {
				sub.Offset = *off
			}
			_, page, err := s.readOperationOutput(ctx, principal, sub, &observation)
			if err != nil {
				return nil, operationOutputResult{}, err
			}
			if result.TrackingID == "" {
				result.TrackingID = page.TrackingID
				result.OperationID = page.OperationID
				result.Stream = "both"
				result.ExitCode = page.ExitCode
				result.CommandSuccess = page.CommandSuccess
				result.Availability = "per_stream"
			}
			result.Streams = append(result.Streams, page)
		}
		if e := observation.recheck(ctx, s, principal); e != nil {
			return nil, operationOutputResult{}, e
		}
		return privateReadReply(ctx, s, principal.TokenID, result)

	})

	addStrictTool(server, &mcp.Tool{
		Name:        "operation_cancel",
		Description: "Journal a separate cancellation request for a proven queued-undispatched owned Operation. Detached running Exec/native operations are not cancelable with the proved SDK path.",
		Annotations: mutationAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in cancelOperationInput) (*mcp.CallToolResult, cancelOperationResult, error) {
		principal, err := s.requestPrincipal(req)
		if err != nil {
			return nil, cancelOperationResult{}, err
		}
		target, err := s.Store.GetScopedOperation(ctx, principal.Layer, principal.ActorID, in.TargetOperationID)
		if err != nil {
			return nil, cancelOperationResult{}, err
		}
		// Journal independently before acting. Retried keys return their original
		// cancellation receipt even when the target is now terminal.
		r, err := s.admitNative(ctx, req, "operation_cancel", in.IdempotencyKey,
			"", "", "cancel:"+target.ID, in.WorkRef, in.AgentRef,
			struct {
				Target string `json:"target_operation_id"`
			}{target.ID})
		if err != nil {
			return nil, cancelOperationResult{}, err
		}
		effect := func(ctx context.Context) (string, error) {
			if target.State != "ADMITTED" && !(target.Action == state.ReadinessAction && target.State == "OBSERVING") {
				return "", state.PreDispatchError{Class: "ORIGINAL_ALREADY_DISPATCHED_CANCEL_UNSUPPORTED"}
			}
			if err := s.Store.CancelQueued(ctx, principal.Layer, target.ID); err != nil {
				return "", state.PreDispatchError{Class: "ORIGINAL_NOT_QUEUED_CANCEL_UNSUPPORTED"}
			}
			return "", state.ErrNoNativeChange
		}
		verify := func(ctx context.Context) error {
			got, err := s.Store.GetScopedOperation(ctx, principal.Layer, principal.ActorID, target.ID)
			if err != nil {
				return err
			}
			if got.State != "CANCELLED" || got.NativeOperationID != "" {
				return errors.New("original queued cancellation unverified")
			}
			return nil
		}
		r, err = s.submitNative(r, effect, verify)
		return &mcp.CallToolResult{}, cancelOperationResult{
			TrackingID: r.TrackingID, TargetOperationID: target.ID, CancelOperation: r}, err
	})
}

// Request-local transport only; original ledger, stream retention and identity
// are still read independently. Native bytes require a final identity check.
type outputReadObservation struct {
	session   *native.BoxObservationSession
	nativeBox *state.OwnedBox
}

func (o *outputReadObservation) exact(ctx context.Context, s *Service, box state.OwnedBox) error {
	if o.session == nil {
		session, e := s.Native.NewBoxObservationSession(ctx)
		if e != nil {
			return e
		}
		o.session = session
	}
	_, e := o.session.Basic(box.Name, box.UUID)
	return e
}
func (o *outputReadObservation) recheck(ctx context.Context, s *Service, p RequestPrincipal) error {
	if o.nativeBox == nil {
		return nil
	}
	box := *o.nativeBox
	if _, e := o.session.Basic(box.Name, box.UUID); e != nil {
		return e
	}
	return s.recheckBox(ctx, p, box)
}
func (s *Service) readOperationOutput(ctx context.Context, principal RequestPrincipal, in operationOutputInput, observation *outputReadObservation) (*mcp.CallToolResult, operationOutputPage, error) {
	if in.Format != "" && in.Format != "base64" && in.Format != "text" {
		return nil, operationOutputPage{}, inputFieldFailure("format", "Use base64 or text.")
	}
	if (in.Stream != "stdout" && in.Stream != "stderr") ||
		in.Offset < 0 || in.Offset > native.MaxRecordedOutputBytes ||
		in.Limit < 0 || in.Limit > 65536 {
		return nil, operationOutputPage{}, state.ErrInvalid
	}
	if in.Limit == 0 {
		in.Limit = 16384
	}
	original, err := s.Store.GetScopedOperation(ctx, principal.Layer, principal.ActorID, in.OperationID)
	if err != nil {
		return nil, operationOutputPage{}, err
	}
	if original.Action != "box_exec" || original.BoxUUID == "" {
		return nil, operationOutputPage{}, state.ErrNotFound
	}
	out, err := s.Store.ExecOutput(ctx, original.ID)
	if errors.Is(err, state.ErrNotFound) {
		next := state.NextAction{Kind: "READ_OPERATION", Tool: "operation_get", OperationID: original.ID}
		code, category, msg := "OUTPUT_NOT_RECORDED", "OUTPUT", "Original output metadata is not recorded; inspect the original receipt."
		if !operationTerminal(original.State) {
			code, category, msg = "OUTPUT_PENDING", "NORMAL_WAIT", "Original is in progress; poll before reading output."
		}
		if original.State == "UNKNOWN" {
			code, category, msg = "OUTPUT_EFFECT_UNVERIFIED", "EFFECT_UNVERIFIED", "Original outcome is unknown; inspect recovery without replay."
			next = state.NextAction{Kind: "INSPECT_RECOVERY", Tool: "operation_recover", OperationID: original.ID, Mode: "inspect"}
		}
		return nil, operationOutputPage{}, failure(code, category, "NOT_APPLICABLE", msg, next)
	}
	if err != nil {
		return nil, operationOutputPage{}, err
	}
	path := out.StdoutPath
	if in.Stream == "stderr" {
		path = out.StderrPath
	}
	tracking, err := newTrackingID()
	if err != nil {
		return nil, operationOutputPage{}, err
	}
	result := operationOutputPage{TrackingID: tracking, OperationID: original.ID,
		Stream: in.Stream, Offset: in.Offset, Truncated: out.Truncated, ExitCode: out.ExitCode, Availability: "available"}
	if out.ExitCode != nil {
		ok := *out.ExitCode == 0
		result.CommandSuccess = &ok
	}
	gcState, err := s.Store.ExecGCStreamState(ctx, original.ID, in.Stream)
	if err != nil {
		return nil, operationOutputPage{}, err
	}
	if gcState == "EXPIRED" {
		result.Ended, result.NextOffset = true, in.Offset
		result.Availability = "expired"
		result.UnavailableReason = "RETENTION_EXPIRED_VERIFIED"
		return privateReadReply(ctx, s, principal.TokenID, result)
	}
	// The controller archive is independent of the Incus instance and
	// must be checked before any live-Box lookup. TTL remains anchored
	// to the immutable Exec witness, not to a caller's read time.
	if out.ObservedAt > 0 && time.Now().UnixNano()-out.ObservedAt >= state.ExecRetention.Nanoseconds() {
		result.Ended, result.NextOffset = true, in.Offset
		result.Availability = "expired"
		result.UnavailableReason = "RETENTION_WINDOW_ELAPSED"
		return privateReadReply(ctx, s, principal.TokenID, result)
	}
	// Preserve the 16MiB native pagination contract while the exact
	// admitted Box exists. The private 1MiB archive is a separate
	// recovery prefix, not a replacement for live native evidence.
	box, ownedErr := s.Store.OwnedBox(ctx, principal.Layer, original.BoxUUID)
	missingReason := "BOX_REMOVED_OUTPUT_NOT_ARCHIVED"
	if ownedErr == nil {
		if nativeErr := observation.exact(ctx, s, box); nativeErr == nil {
			missingReason = "NATIVE_RECORDED_OUTPUT_MISSING"
			if path == "" {
				missingReason = "NO_NATIVE_RECORDED_STREAM_PATH"
			} else {
				if in.Offset == native.MaxRecordedOutputBytes {
					result.Ended, result.Truncated = true, true
					result.NextOffset = in.Offset
					return privateReadReply(ctx, s, principal.TokenID, result)
				}
				var data []byte
				var ended bool
				var readErr error
				if in.Tail {
					var prefix bool
					data, result.Offset, prefix, readErr = observation.session.RecordedOutputTail(ctx, path, in.Limit)
					ended = true
					if prefix || out.Truncated {
						result.TailScope = "bounded_prefix"
						result.Truncated = true
					} else {
						result.TailScope = "whole_stream"
					}
				} else {
					data, ended, readErr = observation.session.RecordedOutput(ctx, path, in.Offset, in.Limit)
				}
				if readErr == nil {
					observation.nativeBox = &box
					result.Source = "native"
					result.ContentBase64, result.Text, result.Format, result.FormatFallback = outputEncoding(data, in.Format)
					result.NextOffset = result.Offset + int64(len(data))
					result.Ended = ended
					if result.NextOffset >= native.MaxRecordedOutputBytes && !ended {
						result.Ended, result.Truncated = true, true
					}
					return privateReadReply(ctx, s, principal.TokenID, result)
				}
				if !errors.Is(readErr, native.ErrRecordedOutputUnavailable) {
					return nil, operationOutputPage{}, readErr
				}
			}
		} else {
			missingReason = "EXACT_NATIVE_BOX_NOT_AVAILABLE"
		}
	} else if !errors.Is(ownedErr, state.ErrNotFound) {
		return nil, operationOutputPage{}, ownedErr
	}
	// With no readable native stream, use only the original authorized
	// private archive. Do not resolve caller-selected or guest paths.
	archive, ended, truncated, found, archiveErr := s.readExecArchive(original.ID, in.Stream, in.Offset, in.Limit)
	if in.Tail {
		archive, result.Offset, truncated, found, archiveErr = s.readExecArchiveTail(original.ID, in.Stream, in.Limit)
		ended = true
		if truncated || out.Truncated {
			result.TailScope = "bounded_prefix"
		} else {
			result.TailScope = "whole_stream"
		}
	}
	if archiveErr != nil {
		return nil, operationOutputPage{}, archiveErr
	}
	if found {
		result.Source = "archive"
		result.ContentBase64, result.Text, result.Format, result.FormatFallback = outputEncoding(archive, in.Format)
		result.NextOffset = result.Offset + int64(len(archive))
		result.Ended = ended
		result.Truncated = result.Truncated || truncated
		return privateReadReply(ctx, s, principal.TokenID, result)
	}
	result.TailScope = ""
	result.Availability, result.UnavailableReason, result.Ended = "unavailable", missingReason, true
	result.NextOffset = in.Offset
	return privateReadReply(ctx, s, principal.TokenID, result)

}
