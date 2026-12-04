package native

import (
	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"testing"
	"time"
)

type c1VolumeCopyFake struct {
	incus.InstanceServer
	volume  api.StorageVolume
	etag    string
	updates int
}

func (f *c1VolumeCopyFake) GetProject(name string) (*api.Project, string, error) {
	return &api.Project{Name: name, ProjectPut: api.ProjectPut{Config: api.ConfigMap{"features.storage.volumes": "true"}}}, "", nil
}
func (f *c1VolumeCopyFake) GetStoragePoolVolume(pool, kind, name string) (*api.StorageVolume, string, error) {
	v := f.volume
	return &v, f.etag, nil
}
func (f *c1VolumeCopyFake) UpdateStoragePoolVolume(pool, kind, name string, put api.StorageVolumePut, etag string) error {
	if pool != "default" || kind != "custom" || name != f.volume.Name || etag != f.etag {
		return ErrUnverified
	}
	f.volume.StorageVolumePut = put
	f.updates++
	return nil
}
func TestC1VolumeCopyDescriptionFinalization(t *testing.T) {
	id := VolumeIdentity{ID: "0123456789abcdef0123456789abcdef", Pool: "default", CreatedAt: "2026-01-01T00:00:00Z"}
	stamp, _ := time.Parse(time.RFC3339Nano, id.CreatedAt)
	makeFake := func() *c1VolumeCopyFake {
		return &c1VolumeCopyFake{etag: "etag", volume: api.StorageVolume{Name: volumeNativeName(id.ID), Type: "custom", Project: "user-1", ContentType: "filesystem", CreatedAt: stamp, StorageVolumePut: api.StorageVolumePut{Description: "inherited", Config: api.ConfigMap{managedVolumeKey: id.ID, "size": "1GiB"}}}}
	}
	f := makeFake()
	if err := finalizeCopiedVolumeDescription(f, "user-1", id, ""); err != nil || f.volume.Description != "" || f.updates != 1 || f.volume.Config["size"] != "1GiB" {
		t.Fatal(err, f)
	}
	if err := finalizeCopiedVolumeDescription(f, "user-1", id, ""); err != nil || f.updates != 1 {
		t.Fatal("matching target should not write", err)
	}
	for _, alter := range []func(*c1VolumeCopyFake){
		func(f *c1VolumeCopyFake) { f.volume.Config[managedVolumeKey] = "foreign" },
		func(f *c1VolumeCopyFake) { f.volume.UsedBy = []string{"/1.0/instances/unexpected"} },
		func(f *c1VolumeCopyFake) { f.etag = "" },
		func(f *c1VolumeCopyFake) { f.volume.CreatedAt = stamp.Add(time.Second) },
	} {
		f := makeFake()
		alter(f)
		if err := finalizeCopiedVolumeDescription(f, "user-1", id, ""); err == nil || f.updates != 0 {
			t.Fatal("unverified target written", err, f)
		}
	}
}
