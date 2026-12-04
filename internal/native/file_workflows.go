package native

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
)

// VisitGuestLines observes a bounded file prefix using the same scoped SFTP
// session and exact identity checks as ReadGuestFile. A false visitor result
// stops observation without claiming EOF. Covered bytes include line endings;
// scanned bytes also include buffered read-ahead and debit aggregate budgets.
func (r Reader) VisitGuestLines(ctx context.Context, name, uuid, p string, budget int64, visit func(int64, []byte) bool) (meta GuestFileMetadata, covered, scanned int64, complete bool, reason string, err error) {
	if !SafeGuestFilePath(p) || budget < 0 || budget > MaxGuestScanBytes || visit == nil {
		return meta, 0, 0, false, "", ErrNativeUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, guestFileSessionTimeout)
	defer cancel()
	c, cleanup, _, verify, e := r.guestSFTP(ctx, name, uuid, 0)
	if e != nil {
		return meta, 0, 0, false, "", e
	}
	defer cleanup()
	before, e := inspectGuestComponents(c, p, "file", false)
	if e != nil {
		return meta, 0, 0, false, "", e
	}
	if before.Size() < 0 {
		return meta, 0, 0, false, "", ErrUnverified
	}
	f, e := c.Open(p)
	if e != nil {
		return meta, 0, 0, false, "", e
	}
	limit := min(before.Size(), budget)
	// ReadSlice uses one bounded buffer; never join fragments of an oversized line.
	limited := &io.LimitedReader{R: f, N: limit}
	br := bufio.NewReaderSize(limited, 65537)
	var line int64
	for covered < limit {
		if e = ctx.Err(); e != nil {
			break
		}
		data, re := br.ReadSlice('\n')
		covered += int64(len(data))
		if errors.Is(re, bufio.ErrBufferFull) || len(data) > MaxGuestFileBytes {
			reason = "line_budget"
			break
		}
		if re != nil && !errors.Is(re, io.EOF) {
			e = re
			break
		}
		if len(data) == 0 {
			e = ErrUnverified
			break
		}
		if errors.Is(re, io.EOF) && covered < before.Size() {
			if covered < limit {
				e = ErrUnverified
			} else {
				reason = "byte_budget"
			}
			break
		}
		line++
		if !visit(line, data) {
			reason = "result_budget"
			break
		}
	}
	ce := f.Close()
	if e != nil {
		return meta, 0, 0, false, "", e
	}
	if ce != nil {
		return meta, 0, 0, false, "", ce
	}
	after, e := c.Lstat(p)
	if e != nil || !guestMetadataUnchanged(before, after) {
		return meta, 0, 0, false, "", ErrUnverified
	}
	if e = verify(); e != nil {
		return meta, 0, 0, false, "", e
	}
	if reason == "" && covered < before.Size() {
		reason = "byte_budget"
	}
	return guestMetadata(before), covered, limit - limited.N, reason == "" && covered == before.Size(), reason, nil
}

// MkdirGuestFile issues one native mkdir, never MkdirAll. An observed existing
// target or failed preflight is no effect; an uncertain response remains unknown.
func (r Reader) MkdirGuestFile(ctx context.Context, name, uuid, p string) error {
	ctx, cancel := context.WithTimeout(ctx, guestFileSessionTimeout)
	defer cancel()
	if !SafeGuestFilePath(p) {
		return ErrGuestFilePreDispatchDenied
	}
	c, cleanup, _, verify, err := r.guestSFTP(ctx, name, uuid, 0)
	if err != nil {
		return ErrGuestFilePreDispatchDenied
	}
	defer cleanup()
	if err = verifyGuestComponents(c, p, "directory", true); err != nil {
		if errors.Is(err, ErrGuestFileExists) {
			return err
		}
		return ErrGuestFilePreDispatchDenied
	}
	if err = verify(); err != nil {
		return ErrGuestFilePreDispatchDenied
	}
	if err = c.Mkdir(p); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrGuestFileExists
		}
		return err
	}
	if err = verifyGuestComponents(c, p, "directory", false); err != nil {
		return ErrUnverified
	}
	return verify()
}
