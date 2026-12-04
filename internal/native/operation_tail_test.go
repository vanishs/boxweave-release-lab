package native

import (
	"bytes"
	"testing"
)

func TestC2BoundedOutputTail(t *testing.T) {
	for _, tc := range []struct {
		n, cap, limit int64
		want          string
		offset        int64
		prefix        bool
	}{{0, 10, 3, "", 0, false}, {5, 10, 3, "cde", 2, false}, {10, 10, 3, "hij", 7, false}, {11, 10, 3, "hij", 7, true}, {2, 10, 3, "ab", 0, false}} {
		data := []byte("abcdefghijk")[:tc.n]
		got, off, prefix, e := boundedOutputTail(bytes.NewReader(data), tc.cap, tc.limit)
		if e != nil || string(got) != tc.want || off != tc.offset || prefix != tc.prefix {
			t.Fatalf("%+v got %q %d %v %v", tc, got, off, prefix, e)
		}
	}
	data := bytes.Repeat([]byte("0123456789"), 20000)
	got, off, prefix, e := boundedOutputTail(bytes.NewReader(data), 150005, 7)
	if e != nil || string(got) != "8901234" || off != 149998 || !prefix {
		t.Fatalf("large %q %d %v %v", got, off, prefix, e)
	}
}
