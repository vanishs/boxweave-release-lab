package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/yosida95/uritemplate/v3"
)

const resourceTestUUID = "12345678-1234-1234-1234-123456789abc"
const resourceTestInc = "abcdef12-1234-1234-1234-123456789abc"

func TestP2ResourceCanonicalURI(t *testing.T) {
	tmpl, err := uritemplate.New(fileResourceTemplate)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/tmp/a", "/tmp/a b", "/tmp/é 中", "/tmp/a?#%+", "/tmp/%2F", "/tmp/a~._-", "/tmp/" + strings.Repeat("é", 100)} {
		want := fileResourceRef{resourceTestUUID, resourceTestInc, p}
		u, ok := want.uri()
		if !ok {
			t.Fatal(p)
		}
		if !tmpl.Regexp().MatchString(u) {
			t.Fatalf("SDK template cannot match %s", u)
		}
		if got, ok := parseFileResourceURI(u); !ok || got != want {
			t.Fatalf("%q: %+v %v", u, got, ok)
		}
	}
	prefix := fileResourcePrefix + resourceTestUUID + "/" + resourceTestInc + "/fs/"
	for _, u := range []string{prefix, prefix + "tmp//a", prefix + "tmp/a/", prefix + "tmp/../a", prefix + "tmp/%2E%2E/a", prefix + "tmp/%2F", prefix + "tmp/%2f", prefix + "tmp/%61", prefix + "tmp/%ff", prefix + "tmp/%FF", prefix + "tmp/%00", prefix + "tmp/%C2%85", prefix + "tmp/a?x", prefix + "tmp/a#x", prefix + "tmp/a b", prefix + "tmp/é", prefix + "proc/self", prefix + "tmp/%5C", prefix + "tmp/%", strings.Replace(prefix, "boxweave", "file", 1) + "tmp/a", strings.Replace(prefix, resourceTestInc, strings.ToUpper(resourceTestInc), 1) + "tmp/a"} {
		if _, ok := parseFileResourceURI(u); ok {
			t.Fatalf("accepted %q", u)
		}
	}
}

func TestP2ResourceBoundedContent(t *testing.T) {
	for _, payload := range [][]byte{nil, []byte("hello\r\n世界"), {0, 0xff, 1}, bytes.Repeat([]byte("<"), native.MaxGuestFileBytes), bytes.Repeat([]byte{0xff}, native.MaxGuestFileBytes)} {
		page := native.GuestFilePage{Data: payload, Size: int64(len(payload)), WholeFile: true}
		r, e := resourcePageResult("boxweave://test", page)
		if e != nil {
			t.Fatal(e)
		}
		c := r.Contents[0]
		b, e := json.Marshal(c)
		if e != nil {
			t.Fatal(e)
		}
		if len(b) > 512<<10 {
			t.Fatal("oversize")
		}
		if c.MIMEType == "application/octet-stream" {
			if !bytes.Equal(c.Blob, payload) || !bytes.Contains(b, []byte("\"blob\"")) {
				t.Fatalf("binary not preserved: %.100s", b)
			}
		} else if c.Text != string(payload) {
			t.Fatal("text mismatch")
		}
		if r.CacheScope != "private" || r.TTLMs != 0 {
			t.Fatal("cache policy")
		}
	}
	for _, page := range []native.GuestFilePage{{Data: []byte{1}, Size: 2}, {Data: make([]byte, native.MaxGuestFileBytes+1), Size: native.MaxGuestFileBytes + 1, WholeFile: true}, {Data: []byte{1}, Size: 2, WholeFile: true}} {
		if r, e := resourcePageResult("x", page); e == nil || r != nil {
			t.Fatal("partial data returned")
		}
	}
}

func TestP2ResourceHTTPDiscoveryAndRevocation(t *testing.T) {
	st, ts, admin, viewer := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, token := range []string{admin, viewer} {
		c := mcp.NewClient(&mcp.Implementation{Name: "p2-test", Version: "1"}, nil)
		ses, e := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{base: http.DefaultTransport, token: token}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
		if e != nil {
			t.Fatal(e)
		}
		templates, e := ses.ListResourceTemplates(ctx, nil)
		if e != nil || len(templates.ResourceTemplates) != 1 || templates.ResourceTemplates[0].URITemplate != fileResourceTemplate {
			t.Fatalf("templates: %+v %v", templates, e)
		}
		resources, e := ses.ListResources(ctx, nil)
		if e != nil || len(resources.Resources) != 0 {
			t.Fatalf("private discovery leak: %+v %v", resources, e)
		}
		tools, e := ses.ListTools(ctx, nil)
		if e != nil || len(tools.Tools) != 37 {
			t.Fatalf("tool count: %+v %v", tools, e)
		}
		u, _ := (fileResourceRef{resourceTestUUID, resourceTestInc, "/tmp/é ?"}).uri()
		if r, e := ses.ReadResource(ctx, &mcp.ReadResourceParams{URI: u}); e == nil || r != nil {
			t.Fatalf("foreign read: %+v %v", r, e)
		}
		active, e := st.VerifyToken(ctx, token)
		if e != nil {
			t.Fatal(e)
		}
		if e = st.RevokeToken(ctx, active.ID); e != nil {
			t.Fatal(e)
		}
		if r, e := ses.ListResourceTemplates(ctx, nil); e == nil || r != nil {
			t.Fatalf("revoked discovery: %+v %v", r, e)
		}
		if r, e := ses.ReadResource(ctx, &mcp.ReadResourceParams{URI: u}); e == nil || r != nil {
			t.Fatalf("revoked read: %+v %v", r, e)
		}
		ses.Close()
	}
}

func TestP2DirectoryLinksNeverNormalizeEntryNames(t *testing.T) {
	entries := []native.GuestFileEntry{
		{Name: "ok ?#.txt", Type: "file", Size: 1}, {Name: "../other", Type: "file"}, {Name: "nested/file", Type: "file"}, {Name: ".", Type: "file"}, {Name: "..", Type: "file"}, {Name: "", Type: "file"}, {Name: "symlink", Type: "symlink"}, {Name: "dir", Type: "directory"},
	}
	links := directoryResourceLinks(resourceTestUUID, resourceTestInc, "/tmp", entries)
	if len(links) != 1 {
		t.Fatalf("unexpected links: %+v", links)
	}
	ref, ok := parseFileResourceURI(links[0].URI)
	if !ok || ref.path != "/tmp/ok ?#.txt" {
		t.Fatal("link did not preserve entry")
	}
}

func TestDirectFileReadResourceLinkPreference(t *testing.T) {
	link := fileResourceLink(fileResourceRef{resourceTestUUID, resourceTestInc, "/tmp/a.txt"}, "a.txt", 12)
	if link == nil {
		t.Fatal("missing valid resource link")
	}
	if got := requestedFileResourceLinks(false, []*mcp.ResourceLink{link}); len(got) != 0 {
		t.Fatalf("inline read unexpectedly advertised a separate resource: %v", got)
	}
	if got := requestedFileResourceLinks(true, []*mcp.ResourceLink{link}); len(got) != 1 || got[0] != link {
		t.Fatalf("explicit resource link lost: %v", got)
	}
}
