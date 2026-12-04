//go:build ignore

// P2 R0.2 research only: run as the restricted service user on the existing
// single-use N2 CI VM, after its ordinary installed acceptance. No production
// MCP contract or ledger is exercised by these native-only fixtures.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/peerscope"
)

const markerPath = "/root/pr204-p2-native-research"

var fingerprintPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func require(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func settle(ctx context.Context, c incus.InstanceServer, op incus.Operation, err error, label string) api.Operation {
	must(err)
	require(op != nil, "missing original operation")
	id := op.Get().ID
	require(id != "", "missing native receipt")
	fmt.Printf("PR204_P2_NATIVE_ORIGINAL %s %s\n", label, id)
	for ctx.Err() == nil {
		final, _, err := c.GetOperation(id)
		must(err)
		require(final.ID == id, "native operation identity drift")
		if final.StatusCode.IsFinal() {
			require(final.StatusCode == api.Success, fmt.Sprintf("%s native failure: %s", label, final.Err))
			return *final
		}
		time.Sleep(400 * time.Millisecond)
	}
	panic("original operation not settled; no retry or automatic cleanup")
}

func instance(c incus.InstanceServer, name, project, uuid string) *api.Instance {
	x, _, err := c.GetInstance(name)
	must(err)
	require(x.Name == name && x.Status == "Stopped" && (x.Project == "" || x.Project == project), "unexpected fixture identity/state")
	require(x.Config["volatile.uuid"] != "" && (uuid == "" || x.Config["volatile.uuid"] == uuid), "fixture UUID mismatch")
	require(x.ExpandedDevices["eth0"]["security.acls"] == peerscope.QuarantineACL, "fixture must remain quarantined")
	return x
}

func putMarker(c incus.InstanceServer, name, marker string) {
	must(c.CreateInstanceFile(name, markerPath, incus.InstanceFileArgs{
		Content: bytes.NewReader([]byte(marker)), UID: 0, GID: 0, Mode: 0600, Type: "file", WriteMode: "overwrite",
	}))
}

func checkMarker(c incus.InstanceServer, name, marker string) {
	body, info, err := c.GetInstanceFile(name, markerPath)
	must(err)
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, 1024))
	must(err)
	require(info.Type == "file" && string(data) == marker, "root file content mismatch")
}

