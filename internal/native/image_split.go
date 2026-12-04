package native

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/lxc/incus/v7/shared/osarch"
)

const (
	ImageFormatUnified = "incus_unified_gzip"
	ImageFormatSplit   = "incus_split_squashfs_v1"
	splitMagic         = "BWISPL1\n"
	splitHeaderSize    = 40
	splitMetaMax       = 16 << 20
)

func canonicalImageArchitecture(raw string) (string, error) {
	id, err := osarch.ArchitectureID(raw)
	if err != nil {
		return "", archiveFormatError("ARCHIVE_ARCHITECTURE")
	}
	name, err := osarch.ArchitectureName(id)
	if err != nil || !allowedBackupArchitecture(name) {
		return "", archiveFormatError("ARCHIVE_ARCHITECTURE")
	}
	return name, nil
}

// Split data comes only from an independently verified native image
// export, never an arbitrary caller-supplied SquashFS archive.
func validateSplitHeaders(meta, root io.Reader, metaSize, rootSize int64) error {
	if metaSize < 6 || metaSize > splitMetaMax || rootSize < 96 || rootSize > promotionMaxBytes-metaSize-splitHeaderSize {
		return archiveFormatError("ARCHIVE_SPLIT_SIZE")
	}
	var mh [6]byte
	if _, err := io.ReadFull(meta, mh[:]); err != nil {
		return err
	}
	if !(mh[0] == 0x1f && mh[1] == 0x8b) && !bytes.Equal(mh[:], []byte{0xfd, 0x37, 0x7a, 0x58, 0x5a, 0x00}) {
		return archiveFormatError("ARCHIVE_SPLIT_METADATA")
	}
	var sb [96]byte
	if _, err := io.ReadFull(root, sb[:]); err != nil {
		return err
	}
	block := binary.LittleEndian.Uint32(sb[12:16])
	used := binary.LittleEndian.Uint64(sb[40:48])
	if string(sb[:4]) != "hsqs" || binary.LittleEndian.Uint16(sb[28:30]) != 4 || binary.LittleEndian.Uint16(sb[30:32]) != 0 || binary.LittleEndian.Uint32(sb[4:8]) == 0 || block < 4096 || block > 1048576 || block&(block-1) != 0 || used < 96 || used > uint64(rootSize) || uint64(rootSize)-used > 4096 {
		return archiveFormatError("ARCHIVE_SPLIT_ROOTFS")
	}
	return nil
}

func makeSplitHeader(metaSize, rootSize int64, arch string) ([]byte, error) {
	if !allowedBackupArchitecture(arch) || len(arch) > 15 || metaSize <= 0 || metaSize > splitMetaMax || rootSize < 96 || rootSize > promotionMaxBytes-metaSize-splitHeaderSize {
		return nil, archiveFormatError("ARCHIVE_SPLIT_SIZE")
	}
	h := make([]byte, splitHeaderSize)
	copy(h, splitMagic)
	binary.BigEndian.PutUint64(h[8:16], uint64(metaSize))
	binary.BigEndian.PutUint64(h[16:24], uint64(rootSize))
	copy(h[24:], arch)
	return h, nil
}

// A fixed header followed by two exact byte ranges; there are no archive
// filenames to interpret and no gzip concatenation. The native fingerprint
// is the SHA-256 of the two parts, not of this envelope.
func scanSplitEnvelope(ctx context.Context, f io.ReadSeeker, expected string) (int64, int64, string, error) {
	if !imageFingerprintPattern.MatchString(expected) {
		return 0, 0, "", ErrNativeUnsupported
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, "", err
	}
	var h [splitHeaderSize]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return 0, 0, "", err
	}
	m, r := int64(binary.BigEndian.Uint64(h[8:16])), int64(binary.BigEndian.Uint64(h[16:24]))
	arch := strings.TrimRight(string(h[24:]), "\x00")
	canonical, err := makeSplitHeader(m, r, arch)
	if err != nil || !bytes.Equal(h[:], canonical) {
		return 0, 0, "", archiveFormatError("ARCHIVE_SPLIT_HEADER")
	}
	at, ok := f.(io.ReaderAt)
	if !ok {
		return 0, 0, "", ErrNativeUnsupported
	}
	if err = validateSplitHeaders(io.NewSectionReader(at, splitHeaderSize, m), io.NewSectionReader(at, splitHeaderSize+m, r), m, r); err != nil {
		return 0, 0, "", err
	}
	digest := sha256.New()
	n, err := io.Copy(digest, backupContextReader{ctx, io.LimitReader(f, m+r+1)})
	if err != nil || n != m+r || hex.EncodeToString(digest.Sum(nil)) != expected {
		return 0, 0, "", archiveFormatError("ARCHIVE_SPLIT_DIGEST")
	}
	return m, r, arch, nil
}

