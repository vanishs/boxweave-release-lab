package native

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/lxc/incus/v7/shared/osarch"
	"go.yaml.in/yaml/v4"
)

const backupRootPrefix = "backup/container/rootfs"
const backupExpandedLimit int64 = 16 << 30
const backupEntryLimit = 500000
const backupMetadataLimit int64 = 1 << 20

type backupArchitecture struct {
	Architecture string            `yaml:"architecture"`
	Config       backupIDMapConfig `yaml:"config"`
}
type backupConfigShape struct {
	Container *backupArchitecture `yaml:"container"`
}
type backupIndexShape struct {
	Type      string             `yaml:"type"`
	Optimized *bool              `yaml:"optimized"`
	Snapshots []string           `yaml:"snapshots"`
	Config    *backupConfigShape `yaml:"config"`
}
type backupScan struct {
	architecture string
	ownership    *backupOwnership
}

func backupCanonical(raw string) (string, error) {
	// Incus archives use Linux POSIX paths. A backslash is a literal
	// filename byte (notably systemd escaped unit names), not a separator.
	n := strings.TrimPrefix(raw, "./")
	n = strings.TrimSuffix(n, "/")
	if n == "" || len(n) > 4096 || strings.ContainsRune(n, 0) || path.IsAbs(n) || path.Clean(n) != n || n == "." || n == ".." || strings.HasPrefix(n, "../") {
		return "", ErrNativeUnsupported
	}
	return n, nil
}
func allowedBackupArchitecture(s string) bool {
	switch s {
	case "x86_64", "aarch64", "i686", "armv7l", "ppc64le", "s390x", "riscv64":
		return true
	}
	return false
}

type backupContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r backupContextReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(b)
}

// Never extract a backup into a controller filesystem. Inspect the complete
// gzip/tar and project only the rootfs into an ordinary private Incus image.
// None of the old instance config, profiles, device definitions or identity
// is forwarded to the image importer.
func scanBackupRoot(ctx context.Context, input io.ReadSeeker, output *tar.Writer, expected string) (backupScan, error) {
	return scanPortableRoot(ctx, input, output, expected, "instance_backup")
}

// The reason is a fixed category, not an archive path or guest metadata.
type archiveFormatError string

func (e archiveFormatError) Error() string { return string(e) }
func (e archiveFormatError) Unwrap() error { return ErrNativeUnsupported }
func ArchiveDenialClass(err error) string {
	var reason archiveFormatError
	if errors.As(err, &reason) {
		return string(reason)
	}
	return ""
}

func scanPortableRoot(ctx context.Context, input io.ReadSeeker, output *tar.Writer, expected, kind string) (backupScan, error) {
	if output == nil {
		return scanPortableRootPass(ctx, input, nil, expected, kind, nil)
	}
	scan, err := scanPortableRootPass(ctx, input, nil, expected, kind, nil)
	if err != nil {
		return scan, err
	}
	return scanPortableRootPass(ctx, input, output, expected, kind, &scan)
}

