// Package filelinkprobe verifies typed ResourceLink opt-in on an installed
// controller with an independently prepared, unchanged owned Guest fixture.
package filelinkprobe

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Check uses only public read calls. The exact fixture root must contain
// probe.txt ("needle alpha\nother\n") and sub/second.txt ("needle beta\n").
// The two sessions must be negotiated modern and pre-ResourceLink protocol.
func Check(ctx context.Context, modern, old *mcp.ClientSession, uuid, root string) error {
	if modern.InitializeResult().ProtocolVersion < "2025-06-18" || old.InitializeResult().ProtocolVersion != "2025-03-26" {
		return fmt.Errorf("unexpected negotiated versions: %s / %s", modern.InitializeResult().ProtocolVersion, old.InitializeResult().ProtocolVersion)
	}
	file, second := root+"/probe.txt", root+"/sub/second.txt"
	initial, e := modern.CallTool(ctx, &mcp.CallToolParams{Name: "box_file_list", Arguments: map[string]any{"mode": "stat", "box_id": uuid, "path": file}})
	if e != nil || initial == nil || initial.IsError {
		return fmt.Errorf("fixture stat failed: %v", e)
	}
	raw, e := json.Marshal(initial.StructuredContent)
	if e != nil {
		return e
	}
	var identity struct {
		BoxID       string `json:"box_id"`
		Incarnation string `json:"incarnation"`
	}
	if e = json.Unmarshal(raw, &identity); e != nil || identity.BoxID != uuid || len(identity.Incarnation) != 36 {
		return fmt.Errorf("fixture exact identity not verified")
	}
	incarnation := identity.Incarnation
	for _, c := range initial.Content {
		if _, ok := c.(*mcp.ResourceLink); ok {
			return fmt.Errorf("default stat emitted unsolicited ResourceLink")
		}
	}

	uri := func(p string) string { return "boxweave://boxes/" + uuid + "/" + incarnation + "/fs" + p }
	both := []string{uri(file), uri(second)}
	single := []string{uri(file)}
	type test struct {
		name, tool string
		args       map[string]any
		links      []string
		incomplete bool
	}
	tests := []test{
		{"legacy-list", "box_file_list", map[string]any{"box_id": uuid, "path": root}, single, false},
		{"list", "box_file_list", map[string]any{"mode": "list", "box_id": uuid, "path": root}, single, false},
		{"list-page", "box_file_list", map[string]any{"mode": "list", "box_id": uuid, "path": root, "limit": 1}, single, true},
		{"stat-file", "box_file_list", map[string]any{"mode": "stat", "box_id": uuid, "path": file}, single, false},
		{"stat-dir", "box_file_list", map[string]any{"mode": "stat", "box_id": uuid, "path": root + "/sub"}, nil, false},
		{"tree", "box_file_list", map[string]any{"mode": "tree", "box_id": uuid, "path": root}, both, false},
		{"tree-budget", "box_file_list", map[string]any{"mode": "tree", "box_id": uuid, "path": root, "limit": 1}, single, true},
		{"batch-stat", "box_file_list", map[string]any{"mode": "batch_stat", "box_id": uuid, "paths": []string{file, root + "/sub", second, root + "/absent"}}, both, true},
		{"filename", "box_file_search", map[string]any{"mode": "filename", "box_id": uuid, "path": root, "query": ".txt"}, both, false},
		{"text", "box_file_search", map[string]any{"mode": "text", "box_id": uuid, "path": root, "query": "needle"}, both, false},
		{"regex", "box_file_search", map[string]any{"mode": "regex", "box_id": uuid, "path": root, "query": "^needle"}, both, false},
		{"search-budget", "box_file_search", map[string]any{"mode": "filename", "box_id": uuid, "path": root, "query": ".txt", "limit": 1}, single, true},
		{"legacy-read", "box_file_read", map[string]any{"box_id": uuid, "path": file}, single, false},
		{"bytes", "box_file_read", map[string]any{"mode": "bytes", "box_id": uuid, "path": file}, single, false},
		{"partial-bytes", "box_file_read", map[string]any{"mode": "bytes", "box_id": uuid, "path": file, "length": 3}, single, true},
		{"text-read", "box_file_read", map[string]any{"mode": "text", "uri": uri(file)}, single, false},
		{"lines", "box_file_read", map[string]any{"mode": "lines", "uri": uri(file), "first_line": 1, "line_count": 2}, single, false},
		{"head", "box_file_read", map[string]any{"mode": "head", "uri": uri(file)}, single, false},
		{"tail", "box_file_read", map[string]any{"mode": "tail", "uri": uri(file)}, single, false},
		{"digest", "box_file_read", map[string]any{"mode": "digest", "uri": uri(file)}, single, false},
		{"partial-digest", "box_file_read", map[string]any{"mode": "digest", "uri": uri(file), "byte_budget": 3}, single, true},
		{"batch-read", "box_file_read", map[string]any{"mode": "batch_read", "box_id": uuid, "paths": []string{file, second}}, both, false},
		{"batch-paths", "box_file_read", map[string]any{"mode": "batch", "box_id": uuid, "paths": []string{file, second}}, both, false},
		{"batch-items", "box_file_read", map[string]any{"mode": "batch", "items": []any{map[string]any{"mode": "text", "uri": uri(file)}, map[string]any{"mode": "digest", "uri": uri(second)}, map[string]any{"mode": "text", "box_id": uuid, "path": root + "/absent"}}}, both, true},
		{"preview", "box_file_read", map[string]any{"mode": "preview", "box_id": uuid, "path": file, "hunks": []any{map[string]any{"before": "needle alpha", "after": "needle changed"}}}, single, false},
	}
	for _, tc := range tests {
		var baseline map[string]any
		for _, c := range []struct {
			session    *mcp.ClientSession
			explicit   bool
			preference bool
			links      []string
		}{
			{modern, false, false, nil}, {modern, true, false, nil}, {modern, true, true, tc.links}, {old, true, true, nil},
		} {
			args := map[string]any{}
			for k, v := range tc.args {
				args[k] = v
			}
			if c.explicit {
				args["include_resource_links"] = c.preference
			}
			r, e := c.session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: args})
			if e != nil || r == nil || r.IsError {
				return fmt.Errorf("%s opt=%v/%v protocol=%s unsuccessful read: %v %+v", tc.name, c.explicit, c.preference, c.session.InitializeResult().ProtocolVersion, e, r)
			}
			var actual []string
			var inline map[string]any
			texts := 0
			for _, content := range r.Content {
				switch x := content.(type) {
				case *mcp.ResourceLink:
					actual = append(actual, x.URI)
				case *mcp.TextContent:
					texts++
					if err := json.Unmarshal([]byte(x.Text), &inline); err != nil {
						return fmt.Errorf("%s inline JSON: %w", tc.name, err)
					}
				default:
					return fmt.Errorf("%s unexpected content %T", tc.name, content)
				}
			}
			sort.Strings(actual)
			want := append([]string(nil), c.links...)
			sort.Strings(want)
			if !reflect.DeepEqual(actual, want) || texts != 1 || inline == nil {
				return fmt.Errorf("%s links=%v want=%v texts=%d protocol=%s", tc.name, actual, want, texts, c.session.InitializeResult().ProtocolVersion)
			}
			if r.StructuredContent != nil {
				raw, e := json.Marshal(r.StructuredContent)
				if e != nil {
					return e
				}
				var structured map[string]any
				if e = json.Unmarshal(raw, &structured); e != nil || !reflect.DeepEqual(inline, structured) {
					return fmt.Errorf("%s inline/structured disagreement", tc.name)
				}
			} else if c.session == modern {
				return fmt.Errorf("%s modern structured result missing", tc.name)
			}
			delete(inline, "tracking_id")
			if baseline == nil {
				baseline = inline
				if tc.incomplete && inline["complete"] != false {
					return fmt.Errorf("%s partial coverage lost: %v", tc.name, inline)
				}
			} else if !reflect.DeepEqual(baseline, inline) {
				return fmt.Errorf("%s link preference or protocol changed inline metadata/data/coverage", tc.name)
			}
		}
		fmt.Printf("FILE_RESOURCE_OPTIN_CASE=%s PASS\n", tc.name)
	}
	// Resource discovery/read remains independent of whether the tool emitted links.
	templates, e := modern.ListResourceTemplates(ctx, nil)
	if e != nil || len(templates.ResourceTemplates) != 1 {
		return fmt.Errorf("resource template discovery failed: %v", e)
	}
	listing, e := modern.ListResources(ctx, nil)
	if e != nil || len(listing.Resources) != 0 {
		return fmt.Errorf("unexpected private resource enumeration: %v", e)
	}
	content, e := modern.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri(file)})
	if e != nil || content == nil || len(content.Contents) != 1 || content.Contents[0].Text != "needle alpha\nother\n" || content.CacheScope != "private" || content.TTLMs != 0 {
		return fmt.Errorf("independent resource read or cache contract failed: %v", e)
	}
	for _, name := range []string{"box_file_list", "box_file_search", "box_file_read"} {
		args := map[string]any{"box_id": "00000000-0000-4000-8000-000000000000", "path": file, "include_resource_links": true}
		if name == "box_file_search" {
			args["mode"] = "filename"
			args["query"] = "probe"
		}
		r, e := modern.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if e != nil || r == nil || !r.IsError {
			return fmt.Errorf("%s unowned target did not refuse: %v", name, e)
		}
		for _, c := range r.Content {
			if _, ok := c.(*mcp.ResourceLink); ok {
				return fmt.Errorf("%s refusal emitted resource link", name)
			}
		}
	}
	fmt.Printf("FILE_RESOURCE_OPTIN_WIRE=PASS cases=%d calls=%d modern=%s old=%s\n", len(tests), len(tests)*4, modern.InitializeResult().ProtocolVersion, old.InitializeResult().ProtocolVersion)
	return nil
}
