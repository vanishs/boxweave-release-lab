package native

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

type logFixture struct {
	calls int
	reads int
	drift bool
}

func (f *logFixture) GetInstance(name string) (*api.Instance, string, error) {
	f.calls++
	uuid := "owned"
	if f.drift && f.calls > 1 {
		uuid = "replacement"
	}
	return &api.Instance{Name: name, Project: "user-1001", InstancePut: api.InstancePut{Config: api.ConfigMap{"volatile.uuid": uuid}}}, "", nil
}
func (f *logFixture) HasExtension(name string) bool { return name == "console" }
func (f *logFixture) GetInstanceLogfiles(string) ([]string, error) {
	f.reads++
	return []string{"lxc.log", "snapshot_a.log", "exec_bad.stdout", "../bad", "lxc.log"}, nil
}
func (f *logFixture) GetInstanceLogfile(string, string) (io.ReadCloser, error) {
	f.reads++
	return io.NopCloser(strings.NewReader("abcdef")), nil
}
func (f *logFixture) GetInstanceConsoleLog(string, *incus.InstanceConsoleLogArgs) (io.ReadCloser, error) {
	f.reads++
	return io.NopCloser(strings.NewReader("")), nil
}
func TestExactBoxLogPages(t *testing.T) {
	ctx := context.Background()
	f := &logFixture{}
	page, err := readExactBoxLog(ctx, f, "user-1001", "bw-test", "owned", "list", "", 0, 1)
	if err != nil || len(page.Names) != 1 || page.Names[0] != "lxc.log" || page.EOF || page.NextOffset != 1 {
		t.Fatalf("bad list page: %+v %v", page, err)
	}
	page, err = readExactBoxLog(ctx, f, "user-1001", "bw-test", "owned", "instance", "lxc.log", 2, 2)
	if err != nil || page.ContentBase64 != "Y2Q=" || page.EOF || page.NextOffset != 4 || page.Bytes != 2 || page.ObservedAt.IsZero() {
		t.Fatalf("bad data page: %+v %v", page, err)
	}
	page, err = readExactBoxLog(ctx, f, "user-1001", "bw-test", "owned", "instance", "lxc.log", 4, 2)
	if err != nil || !page.EOF || page.NextOffset != 6 {
		t.Fatalf("bad final page: %+v %v", page, err)
	}
	page, err = readExactBoxLog(ctx, f, "user-1001", "bw-test", "owned", "console", "", 0, 1)
	if err != nil || !page.EOF || page.Bytes != 0 {
		t.Fatalf("bad empty console: %+v %v", page, err)
	}
}
func TestExactBoxLogRejectsInvalidOrReplaced(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"../lxc.log", "exec_bad.stdout", "dir/file"} {
		f := &logFixture{}
		_, err := readExactBoxLog(ctx, f, "user-1001", "bw-test", "owned", "instance", name, 0, 1)
		if err == nil || f.calls != 0 || f.reads != 0 {
			t.Fatalf("invalid selector dispatched: %q", name)
		}
	}
	for _, f := range []*logFixture{{}, {drift: true}} {
		uuid := "foreign"
		if f.drift {
			uuid = "owned"
		}
		page, err := readExactBoxLog(ctx, f, "user-1001", "bw-test", uuid, "instance", "lxc.log", 0, 2)
		if !errors.Is(err, ErrNotOwned) || page.ContentBase64 != "" {
			t.Fatalf("unowned data escaped: %+v %v", page, err)
		}
		if !f.drift && f.reads != 0 {
			t.Fatal("foreign request dispatched")
		}
	}
}

// P0: preserve the two identity observations around each native log read.
func TestExactBoxLogObservationCounts(t *testing.T) {
	for _, mode := range []string{"list", "instance", "console"} {
		t.Run(mode, func(t *testing.T) {
			f := &logFixture{}
			name := ""
			if mode == "instance" {
				name = "lxc.log"
			}
			if _, err := readExactBoxLog(context.Background(), f, "user-1001", "bw-test", "owned", mode, name, 0, 1); err != nil {
				t.Fatal(err)
			}
			if f.calls != 2 || f.reads != 1 {
				t.Fatalf("identity reads=%d log reads=%d", f.calls, f.reads)
			}
		})
	}
}
