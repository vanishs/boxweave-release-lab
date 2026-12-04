package install

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

type nativeExistingInventory struct {
	ZeroGuests         bool
	OnlyDefaultProject bool
	HasReadyPool       bool
	ServiceUserExists  bool
	SelectedPool       string
	StorageDriver      string
}

func nativeExistingRead() (nativeExistingInventory, error) {
	var v nativeExistingInventory
	if exec.Command("systemctl", "is-active", "--quiet", "incus.service").Run() != nil {
		return v, errors.New("installed native daemon inactive; refuse silent restart")
	}
	out, err := exec.Command("incus", "list", "--all-projects", "--format", "json").CombinedOutput()
	if err != nil {
		return v, fmt.Errorf("native guest inventory unavailable: %w", err)
	}
	var instances []json.RawMessage
	if err = json.Unmarshal(out, &instances); err != nil {
		return v, err
	}
	v.ZeroGuests = len(instances) == 0
	out, err = exec.Command("incus", "project", "list", "--format", "json").CombinedOutput()
	if err != nil {
		return v, err
	}
	var projects []struct {
		Name string `json:"name"`
	}
	if err = json.Unmarshal(out, &projects); err != nil {
		return v, err
	}
	v.OnlyDefaultProject = len(projects) == 1 && projects[0].Name == "default"
	out, err = exec.Command("incus", "storage", "list", "--format", "json").CombinedOutput()
	if err != nil {
		return v, err
	}
	var pools []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Driver string `json:"driver"`
	}
	if err = json.Unmarshal(out, &pools); err != nil {
		return v, err
	}
	u, err := user.Lookup("boxweave")
	v.ServiceUserExists = err == nil
	if err != nil {
		if _, ok := err.(user.UnknownUserError); !ok {
			return v, err
		}
	}
	// Only a genuinely uninitialized daemon may reach automatic init.
	if len(pools) == 0 {
		return v, nil
	}
	project := "default"
	if v.ServiceUserExists {
		project = "user-" + u.Uid
	}
	v.SelectedPool, err = nativeConfiguredProfile(project)
	if err != nil {
		return v, err
	}
	for _, pool := range pools {
		if pool.Name == v.SelectedPool && strings.EqualFold(pool.Status, "Created") && pool.Driver != "" {
			v.HasReadyPool = true
			v.StorageDriver = pool.Driver
		}
	}
	if !v.HasReadyPool {
		return v, errors.New("selected native root storage pool is not Created; inspect existing profile and pool")
	}
	return v, nil
}

func nativeConfiguredProfile(project string) (string, error) {
	if !safePrereqName.MatchString(project) {
		return "", errors.New("unverified native profile Project")
	}
	out, err := exec.Command("incus", "query", "local:/1.0/profiles/default?project="+project).CombinedOutput()
	if err != nil {
		return "", err
	}
	var profile struct {
		Devices map[string]map[string]string `json:"devices"`
	}
	if err = json.Unmarshal(out, &profile); err != nil {
		return "", err
	}
	return nativeConfiguredRootPool(profile.Devices)
}

func nativeConfiguredRootPool(devices map[string]map[string]string) (string, error) {
	pool := ""
	for _, device := range devices {
		if device["type"] != "disk" || device["path"] != "/" {
			continue
		}
		if pool != "" || device["source"] != "" || !safePrereqName.MatchString(device["pool"]) {
			return "", errors.New("ambiguous or unsafe native default root disk")
		}
		pool = device["pool"]
	}
	if pool == "" {
		return "", errors.New("native default profile root storage pool not configured")
	}
	return pool, nil
}

