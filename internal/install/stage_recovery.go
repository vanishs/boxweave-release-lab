package install

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"

	"github.com/lxc/incus/v7/shared/api"
	"golang.org/x/sys/unix"
)

// StageRecoveryReview describes an exact interrupted fresh-install prefix.
// A new reviewed missing effect may be dispatched; already observed native
// effects are never replayed and no ledger is adopted.
type StageRecoveryReview struct {
	Project          string   `json:"project"`
	State            string   `json:"state"`
	Reason           string   `json:"reason,omitempty"`
	ReviewSHA256     string   `json:"review_sha256,omitempty"`
	HostSHA256       string   `json:"host_sha256,omitempty"`
	ManifestSHA256   string   `json:"manifest_sha256,omitempty"`
	BinarySHA256     string   `json:"binary_sha256,omitempty"`
	UnitSHA256       string   `json:"unit_sha256,omitempty"`
	NativeSHA256     string   `json:"native_sha256,omitempty"`
	FilesSHA256      string   `json:"files_sha256,omitempty"`
	Next             string   `json:"next_action,omitempty"`
	IntentSHA256     string   `json:"intent_sha256,omitempty"`
	MissingArtifacts []string `json:"missing_artifacts,omitempty"`
}

type stageFileWitness struct {
	Path          string
	SHA256        string
	Device, Inode uint64
	Size          int64
	Mode          uint32
	UID, GID      uint32
}

func stageFile(path string, uid uint32, mode os.FileMode, limit int64) ([]byte, stageFileWitness, error) {
	var w stageFileWitness
	b, st, err := diagnosticReadFile(path, uid, mode == 0600, limit)
	if err != nil || st.Mode().Perm() != mode {
		return nil, w, errors.New("exact staged artifact unavailable")
	}
	own, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, w, errors.New("staged inode unverified")
	}
	w = stageFileWitness{path, diagnosticHash(b), uint64(own.Dev), own.Ino, st.Size(), uint32(mode), own.Uid, own.Gid}
	return b, w, nil
}

func stageRecoveryAbsent(paths ...string) bool {
	for _, path := range paths {
		if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
			return false
		}
	}
	return true
}

func stageRecoveryInactive(ctx context.Context, name string, absent bool) bool {
	o := diagnosticSystemd(ctx, name, "LoadState", "ActiveState", "MainPID")
	if o["ActiveState"] != "inactive" || o["MainPID"] != "" && o["MainPID"] != "0" {
		return false
	}
	if absent {
		return o["LoadState"] == "not-found"
	}
	return o["LoadState"] == "not-found" || o["LoadState"] == "loaded" && o["MainPID"] == "0"
}

func stageRecoveryManifestValid(m Manifest, p Plan) bool {
	return m.Schema == manifestSchema && m.Project == p.Project && m.ServiceUser == p.User &&
		m.StateDir == p.StateDir && m.BinaryPath == p.BinaryPath && m.Socket == p.Socket &&
		m.ScopedPeerMode == nativePeerFreshMode && m.ForwardBaseline == ForwardBaseline &&
		m.RestartRequired && !m.ServiceActive && validRetirementReviewSHA(m.BinarySHA256) &&
		m.UnitSHA256 == diagnosticHash([]byte(unit(p))) && exactBuildCommit.MatchString(m.BuildCommit) &&
		m.RetirementUnitSHA256 == "" && m.RetirementBridge == "" && m.RetirementACL == "" && m.RetirementNativeReviewSHA == ""
}

func stageRecoveryNative(ctx context.Context, project string, pendingQuarantine bool) (string, error) {
	return stageRecoveryNativeWithGuard(ctx, project, pendingQuarantine, false)
}

