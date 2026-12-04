package state

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateStageArtifactIndependentBounds(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "artifact-stage")
	root, e := openPrivateStageDirectory(p, true)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	id := strings.Repeat("b", 32)
	identity, e := createPrivateStage(root, id)
	if e != nil {
		t.Fatal(e)
	}
	const maxBytes int64 = 128 << 20
	const chunk int64 = 1 << 20
	part := bytes.Repeat([]byte("x"), int(chunk))
	if e = writePrivateStageRange(ctx, root, id, identity, 0, part, hashTransferBytes(part), maxBytes, chunk); e != nil {
		t.Fatal(e)
	}
	if e = writePrivateStageRange(ctx, root, id, identity, chunk+1, part, hashTransferBytes(part), maxBytes, chunk); e == nil {
		t.Fatal("gap accepted")
	}
	if e = writePrivateStageRange(ctx, root, id, identity, 0, part, hashTransferBytes(part), maxBytes, chunk); e == nil {
		t.Fatal("overlap accepted")
	}
	if e = writePrivateStageRange(ctx, root, id, identity, chunk, part, hashTransferBytes(part), chunk, chunk); !errors.Is(e, ErrInvalid) {
		t.Fatal("budget not enforced", e)
	}
	tail := []byte("tail")
	if e = writePrivateStageRange(ctx, root, id, identity, chunk, tail, hashTransferBytes(tail), maxBytes, chunk); e != nil {
		t.Fatal(e)
	}
	data := append(part, tail...)
	f, e := verifyPrivateStage(ctx, root, id, identity, int64(len(data)), hashTransferBytes(data), maxBytes)
	if e != nil {
		t.Fatal(e)
	}
	got, e := io.ReadAll(f)
	f.Close()
	if e != nil || !bytes.Equal(got, data) {
		t.Fatal("data mismatch", e)
	}
	if _, e = verifyPrivateStage(ctx, root, id, identity, int64(len(data)), hashTransferBytes(data), chunk); !errors.Is(e, ErrInvalid) {
		t.Fatal("size bound not enforced", e)
	}
	if _, e = verifyPrivateStage(ctx, root, id, identity, int64(len(data)), hashTransferBytes(part), maxBytes); e == nil {
		t.Fatal("bad digest accepted")
	}
	// Replacing the path with a symlink must not reopen the staged inode.
	if e = os.Rename(filepath.Join(p, id), filepath.Join(p, id+".old")); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(id+".old", filepath.Join(p, id)); e != nil {
		t.Fatal(e)
	}
	if _, e = verifyPrivateStage(ctx, root, id, identity, int64(len(data)), hashTransferBytes(data), maxBytes); e == nil {
		t.Fatal("symlink accepted")
	}
}
