// Package native provides read-only, project-confined official Incus SDK access.
package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"slices"
	"strconv"
	"strings"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

type Status struct {
	projectConfig api.ConfigMap
	projectObject *api.Project

	Ready                 bool              `json:"ready"`
	ServiceReady          bool              `json:"service_ready"`
	Version               string            `json:"incus_version,omitempty"`
	Project               string            `json:"project"`
	ProfileReady          bool              `json:"default_profile_ready"`
	StorageReady          bool              `json:"selected_storage_pool_ready"`
	StorageDriver         string            `json:"selected_storage_driver,omitempty"`
	StorageSpaceChecked   bool              `json:"selected_storage_space_checked"`
	StorageAvailableBytes uint64            `json:"selected_storage_available_bytes,omitempty"`
	StorageSeparateMount  bool              `json:"selected_storage_separate_mount"`
	StorageQuotaVerified  bool              `json:"selected_storage_quota_verified"`
	Warnings              []string          `json:"warnings,omitempty"`
	NICConfigured         bool              `json:"default_nic_configured"`
	ImageReady            bool              `json:"default_image_local_ready"`
	ProjectPermissions    map[string]string `json:"project_permissions,omitempty"`
	ExternalForwardPolicy string            `json:"external_forward_policy"`
	APIExtensions         map[string]bool   `json:"required_extensions"`
	OptionalAPIExtensions map[string]bool   `json:"optional_extensions,omitempty"`
	ErrorClass            string            `json:"error_class,omitempty"`
}

type Reader struct {
	Socket               string
	Project              string
	ExternalForwardAllow string // Host-local startup policy, never an MCP argument.
}

// Incus advertises projects_restrictions, not a generic "restricted" extension.
// Inspect the actual Project.Config["restricted"] separately at runtime.
var requiredExtensions = []string{"projects", "projects_restrictions", "container_exec_recording"}

// StoragePoolReady trusts the operator-managed Incus pool lifecycle, not
// BoxWeave guesses about drivers, mounts or quota implementations.
func StoragePoolReady(pool *api.StoragePool) bool {
	return pool != nil && pool.Status == "Created"
}

// CompatibleIncusVersion expresses the certified native API baseline. Newer
// versions must also satisfy the actual API extension checks below.
func CompatibleIncusVersion(version string) bool {
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && (major > 7 || (major == 7 && minor >= 5))
}

func (r Reader) Read(ctx context.Context) Status {
	s, _ := r.readConfined(ctx)
	return s
}

