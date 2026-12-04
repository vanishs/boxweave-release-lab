package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"time"
)

// Internal native observations, not newly advertised MCP modes. Callers
// debit the remaining aggregate budget and revalidate ownership and token.
const (
	MaxGuestScanBytes int64 = 32 << 20
	guestStreamBuffer       = 128 << 10
)

type GuestFileMetadata struct {
	Name    string
	Type    string
	Size    int64
	Mode    os.FileMode
	ModTime time.Time
}

type GuestDigestObservation struct {
	Metadata     GuestFileMetadata
	CoveredBytes int64
	SHA256       string
	Complete     bool
}

func guestMetadata(info os.FileInfo) GuestFileMetadata {
	return GuestFileMetadata{Name: info.Name(), Type: guestFileType(info), Size: info.Size(), Mode: info.Mode(), ModTime: info.ModTime()}
}

func guestMetadataUnchanged(before, after os.FileInfo) bool {
	return before != nil && after != nil && before.Size() >= 0 &&
		before.Size() == after.Size() && before.Mode() == after.Mode() &&
		before.ModTime().Equal(after.ModTime())
}

// Read exactly the observed prefix. No extra probe byte beyond the budget,
// and no snapshot or fabricated whole-file digest.
func digestGuestPrefix(reader io.Reader, size, limit int64) (GuestDigestObservation, error) {
	var out GuestDigestObservation
	if size < 0 || limit < 0 || limit > MaxGuestScanBytes {
		return out, ErrNativeUnsupported
	}
	wanted := min(size, limit)
	h := sha256.New()
	n, err := io.CopyBuffer(h, io.LimitReader(reader, wanted), make([]byte, guestStreamBuffer))
	if err != nil {
		return out, err
	}
	if n != wanted {
		return out, ErrUnverified
	}
	out.CoveredBytes = n
	out.SHA256 = hex.EncodeToString(h.Sum(nil))
	out.Complete = n == size
	return out, nil
}

func (r Reader) DigestGuestFile(ctx context.Context, name, uuid, p string, byteBudget int64) (GuestDigestObservation, error) {
	var out GuestDigestObservation
	if !SafeGuestFilePath(p) || byteBudget < 0 || byteBudget > MaxGuestScanBytes {
		return out, ErrNativeUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, guestFileSessionTimeout)
	defer cancel()
	c, cleanup, _, verify, err := r.guestSFTP(ctx, name, uuid, 0)
	if err != nil {
		return out, err
	}
	defer cleanup()
	before, err := inspectGuestComponents(c, p, "file", false)
	if err != nil {
		return out, err
	}
	if !before.Mode().IsRegular() || before.Size() < 0 {
		return out, ErrNativeUnsupported
	}
	f, err := c.Open(p)
	if err != nil {
		return out, err
	}
	out, err = digestGuestPrefix(f, before.Size(), byteBudget)
	closeErr := f.Close()
	if err != nil {
		return GuestDigestObservation{}, err
	}
	if closeErr != nil {
		return GuestDigestObservation{}, closeErr
	}
	after, err := c.Lstat(p)
	if err != nil || !guestMetadataUnchanged(before, after) {
		return GuestDigestObservation{}, ErrUnverified
	}
	if err = verify(); err != nil {
		return GuestDigestObservation{}, err
	}
	out.Metadata = guestMetadata(before)
	return out, nil
}

// StatGuestFile observes metadata without following the final symlink or
// opening a special object. Its result does not authorize a subsequent read.
func (r Reader) StatGuestFile(ctx context.Context, name, uuid, p string) (GuestFileMetadata, error) {
	var out GuestFileMetadata
	if !SafeGuestFilePath(p) {
		return out, ErrNativeUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, guestFileSessionTimeout)
	defer cancel()
	c, cleanup, _, verify, err := r.guestSFTP(ctx, name, uuid, 0)
	if err != nil {
		return out, err
	}
	defer cleanup()
	info, err := inspectGuestComponents(c, p, "metadata", false)
	if err != nil {
		return out, err
	}
	if info.Size() < 0 {
		return out, ErrUnverified
	}
	if err = verify(); err != nil {
		return out, err
	}
	return guestMetadata(info), nil
}
