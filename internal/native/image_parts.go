package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	incus "github.com/lxc/incus/v7/client"
)

// Each operation holds the shared staging slot and bounds the combined
// bytes, including multipart responses. Files are private anonymous inodes.
type imageParts struct {
	meta, root         *os.File
	metaSize, rootSize int64
}

func anonymousImageFile() (*os.File, error) {
	f, err := os.CreateTemp("", "boxweave-image-stage-*")
	if err != nil {
		return nil, err
	}
	if err = os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func (p *imageParts) close() {
	if p.meta != nil {
		p.meta.Close()
	}
	if p.root != nil {
		p.root.Close()
	}
}

func acquireImageSlot(ctx context.Context) (func(), error) {
	select {
	case promotionSlot <- struct{}{}:
		return func() { <-promotionSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Download only the exact verified native fingerprint and check the
// actual bytes independently of the SDK response's reported lengths.
func downloadImageParts(ctx context.Context, c incus.InstanceServer, fingerprint string) (*imageParts, error) {
	p := &imageParts{}
	ok := false
	defer func() {
		if !ok {
			p.close()
		}
	}()
	var err error
	p.meta, err = anonymousImageFile()
	if err != nil {
		return nil, err
	}
	p.root, err = anonymousImageFile()
	if err != nil {
		return nil, err
	}
	var total int64
	a := &promotionStage{ctx: ctx, f: p.meta, total: &total}
	b := &promotionStage{ctx: ctx, f: p.root, total: &total}
	res, err := c.GetImageFile(fingerprint, incus.ImageFileRequest{MetaFile: a, RootfsFile: b})
	if err != nil {
		return nil, err
	}
	if res == nil || res.MetaSize <= 0 || res.MetaSize != a.n || res.RootfsSize != b.n || (res.RootfsName == "") != (b.n == 0) || res.Fingerprint != fingerprint {
		return nil, ErrUnverified
	}
	p.metaSize, p.rootSize = a.n, b.n
	h := sha256.New()
	for _, f := range []*os.File{p.meta, p.root} {
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if _, err = io.Copy(h, backupContextReader{ctx, f}); err != nil {
			return nil, err
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != fingerprint {
		return nil, ErrUnverified
	}
	ok = true
	return p, nil
}
