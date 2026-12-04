package install

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// ScopedRetirementPolicy is an exact approved policy witness, not a
// runtime hardening endorsement. Only the fixed, reviewed policy qualifies.
type ScopedRetirementPolicy struct {
	Path string `json:"path"`
	SHA  string `json:"sha256"`
	Mode int    `json:"mode"`
	Kind string `json:"kind"`
}

func knownScopedRetirementPolicy(p ScopedRetirementPolicy) bool {
	return p == (ScopedRetirementPolicy{knownLXC255PolicyPath, knownLXC255PolicySHA, 0644, "EXACT_LXC255_SCOPED_RETIREMENT"})
}

func mappedRoot(raw string) bool {
	rows := strings.Split(strings.TrimSpace(raw), "\n")
	if len(rows) == 0 {
		return false
	}
	for i, row := range rows {
		f := strings.Fields(row)
		if len(f) != 3 {
			return false
		}
		vals := make([]uint64, 3)
		for j, v := range f {
			n, e := strconv.ParseUint(v, 10, 32)
			if e != nil {
				return false
			}
			vals[j] = n
		}
		if vals[2] == 0 || i == 0 && (vals[0] != 0 || vals[1] == 0) {
			return false
		}
	}
	return true
}

// ScopedRetirementFile binds the exact installer artifact approved in the
// Python retirement coordinator, including the file identity and content.
type ScopedRetirementFile struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	Mode   uint32 `json:"mode"`
	Size   int64  `json:"size"`
	SHA    string `json:"sha256"`
}

func scopedRetirementProtectionMatches(approved *ScopedRetirementFile) bool {
	raw, st, err := diagnosticReadFile(controllerProtectionPath, 0, false, 4096)
	if approved == nil {
		return errors.Is(err, os.ErrNotExist)
	}
	if err != nil || st.Mode().Perm() != 0644 || string(raw) != controllerProtectionBody {
		return false
	}
	own, ok := st.Sys().(*syscall.Stat_t)
	if !ok || own.Gid != 0 {
		return false
	}
	return *approved == (ScopedRetirementFile{uint64(own.Dev), own.Ino, uint32(st.Mode().Perm()), st.Size(), diagnosticHash(raw)})
}

// Both exact inherited policy and the fixed installer-managed protection can
// be present on the controller. No extra or reordered overlay is permitted.
func scopedRetirementPolicyContract(unit string, p *ScopedRetirementPolicy, managed bool) (paths, noNewPrivileges string, ok bool) {
	switch unit {
	case serviceName, scopedGuardUnitName, scopedLifecycleUnitName:
	default:
		return "", "", false
	}
	if managed && unit != serviceName {
		return "", "", false
	}
	if p != nil {
		if !knownScopedRetirementPolicy(*p) {
			return "", "", false
		}
		paths, noNewPrivileges = p.Path, "no"
	}
	if managed {
		if paths != "" {
			paths += " "
		}
		paths += controllerProtectionPath
		noNewPrivileges = "yes"
	}
	return paths, noNewPrivileges, paths != ""
}

func scopedRetirementInheritedEnvironment(ctx context.Context, p ScopedRetirementPolicy) bool {
	if !knownScopedRetirementPolicy(p) || !knownLXC255DropIn(p.Path) || os.Geteuid() != 0 {
		return false
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-detect-virt", "--container")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	b, e := cmd.Output()
	if e != nil || strings.TrimSpace(string(b)) != "lxc" {
		return false
	}
	for _, name := range []string{"uid", "gid"} {
		b, e := os.ReadFile("/proc/self/" + name + "_map")
		if e != nil || !mappedRoot(string(b)) {
			return false
		}
	}
	for _, dir := range []string{"/", "/run", "/run/systemd", "/run/systemd/system", "/run/systemd/system/service.d"} {
		st, e := os.Lstat(dir)
		if e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
			return false
		}
		// diagnosticReadFile independently requires root-owned no-symlink file.
		own, ok := st.Sys().(*syscall.Stat_t)
		if !ok || own.Uid != 0 {
			return false
		}
	}
	return knownLXC255DropIn(p.Path)
}

