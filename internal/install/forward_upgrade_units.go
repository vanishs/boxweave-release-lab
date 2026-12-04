package install

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
)

// A drop-in is not itself an incompatibility. Prove understood assignments
// preserve the reviewed unit's execution settings. Unknown syntax/directives
// require review; never modify the unit or container policy here.
var forwardUnitScalarDefaults = map[string]string{
	"ProcSubset": "all", "ProtectProc": "default",
	"ProtectControlGroups": "no", "ProtectKernelTunables": "no",
	"NoNewPrivileges": "no", "PrivateNetwork": "no",
}

type forwardUnitAssignment struct {
	section, key, value string
}

func forwardUnitAssignments(raw []byte) ([]forwardUnitAssignment, error) {
	var out []forwardUnitAssignment
	section := ""
	for _, line := range strings.Split(string(raw), "\n") {
		// Do not interpret escapes, continuations or unsupported syntax.
		if strings.ContainsAny(line, "\\\x00") {
			return nil, errors.New("UNIT_SYNTAX_REVIEW_REQUIRED")
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || section == "" || strings.TrimSpace(k) == "" {
			return nil, errors.New("UNIT_SYNTAX_REVIEW_REQUIRED")
		}
		out = append(out, forwardUnitAssignment{section, strings.TrimSpace(k), strings.TrimSpace(v)})
	}
	return out, nil
}

func forwardUnitScalar(key, value string) string {
	switch key {
	case "ProtectControlGroups", "ProtectKernelTunables", "NoNewPrivileges", "PrivateNetwork":
		switch value {
		case "true", "yes", "on", "1":
			return "yes"
		case "false", "no", "off", "0":
			return "no"
		}
	}
	return value
}

func forwardOverlayEffect(fragment []byte, overlays [][]byte, effective map[string]string) (bool, error) {
	base, err := forwardUnitAssignments(fragment)
	if err != nil {
		return false, err
	}
	expected := map[string]string{}
	for k, v := range forwardUnitScalarDefaults {
		expected[k] = v
	}
	baseCredentials := false
	for _, a := range base {
		if a.section != "Service" {
			continue
		}
		if _, ok := expected[a.key]; ok {
			expected[a.key] = forwardUnitScalar(a.key, a.value)
		}
		if a.key == "LoadCredential" {
			baseCredentials = a.value != "" || baseCredentials
		}
	}
	changed := map[string]string{}
	credentialReset := false
	for _, raw := range overlays {
		assignments, err := forwardUnitAssignments(raw)
		if err != nil {
			return false, err
		}
		for _, a := range assignments {
			if a.section == "Unit" && (a.key == "Description" || a.key == "Documentation") {
				continue // metadata only
			}
			if a.section == "Service" {
				if _, ok := expected[a.key]; ok {
					changed[a.key] = forwardUnitScalar(a.key, a.value)
					continue
				}
				// An empty list reset is harmless only when the reviewed
				// fragment never loads credentials and no overlay adds any.
				if a.key == "LoadCredential" && a.value == "" && !baseCredentials {
					credentialReset = true
					continue
				}
			}
			return false, errors.New("UNIT_DIRECTIVE_REVIEW_REQUIRED")
		}
	}
	// Fixed order yields stable, non-sensitive diagnostics.
	for _, key := range []string{"NoNewPrivileges", "PrivateNetwork", "ProtectControlGroups", "ProtectKernelTunables", "ProtectProc", "ProcSubset"} {
		v, ok := changed[key]
		if !ok {
			continue
		}
		if v != expected[key] || effective[key] != expected[key] {
			return false, fmt.Errorf("UNIT_EFFECT_CHANGED:%s", key)
		}
	}
	return credentialReset, nil
}

// systemctl show renders this list as [unprintable]. Verify an actual empty
// D-Bus list, without exposing any credential names or values in diagnostics.
func forwardUnitCredentialsEmpty(ctx context.Context, name string) bool {
	var unit strings.Builder
	for _, c := range []byte(name) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			unit.WriteByte(c)
		} else {
			fmt.Fprintf(&unit, "_%02x", c)
		}
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/busctl", "--no-pager", "get-property", "org.freedesktop.systemd1", "/org/freedesktop/systemd1/unit/"+unit.String(), "org.freedesktop.systemd1.Service", "LoadCredential")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "a(ss) 0"
}

// Bind every reviewed overlay byte and ordered path to the original plan.
// Apply and resume independently re-observe the same state.
func forwardEffectiveUnit(ctx context.Context, name, path string) (string, error) {
	return forwardEffectiveUnitReview(ctx, name, path, false)
}

