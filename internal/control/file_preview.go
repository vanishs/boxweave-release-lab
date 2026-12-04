package control

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	previewMaxBytes = 64 << 10
	previewMaxHunks = 16
)

var (
	errPreviewInvalid  = errors.New("invalid or oversized text preview")
	errPreviewConflict = errors.New("missing, ambiguous or overlapping preview hunk")
)

type literalPreviewHunk struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

type resolvedPreviewHunk struct {
	Offset int `json:"offset"`
	literalPreviewHunk
}

type literalPreview struct {
	BaseBytes      int                   `json:"base_bytes"`
	ProposedBytes  int                   `json:"proposed_bytes"`
	BaseSHA256     string                `json:"base_sha256"`
	ProposedSHA256 string                `json:"proposed_sha256"`
	Diff           []resolvedPreviewHunk `json:"diff"`
}

func validPreviewText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// Validate the entire requested delta before observing any guest file.
func validPreviewHunks(hunks []literalPreviewHunk) bool {
	if len(hunks) < 1 || len(hunks) > previewMaxHunks {
		return false
	}
	budget := previewMaxBytes
	for _, h := range hunks {
		if len(h.Before) == 0 || h.Before == h.After || len(h.Before) > budget || !validPreviewText(h.Before) {
			return false
		}
		budget -= len(h.Before)
		if len(h.After) > budget || !validPreviewText(h.After) {
			return false
		}
		budget -= len(h.After)
	}
	return true
}

// previewLiteralEdits is pure: it operates only on the supplied complete
// byte buffer and never opens or modifies a file. Resolve every literal hunk
// against the original bytes, not against previous replacements. Offsets
// are byte offsets in that original buffer. No newline normalization, native
// identity, snapshot, or conditional write guarantee is implied.
func previewLiteralEdits(base string, hunks []literalPreviewHunk) (literalPreview, error) {
	var zero literalPreview
	if len(base) > previewMaxBytes || !validPreviewText(base) || !validPreviewHunks(hunks) {
		return zero, errPreviewInvalid
	}
	resolved := make([]resolvedPreviewHunk, 0, len(hunks))
	for _, h := range hunks {
		first := strings.Index(base, h.Before)
		if first < 0 || strings.Contains(base[first+1:], h.Before) {
			return zero, errPreviewConflict
		}
		resolved = append(resolved, resolvedPreviewHunk{Offset: first, literalPreviewHunk: h})
	}
	sort.Slice(resolved, func(i, j int) bool { return resolved[i].Offset < resolved[j].Offset })
	end, size := 0, len(base)
	for _, h := range resolved {
		if h.Offset < end {
			return zero, errPreviewConflict
		}
		end = h.Offset + len(h.Before)
		size += len(h.After) - len(h.Before)
	}
	if size > previewMaxBytes {
		return zero, errPreviewInvalid
	}
	var proposed strings.Builder
	proposed.Grow(size)
	end = 0
	for _, h := range resolved {
		proposed.WriteString(base[end:h.Offset])
		proposed.WriteString(h.After)
		end = h.Offset + len(h.Before)
	}
	proposed.WriteString(base[end:])
	beforeHash := sha256.Sum256([]byte(base))
	afterHash := sha256.Sum256([]byte(proposed.String()))
	return literalPreview{
		BaseBytes: len(base), ProposedBytes: size,
		BaseSHA256: hex.EncodeToString(beforeHash[:]), ProposedSHA256: hex.EncodeToString(afterHash[:]),
		Diff: resolved,
	}, nil
}