// Called by the exact local drain coordinator for both read-only preview
// and dispatch. The approved artifact identity is rechecked before effects.
func VerifyScopedDrainEffectiveUnits(ctx context.Context, units []MaintenanceUnit, policies map[string]ScopedRetirementPolicy, files map[string]ScopedRetirementFile) error {
	if os.Geteuid() != 0 {
		return errors.New("SCOPED_DRAIN_EFFECTIVE_UNIT_UNVERIFIED")
	}
	var protection *ScopedRetirementFile
	if f, present := files[controllerProtectionPath]; present {
		protection = &f
	}
	if !scopedRetirementProtectionMatches(protection) {
		return errors.New("SCOPED_DRAIN_CONTROLLER_PROTECTION_DRIFT")
	}
	matched := 0
	seenController := false
	for _, u := range units {
		if u.EffectiveFile.State != "OBSERVED" && u.EffectiveFile.State != "ABSENT" {
			return errors.New("SCOPED_DRAIN_EFFECTIVE_UNIT_UNVERIFIED")
		}
		p, inherited := policies[u.Name]
		managed := u.Name == serviceName && protection != nil
		if u.Name == serviceName {
			seenController = true
		}
		if !inherited && !managed && u.DropIns == "ABSENT" {
			continue
		}
		var policy *ScopedRetirementPolicy
		expectedHint := "MANAGED_CONTROLLER_PROTECTION_REVIEW_REQUIRED"
		if inherited {
			policy = &p
			expectedHint = "KNOWN_LXC255_SCOPED_RETIREMENT_REVIEW_REQUIRED"
			matched++
		}
		if (!inherited && !managed) || u.DropIns != expectedHint ||
			u.EffectiveFile.State != "OBSERVED" ||
			!verifyScopedRetirementPolicy(ctx, u.Name, policy, managed) {
			return errors.New("SCOPED_DRAIN_EFFECTIVE_UNIT_UNVERIFIED")
		}
	}
	if !seenController || matched != len(policies) || (matched != 0 && matched != 3) {
		return errors.New("SCOPED_DRAIN_APPROVED_POLICY_DRIFT")
	}
	if !scopedRetirementProtectionMatches(protection) {
		return errors.New("SCOPED_DRAIN_CONTROLLER_PROTECTION_DRIFT")
	}
	return nil
}

func verifyScopedRetirementPolicy(ctx context.Context, unit string, p *ScopedRetirementPolicy, managed bool) bool {
	paths, noNewPrivileges, ok := scopedRetirementPolicyContract(unit, p, managed)
	if !ok || p != nil && !scopedRetirementInheritedEnvironment(ctx, *p) {
		return false
	}
	props := diagnosticSystemd(ctx, unit, "LoadState", "FragmentPath", "DropInPaths", "NeedDaemonReload", "Type", "User", "Group", "KillMode", "UMask", "NoNewPrivileges", "ProtectSystem", "ProtectHome", "PrivateTmp", "CapabilityBoundingSet", "AmbientCapabilities", "RequiredBy", "BoundBy", "RequisiteOf", "ConsistsOf", "PropagatesStopTo", "ExecStart", "ExecStartPre", "ExecStartPost", "ExecCondition", "ExecStop", "ExecStopPost", "ExecReload")
	if props["LoadState"] != "loaded" || props["DropInPaths"] != paths || props["NeedDaemonReload"] != "no" || props["NoNewPrivileges"] != noNewPrivileges || props["KillMode"] != "control-group" || props["UMask"] != "0077" || props["Group"] != "" {
		return false
	}
	switch unit {
	case "boxweave.service":
		if props["FragmentPath"] != "/etc/systemd/system/boxweave.service" || props["Type"] != "simple" || props["User"] != "boxweave" || props["ProtectSystem"] != "strict" || props["ProtectHome"] != "yes" || props["PrivateTmp"] != "yes" || props["CapabilityBoundingSet"] != "" || props["AmbientCapabilities"] != "" {
			return false
		}
	case scopedGuardUnitName:
		if props["FragmentPath"] != scopedGuardUnitPath || props["Type"] != "oneshot" || props["User"] != "" {
			return false
		}
	case scopedLifecycleUnitName:
		if props["FragmentPath"] != scopedLifecycleUnitPath || props["Type"] != "simple" || props["User"] != "" {
			return false
		}
	default:
		return false
	}
	raw, _, e := diagnosticReadFile(props["FragmentPath"], 0, false, 65536)
	if e != nil {
		return false
	}
	starts := []string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "ExecStart=") {
			starts = append(starts, strings.TrimPrefix(line, "ExecStart="))
		}
	}
	if len(starts) != 1 || strings.Count(props["ExecStart"], "argv[]=") != 1 || !strings.Contains(props["ExecStart"], "{ path=/usr/local/bin/boxweave ; argv[]="+starts[0]+" ; ignore_errors=no ;") {
		return false
	}
	for _, key := range []string{"ExecStartPre", "ExecStartPost", "ExecCondition", "ExecStop", "ExecStopPost", "ExecReload"} {
		if props[key] != "" {
			return false
		}
	}
	for _, k := range []string{"RequiredBy", "BoundBy", "RequisiteOf", "ConsistsOf", "PropagatesStopTo"} {
		v, ok := props[k]
		if !ok {
			return false
		}
		for _, ref := range strings.Fields(v) {
			if unit != scopedGuardUnitName || (ref != "incus.service" && ref != scopedLifecycleUnitName) {
				return false
			}
		}
	}
	return p == nil || knownLXC255DropIn(p.Path)
}
