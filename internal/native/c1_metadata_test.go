package native

import (
	"encoding/json"
	"github.com/lxc/incus/v7/shared/api"
	"testing"
	"time"
)

func TestC1ResourceTuningPresenceAndReadback(t *testing.T) {
	allowance, priority, proc, mode, swap, delay, boot := 50, 0, int64(128), "hard", false, int64(0), int64(10)
	opts := InstanceOptions{CPUAllowancePercent: &allowance, CPUPriority: &priority, Processes: &proc, MemoryEnforce: &mode, MemorySwap: &swap, BootDelay: &delay, BootPriority: &boot}
	c := api.ConfigMap{"user.existing": "preserve"}
	if opts.IsZero() || opts.RequiresStop() || opts.Apply(c, nil) != nil || !opts.Matches(observedNativeOptions(c)) {
		t.Fatal("typed options failed", c)
	}
	if c["limits.cpu.allowance"] != "50%" || c["limits.cpu.priority"] != "0" || c["limits.memory.swap"] != "false" || c["boot.autostart.delay"] != "0" || c["user.existing"] != "preserve" {
		t.Fatal(c)
	}
	delete(c, "limits.memory.swap")
	if opts.Matches(observedNativeOptions(c)) {
		t.Fatal("missing matched explicit false")
	}
	allowance = 0
	if opts.ValidateTuning() == nil {
		t.Fatal("invalid allowance accepted")
	}
}
func TestC1DescriptionAndNativeMetadata(t *testing.T) {
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	inst := &api.Instance{InstancePut: api.InstancePut{Description: "hello", Architecture: "x86_64"}, CreatedAt: stamp, Status: "Stopped", StatusCode: api.Stopped, Type: "container"}
	got := observedBoxState("user-1", "test", "id", inst)
	if got.Type != "container" || got.Ephemeral == nil || *got.Ephemeral || got.Stateful == nil || *got.Stateful || got.Description != "hello" || got.Architecture != "x86_64" || got.NativeStatusCode != int(api.Stopped) || got.CreatedAt == nil || got.LastUsedAt != nil {
		t.Fatal(got)
	}
	desc := "hello"
	if !InstanceChangesMatch(InstanceChanges{Description: &desc}, got) {
		t.Fatal("description-only change did not match")
	}
	desc = ""
	if InstanceChangesMatch(InstanceChanges{Description: &desc}, got) {
		t.Fatal("clear matched nonempty")
	}
	got.Description = ""
	if !InstanceChangesMatch(InstanceChanges{Description: &desc}, got) {
		t.Fatal("clear did not match")
	}
	b, _ := json.Marshal(InstanceChanges{})
	var fields map[string]any
	json.Unmarshal(b, &fields)
	if _, ok := fields["Description"]; ok {
		t.Fatal("omission changed historical intent")
	}
}

func TestC11ShutdownOptions(t *testing.T) {
	zero, timeout := int64(0), int64(45)
	o := InstanceOptions{StopPriority: &zero, HostShutdownTimeout: &timeout}
	c := api.ConfigMap{"user.existing": "preserve"}
	if o.IsZero() || o.Apply(c, nil) != nil || c["boot.stop.priority"] != "0" || c["boot.host_shutdown_timeout"] != "45" || !o.Matches(observedNativeOptions(c)) {
		t.Fatal(c)
	}
	delete(c, "boot.stop.priority")
	if o.Matches(observedNativeOptions(c)) {
		t.Fatal("missing priority matched explicit zero")
	}
	if (InstanceOptions{}).Apply(c, nil) != nil || c["boot.host_shutdown_timeout"] != "45" {
		t.Fatal(c)
	}
	zero = -1
	if o.ValidateTuning() == nil {
		t.Fatal("negative priority accepted")
	}
	zero = 0
	timeout = 0
	if o.ValidateTuning() == nil {
		t.Fatal("zero timeout accepted")
	}
	timeout = 601
	if o.ValidateTuning() == nil {
		t.Fatal("over-budget timeout accepted")
	}
}

func TestC11ImageFlagsPreserveFalse(t *testing.T) {
	v := imageMetadata(&api.Image{})
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	var fields map[string]any
	if e = json.Unmarshal(raw, &fields); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"public", "auto_update", "cached"} {
		if fields[key] != false {
			t.Fatal(key, fields)
		}
	}
	if _, ok := fields["last_used_at"]; ok {
		t.Fatal("sentinel exposed as observation", fields)
	}
}
