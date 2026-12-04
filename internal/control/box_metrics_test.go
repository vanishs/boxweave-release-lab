package control

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lxc/incus/v7/shared/api"
)

func TestBoxMetricsStoppedAndRunning(t *testing.T) {
	f := &api.InstanceFull{State: &api.InstanceState{
		Status: "Stopped",
		Disk:   map[string]api.InstanceStateDisk{"root": {Usage: 42, Total: 100}},
	}}
	stopped := boxMetrics(f)
	if stopped["coverage"] != "PARTIAL" || stopped["cpu"] != nil || stopped["memory"] != nil || stopped["processes"] != nil || stopped["disks"] == nil {
		t.Fatalf("stopped state misrepresented: %+v", stopped)
	}
	f.State.Status = "Running"
	f.State.CPU.Usage = 1234
	f.State.Memory.Usage = 100
	f.State.Processes = 4
	f.State.Pid = 123
	f.State.Network = map[string]api.InstanceStateNetwork{"eth0": {HostName: "host-private", Counters: api.InstanceStateNetworkCounters{BytesReceived: 12}}}
	got := boxMetrics(f)
	raw, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(raw), "usage_nanoseconds") || !strings.Contains(string(raw), "bytes_received") || strings.Contains(string(raw), "host-private") || strings.Contains(string(raw), "pid") {
		t.Fatalf("invalid projection: %s %v", raw, err)
	}
	if boxMetrics(&api.InstanceFull{})["coverage"] != "UNAVAILABLE" {
		t.Fatal("nil state must remain unavailable")
	}
}
