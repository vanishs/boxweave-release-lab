package install

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func s4b2RootSocketFixture(t *testing.T, allowedUID uint32, handler nativePeerRootHandler) (string, context.CancelFunc) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "root-peer.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- nativePeerRootServeListener(ctx, ln, allowedUID, handler) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("root Unix listener stop: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("root listener did not terminate after cancel")
		}
	})
	return path, cancel
}

// Exercise the actual bounded listener without granting an unprivileged
// test fixture the root identity that the production client requires.
func scopedSocketTestCall(t *testing.T, path, raw string) NativePeerRootResponse {
	t.Helper()
	conn, err := net.DialTimeout("unix", path, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = conn.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err = conn.(*net.UnixConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	var out NativePeerRootResponse
	if err = json.NewDecoder(conn).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestS4B2RootSocketPeerCredentialsAndOnlyOriginalTuple(t *testing.T) {
	var invoked atomic.Int32
	id := strings.Repeat("a", 32)
	path, _ := s4b2RootSocketFixture(t, uint32(os.Getuid()),
		func(_ context.Context, req NativePeerRootRequest) (NativePeerRootResponse, error) {
			invoked.Add(1)
			if req.OperationID != id {
				t.Error("root request original ID changed")
			}
			status := "DISPATCH"
			if req.ReconcileApproved {
				status = "RECOVERY"
			}
			return NativePeerRootResponse{Status: status}, nil
		})
	for _, recovery := range []bool{false, true} {
		raw, err := json.Marshal(NativePeerRootRequest{OperationID: id, ReconcileApproved: recovery})
		if err != nil {
			t.Fatal(err)
		}
		want := "DISPATCH"
		if recovery {
			want = "RECOVERY"
		}
		if got := scopedSocketTestCall(t, path, string(raw)); got.Status != want {
			t.Fatal(got)
		}
	}
	if invoked.Load() != 2 {
		t.Fatal("unexpected number of root worker executions")
	}
	t.Log("S4_B2_ROOT_SOCKET_UID_AND_EXACT_ORIGINAL_ONLY=PASS")
}

func TestS4B2RootSocketRejectsWrongUIDAndExtraFields(t *testing.T) {
	var invoked atomic.Int32
	h := func(_ context.Context, req NativePeerRootRequest) (NativePeerRootResponse, error) {
		invoked.Add(1)
		return NativePeerRootResponse{Status: "VERIFIED"}, nil
	}
	id := strings.Repeat("a", 32)
	base := `{"operation_id":"` + id + `"}`
	wrongPath, _ := s4b2RootSocketFixture(t, uint32(os.Getuid())+1, h)
	// Credentials are checked before reading. Do not race a request write
	// against the listener closing a refused connection.
	wrong, err := net.DialTimeout("unix", wrongPath, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = wrong.SetReadDeadline(time.Now().Add(3 * time.Second))
	var denied NativePeerRootResponse
	err = json.NewDecoder(wrong).Decode(&denied)
	_ = wrong.Close()
	if err != nil || denied.Status != "DENIED" {
		t.Fatal("foreign peer UID admitted", denied, err)
	}
	path, _ := s4b2RootSocketFixture(t, uint32(os.Getuid()), h)
	for _, raw := range []string{
		`{"operation_id":"../escape"}`,
		base + base,
		`{"operation_id":"` + id + `","project":"foreign"}`,
		`{"operation_id":"` + id + `","plan_sha256":"` + strings.Repeat("b", 64) + `"}`,
		`{"operation_id":"` + id + `","reconcile":true}`,
		`{"operation_id":"` + id + `","retirement_review":true}`,
		`{"operation_id":"` + id + `","retirement_preview":true}`,
	} {
		if got := scopedSocketTestCall(t, path, raw); got.Status != "DENIED" {
			t.Fatalf("unsafe wire payload accepted: %s %+v", raw, got)
		}
	}
	if invoked.Load() != 0 {
		t.Fatal("unexpected root action on invalid wire protocol", invoked.Load())
	}
	t.Log("S4_B2_ROOT_SOCKET_FOREIGN_UID_AND_UNBOUNDED_WIRE_REFUSED=PASS")
}

// A killed root helper can strand its Unix socket. Restart is safe only
// when the exact socket is dead, has unchanged ownership/mode and was never
// replaced; the immutable UNKNOWN journal remains untouched.
func TestS4B2RootSocketCrashRestartOnlyExactStaleInode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper.sock")
	uid, gid := uint32(os.Getuid()), uint32(os.Getgid())
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid); err != nil {
		t.Fatalf("fresh approved helper refused: %v", err)
	}
	listen := func() *net.UnixListener {
		t.Helper()
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		if err := os.Chmod(path, 0660); err != nil {
			t.Fatal(err)
		}
		return ln
	}
	ln := listen()
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid); err == nil {
		t.Fatal("live listener was displaced")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid); err != nil {
		t.Fatalf("stale listener not recoverable: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("stale inode not removed: %v", err)
	}
	ln = listen()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid+1); err == nil {
		t.Fatal("foreign group socket removed")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid); err == nil {
		t.Fatal("wrong-mode socket removed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("foreign"), 0660); err != nil {
		t.Fatal(err)
	}
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid); err == nil {
		t.Fatal("foreign regular file removed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("foreign", path); err != nil {
		t.Fatal(err)
	}
	if err := nativePeerRootReclaimStaleSocket(path, uid, gid); err == nil {
		t.Fatal("symlink was replaced")
	}
	if dest, err := os.Readlink(path); err != nil || dest != "foreign" {
		t.Fatalf("foreign symlink altered: %q %v", dest, err)
	}
	t.Log("S4_B2_ROOT_SOCKET_CRASH_RESTART_STALE_ONLY_LIVE_FOREIGN_DENIED=PASS")
}

func TestScopedRootClientRequiresKernelRootPeer(t *testing.T) {
	var invoked atomic.Int32
	req := NativePeerRootRequest{OperationID: strings.Repeat("a", 32), ReconcileApproved: true}
	path, _ := s4b2RootSocketFixture(t, uint32(os.Getuid()), func(_ context.Context, got NativePeerRootRequest) (NativePeerRootResponse, error) {
		invoked.Add(1)
		if got != req {
			t.Error("request changed", got)
		}
		return NativePeerRootResponse{Status: "COMPLETE_VERIFIED"}, nil
	})
	res, err := nativeScopedRootCallAt(t.Context(), path, req)
	if os.Getuid() == 0 {
		if err != nil || res.Status != "COMPLETE_VERIFIED" || invoked.Load() != 1 {
			t.Fatalf("root readonly socket failed: %+v %v", res, err)
		}
	} else if err == nil || invoked.Load() != 0 {
		t.Fatal("nonroot socket was trusted as root witness")
	}
}

func TestPR211RootReviewedPlanWire(t *testing.T) {
	id := strings.Repeat("a", 32)
	actor := strings.Repeat("b", 32)
	token := strings.Repeat("c", 32)
	var calls atomic.Int32
	path, _ := s4b2RootSocketFixture(t, uint32(os.Getuid()), func(_ context.Context, r NativePeerRootRequest) (NativePeerRootResponse, error) {
		calls.Add(1)
		return NativePeerRootResponse{Status: "REVIEW_OBSERVED"}, nil
	})
	for _, r := range []NativePeerRootRequest{
		{ReviewMode: "project_repair_plan", ActorID: actor, TokenID: token},
		{OperationID: id, ReviewMode: "discard_create_plan", ActorID: actor, TokenID: token},
	} {
		b, _ := json.Marshal(r)
		if out := scopedSocketTestCall(t, path, string(b)); out.Status != "REVIEW_OBSERVED" {
			t.Fatal(out)
		}
		if scopedLifecycleRequestKind(r, "box_create", "VERIFYING") != "" {
			t.Fatal("review also authorizes dispatch")
		}
	}
	for _, r := range []NativePeerRootRequest{
		{OperationID: id, ReviewMode: "project_repair_plan", ActorID: actor, TokenID: token},
		{ReviewMode: "discard_create_plan", ActorID: actor, TokenID: token},
		{OperationID: id, ReviewMode: "discard_create_plan", ActorID: actor},
		{OperationID: id, ReviewMode: "discard_create_plan", ActorID: actor, TokenID: token, ReconcileApproved: true},
		{OperationID: id, ActorID: actor, TokenID: token},
		{OperationID: id, ReviewMode: "discard_create_apply", ActorID: actor, TokenID: token},
	} {
		b, _ := json.Marshal(r)
		if out := scopedSocketTestCall(t, path, string(b)); out.Status != "DENIED" {
			t.Fatal("invalid tuple accepted", out)
		}
	}
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestPR211ReviewedDiscardApplyWireAdmissionShape(t *testing.T) {
	r := NativePeerRootRequest{OperationID: strings.Repeat("a", 32), RecoveryID: strings.Repeat("b", 32), ActorID: strings.Repeat("c", 32), TokenID: strings.Repeat("d", 32), ReviewMode: "discard_create_apply", ReviewSHA256: strings.Repeat("e", 64), Key: "pr211-exact-reviewed-discard-key"}
	if e := nativePeerRootValidateRequest(r); e != nil {
		t.Fatal(e)
	}
	if scopedLifecycleRequestKind(r, "box_create", "VERIFYING") != "" {
		t.Fatal("reviewed discard gained original dispatch authority")
	}
	for _, bad := range []NativePeerRootRequest{
		func() NativePeerRootRequest { x := r; x.RecoveryID = x.OperationID; return x }(),
		func() NativePeerRootRequest { x := r; x.ReviewSHA256 = ""; return x }(),
		func() NativePeerRootRequest { x := r; x.Key = ""; return x }(),
		func() NativePeerRootRequest { x := r; x.ReconcileApproved = true; return x }(),
		func() NativePeerRootRequest { x := r; x.ReviewMode = "discard_create_plan"; return x }(),
		func() NativePeerRootRequest { x := r; x.ReviewMode = ""; return x }(),
	} {
		if nativePeerRootValidateRequest(bad) == nil {
			t.Fatalf("invalid reviewed effect tuple accepted: %+v", bad)
		}
	}
}

func TestPR211ReviewedProjectRepairWire(t *testing.T) {
	r := NativePeerRootRequest{RecoveryID: strings.Repeat("a", 32), ActorID: strings.Repeat("b", 32), TokenID: strings.Repeat("c", 32), ReviewMode: "project_repair_apply", ReviewSHA256: strings.Repeat("d", 64), Key: "pr211-project-policy-review-key"}
	if e := nativePeerRootValidateRequest(r); e != nil {
		t.Fatal(e)
	}
	if scopedLifecycleRequestKind(r, "box_create", "VERIFYING") != "" {
		t.Fatal("Project repair authorized native lifecycle")
	}
	for _, bad := range []NativePeerRootRequest{
		func() NativePeerRootRequest { x := r; x.OperationID = strings.Repeat("e", 32); return x }(),
		func() NativePeerRootRequest { x := r; x.RecoveryID = ""; return x }(),
		func() NativePeerRootRequest { x := r; x.ReviewSHA256 = ""; return x }(),
		func() NativePeerRootRequest { x := r; x.Key = ""; return x }(),
		func() NativePeerRootRequest { x := r; x.ReconcileApproved = true; return x }(),
		func() NativePeerRootRequest { x := r; x.ReviewMode = "project_repair_plan"; return x }(),
	} {
		if nativePeerRootValidateRequest(bad) == nil {
			t.Fatalf("invalid Project review accepted: %+v", bad)
		}
	}
}
