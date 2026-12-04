package native

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func TestC5SplitEnvelopeBoundsAndDigest(t *testing.T) {
	ctx := context.Background()
	meta, err := splitPublicationMetadata("x86_64", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	root := make([]byte, 96)
	copy(root, "hsqs")
	binary.LittleEndian.PutUint32(root[4:], 1)
	binary.LittleEndian.PutUint32(root[12:], 4096)
	binary.LittleEndian.PutUint16(root[28:], 4)
	binary.LittleEndian.PutUint64(root[40:], 96)
	header, err := makeSplitHeader(int64(len(meta)), int64(len(root)), "x86_64")
	if err != nil {
		t.Fatal(err)
	}
	data := append(append(header, meta...), root...)
	h := sha256.Sum256(data[splitHeaderSize:])
	fp := hex.EncodeToString(h[:])
	m, n, arch, err := scanSplitEnvelope(ctx, bytes.NewReader(data), fp)
	if err != nil || m != int64(len(meta)) || n != int64(len(root)) || arch != "x86_64" {
		t.Fatal(m, n, arch, err)
	}
	for _, tc := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"truncated", func(b []byte) []byte { return b[:len(b)-1] }},
		{"trailing", func(b []byte) []byte { return append(b, 0) }},
		{"bad-magic", func(b []byte) []byte { b[0] = 0; return b }},
		{"overflow", func(b []byte) []byte { binary.BigEndian.PutUint64(b[16:], ^uint64(0)); return b }},
		{"architecture", func(b []byte) []byte { b[24] = '!'; return b }},
		{"metadata-magic", func(b []byte) []byte { b[splitHeaderSize] = 0; return b }},
		{"root-magic", func(b []byte) []byte { b[splitHeaderSize+len(meta)] = 0; return b }},
		{"digest", func(b []byte) []byte { b[len(b)-1] = 1; return b }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, err := scanSplitEnvelope(ctx, bytes.NewReader(tc.mutate(bytes.Clone(data))), fp); err == nil {
				t.Fatal("invalid split envelope accepted")
			}
		})
	}
}
