package control

import (
	"unicode/utf8"
)

const (
	readWindowMaxBytes = 64 << 10
	readWindowMaxLines = 100
)

type readWindowLine struct {
	Number int64  `json:"line"`
	Text   string `json:"text"`
}

type readLineWindow struct {
	start, seen int64
	count       int
	tail        bool
	bytes       int
	maxBytes    int
	rows        []readWindowLine
	reason      string
}

func newReadLineWindow(start int64, count int, tail bool) *readLineWindow {
	return &readLineWindow{start: start, count: count, tail: tail, maxBytes: readWindowMaxBytes, rows: []readWindowLine{}}
}

// visit observes whole lines including their original terminators. For tail,
// retain only a bounded suffix and never present it as the tail until EOF.
func (w *readLineWindow) visit(n int64, b []byte) bool {
	if n != w.seen+1 {
		w.reason = "line_sequence"
		return false
	}
	w.seen = n
	if !utf8.Valid(b) || !readWindowText(string(b)) {
		w.reason = "invalid_text"
		return false
	}
	if !w.tail && n < w.start {
		return true
	}
	if len(b) > readWindowMaxBytes {
		w.reason = "line_budget"
		return false
	}
	if w.tail {
		// A line too large for the remaining aggregate return budget may
		// precede a small suffix. Discard earlier rows; never emit a fragment.
		if len(b) > w.maxBytes {
			w.rows = []readWindowLine{}
			w.bytes = 0
			return true
		}
		for len(w.rows) > 0 && (len(w.rows) == w.count || w.bytes+len(b) > w.maxBytes) {
			w.bytes -= len(w.rows[0].Text)
			w.rows[0] = readWindowLine{}
			w.rows = w.rows[1:]
		}
	} else if w.bytes+len(b) > w.maxBytes {
		w.reason = "result_byte_budget"
		return false
	}
	w.rows = append(w.rows, readWindowLine{Number: n, Text: string(b)})
	w.bytes += len(b)
	return w.tail || len(w.rows) < w.count
}

func readWindowText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if c < 32 && c != '\n' && c != '\r' && c != '\t' || c >= 127 && c <= 159 {
			return false
		}
	}
	return true
}

// finish separates requested-window completeness from full-file coverage.
// A partial tail scan must not expose its prefix as if it were the true tail.
func (w *readLineWindow) finish(eof bool, scanReason string) (rows []readWindowLine, complete bool, reason string) {
	if w.reason != "" {
		scanReason = w.reason
		eof = false
	}
	if w.tail {
		if !eof {
			if scanReason == "" {
				scanReason = "scan_incomplete"
			}
			return []readWindowLine{}, false, scanReason
		}
		if int64(len(w.rows)) < min(int64(w.count), w.seen) {
			return w.rows, false, "result_byte_budget"
		}
		return w.rows, true, ""
	}
	if w.reason == "" && (len(w.rows) == w.count || eof) {
		return w.rows, true, ""
	}
	if scanReason == "" {
		scanReason = "scan_incomplete"
	}
	return w.rows, false, scanReason
}
