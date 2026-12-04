package native

import (
	"context"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

// Stable stopped rootfs access uses the same supported Incus baseline as
// the controller. Actual SFTP admission and per-session identity, pool and
// lifecycle checks remain mandatory; a ready pool is not certification.
const stoppedGuestFileCertified = true

func guestFileStateAllowed(state string) bool {
	return guestFilePowerAllowed(state, stoppedGuestFileCertified)
}

func guestFilePowerAllowed(state string, allowStopped bool) bool {
	return state == "Running" || (allowStopped && state == "Stopped")
}

type guestFileSessionState struct {
	power   string
	start   time.Time
	pool    string
	version string
	driver  string
}

// Select the observed scope without opening a native file connection.
func selectGuestFileSessionState(inst *api.Instance, allowStopped bool) (guestFileSessionState, error) {
	if inst == nil {
		return guestFileSessionState{}, ErrUnverified
	}
	state := guestFileSessionState{power: inst.Status, start: inst.LastUsedAt}
	if state.power == "Ready" {
		state.power = "Running"
	}
	if !guestFilePowerAllowed(state.power, allowStopped) {
		return guestFileSessionState{}, ErrNativeUnsupported
	}
	if state.power == "Running" {
		return state, nil
	}
	if inst.StatusCode != api.Stopped ||
		inst.Type != "container" || inst.Stateful || inst.Ephemeral ||
		inst.ExpandedConfig["raw.lxc"] != "" || inst.ExpandedConfig["security.privileged"] == "true" {
		return guestFileSessionState{}, ErrNativeUnsupported
	}
	for _, dev := range inst.ExpandedDevices {
		switch dev["type"] {
		case "nic":
		case "disk":
			if state.pool != "" || dev["path"] != "/" || dev["source"] != "" || dev["pool"] == "" {
				return guestFileSessionState{}, ErrNativeUnsupported
			}
			state.pool = dev["pool"]
		default:
			return guestFileSessionState{}, ErrNativeUnsupported
		}
	}
	if state.pool == "" {
		return guestFileSessionState{}, ErrNativeUnsupported
	}
	return state, nil
}

func (s guestFileSessionState) matches(other guestFileSessionState) bool {
	return s.power == other.power && s.start.Equal(other.start) && s.pool == other.pool &&
		s.version == other.version && s.driver == other.driver
}

func stoppedGuestFilePoolSupported(version, expectedPool string, pool *api.StoragePool) bool {
	// The actual confined SFTP endpoint must still admit the request.
	// Do not confuse the original tested driver/version with API capability.
	return CompatibleIncusVersion(version) && expectedPool != "" && pool != nil &&
		pool.Name == expectedPool && pool.Driver != "" && StoragePoolReady(pool)
}

func observeGuestFileSessionState(ctx context.Context, c incus.InstanceServer, inst *api.Instance) (guestFileSessionState, error) {
	if err := ctx.Err(); err != nil {
		return guestFileSessionState{}, err
	}
	state, err := selectGuestFileSessionState(inst, stoppedGuestFileCertified)
	if err != nil {
		return guestFileSessionState{}, err
	}
	if state.power == "Stopped" {
		server, _, err := c.GetServer()
		if err != nil {
			return guestFileSessionState{}, err
		}
		pool, _, err := c.GetStoragePool(state.pool)
		if err != nil {
			return guestFileSessionState{}, err
		}
		if server == nil || !stoppedGuestFilePoolSupported(server.Environment.ServerVersion, state.pool, pool) {
			return guestFileSessionState{}, ErrNativeUnsupported
		}
		state.version = server.Environment.ServerVersion
		state.driver = pool.Driver
	}
	return state, ctx.Err()
}
