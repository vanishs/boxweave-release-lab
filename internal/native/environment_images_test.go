package native

import (
	"strings"
	"testing"

	"github.com/lxc/incus/v7/shared/api"
)

func TestEnvironmentImagePublicationIdentity(t *testing.T) {
	id := strings.Repeat("a", 32)
	fp := strings.Repeat("b", 64)
	final := &api.Operation{ID: "original", StatusCode: api.Success, Metadata: map[string]any{"fingerprint": fp}}
	identity, err := publishedImageIdentity(final, "original", id)
	if err != nil || identity.PublicationID != id || identity.Fingerprint != fp {
		t.Fatalf("original evidence not recognized: %+v %v", identity, err)
	}
	if _, err := publishedImageIdentity(final, "other", id); err == nil {
		t.Fatal("foreign receipt accepted")
	}
	final.StatusCode = api.Failure
	if _, err := publishedImageIdentity(final, "original", id); err == nil {
		t.Fatal("failed receipt accepted")
	}
	img := &api.Image{Fingerprint: fp, Type: "container", ImagePut: api.ImagePut{Properties: map[string]string{imagePublicationKey: id}}}
	if !identity.matches(img) {
		t.Fatal("exact private image not recognized")
	}
	img.Public = true
	if identity.matches(img) {
		t.Fatal("public image accepted")
	}
	img.Public = false
	img.Properties[imagePublicationKey] = "other"
	if identity.matches(img) {
		t.Fatal("foreign publication marker accepted")
	}
	img.Properties[imagePublicationKey] = id
	img.AutoUpdate = true
	if identity.matches(img) {
		t.Fatal("mutable auto-updating image accepted")
	}
}

func TestEnvironmentPinnedChoice(t *testing.T) {
	fp := strings.Repeat("c", 64)
	id := OwnedImageIdentity{PublicationID: strings.Repeat("d", 32), Fingerprint: fp}
	for _, tc := range []struct {
		choice PinnedImageChoice
		valid  bool
	}{
		{PinnedImageChoice{CatalogAlias: "boxweave-default", Fingerprint: fp}, true},
		{PinnedImageChoice{Owned: &id, Fingerprint: fp}, true},
		{PinnedImageChoice{Fingerprint: fp}, false},
		{PinnedImageChoice{CatalogAlias: "https://example.invalid/image", Fingerprint: fp}, false},
		{PinnedImageChoice{Owned: &id, CatalogAlias: "local", Fingerprint: fp}, false},
		{PinnedImageChoice{Owned: &id, Fingerprint: strings.Repeat("e", 64)}, false},
	} {
		if tc.choice.valid() != tc.valid {
			t.Fatalf("unexpected choice validation: %+v", tc.choice)
		}
	}
}

func TestEnvironmentRebuildPolicyDigest(t *testing.T) {
	inst := &api.Instance{
		Name: "fixture", Project: "user-1001", Type: "container",
		InstancePut: api.InstancePut{
			Config: api.ConfigMap{
				"volatile.uuid": "uuid", "volatile.base_image": "old", "image.os": "Ubuntu",
				"volatile.idmap.next": "old-map", createOperationKey: "create", "limits.cpu": "1",
			},
			Devices:  api.DevicesMap{"eth0": {"type": "nic", "security.acls": "owned"}},
			Profiles: []string{"default"},
		},
	}
	before := rebuildPolicyDigest(inst)
	if before == "" {
		t.Fatal("missing digest")
	}
	inst.Config["volatile.base_image"] = "new"
	inst.Config["image.os"] = "Debian"
	delete(inst.Config, "volatile.idmap.next")
	inst.Config["volatile.uuid.generation"] = "uuid"
	inst.Config["volatile.apply_template"] = "create"
	if rebuildPolicyDigest(inst) != before {
		t.Fatal("documented native image/reset keys changed policy digest")
	}
	inst.Devices["eth0"]["security.acls"] = "other"
	if rebuildPolicyDigest(inst) == before {
		t.Fatal("network policy drift was ignored")
	}
	inst.Devices["eth0"]["security.acls"] = "owned"
	inst.Config["limits.cpu"] = "2"
	if rebuildPolicyDigest(inst) == before {
		t.Fatal("resource policy drift was ignored")
	}
	inst.Config["limits.cpu"] = "1"
	inst.Config["volatile.uuid"] = "foreign"
	if rebuildPolicyDigest(inst) == before {
		t.Fatal("identity drift was ignored")
	}
}