func scanPortableRootPass(ctx context.Context, input io.ReadSeeker, output *tar.Writer, expected, kind string, prior *backupScan) (backupScan, error) {
	var result backupScan
	rootPrefix := backupRootPrefix
	if kind == "image" {
		rootPrefix = "rootfs"
	} else if kind != "instance_backup" {
		return result, archiveFormatError("ARCHIVE_KIND")
	}
	if _, e := input.Seek(0, io.SeekStart); e != nil {
		return result, e
	}
	buffered := bufio.NewReader(backupContextReader{ctx, input})
	z, e := gzip.NewReader(buffered)
	if e != nil {
		return result, archiveFormatError("ARCHIVE_GZIP")
	}
	defer z.Close()
	z.Multistream(false)
	limited := &io.LimitedReader{R: z, N: backupExpandedLimit + 1}
	tr := tar.NewReader(limited)
	seen := map[string]byte{}
	links := map[string]string{}
	templates := map[string]byte{}
	var indexSeen, configSeen, rootSeen bool
	var indexArch, configArch, indexMap, configMap string
	var rootUID, rootGID int
	uids, gids := map[int]struct{}{}, map[int]struct{}{}
	for entries := 0; ; entries++ {
		if e = ctx.Err(); e != nil {
			return result, e
		}
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return result, archiveFormatError("ARCHIVE_TAR_HEADER")
		}
		if entries >= backupEntryLimit || h.Size < 0 || h.Size > backupExpandedLimit {
			return result, archiveFormatError("ARCHIVE_TAR_HEADER")
		}
		n, e := backupCanonical(h.Name)
		if e != nil {
			return result, archiveFormatError("ARCHIVE_PATH")
		}
		if kind == "image" && n == "metadata.yaml" {
			if indexSeen || h.Typeflag != tar.TypeReg || h.Size > backupMetadataLimit {
				return result, archiveFormatError("ARCHIVE_IMAGE_METADATA")
			}
			raw, e := io.ReadAll(io.LimitReader(tr, backupMetadataLimit+1))
			if e != nil || int64(len(raw)) != h.Size {
				return result, archiveFormatError("ARCHIVE_IMAGE_METADATA")
			}
			var m backupArchitecture
			if yaml.Unmarshal(raw, &m) != nil {
				return result, archiveFormatError("ARCHIVE_IMAGE_METADATA")
			}
			id, err := osarch.ArchitectureID(m.Architecture)
			if err != nil {
				return result, archiveFormatError("ARCHIVE_ARCHITECTURE")
			}
			indexArch, err = osarch.ArchitectureName(id)
			if err != nil {
				return result, archiveFormatError("ARCHIVE_ARCHITECTURE")
			}
			indexSeen = true
			continue
		}
		switch n {
		case "backup/index.yaml", "backup/container/backup.yaml":
			if kind != "instance_backup" {
				return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
			}

			if h.Typeflag != tar.TypeReg || h.Size > backupMetadataLimit {
				return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
			}
			raw, e := io.ReadAll(io.LimitReader(tr, backupMetadataLimit+1))
			if e != nil || int64(len(raw)) != h.Size {
				return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
			}
			if n == "backup/index.yaml" {
				if indexSeen {
					return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
				}
				indexSeen = true
				var index backupIndexShape
				if yaml.Unmarshal(raw, &index) != nil || index.Type != "container" || index.Optimized == nil || *index.Optimized || len(index.Snapshots) != 0 {
					return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
				}
				if index.Config != nil && index.Config.Container != nil {
					indexArch = index.Config.Container.Architecture
					indexMap = index.Config.Container.Config.LastState
				}
			} else {
				if configSeen {
					return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
				}
				configSeen = true
				var cfg backupConfigShape
				if yaml.Unmarshal(raw, &cfg) != nil || cfg.Container == nil {
					return result, archiveFormatError("ARCHIVE_BACKUP_METADATA")
				}
				configArch = cfg.Container.Architecture
				configMap = cfg.Container.Config.LastState
			}
			continue
		}
		if kind == "image" && (n == "templates" || strings.HasPrefix(n, "templates/")) {
			if _, exists := templates[n]; exists || h.Linkname != "" || (h.Typeflag == tar.TypeDir && h.Size != 0) || (n == "templates" && h.Typeflag != tar.TypeDir) || (n != "templates" && h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg) {
				return result, archiveFormatError("ARCHIVE_LAYOUT")
			}
			templates[n] = h.Typeflag
			continue
		}
		if n != rootPrefix && !strings.HasPrefix(n, rootPrefix+"/") {
			// Non-root metadata is not forwarded. Reject dependent data/optimized
			// streams rather than silently interpreting a different archive format.
			if kind == "instance_backup" && (n == "backup" || n == "backup/container") {
				if h.Typeflag != tar.TypeDir {
					return result, archiveFormatError("ARCHIVE_LAYOUT")
				}
				continue
			}
			// The native container volume also includes non-rootfs sidecars
			// (image metadata, templates, runtime state and other Incus-managed
			// files). The root-only contract does not project these at all.
			// Dependent volumes/snapshots have separate top-level backup
			// prefixes and are still rejected. Canonical paths, total archive
			// budget and the rootfs link graph are checked independently.
			if kind == "instance_backup" && strings.HasPrefix(n, "backup/container/") {
				continue
			}
			return result, archiveFormatError("ARCHIVE_LAYOUT")
		}
		rootSeen = true
		target := "rootfs" + strings.TrimPrefix(n, rootPrefix)
		if _, ok := seen[target]; ok {
			return result, archiveFormatError("ARCHIVE_ROOT_ENTRY")
		}
		seen[target] = h.Typeflag
		if h.Uid < 0 || h.Gid < 0 || h.Uid > 2147483647 || h.Gid > 2147483647 {
			return result, archiveFormatError("ARCHIVE_ROOT_ENTRY")
		}
		if target == "rootfs" {
			rootUID, rootGID = h.Uid, h.Gid
		}
		if kind == "instance_backup" {
			uids[h.Uid], gids[h.Gid] = struct{}{}, struct{}{}
		}
		copyHeader := *h
		if prior != nil && prior.ownership != nil {
			uid, okUID := mapBackupOwner(prior.ownership.uid, h.Uid)
			gid, okGID := mapBackupOwner(prior.ownership.gid, h.Gid)
			if !okUID || !okGID {
				return result, archiveFormatError("ARCHIVE_IDMAP")
			}
			copyHeader.Uid, copyHeader.Gid = uid, gid
			copyHeader.Uname, copyHeader.Gname = "", ""
		}
		copyHeader.Name = target
		copyHeader.Format = tar.FormatPAX
		copyHeader.PAXRecords = nil
		// The original path/linkpath PAX values must not survive the projection.
		// Go's Xattrs map retains native filesystem xattrs without path overrides.
		switch h.Typeflag {
		case tar.TypeDir, tar.TypeReg, tar.TypeSymlink, tar.TypeLink, tar.TypeFifo:
		default:
			return result, archiveFormatError("ARCHIVE_ENTRY_TYPE")
		}
		if h.Typeflag != tar.TypeReg && h.Size != 0 {
			return result, archiveFormatError("ARCHIVE_ENTRY_TYPE")
		}
		if target == "rootfs" && h.Typeflag != tar.TypeDir {
			return result, archiveFormatError("ARCHIVE_ENTRY_TYPE")
		}
		if h.Typeflag == tar.TypeLink {
			link, e := backupCanonical(h.Linkname)
			if e != nil || !strings.HasPrefix(link, rootPrefix+"/") {
				return result, archiveFormatError("ARCHIVE_LINK")
			}
			copyHeader.Linkname = "rootfs" + strings.TrimPrefix(link, rootPrefix)
			links[target] = copyHeader.Linkname
		} else if h.Typeflag == tar.TypeSymlink {
			if h.Linkname == "" || strings.ContainsRune(h.Linkname, 0) {
				return result, archiveFormatError("ARCHIVE_LINK")
			}
		} else if h.Linkname != "" {
			return result, archiveFormatError("ARCHIVE_LINK")
		}
		if output != nil {
			if e = output.WriteHeader(&copyHeader); e != nil {
				return result, e
			}
			if h.Typeflag == tar.TypeReg {
				if n, e := io.Copy(output, tr); e != nil || n != h.Size {
					return result, archiveFormatError("ARCHIVE_CONTENT")
				}
			}
		}
	}
	for name := range templates {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if typ, ok := templates[parent]; ok && typ != tar.TypeDir {
				return result, archiveFormatError("ARCHIVE_LAYOUT")
			}
		}
	}
	// A symlink or non-directory may never be the ancestor of another entry.
	for name := range seen {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if typ, ok := seen[parent]; ok && typ != tar.TypeDir {
				return result, archiveFormatError("ARCHIVE_LINK_GRAPH")
			}
		}
	}
	for _, target := range links {
		if seen[target] != tar.TypeReg {
			return result, archiveFormatError("ARCHIVE_LINK_GRAPH")
		}
	}
	// Consume the gzip trailer and reject extra data beyond the tar terminator.
	var tail [32768]byte
	for {
		n, e := limited.Read(tail[:])
		for _, b := range tail[:n] {
			if b != 0 {
				return result, archiveFormatError("ARCHIVE_TRAILER")
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return result, archiveFormatError("ARCHIVE_TRAILER")
		}
	}
	if limited.N <= 0 {
		return result, archiveFormatError("ARCHIVE_TRAILER")
	}
	if _, e = buffered.Peek(1); !errors.Is(e, io.EOF) {
		return result, archiveFormatError("ARCHIVE_TRAILER")
	}
	if !indexSeen || !rootSeen || seen["rootfs"] != tar.TypeDir {
		return result, archiveFormatError("ARCHIVE_ARCHITECTURE")
	}
	if indexArch == "" {
		indexArch = configArch
	}
	if !allowedBackupArchitecture(indexArch) || (configArch != "" && indexArch != configArch) || (expected != "" && indexArch != expected) {
		return result, archiveFormatError("ARCHIVE_ARCHITECTURE")
	}
	result.architecture = indexArch
	if kind == "instance_backup" && (rootUID != 0 || rootGID != 0) {
		mapping, err := matchingBackupOwnership(indexMap, configMap, rootUID, rootGID, uids, gids)
		if err != nil {
			return result, err
		}
		result.ownership = mapping
	}
	if prior != nil && (result.architecture != prior.architecture || !equalBackupOwnership(result.ownership, prior.ownership)) {
		return result, archiveFormatError("ARCHIVE_IDMAP")
	}
	return result, nil
}
func writeBackupRootImage(ctx context.Context, input io.ReadSeeker, out io.Writer, arch, publicationID string) error {
	return writePortableRootImage(ctx, input, out, arch, publicationID, "instance_backup")
}
func writePortableRootImage(ctx context.Context, input io.ReadSeeker, out io.Writer, arch, publicationID, kind string) error {
	scan, err := scanPortableRoot(ctx, input, nil, arch, kind)
	if err != nil {
		return err
	}
	return writePortableRootImageFromScan(ctx, input, out, scan, publicationID, kind)
}

