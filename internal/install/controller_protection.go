package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Fixed installer artifact. Never modify distribution-wide compatibility
// settings or overwrite an existing local drop-in.
const controllerProtectionPath = "/etc/systemd/system/boxweave.service.d/zzzz-boxweave-protection.conf"
const controllerProtectionBody = "# Managed by BoxWeave: preserve controller service protection.\n[Service]\nNoNewPrivileges=yes\n"

func controllerProtectionArtifact() (bool, error) {
	raw, st, err := diagnosticReadFile(controllerProtectionPath, 0, false, 4096)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || st.Mode().Perm() != 0644 || !bytes.Equal(raw, []byte(controllerProtectionBody)) {
		return false, errors.New("CONTROLLER_PROTECTION_ARTIFACT_UNVERIFIED")
	}
	return true, nil
}

func prospectiveControllerProtection(files []string, overlays [][]byte, effective map[string]string) ([][]byte, map[string]string, error) {
	if len(files) == 0 || len(files) != len(overlays) || effective["NoNewPrivileges"] != "no" {
		return nil, nil, errors.New("CONTROLLER_PROTECTION_REVIEW_NOT_APPLICABLE")
	}
	for _, file := range files {
		if filepath.Base(file) >= filepath.Base(controllerProtectionPath) {
			return nil, nil, errors.New("CONTROLLER_PROTECTION_ORDER_REQUIRES_REVIEW")
		}
	}
	p := make(map[string]string, len(effective))
	for k, v := range effective {
		p[k] = v
	}
	p["NoNewPrivileges"] = "yes"
	return append(append([][]byte(nil), overlays...), []byte(controllerProtectionBody)), p, nil
}

func processNoNewPrivileges(pid int) error {
	if pid < 2 {
		return errors.New("CONTROLLER_PROTECTION_PROCESS_UNVERIFIED")
	}
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
	if err != nil {
		return errors.New("CONTROLLER_PROTECTION_PROCESS_UNVERIFIED")
	}
	return verifyNoNewPrivileges(raw)
}

func verifyNoNewPrivileges(raw []byte) error {
	count := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && k == "NoNewPrivs" {
			if strings.TrimSpace(v) != "1" {
				return errors.New("CONTROLLER_PROCESS_NO_NEW_PRIVILEGES_NOT_ENABLED")
			}
			count++
		}
	}
	if count != 1 {
		return errors.New("CONTROLLER_PROTECTION_PROCESS_UNVERIFIED")
	}
	return nil
}

type ControllerProtectionReview struct {
	State        string `json:"state"`
	Reason       string `json:"reason,omitempty"`
	Repairable   bool   `json:"repairable"`
	Runtime      string `json:"runtime"`
	ReviewSHA256 string `json:"review_sha256,omitempty"`
}

