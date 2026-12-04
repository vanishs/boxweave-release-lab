package control

import (
	"maps"
	"slices"

	"github.com/lxc/incus/v7/shared/api"
)

// Metrics are a bounded projection of one exact InstanceFull observation.
// Do not expose host PID, addresses, native configuration or other instances.
func boxMetrics(full *api.InstanceFull) map[string]any {
	out := map[string]any{"source": "INCUS_INSTANCE_FULL", "kind": "POINT_SAMPLE", "coverage": "UNAVAILABLE"}
	if full == nil || full.State == nil {
		return out
	}
	st := full.State
	out["state"] = st.Status
	out["coverage"] = "PARTIAL"
	if len(st.Disk) > 0 {
		disks := map[string]any{}
		keys := slices.Sorted(maps.Keys(st.Disk))
		for _, k := range keys[:min(len(keys), 64)] {
			d := st.Disk[k]
			entry := map[string]any{}
			if d.Usage >= 0 {
				entry["usage_bytes"] = d.Usage
			}
			if d.Total > 0 {
				entry["total_bytes"] = d.Total
			}
			if d.Counters != nil {
				entry["io_counters"] = d.Counters
			}
			disks[k] = entry
		}
		out["disks"] = disks
		out["disk_entries_truncated"] = len(keys) > 64
	}
	// Incus returns synthetic zero CPU/memory/process values for stopped
	// containers. Disk usage may still be available in that state.
	if st.Status != "Running" && st.Status != "Ready" && st.Status != "Frozen" {
		return out
	}
	out["coverage"] = "OBSERVED_AVAILABLE_FIELDS"
	if st.OSInfo != nil {
		osInfo := map[string]string{}
		if st.OSInfo.OS != "" {
			osInfo["os"] = st.OSInfo.OS
		}
		if st.OSInfo.OSVersion != "" {
			osInfo["os_version"] = st.OSInfo.OSVersion
		}
		if st.OSInfo.KernelVersion != "" {
			osInfo["kernel_version"] = st.OSInfo.KernelVersion
		}
		if len(osInfo) > 0 {
			out["os_info"] = osInfo
		}
	}
	if !st.StartedAt.IsZero() {
		out["started_at"] = st.StartedAt
	}
	cpu := map[string]any{}
	if st.CPU.Usage >= 0 {
		cpu["usage_nanoseconds"] = st.CPU.Usage
	}
	if st.CPU.AllocatedTime > 0 {
		cpu["allocated_nanoseconds_per_second"] = st.CPU.AllocatedTime
	}
	out["cpu"] = cpu
	memory := map[string]any{}
	if st.Memory.Usage >= 0 {
		memory["usage_bytes"] = st.Memory.Usage
	}
	if st.Memory.Total > 0 {
		memory["total_bytes"] = st.Memory.Total
	}
	if st.Memory.UsagePeak > 0 {
		memory["peak_usage_bytes"] = st.Memory.UsagePeak
	}
	if st.Memory.SwapUsage >= 0 {
		memory["swap_usage_bytes"] = st.Memory.SwapUsage
	}
	if st.Memory.SwapUsagePeak > 0 {
		memory["swap_peak_usage_bytes"] = st.Memory.SwapUsagePeak
	}
	out["memory"] = memory
	if st.Processes >= 0 {
		out["processes"] = st.Processes
	}
	if len(st.Network) > 0 {
		network := map[string]any{}
		keys := slices.Sorted(maps.Keys(st.Network))
		for _, k := range keys[:min(len(keys), 64)] {
			network[k] = st.Network[k].Counters
		}
		out["network_counters"] = network
		out["network_entries_truncated"] = len(keys) > 64
	}
	return out
}
