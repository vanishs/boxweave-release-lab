package native

import (
	"context"
	"errors"
	"fmt"
	"github.com/vanishs/boxweave/internal/peerscope"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/lxc/incus/v7/shared/units"
)

var (
	ErrNotOwned                  = errors.New("native instance UUID/project identity differs from owned ledger")
	ErrUnsafeNetwork             = errors.New("native private NIC ACL and IPv4/IPv6 anti-spoof not verified")
	ErrNativeUnsupported         = errors.New("required safe native capability or approved image unavailable")
	ErrNativeDependents          = errors.New("instance has native dependent or foreign proxy devices")
	ErrUnverified                = errors.New("native operation or postcondition not independently verified")
	ErrRecordedOutputUnavailable = errors.New("verified original native recorded output file is unavailable")
)

var safeName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

// The original BoxWeave admission ID is persisted with the native Create.
// It is an identity witness for crash recovery, never a public adoption token.
const createOperationKey = "user.boxweave.create_operation"

// InstanceAction never accepts raw Incus config, profiles or host paths.
// The credential and actual restricted project are fixed by Reader, not caller.
type InstanceAction struct {
	Description *string
	OperationID string
	Name        string
	UUID        string
	Start       bool
	CPU         int
	MemoryMiB   int64
	DiskGiB     int64
	Image       string
	OwnedImage  *OwnedImageIdentity // Internal, from the durable owned-image ledger only.
	Nesting     bool
	Internet    bool
	Options     InstanceOptions
}

type InstanceChanges struct {
	Description *string `json:",omitempty"`
	CPU         *int
	MemoryMiB   *int64
	DiskGiB     *int64
	Nesting     *bool
	Internet    *bool
	Options     InstanceOptions
}

// InstanceChangesMatch is the shared typed Update postcondition. Recovery
// may use it only with the original durable intent and exact native receipt.
func InstanceChangesMatch(c InstanceChanges, actual BoxState) bool {
	if c.Description == nil && c.CPU == nil && c.MemoryMiB == nil && c.DiskGiB == nil && c.Nesting == nil && c.Internet == nil && c.Options.IsZero() {
		return false
	}
	return !(c.Description != nil && actual.Description != *c.Description || c.CPU != nil && actual.CPU != fmt.Sprint(*c.CPU) ||
		c.MemoryMiB != nil && actual.Memory != fmt.Sprintf("%dMiB", *c.MemoryMiB) ||
		c.DiskGiB != nil && actual.RootDiskSize != fmt.Sprintf("%dGiB", *c.DiskGiB) ||
		c.Nesting != nil && actual.Nesting != *c.Nesting ||
		c.Internet != nil && actual.Internet != *c.Internet) && c.Options.Matches(actual.NativeOptions)
}

type BoxState struct {
	Type             string            `json:"type,omitempty"`
	Ephemeral        *bool             `json:"ephemeral,omitempty"`
	Stateful         *bool             `json:"stateful,omitempty"`
	Description      string            `json:"description"`
	Architecture     string            `json:"architecture,omitempty"`
	NativeStatusCode int               `json:"native_status_code,omitempty"`
	CreatedAt        *time.Time        `json:"created_at,omitempty"`
	LastUsedAt       *time.Time        `json:"last_used_at,omitempty"`
	Name             string            `json:"name"`
	UUID             string            `json:"box_id"`
	Project          string            `json:"project"`
	NativeState      string            `json:"native_state"`
	GuestReady       *bool             `json:"guest_ready"`
	CPU              string            `json:"cpu"`
	Memory           string            `json:"memory"`
	RootDiskSize     string            `json:"root_disk_size"`
	Nesting          bool              `json:"nesting"`
	Internet         bool              `json:"internet"`
	NativeOptions    map[string]string `json:"native_options,omitempty"`
}

type ExecSpec struct {
	Argv        []string
	Cwd         string
	UID         uint32
	GID         uint32
	Environment map[string]string
	TimeoutMS   int
}

type ExecEvidence struct {
	Exit       *int
	StdoutPath string
	StderrPath string
}

func (r Reader) confined(ctx context.Context) (incus.InstanceServer, error) {
	status, scoped := r.readConfined(ctx)
	if err := strictStatus(status); err != nil {
		return nil, err
	}
	return scoped, nil
}

