package state

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type transferStageIdentity struct{ Device, Inode string }

func validTransferHex(value string, n int) bool {
	return len(value) == n && strings.IndexFunc(value, func(c rune) bool { return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') }) < 0
}

func transferIdentity(info os.FileInfo) (transferStageIdentity, error) {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return transferStageIdentity{}, ErrState
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink != 1 || st.Uid != uint32(os.Geteuid()) {
		return transferStageIdentity{}, ErrState
	}
	return transferStageIdentity{strconv.FormatUint(uint64(st.Dev), 10), strconv.FormatUint(st.Ino, 10)}, nil
}

func (s *Store) transferDirectory() string {
	return strings.TrimSuffix(s.execArchiveDir, ".exec-archive") + ".file-stage"
}

func syncTransferDirectory(root *os.Root) error {
	f, e := root.Open(".")
	if e != nil {
		return e
	}
	e = f.Sync()
	ce := f.Close()
	if e != nil {
		return e
	}
	return ce
}

// This path is derived from the private, canonical controller DB parent;
// it is never provided by a Tool or by a guest.
func (s *Store) openTransferDirectory(create bool) (*os.Root, error) {
	if s == nil || s.execArchiveDir == "" || s.auditReadOnly {
		return nil, ErrState
	}
	return openPrivateStageDirectory(s.transferDirectory(), create)
}

// Shared confined directory primitive; path is controller-derived, not client input.
func openPrivateStageDirectory(p string, create bool) (*os.Root, error) {
	if create {
		e := os.Mkdir(p, 0700)
		if e != nil && !os.IsExist(e) {
			return nil, e
		}
		if e == nil {
			parent, e := os.Open(filepath.Dir(p))
			if e != nil {
				return nil, e
			}
			e = parent.Sync()
			ce := parent.Close()
			if e != nil {
				return nil, e
			}
			if ce != nil {
				return nil, ce
			}
		}
	}
	before, e := os.Lstat(p)
	if e != nil {
		return nil, e
	}
	if !before.IsDir() || before.Mode().Perm() != 0700 {
		return nil, ErrState
	}
	st, ok := before.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) {
		return nil, ErrState
	}
	root, e := os.OpenRoot(p)
	if e != nil {
		return nil, e
	}
	after, e := root.Stat(".")
	if e != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, ErrState
	}
	return root, nil
}

func (s *Store) createTransferStage(id string) (transferStageIdentity, error) {
	s.transferCleanupMu.Lock()
	defer s.transferCleanupMu.Unlock()
	if !validTransferHex(id, 32) {
		return transferStageIdentity{}, ErrInvalid
	}
	root, e := s.openTransferDirectory(true)
	if e != nil {
		return transferStageIdentity{}, e
	}
	defer root.Close()
	return createPrivateStage(root, id)
}

func createPrivateStage(root *os.Root, id string) (transferStageIdentity, error) {
	var zero transferStageIdentity
	if !validTransferHex(id, 32) {
		return zero, ErrInvalid
	}
	f, e := root.OpenFile(id, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return zero, e
	}
	info, e := f.Stat()
	if e != nil {
		f.Close()
		return zero, e
	}
	identity, e := transferIdentity(info)
	if e != nil {
		f.Close()
		return zero, e
	}
	e = f.Sync()
	ce := f.Close()
	if e != nil {
		return zero, e
	}
	if ce != nil {
		return zero, ce
	}
	if e = syncTransferDirectory(root); e != nil {
		return zero, e
	}
	return identity, nil
}

// Never reopen a stage merely because a matching name or content exists.
func openTransferStage(root *os.Root, id string, expected transferStageIdentity, flags int) (*os.File, error) {
	if !validTransferHex(id, 32) || expected.Device == "" || expected.Inode == "" {
		return nil, ErrInvalid
	}
	// os.Root may resolve an in-root symlink before the final open.
	// Explicitly require the directory entry itself to be the exact file.
	before, e := root.Lstat(id)
	if e != nil {
		return nil, e
	}
	beforeID, e := transferIdentity(before)
	if e != nil || beforeID != expected {
		return nil, ErrState
	}
	f, e := root.OpenFile(id, flags|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	if e != nil {
		f.Close()
		return nil, e
	}
	identity, e := transferIdentity(info)
	after, statErr := root.Lstat(id)
	if e != nil || identity != expected || statErr != nil || !os.SameFile(before, info) || !os.SameFile(after, info) || !after.Mode().IsRegular() {
		f.Close()
		return nil, ErrState
	}
	return f, nil
}