func controllerProtectionRuntime(ctx context.Context, p Plan, m Manifest) string {
	props := []string{"LoadState", "ActiveState", "MainPID", "ControlPID", "Job", "FragmentPath"}
	first := diagnosticSystemd(ctx, serviceName, props...)
	if offlineRepairServiceState(first, p.UnitPath) && reflect.DeepEqual(first, diagnosticSystemd(ctx, serviceName, props...)) {
		return "STOPPED"
	}
	pid, e := strconv.Atoi(first["MainPID"])
	if e != nil || pid < 2 || first["LoadState"] != "loaded" || first["ActiveState"] != "active" || first["FragmentPath"] != p.UnitPath {
		return "UNVERIFIED"
	}
	uid, _, e := ServiceIdentity(p)
	st, se := os.Stat(filepath.Join("/proc", strconv.Itoa(pid)))
	h, he := sha(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if e != nil || se != nil || he != nil || h != m.BinarySHA256 {
		return "UNVERIFIED"
	}
	own, ok := st.Sys().(*syscall.Stat_t)
	if !ok || int(own.Uid) != uid {
		return "UNVERIFIED"
	}
	e = processNoNewPrivileges(pid)
	if !reflect.DeepEqual(first, diagnosticSystemd(ctx, serviceName, props...)) {
		return "UNVERIFIED"
	}
	if e != nil {
		if e.Error() == "CONTROLLER_PROCESS_NO_NEW_PRIVILEGES_NOT_ENABLED" {
			return "DRIFT"
		}
		return "UNVERIFIED"
	}
	return "MATCH"
}

func ReviewControllerProtection(ctx context.Context, p Plan) ControllerProtectionReview {
	out := ControllerProtectionReview{State: "UNVERIFIED", Runtime: "UNVERIFIED"}
	if os.Geteuid() != 0 || !fixedMaintenancePlan(p, filepath.Join(p.StateDir, "ledger.sqlite")) {
		out.Reason = "CONTROLLER_PROTECTION_LOCAL_ROOT_REQUIRED"
		return out
	}
	m, err := Status(p)
	if err != nil || m.ScopedPeerMode != nativePeerFreshMode {
		out.Reason = "CONTROLLER_PROTECTION_INSTALLATION_UNVERIFIED"
		return out
	}
	out.Runtime = controllerProtectionRuntime(ctx, p, m)
	_, err = forwardEffectiveUnit(ctx, serviceName, p.UnitPath)
	if err == nil {
		out.State = "MATCH"
		if out.Runtime == "DRIFT" {
			out.State, out.Reason = "DRIFT", "CONTROLLER_RESTART_REQUIRED"
		} else if out.Runtime == "UNVERIFIED" {
			out.State, out.Reason = "UNVERIFIED", "CONTROLLER_PROTECTION_PROCESS_UNVERIFIED"
		}
		return out
	}
	out.Reason = err.Error()
	if out.Reason != "UNIT_EFFECT_CHANGED:NoNewPrivileges" {
		return out
	}
	out.State = "DRIFT"
	digest, e := forwardEffectiveUnitReview(ctx, serviceName, p.UnitPath, true)
	if e != nil {
		out.Reason = e.Error()
		return out
	}
	out.ReviewSHA256, e = controllerProtectionReviewDigest(p, m, digest)
	if e != nil {
		out.Reason = "CONTROLLER_PROTECTION_REVIEW_UNVERIFIED"
		return out
	}
	out.Repairable = true
	return out
}

func controllerProtectionReviewDigest(p Plan, m Manifest, digest string) (string, error) {
	host, e := migrationHostDigest()
	if e != nil || digest == "" {
		return "", errors.New("CONTROLLER_PROTECTION_REVIEW_UNVERIFIED")
	}
	return nativePrepareStateDigest("controller-protection-v1", host, p.Project, m.BinarySHA256, m.UnitSHA256, digest), nil
}

// Fresh activation or independently approved stopped-controller repair.
// No automatic restart of an existing installation.
func restoreControllerProtection(ctx context.Context, p Plan, approvedReview string) error {
	if _, err := forwardEffectiveUnit(ctx, serviceName, p.UnitPath); err == nil {
		if approvedReview != "" {
			return errors.New("CONTROLLER_PROTECTION_REVIEW_CHANGED")
		}
		return nil
	} else if err.Error() != "UNIT_EFFECT_CHANGED:NoNewPrivileges" {
		return err
	}
	props := []string{"LoadState", "ActiveState", "MainPID", "ControlPID", "Job", "FragmentPath"}
	first := diagnosticSystemd(ctx, serviceName, props...)
	if !offlineRepairServiceState(first, p.UnitPath) {
		return errors.New("CONTROLLER_PROTECTION_REQUIRES_STOPPED_SERVICE")
	}
	proposal, err := forwardEffectiveUnitReview(ctx, serviceName, p.UnitPath, true)
	if err != nil {
		return err
	}
	if approvedReview != "" {
		m, e := Status(p)
		if e != nil {
			return e
		}
		digest, e := controllerProtectionReviewDigest(p, m, proposal)
		if e != nil || digest != approvedReview {
			return errors.New("CONTROLLER_PROTECTION_REVIEW_CHANGED")
		}
	}
	if !reflect.DeepEqual(first, diagnosticSystemd(ctx, serviceName, props...)) {
		return errors.New("CONTROLLER_PROTECTION_SERVICE_CHANGED")
	}
	if err := scopedWriteExclusive(controllerProtectionPath, controllerProtectionBody); err != nil {
		return err
	}
	if err := runLocal("systemctl", "daemon-reload"); err != nil {
		return err
	}
	actual, err := forwardEffectiveUnit(ctx, serviceName, p.UnitPath)
	if err != nil {
		return fmt.Errorf("CONTROLLER_PROTECTION_POSTCHECK: %w", err)
	}
	if actual != proposal {
		return errors.New("CONTROLLER_PROTECTION_POSTCHECK_CHANGED")
	}
	return nil
}

func ApplyControllerProtection(p Plan, review string, approved bool) (ControllerProtectionReview, error) {
	var zero ControllerProtectionReview
	if err := localApproval(p, approved); err != nil {
		return zero, err
	}
	if !validRetirementReviewSHA(review) || !fixedMaintenancePlan(p, filepath.Join(p.StateDir, "ledger.sqlite")) {
		return zero, errors.New("CONTROLLER_PROTECTION_EXACT_REVIEW_REQUIRED")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ctx, release, err := EnterLocalReviewedRecovery(ctx, p)
	if err != nil {
		return zero, err
	}
	defer release()
	if !offlineLocalReview(ctx) {
		return zero, errors.New("CONTROLLER_PROTECTION_REQUIRES_STOPPED_SERVICE")
	}
	current := ReviewControllerProtection(ctx, p)
	if !current.Repairable || current.ReviewSHA256 != review || current.Runtime != "STOPPED" {
		return current, errors.New("CONTROLLER_PROTECTION_REVIEW_CHANGED")
	}
	if err = restoreControllerProtection(ctx, p, review); err != nil {
		return current, err
	}
	current = ReviewControllerProtection(ctx, p)
	if current.State != "MATCH" || current.Runtime != "STOPPED" {
		return current, errors.New("CONTROLLER_PROTECTION_POSTCHECK_UNVERIFIED")
	}
	return current, nil
}
