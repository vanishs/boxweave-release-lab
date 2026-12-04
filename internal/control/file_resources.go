package control

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

func (s *Service) registerFileResources(server *mcp.Server) {
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		Name: "Owned Guest file", URITemplate: fileResourceTemplate,
		Description: "Private exact-incarnation regular file, at most 64 KiB. Paths use canonical UTF-8 percent encoding; use box_file_read for bounded pages.",
	}, s.readFileResource)
}

func (s *Service) readFileResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	if req == nil || req.Params == nil {
		return nil, state.ErrInvalid
	}
	principal, err := s.principalFromExtra(req.Extra)
	if err != nil {
		return nil, errors.New("UNAUTHENTICATED")
	}
	if err = s.Store.RequireActiveTokenID(ctx, principal.TokenID); err != nil {
		return nil, errors.New("UNAUTHENTICATED")
	}
	ref, ok := parseFileResourceURI(req.Params.URI)
	if !ok {
		return nil, mcp.ResourceNotFoundError(req.Params.URI)
	}
	_, page, err := s.readFilePage(ctx, principal, ref.boxID, ref.incarnation, ref.path, 0, native.MaxGuestFileBytes)
	if err != nil {
		return nil, mcp.ResourceNotFoundError(req.Params.URI)
	}
	if !page.WholeFile {
		return nil, errors.New("RESOURCE_TOO_LARGE_OR_CHANGED: use box_file_read for bounded pages")
	}
	result, err := resourcePageResult(req.Params.URI, page)
	if err != nil {
		return nil, err
	}
	if err = s.Store.RequireActiveTokenID(ctx, principal.TokenID); err != nil {
		return nil, errors.New("UNAUTHENTICATED")
	}
	return result, nil
}

func resourcePageResult(uri string, page native.GuestFilePage) (*mcp.ReadResourceResult, error) {
	if !page.WholeFile || len(page.Data) > native.MaxGuestFileBytes || int64(len(page.Data)) != page.Size {
		return nil, errors.New("RESOURCE_TOO_LARGE_OR_CHANGED: use box_file_read for bounded pages")
	}
	c := &mcp.ResourceContents{URI: uri}
	if len(page.Data) > 0 && utf8.Valid(page.Data) && textResourceBytes(page.Data) {
		c.MIMEType = "text/plain; charset=utf-8"
		c.Text = string(page.Data)
	} else {
		// A non-nil empty blob serializes as an explicit empty base64 string.
		c.MIMEType = "application/octet-stream"
		c.Blob = append([]byte{}, page.Data...)
	}
	out := &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{c}, Cacheable: mcp.Cacheable{CacheScope: "private", TTLMs: 0}}
	encoded, err := json.Marshal(out)
	if err != nil || len(encoded) > 512<<10 {
		return nil, errors.New("RESOURCE_RESPONSE_LIMIT: use box_file_read")
	}
	return out, nil
}

func textResourceBytes(b []byte) bool {
	for _, c := range string(b) {
		if c < 32 && c != '\n' && c != '\r' && c != '\t' || c >= 127 && c <= 159 {
			return false
		}
	}
	return true
}

// File tools already return bounded inline results. A typed resource link
// advertises separate whole-file retrieval, so attach it only on request.
// Canonical URI metadata and independently authorized resources/read are unchanged.
func requestedFileResourceLinks(include bool, links []*mcp.ResourceLink) []*mcp.ResourceLink {
	if !include {
		return nil
	}
	return links
}

func resourceLinksReply[Out any](ctx context.Context, s *Service, req *mcp.CallToolRequest, principal RequestPrincipal, out Out, links []*mcp.ResourceLink) (*mcp.CallToolResult, Out, error) {
	res, value, err := privateReadReply(ctx, s, principal.TokenID, out)
	if err != nil || req.ProtocolVersion() < "2025-06-18" || len(links) == 0 {
		return res, value, err
	}
	// Keep the SDK's legacy JSON text representation even when adding links.
	b, err := json.Marshal(out)
	if err != nil {
		var zero Out
		return nil, zero, err
	}
	res.Content = []mcp.Content{&mcp.TextContent{Text: string(b)}}
	for _, link := range links {
		if link != nil {
			res.Content = append(res.Content, link)
		}
	}
	if err = s.Store.RequireActiveTokenID(ctx, principal.TokenID); err != nil {
		var zero Out
		return nil, zero, err
	}
	return res, value, nil
}
