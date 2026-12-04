package control

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/native"
)

// P2: keep full-width counters, bound projections and omit host-only metadata.
func TestMetricProjectionBoundsAndPrecision(t *testing.T) {
	f := &api.InstanceFull{State: &api.InstanceState{
		Status:  "Running",
		Pid:     42,
		Disk:    map[string]api.InstanceStateDisk{},
		Network: map[string]api.InstanceStateNetwork{},
	}}
	f.State.CPU.Usage = 9007199254740993
	for i := 0; i < 65; i++ {
		key := fmt.Sprintf("entry%02d", i)
		f.State.Network[key] = api.InstanceStateNetwork{HostName: "host-private", Hwaddr: "synthetic-mac"}
		f.State.Disk[key] = api.InstanceStateDisk{Usage: -1, Total: 4096}
	}
	got := boxMetrics(f)
	for _, field := range []string{"network", "disk"} {
		if got[field+"_entries_truncated"] != true {
			t.Fatal(field, got)
		}
	}
	net := got["network_counters"].(map[string]any)
	disks := got["disks"].(map[string]any)
	if len(net) != 64 || len(disks) != 64 || net["entry64"] != nil || disks["entry64"] != nil {
		t.Fatal("unstable projection bounds")
	}
	if _, ok := disks["entry00"].(map[string]any)["usage_bytes"]; ok {
		t.Fatal("unknown usage presented as zero")
	}
	raw, e := json.Marshal(got)
	if e != nil || !strings.Contains(string(raw), "9007199254740993") || strings.Contains(string(raw), "host-private") || strings.Contains(string(raw), "synthetic-mac") || strings.Contains(string(raw), "\"pid\"") {
		t.Fatalf("metric projection: %s %v", raw, e)
	}
}

// P5: exercise actual relative-path filters, not a duplicate predicate.
func TestFileSearchFilterAndResultBudget(t *testing.T) {
	max := int64(1024)
	in := fileSearchInput{Include: []string{"src/*.go", "vendor/*.go"}, Exclude: []string{"vendor/*"}, Type: "file", MaxSize: &max}
	if !in.validFilters() {
		t.Fatal("valid filters rejected")
	}
	for _, x := range []struct {
		path, kind string
		size       int64
		want       bool
	}{
		{"src/main.go", "file", 1024, true}, {"src/large.go", "file", 1025, false},
		{"vendor/lib.go", "file", 21, false}, {"src/dir.go", "directory", 16, false},
		{"docs/main.go", "file", 16, false}, {"src/sub/main.go", "file", 16, false},
	} {
		if in.matchesFilters(x.path, native.GuestFileMetadata{Type: x.kind, Size: x.size}) != x.want {
			t.Fatal(x)
		}
	}
	in.Include = []string{"["}
	if in.validFilters() {
		t.Fatal("invalid glob accepted")
	}
	w := fileWalk{limit: 1, rows: []workflowMap{}}
	if !w.appendRow(workflowMap{"path": "src/main.go"}, nil) || w.appendRow(workflowMap{"path": "src/extra.go"}, nil) {
		t.Fatal("result budget")
	}
	out := workflowMap{}
	w.finish(out, "matches")
	if out["complete"] != false || out["incomplete_reason"] != "result_budget" {
		t.Fatal(out)
	}
}

// P6: the production byte decoder and durable batch intent must agree.
func TestFileTextAndBase64EquivalentIntent(t *testing.T) {
	for _, s := range []string{"", "P6 unicode: \u4e2d\u6587\n", "x\x00y"} {
		a, b, e := prepareFileBatch([]fileApplyItem{{Mode: "create", Path: "/tmp/p6", ContentText: &s}})
		c, d, e2 := prepareFileBatch([]fileApplyItem{{Mode: "create", Path: "/tmp/p6", ContentBase64: base64.StdEncoding.EncodeToString([]byte(s))}})
		if e != nil || e2 != nil || !reflect.DeepEqual(a, c) || !reflect.DeepEqual(b, d) || a[0].Bytes != len(s) {
			t.Fatal(a, c, e, e2)
		}
	}
	s := "x"
	if _, e := decodeFileContent("eA==", &s, 8); e == nil {
		t.Fatal("conflicting content accepted")
	}
	s = strings.Repeat("\u4e2d", 3)
	if _, e := decodeFileContent("", &s, 8); e == nil {
		t.Fatal("UTF-8 byte limit ignored")
	}
}
