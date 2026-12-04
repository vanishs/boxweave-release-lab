package native

import (
	"errors"
	"testing"
)

func TestC1TuningProjectPermission(t *testing.T) {
	restricted := map[string]string{"restricted": "true"}
	allowed := map[string]string{"restricted": "true", "restricted.containers.lowlevel": "allow"}
	off := false
	delay := int64(0)
	timeout := int64(45)
	priority := 0
	for _, v := range []string{"7.5", "7.6", "7.7", "8.0"} {

		if !errors.Is((InstanceOptions{MemorySwap: &off}).checkTuningVersion(v, restricted), ErrProjectLowlevelDenied) {
			t.Fatal(v, "explicit false must respect native policy")
		}
		if err := (InstanceOptions{MemorySwap: &off, BootDelay: &delay}).checkTuningVersion(v, allowed); err != nil {
			t.Fatal(v, err)
		}
		if err := (InstanceOptions{CPUPriority: &priority}).checkTuningVersion(v, restricted); err != nil {
			t.Fatal(v, err)
		}
		err := (InstanceOptions{BootDelay: &delay}).checkTuningVersion(v, restricted)
		want := v == "7.7" || v == "8.0"
		shutdownErr := (InstanceOptions{HostShutdownTimeout: &timeout}).checkTuningVersion(v, restricted)
		if errors.Is(shutdownErr, ErrProjectLowlevelDenied) != want || (!want && shutdownErr != nil) {
			t.Fatal(v, shutdownErr)
		}
		if e := (InstanceOptions{HostShutdownTimeout: &timeout}).checkTuningVersion(v, allowed); e != nil {
			t.Fatal(v, e)
		}

		if errors.Is(err, ErrProjectLowlevelDenied) != want || (!want && err != nil) {
			t.Fatal(v, err)
		}
	}
}
