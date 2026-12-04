package native

import (
	"context"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

type GuestDirectoryObservation struct {
	Entries          []GuestFileMetadata
	CoveredEntries   int
	Complete         bool
	IncompleteReason string
}

func validGuestEntryName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 255 &&
		utf8.ValidString(name) && !strings.ContainsAny(name, "/\\\x00\r\n")
}

func observeGuestDirectory(infos []os.FileInfo, limit int, wireExhausted bool) GuestDirectoryObservation {
	out := GuestDirectoryObservation{Entries: make([]GuestFileMetadata, 0, min(len(infos), limit)), Complete: true}
	mark := func(reason string) {
		if out.Complete {
			out.IncompleteReason = reason
		}
		out.Complete = false
	}
	if wireExhausted {
		mark("wire_budget")
	}
	seen := make(map[string]bool)
	for i, info := range infos {
		if i >= limit {
			mark("entry_budget")
			break
		}
		out.CoveredEntries++
		if info == nil || !validGuestEntryName(info.Name()) || info.Size() < 0 || seen[info.Name()] {
			mark("invalid_metadata")
			continue
		}
		seen[info.Name()] = true
		out.Entries = append(out.Entries, guestMetadata(info))
	}
	sort.Slice(out.Entries, func(i, j int) bool { return out.Entries[i].Name < out.Entries[j].Name })
	return out
}

// A bounded observation; no snapshot or stable continuation is implied.
// The legacy adapter refuses incomplete observations.
func (r Reader) ScanGuestDirectory(ctx context.Context, name, uuid, p string, entryBudget int) (GuestDirectoryObservation, error) {
	var out GuestDirectoryObservation
	if !SafeGuestFilePath(p) || entryBudget < 1 || entryBudget > MaxGuestFileEntries {
		return out, ErrNativeUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, guestFileSessionTimeout)
	defer cancel()
	infos, exhausted, err := r.readGuestDirectory(ctx, name, uuid, p)
	if err != nil && !exhausted {
		return out, err
	}
	return observeGuestDirectory(infos, entryBudget, exhausted), nil
}

func (r Reader) readGuestDirectory(ctx context.Context, name, uuid, p string) ([]os.FileInfo, bool, error) {
	c, cleanup, budget, verify, err := r.guestSFTP(ctx, name, uuid, MaxGuestFileListWireBytes)
	if err != nil {
		return nil, false, err
	}
	defer cleanup()
	if err = verifyGuestComponents(c, p, "directory", false); err != nil {
		return nil, false, err
	}
	infos, readErr := c.ReadDirContext(ctx, p)
	exhausted := budget.exhausted.Load()
	if readErr != nil && !exhausted {
		return nil, false, readErr
	}
	if err = verify(); err != nil {
		return nil, false, err
	}
	return infos, exhausted, readErr
}
