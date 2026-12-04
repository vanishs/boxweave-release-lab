package control

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
)

const fileResourcePrefix = "boxweave://boxes/"
const fileResourceTemplate = fileResourcePrefix + "{box_id}/{incarnation}/fs/{+path}"

type fileResourceRef struct{ boxID, incarnation, path string }

func canonicalResourceUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func resourcePathOK(p string) bool {
	if !utf8.ValidString(p) || !native.SafeGuestFilePath(p) {
		return false
	}
	for _, c := range p {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}

func (r fileResourceRef) uri() (string, bool) {
	if !canonicalResourceUUID(r.boxID) || !canonicalResourceUUID(r.incarnation) || !resourcePathOK(r.path) {
		return "", false
	}
	var b strings.Builder
	b.WriteString(fileResourcePrefix + r.boxID + "/" + r.incarnation + "/fs")
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(r.path); i++ {
		c := r.path[i]
		if c == '/' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", rune(c)) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String(), true
}

func parseFileResourceURI(uri string) (fileResourceRef, bool) {
	if len(uri) > len(fileResourcePrefix)+36+36+5+3*512 || !strings.HasPrefix(uri, fileResourcePrefix) {
		return fileResourceRef{}, false
	}
	parts := strings.SplitN(strings.TrimPrefix(uri, fileResourcePrefix), "/", 4)
	if len(parts) != 4 || parts[2] != "fs" {
		return fileResourceRef{}, false
	}
	segments := strings.Split(parts[3], "/")
	for i, s := range segments {
		decoded, err := url.PathUnescape(s)
		if err != nil || strings.Contains(decoded, "/") {
			return fileResourceRef{}, false
		}
		segments[i] = decoded
	}
	ref := fileResourceRef{parts[0], parts[1], "/" + strings.Join(segments, "/")}
	canonical, ok := ref.uri()
	return ref, ok && canonical == uri
}

func fileResourceLink(r fileResourceRef, name string, size int64) *mcp.ResourceLink {
	uri, ok := r.uri()
	if !ok {
		return nil
	}
	return &mcp.ResourceLink{URI: uri, Name: name, Size: &size, Description: "Read the exact owned Guest file (up to 64 KiB); use box_file_read for larger files."}
}

// Directory entries are observations, not paths. Never normalize an invalid
// entry into a link pointing at a different file.
func directoryResourceLinks(uuid, incarnation, parent string, entries []native.GuestFileEntry) []*mcp.ResourceLink {
	var links []*mcp.ResourceLink
	for _, entry := range entries {
		if entry.Type != "file" || entry.Name == "" || strings.ContainsRune(entry.Name, '/') {
			continue
		}
		if link := fileResourceLink(fileResourceRef{uuid, incarnation, parent + "/" + entry.Name}, entry.Name, entry.Size); link != nil {
			links = append(links, link)
		}
	}
	return links
}
