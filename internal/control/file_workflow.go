package control

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

// Closed per-mode branches preserve legacy omitted-mode inputs and reject
// even explicit zero/empty irrelevant fields before native access.
func fileModeSchema(base *jsonschema.Schema, mode string, required, optional string) *jsonschema.Schema {
	props := map[string]*jsonschema.Schema{}
	req := strings.Fields(required)
	for _, k := range append(append([]string{}, req...), strings.Fields(optional)...) {
		raw, err := json.Marshal(base.Properties[k])
		if err != nil {
			panic(err)
		}
		var copy jsonschema.Schema
		if err = json.Unmarshal(raw, &copy); err != nil {
			panic(err)
		}
		props[k] = &copy
	}
	if mode != "" {
		props["mode"] = &jsonschema.Schema{Type: "string", Enum: []any{mode}}
		req = append(req, "mode")
	}
	return &jsonschema.Schema{Type: "object", Properties: props, Required: req, AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
}
func positiveFileField(s *jsonschema.Schema, key string, lo, hi float64) {
	p := *s.Properties[key]
	p.Minimum = &lo
	p.Maximum = &hi
	s.Properties[key] = &p
}
func boundedFileItems(s *jsonschema.Schema, key string) {
	p := *s.Properties[key]
	a, b := 1, 16
	p.Type = "array"
	p.Types = nil
	p.MinItems = &a
	p.MaxItems = &b
	s.Properties[key] = &p
}

// Both forms of the approved file reference are closed, exclusive branches.
// Keep the delivered start_line/defaults as compatible aliases.
func fileReadSingleSchemas(s *jsonschema.Schema) []*jsonschema.Schema {
	var branches []*jsonschema.Schema
	add := func(mode, req, opt string) *jsonschema.Schema {
		b := fileModeSchema(s, mode, req, opt)
		branches = append(branches, b)
		return b
	}
	for _, ref := range []string{"box_id path", "uri"} {
		for _, mode := range []string{"bytes", "text"} {
			b := add(mode, ref, "offset length")
			if mode == "bytes" {
				b.Properties["format"] = &jsonschema.Schema{Type: "string", Enum: []any{"text", "base64"}, Description: "Exact UTF-8 if valid; otherwise base64 with fallback_reason."}
			}
			positiveFileField(b, "offset", 0, 1<<30)
			positiveFileField(b, "length", 1, 64<<10)
		}
		b := add("lines", ref+" first_line line_count", "")
		positiveFileField(b, "first_line", 1, 32<<20)
		positiveFileField(b, "line_count", 1, 100)
		b = add("lines", ref, "start_line line_count")
		positiveFileField(b, "start_line", 1, 32<<20)
		positiveFileField(b, "line_count", 1, 100)
		for _, mode := range []string{"head", "tail"} {
			b = add(mode, ref, "line_count")
			positiveFileField(b, "line_count", 1, 100)
		}
		b = add("digest", ref, "byte_budget")
		positiveFileField(b, "byte_budget", 1, 32<<20)
	}
	return branches
}

func configureFileWorkflowSchema(name string, s *jsonschema.Schema) {
	if name != "box_file_list" && name != "box_file_search" && name != "box_file_apply" && name != "box_file_read" && name != "box_file_transfer" {
		return
	}
	s.Required = nil
	add := func(mode, req, opt string) *jsonschema.Schema {
		b := fileModeSchema(s, mode, req, opt)
		s.OneOf = append(s.OneOf, b)
		return b
	}
	switch name {
	case "box_file_list":
		add("", "box_id path", "cursor limit include_resource_links")
		b := add("list", "box_id path", "cursor limit include_resource_links")
		positiveFileField(b, "limit", 1, 50)
		add("stat", "box_id path", "include_resource_links")
		b = add("tree", "box_id path", "depth limit include_resource_links")
		positiveFileField(b, "depth", 1, 16)
		positiveFileField(b, "limit", 1, 100)
		b = add("batch_stat", "box_id paths", "include_resource_links")
		boundedFileItems(b, "paths")
	case "box_file_read":
		add("", "box_id path", "offset length")
		s.OneOf = append(s.OneOf, fileReadSingleSchemas(s)...)
		for _, mode := range []string{"batch", "batch_read"} {
			b := add(mode, "box_id paths", "length")
			boundedFileItems(b, "paths")
			positiveFileField(b, "length", 1, 64<<10)
		}
		b := add("batch", "items", "")
		boundedFileItems(b, "items")
		items := *b.Properties["items"]
		items.Items = &jsonschema.Schema{Type: "object", OneOf: fileReadSingleSchemas(s)}
		b.Properties["items"] = &items
		b = add("preview", "box_id path hunks", "")
		boundedFileItems(b, "hunks")
		hunks := *b.Properties["hunks"]
		one, maxText := 1, 64<<10
		hunks.Items = &jsonschema.Schema{
			Type: "object", Required: []string{"before", "after"},
			Properties: map[string]*jsonschema.Schema{
				"before": {Type: "string", MinLength: &one, MaxLength: &maxText},
				"after":  {Type: "string", MaxLength: &maxText},
			},
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		}
		b.Properties["hunks"] = &hunks
		// Reply preference belongs to the whole read, not each nested item.
		for _, branch := range s.OneOf {
			branch.Properties["include_resource_links"] = &jsonschema.Schema{Type: "boolean", Description: "Include typed MCP resource links in addition to the inline result."}
		}
	case "box_file_apply":
		positiveFileField(s, "permissions", 0, 511)
		add("create", "box_id path idempotency_key", "content_base64 permissions work_ref agent_ref")
		add("create", "box_id path idempotency_key content_text", "permissions work_ref agent_ref")
		add("mkdir", "box_id path idempotency_key", "work_ref agent_ref")
		b := add("batch_create", "box_id items idempotency_key", "work_ref agent_ref")
		boundedFileItems(b, "items")
		base := &jsonschema.Schema{Properties: map[string]*jsonschema.Schema{"path": s.Properties["path"], "content_base64": s.Properties["content_base64"], "content_text": s.Properties["content_text"], "permissions": s.Properties["permissions"]}}
		items := *b.Properties["items"]
		items.Items = &jsonschema.Schema{Type: "object", OneOf: []*jsonschema.Schema{fileModeSchema(base, "create", "path", "content_base64 permissions"), fileModeSchema(base, "create", "path content_text", "permissions"), fileModeSchema(base, "mkdir", "path", "")}}
		b.Properties["items"] = &items
	case "box_file_transfer":
		for _, k := range []string{"source", "destination"} {
			s.Properties[k] = &jsonschema.Schema{Type: "object", Required: []string{"box_id", "path"}, Properties: map[string]*jsonschema.Schema{"box_id": {Type: "string"}, "path": {Type: "string"}}, AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}}
		}
		for _, k := range []string{"sha256", "transfer_id"} {
			pattern := "^[0-9a-f]{64}$"
			if k == "transfer_id" {
				pattern = "^[0-9a-f]{32}$"
			}
			s.Properties[k].Pattern = pattern
		}
		add("copy", "source destination idempotency_key", "work_ref agent_ref")
		add("from_artifact", "artifact_id destination idempotency_key", "work_ref agent_ref")
		b := add("begin", "destination size sha256 idempotency_key", "work_ref agent_ref chunk_bytes max_range_attempts")
		positiveFileField(b, "chunk_bytes", 1, float64(state.TransferChunkBytes))
		positiveFileField(b, "max_range_attempts", 1, state.TransferMaxAttempts)
		positiveFileField(b, "size", 0, float64(state.TransferMaxBytes))
		b = add("chunk", "transfer_id offset content_base64 sha256 idempotency_key", "work_ref agent_ref")
		positiveFileField(b, "offset", 0, float64(state.TransferMaxBytes))
		max := base64.StdEncoding.EncodedLen(int(state.TransferChunkBytes))
		b.Properties["content_base64"].MaxLength = &max
		for _, mode := range []string{"commit", "abort"} {
			add(mode, "transfer_id idempotency_key", "work_ref agent_ref")
		}
	case "box_file_search":
		for _, mode := range []string{"filename", "text", "regex"} {
			b := add(mode, "box_id path query", "depth limit include exclude type min_size max_size include_resource_links")
			for _, key := range []string{"include", "exclude"} {
				p := b.Properties[key]
				n, max := 16, 512
				p.MaxItems = &n
				p.Items.MaxLength = &max
			}
			b.Properties["type"].Enum = []any{"file", "directory", "symlink", "special"}
			positiveFileField(b, "min_size", 0, 1<<53)
			positiveFileField(b, "max_size", 0, 1<<53)
			positiveFileField(b, "depth", 1, 16)
			positiveFileField(b, "limit", 1, 100)
		}

	}
}

