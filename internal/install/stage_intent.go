package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"syscall"

	"golang.org/x/sys/unix"
)

const freshStageIntentName = "install-stage-intent.json"

// Root-owned immutable intent, published before the first native dispatch.
// Neither the source path nor mutable installed files determine the original
// candidate identity. Older complete installations need no synthetic intent.
type freshStageIntent struct {
	Schema       int
	Origin       nativePeerFreshJournalRecord
	NativeReview NativePeerFreshGuardReview
	Manifest     Manifest
	Build        BuildIdentity
}

func freshStageIntentMatches(i freshStageIntent, origin nativePeerFreshJournalRecord, p Plan) bool {
	origin.Status = "DISPATCH_UNKNOWN"
	r := i.NativeReview
	digest := r.ReviewSHA256
	r.ReviewSHA256 = ""
	return i.Schema == 1 && i.Origin == origin && nativePeerFreshJournalRecordValid(origin) &&
		r.Mode == origin.Mode && r.HostSHA256 == origin.HostSHA256 && r.Project == origin.Project &&
		r.Bridge == origin.Bridge && r.NativeSHA256 == origin.NativeSHA256 && r.GuardSHA256 == origin.GuardSHA256 &&
		r.IPv4CIDR == origin.IPv4CIDR && r.IPv6CIDR == origin.IPv6CIDR &&
		digest == nativePrepareStateDigest("fresh-guard-review-v2", r) &&
		stageRecoveryManifestValid(i.Manifest, p) && i.Build.Version == i.Manifest.Version &&
		i.Build.Commit == i.Manifest.BuildCommit && i.Build.ForwardBaseline == ForwardBaseline && i.Build.StateSchema == ForwardStateSchema
}
func writeFreshStageIntent(d *os.File, origin nativePeerFreshJournalRecord, r NativePeerFreshGuardReview, m Manifest, b BuildIdentity) error {
	i := freshStageIntent{1, origin, r, m, b}
	raw, err := json.Marshal(i)
	if err != nil {
		return err
	}
	fd, err := unix.Openat(int(d.Fd()), freshStageIntentName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), freshStageIntentName)
	_, err = f.Write(append(raw, '\n'))
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	return d.Sync()
}
func readFreshStageIntent(p Plan, origin nativePeerFreshJournalRecord) (freshStageIntent, stageFileWitness, error) {
	var i freshStageIntent
	raw, w, err := stageFile(filepath.Join(nativePeerFreshJournalDir, freshStageIntentName), 0, 0600, 65536)
	if err != nil || w.GID != 0 || json.Unmarshal(raw, &i) != nil || !freshStageIntentMatches(i, origin, p) {
		return i, w, errors.New("STAGE_ORIGINAL_INSTALL_INTENT_UNVERIFIED")
	}
	canonical, e := json.Marshal(i)
	if e != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		return i, w, errors.New("STAGE_ORIGINAL_INSTALL_INTENT_UNVERIFIED")
	}
	return i, w, nil
}

// Publish manifest to the exact dedicated directory using its open inode.
// The service-owned directory cannot redirect the root writer to another
// path. Ownership is set before the no-replace rename.
func stageRecoverManifest(p Plan, m Manifest, uid, gid int) error {
	fd, err := unix.Open(p.StateDir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	d := os.NewFile(uintptr(fd), p.StateDir)
	defer d.Close()
	st, err := d.Stat()
	if err != nil {
		return err
	}
	own, ok := st.Sys().(*syscall.Stat_t)
	if !ok || own.Uid != uint32(uid) || own.Gid != uint32(gid) || st.Mode().Perm() != 0700 {
		return errors.New("STAGE_STATE_DIRECTORY_UNVERIFIED")
	}
	entries, err := d.ReadDir(-1)
	if err != nil || len(entries) != 0 {
		return errors.New("STAGE_EXISTING_LEDGER_OR_STATE_UNVERIFIED")
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	const tmp = ".boxweave-stage-manifest-recovery"
	n, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(n), tmp)
	defer unix.Unlinkat(fd, tmp, 0)
	if err = f.Chown(uid, gid); err == nil {
		err = f.Chmod(0600)
	}
	if err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	after, e := os.Lstat(p.StateDir)
	if e != nil || !os.SameFile(st, after) {
		return errors.New("STAGE_STATE_DIRECTORY_CHANGED")
	}
	if err = unix.Renameat2(fd, tmp, fd, "install-manifest.json", unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	return d.Sync()
}
func sameStageManifest(a, b Manifest) bool { return reflect.DeepEqual(a, b) }