// confinedExactBox is a per-operation Incus SDK handle coupled to an exact
// native identity observation. Never cache across operations or treat
// UseProject as a privilege boundary: confined() performs the same fresh Strict preflight.
// Callers that mutate must still re-read/check immediately before dispatch.
func (r Reader) confinedExactBox(ctx context.Context, name, uuid string) (incus.InstanceServer, *api.Instance, string, error) {
	if !safeName.MatchString(name) || uuid == "" {
		return nil, nil, "", ErrNotOwned
	}
	c, err := r.confined(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	inst, etag, err := c.GetInstance(name)
	if err != nil {
		return nil, nil, "", err
	}
	if inst.Config["volatile.uuid"] != uuid || (inst.Project != "" && inst.Project != r.Project) {
		return nil, nil, "", ErrNotOwned
	}
	return c, inst, etag, nil
}

func validSize(cpu int, memory, disk int64) bool {
	return cpu >= 1 && cpu <= 64 && memory >= 128 && memory <= 262144 && disk >= 2 && disk <= 2048
}

func nicPrivate(devices api.DevicesMap) bool {
	count := 0
	for _, d := range devices {
		if d["type"] != "nic" {
			continue
		}
		count++
		if d["network"] == "" || strings.TrimSpace(d["security.acls"]) == "" ||
			strings.Contains(d["security.acls"], ",") ||
			d["security.acls.default.ingress.action"] != "reject" ||
			d["security.ipv4_filtering"] != "true" ||
			d["security.ipv6_filtering"] != "true" ||
			d["security.mac_filtering"] != "true" {
			return false
		}
	}
	return count == 1
}

// nicProfilePrivate is the *default-Profile* admission gate. An explicitly
// open egress baseline would make every direct Incus CLI-created instance
// network-enabled before BoxWeave checks its own per-Box internet policy.
// An absent egress setting is Incus 7.6's documented implicit reject.
// Instance-owned NICs use nicPrivate instead, and may explicitly allow
// egress only after a reviewed box_create(internet=true) or box_update.
func nicProfilePrivate(devices api.DevicesMap) bool {
	if !nicPrivate(devices) {
		return false
	}
	for _, d := range devices {
		if d["type"] != "nic" {
			continue
		}
		egress := d["security.acls.default.egress.action"]
		return egress == "" || egress == "reject"
	}
	return false
}

// CheckBootstrap is intentionally stricter than native existence: a running
// unisolated bridge NIC is unacceptable even in an exclusive Incus Project.
// ownedPrivateNICEgress shadows exactly one verified private NIC without
// editing the shared Incus network, Profile or ACL. Incus 7.6's bridge NIC
// default egress is reject when an ACL is attached; an explicitly requested
// per-Box "internet" capability is represented by a local allow action.
// The inbound default reject and MAC/IPv4/IPv6 anti-spoof are preserved.
func ownedPrivateNICEgress(local, effective api.DevicesMap, enabled bool) (api.DevicesMap, error) {
	if !nicPrivate(effective) {
		return nil, ErrUnsafeNetwork
	}
	out := api.DevicesMap{}
	for k, d := range local {
		copyDevice := map[string]string{}
		for dk, dv := range d {
			copyDevice[dk] = dv
		}
		out[k] = copyDevice
	}
	for name, d := range effective {
		if d["type"] != "nic" {
			continue
		}
		// Prefer fully verified effective configuration rather than a
		// partial or stale shadow that could discard ACL/anti-spoof keys.
		copyNIC := map[string]string{}
		for dk, dv := range d {
			copyNIC[dk] = dv
		}
		if enabled {
			copyNIC["security.acls.default.egress.action"] = "allow"
		} else {
			copyNIC["security.acls.default.egress.action"] = "reject"
		}
		out[name] = copyNIC
		if !nicPrivate(out) {
			return nil, ErrUnsafeNetwork
		}
		return out, nil
	}
	return nil, ErrUnsafeNetwork
}

func (r Reader) CheckBootstrap(ctx context.Context) error {
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	p, _, err := c.GetProfile("default")
	if err != nil {
		return err
	}
	if !nicProfilePrivate(p.Devices) {
		return ErrUnsafeNetwork
	}
	return nil
}

// observeBoxEffectiveDevices reads ALL effective devices. Incus api.DevicesMap
// is a Go map: finding the root disk cannot terminate traversal because eth0
// may be visited later. The earlier break made internet=true randomly read
// false and even caused correctly created native Boxes to become UNKNOWN.
func observeBoxEffectiveDevices(out *BoxState, devices api.DevicesMap) {
	for _, d := range devices {
		if d["type"] == "nic" {
			out.Internet = d["security.acls.default.egress.action"] == "allow"
		}
		if d["type"] == "disk" && d["path"] == "/" {
			out.RootDiskSize = d["size"]
		}
	}
}

// nativeGuestReadiness returns false only when the instance is proven
// stopped, true only for an actual Incus guest-declared Ready state, and
// otherwise nil (unknown). It never dispatches a guest/native write from
// box_get/box_list. Native Incus updates its volatile ready flag on startup
// and shutdown; S2 native tests verify the false->true->false transition.
func nativeGuestReadiness(status string, config api.ConfigMap) *bool {
	if status == "Stopped" {
		value := false
		return &value
	}
	if status != "Running" && status != "Ready" {
		return nil
	}
	if status == "Ready" || config["volatile.last_state.ready"] == "true" {
		value := true
		return &value
	}
	return nil
}

func (r Reader) GetExactBox(ctx context.Context, name, uuid string) (BoxState, string, error) {
	_, inst, etag, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return BoxState{Project: r.Project, Name: name}, "", err
	}
	return observedBoxState(r.Project, name, uuid, inst), etag, nil
}

