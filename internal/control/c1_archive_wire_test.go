package control

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

func TestC1ArchiveMetadataWireSchema(t *testing.T) {
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	desc := ""
	flag := false
	size := int64(0)
	schema, err := jsonschema.ForType(reflect.TypeFor[archiveChildView](), nil)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, obs := range []*native.ArchiveChildObservation{nil, {CreatedAt: stamp.Format(time.RFC3339Nano), ExpiresAt: &stamp, Description: &desc, Stateful: &flag, SizeBytes: &size, SizeStatus: "native_reported"}} {
		v := archiveChildView{OwnedArchiveChild: state.OwnedArchiveChild{ID: "test", BoxID: "box", Kind: "snapshot", CreatedAt: stamp.Format(time.RFC3339Nano)}, Available: obs != nil, Coverage: "root_filesystem_only"}
		if obs != nil {
			v.setObservation(*obs)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var wire any
		if err = json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if err = resolved.Validate(wire); err != nil {
			t.Fatalf("schema error: %v; wire %s", err, raw)
		}
		t.Log(string(raw))
	}
}