func writePortableRootImageFromScan(ctx context.Context, input io.ReadSeeker, out io.Writer, scan backupScan, publicationID, kind string) error {
	arch := scan.architecture
	if !allowedBackupArchitecture(arch) || !publicationIDPattern.MatchString(publicationID) {
		return ErrNativeUnsupported
	}
	z := gzip.NewWriter(out)
	tw := tar.NewWriter(z)
	meta, e := json.Marshal(map[string]any{"architecture": arch, "creation_date": time.Now().Unix(), "properties": map[string]string{imagePublicationKey: publicationID, "description": "BoxWeave root-only artifact import"}})
	if e != nil {
		return e
	}
	if e = tw.WriteHeader(&tar.Header{Name: "metadata.yaml", Mode: 0644, Size: int64(len(meta))}); e != nil {
		return e
	}
	if _, e = tw.Write(meta); e != nil {
		return e
	}
	if _, e = scanPortableRootPass(ctx, input, tw, arch, kind, &scan); e != nil {
		return e
	}
	if e = tw.Close(); e != nil {
		return e
	}
	return z.Close()
}
func (r Reader) PublishBackupRootImage(ctx context.Context, input io.ReadSeeker, publicationID string) (string, error) {
	return r.PublishPortableRootImage(ctx, input, publicationID, "instance_backup")
}
func (r Reader) PublishPortableRootImage(ctx context.Context, input io.ReadSeeker, publicationID, kind string) (string, error) {
	if input == nil || !publicationIDPattern.MatchString(publicationID) {
		return "", ErrNativeUnsupported
	}
	scan, e := scanPortableRoot(ctx, input, nil, "", kind)
	if e != nil {
		return "", e
	}
	c, e := r.confined(ctx)
	if e != nil {
		return "", e
	}
	if e = privateImageProject(c, r.Project); e != nil {
		return "", e
	}
	images, e := c.GetImages()
	if e != nil {
		return "", e
	}
	for _, im := range images {
		if im.Properties[imagePublicationKey] == publicationID {
			return "", ErrNotOwned
		}
	}
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		e := writePortableRootImageFromScan(ctx, input, pw, scan, publicationID, kind)
		_ = pw.CloseWithError(e)
		done <- e
	}()
	op, e := c.CreateImage(api.ImagesPost{ImagePut: api.ImagePut{Properties: map[string]string{imagePublicationKey: publicationID}}}, &incus.ImageCreateArgs{MetaFile: pr, Type: "container"})
	_ = pr.Close()
	produceErr := <-done
	if op != nil {
		id, oe := environmentNativeID(op)
		if e != nil {
			return id, e
		}
		if produceErr != nil {
			return id, produceErr
		}
		return id, oe
	}
	if e != nil {
		return "", e
	}
	if produceErr != nil {
		return "", produceErr
	}
	return "", ErrUnverified
}