func observedBoxState(project, name, uuid string, inst *api.Instance) BoxState {
	out := BoxState{Project: project, Name: name, UUID: uuid, Description: inst.Description, Architecture: inst.Architecture, NativeStatusCode: int(inst.StatusCode), Type: string(inst.Type), Ephemeral: &inst.Ephemeral, Stateful: &inst.Stateful}
	out.CreatedAt = optionalNativeTime(inst.CreatedAt)
	out.LastUsedAt = optionalNativeTime(inst.LastUsedAt)
	// Incus's instance_ready_state extension is a *guest-originated*
	// readiness signal (PATCH via /dev/incus), not a Controller guess from
	// Running. The volatile.last_state.ready flag is maintained and cleared
	// by Incus over the instance lifecycle; never accept user.* labels or
	// a successful unrelated /bin/true as equivalent evidence.
	out.GuestReady = nativeGuestReadiness(inst.Status, inst.Config)
	// Incus may report the dedicated Ready status; clients and the Worker
	// continue to use the existing Running/Stopped power-state contract.
	out.NativeState = inst.Status
	if inst.Status == "Ready" {
		out.NativeState = "Running"
	}
	out.CPU = inst.ExpandedConfig["limits.cpu"]
	out.Memory = inst.ExpandedConfig["limits.memory"]
	out.Nesting = inst.ExpandedConfig["security.nesting"] == "true"
	out.NativeOptions = observedNativeOptions(inst.ExpandedConfig)
	observeBoxEffectiveDevices(&out, inst.ExpandedDevices)
	return out
}

func (r Reader) CheckExactPrivateNIC(ctx context.Context, name, uuid string) error {
	_, inst, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return err
	}
	if !nicPrivate(inst.ExpandedDevices) {
		return ErrUnsafeNetwork
	}
	return nil
}

// Image selection follows Incus local aliases or its official simplestreams
// catalog; the user never supplies a remote URL or arbitrary native config.
func (r Reader) Create(ctx context.Context, a InstanceAction) (string, error) {
	return r.create(ctx, a, nil, nil, false)
}
func (r Reader) CreateWithPeerBinding(ctx context.Context, a InstanceAction, reserve ReserveCreatePeerBinding, read ReadCreatePeerHolds) (string, error) {
	if reserve == nil || read == nil {
		return "", ErrNativeUnsupported
	}
	return r.create(ctx, a, reserve, read, false)
}

// CreateScopedQuarantined dispatches only an inert first phase. No start,
// internet or autostart until the Root ACL attachment has been verified.
// The original caller intent remains in SQLite, not modified by this copy.
func (r Reader) CreateScopedQuarantined(ctx context.Context, a InstanceAction, reserve ReserveCreatePeerBinding, read ReadCreatePeerHolds) (string, error) {
	if reserve == nil || read == nil || a.OperationID == "" {
		return "", ErrNativeUnsupported
	}
	a.Start = false
	a.Internet = false
	disabled := false
	a.Options.BootAutostart = &disabled
	return r.create(ctx, a, reserve, read, true)
}
func (r Reader) create(ctx context.Context, a InstanceAction, reserve ReserveCreatePeerBinding, read ReadCreatePeerHolds, scoped bool) (string, error) {
	if !safeName.MatchString(a.Name) || !validSize(a.CPU, a.MemoryMiB, a.DiskGiB) || !ValidImageChoice(a.Image) {
		return "", ErrNativeUnsupported
	}
	status, c := r.readConfined(ctx)
	if err := strictStatus(status); err != nil {
		return "", err
	}
	if a.Start && !c.HasExtension("instance_create_start") {
		return "", ErrNativeUnsupported
	}
	projectConfig := status.projectConfig
	var err error
	if a.Nesting && projectConfig["restricted.containers.nesting"] != "allow" {
		return "", ErrProjectNestingDenied
	}
	if err := a.Options.CheckInheritedAppArmor(); err != nil {
		return "", err
	}
	// An empty image means: reuse an operator-managed local default if
	// present; otherwise use the official Incus image catalog at Create time.
	var source api.InstanceSource
	if a.OwnedImage != nil {
		if a.Image != "" {
			return "", ErrNativeUnsupported
		}
		image, e := resolveOwnedImage(c, r.Project, *a.OwnedImage)
		if e != nil {
			return "", e
		}
		source = api.InstanceSource{Type: "image", Fingerprint: image.Fingerprint}
	} else {
		source, err = resolveInstanceImage(c, a.Image)
		if err != nil {
			return "", err
		}
	}
	if _, _, err := c.GetInstance(a.Name); err == nil {
		return "", ErrNotOwned
	} else if !api.StatusErrorCheck(err, http.StatusNotFound) {
		return "", err
	}
	config := api.ConfigMap{
		"limits.cpu":    strconv.Itoa(a.CPU),
		"limits.memory": fmt.Sprintf("%dMiB", a.MemoryMiB),
	}
	if a.OperationID != "" {
		if len(a.OperationID) != 32 || strings.Trim(a.OperationID, "0123456789abcdef") != "" {
			return "", ErrNativeUnsupported
		}
		config[createOperationKey] = a.OperationID
	}
	if a.Nesting {
		config["security.nesting"] = "true"
	}
	if err := a.Options.checkTuningVersion(status.Version, projectConfig); err != nil {
		return "", err
	}
	if err := a.Options.Apply(config, projectConfig); err != nil {
		return "", err
	}
	root := map[string]string{}
	p, _, err := c.GetProfile("default")
	if err != nil {
		return "", err
	}
	rootKey := ""
	for name, d := range p.Devices {
		if d["type"] == "disk" && d["path"] == "/" && d["pool"] != "" {
			rootKey = name
			for k, v := range d {
				root[k] = v
			}
			root["size"] = fmt.Sprintf("%dGiB", a.DiskGiB)
			break
		}
	}
	if rootKey == "" {
		return "", ErrNativeUnsupported
	}
	devices, err := ownedPrivateNICEgress(api.DevicesMap{rootKey: root}, p.Devices, a.Internet)
	if err != nil {
		return "", err
	}
	if (devices["eth0"]["security.acls"] == peerscope.QuarantineACL) != scoped {
		return "", ErrUnsafeNetwork
	}
	if scoped && (a.Start || a.Internet || config["boot.autostart"] != "false" || devices["eth0"]["security.acls.default.egress.action"] != "reject") {
		return "", ErrUnsafeNetwork
	}
	if reserve != nil {
		b, e := selectCreatePeerBinding(ctx, c, r.Project, status.projectObject, devices, a.OperationID, reserve, read)
		if e != nil {
			return "", e
		}
		devices["eth0"]["hwaddr"] = b.MAC
		devices["eth0"]["ipv4.address"] = b.IPv4
		devices["eth0"]["ipv6.address"] = b.IPv6
	}
	description := ""
	if a.Description != nil {
		description = *a.Description
	}
	// No magic host mount, arbitrary device or profile edit.
	op, err := c.CreateInstance(api.InstancesPost{
		Name: a.Name, Type: api.InstanceTypeContainer, Start: a.Start,
		Source: source,
		InstancePut: api.InstancePut{Description: description, Profiles: []string{"default"}, Config: config,
			Devices: devices},
	})
	if err != nil {
		return "", err
	}
	id := op.Get().ID
	if id == "" {
		return "", ErrUnverified
	}
	return id, nil
}

