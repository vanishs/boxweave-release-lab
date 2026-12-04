package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
)

// Copy is bounded separately from inline reads. A digest certifies observed
// bytes, not a snapshot, atomic visibility or power-loss durability.
const MaxGuestTransferBytes int64 = 128 << 20

type GuestTransferObservation struct {
	Bytes  int64
	SHA256 string
}

// Explicit loop prevents remote ReaderFrom/WriterTo from bypassing bounds.
func transferObserved(ctx context.Context, dst io.Writer, src io.Reader, size int64) (GuestTransferObservation, error) {
	var out GuestTransferObservation
	if size < 0 || size > MaxGuestTransferBytes {
		return out, ErrNativeUnsupported
	}
	h := sha256.New()
	buf := make([]byte, guestStreamBuffer)
	for out.Bytes < size {
		if err := ctx.Err(); err != nil {
			return GuestTransferObservation{}, err
		}
		n, err := io.ReadFull(src, buf[:min(int64(len(buf)), size-out.Bytes)])
		if err != nil {
			return GuestTransferObservation{}, err
		}
		wrote, err := dst.Write(buf[:n])
		if err != nil {
			return GuestTransferObservation{}, err
		}
		if wrote != n {
			return GuestTransferObservation{}, io.ErrShortWrite
		}
		_, _ = h.Write(buf[:n])
		out.Bytes += int64(n)
	}
	if err := ctx.Err(); err != nil {
		return GuestTransferObservation{}, err
	}
	out.SHA256 = hex.EncodeToString(h.Sum(nil))
	return out, nil
}
