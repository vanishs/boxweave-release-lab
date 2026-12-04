package native

import (
	"context"
	"errors"
	"fmt"
	"github.com/pkg/sftp"
	"io"
	"os"
	"time"
)

const guestTransferSessionTimeout = 2 * time.Minute

var ErrGuestTransferTooLarge = errors.New("regular guest source exceeds transfer byte cap")

// Caller must hold both exact owned Box claims and a durable original.
// Any failure after exclusive open may have left a destination file.
func (r Reader) CopyGuestFile(ctx context.Context, sn, su, sp, tn, tu, tp string, authorize func() error) (GuestTransferObservation, error) {
	var out GuestTransferObservation
	if !SafeGuestFilePath(sp) || !SafeGuestFilePath(tp) || (su == tu && sn != tn) {
		return out, ErrGuestFilePreDispatchDenied
	}
	ctx, cancel := context.WithTimeout(ctx, guestTransferSessionTimeout)
	defer cancel()
	src, cleanup, _, vs, e := r.guestSFTPWithTimeout(ctx, sn, su, 0, guestTransferSessionTimeout)
	if e != nil {
		return out, ErrGuestFilePreDispatchDenied
	}
	defer cleanup()
	before, e := inspectGuestComponents(src, sp, "file", false)
	if e != nil || before.Size() < 0 {
		return out, ErrGuestFilePreDispatchDenied
	}
	if before.Size() > MaxGuestTransferBytes {
		return out, ErrGuestTransferTooLarge
	}
	f, e := src.Open(sp)
	if e != nil {
		return out, ErrGuestFilePreDispatchDenied
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !guestMetadataUnchanged(before, info) {
		return out, ErrGuestFilePreDispatchDenied
	}
	target, vt := src, vs
	if su != tu {
		var closeTarget func()
		target, closeTarget, _, vt, e = r.guestSFTPWithTimeout(ctx, tn, tu, 0, guestTransferSessionTimeout)
		if e != nil {
			return out, ErrGuestFilePreDispatchDenied
		}
		defer closeTarget()
	}
	return publishGuestObserved(ctx, target, tp, before.Size(), f, "", func() error {
		a, e := f.Stat()
		if e != nil || !guestMetadataUnchanged(before, a) {
			return ErrUnverified
		}
		a, e = inspectGuestComponents(src, sp, "file", false)
		if e != nil || !guestMetadataUnchanged(before, a) {
			return ErrUnverified
		}
		return vs()
	}, vt, authorize)
}

// Optional expected digest is for an already verified stage stream.
// Never overwrite, rename, or remove a partially written target.
func publishGuestObserved(ctx context.Context, c *sftp.Client, p string, size int64, src io.Reader, expected string, vs, vt, authorize func() error) (GuestTransferObservation, error) {
	var out GuestTransferObservation
	if size < 0 || size > MaxGuestTransferBytes {
		return out, ErrGuestFilePreDispatchDenied
	}
	if e := verifyGuestComponents(c, p, "file", true); e != nil {
		if errors.Is(e, ErrGuestFileExists) {
			return out, e
		}
		return out, ErrGuestFilePreDispatchDenied
	}
	if vs() != nil || vt() != nil || ctx.Err() != nil {
		return out, ErrGuestFilePreDispatchDenied
	}
	// All setup above is read-only. Reauthenticate immediately before
	// exclusive open; never reclassify a later effect as pre-dispatch.
	if authorize == nil {
		return out, ErrGuestFilePreDispatchDenied
	}
	if e := authorize(); e != nil {
		return out, fmt.Errorf("%w: %w", ErrGuestFilePreDispatchDenied, e)
	}
	if ctx.Err() != nil {
		return out, ErrGuestFilePreDispatchDenied
	}
	dst, e := c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if e != nil {
		if errors.Is(e, os.ErrExist) {
			return out, ErrGuestFileExists
		}
		return out, e
	}
	observed, e := transferObserved(ctx, dst, src, size)
	ce := dst.Close()
	if e != nil || ce != nil || (expected != "" && expected != observed.SHA256) || vs() != nil || vt() != nil {
		return out, errors.Join(ErrUnverified, ctx.Err())
	}
	before, e := inspectGuestComponents(c, p, "file", false)
	if e != nil || before.Size() != size {
		return out, errors.Join(ErrUnverified, ctx.Err())
	}
	readback, e := c.Open(p)
	if e != nil {
		return out, errors.Join(ErrUnverified, ctx.Err())
	}
	actual, e := transferObserved(ctx, io.Discard, readback, size)
	ce = readback.Close()
	after, se := inspectGuestComponents(c, p, "file", false)
	if e != nil || ce != nil || se != nil || actual != observed || !guestMetadataUnchanged(before, after) || vs() != nil || vt() != nil {
		return out, errors.Join(ErrUnverified, ctx.Err())
	}
	return observed, nil
}

// PublishGuestTransfer is internal: the caller holds a durable destination
// claim and has independently verified the entire private source stage.
func (r Reader) PublishGuestTransfer(ctx context.Context, name, uuid, p string, src io.Reader, size int64, expected string, authorize func() error) error {
	if !SafeGuestFilePath(p) || src == nil || len(expected) != 64 || size < 0 || size > MaxGuestTransferBytes {
		return ErrGuestFilePreDispatchDenied
	}
	ctx, cancel := context.WithTimeout(ctx, guestTransferSessionTimeout)
	defer cancel()
	c, cleanup, _, verify, e := r.guestSFTPWithTimeout(ctx, name, uuid, 0, guestTransferSessionTimeout)
	if e != nil {
		return ErrGuestFilePreDispatchDenied
	}
	defer cleanup()
	_, e = publishGuestObserved(ctx, c, p, size, src, expected, ctx.Err, verify, authorize)
	return e
}

// ExportGuestFile streams an exact regular file into a caller-owned bounded
// private sink. The result describes observed bytes, not a guest snapshot.
func (r Reader) ExportGuestFile(ctx context.Context, name, uuid, p string, dst io.Writer) (GuestTransferObservation, error) {
	var zero GuestTransferObservation
	if !SafeGuestFilePath(p) || dst == nil {
		return zero, ErrGuestFilePreDispatchDenied
	}
	ctx, cancel := context.WithTimeout(ctx, guestTransferSessionTimeout)
	defer cancel()
	c, cleanup, _, verify, e := r.guestSFTPWithTimeout(ctx, name, uuid, 0, guestTransferSessionTimeout)
	if e != nil {
		return zero, e
	}
	defer cleanup()
	before, e := inspectGuestComponents(c, p, "file", false)
	if e != nil || before.Size() < 0 || before.Size() > MaxGuestTransferBytes {
		return zero, ErrGuestFilePreDispatchDenied
	}
	f, e := c.Open(p)
	if e != nil {
		return zero, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !guestMetadataUnchanged(before, info) {
		return zero, ErrUnverified
	}
	if e = verify(); e != nil {
		return zero, e
	}
	out, e := transferObserved(ctx, dst, f, before.Size())
	if e != nil {
		return zero, e
	}
	info, e = f.Stat()
	if e != nil || !guestMetadataUnchanged(before, info) {
		return zero, ErrUnverified
	}
	after, e := inspectGuestComponents(c, p, "file", false)
	if e != nil || !guestMetadataUnchanged(before, after) {
		return zero, ErrUnverified
	}
	if e = verify(); e != nil {
		return zero, e
	}
	return out, nil
}