func (r Reader) NativeOperation(ctx context.Context, id string) (*api.Operation, error) {
	if id == "" {
		return nil, ErrUnverified
	}
	c, err := r.confined(ctx)
	if err != nil {
		return nil, err
	}
	op, _, err := c.GetOperation(id)
	return op, err
}

// OriginalOperationInactive verifies a vanished native Operation ID is no
// longer visible as an active, project-confined effect. It never infers that
// the original native Operation succeeded; callers must also verify the
// exact original marker/UUID, every native config postcondition and guest
// state. This observation is read-only and deliberately double-checked.
func (r Reader) OriginalOperationInactive(ctx context.Context, id string) error {
	if id == "" || len(id) > 128 {
		return ErrUnverified
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		c, err := r.confined(ctx)
		if err != nil {
			return err
		}
		ops, err := c.GetOperations()
		if err != nil {
			return err
		}
		if nativeOriginalStillActive(id, ops) {
			return ErrUnverified
		}
		if attempt == 0 {
			timer := time.NewTimer(350 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil
}

func nativeOriginalStillActive(id string, ops []api.Operation) bool {
	for _, op := range ops {
		if op.ID == id && !op.StatusCode.IsFinal() {
			return true
		}
	}
	return false
}

// ObserveUntilFinal only polls native GET, never WaitContext (which can send
// Cancel on a timed-out context in the pinned Incus SDK).
func (r Reader) ObserveUntilFinal(ctx context.Context, id string) (*api.Operation, error) {
	for {
		op, err := r.NativeOperation(ctx, id)
		if err != nil {
			return nil, err
		}
		if op.StatusCode.IsFinal() {
			return op, nil
		}
		timer := time.NewTimer(400 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (r Reader) SetPower(ctx context.Context, name, uuid, action string) (string, error) {
	return r.SetPowerWithTimeout(ctx, name, uuid, action, 30)
}

func (r Reader) SetPowerWithTimeout(ctx context.Context, name, uuid, action string, timeout int) (string, error) {
	if timeout < 1 || timeout > 600 || action != "start" && action != "stop" && action != "restart" {
		return "", ErrNativeUnsupported
	}
	c, inst, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return "", err
	}
	isRunning := inst.Status == "Running" || inst.Status == "Ready"
	if (action == "start" && isRunning) || (action != "start" && !isRunning) {
		return "", ErrNativeUnsupported
	}
	// Preserve a second exact-identity/native-state check close to dispatch,
	// now against the SAME operation-local confined SDK connection.
	fresh, _, err := c.GetInstance(name)
	if err != nil {
		return "", err
	}
	if fresh.Config["volatile.uuid"] != uuid || (fresh.Project != "" && fresh.Project != r.Project) {
		return "", ErrNotOwned
	}
	runningNow := fresh.Status == "Running" || fresh.Status == "Ready"
	if (action == "start" && runningNow) || (action != "start" && !runningNow) {
		return "", ErrNativeUnsupported
	}
	if action != "stop" && !nicPrivate(fresh.ExpandedDevices) {
		return "", ErrUnsafeNetwork
	}
	op, err := c.UpdateInstanceState(name, api.InstanceStatePut{Action: action, Timeout: timeout}, "")
	if err != nil {
		return "", err
	}
	id := op.Get().ID
	if id == "" {
		return "", ErrUnverified
	}
	return id, nil
}

// VerifiedRestartOperation requires the original native restart task and its
// exact instance resource; a Running poststate alone cannot prove a restart.
func VerifiedRestartOperation(op *api.Operation, id, project, name string) bool {
	if !safeName.MatchString(name) {
		return false
	}
	return verifiedNativeTask(op, id, project, "Restarting instance", "instances", "/1.0/instances/"+name)
}

func verifiedNativeTask(op *api.Operation, id, project, description, resource, path string) bool {
	if id == "" || project == "" || op == nil || op.ID != id ||
		op.StatusCode != api.Success || op.Class != api.OperationClassTask || op.Description != description {
		return false
	}
	refs := op.Resources[resource]
	if len(refs) != 1 {
		return false
	}
	u, err := url.Parse(refs[0])
	if err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" || u.Path != path {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	return err == nil && (len(q) == 0 || len(q) == 1 && len(q["project"]) == 1 && q.Get("project") == project)
}

func (r Reader) UpdateBox(ctx context.Context, name, uuid string, changes InstanceChanges) (string, error) {
	if !safeName.MatchString(name) || uuid == "" {
		return "", ErrNotOwned
	}
	status, c := r.readConfined(ctx)
	if err := strictStatus(status); err != nil {
		return "", err
	}
	first, etag, err := c.GetInstance(name)
	if err != nil {
		return "", err
	}
	if first == nil || first.Name != name || first.Config["volatile.uuid"] != uuid || first.Project != "" && first.Project != r.Project {
		return "", ErrNotOwned
	}
	// The second GetInstance protects the original ETag and incarnation
	// immediately before modifying the same SDK-scoped native resource.
	inst, etag2, err := c.GetInstance(name)
	if err != nil {
		return "", err
	}
	if inst == nil || inst.Name != name || etag2 != etag || inst.Config["volatile.uuid"] != uuid || inst.Project != "" && inst.Project != r.Project {
		return "", ErrNotOwned
	}
	w := inst.InstancePut
	if changes.Description != nil {
		w.Description = *changes.Description
	}
	config := api.ConfigMap{}
	for k, v := range w.Config {
		config[k] = v
	}
	w.Config = config
	if changes.CPU != nil {
		if *changes.CPU < 1 || *changes.CPU > 64 {
			return "", ErrNativeUnsupported
		}
		config["limits.cpu"] = strconv.Itoa(*changes.CPU)
	}
	if changes.MemoryMiB != nil {
		if *changes.MemoryMiB < 128 || *changes.MemoryMiB > 262144 {
			return "", ErrNativeUnsupported
		}
		config["limits.memory"] = fmt.Sprintf("%dMiB", *changes.MemoryMiB)
	}
	if changes.Nesting != nil {
		if *changes.Nesting {
			if status.projectConfig["restricted.containers.nesting"] != "allow" {
				return "", ErrProjectNestingDenied
			}
		}
		config["security.nesting"] = strconv.FormatBool(*changes.Nesting)
	}
	if !changes.Options.IsZero() {
		if changes.Options.RequiresStop() && inst.Status != "Stopped" {
			return "", ErrNativeUnsupported
		}
		if e := changes.Options.CheckInheritedAppArmor(); e != nil {
			return "", e
		}
		if e := changes.Options.checkTuningVersion(status.Version, status.projectConfig); e != nil {
			return "", e
		}
		if e := changes.Options.Apply(config, status.projectConfig); e != nil {
			return "", e
		}
	}
	if changes.Internet != nil {
		// Modify only this owned instance NIC. The shared ACL/rules and
		// immutable native identity are unchanged; ETag protects the merge.
		updated, err := ownedPrivateNICEgress(w.Devices, inst.ExpandedDevices, *changes.Internet)
		if err != nil {
			return "", err
		}
		w.Devices = updated
	}
	if changes.DiskGiB != nil {
		if *changes.DiskGiB < 2 || *changes.DiskGiB > 2048 {
			return "", ErrNativeUnsupported
		}
		old := int64(-1)
		var key string
		for k, d := range inst.ExpandedDevices {
			if d["type"] == "disk" && d["path"] == "/" {
				key = k
				if d["size"] != "" {
					old, err = units.ParseByteSizeString(d["size"])
					if err != nil {
						return "", ErrNativeUnsupported
					}
				}
				break
			}
		}
		if key == "" || old <= 0 || *changes.DiskGiB <= old/(1024*1024*1024) {
			return "", ErrNativeUnsupported
		}
		devices := api.DevicesMap{}
		for k, d := range w.Devices {
			copyD := map[string]string{}
			for dk, dv := range d {
				copyD[dk] = dv
			}
			devices[k] = copyD
		}
		if _, ok := devices[key]; !ok {
			devices[key] = map[string]string{}
			for dk, dv := range inst.ExpandedDevices[key] {
				devices[key][dk] = dv
			}
		}
		devices[key]["size"] = fmt.Sprintf("%dGiB", *changes.DiskGiB)
		w.Devices = devices
	}
	op, err := c.UpdateInstance(name, w, etag)
	if err != nil {
		return "", err
	}
	id := op.Get().ID
	if id == "" {
		return "", ErrUnverified
	}
	return id, nil
}

func (r Reader) DeleteBox(ctx context.Context, name, uuid string) (string, error) {
	c, inst, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return "", err
	}
	if inst.Status != "Stopped" {
		return "", ErrNativeDependents
	}
	// A second native observation is required at dispatch. Keeping it on
	// this operation-local client removes extra connections, not safety proof.
	fresh, _, err := c.GetInstance(name)
	if err != nil {
		return "", err
	}
	if fresh.Config["volatile.uuid"] != uuid || (fresh.Project != "" && fresh.Project != r.Project) {
		return "", ErrNotOwned
	}
	if fresh.Status != "Stopped" {
		return "", ErrNativeDependents
	}
	for _, d := range fresh.ExpandedDevices {
		if d["type"] == "proxy" || (d["type"] == "disk" && d["dependent"] == "true") {
			return "", ErrNativeDependents
		}
	}
	op, err := c.DeleteInstance(name)
	if err != nil {
		return "", err
	}
	id := op.Get().ID
	if id == "" {
		return "", ErrUnverified
	}
	return id, nil
}

// boundedGuestCommand is tested independently of a native server: the GNU
// timeout end-of-options delimiter belongs BEFORE the duration argument.
// The executed program and its argv always remain inside the exact guest.
func boundedGuestCommand(spec ExecSpec) ([]string, error) {
	if spec.TimeoutMS == 0 {
		return spec.Argv, nil
	}
	if spec.TimeoutMS < 1000 || spec.TimeoutMS > 900000 {
		return nil, ErrNativeUnsupported
	}
	// Incus recorded output and native WaitForWS cannot be combined in 7.6.
	// Guest timeout bounds the command but does not promise rollback or
	// remote cancellation of already dispatched effects.
	return append([]string{"/usr/bin/timeout", "--signal=TERM",
		"--kill-after=5s", "--", fmt.Sprintf("%.3fs", float64(spec.TimeoutMS)/1000)},
		spec.Argv...), nil
}

func (r Reader) Exec(ctx context.Context, name, uuid string, spec ExecSpec) (string, error) {
	c, inst, _, err := r.confinedExactBox(ctx, name, uuid)
	if err != nil {
		return "", err
	}
	if inst.Status != "Running" && inst.Status != "Ready" {
		return "", ErrNativeUnsupported
	}
	if field, _ := ExecInputIssue(spec); field != "" {
		return "", ErrNativeUnsupported
	}
	argv, err := boundedGuestCommand(spec)
	if err != nil {
		return "", err
	}
	// A full root-volume qgroup also prevents Incus from creating its
	// sibling recorded-output spool before a Guest command is started.
	// Refuse before dispatch when live per-volume usage proves too little
	// headroom. Native postcondition checks still protect races.
	if err := preflightExecSpoolHeadroom(c, inst, name); err != nil {
		return "", err
	}
	op, err := c.ExecInstance(name, api.InstanceExecPost{
		Command: argv, Cwd: spec.Cwd, User: spec.UID, Group: spec.GID,
		Environment: spec.Environment, RecordOutput: true, WaitForWS: false,
	}, nil)
	if err != nil {
		return "", err
	}
	id := op.Get().ID
	if id == "" {
		return "", ErrUnverified
	}
	return id, nil
}

func execPath(raw any) string {
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.IsAbs() || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/1.0/instances/") ||
		!strings.Contains(u.Path, "/logs/exec-output/") || strings.Contains(u.Path, "..") {
		return ""
	}
	return u.Path
}

// ExecEvidenceFromFinal reads the *terminal* native Incus Exec receipt.
// Incus 7.6 lxcCmd.Wait turns any Guest exit 126 or 127 into a native
// Failure with "Command not executable"/"Command not found", even when
// the Guest process actually ran and changed files. Those two *exact*
// final signatures prove an Exec is finished, NOT that Guest execution
// never started or that retrying the command is safe.
func ExecEvidenceFromFinal(op *api.Operation) (ExecEvidence, error) {
	var out ExecEvidence
	if op == nil || (op.StatusCode != api.Success && op.StatusCode != api.Failure) {
		return out, ErrUnverified
	}
	exit, ok := op.Metadata["return"]
	if !ok {
		return out, ErrUnverified
	}
	switch v := exit.(type) {
	case float64:
		if v < -2147483648 || v > 2147483647 || float64(int(v)) != v {
			return out, ErrUnverified
		}
		e := int(v)
		out.Exit = &e
	case int:
		// Native JSON usually decodes to float64, but typed SDK/test metadata
		// may arrive as int. Keep the same 32-bit storage/read boundary.
		if int64(v) < -2147483648 || int64(v) > 2147483647 {
			return out, ErrUnverified
		}
		e := v
		out.Exit = &e
	default:
		return out, ErrUnverified
	}
	// A generic native Failure is NOT a verified terminal Guest exit.
	// Only the two known, source-verified Incus 7.6 LXC status mappings
	// may be represented as a finished but unsuccessful command.
	if op.StatusCode == api.Failure &&
		!(*out.Exit == 126 && op.Err == "Command not executable" ||
			*out.Exit == 127 && op.Err == "Command not found") {
		return ExecEvidence{}, ErrUnverified
	}
	paths, ok := op.Metadata["output"].(map[string]any)
	if !ok {
		return ExecEvidence{}, ErrUnverified
	}
	out.StdoutPath = execPath(paths["1"])
	out.StderrPath = execPath(paths["2"])
	if out.StdoutPath == "" && out.StderrPath == "" {
		return ExecEvidence{}, ErrUnverified
	}
	return out, nil
}

// ExecEvidenceMatchesOriginal keeps a native Exec receipt bound to its exact
// admitted guest and original native Operation, including output filenames.
// This cannot be established from a generic 1.0/instances/ path prefix.
func ExecEvidenceMatchesOriginal(ev ExecEvidence, name, nativeID string) bool {
	if ev.Exit == nil || !safeName.MatchString(name) || nativeID == "" ||
		len(nativeID) > 128 || strings.ContainsAny(nativeID, "/\\?%#") {
		return false
	}
	prefix := "/1.0/instances/" + url.PathEscape(name) +
		"/logs/exec-output/exec_" + nativeID
	if ev.StdoutPath == "" && ev.StderrPath == "" {
		return false
	}
	return (ev.StdoutPath == "" || ev.StdoutPath == prefix+".stdout") &&
		(ev.StderrPath == "" || ev.StderrPath == prefix+".stderr")
}

// MaxRecordedOutputBytes is a per-stream public read budget, not an assertion
// that native Incus has already truncated the underlying recorded log.
const MaxRecordedOutputBytes int64 = 16 << 20

// verifiedRecordedOutputURL builds the URL expected by official SDK DoHTTP.
// Unlike typed Incus queries, DoHTTP does not add the Project selector or
// complete a relative URL. Both must be supplied from trusted SDK connection
// data; guest/client arguments can never choose the host or arbitrary path.
func verifiedRecordedOutputURL(base, path, project string) (string, error) {
	if execPath(path) == "" || project == "" || len(project) > 128 {
		return "", ErrNativeUnsupported
	}
	u, err := url.Parse(base)
	if err != nil || u.User != nil || u.Host == "" ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		u.RawQuery != "" || u.Fragment != "" {
		return "", ErrUnverified
	}
	u.Path = path
	q := u.Query()
	q.Set("project", project)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ReadRecordedOutput performs a bounded read through the official SDK's
// authenticated DoHTTP transport; URLs come only from verified native
// operation metadata already journaled by BoxWeave, not from the client.
func (r Reader) ReadRecordedOutput(ctx context.Context, path string, offset, length int64) ([]byte, bool, error) {
	return readRecordedOutput(path, offset, length, func(p string) (io.ReadCloser, error) { return r.openRecordedOutput(ctx, p) })
}
func readRecordedOutput(path string, offset, length int64, open func(string) (io.ReadCloser, error)) ([]byte, bool, error) {
	if offset < 0 || offset > MaxRecordedOutputBytes ||
		length < 1 || length > 65536 || execPath(path) == "" {
		return nil, false, ErrNativeUnsupported
	}
	if offset == MaxRecordedOutputBytes {
		return []byte{}, true, nil
	}
	if length > MaxRecordedOutputBytes-offset {
		length = MaxRecordedOutputBytes - offset
	}
	body, err := open(path)
	if err != nil {
		return nil, false, err
	}
	defer body.Close()
	if _, err := io.CopyN(io.Discard, body, offset); err != nil {
		if errors.Is(err, io.EOF) {
			return []byte{}, true, nil
		}
		return nil, false, err
	}
	buf := make([]byte, length+1)
	n, err := io.ReadFull(body, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false, err
	}
	ended := int64(n) <= length
	if int64(n) > length {
		n = int(length)
	}
	return buf[:n], ended, nil
}

// ObserveCreated is only for a previously admitted create with its actual
// successful native operation ID. An isolated GET by name is NOT authority
// to adopt a foreign or originally UNKNOWN instance.
func (r Reader) ObserveCreated(ctx context.Context, name string) (BoxState, error) {
	return r.observeCreated(ctx, name, "")
}

// ObserveCreatedByOperation requires the exact original durable BoxWeave Create
// identity in native config. Matching a name or a native UUID alone never
// authorizes adoption of a possibly foreign instance.
func (r Reader) ObserveCreatedByOperation(ctx context.Context, name, operationID string) (BoxState, error) {
	if operationID == "" {
		return BoxState{}, ErrNotOwned
	}
	return r.observeCreated(ctx, name, operationID)
}

func (r Reader) observeCreated(ctx context.Context, name, operationID string) (BoxState, error) {
	var out BoxState
	if !safeName.MatchString(name) {
		return out, ErrNotOwned
	}
	c, err := r.confined(ctx)
	if err != nil {
		return out, err
	}
	inst, _, err := c.GetInstance(name)
	if err != nil {
		return out, err
	}
	if operationID != "" && inst.Config[createOperationKey] != operationID {
		return out, ErrNotOwned
	}
	uuid := inst.Config["volatile.uuid"]
	if uuid == "" || inst.Project != "" && inst.Project != r.Project {
		return out, ErrUnverified
	}
	if !nicPrivate(inst.ExpandedDevices) {
		return out, ErrUnsafeNetwork
	}
	out = observedBoxState(r.Project, name, uuid, inst)
	out.NativeState = inst.Status
	return out, nil
}

// ConfirmDeleteAbsence requires an independently completed native Delete
// Operation and two subsequent exact Project/name 404 observations. It never
// treats the pre-operation 404 (or name reuse) as permission to delete.
func (r Reader) ConfirmDeleteAbsence(ctx context.Context, name string) error {
	if !safeName.MatchString(name) {
		return ErrNotOwned
	}
	c, err := r.confined(ctx)
	if err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		_, _, err = c.GetInstance(name)
		if !api.StatusErrorCheck(err, http.StatusNotFound) {
			if err == nil {
				return ErrUnverified
			}
			return err
		}
		if i == 0 {
			timer := time.NewTimer(350 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil
}

func (r Reader) openRecordedOutput(ctx context.Context, path string) (io.ReadCloser, error) {
	c, err := r.confined(ctx)
	if err != nil {
		return nil, err
	}
	return openScopedRecordedOutput(ctx, c, r.Project, path)
}
func openScopedRecordedOutput(ctx context.Context, c incus.InstanceServer, project, path string) (io.ReadCloser, error) {
	info, err := c.GetConnectionInfo()
	if err != nil || info == nil {
		return nil, ErrUnverified
	}
	readURL, err := verifiedRecordedOutputURL(info.URL, path, project)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, readURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.DoHTTP(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		// HTTP 404 is only interpreted after exact owned UUID and original
		// native path/project checks by the caller. A missing file is not
		// proof that a retention policy expired it.
		return nil, ErrRecordedOutputUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("native recorded output HTTP %d", resp.StatusCode)
	}

	return resp.Body, nil
}

// ReadRecordedOutputTail reads once, retaining at most length bytes. An extra
// byte distinguishes a full stream from a capped prefix.
func (r Reader) ReadRecordedOutputTail(ctx context.Context, path string, length int64) ([]byte, int64, bool, error) {
	return readRecordedOutputTail(path, length, func(p string) (io.ReadCloser, error) { return r.openRecordedOutput(ctx, p) })
}
func readRecordedOutputTail(path string, length int64, open func(string) (io.ReadCloser, error)) ([]byte, int64, bool, error) {
	if length < 1 || length > 65536 || execPath(path) == "" {
		return nil, 0, false, ErrNativeUnsupported
	}
	body, err := open(path)
	if err != nil {
		return nil, 0, false, err
	}
	defer body.Close()
	return boundedOutputTail(body, MaxRecordedOutputBytes, length)
}
func boundedOutputTail(body io.Reader, capBytes, length int64) ([]byte, int64, bool, error) {
	data := make([]byte, 0, int(length))
	chunk := make([]byte, 65536)
	var total int64
	limited := io.LimitReader(body, capBytes)
	for {
		n, e := limited.Read(chunk)
		if n > 0 {
			total += int64(n)
			if int64(n) >= length {
				data = append(data[:0], chunk[int64(n)-length:n]...)
			} else {
				excess := len(data) + n - int(length)
				if excess > 0 {
					copy(data, data[excess:])
					data = data[:len(data)-excess]
				}
				data = append(data, chunk[:n]...)
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, 0, false, e
		}
	}
	prefix := false
	if total == capBytes {
		var extra [1]byte
		n, e := io.ReadFull(body, extra[:])
		if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
			return nil, 0, false, e
		}
		prefix = n > 0
	}
	return data, total - int64(len(data)), prefix, nil
}
