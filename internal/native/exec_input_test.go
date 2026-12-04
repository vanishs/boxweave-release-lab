package native

import (
	"strings"
	"testing"
)

func TestExecInputByteBounds(t *testing.T) {
	a := strings.Repeat("x", MaxExecArgBytes)
	for _, tc := range []struct {
		argv  []string
		valid bool
	}{
		{[]string{"true", a}, true},
		{[]string{a, a, a, a}, true},
		{[]string{a, a, a, a, "x"}, false},
		{[]string{"true", a + "x"}, false},
		{[]string{"true", strings.Repeat("é", MaxExecArgBytes/2)}, true},
		{[]string{"true", strings.Repeat("é", MaxExecArgBytes/2+1)}, false},
		{[]string{"true", "a\x00b"}, false},
		{[]string{}, false},
	} {
		field, _ := ExecInputIssue(ExecSpec{Argv: tc.argv})
		if (field == "") != tc.valid {
			t.Fatalf("valid=%t field=%q", tc.valid, field)
		}
	}
}
