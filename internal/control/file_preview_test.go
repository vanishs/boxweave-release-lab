package control

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLiteralPreviewPreservesBytes(t *testing.T) {
	base := "甲\r\nalpha\r\nbeta\r\nend"
	want := "甲\r\nA\r\nB\r\nend"
	hunks := []literalPreviewHunk{{Before: "beta", After: "B"}, {Before: "alpha", After: "A"}}
	got, err := previewLiteralEdits(base, hunks)
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(base))) ||
		got.ProposedSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(want))) ||
		got.BaseBytes != len(base) || got.ProposedBytes != len(want) ||
		len(got.Diff) != 2 || got.Diff[0].Offset != len("甲\r\n") ||
		got.Diff[1].Offset != len("甲\r\nalpha\r\n") || hunks[0].Before != "beta" {
		t.Fatalf("unexpected preview: %+v", got)
	}
}

func TestLiteralPreviewConflict(t *testing.T) {
	for _, tc := range []struct {
		base  string
		hunks []literalPreviewHunk
	}{
		{"abc", []literalPreviewHunk{{"missing", "x"}}},
		{"aaa", []literalPreviewHunk{{"aa", "x"}}},
		{"abc", []literalPreviewHunk{{"ab", "x"}, {"bc", "y"}}},
		{"abc", []literalPreviewHunk{{"a", "b"}, {"a", "c"}}},
		{"abc", []literalPreviewHunk{{"a", "new"}, {"new", "other"}}},
	} {
		got, err := previewLiteralEdits(tc.base, tc.hunks)
		if !errors.Is(err, errPreviewConflict) || got.BaseSHA256 != "" || len(got.Diff) != 0 {
			t.Fatalf("conflict not rejected: %+v, %v", got, err)
		}
	}
}

func TestLiteralPreviewBounds(t *testing.T) {
	for _, tc := range []struct {
		base  string
		hunks []literalPreviewHunk
	}{
		{"a", nil},
		{"a", make([]literalPreviewHunk, previewMaxHunks+1)},
		{"a", []literalPreviewHunk{{"", "x"}}},
		{"a", []literalPreviewHunk{{"a", "a"}}},
		{"a\x00", []literalPreviewHunk{{"a", "b"}}},
		{"\xffa", []literalPreviewHunk{{"a", "b"}}},
		{"a", []literalPreviewHunk{{"a", "\xff"}}},
		{"a", []literalPreviewHunk{{"a", "\x00"}}},
		{strings.Repeat("b", previewMaxBytes) + "a", []literalPreviewHunk{{"a", "b"}}},
		{"a", []literalPreviewHunk{{"a", strings.Repeat("b", previewMaxBytes)}}},
		{strings.Repeat("b", previewMaxBytes-1) + "a", []literalPreviewHunk{{"a", "xy"}}},
	} {
		got, err := previewLiteralEdits(tc.base, tc.hunks)
		if !errors.Is(err, errPreviewInvalid) || got.BaseSHA256 != "" {
			t.Fatalf("invalid preview accepted: %+v, %v", got, err)
		}
	}
	base := strings.Repeat("b", previewMaxBytes-1) + "a"
	got, err := previewLiteralEdits(base, []literalPreviewHunk{{"a", "c"}})
	if err != nil || got.ProposedBytes != previewMaxBytes {
		t.Fatalf("exact size: %+v %v", got, err)
	}
	got, err = previewLiteralEdits("x", []literalPreviewHunk{{"x", ""}})
	if err != nil || got.ProposedBytes != 0 || got.ProposedSHA256 != fmt.Sprintf("%x", sha256.Sum256(nil)) {
		t.Fatalf("empty result: %+v %v", got, err)
	}
}

func TestPreviewHunkPreflight(t *testing.T) {
	if validPreviewHunks(nil) || validPreviewHunks([]literalPreviewHunk{{"", "x"}}) ||
		validPreviewHunks([]literalPreviewHunk{{"a", strings.Repeat("b", previewMaxBytes)}}) ||
		!validPreviewHunks([]literalPreviewHunk{{"a", ""}}) {
		t.Fatal("invalid hunk preflight")
	}
}