func main() {
	require(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted", "disposable CI VM required")
	require(len(os.Args) == 2 && os.Geteuid() != 0, "restricted service user required")
	project := os.Args[1]
	require(project == "user-"+strconv.Itoa(os.Geteuid()), "wrong service project")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	reader := native.Reader{Socket: "/var/lib/incus/unix.socket.user", Project: project}
	must(reader.Strict(ctx))
	base, err := incus.ConnectIncusUnixWithContext(ctx, reader.Socket, nil)
	must(err)
	c := base.UseProject(project)
	defer c.Disconnect()
	p, _, err := c.GetProject(project)
	must(err)
	require(p.Name == project && p.Config["restricted"] == "true", "not the restricted project")
	server, _, err := c.GetServer()
	must(err)
	fmt.Printf("PR204_P2_NATIVE_ENV version=%s project=%s features.images=%s rebuild=%t\n", server.Environment.ServerVersion, project, p.Config["features.images"], c.HasExtension("instances_rebuild"))
	if p.Config["features.images"] != "true" {
		fmt.Println("PR204_P2_R02=UNVERIFIED shared image namespace")
		return
	}
	names, err := c.GetInstanceNames(api.InstanceTypeContainer)
	must(err)
	require(len(names) == 0, "research fixture requires an empty dedicated project")
	beforeImages, err := c.GetImageFingerprints()
	must(err)
	alias, _, err := c.GetImageAlias("boxweave-ubuntu-24.04")
	must(err)
	baseImage, _, err := c.GetImage(alias.Target)
	must(err)
	require(baseImage.Type == "container" && fingerprintPattern.MatchString(baseImage.Fingerprint), "invalid base fixture image")
	profile, _, err := c.GetProfile("default")
	must(err)
	require(profile.Devices["eth0"]["security.acls"] == peerscope.QuarantineACL, "profile not quarantined")
	random := make([]byte, 16)
	_, err = rand.Read(random)
	must(err)
	marker := hex.EncodeToString(random)
	const sourceName = "pr204-p2-source"
	const copyName = "pr204-p2-copy"
	const imageName = "pr204-p2-image"
	makeTarget := func(name string, source api.InstanceSource, cfg api.ConfigMap) {
		op, err := c.CreateInstance(api.InstancesPost{
			Name: name, Type: api.InstanceTypeContainer, Source: source,
			InstancePut: api.InstancePut{Profiles: []string{"default"}, Config: cfg},
		})
		settle(ctx, c, op, err, "create-"+name)
	}
	config := func() api.ConfigMap {
		return api.ConfigMap{"limits.cpu": "1", "limits.memory": "512MiB", "boot.autostart": "false"}
	}
	sourceConfig := config()
	sourceConfig["user.pr204.source-only"] = marker
	makeTarget(sourceName, api.InstanceSource{Type: "image", Fingerprint: baseImage.Fingerprint}, sourceConfig)
	source := instance(c, sourceName, project, "")
	putMarker(c, sourceName, marker)
	checkMarker(c, sourceName, marker)

	// Explicit non-nil clean target maps are not a guarantee against source
	// config merging. Record the actual observed behavior; never start it.
	makeTarget(copyName, api.InstanceSource{Type: "copy", Source: sourceName, InstanceOnly: true}, config())
	copied := instance(c, copyName, project, "")
	require(copied.Config["volatile.uuid"] != source.Config["volatile.uuid"], "copy UUID was inherited")
	checkMarker(c, copyName, marker)
	fmt.Printf("PR204_P2_NATIVE_COPY root=PASS inherited_source_key=%t\n", copied.Config["user.pr204.source-only"] == marker)

	// Publish privately, with an original-specific property. Never adopt a
	// pre-existing fingerprint, even if a native implementation deduplicates.
	publish, err := c.CreateImage(api.ImagesPost{
		ImagePut: api.ImagePut{Public: false, Properties: map[string]string{"pr204.research": marker}},
		Source:   &api.ImagesPostSource{Type: "instance", Name: sourceName},
	}, nil)
	final := settle(ctx, c, publish, err, "publish")
	fp, _ := final.Metadata["fingerprint"].(string)
	require(fingerprintPattern.MatchString(fp) && !slices.Contains(beforeImages, fp), "published fingerprint missing or preexisting")
	img, _, err := c.GetImage(fp)
	must(err)
	require(img.Fingerprint == fp && !img.Public && img.Type == "container" && img.Properties["pr204.research"] == marker, "published image provenance mismatch")
	fmt.Printf("PR204_P2_NATIVE_PUBLISH=PASS fingerprint=%s\n", fp)

	makeTarget(imageName, api.InstanceSource{Type: "image", Fingerprint: fp}, config())
	target := instance(c, imageName, project, "")
	require(target.Config["volatile.uuid"] != source.Config["volatile.uuid"] && target.Config["user.pr204.source-only"] == "", "image path inherited source identity/config")
	checkMarker(c, imageName, marker)
	fmt.Println("PR204_P2_NATIVE_IMAGE_CREATE=PASS root and clean config")

	// A native rebuild must prove root replacement, not merely a successful
	// receipt or unchanged UUID. Keep the test target stopped throughout.
	op, err := c.RebuildInstance(imageName, api.InstanceRebuildPost{
		Source: api.InstanceSource{Type: "image", Fingerprint: baseImage.Fingerprint},
	})
	settle(ctx, c, op, err, "rebuild")
	rebuilt := instance(c, imageName, project, target.Config["volatile.uuid"])
	require(rebuilt.Config["volatile.base_image"] == baseImage.Fingerprint &&
		reflect.DeepEqual(rebuilt.Devices, target.Devices) &&
		reflect.DeepEqual(rebuilt.Profiles, target.Profiles) &&
		rebuilt.Config["limits.cpu"] == target.Config["limits.cpu"] &&
		rebuilt.Config["limits.memory"] == target.Config["limits.memory"] &&
		rebuilt.Config["boot.autostart"] == target.Config["boot.autostart"], "rebuild policy/identity mismatch")
	body, _, err := c.GetInstanceFile(imageName, markerPath)
	if body != nil {
		body.Close()
	}
	require(api.StatusErrorCheck(err, http.StatusNotFound), "old root marker was not independently absent")
	fmt.Println("PR204_P2_NATIVE_REBUILD=PASS same UUID, config, devices; old root marker absent")

	// Cleanup only original proven objects, never an uncertain or foreign
	// effect. On failure above the dedicated runner is retired unchanged.
	for _, x := range []*api.Instance{rebuilt, copied, source} {
		instance(c, x.Name, project, x.Config["volatile.uuid"])
		op, err := c.DeleteInstance(x.Name)
		settle(ctx, c, op, err, "delete-"+x.Name)
		_, _, err = c.GetInstance(x.Name)
		require(api.StatusErrorCheck(err, http.StatusNotFound), "fixture still present")
	}
	img, _, err = c.GetImage(fp)
	must(err)
	require(img.Fingerprint == fp && img.Properties["pr204.research"] == marker && !img.Public, "image identity changed")
	op, err = c.DeleteImage(fp)
	settle(ctx, c, op, err, "delete-image")
	afterImages, err := c.GetImageFingerprints()
	must(err)
	slices.Sort(beforeImages)
	slices.Sort(afterImages)
	require(slices.Equal(beforeImages, afterImages), "image inventory changed beyond research fixture")
	names, err = c.GetInstanceNames(api.InstanceTypeContainer)
	must(err)
	require(len(names) == 0, "research fixture not cleaned")
	fmt.Println("PR204_P2_R02=PASS")
}
