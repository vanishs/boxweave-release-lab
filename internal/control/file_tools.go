package control

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

type fileListInput struct {
	IncludeResourceLinks bool     `json:"include_resource_links,omitempty" jsonschema:"Include typed MCP resource links in addition to the inline result (default false)."`
	Mode                 string   `json:"mode,omitempty"`
	Depth                int      `json:"depth,omitempty"`
	Paths                []string `json:"paths,omitempty"`
	BoxID                string   `json:"box_id,omitempty"`
	Path                 string   `json:"path,omitempty"`
	Cursor               string   `json:"cursor,omitempty"`
	Limit                int      `json:"limit,omitempty"`
}

type fileListResult struct {
	TrackingID         string                  `json:"tracking_id"`
	BoxID              string                  `json:"box_id"`
	Path               string                  `json:"path"`
	Entries            []native.GuestFileEntry `json:"entries"`
	NextCursor         string                  `json:"next_cursor,omitempty"`
	ConsistentSnapshot bool                    `json:"consistent_snapshot"`
}

type fileReadInput struct {
	Format               string         `json:"format,omitempty"`
	IncludeResourceLinks bool           `json:"include_resource_links,omitempty" jsonschema:"Include typed MCP resource links in addition to the inline result."`
	URI                  string         `json:"uri,omitempty"`
	FirstLine            int64          `json:"first_line,omitempty"`
	Items                []fileReadItem `json:"items,omitempty"`

	Mode       string               `json:"mode,omitempty"`
	BoxID      string               `json:"box_id"`
	Path       string               `json:"path,omitempty"`
	Paths      []string             `json:"paths,omitempty"`
	Offset     int64                `json:"offset,omitempty"`
	Length     int                  `json:"length,omitempty"`
	StartLine  int64                `json:"start_line,omitempty"`
	LineCount  int                  `json:"line_count,omitempty"`
	ByteBudget int64                `json:"byte_budget,omitempty"`
	Hunks      []literalPreviewHunk `json:"hunks,omitempty"`
}

type fileReadResult struct {
	TrackingID string `json:"tracking_id"`
	BoxID      string `json:"box_id"`
	Path       string `json:"path"`
	DataBase64 string `json:"data_base64"`
	Size       int64  `json:"size"`
	Offset     int64  `json:"offset"`
	Ended      bool   `json:"ended"`
	WholeFile  bool   `json:"whole_file"`
	PageSHA256 string `json:"page_sha256"`
}

type fileApplyInput struct {
	Permissions    *uint32         `json:"permissions,omitempty"`
	Items          []fileApplyItem `json:"items,omitempty"`
	BoxID          string          `json:"box_id"`
	Path           string          `json:"path,omitempty"`
	Mode           string          `json:"mode"`
	ContentBase64  string          `json:"content_base64,omitempty"`
	ContentText    *string         `json:"content_text,omitempty"`
	IdempotencyKey string          `json:"idempotency_key"`
	WorkRef        string          `json:"work_ref,omitempty"`
	AgentRef       string          `json:"agent_ref,omitempty"`
}

