package control

import (
	"strings"
	"testing"
)

func TestReadLineWindowForward(t *testing.T) {
	w := newReadLineWindow(2, 2, false)
	if !w.visit(1, []byte("skip\n")) || !w.visit(2, []byte("甲\r\n")) || w.visit(3, []byte("last")) {
		t.Fatal("incorrect visitor stop")
	}
	rows, complete, reason := w.finish(false, "result_budget")
	if !complete || reason != "" || len(rows) != 2 || rows[0].Number != 2 || rows[0].Text != "甲\r\n" || rows[1].Text != "last" {
		t.Fatalf("unexpected window: %+v %t %s", rows, complete, reason)
	}
	w = newReadLineWindow(9, 2, false)
	w.visit(1, []byte("only"))
	rows, complete, reason = w.finish(true, "")
	if !complete || len(rows) != 0 || reason != "" {
		t.Fatal("EOF before requested start must be an empty complete window")
	}
}

func TestReadLineWindowTail(t *testing.T) {
	w := newReadLineWindow(1, 2, true)
	for i, s := range []string{"one\n", "two\r\n", "three"} {
		if !w.visit(int64(i+1), []byte(s)) {
			t.Fatal("tail prematurely stopped")
		}
	}
	rows, complete, reason := w.finish(false, "byte_budget")
	if complete || len(rows) != 0 || reason != "byte_budget" {
		t.Fatal("partial prefix presented as tail")
	}
	rows, complete, reason = w.finish(true, "")
	if !complete || reason != "" || len(rows) != 2 || rows[0].Number != 2 || rows[1].Text != "three" {
		t.Fatalf("unexpected tail: %+v %t %s", rows, complete, reason)
	}
	w = newReadLineWindow(1, 2, true)
	w.visit(1, []byte(strings.Repeat("a", readWindowMaxBytes)))
	w.visit(2, []byte("b"))
	rows, complete, reason = w.finish(true, "")
	if complete || reason != "result_byte_budget" || len(rows) != 1 || rows[0].Number != 2 {
		t.Fatal("tail byte truncation not reported")
	}
}

func TestReadLineWindowInvalidAndBounds(t *testing.T) {
	for _, bad := range []string{"\xff", "a\x00", "\u0085"} {
		w := newReadLineWindow(1, 3, false)
		if w.visit(1, []byte(bad)) {
			t.Fatal("invalid text accepted")
		}
		rows, complete, reason := w.finish(false, "result_budget")
		if complete || reason != "invalid_text" || len(rows) != 0 {
			t.Fatal("invalid text not reported")
		}
	}
	w := newReadLineWindow(1, 3, false)
	w.visit(1, []byte(strings.Repeat("a", readWindowMaxBytes)))
	if w.visit(2, []byte("b")) {
		t.Fatal("aggregate result budget ignored")
	}
	rows, complete, reason := w.finish(false, "result_budget")
	if complete || reason != "result_byte_budget" || len(rows) != 1 {
		t.Fatal("wrong incomplete result")
	}
}

func TestReadLineWindowSharedBudget(t *testing.T) {
	w := newReadLineWindow(1, 2, true)
	w.maxBytes = 4
	if !w.visit(1, []byte("long line\n")) || !w.visit(2, []byte("a\n")) || !w.visit(3, []byte("b")) {
		t.Fatal("tail did not scan complete suffix")
	}
	rows, complete, reason := w.finish(true, "")
	if !complete || reason != "" || len(rows) != 2 || rows[0].Text != "a\n" || rows[1].Text != "b" {
		t.Fatalf("bounded tail: %+v %t %s", rows, complete, reason)
	}
	w = newReadLineWindow(1, 2, false)
	w.maxBytes = 3
	if !w.visit(1, []byte("a\n")) || w.visit(2, []byte("b\n")) {
		t.Fatal("shared result budget ignored")
	}
	rows, complete, reason = w.finish(false, "result_budget")
	if complete || reason != "result_byte_budget" || len(rows) != 1 {
		t.Fatalf("incorrect partial window: %+v %t %s", rows, complete, reason)
	}
}
