package control

import (
	"context"
	"encoding/base64"
	"errors"
	"path"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

// A batch item is one bounded single-file read. No recursive batches or
// mutation/preview payloads are admitted by its closed mode schema.
type fileReadItem struct {
	Format     string `json:"format,omitempty"`
	Mode       string `json:"mode"`
	BoxID      string `json:"box_id,omitempty"`
	Path       string `json:"path,omitempty"`
	URI        string `json:"uri,omitempty"`
	Offset     int64  `json:"offset,omitempty"`
	Length     int    `json:"length,omitempty"`
	FirstLine  int64  `json:"first_line,omitempty"`
	StartLine  int64  `json:"start_line,omitempty"`
	LineCount  int    `json:"line_count,omitempty"`
	ByteBudget int64  `json:"byte_budget,omitempty"`
}

func (in fileReadInput) single() fileReadItem {
	return fileReadItem{Mode: in.Mode, Format: in.Format, BoxID: in.BoxID, Path: in.Path, URI: in.URI, Offset: in.Offset, Length: in.Length, FirstLine: in.FirstLine, StartLine: in.StartLine, LineCount: in.LineCount, ByteBudget: in.ByteBudget}
}

func (in fileReadItem) reference() (fileResourceRef, error) {
	if in.URI != "" {
		if in.BoxID != "" || in.Path != "" {
			return fileResourceRef{}, state.ErrInvalid
		}
		ref, ok := parseFileResourceURI(in.URI)
		if !ok {
			return fileResourceRef{}, state.ErrInvalid
		}
		return ref, nil
	}
	if in.BoxID == "" || !validWorkflowPath(in.Path) {
		return fileResourceRef{}, state.ErrInvalid
	}
	return fileResourceRef{boxID: in.BoxID, path: in.Path}, nil
}

func (in fileReadItem) valid() bool {
	if in.Format != "" && (in.Mode != "bytes" || (in.Format != "text" && in.Format != "base64")) {
		return false
	}
	if in.Offset < 0 || in.Offset > 1<<30 || in.Length < 0 || in.Length > native.MaxGuestFileBytes ||
		in.StartLine < 0 || in.StartLine > native.MaxGuestScanBytes || in.FirstLine < 0 || in.FirstLine > native.MaxGuestScanBytes ||
		in.FirstLine > 0 && in.StartLine > 0 || in.LineCount < 0 || in.LineCount > readWindowMaxLines || in.ByteBudget < 0 || in.ByteBudget > native.MaxGuestScanBytes {
		return false
	}
	if _, e := in.reference(); e != nil {
		return false
	}
	switch in.Mode {
	case "bytes", "text", "lines", "head", "tail", "digest":
		return true
	}
	return false
}

func validReadWorkflow(in fileReadInput) bool {
	if in.Mode == "batch" && len(in.Items) > 0 {
		if len(in.Items) > 16 || in.BoxID != "" || in.Path != "" || in.URI != "" || len(in.Paths) > 0 {
			return false
		}
		for _, item := range in.Items {
			if !item.valid() {
				return false
			}
		}
		return true
	}
	if in.Mode == "batch" || in.Mode == "batch_read" {
		if in.BoxID == "" || len(in.Paths) < 1 || len(in.Paths) > 16 || in.Length < 0 || in.Length > native.MaxGuestFileBytes {
			return false
		}
		for _, p := range in.Paths {
			if !validWorkflowPath(p) {
				return false
			}
		}
		return true
	}
	if in.Mode == "preview" {
		return in.BoxID != "" && validWorkflowPath(in.Path) && validPreviewHunks(in.Hunks)
	}
	return in.single().valid()
}

func addReadPageFields(out workflowMap, page native.GuestFilePage, text bool) error {
	out["size"] = page.Size
	out["offset"] = page.Offset
	out["ended"] = page.Ended
	out["whole_file"] = page.WholeFile
	out["complete"] = page.WholeFile
	if !page.WholeFile {
		out["incomplete_reason"] = "paged_read"
	}
	out["page_sha256"] = page.PageSHA256
	out["covered_bytes"] = len(page.Data)
	if text {
		if !readWindowText(string(page.Data)) {
			return failure("FILE_TEXT_INVALID", "CALLER_INPUT", "NOT_ADMITTED", "Selected bytes are not a complete UTF-8 text page; use bytes mode or change the page boundary.", noNext("CORRECT_INPUT"))
		}
		out["text"] = string(page.Data)
	} else {
		out["data_base64"] = base64.StdEncoding.EncodeToString(page.Data)
	}
	return nil
}

func (q fileWorkflowScope) readLink(p string, size int64) *mcp.ResourceLink {
	return fileResourceLink(fileResourceRef{q.box.UUID, q.box.Incarnation, p}, path.Base(p), size)
}

func (s *Service) readFileWorkflow(ctx context.Context, req *mcp.CallToolRequest, p RequestPrincipal, in fileReadInput) (*mcp.CallToolResult, workflowMap, error) {
	if !validReadWorkflow(in) {
		return nil, nil, state.ErrInvalid
	}
	if in.Mode == "batch" && len(in.Items) > 0 {
		return s.readFileItems(ctx, req, p, in.Items, in.IncludeResourceLinks)
	}
	ref := fileResourceRef{boxID: in.BoxID, path: in.Path}
	if in.Mode != "batch" && in.Mode != "batch_read" && in.Mode != "preview" {
		var e error
		ref, e = in.single().reference()
		if e != nil {
			return nil, nil, e
		}
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	q, err := s.beginFileWorkflow(ctx, p, ref.boxID, ref.incarnation)
	if err != nil {
		return nil, nil, err
	}
	out, err := q.result(ref.path, in.Mode)
	if err != nil {
		return nil, nil, err
	}
	links := []*mcp.ResourceLink{}
	link := func(p string, size int64) {
		if l := q.readLink(p, size); l != nil {
			links = append(links, l)
		}
	}
	switch in.Mode {
	case "batch", "batch_read":
		delete(out, "path")
		length := in.Length
		if length == 0 {
			length = 16384
		}
		budget := native.MaxGuestFileBytes
		complete := true
		rows := make([]workflowMap, 0, len(in.Paths))
		for _, v := range in.Paths {
			if e := q.verify(ctx); e != nil {
				return nil, nil, e
			}
			row := workflowMap{"path": v, "complete": false}
			if budget == 0 {
				row["incomplete_reason"] = "byte_budget"
			} else {
				page, e := s.Native.ReadGuestFile(ctx, q.box.Name, q.box.UUID, v, 0, min(length, budget))
				if e != nil {
					row["error"] = "FILE_UNAVAILABLE"
				} else {
					if e = addReadPageFields(row, page, false); e != nil {
						return nil, nil, e
					}
					budget -= len(page.Data)
					row["complete"] = page.WholeFile
					if !page.WholeFile {
						row["incomplete_reason"] = "byte_budget"
					}
					link(v, page.Size)
				}
			}
			complete = complete && row["complete"].(bool)
			rows = append(rows, row)
		}
		out["items"] = rows
		out["covered_bytes"] = native.MaxGuestFileBytes - budget
		out["complete"] = complete
	case "preview":
		page, e := s.Native.ReadGuestFile(ctx, q.box.Name, q.box.UUID, in.Path, 0, native.MaxGuestFileBytes)
		if e != nil {
			return nil, nil, e
		}
		preview, e := previewReadPage(page, in.Hunks)
		if e != nil {
			return nil, nil, e
		}
		out["base_bytes"] = preview.BaseBytes
		out["proposed_bytes"] = preview.ProposedBytes
		out["base_sha256"] = preview.BaseSHA256
		out["proposed_sha256"] = preview.ProposedSHA256
		out["diff"] = preview.Diff
		out["covered_bytes"] = page.Size
		out["complete"] = true
		out["applied"] = false
		link(in.Path, page.Size)
	default:
		budget := newFileReadBudget()
		l, e := q.observeFileRead(ctx, in.single(), ref.path, &budget, out)
		if e != nil {
			return nil, nil, e
		}
		if l != nil {
			links = append(links, l)
		}
	}
	verifyCtx, stop := context.WithTimeout(parent, 5*time.Second)
	defer stop()
	if err = q.verify(verifyCtx); err != nil {
		return nil, nil, err
	}
	return workflowReply(verifyCtx, s, req, p, out, requestedFileResourceLinks(in.IncludeResourceLinks, links))
}

// previewReadPage requires one complete observation; no partially read file
// can serve as the base of a proposed edit.
func previewReadPage(page native.GuestFilePage, hunks []literalPreviewHunk) (literalPreview, error) {
	var zero literalPreview
	if !page.WholeFile || !page.Ended || page.Offset != 0 || page.Size != int64(len(page.Data)) || len(page.Data) > previewMaxBytes {
		return zero, failure("PREVIEW_BASE_INCOMPLETE", "RESOURCE_PRECONDITION", "NOT_ADMITTED", "Preview requires one complete file of at most 64 KiB.", noNext("CORRECT_INPUT"))
	}
	preview, err := previewLiteralEdits(string(page.Data), hunks)
	if errors.Is(err, errPreviewConflict) {
		return zero, failure("PREVIEW_CONFLICT", "CALLER_INPUT", "NOT_ADMITTED", "Preview hunk is missing, ambiguous or overlaps another hunk in the observed base.", noNext("CORRECT_INPUT"))
	}
	if err != nil {
		return zero, failure("PREVIEW_INVALID_TEXT_OR_DELTA", "CALLER_INPUT", "NOT_ADMITTED", "Preview requires bounded valid UTF-8 base and literal hunks.", noNext("CORRECT_INPUT"))
	}
	if preview.BaseSHA256 != page.PageSHA256 {
		return zero, native.ErrUnverified
	}
	return preview, nil
}
