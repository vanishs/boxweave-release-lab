package native

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

type transferShortWriter struct{}

func (transferShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

type transferSizedReader struct {
	max    int
	remain int64
}

func (r *transferSizedReader) Read(p []byte) (int, error) {
	if len(p) > r.max {
		return 0, errors.New("unbounded read")
	}
	if r.remain == 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), r.remain)
	clear(p[:n])
	r.remain -= n
	return int(n), nil
}
func TestTransferObservedBounded(t *testing.T) {
	for _, n := range []int{0, 1, guestStreamBuffer + 3, 8 << 20} {
		b := bytes.Repeat([]byte{42}, n)
		var dst bytes.Buffer
		got, e := transferObserved(context.Background(), &dst, bytes.NewReader(b), int64(n))
		h := sha256.Sum256(b)
		if e != nil || got.Bytes != int64(n) || got.SHA256 != hex.EncodeToString(h[:]) || !bytes.Equal(b, dst.Bytes()) {
			t.Fatalf("size %d: %+v %v", n, got, e)
		}
	}
	r := &transferSizedReader{guestStreamBuffer, MaxGuestTransferBytes}
	if got, e := transferObserved(context.Background(), io.Discard, r, MaxGuestTransferBytes); e != nil || got.Bytes != MaxGuestTransferBytes || r.remain != 0 {
		t.Fatalf("large: %+v %v", got, e)
	}
}
func TestTransferObservedFailure(t *testing.T) {
	if _, e := transferObserved(context.Background(), io.Discard, bytes.NewReader([]byte("a")), 2); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
	if _, e := transferObserved(context.Background(), transferShortWriter{}, bytes.NewReader([]byte("ab")), 2); !errors.Is(e, io.ErrShortWrite) {
		t.Fatal(e)
	}
	if _, e := transferObserved(context.Background(), io.Discard, bytes.NewReader(nil), MaxGuestTransferBytes+1); !errors.Is(e, ErrNativeUnsupported) {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := transferObserved(ctx, io.Discard, bytes.NewReader(nil), 0); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
