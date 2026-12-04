package native

import (
	"context"
	"io"
	"os"
	"time"
)

// Bound temporary download storage independently of the artifact ledger.
// At most one promotion per controller process owns these anonymous stages.
const promotionMaxBytes int64 = 2 << 30

var promotionSlot = make(chan struct{}, 1)

type promotionStage struct {
	ctx   context.Context
	f     *os.File
	n     int64
	total *int64
}

func (w *promotionStage) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if w.total == nil || int64(len(p)) > promotionMaxBytes-*w.total {
		return 0, ErrNativeUnsupported
	}
	n, err := w.f.Write(p)
	w.n += int64(n)
	*w.total += int64(n)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}
func (w *promotionStage) Seek(off int64, whence int) (int64, error) {
	if (whence == io.SeekCurrent && off == 0) || (whence == io.SeekStart && off == w.n) || (whence == io.SeekEnd && off == 0) {
		return w.n, nil
	}
	return 0, ErrNativeUnsupported
}
func (w *promotionStage) Read([]byte) (int, error) { return 0, ErrNativeUnsupported }

func ValidCatalogPromotion(alias, fp string) bool {
	return validImageAlias(alias) && imageFingerprintPattern.MatchString(fp)
}

func (r Reader) PromoteLocalImage(ctx context.Context, alias, fingerprint, publicationID string) (string, error) {
	if !ValidCatalogPromotion(alias, fingerprint) || !publicationIDPattern.MatchString(publicationID) {
		return "", ErrNativeUnsupported
	}
	release, err := acquireImageSlot(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	if err = privateImageProject(c, r.Project); err != nil {
		return "", err
	}
	choice := PinnedImageChoice{CatalogAlias: alias, Fingerprint: fingerprint}
	source, err := resolvePinnedImage(c, r.Project, choice)
	if err != nil {
		return "", err
	}
	if !source.ExpiresAt.IsZero() && source.ExpiresAt.Unix() > 0 && !source.ExpiresAt.After(time.Now()) {
		return "", ErrNativeUnsupported
	}
	parts, err := downloadImageParts(ctx, c, fingerprint)
	if err != nil {
		return "", err
	}
	defer parts.close()
	source, err = resolvePinnedImage(c, r.Project, choice)
	if err != nil {
		return "", err
	}
	if !source.ExpiresAt.IsZero() && source.ExpiresAt.Unix() > 0 && !source.ExpiresAt.After(time.Now()) {
		return "", ErrNativeUnsupported
	}
	if parts.rootSize == 0 {
		return r.PublishPortableRootImage(ctx, parts.meta, publicationID, "image")
	}
	arch, err := canonicalImageArchitecture(source.Architecture)
	if err != nil {
		return "", err
	}
	if err = validateSplitHeaders(parts.meta, parts.root, parts.metaSize, parts.rootSize); err != nil {
		return "", err
	}
	return r.publishTrustedSplitRoot(ctx, c, parts.root, 0, parts.rootSize, arch, publicationID, fingerprint)
}