// Return the same request-local client whose native scope and capabilities
// were just verified. No sharing across requests or mutation phases.
func (r Reader) readConfined(ctx context.Context) (Status, incus.InstanceServer) {
	s := Status{Project: r.Project, APIExtensions: map[string]bool{}, ExternalForwardPolicy: r.ExternalForwardPolicyMode()}
	if os.Geteuid() == 0 {
		s.ErrorClass = "REFUSE_ROOT_RUNTIME"
		return s, nil
	}
	current, err := user.Current()
	if err != nil {
		s.ErrorClass = "OS_IDENTITY_UNAVAILABLE"
		return s, nil
	}
	ids, err := current.GroupIds()
	if err != nil {
		s.ErrorClass = "OS_GROUPS_UNAVAILABLE"
		return s, nil
	}
	incusGroup, err := user.LookupGroup("incus")
	if err != nil {
		s.ErrorClass = "INCUS_GROUP_MISSING"
		return s, nil
	}
	if !slices.Contains(ids, incusGroup.Gid) {
		s.ErrorClass = "INCUS_USER_GROUP_REQUIRED"
		return s, nil
	}
	for _, forbidden := range []string{"incus-admin", "sudo", "docker", "lxd"} {
		g, e := user.LookupGroup(forbidden)
		if e == nil && slices.Contains(ids, g.Gid) {
			s.ErrorClass = "UNSAFE_OS_PRIVILEGE"
			return s, nil
		}
	}
	if r.Project == "" || r.Socket == "" {
		s.ErrorClass = "MISSING_NATIVE_CONFIG"
		return s, nil
	}
	c, err := incus.ConnectIncusUnixWithContext(ctx, r.Socket, nil)
	if err != nil {
		s.ErrorClass = "INCUS_CONNECT_FAILED"
		return s, nil
	}
	names, err := c.GetProjectNames()
	if err != nil {
		s.ErrorClass = "INCUS_PROJECT_QUERY_FAILED"
		return s, nil
	}
	if !slices.Contains(names, r.Project) || len(names) != 1 {
		s.ErrorClass = "PROJECT_NOT_EXCLUSIVELY_CONFINED"
		return s, nil
	}
	// UseProject is necessary, but native OS credentials must ALSO enforce confinement.
	scoped := c.UseProject(r.Project)
	project, _, err := scoped.GetProject(r.Project)
	if err != nil {
		s.ErrorClass = "PROJECT_CONFIG_UNAVAILABLE"
		return s, nil
	}
	if project == nil || project.Name != r.Project || project.Config["restricted"] != "true" {
		s.ErrorClass = "PROJECT_NOT_RESTRICTED"
		return s, nil
	}
	s.projectConfig = project.Config
	s.projectObject = project
	s.ProjectPermissions = ProjectPermissions(project.Config)
	if requireProjectProxy(project.Config) != nil {
		s.Warnings = append(s.Warnings, "PROJECT_PROXY_DENIED: native Project proxy permission is not enabled; Forward creation requires separate host review.")
	}
	if s.ExternalForwardPolicy == "disabled" || s.ExternalForwardPolicy == "invalid" {
		s.Warnings = append(s.Warnings, "FORWARD_EXTERNAL_POLICY_DENIED: effective service policy does not allow external binds; loopback is independent of this policy.")
	}
	server, _, err := scoped.GetServer()
	if err != nil {
		s.ErrorClass = "INCUS_SERVER_QUERY_FAILED"
		return s, nil
	}
	s.Version = server.Environment.ServerVersion
	s.OptionalAPIExtensions = map[string]bool{}
	for _, ext := range []string{"instance_get_full", "instances_state_os_info", "snapshot_disk_usage", "storage_volume_state", "storage_volume_state_total", "storage_volume_full", "image_compression_algorithm", "container_backup", "snapshot_expiry_creation"} {
		s.OptionalAPIExtensions[ext] = slices.Contains(server.APIExtensions, ext)
	}
	if !CompatibleIncusVersion(s.Version) {
		s.ErrorClass = "INCUS_VERSION_UNSUPPORTED"
		return s, nil
	}
	for _, ext := range requiredExtensions {
		s.APIExtensions[ext] = slices.Contains(server.APIExtensions, ext)
		if !s.APIExtensions[ext] {
			s.ErrorClass = "REQUIRED_EXTENSION_MISSING"
			return s, nil
		}
	}
	// Service is installable even when no Box has been prepared. All
	// subsequent Project/Profile/NIC readiness gates still protect native writes.
	s.ServiceReady = true
	profile, _, err := scoped.GetProfile("default")
	if err != nil {
		s.ErrorClass = "PROFILE_UNAVAILABLE"
		return s, nil
	}
	if !SafePerUserProfileConfig(profile.Config, current.Uid, incusGroup.Gid) {
		s.ErrorClass = "UNSAFE_DEFAULT_PROFILE_CONFIG"
		return s, nil
	}
	var selectedPool string
	for _, d := range profile.Devices {
		if d["type"] == "disk" && d["path"] == "/" && d["pool"] != "" {
			s.ProfileReady = true
			selectedPool = d["pool"]
		}
		// Do not label a present NIC as safely configured merely because
		// it references a managed network. ACL default ingress and native
		// IPv4/IPv6/MAC filtering are mandatory before the first Box starts.
	}
	if !s.ProfileReady {
		s.ErrorClass = "ROOT_DISK_NOT_CONFIGURED"
		return s, nil
	}
	pool, _, err := scoped.GetStoragePool(selectedPool)
	if err != nil || !StoragePoolReady(pool) {
		s.ErrorClass = "SELECTED_STORAGE_POOL_UNAVAILABLE"
		return s, nil
	}
	// Never infer enforced quotas from driver, mount options, a configured
	// root disk size, or filesystem-wide free space. Only a recent independent
	// HOST-ROOT Btrfs qgroup witness for this exact Project/pool/mount/boot may
	// assert the quota evidence bit. Other drivers remain unverified.
	s.StorageQuotaVerified = recentHostQuotaWitness(r.Project, selectedPool, pool.Driver)
	if s.StorageQuotaVerified {
		s.Warnings = append(s.Warnings,
			"STORAGE_QUOTA_HOST_WITNESS: recent host-root Btrfs qgroup limit witness; expires after 4 hours or host reboot. This is not a continuous guarantee against later quota reconfiguration.")
	} else {
		s.Warnings = append(s.Warnings,
			"STORAGE_QUOTA_UNVERIFIED: no current host-root native qgroup enforcement witness; run the restricted read-only host quota attestation after an actual disposable Box reaches its quota.")
	}
	s.StorageReady = true
	s.StorageDriver = pool.Driver
	// Share the exact admission guard with doctor/host_status so a
	// misconfigured NIC is rejected before any mutation, not only at
	// the later Create/Start call. This is not packet-level acceptance.
	s.NICConfigured = nicProfilePrivate(profile.Devices)
	if !s.NICConfigured {
		s.ErrorClass = "DEFAULT_NIC_NOT_CONFIGURED"
		return s, nil
	}
	// Image availability is a *create-time* concern, never a daemon or
	// service-installation precondition. Incus can pull the recommended
	// default on the first explicitly admitted Box Create.
	source, sourceErr := resolveInstanceImage(scoped, "")
	if sourceErr != nil {
		s.ErrorClass = "DEFAULT_IMAGE_SOURCE_UNAVAILABLE"
		return s, nil
	}
	s.ImageReady = source.Server == ""
	if !s.ImageReady {
		s.Warnings = append(s.Warnings,
			"DEFAULT_IMAGE_ON_DEMAND: Incus will obtain the recommended Ubuntu image on first Box Create unless a local default alias is configured.")
	}
	s.Ready = true
	return s, scoped
}

func (r Reader) Strict(ctx context.Context) error {
	return strictStatus(r.Read(ctx))
}

func strictStatus(v Status) error {
	if !v.Ready {
		if v.ErrorClass == "DEFAULT_NIC_NOT_CONFIGURED" {
			return fmt.Errorf("native preflight: %s: %w", v.ErrorClass, ErrUnsafeNetwork)
		}
		return fmt.Errorf("native preflight: %s", v.ErrorClass)
	}
	if !v.APIExtensions["projects"] {
		return errors.New("native projects extension absent")
	}
	return nil
}
