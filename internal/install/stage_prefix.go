package install

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

type stageScopedArtifact struct{ key, path, body string }

func stageScopedArtifacts() []stageScopedArtifact {
	return []stageScopedArtifact{{"guard_unit", scopedGuardUnitPath, scopedGuardUnitText}, {"lifecycle_unit", scopedLifecycleUnitPath, scopedLifecycleUnitText}, {"incus_drop_in", scopedIncusDropIn, scopedIncusDropInText}}
}
func stageRecoverySource(p Plan, m Manifest) (ForwardUpgradeIdentity, stageFileWitness, error) {
	var zero ForwardUpgradeIdentity
	var w stageFileWitness
	if p.SourceBinary == p.BinaryPath || !filepath.IsAbs(p.SourceBinary) || filepath.Clean(p.SourceBinary) != p.SourceBinary {
		return zero, w, errors.New("STAGE_ORIGINAL_CANDIDATE_UNVERIFIED")
	}
	raw, st, e := diagnosticReadFile(p.SourceBinary, 0, false, 128<<20)
	if e != nil || diagnosticHash(raw) != m.BinarySHA256 {
		return zero, w, errors.New("STAGE_ORIGINAL_CANDIDATE_UNVERIFIED")
	}
	_, w, e = stageFile(p.SourceBinary, 0, st.Mode().Perm(), 128<<20)
	if e != nil || w.SHA256 != m.BinarySHA256 {
		return zero, w, errors.New("STAGE_ORIGINAL_CANDIDATE_UNVERIFIED")
	}
	p.ExpectedDigest = m.BinarySHA256
	candidate, e := forwardCandidate(p)
	return candidate, w, e
}
func stageRecoverOne(p Plan, r StageRecoveryReview, step string) error {
	if step == "forward_gate" {
		if CheckForwardFence() != nil || !stageRecoveryAbsent(forwardGatePath) {
			return errors.New("STAGE_FORWARD_GATE_CHANGED")
		}
		return ensureForwardGate()
	}
	if step == "controller_unit" {
		return stageRecoveryPublish(p.UnitPath, []byte(unit(p)))
	}
	origin, _, err := nativePeerFreshVerifiedPlan()
	if err != nil {
		return err
	}
	i, w, err := readFreshStageIntent(p, origin)
	if err != nil || w.SHA256 != r.IntentSHA256 {
		return errors.New("STAGE_ORIGINAL_INSTALL_INTENT_CHANGED")
	}
	uid, gid, err := ServiceIdentity(p)
	if err != nil || p.Project != "user-"+strconv.Itoa(uid) {
		return errors.New("STAGE_SERVICE_IDENTITY_UNVERIFIED")
	}
	switch step {
	case "state_directory":
		// A fully verified original fresh setup proves this fixed target was
		// absent. Publish an empty owned directory without replacing a target.
		return stageRecoverDirectory(p.StateDir, uid, gid, 0700)
	case "binary":
		raw, _, e := diagnosticReadFile(p.SourceBinary, 0, false, 128<<20)
		if e != nil || diagnosticHash(raw) != i.Manifest.BinarySHA256 {
			return errors.New("STAGE_ORIGINAL_CANDIDATE_CHANGED")
		}
		return stageRecoveryPublishMode(p.BinaryPath, raw, 0755)
	case "manifest":
		return stageRecoverManifest(p, i.Manifest, uid, gid)
	}
	for _, u := range stageScopedArtifacts() {
		if u.key != step {
			continue
		}
		if u.key == "incus_drop_in" && stageRecoveryAbsent(filepath.Dir(u.path)) {
			if err = stageRecoverDirectory(filepath.Dir(u.path), 0, 0, 0755); err != nil {
				return err
			}
		}
		return stageRecoveryPublish(u.path, []byte(u.body))
	}
	return errors.New("STAGE_UNKNOWN_PREFIX_ARTIFACT")
}

// No replacement of pre-existing state or unit directories. Parent is fixed,
// trusted root-owned and not writable by the restricted service identity.
func stageTrustedRootDirectory(parent string) error {
	phys, e := filepath.EvalSymlinks(parent)
	st, err := os.Lstat(parent)
	if e != nil || phys != parent || err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return errors.New("STAGE_DIRECTORY_PARENT_UNVERIFIED")
	}
	own, ok := st.Sys().(*syscall.Stat_t)
	if !ok || own.Uid != 0 {
		return errors.New("STAGE_DIRECTORY_PARENT_UNVERIFIED")
	}
	return nil
}
func stageRecoverDirectory(path string, uid, gid int, mode os.FileMode) error {
	parent := filepath.Dir(path)
	if err := stageTrustedRootDirectory(parent); err != nil {
		return err
	}
	d, err := os.MkdirTemp(parent, ".boxweave-stage-directory-")
	if err != nil {
		return err
	}
	defer os.Remove(d)
	if err = os.Chown(d, uid, gid); err != nil {
		return err
	}
	if err = os.Chmod(d, mode); err != nil {
		return err
	}
	f, err := os.Open(d)
	if err != nil {
		return err
	}
	e := f.Sync()
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if err = unix.Renameat2(unix.AT_FDCWD, d, unix.AT_FDCWD, path, unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	f, err = os.Open(parent)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
