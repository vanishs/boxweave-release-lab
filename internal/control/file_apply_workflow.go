package control

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

type fileApplyItem struct {
	Permissions   *uint32 `json:"permissions,omitempty"`
	Mode          string  `json:"mode"`
	Path          string  `json:"path"`
	ContentBase64 string  `json:"content_base64,omitempty"`
	ContentText   *string `json:"content_text,omitempty"`
}
type fileApplyIntentItem struct {
	Permissions *uint32 `json:"permissions,omitempty"`
	Mode        string  `json:"mode"`
	Path        string  `json:"path"`
	Bytes       int     `json:"bytes"`
	SHA256      string  `json:"sha256,omitempty"`
}

// Decode either wire representation to the same durable byte intent.
func decodeFileContent(encoded string, plain *string, limit int) ([]byte, error) {
	if plain != nil {
		if encoded != "" || len(*plain) > limit || !utf8.ValidString(*plain) {
			return nil, state.ErrInvalid
		}
		return []byte(*plain), nil
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return nil, state.ErrInvalid
	}
	data, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || len(data) > limit {
		return nil, state.ErrInvalid
	}
	return data, nil
}
func prepareFileBatch(items []fileApplyItem) ([]fileApplyIntentItem, [][]byte, error) {
	if len(items) < 1 || len(items) > 16 {
		return nil, nil, state.ErrInvalid
	}
	intents := make([]fileApplyIntentItem, len(items))
	data := make([][]byte, len(items))
	remaining := native.MaxGuestFileBytes
	for i, item := range items {
		if !validWorkflowPath(item.Path) || (item.Permissions != nil && *item.Permissions > 0777) {
			return nil, nil, state.ErrInvalid
		}
		intents[i] = fileApplyIntentItem{Mode: item.Mode, Path: item.Path, Permissions: item.Permissions}
		switch item.Mode {
		case "mkdir":
			if item.ContentBase64 != "" || item.ContentText != nil || item.Permissions != nil {
				return nil, nil, state.ErrInvalid
			}
		case "create":
			b, e := decodeFileContent(item.ContentBase64, item.ContentText, remaining)
			if e != nil {
				return nil, nil, state.ErrInvalid
			}
			remaining -= len(b)
			sum := sha256.Sum256(b)
			intents[i].Bytes = len(b)
			intents[i].SHA256 = hex.EncodeToString(sum[:])
			data[i] = b
		default:
			return nil, nil, state.ErrInvalid
		}
	}
	return intents, data, nil
}
func (s *Service) applyFileWorkflow(ctx context.Context, req *mcp.CallToolRequest, in fileApplyInput) (*mcp.CallToolResult, state.Receipt, error) {
	items := in.Items
	if in.Mode == "mkdir" {
		items = []fileApplyItem{{Mode: "mkdir", Path: in.Path}}
	}
	intentItems, payloads, e := prepareFileBatch(items)
	if e != nil {
		return nil, state.Receipt{}, e
	}
	intent := struct {
		BoxID string                `json:"box_id"`
		Mode  string                `json:"mode"`
		Items []fileApplyIntentItem `json:"items"`
	}{in.BoxID, in.Mode, intentItems}
	original, duplicate, e := s.replayNative(ctx, req, "box_file_apply", in.IdempotencyKey, in.BoxID, in.WorkRef, in.AgentRef, intent)
	if e != nil {
		return nil, state.Receipt{}, e
	}
	if duplicate {
		return &mcp.CallToolResult{}, original, nil
	}
	box, e := s.readOwned(ctx, req, in.BoxID)
	if e != nil {
		return nil, state.Receipt{}, e
	}
	rec, e := s.admitNative(ctx, req, "box_file_apply", in.IdempotencyKey, box.UUID, box.Incarnation, "box:"+box.Name, in.WorkRef, in.AgentRef, intent)
	if e != nil {
		return nil, state.Receipt{}, e
	}
	effects := make([]func(context.Context) error, len(items))
	for i, item := range items {
		data := payloads[i]
		effects[i] = func(ctx context.Context) error {
			var e error
			if item.Mode == "mkdir" {
				e = s.Native.MkdirGuestFile(ctx, box.Name, box.UUID, item.Path)
			} else {
				e = s.Native.CreateGuestFileWithMode(ctx, box.Name, box.UUID, item.Path, data, item.Permissions)
			}
			if errors.Is(e, native.ErrGuestFileExists) {
				return state.PreDispatchError{Class: "SFTP_EXCLUSIVE_TARGET_EXISTS"}
			}
			if errors.Is(e, native.ErrGuestFilePreDispatchDenied) {
				return state.PreDispatchError{Class: "SFTP_GUEST_FILE_PREFLIGHT_DENIED"}
			}
			return e
		}
	}
	if in.Mode == "mkdir" {
		e = s.worker().SubmitGuestDirectoryCreate(rec.ID, box, effects[0])
	} else {
		e = s.worker().SubmitGuestFileBatch(rec.ID, box, effects)
	}
	if e != nil {
		return &mcp.CallToolResult{}, rec, errors.Join(e, state.ErrState)
	}
	return &mcp.CallToolResult{}, rec, nil
}