type workflowMap = map[string]any

func workflowReply(ctx context.Context, s *Service, req *mcp.CallToolRequest, p RequestPrincipal, out workflowMap, links []*mcp.ResourceLink) (*mcp.CallToolResult, workflowMap, error) {
	// Bound the complete duplicated JSON (structured + legacy text) and links.
	b, e := json.Marshal(out)
	if e != nil {
		return nil, nil, e
	}
	wire, e := json.Marshal(string(b))
	if e != nil {
		return nil, nil, e
	}
	l, e := json.Marshal(links)
	if e != nil {
		return nil, nil, e
	}
	if len(b)+len(wire)+len(l) > (512<<10)-4096 {
		return nil, nil, native.ErrNativeUnsupported
	}
	return resourceLinksReply(ctx, s, req, p, out, links)
}
func workflowLegacyMap(v any) (workflowMap, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	var m workflowMap
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	e = d.Decode(&m)
	return m, e
}

type fileWorkflowScope struct {
	svc   *Service
	p     RequestPrincipal
	box   state.OwnedBox
	stamp int64
}

func (s *Service) beginFileWorkflow(ctx context.Context, p RequestPrincipal, uuid, inc string) (fileWorkflowScope, error) {
	scope := fileWorkflowScope{svc: s, p: p}
	if err := s.Store.RequireActiveTokenID(ctx, p.TokenID); err != nil {
		return scope, err
	}
	box, err := s.readOwnedLedgerFor(ctx, p, uuid)
	if err != nil {
		return scope, err
	}
	if inc != "" && box.Incarnation != inc {
		return scope, state.ErrNotFound
	}
	if _, _, err = s.Native.GetExactBox(ctx, box.Name, box.UUID); err != nil {
		return scope, err
	}
	stamp, err := s.Store.FileLifecycleStamp(ctx, box)
	if err != nil {
		return scope, err
	}
	scope.box = box
	scope.stamp = stamp
	return scope, nil
}
func (q fileWorkflowScope) verify(ctx context.Context) error {
	s, p, box := q.svc, q.p, q.box
	current, e := s.readOwnedLedgerFor(ctx, p, box.UUID)
	if e != nil {
		return e
	}
	if current != box {
		return state.ErrState
	}
	stamp, e := s.Store.FileLifecycleStamp(ctx, current)
	if e != nil {
		return e
	}
	if stamp != q.stamp {
		return state.ErrResourceLocked
	}
	if _, _, e = s.Native.GetExactBox(ctx, box.Name, box.UUID); e != nil {
		return e
	}
	return s.Store.RequireActiveTokenID(ctx, p.TokenID)
}
func (q fileWorkflowScope) result(path, mode string) (workflowMap, error) {
	id, e := newTrackingID()
	if e != nil {
		return nil, e
	}
	return workflowMap{"tracking_id": id, "box_id": q.box.UUID, "incarnation": q.box.Incarnation, "path": path, "mode": mode, "consistent_snapshot": false}, nil
}
func metadataMap(m native.GuestFileMetadata) workflowMap {
	return workflowMap{"type": m.Type, "size": m.Size, "mode_bits": uint32(m.Mode), "mtime": m.ModTime.UTC().Format(time.RFC3339Nano)}
}
func (q fileWorkflowScope) link(p string, m native.GuestFileMetadata) *mcp.ResourceLink {
	if m.Type != "file" {
		return nil
	}
	return fileResourceLink(fileResourceRef{q.box.UUID, q.box.Incarnation, p}, m.Name, m.Size)
}
func validWorkflowPath(p string) bool { return resourcePathOK(p) }