func splitPublicationMetadata(arch, id string) ([]byte, error) {
	if !allowedBackupArchitecture(arch) || !publicationIDPattern.MatchString(id) {
		return nil, ErrNativeUnsupported
	}
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	tw := tar.NewWriter(z)
	meta, err := json.Marshal(map[string]any{"architecture": arch, "creation_date": time.Now().Unix(), "properties": map[string]string{imagePublicationKey: id, "description": "BoxWeave independent split image"}})
	if err != nil {
		return nil, err
	}
	if err = tw.WriteHeader(&tar.Header{Name: "metadata.yaml", Mode: 0644, Size: int64(len(meta))}); err != nil {
		return nil, err
	}
	if _, err = tw.Write(meta); err != nil {
		return nil, err
	}
	if err = tw.Close(); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Only verified native source data reaches this function. Never extract
// a SquashFS on the controller. Incus handles its own native image data.
func (r Reader) publishTrustedSplitRoot(ctx context.Context, c incus.InstanceServer, root io.ReaderAt, offset, size int64, arch, id, sourceFP string) (string, error) {
	if !imageFingerprintPattern.MatchString(sourceFP) || root == nil || size < 96 || size > promotionMaxBytes {
		return "", ErrNativeUnsupported
	}
	meta, err := splitPublicationMetadata(arch, id)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	digest.Write(meta)
	n, err := io.Copy(digest, backupContextReader{ctx, io.NewSectionReader(root, offset, size)})
	if err != nil || n != size {
		return "", ErrUnverified
	}
	expected := hex.EncodeToString(digest.Sum(nil))
	if expected == sourceFP {
		return "", ErrNotOwned
	}
	if err = privateImageProject(c, r.Project); err != nil {
		return "", err
	}
	images, err := c.GetImages()
	if err != nil {
		return "", err
	}
	for _, im := range images {
		if im.Properties[imagePublicationKey] == id || im.Fingerprint == expected {
			return "", ErrNotOwned
		}
	}
	_, _, err = c.GetImage(expected)
	if !api.StatusErrorCheck(err, http.StatusNotFound) {
		if err != nil {
			return "", err
		}
		return "", ErrNotOwned
	}
	op, err := c.CreateImage(api.ImagesPost{ImagePut: api.ImagePut{Properties: map[string]string{imagePublicationKey: id}}}, &incus.ImageCreateArgs{
		MetaFile: bytes.NewReader(meta), MetaName: "metadata.tar.gz",
		RootfsFile: backupContextReader{ctx, io.NewSectionReader(root, offset, size)}, RootfsName: "rootfs.squashfs", Type: "container",
	})
	if op != nil {
		nativeID, e := environmentNativeID(op)
		if err != nil {
			return nativeID, err
		}
		return nativeID, e
	}
	if err != nil {
		return "", err
	}
	return "", ErrUnverified
}

// Caller supplies the original fingerprint from a sealed native export.
func (r Reader) PublishVerifiedSplitImage(ctx context.Context, f io.ReadSeeker, id, sourceFP string) (string, error) {
	m, n, arch, err := scanSplitEnvelope(ctx, f, sourceFP)
	if err != nil {
		return "", err
	}
	at, ok := f.(io.ReaderAt)
	if !ok {
		return "", ErrNativeUnsupported
	}
	c, err := r.confined(ctx)
	if err != nil {
		return "", err
	}
	return r.publishTrustedSplitRoot(ctx, c, at, splitHeaderSize+m, n, arch, id, sourceFP)
}
