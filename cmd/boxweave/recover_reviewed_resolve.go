package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/state"
)

func recoverReviewedResolveCLI(args []string) error {
	f := flag.NewFlagSet("recover --reviewed-resolve", flag.ContinueOnError)
	selectMode := f.Bool("reviewed-resolve", false, "settle exact interrupted MCP review, without native dispatch")
	plan := f.Bool("plan", false, "observe local resolution")
	apply := f.Bool("apply", false, "commit exact local review")
	project := f.String("project", "", "exact installed Project")
	id := f.String("operation", "", "reviewed recovery receipt ID, not original Create")
	reviewer := f.String("reviewer", "local-root", "local audit attribution")
	confirm := f.String("confirm-review-sha256", "", "exact local resolution digest")
	approved := f.Bool("approve-local", false, "explicit local approval")
	if e := f.Parse(args); e != nil {
		return e
	}
	if os.Geteuid() != 0 || !*selectMode || *plan == *apply || f.NArg() != 0 || *id == "" || (*plan && (*approved || *confirm != "")) || (*apply && (!*approved || *confirm == "")) {
		return state.ErrInvalid
	}
	a, e := resolveDoctorScope(fixedRecoveryArgs(*project))
	if e != nil {
		return e
	}
	p := doctorInstallPlan(a)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	release, e := acquireMaintenanceLock()
	if e != nil {
		return e
	}
	defer release()
	ctx, releaseLocal, e := install.EnterLocalReviewedRecovery(ctx, p)
	if e != nil {
		return e
	}
	defer releaseLocal()
	if *plan {
		r := install.ReviewLocalReviewedResolution(ctx, p, *id)
		if e = json.NewEncoder(os.Stdout).Encode(r); e != nil {
			return e
		}
		if r.State != "REVIEW_READY" {
			return errors.New("local resolution blocked")
		}
		return nil
	}
	rec, e := install.ApplyLocalReviewedResolution(ctx, p, *id, *reviewer, *confirm, func(q state.LocalReviewedSettlement) (state.Receipt, error) {
		return spawnReviewedResolveWorker(ctx, p, q)
	})
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(rec)
}

func spawnReviewedResolveWorker(ctx context.Context, p install.Plan, q state.LocalReviewedSettlement) (state.Receipt, error) {
	var out state.Receipt
	uid, gid, e := install.ServiceIdentity(p)
	if e != nil || uid <= 0 || q.Target.Project != "user-"+strconv.Itoa(uid) {
		return out, state.ErrInvalid
	}
	pair, e := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if e != nil {
		return out, e
	}
	parent := os.NewFile(uintptr(pair[0]), "reviewed-resolve-root")
	child := os.NewFile(uintptr(pair[1]), "reviewed-resolve-child")
	defer parent.Close()
	defer child.Close()
	cmd := exec.CommandContext(ctx, "/proc/self/exe", "recover-reviewed-resolve-worker")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{uint32(gid)}}}
	cmd.ExtraFiles = []*os.File{child}
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/home/boxweave", "LANG=C"}
	cmd.Stderr = os.Stderr
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return out, e
	}
	if e = cmd.Start(); e != nil {
		return out, e
	}
	child.Close()
	if e = json.NewEncoder(parent).Encode(q); e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return out, e
	}
	_ = syscall.Shutdown(pair[0], syscall.SHUT_WR)
	if e = decodeReviewedInput(stdout, &out); e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return out, e
	}
	if e = cmd.Wait(); e != nil {
		return out, e
	}
	if out.ID != q.Target.ID || out.TrackingID != q.Target.TrackingID {
		return state.Receipt{}, state.ErrConflict
	}
	return out, nil
}

func reviewedResolveWorker() error {
	if os.Geteuid() == 0 {
		return state.ErrInvalid
	}
	peer, e := syscall.GetsockoptUcred(3, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	if e != nil || peer.Uid != 0 || peer.Pid <= 0 {
		return state.ErrInvalid
	}
	f := os.NewFile(3, "reviewed-resolution")
	if f == nil {
		return state.ErrInvalid
	}
	defer f.Close()
	var q state.LocalReviewedSettlement
	if e = decodeReviewedInput(f, &q); e != nil {
		return e
	}
	project := "user-" + strconv.Itoa(os.Geteuid())
	a := fixedRecoveryArgs(project)
	uid, _, e := install.ServiceIdentity(doctorInstallPlan(a))
	if e != nil || uid != os.Geteuid() || q.Target.Project != project {
		return state.ErrInvalid
	}
	if e = gcRecoveryFences(); e != nil {
		return e
	}
	if e = install.CheckForwardFence(); e != nil {
		return e
	}
	db, e := state.OpenExistingRecovery(a.DB)
	if e != nil {
		return e
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rec, e := db.CommitLocalReviewedSettlement(ctx, q)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(rec)
}