// Verify an exact, project-confined non-root identity before treating an
// installed daemon as usable by BoxWeave. It cannot see foreign native users.
func confinedProjectListArgs(home string) []string {
	return []string{"-u", "boxweave", "--", "env",
		"-u", "INCUS_CONF", "-u", "INCUS_CONFIG_DIR", "-u", "XDG_CONFIG_HOME",
		"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"incus", "project", "list", "--format", "json"}
}

// exactConfinedProjectJSON checks native identities rather than CLI display
// columns, current-project markers, CSV quoting or line counts.
func exactConfinedProjectJSON(raw []byte, own string) bool {
	var projects []struct {
		Name string `json:"name"`
	}
	return own != "" && json.Unmarshal(raw, &projects) == nil &&
		len(projects) == 1 && projects[0].Name == own
}

func exactRestrictedProjectJSON(raw []byte, own string) bool {
	var project struct {
		Name   string            `json:"name"`
		Config map[string]string `json:"config"`
	}
	return own != "" && json.Unmarshal(raw, &project) == nil &&
		project.Name == own && project.Config["restricted"] == "true"
}

// nativeServiceActorReady verifies the service account's exact confined
// Project using its own environment even when a host root or CI operator
// invokes the preflight with a different HOME/XDG_CONFIG_HOME.
func nativeServiceActorReady() error {
	u, err := user.Lookup("boxweave")
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || uid == 0 {
		return errors.New("nonroot boxweave UID required")
	}
	g, err := user.LookupGroup("incus")
	if err != nil {
		return err
	}
	if u.Gid != g.Gid {
		return errors.New("boxweave must have only primary incus group")
	}
	out, err := exec.Command("runuser", "-u", "boxweave", "--", "id", "-nG").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "incus" {
		return errors.New("boxweave must have exactly the incus group")
	}
	own := "user-" + u.Uid
	// Incus's per-user restricted project selection relies on the user's
	// HOME/XDG settings. runuser alone can inherit an operator/CI runner
	// environment: the same actor then appears to have no confined Project.
	// Use the accepted S2 native environment, not inherited root/runner values.
	if u.HomeDir != "/home/boxweave" {
		return errors.New("unexpected boxweave home directory")
	}
	out, err = exec.Command("runuser", confinedProjectListArgs(u.HomeDir)...).Output()
	if err != nil || !exactConfinedProjectJSON(out, own) {
		return errors.New("boxweave native project not exclusively confined")
	}
	out, err = exec.Command("incus", "query", "local:/1.0/projects/"+own).Output()
	if err != nil || !exactRestrictedProjectJSON(out, own) {
		return errors.New("service-user native project is not restricted")
	}
	return nil
}

func nativeProvisionDigest(version, mode string, v nativeExistingInventory) (string, error) {
	host, err := migrationHostDigest()
	if err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("s1-native-reuse-provision-v2|%s|%s|%s|%t|%t|%t|%t|%s|%s",
		host, version, mode, v.ZeroGuests, v.OnlyDefaultProject, v.HasReadyPool, v.ServiceUserExists, v.SelectedPool, v.StorageDriver)))
	return hex.EncodeToString(h[:]), nil
}

// Creates only the reviewed per-user confined Project; never restarts another
// daemon or grants 'incus-admin' to the runtime actor.
func nativePrepareServiceAccount() error {
	if _, err := user.Lookup("boxweave"); err != nil {
		if _, ok := err.(user.UnknownUserError); !ok {
			return err
		}
		if err = runLocal("useradd", "--create-home", "--gid", "incus",
			"--shell", "/usr/sbin/nologin", "boxweave"); err != nil {
			return err
		}
	}
	// The first restricted request can create the native Project and emit
	// initialization notices. Verify the actual inventory on an independent
	// second read rather than treating those notices as Project data.
	u, err := user.Lookup("boxweave")
	if err != nil {
		return err
	}
	if _, err = exec.Command("runuser", confinedProjectListArgs(u.HomeDir)...).Output(); err != nil {
		return fmt.Errorf("cannot establish restricted native user Project: %w", err)
	}
	return nativeServiceActorReady()
}

func nativeInstalledReview(version string, v nativeExistingInventory) (NativeBootstrapReport, error) {
	p := NativeBootstrapReport{PackageVersion: version}
	if !v.HasReadyPool {
		if !v.ZeroGuests || !v.OnlyDefaultProject || v.ServiceUserExists {
			return p, errors.New("partially initialized/shared native daemon: manual reconciliation required")
		}
		p.Mode = "compatible-uninitialized-review"
		p.AptChanges = []string{"LOCAL-ONLY: incus admin init --auto --storage-backend=dir", "LOCAL-ONLY: create dedicated incus-only runtime user"}
	} else {
		if v.ServiceUserExists {
			if err := nativeServiceActorReady(); err != nil {
				return p, err
			}
			p.Mode = "reuse-existing-daemon"
			return p, nil
		}
		p.Mode = "compatible-user-provision-review"
		p.AptChanges = []string{"LOCAL-ONLY: create dedicated incus-only runtime user; no native daemon restart"}
	}
	digest, err := nativeProvisionDigest(version, p.Mode, v)
	if err != nil {
		return p, err
	}
	p.PlanSHA256 = digest
	return p, nil
}