// A historical verified receipt does not prove the volatile kernel table
// survived reboot. Allow an absent table only for a distinct restore review;
// require all the same original native postimage and empty-scope witnesses.
func stageRecoveryNativeWithGuard(ctx context.Context, project string, pendingQuarantine, guardAbsent bool) (string, error) {
	r, initial, err := nativePeerFreshVerifiedPlan()
	if err != nil || r.Project != project {
		return "", errors.New("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
	}
	if pendingQuarantine {
		if err := stagePendingQuarantineIntent(nativePeerFreshJournalDir, 0, r); err != nil {
			return "", err
		}
	} else if nativePeerFreshQuarantineReceipt(r) != nil {
		return "", errors.New("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
	}
	pre, err := scopedPreimageReadValidated(r, scopedRetirementPreimageValid)
	if err != nil {
		return "", errors.New("STAGE_NATIVE_PREIMAGE_UNVERIFIED")
	}
	// No later root lifecycle history is eligible. The five original files
	// describe the original empty installation, never a reconstructed one.
	names, err := os.ReadDir(nativePeerFreshJournalDir)
	expected := map[string]bool{"intent.json": true, "guard-verified.json": true,
		"quarantine-intent.json": true, "quarantine-verified.json": true,
		scopedRetirementPreimageName: true}
	if pendingQuarantine {
		delete(expected, "quarantine-verified.json")
	}
	// A fresh setup may have other fixed files written before Stage in
	// future versions. Until their semantics are known, refuse adoption.
	if !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, freshStageIntentName)) {
		expected[freshStageIntentName] = true
	}
	if err != nil || len(names) != len(expected) {
		return "", errors.New("STAGE_ROOT_HISTORY_UNVERIFIED")
	}
	files := make([]stageFileWitness, 0, len(names))
	for _, n := range names {
		if !expected[n.Name()] {
			return "", errors.New("STAGE_ROOT_HISTORY_UNVERIFIED")
		}
		_, w, e := stageFile(filepath.Join(nativePeerFreshJournalDir, n.Name()), 0, 0600, 262144)
		if e != nil {
			return "", errors.New("STAGE_ROOT_HISTORY_UNVERIFIED")
		}
		files = append(files, w)
	}
	o := diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState", "MainPID")
	if o["LoadState"] != "loaded" || o["ActiveState"] != "active" || o["MainPID"] == "" || o["MainPID"] == "0" {
		return "", errors.New("STAGE_INCUS_RUNTIME_UNVERIFIED")
	}
	c, err := prepareClient(ctx)
	if err != nil {
		return "", errors.New("STAGE_NATIVE_UNAVAILABLE")
	}
	c = c.UseProject("default")
	own := c.UseProject(project)
	pf, pr, nw, err := nativePeerFreshQuarantineRead(ctx, c, r, "")
	if err != nil || !reflect.DeepEqual(pf.Writable(), pre.AfterProfile) ||
		!reflect.DeepEqual(pr.Writable(), pre.AfterProject) || !reflect.DeepEqual(nw.Writable(), pre.Bridge) ||
		len(pf.UsedBy) != 0 || nativePeerBridgeConsumersOwned(nw.UsedBy, project, nil) != nil {
		return "", errors.New("STAGE_NATIVE_POSTIMAGE_DRIFT")
	}
	instances, err := own.GetInstanceNames(api.InstanceTypeAny)
	if err != nil || len(instances) != 0 {
		return "", errors.New("STAGE_NATIVE_PROJECT_NOT_EMPTY")
	}
	ops, err := own.GetOperations()
	if err != nil {
		return "", errors.New("STAGE_NATIVE_OPERATIONS_UNVERIFIED")
	}
	for _, op := range ops {
		if !op.StatusCode.IsFinal() {
			return "", errors.New("STAGE_NATIVE_OPERATIONS_ACTIVE")
		}
	}
	owned, _, err := nativeScopedInstances(c, project, nw)
	if err != nil || len(owned) != 0 || nativePeerBridgeKernelNoLivePorts(ctx, r.Bridge) != nil ||
		stageGuardWitness(ctx, initial, guardAbsent) != nil {
		return "", errors.New("STAGE_NATIVE_GUARD_OR_SCOPE_DRIFT")
	}
	// Recheck the original root file identities after the native observations.
	for _, w := range files {
		_, again, e := stageFile(w.Path, w.UID, os.FileMode(w.Mode), 262144)
		if e != nil || again != w {
			return "", errors.New("STAGE_ROOT_HISTORY_CHANGED")
		}
	}
	if pendingQuarantine {
		if err := stagePendingQuarantineIntent(nativePeerFreshJournalDir, 0, r); err != nil {
			return "", err
		}
	}
	if stageGuardWitness(ctx, initial, guardAbsent) != nil {
		return "", errors.New("STAGE_NATIVE_GUARD_OR_SCOPE_DRIFT")
	}
	return nativePrepareStateDigest("stage-recovery-native-v2", r, pre, files, initial.DigestSHA256, guardAbsent, o), ctx.Err()
}

