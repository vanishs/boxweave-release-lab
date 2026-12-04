package native

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"testing"
)

const shiftedFixtureMap = `[{"Isuid":true,"Isgid":false,"Hostid":1000000,"Nsid":0,"Maprange":1001},{"Isuid":false,"Isgid":true,"Hostid":2000000,"Nsid":0,"Maprange":1001},{"Isuid":true,"Isgid":false,"Hostid":1001,"Nsid":1001,"Maprange":1},{"Isuid":false,"Isgid":true,"Hostid":1001,"Nsid":1001,"Maprange":1}]`

func shiftedBackupFixture(t *testing.T, indexMap, configMap string, shifted bool, invalidOwner bool) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	add := func(name, body string, typ byte, uid, gid int) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Typeflag: typ, Uid: uid, Gid: gid, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, body); err != nil {
			t.Fatal(err)
		}
	}
	rootU, rootG, userU, userG := 0, 0, 42, 43
	if shifted {
		rootU, rootG, userU, userG = 1000000, 2000000, 1000042, 2000043
	}
	if invalidOwner {
		userU = 999999
	}
	// The rootfs can precede index.yaml in a real native archive.
	add("backup/container/rootfs", "", tar.TypeDir, rootU, rootG)
	add("backup/container/rootfs/marker", "root", tar.TypeReg, rootU, rootG)
	add("backup/container/rootfs/user", "user", tar.TypeReg, userU, userG)
	add("backup/container/rootfs/pass-through", "mapped", tar.TypeReg, 1001, 1001)
	add("backup/index.yaml", fmt.Sprintf("type: container\noptimized: false\nconfig:\n  container:\n    architecture: x86_64\n    config:\n      volatile.last_state.idmap: '%s'\n", indexMap), tar.TypeReg, 0, 0)
	add("backup/container/backup.yaml", fmt.Sprintf("container:\n  architecture: x86_64\n  config:\n    volatile.last_state.idmap: '%s'\n", configMap), tar.TypeReg, 0, 0)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestBackupShiftedOwnershipProjection(t *testing.T) {
	for _, shifted := range []bool{false, true} {
		t.Run(fmt.Sprint(shifted), func(t *testing.T) {
			data := shiftedBackupFixture(t, shiftedFixtureMap, shiftedFixtureMap, shifted, false)
			scan, err := scanBackupRoot(context.Background(), bytes.NewReader(data), nil, "")
			if err != nil || (scan.ownership != nil) != shifted {
				t.Fatal(scan, err)
			}
			var out bytes.Buffer
			if err := writeBackupRootImage(context.Background(), bytes.NewReader(data), &out, "x86_64", "0123456789abcdef0123456789abcdef"); err != nil {
				t.Fatal(err)
			}
			gz, err := gzip.NewReader(&out)
			if err != nil {
				t.Fatal(err)
			}
			defer gz.Close()
			tr := tar.NewReader(gz)
			want := map[string][2]int{"rootfs": {0, 0}, "rootfs/marker": {0, 0}, "rootfs/user": {42, 43}, "rootfs/pass-through": {1001, 1001}}
			for {
				h, err := tr.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if h.Name == "metadata.yaml" {
					continue
				}
				if ids, ok := want[h.Name]; !ok || ids != [2]int{h.Uid, h.Gid} {
					t.Fatalf("wrong owner %s: %d:%d", h.Name, h.Uid, h.Gid)
				}
				delete(want, h.Name)
			}
			if len(want) != 0 {
				t.Fatal(want)
			}
		})
	}
}

func TestBackupShiftedOwnershipDenials(t *testing.T) {
	cases := []struct {
		index, config string
		badOwner      bool
	}{
		{shiftedFixtureMap, "", false},
		{shiftedFixtureMap, "[]", false},
		{shiftedFixtureMap, shiftedFixtureMap, true},
		{`[{"Isuid":true,"Isgid":true,"Hostid":1000000,"Nsid":1,"Maprange":1001}]`, `[{"Isuid":true,"Isgid":true,"Hostid":1000000,"Nsid":1,"Maprange":1001}]`, false},
		{`[{"Isuid":true,"Isgid":true,"Hostid":1000000,"Nsid":0,"Maprange":1001},{"Isuid":true,"Isgid":true,"Hostid":1000001,"Nsid":1001,"Maprange":1}]`, `[{"Isuid":true,"Isgid":true,"Hostid":1000000,"Nsid":0,"Maprange":1001},{"Isuid":true,"Isgid":true,"Hostid":1000001,"Nsid":1001,"Maprange":1}]`, false},
	}
	for i, c := range cases {
		data := shiftedBackupFixture(t, c.index, c.config, true, c.badOwner)
		if _, err := scanBackupRoot(context.Background(), bytes.NewReader(data), nil, ""); ArchiveDenialClass(err) != "ARCHIVE_IDMAP" {
			t.Fatalf("case %d: %v", i, err)
		}
	}
}
