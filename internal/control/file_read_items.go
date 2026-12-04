package control

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

// Shared across every item, including differing exact owned Box references.
type fileReadBudget struct {
	raw  int
	scan int64
}

func newFileReadBudget() fileReadBudget {
	return fileReadBudget{native.MaxGuestFileBytes, native.MaxGuestScanBytes}
}

func (q fileWorkflowScope) observeFileRead(ctx context.Context, in fileReadItem, p string, b *fileReadBudget, out workflowMap) (*mcp.ResourceLink, error) {
	s := q.svc
	exhausted := func(reason string) (*mcp.ResourceLink, error) {
		out["covered_bytes"] = 0
		out["complete"] = false
		out["incomplete_reason"] = reason
		return nil, nil
	}
	if b.scan <= 0 {
		return exhausted("scan_budget")
	}
	switch in.Mode {
	case "bytes", "text":
		if b.raw == 0 {
			return exhausted("byte_budget")
		}
		length := in.Length
		if length == 0 {
			length = 16384
		}
		length = min(length, b.raw, int(b.scan))
		page, e := s.Native.ReadGuestFile(ctx, q.box.Name, q.box.UUID, p, in.Offset, length)
		if e != nil {
			b.scan -= int64(length)
			return nil, e
		}
		b.scan -= int64(len(page.Data))
		if e = addReadPageFields(out, page, in.Mode == "text"); e != nil {
			return nil, e
		}
		if in.Format != "" {
			encoded, plain, format, reason := outputEncoding(page.Data, in.Format)
			out["format"] = format
			if plain != nil {
				delete(out, "data_base64")
				out["text"] = *plain
			} else {
				out["data_base64"] = encoded
			}
			if reason != "" {
				out["fallback_reason"] = reason
			}
		}
		b.raw -= len(page.Data)
		return q.readLink(p, page.Size), nil
	case "lines", "head", "tail":
		if b.raw == 0 {
			return exhausted("byte_budget")
		}
		start, count := in.StartLine, in.LineCount
		if in.FirstLine != 0 {
			start = in.FirstLine
		}
		if start == 0 {
			start = 1
		}
		if count == 0 {
			count = 20
		}
		w := newReadLineWindow(start, count, in.Mode == "tail")
		w.maxBytes = b.raw
		meta, covered, scanned, eof, reason, e := s.Native.VisitGuestLines(ctx, q.box.Name, q.box.UUID, p, b.scan, w.visit)
		if e != nil {
			b.scan = 0
			return nil, e
		}
		b.scan -= scanned
		rows, complete, reason := w.finish(eof, reason)
		for _, row := range rows {
			b.raw -= len(row.Text)
		}
		out["lines"] = rows
		out["size"] = meta.Size
		out["covered_bytes"] = covered
		out["scanned_bytes"] = scanned
		out["source_complete"] = eof
		out["complete"] = complete
		if reason != "" {
			out["incomplete_reason"] = reason
		}
		return q.readLink(p, meta.Size), nil
	case "digest":
		budget := in.ByteBudget
		if budget == 0 {
			budget = native.MaxGuestScanBytes
		}
		budget = min(budget, b.scan)
		obs, e := s.Native.DigestGuestFile(ctx, q.box.Name, q.box.UUID, p, budget)
		if e != nil {
			b.scan -= budget
			return nil, e
		}
		b.scan -= obs.CoveredBytes
		out["size"] = obs.Metadata.Size
		out["covered_bytes"] = obs.CoveredBytes
		out["complete"] = obs.Complete
		if obs.Complete {
			out["sha256"] = obs.SHA256
		} else {
			out["prefix_sha256"] = obs.SHA256
			out["incomplete_reason"] = "byte_budget"
		}
		return q.readLink(p, obs.Metadata.Size), nil
	}
	return nil, state.ErrInvalid
}

func (s *Service) readFileItems(parent context.Context, req *mcp.CallToolRequest, p RequestPrincipal, items []fileReadItem, includeLinks bool) (*mcp.CallToolResult, workflowMap, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	tracking, e := newTrackingID()
	if e != nil {
		return nil, nil, e
	}
	budget := newFileReadBudget()
	rows := make([]workflowMap, 0, len(items))
	links := []*mcp.ResourceLink{}
	scopes := map[string]fileWorkflowScope{}
	complete := true
	var covered int64
	for i, item := range items {
		ref, e := item.reference()
		if e != nil {
			return nil, nil, e
		}
		row := workflowMap{"index": i, "mode": item.Mode, "complete": false}
		q, e := s.beginFileWorkflow(ctx, p, ref.boxID, ref.incarnation)
		if e != nil {
			row["error"] = "FILE_UNAVAILABLE"
			rows = append(rows, row)
			complete = false
			continue
		}
		if old, ok := scopes[q.box.UUID]; ok && (old.box != q.box || old.stamp != q.stamp) {
			return nil, nil, state.ErrResourceLocked
		}
		scopes[q.box.UUID] = q
		row["box_id"] = q.box.UUID
		row["incarnation"] = q.box.Incarnation
		row["path"] = ref.path
		row["consistent_snapshot"] = false
		l, e := q.observeFileRead(ctx, item, ref.path, &budget, row)
		if e != nil {
			// Never return a partially assembled row from an unsuccessful observation.
			row = workflowMap{"index": i, "mode": item.Mode, "complete": false, "error": "FILE_UNAVAILABLE_OR_INVALID_TEXT"}
		} else {
			switch n := row["covered_bytes"].(type) {
			case int:
				covered += int64(n)
			case int64:
				covered += n
			}
			if l != nil {
				links = append(links, l)
			}
		}
		complete = complete && row["complete"] == true
		rows = append(rows, row)
	}
	verifyCtx, stop := context.WithTimeout(parent, 5*time.Second)
	defer stop()
	for _, q := range scopes {
		if e = q.verify(verifyCtx); e != nil {
			return nil, nil, e
		}
	}
	return workflowReply(verifyCtx, s, req, p, workflowMap{
		"tracking_id": tracking, "mode": "batch", "items": rows, "complete": complete,
		"consistent_snapshot": false, "covered_bytes": covered, "returned_bytes": native.MaxGuestFileBytes - budget.raw, "scan_budget_used": native.MaxGuestScanBytes - budget.scan,
	}, requestedFileResourceLinks(includeLinks, links))
}
