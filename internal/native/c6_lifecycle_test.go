package native

import (
	"testing"

	"github.com/lxc/incus/v7/shared/api"
)

func TestC6RestartNativeEvidence(t *testing.T) {
	const id = "c3177bbd-f420-486e-a86b-0387af17a59d"
	cases := []struct {
		description, ref string
		status           api.StatusCode
		valid            bool
	}{
		{"Restarting instance", "/1.0/instances/my-box", api.Success, true},
		{"Restarting instance", "/1.0/instances/my-box?project=user-1001", api.Success, true},
		{"Restarting instance", "/1.0/instances/my-box?project=foreign", api.Success, false},
		{"Restarting instance", "/1.0/instances/my-box?project=user-1001&project=foreign", api.Success, false},
		{"Restarting instance", "/1.0/instances/other-box", api.Success, false},
		{"Restarting instance", "https://example.invalid/1.0/instances/my-box", api.Success, false},
		{"Restarting instance", "/1.0/instances/my-box", api.Failure, false},
		{"Starting instance", "/1.0/instances/my-box", api.Success, false},
	}
	for _, c := range cases {
		op := &api.Operation{ID: id, Class: api.OperationClassTask, Description: c.description, Resources: map[string][]string{"instances": {c.ref}}, StatusCode: c.status}
		if got := VerifiedRestartOperation(op, id, "user-1001", "my-box"); got != c.valid {
			t.Fatalf("wrong verification for %+v: %v", c, got)
		}
		if VerifiedRestartOperation(op, "other", "user-1001", "my-box") {
			t.Fatal("substituted operation accepted")
		}
	}
}

func TestC6VolumeAttachmentNativeDevice(t *testing.T) {
	identity := VolumeIdentity{Pool: "pool", ID: "abcdefghijklmn0123456789"}
	attachment := VolumeAttachment{Path: "/mnt/data"}
	before := volumeDisk(identity, attachment)
	if _, ok := before["readonly"]; ok {
		t.Fatal("legacy writable device changed")
	}
	attachment.ReadOnly = true
	after := volumeDisk(identity, attachment)
	if after["readonly"] != "true" || len(after) != len(before)+1 {
		t.Fatal(after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatal(k, after)
		}
	}
}

func TestC6SnapshotRestoreNoImplicitDeletion(t *testing.T) {
	for _, key := range []string{"zfs.remove_snapshots", "linstor.remove_snapshots", "truenas.remove_snapshots"} {
		for _, value := range []string{"true", "yes", "1", "on", "TRUE", "invalid", " false ", " "} {
			if volumeSnapshotRestoreSafe(map[string]string{key: value}, nil) ||
				volumeSnapshotRestoreSafe(nil, map[string]string{"volume." + key: value}) {
				t.Fatalf("unsafe restore permitted: %s=%s", key, value)
			}
			if !volumeSnapshotRestoreSafe(map[string]string{key: "false"}, map[string]string{"volume." + key: value}) {
				t.Fatalf("explicit false did not override pool default: %s=%s", key, value)
			}
		}
		for _, value := range []string{"", "false", "0", "no", "off", "FALSE"} {
			if !volumeSnapshotRestoreSafe(map[string]string{key: value}, nil) ||
				!volumeSnapshotRestoreSafe(nil, map[string]string{"volume." + key: value}) {
				t.Fatalf("disabled setting refused: %s=%s", key, value)
			}
		}
	}
	if !volumeSnapshotRestoreSafe(nil, nil) {
		t.Fatal("default refused")
	}
}
