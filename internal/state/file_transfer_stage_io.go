package state

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

const TransferDefaultChunkBytes int64 = 64 << 10 // preserve omitted plans in existing receipts
const TransferChunkBytes int64 = 1 << 20
const TransferMaxBytes int64 = 128 << 20
const TransferMaxReservedBytes int64 = 256 << 20
const TransferMaxStages = 16
const TransferMaxAttempts = 4096

// Bound the number of ranges using subtraction/division, without overflow.
func validTransferPlan(total, chunk, attempts int64) bool {
	return total >= 0 && total <= TransferMaxBytes && chunk > 0 && chunk <= TransferChunkBytes &&
		attempts > 0 && attempts <= TransferMaxAttempts &&
		(total == 0 || 1+(total-1)/chunk <= attempts)
}

func hashTransferBytes(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// A failed write/sync/readback cannot prove no effect. The caller keeps the
// original range pending/UNKNOWN. Verified length is an exact prefix.
func (s *Store) writeTransferRange(ctx context.Context, id string, identity transferStageIdentity, offset int64, data []byte, hash string) error {
	if !validPrivateStageRange(offset, data, hash, TransferMaxBytes, TransferChunkBytes) {
		return ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	root, e := s.openTransferDirectory(false)
	if e != nil {
		return e
	}
	defer root.Close()
	return writePrivateStageRange(ctx, root, id, identity, offset, data, hash, TransferMaxBytes, TransferChunkBytes)
}

// A shared range primitive does not own the reservation or journal. Callers
// must serialize mutations and settle each original against exact readback.
func writePrivateStageRange(ctx context.Context, root *os.Root, id string, identity transferStageIdentity, offset int64, data []byte, hash string, maxBytes, maxChunk int64) error {
	if !validPrivateStageRange(offset, data, hash, maxBytes, maxChunk) {
		return ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	f, e := openTransferStage(root, id, identity, os.O_RDWR)
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || info.Size() != offset {
		return ErrState
	}
	n, e := f.WriteAt(data, offset)
	if e != nil {
		return e
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	if e = f.Sync(); e != nil {
		return e
	}
	info, e = f.Stat()
	if e != nil || info.Size() != offset+int64(len(data)) {
		return ErrState
	}
	observed := make([]byte, len(data))
	n, e = f.ReadAt(observed, offset)
	if e != nil || n != len(data) || !bytes.Equal(observed, data) {
		return ErrState
	}
	return ctx.Err()
}

func (s *Store) verifyTransferStage(ctx context.Context, id string, identity transferStageIdentity, size int64, hash string) (*os.File, error) {
	if size < 0 || size > TransferMaxBytes || !validTransferHex(hash, 64) {
		return nil, ErrInvalid
	}
	root, e := s.openTransferDirectory(false)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	return verifyPrivateStage(ctx, root, id, identity, size, hash, TransferMaxBytes)
}

func validPrivateStageRange(offset int64, data []byte, hash string, maxBytes, maxChunk int64) bool {
	return maxBytes >= 0 && maxChunk > 0 && offset >= 0 && offset <= maxBytes &&
		len(data) > 0 && int64(len(data)) <= maxChunk && int64(len(data)) <= maxBytes-offset &&
		hashTransferBytes(data) == hash
}

// The returned descriptor is pinned to the verified inode and rewound.
// Its caller is responsible for retaining the resource claim while consuming it.
func verifyPrivateStage(ctx context.Context, root *os.Root, id string, identity transferStageIdentity, size int64, hash string, maxBytes int64) (*os.File, error) {
	if size < 0 || size > maxBytes || !validTransferHex(hash, 64) {
		return nil, ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	f, e := openTransferStage(root, id, identity, os.O_RDONLY)
	if e != nil {
		return nil, e
	}
	fail := func(e error) (*os.File, error) { f.Close(); return nil, e }
	st, e := f.Stat()
	if e != nil || st.Size() != size {
		return fail(ErrState)
	}
	h := sha256.New()
	n, e := io.CopyBuffer(h, io.LimitReader(f, size), make([]byte, 128<<10))
	if e != nil || n != size || hex.EncodeToString(h.Sum(nil)) != hash {
		return fail(ErrState)
	}
	st, e = f.Stat()
	if e != nil || st.Size() != size {
		return fail(ErrState)
	}
	if e = ctx.Err(); e != nil {
		return fail(e)
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return fail(e)
	}
	return f, nil
}
