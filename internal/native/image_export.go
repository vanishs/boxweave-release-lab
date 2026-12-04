package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// ExportExactOwnedImage downloads and validates the exact private image.
// Unified gzip bytes are preserved; native split images have a framed
// two-part envelope. The returned format describes the actual bytes.
func (r Reader) ExportExactOwnedImage(ctx context.Context, identity OwnedImageIdentity, out io.WriteSeeker) (int64, string, error) {
	if out == nil {
		return 0, "", ErrNativeUnsupported
	}
	release, err := acquireImageSlot(ctx)
	if err != nil {
		return 0, "", err
	}
	defer release()
	c, err := r.confined(ctx)
	if err != nil {
		return 0, "", err
	}
	if _, err = resolveOwnedImage(c, r.Project, identity); err != nil {
		return 0, "", err
	}
	p, err := downloadImageParts(ctx, c, identity.Fingerprint)
	if err != nil {
		return 0, "", err
	}
	defer p.close()
	image, err := resolveOwnedImage(c, r.Project, identity)
	if err != nil {
		return 0, "", err
	}
	if p.rootSize == 0 {
		if _, err = scanPortableRoot(ctx, p.meta, nil, "", "image"); err != nil {
			return 0, "", err
		}
		if _, err = p.meta.Seek(0, io.SeekStart); err != nil {
			return 0, "", err
		}
		n, err := io.Copy(out, backupContextReader{ctx, p.meta})
		if err != nil || n != p.metaSize {
			return 0, "", ErrUnverified
		}
		return n, ImageFormatUnified, nil
	}
	arch, err := canonicalImageArchitecture(image.Architecture)
	if err != nil {
		return 0, "", err
	}
	if err = validateSplitHeaders(p.meta, p.root, p.metaSize, p.rootSize); err != nil {
		return 0, "", err
	}
	h, err := makeSplitHeader(p.metaSize, p.rootSize, arch)
	if err != nil {
		return 0, "", err
	}
	if n, e := out.Write(h); e != nil || n != len(h) {
		return 0, "", ErrUnverified
	}
	total := int64(len(h))
	for _, f := range []*os.File{p.meta, p.root} {
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return 0, "", err
		}
		n, e := io.Copy(out, backupContextReader{ctx, f})
		if e != nil {
			return 0, "", e
		}
		total += n
	}
	if total != int64(len(h))+p.metaSize+p.rootSize {
		return 0, "", ErrUnverified
	}
	return total, ImageFormatSplit, nil
}

// VerifyImageExport checks actual format and fingerprint after staging.
func VerifyImageExport(ctx context.Context, f io.ReadSeeker, format, fingerprint string) error {
	switch format {
	case ImageFormatSplit:
		_, _, _, err := scanSplitEnvelope(ctx, f, fingerprint)
		return err
	case ImageFormatUnified:
		if _, err := scanPortableRoot(ctx, f, nil, "", "image"); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		h := sha256.New()
		if _, err := io.Copy(h, backupContextReader{ctx, f}); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != fingerprint {
			return ErrUnverified
		}
		return nil
	default:
		return ErrNativeUnsupported
	}
}
