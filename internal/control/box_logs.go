package control

import (
	"context"
	"encoding/base64"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

type boxLogInput struct {
	Format  string `json:"format,omitempty"`
	BoxID   string `json:"box_id"`
	Mode    string `json:"mode" jsonschema:"list, instance, or console; offset is an entry index for list and a raw byte offset otherwise."`
	LogName string `json:"log_name,omitempty"`
	Offset  int64  `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

type boxLogResult struct {
	TrackingID string            `json:"tracking_id"`
	BoxID      string            `json:"box_id"`
	Log        native.BoxLogPage `json:"log"`
}

func (s *Service) registerBoxLogTool(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "box_log_read",
		Description: "List native instance logs or read one named instance log or console log for an exact owned Box. Bounded raw bytes (default base64, format=text for UTF-8 with lossless base64 fallback), or bounded names; offsets refer to the current observed stream, which may rotate. No log deletion or Exec output (use operation_output_get).",
		Annotations: readToolAnnotations()},
		func(ctx context.Context, req *mcp.CallToolRequest, in boxLogInput) (*mcp.CallToolResult, boxLogResult, error) {
			principal, err := s.requestPrincipal(req)
			if err != nil {
				return nil, boxLogResult{}, err
			}
			if in.Format != "" && in.Format != "base64" && in.Format != "text" {
				return nil, boxLogResult{}, inputFieldFailure("format", "Use base64 or text.")
			}
			if in.Mode == "list" && in.Format != "" {
				return nil, boxLogResult{}, inputFieldFailure("format", "Omit format for list mode.")
			}
			limit, ok := native.LogPageLimit(in.Mode, in.LogName, in.Offset, in.Limit)
			if !ok {
				return nil, boxLogResult{}, state.ErrInvalid
			}
			box, err := s.readOwnedLedger(ctx, req, in.BoxID)
			if err != nil {
				return nil, boxLogResult{}, err
			}
			if principal.Layer != s.Native.Project || box.Incarnation == "" {
				return nil, boxLogResult{}, native.ErrNotOwned
			}
			page, err := s.Native.ReadExactBoxLog(ctx, box.Name, box.UUID, in.Mode, in.LogName, in.Offset, limit)
			if err != nil {
				return nil, boxLogResult{}, err
			}
			if in.Format != "" {
				data, err := base64.StdEncoding.DecodeString(page.ContentBase64)
				if err != nil {
					return nil, boxLogResult{}, native.ErrUnverified
				}
				page.ContentBase64, page.Text, page.Format, page.FormatFallback = outputEncoding(data, in.Format)
			}
			current, err := s.readOwnedLedger(ctx, req, in.BoxID)
			if err != nil {
				return nil, boxLogResult{}, err
			}
			if current.UUID != box.UUID || current.Name != box.Name || current.Incarnation != box.Incarnation {
				return nil, boxLogResult{}, native.ErrNotOwned
			}
			tracking, err := newTrackingID()
			if err != nil {
				return nil, boxLogResult{}, err
			}
			return privateReadReply(ctx, s, principal.TokenID, boxLogResult{TrackingID: tracking, BoxID: box.UUID, Log: page})
		})
}