// A prospective review is read-only and adds only the required protection.
// The actual effective configuration must still be checked after writing.
func forwardEffectiveUnitReview(ctx context.Context, name, path string, restoreController bool) (string, error) {
	props := []string{"LoadState", "FragmentPath", "DropInPaths", "NeedDaemonReload", "NoNewPrivileges", "PrivateNetwork", "ProtectControlGroups", "ProtectKernelTunables", "ProtectProc", "ProcSubset"}
	p := diagnosticSystemd(ctx, name, props...)
	paths, ok := p["DropInPaths"]
	if !ok || p["LoadState"] != "loaded" || p["FragmentPath"] != path || p["NeedDaemonReload"] != "no" {
		return "", errors.New("UNIT_OBSERVATION_UNVERIFIED")
	}
	if name == serviceName {
		present, err := controllerProtectionArtifact()
		if err != nil {
			return "", err
		}
		if present != diagnosticContains(paths, controllerProtectionPath) {
			return "", errors.New("CONTROLLER_PROTECTION_LOAD_UNVERIFIED")
		}
		if restoreController && (present || p["NoNewPrivileges"] != "no" || paths == "") {
			return "", errors.New("CONTROLLER_PROTECTION_REVIEW_NOT_APPLICABLE")
		}
	}
	if paths == "" {
		if name == serviceName && p["NoNewPrivileges"] != "yes" {
			return "", errors.New("UNIT_EFFECT_CHANGED:NoNewPrivileges")
		}
		return "", nil
	}
	fragment, _, err := diagnosticReadFile(path, 0, false, 65536)
	if err != nil {
		return "", errors.New("UNIT_FRAGMENT_UNVERIFIED")
	}
	files := strings.Fields(paths)
	if len(files) == 0 || len(files) > 32 || strings.Join(files, " ") != paths {
		return "", errors.New("UNIT_OVERLAY_PATHS_UNVERIFIED")
	}
	var overlays [][]byte
	var identities []string
	for _, file := range files {
		if !filepath.IsAbs(file) || filepath.Clean(file) != file || strings.ContainsAny(file, "\\\x00") {
			return "", errors.New("UNIT_OVERLAY_PATHS_UNVERIFIED")
		}
		raw, _, err := diagnosticReadFile(file, 0, false, 65536)
		if err != nil {
			return "", errors.New("UNIT_OVERLAY_UNVERIFIED")
		}
		overlays = append(overlays, raw)
		identities = append(identities, file, diagnosticHash(raw))
	}
	effective := p
	if restoreController {
		if name != serviceName {
			return "", errors.New("CONTROLLER_PROTECTION_REVIEW_NOT_APPLICABLE")
		}
		overlays, effective, err = prospectiveControllerProtection(files, overlays, p)
		if err != nil {
			return "", err
		}
		identities = append(identities, controllerProtectionPath, diagnosticHash([]byte(controllerProtectionBody)))
	}
	reset, err := forwardOverlayEffect(fragment, overlays, effective)
	if err != nil {
		return "", err
	}
	if name == serviceName && effective["NoNewPrivileges"] != "yes" {
		return "", errors.New("UNIT_EFFECT_CHANGED:NoNewPrivileges")
	}
	if reset && !forwardUnitCredentialsEmpty(ctx, name) {
		return "", errors.New("UNIT_CREDENTIALS_UNVERIFIED")
	}
	if !reflect.DeepEqual(p, diagnosticSystemd(ctx, name, props...)) {
		return "", errors.New("UNIT_OBSERVATION_CHANGED")
	}
	return nativePrepareStateDigest("boxweave-forward-unit-overlay-v1", name, path, diagnosticHash(fragment), identities), nil
}

func forwardEffectiveUnits(ctx context.Context, p Plan) (string, []string) {
	var digests, blockers []string
	for _, u := range []struct{ name, path string }{{serviceName, p.UnitPath}, {scopedGuardUnitName, scopedGuardUnitPath}, {scopedLifecycleUnitName, scopedLifecycleUnitPath}} {
		digest, err := forwardEffectiveUnit(ctx, u.name, u.path)
		if err != nil {
			blockers = append(blockers, "UPGRADE_EFFECTIVE_UNIT_REQUIRES_REVIEW:"+u.name+":"+err.Error())
		} else if digest != "" {
			digests = append(digests, digest)
		}
	}
	if len(digests) == 0 {
		return "", blockers
	}
	return nativePrepareStateDigest("boxweave-forward-unit-overlays-v1", digests), blockers
}