func (s *Service) registerFileTools(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{
		Name:        "box_file_list",
		Description: "List an owned Guest directory (legacy pagination or mode=list); stat, tree and batch_stat return bounded metadata with explicit coverage. Inline metadata by default; include_resource_links=true additionally advertises eligible typed resource links. No host paths or symlink traversal.",
		Annotations: readToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in fileListInput) (*mcp.CallToolResult, workflowMap, error) {
		principal, err := s.requestPrincipal(req)
		if err != nil {
			return nil, nil, err
		}
		if in.Mode != "" {
			return s.fileBrowse(ctx, req, principal, in)
		}
		if !native.SafeGuestFilePath(in.Path) || in.BoxID == "" {
			return nil, nil, state.ErrInvalid
		}
		box, err := s.readOwned(ctx, req, in.BoxID)
		if err != nil {
			return nil, nil, err
		}
		stamp, err := s.Store.FileLifecycleStamp(ctx, box)
		if err != nil {
			return nil, nil, err
		}
		page, err := s.Native.ListGuestFiles(ctx, box.Name, box.UUID, in.Path, in.Cursor, in.Limit)
		if err != nil {
			return nil, nil, err
		}
		// Check the active ledger incarnation again before returning private data.
		current, err := s.readOwnedLedger(ctx, req, in.BoxID)
		if err != nil {
			return nil, nil, err
		}
		if current != box {
			return nil, nil, state.ErrState
		}
		endStamp, err := s.Store.FileLifecycleStamp(ctx, current)
		if err != nil {
			return nil, nil, err
		}
		if endStamp != stamp {
			return nil, nil, state.ErrResourceLocked
		}
		tracking, err := newTrackingID()
		if err != nil {
			return nil, nil, err
		}
		out := fileListResult{
			TrackingID: tracking, BoxID: box.UUID, Path: in.Path,
			Entries: page.Entries, NextCursor: page.NextCursor,
			ConsistentSnapshot: page.ConsistentSnapshot,
		}
		links := directoryResourceLinks(box.UUID, box.Incarnation, in.Path, page.Entries)
		m, err := workflowLegacyMap(out)
		if err != nil {
			return nil, nil, err
		}
		return resourceLinksReply(ctx, s, req, principal, m, requestedFileResourceLinks(in.IncludeResourceLinks, links))
	})

	addStrictTool(server, &mcp.Tool{
		Name:        "box_file_read",
		Description: "Read an exact owned Guest regular file by box_id/path or canonical URI: legacy or bytes pages, UTF-8 text, lines/head/tail, ordered batch items (or same-Box paths alias), bounded digest and read-only literal diff preview. Inline result by default; include_resource_links=true also returns typed resource links. Explicit partial coverage; no invented whole-file hash or edit effect.",
		Annotations: readToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in fileReadInput) (*mcp.CallToolResult, workflowMap, error) {
		principal, err := s.requestPrincipal(req)
		if err != nil {
			return nil, nil, err
		}
		if in.Mode != "" {
			return s.readFileWorkflow(ctx, req, principal, in)
		}
		if !native.SafeGuestFilePath(in.Path) || in.BoxID == "" {
			return nil, nil, state.ErrInvalid
		}
		if in.Length == 0 {
			in.Length = 16384
		}
		box, page, err := s.readFilePage(ctx, principal, in.BoxID, "", in.Path, in.Offset, in.Length)
		if err != nil {
			return nil, nil, err
		}
		tracking, err := newTrackingID()
		if err != nil {
			return nil, nil, err
		}
		out := fileReadResult{
			TrackingID: tracking, BoxID: box.UUID, Path: in.Path,
			DataBase64: base64.StdEncoding.EncodeToString(page.Data),
			Size:       page.Size, Offset: page.Offset, Ended: page.Ended,
			WholeFile: page.WholeFile, PageSHA256: page.PageSHA256,
		}
		var links []*mcp.ResourceLink
		if link := fileResourceLink(fileResourceRef{box.UUID, box.Incarnation, in.Path}, path.Base(in.Path), page.Size); link != nil {
			links = append(links, link)
		}
		m, err := workflowLegacyMap(out)
		if err != nil {
			return nil, nil, err
		}
		return resourceLinksReply(ctx, s, req, principal, m, requestedFileResourceLinks(in.IncludeResourceLinks, links))
	})

	addStrictTool(server, &mcp.Tool{
		Name:        "box_file_apply",
		Description: "Create an owned guest regular file with exclusive SFTP O_EXCL and verified readback; modes create, mkdir and batch_create. Create accepts content_text or content_base64 (omitting both creates an empty file). Direct create/batch payload limit is 65536 raw bytes total; use box_file_transfer for larger files. Batches stop at first refusal or uncertain effect and keep ordered original evidence. Replace/delete return UNSUPPORTED because atomic conditional safety is unproven. No host file access or guest patch agent.",
		Annotations: mutationAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in fileApplyInput) (*mcp.CallToolResult, state.Receipt, error) {
		if _, err := s.requestPrincipal(req); err != nil {
			return nil, state.Receipt{}, err
		}
		if in.Mode == "mkdir" || in.Mode == "batch_create" {
			return s.applyFileWorkflow(ctx, req, in)
		}
		if in.BoxID == "" || !native.SafeGuestFilePath(in.Path) ||
			(in.Mode != "create" && in.Mode != "replace" && in.Mode != "delete") {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		if in.Mode != "create" {
			return nil, state.Receipt{}, fmt.Errorf("UNSUPPORTED: native SFTP cannot atomically condition replace/delete against a concurrent Guest writer: %w", native.ErrNativeUnsupported)
		}
		if in.Permissions != nil && *in.Permissions > 0777 {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		payload, err := decodeFileContent(in.ContentBase64, in.ContentText, native.MaxGuestFileBytes)
		if err != nil {
			return nil, state.Receipt{}, state.ErrInvalid
		}
		sum := sha256.Sum256(payload)
		intent := struct {
			BoxID       string  `json:"box_id"`
			Path        string  `json:"path"`
			Mode        string  `json:"mode"`
			Bytes       int     `json:"bytes"`
			SHA256      string  `json:"sha256"`
			Permissions *uint32 `json:"permissions,omitempty"`
		}{in.BoxID, in.Path, "create", len(payload), hex.EncodeToString(sum[:]), in.Permissions}
		// Check the durable original BEFORE native Box preflight: a vanished
		// Box never changes the authority or meaning of an original receipt.
		original, duplicate, err := s.replayNative(ctx, req, "box_file_apply",
			in.IdempotencyKey, in.BoxID, in.WorkRef, in.AgentRef, intent)
		if err != nil {
			return nil, state.Receipt{}, err
		}
		if duplicate {
			return &mcp.CallToolResult{}, original, nil
		}
		box, err := s.readOwned(ctx, req, in.BoxID)
		if err != nil {
			return nil, state.Receipt{}, err
		}
		rec, err := s.admitNative(ctx, req, "box_file_apply", in.IdempotencyKey,
			box.UUID, box.Incarnation, "box:"+box.Name,
			in.WorkRef, in.AgentRef, intent)
		if err != nil {
			return nil, state.Receipt{}, err
		}
		// SFTP is synchronous and has no Incus Operation ID. Claim and
		// finalization are durable; any lost reply/write is kept UNKNOWN.
		effect := func(eCtx context.Context) error {
			err := s.Native.CreateGuestFileWithMode(eCtx, box.Name, box.UUID, in.Path, payload, in.Permissions)
			if errors.Is(err, native.ErrGuestFileExists) {
				return state.PreDispatchError{Class: "SFTP_EXCLUSIVE_FILE_ALREADY_EXISTS"}
			}
			if errors.Is(err, native.ErrGuestFilePreDispatchDenied) {
				return state.PreDispatchError{Class: "SFTP_GUEST_FILE_PREFLIGHT_DENIED"}
			}
			return err
		}
		if err := s.worker().SubmitGuestFileCreate(rec.ID, box, effect); err != nil {
			return &mcp.CallToolResult{}, rec, errors.Join(err, state.ErrState)
		}
		return &mcp.CallToolResult{}, rec, nil
	})
}

// readFilePage is the common authorized Tool/Resource read path. A resource
// supplies its exact incarnation; legacy tools resolve the current owned UUID.
func (s *Service) readFilePage(ctx context.Context, p RequestPrincipal, uuid, incarnation, filePath string, offset int64, length int) (state.OwnedBox, native.GuestFilePage, error) {
	var empty state.OwnedBox
	var zero native.GuestFilePage
	if err := s.Store.RequireActiveTokenID(ctx, p.TokenID); err != nil {
		return empty, zero, err
	}
	box, err := s.readOwnedLedgerFor(ctx, p, uuid)
	if err != nil {
		return empty, zero, err
	}
	if incarnation != "" && box.Incarnation != incarnation {
		return empty, zero, state.ErrNotFound
	}
	if _, _, err = s.Native.GetExactBox(ctx, box.Name, box.UUID); err != nil {
		return empty, zero, err
	}
	stamp, err := s.Store.FileLifecycleStamp(ctx, box)
	if err != nil {
		return empty, zero, err
	}
	page, err := s.Native.ReadGuestFile(ctx, box.Name, box.UUID, filePath, offset, length)
	if err != nil {
		return empty, zero, err
	}
	current, err := s.readOwnedLedgerFor(ctx, p, uuid)
	if err != nil {
		return empty, zero, err
	}
	if current != box {
		return empty, zero, state.ErrState
	}
	endStamp, err := s.Store.FileLifecycleStamp(ctx, current)
	if err != nil {
		return empty, zero, err
	}
	if stamp != endStamp {
		return empty, zero, state.ErrResourceLocked
	}
	if err = s.Store.RequireActiveTokenID(ctx, p.TokenID); err != nil {
		return empty, zero, err
	}
	return box, page, nil
}