// Read-only. Root-owned evidence and exact scope are necessary even for a
// candidate observer; the runtime architecture does not become "proven" here.
func ReviewStageRecovery(ctx context.Context, p Plan) StageRecoveryReview {
	out := StageRecoveryReview{Project: p.Project, State: "BLOCKED"}
	refuse := func(code string) StageRecoveryReview { out.Reason = code; return out }
	if os.Geteuid() != 0 || safe(p) != nil || p.User != "boxweave" || p.Socket != "/var/lib/incus/unix.socket.user" {
		return refuse("STAGE_FIXED_LOCAL_ROOT_REQUIRED")
	}
	uid, gid, err := ServiceIdentity(p)
	if err != nil || p.Project != "user-"+strconv.Itoa(uid) {
		return refuse("STAGE_SERVICE_IDENTITY_UNVERIFIED")
	}
	for _, check := range []func() error{CheckForwardFence, CheckScopedDrainFence, CheckOfflineRetirementFence, CheckScopedRetirementFence, CheckScopedGuardDegraded} {
		if check() != nil {
			return refuse("STAGE_OTHER_ORIGINAL_OR_GUARD_BLOCKED")
		}
	}
	if !stageRecoveryAbsent(controllerProtectionPath, scopedLifecycleSocket, nativePrepareJournalPath, nativePeerRootUnitPath, nativeRetirementUnitPath) {
		return refuse("STAGE_UNEXPECTED_LOCAL_ARTIFACT")
	}
	st, err := os.Lstat(p.StateDir)
	missingDir := errors.Is(err, os.ErrNotExist)
	var entries []os.DirEntry
	if !missingDir {
		if err != nil || !st.IsDir() || st.Mode().Perm() != 0700 {
			return refuse("STAGE_STATE_DIRECTORY_UNVERIFIED")
		}
		d, ok := st.Sys().(*syscall.Stat_t)
		if !ok || d.Uid != uint32(uid) || d.Gid != uint32(gid) {
			return refuse("STAGE_STATE_DIRECTORY_UNVERIFIED")
		}
		entries, err = os.ReadDir(p.StateDir)
		if err != nil {
			return refuse("STAGE_EXISTING_LEDGER_OR_STATE_UNVERIFIED")
		}
	}
	missingManifest := len(entries) == 0
	if !missingManifest && (len(entries) != 1 || entries[0].Name() != "install-manifest.json") {
		return refuse("STAGE_EXISTING_LEDGER_OR_STATE_UNVERIFIED")
	}
	var m Manifest
	var mf stageFileWitness
	files := []stageFileWitness{}
	if !missingManifest {
		raw, w, e := stageFile(manifestPath(p), uint32(uid), 0600, 65536)
		mf = w
		if e != nil || mf.GID != uint32(gid) || json.Unmarshal(raw, &m) != nil || !stageRecoveryManifestValid(m, p) {
			return refuse("STAGE_MANIFEST_UNVERIFIED")
		}
		files = append(files, mf)
	}
	if missingManifest || !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, freshStageIntentName)) {
		origin, _, e := stageNativeOrigin(p)
		if e != nil {
			return refuse("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
		}
		i, w, e := readFreshStageIntent(p, origin)
		if e != nil {
			return refuse(e.Error())
		}
		if !missingManifest && !sameStageManifest(m, i.Manifest) {
			return refuse("STAGE_MANIFEST_ORIGINAL_CONFLICT")
		}
		m = i.Manifest
		out.IntentSHA256 = w.SHA256
		files = append(files, w)
	}
	missingBinary := stageRecoveryAbsent(p.BinaryPath)
	if missingDir && !missingBinary || missingBinary && !missingManifest {
		return refuse("STAGE_LOCAL_PREFIX_CONFLICT")
	}
	var exe stageFileWitness
	if missingDir {
		out.MissingArtifacts = append(out.MissingArtifacts, "state_directory")
	}
	if missingBinary {
		out.MissingArtifacts = append(out.MissingArtifacts, "binary")
		// Source may be supplied only to reproduce the original immutable
		// candidate, never to adopt another build or to run a root probe.
		if p.SourceBinary != "" {
			candidate, w, e := stageRecoverySource(p, m)
			if e != nil || candidate.Build.Version != m.Version || candidate.Build.Commit != m.BuildCommit || candidate.Build.ForwardBaseline != ForwardBaseline || candidate.Build.StateSchema != ForwardStateSchema {
				return refuse("STAGE_ORIGINAL_CANDIDATE_UNVERIFIED")
			}
			files = append(files, w)
		}

	} else {
		_, w, e := stageFile(p.BinaryPath, 0, 0755, 128<<20)
		if e != nil || w.GID != 0 || w.SHA256 != m.BinarySHA256 {
			return refuse("STAGE_BINARY_UNVERIFIED")
		}
		exe = w
		b, e := verifiedSourceBuild(p, p.BinaryPath)
		if e != nil || b.Version != m.Version || b.Commit != m.BuildCommit || b.ForwardBaseline != ForwardBaseline || b.StateSchema != ForwardStateSchema {
			return refuse("STAGE_BINARY_BUILD_UNVERIFIED")
		}
		files = append(files, exe)
	}
	missingPaths := []string{}
	for _, u := range stageScopedArtifacts() {
		if stageRecoveryAbsent(u.path) {
			if !missingManifest || out.IntentSHA256 == "" {
				return refuse("STAGE_SCOPED_UNIT_UNVERIFIED")
			}
			out.MissingArtifacts = append(out.MissingArtifacts, u.key)
			missingPaths = append(missingPaths, u.path)
			continue
		}
		if len(out.MissingArtifacts) != 0 {
			return refuse("STAGE_LOCAL_PREFIX_CONFLICT")
		}
		raw, w, e := stageFile(u.path, 0, 0644, 65536)
		if e != nil || w.GID != 0 || string(raw) != u.body {
			return refuse("STAGE_SCOPED_UNIT_UNVERIFIED")
		}
		files = append(files, w)
	}
	early := len(out.MissingArtifacts) != 0
	if missingManifest {
		out.MissingArtifacts = append(out.MissingArtifacts, "manifest")
	}
	missing := stageRecoveryAbsent(p.UnitPath)
	if missingManifest && !missing {
		return refuse("STAGE_UNEXPECTED_CONTROLLER_UNIT")
	}
	if missing {
		out.MissingArtifacts = append(out.MissingArtifacts, "controller_unit")
		missingPaths = append(missingPaths, p.UnitPath)
	} else {
		raw, w, e := stageFile(p.UnitPath, 0, 0644, 65536)
		if e != nil || w.GID != 0 || string(raw) != unit(p) {
			return refuse("STAGE_CONTROLLER_UNIT_CONFLICT")
		}
		files = append(files, w)
	}
	if !stageRecoveryInactive(ctx, serviceName, missing) ||
		!stageRecoveryInactive(ctx, scopedGuardUnitName, stageRecoveryAbsent(scopedGuardUnitPath)) ||
		!stageRecoveryInactive(ctx, scopedLifecycleUnitName, stageRecoveryAbsent(scopedLifecycleUnitPath)) {
		return refuse("STAGE_RUNTIME_NOT_PROVEN_INACTIVE")
	}
	for _, path := range []string{p.StateDir, p.BinaryPath, p.UnitPath, scopedGuardUnitPath, scopedLifecycleUnitPath, scopedIncusDropIn} {
		parent := filepath.Dir(path)
		if path == scopedIncusDropIn && stageRecoveryAbsent(parent) {
			parent = filepath.Dir(parent)
		}
		if stageTrustedRootDirectory(parent) != nil {
			return refuse("STAGE_ARTIFACT_PARENT_UNVERIFIED")
		}
	}
	host, err := migrationHostDigest()
	if err != nil {
		return refuse("STAGE_HOST_UNVERIFIED")
	}
	pendingQuarantine := stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "quarantine-verified.json"))
	if pendingQuarantine && (!missingDir || !missingBinary || !missingManifest || !missing || out.IntentSHA256 == "" ||
		len(missingPaths) != len(stageScopedArtifacts())+1) {
		return refuse("STAGE_NATIVE_RECEIPT_LOCAL_PREFIX_CONFLICT")
	}
	prefix, err := stageNativeReview(ctx, p, pendingQuarantine)
	nativeStep, digest := prefix.Step, prefix.Digest
	if err != nil {
		return refuse(err.Error())
	}
	// The volatile coordination gate is created before native Stage. A reboot
	// can remove it even when all persistent artifacts have been restored.
	// Bind a present gate's exact inode; only an absent gate is repairable.
	gateMissing := stageRecoveryAbsent(forwardGatePath)
	if gateMissing {
		out.MissingArtifacts = append(out.MissingArtifacts, "forward_gate")
	} else {
		_, w, e := stageFile(forwardGatePath, 0, 0644, 65536)
		if e != nil {
			return refuse("STAGE_FORWARD_GATE_UNVERIFIED")
		}
		files = append(files, w)
	}
	// Re-read every file and the absent prefix before returning evidence.
	for _, w := range files {
		_, again, e := stageFile(w.Path, w.UID, os.FileMode(w.Mode), 128<<20)
		if e != nil || again != w {
			return refuse("STAGE_EVIDENCE_CHANGED")
		}
	}
	if missingDir {
		if !stageRecoveryAbsent(p.StateDir) {
			return refuse("STAGE_EVIDENCE_CHANGED")
		}
	} else {
		entries, err = os.ReadDir(p.StateDir)
		again, statErr := os.Lstat(p.StateDir)
		if err != nil || statErr != nil || !os.SameFile(st, again) || (missingManifest && len(entries) != 0 || !missingManifest && (len(entries) != 1 || entries[0].Name() != "install-manifest.json")) {
			return refuse("STAGE_EVIDENCE_CHANGED")
		}
	}
	if missingBinary && !stageRecoveryAbsent(p.BinaryPath) || !stageRecoveryAbsent(missingPaths...) ||
		gateMissing && !stageRecoveryAbsent(forwardGatePath) ||
		!stageRecoveryInactive(ctx, serviceName, missing) || ctx.Err() != nil {
		return refuse("STAGE_EVIDENCE_CHANGED")
	}
	out.HostSHA256 = host
	out.ManifestSHA256 = mf.SHA256
	if missingManifest {
		raw, e := json.MarshalIndent(m, "", "  ")
		if e != nil {
			return refuse("STAGE_MANIFEST_UNVERIFIED")
		}
		out.ManifestSHA256 = diagnosticHash(raw)
	}
	out.BinarySHA256 = m.BinarySHA256
	out.UnitSHA256 = m.UnitSHA256
	out.NativeSHA256 = digest
	// Bind the exact existing directory inode as well as its contents.
	var directory any
	if !missingDir {
		own := st.Sys().(*syscall.Stat_t)
		directory = []uint64{uint64(own.Dev), own.Ino, uint64(own.Uid), uint64(own.Gid), uint64(st.Mode().Perm())}
	}
	out.FilesSHA256 = nativePrepareStateDigest("stage-recovery-files-v3", files, directory, gateMissing)
	if nativeStep != "" {
		out.MissingArtifacts = append([]string{nativeStep}, out.MissingArtifacts...)
	}
	if missingBinary && p.SourceBinary == "" {
		out.Next = "PROVIDE_ORIGINAL_INSTALL_CANDIDATE"
		return refuse("STAGE_ORIGINAL_CANDIDATE_REQUIRED")
	}
	if !missing && nativeStep == "" && !gateMissing {
		out.State = "STAGED"
		out.Next = "INSTALL_ACTIVATE"
		return out
	}
	out.State = "REVIEW_READY"
	out.Next = "RESTORE_EXACT_MISSING_CONTROLLER_UNIT"
	if missingManifest {
		out.Next = "RESTORE_EXACT_MISSING_MANIFEST_AND_CONTROLLER_UNIT"
	}
	if early {
		out.Next = "RESTORE_EXACT_MISSING_STAGE_PREFIX"
	}
	if !missing && gateMissing {
		out.Next = "RESTORE_EXACT_MISSING_FORWARD_GATE"
	}
	if nativeStep != "" {
		out.Next = "RESUME_" + strings.ToUpper(nativeStep)
		if nativeStep == "quarantine_receipt" {
			out.Next = "SETTLE_VERIFIED_NATIVE_QUARANTINE_RECEIPT"
		}
	}
	out.ReviewSHA256 = nativePrepareStateDigest("stage-recovery-review-v1", out)
	return out
}

// Publish one fixed unit atomically, without replacing any existing path.
// No service activation or native mutation is bundled into this action.
func stageRecoveryPublish(path string, body []byte) error {
	return stageRecoveryPublishMode(path, body, 0644)
}
func stageRecoveryPublishMode(path string, body []byte, mode os.FileMode) error {
	parent := filepath.Dir(path)
	if err := stageTrustedRootDirectory(parent); err != nil {
		return err
	}
	f, err := os.CreateTemp(parent, ".boxweave-stage-recovery-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chown(0, 0); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		_, err = f.Write(body)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, path, unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	dir, err := os.Open(parent)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// Caller holds the existing local maintenance lock and explicit reviewed
// approval. Recompute the complete precondition; never overwrite a unit.
func ApplyStageRecovery(ctx context.Context, p Plan, review string, approved bool) (StageRecoveryReview, error) {
	if !approved || !validRetirementReviewSHA(review) || os.Geteuid() != 0 {
		return StageRecoveryReview{Project: p.Project, State: "BLOCKED", Reason: "STAGE_EXACT_APPROVAL_REQUIRED"}, errors.New("exact local stage recovery approval required")
	}
	r := ReviewStageRecovery(ctx, p)
	if r.State != "REVIEW_READY" || r.ReviewSHA256 != review {
		return r, errors.New("STAGE_REVIEW_CHANGED_OR_BLOCKED")
	}
	// Settlement changes the native-history digest. Never bundle local Stage
	// publication with this approval: return a fresh review for that step.
	if len(r.MissingArtifacts) > 0 && r.MissingArtifacts[0] == "quarantine_receipt" {
		if err := stageSettleQuarantineReceipt(ctx, p, r); err != nil {
			return r, err
		}
		after := ReviewStageRecovery(ctx, p)
		if after.State != "REVIEW_READY" || after.IntentSHA256 != r.IntentSHA256 ||
			after.ManifestSHA256 != r.ManifestSHA256 || after.BinarySHA256 != r.BinarySHA256 ||
			after.UnitSHA256 != r.UnitSHA256 || after.FilesSHA256 != r.FilesSHA256 ||
			!reflect.DeepEqual(after.MissingArtifacts, r.MissingArtifacts[1:]) {
			return after, errors.New("STAGE_NATIVE_RECEIPT_POSTCONDITION_UNVERIFIED")
		}
		return after, nil
	}
	if len(r.MissingArtifacts) > 0 && (strings.HasPrefix(r.MissingArtifacts[0], "native_") || r.MissingArtifacts[0] == "guard_receipt") {
		return stageApplyNativePrefix(ctx, p, r)
	}
	original := r
	for len(r.MissingArtifacts) > 0 {
		step := r.MissingArtifacts[0]
		if err := stageRecoverOne(p, r, step); err != nil {
			return r, err
		}
		after := ReviewStageRecovery(ctx, p)
		if (after.State != "STAGED" && after.State != "REVIEW_READY") || after.ManifestSHA256 != original.ManifestSHA256 ||
			after.BinarySHA256 != original.BinarySHA256 || after.NativeSHA256 != original.NativeSHA256 || after.UnitSHA256 != original.UnitSHA256 ||
			after.IntentSHA256 != original.IntentSHA256 || !reflect.DeepEqual(after.MissingArtifacts, r.MissingArtifacts[1:]) && !(len(after.MissingArtifacts) == 0 && len(r.MissingArtifacts) == 1) {
			return after, errors.New("STAGE_PREFIX_POSTCONDITION_UNVERIFIED")
		}
		r = after
	}
	if r.State != "STAGED" {
		return r, errors.New("STAGE_POSTCONDITION_UNVERIFIED")
	}
	return r, nil
}
