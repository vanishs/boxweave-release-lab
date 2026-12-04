package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
	"time"

	"github.com/vanishs/boxweave/internal/install"
	"github.com/vanishs/boxweave/internal/state"
)

type discardCreateWorkerRequest struct {
	Request state.RecoveryRequest
	Proof   state.DiscardCreateProof
}

func recoverDiscardCreateCLI(args []string) error {
	f := flag.NewFlagSet("recover --discard-create", flag.ContinueOnError)
	selected := f.Bool("discard-create", false, "explicitly abandon one UNKNOWN Create")
	plan := f.Bool("plan", false, "read-only discard review")
	guided := f.Bool("guided", false, "review and approve at local terminal")
	apply := f.Bool("apply", false, "apply or resume the exact discard original")
	project := f.String("project", "", "exact installed dedicated Project")
	id := f.String("operation", "", "exact UNKNOWN Create operation ID")
	confirm := f.String("confirm-review-sha256", "", "approved discard review digest")
	approved := f.Bool("approve-local", false, "explicit local root authorization")
	reviewer := f.String("reviewer", "local-root", "recorded local operator")
	key := f.String("recovery-key", "", "separate durable idempotency key")
	if e := f.Parse(args); e != nil {
		return e
	}
	if !*selected || os.Geteuid() != 0 || f.NArg() != 0 || (*plan && (*guided || *apply)) || (*guided && *apply) || !(*plan || *guided || *apply) || *id == "" {
		return errors.New("exact root-local discard-create plan, guided or apply required")
	}
	a, e := resolveDoctorScope(fixedRecoveryArgs(*project))
	if e != nil {
		return e
	}
	p := doctorInstallPlan(a)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	ctx, releaseLocal, e := install.EnterLocalReviewedRecovery(ctx, p)
	if e != nil {
		return e
	}
	defer releaseLocal()
	if *plan || *guided {
		if *approved || *confirm != "" {
			return state.ErrInvalid
		}
		r := install.ReviewDiscardCreate(ctx, p, *id)
		if *plan {
			if e = json.NewEncoder(os.Stdout).Encode(r); e != nil {
				return e
			}
			if r.State != "REVIEW_READY" {
				return errors.New("discard review blocked")
			}
			return nil
		}
		if e = json.NewEncoder(os.Stderr).Encode(r); e != nil {
			return e
		}
		if r.State != "REVIEW_READY" {
			return errors.New("discard review blocked")
		}
		if *key == "" {
			*key = "discard-" + r.ReviewSHA256
		}
		tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if e != nil {
			return e
		}
		defer tty.Close()
		fmt.Fprintf(tty, "Discard permanently abandons this requested Box; a present instance will be deleted. Save review and recovery key %s. Type RECOVER %s to approve: ", *key, r.ReviewSHA256)
		if e = readGuidedApproval(tty, r.ReviewSHA256); e != nil {
			return e
		}
		*confirm = r.ReviewSHA256
	} else if !*approved || *confirm == "" || *key == "" {
		return errors.New("discard requires explicit root approval, exact review and recovery key")
	}
	r := state.RecoveryRequest{Layer: a.Project, OriginalID: *id, LocalReviewer: *reviewer, Key: *key, DiscardReviewSHA256: *confirm}
	if e = state.ValidateDiscardCreateRequest(r); e != nil {
		return e
	}
	release, e := acquireMaintenanceLock()
	if e != nil {
		return e
	}
	defer release()
	rec, e := install.ApplyDiscardCreate(ctx, p, r, func(proof state.DiscardCreateProof) (state.RecoveryRecord, error) {
		return spawnDiscardCreateWorker(ctx, p, discardCreateWorkerRequest{Request: r, Proof: proof})
	})
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(rec)
}

func spawnDiscardCreateWorker(ctx context.Context, p install.Plan, q discardCreateWorkerRequest) (state.RecoveryRecord, error) {
	var out state.RecoveryRecord
	uid, gid, e := install.ServiceIdentity(p)
	if e != nil || uid <= 0 || q.Request.Layer != "user-"+strconv.Itoa(uid) {
		return out, state.ErrInvalid
	}
	g, e := user.LookupGroup("incus")
	if e != nil {
		return out, e
	}
	ig, e := strconv.ParseUint(g.Gid, 10, 32)
	if e != nil || ig == 0 {
		return out, state.ErrInvalid
	}
	pair, e := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if e != nil {
		return out, e
	}
	parent := os.NewFile(uintptr(pair[0]), "discard-root")
	child := os.NewFile(uintptr(pair[1]), "discard-child")
	defer parent.Close()
	defer child.Close()
	cmd := exec.CommandContext(ctx, "/proc/self/exe", "recover-discard-create-worker")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: recoveryGroups(uint32(gid), uint32(ig))}}
	cmd.ExtraFiles = []*os.File{child}
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/home/boxweave", "XDG_CONFIG_HOME=/home/boxweave/.config", "LANG=C"}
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
	e = decodeReviewedInput(stdout, &out)
	if e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return out, e
	}
	if e = cmd.Wait(); e != nil {
		return out, e
	}
	if out.OriginalID != q.Request.OriginalID || out.Disposition != "DISCARDED" {
		return state.RecoveryRecord{}, state.ErrConflict
	}
	return out, nil
}

func discardCreateWorker() error {
	if os.Geteuid() == 0 {
		return state.ErrInvalid
	}
	peer, e := syscall.GetsockoptUcred(3, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	if e != nil || peer.Uid != 0 || peer.Pid <= 0 {
		return errors.New("root-reviewed Unix socket peer required")
	}
	f := os.NewFile(3, "discard-create-reviewed")
	if f == nil {
		return state.ErrInvalid
	}
	defer f.Close()
	var q discardCreateWorkerRequest
	if e = decodeReviewedInput(f, &q); e != nil {
		return e
	}
	project := "user-" + strconv.Itoa(os.Geteuid())
	a := fixedRecoveryArgs(project)
	uid, _, e := install.ServiceIdentity(doctorInstallPlan(a))
	if e != nil || uid != os.Geteuid() || q.Request.Layer != project || q.Proof.Project != project || state.ValidateDiscardCreateRequest(q.Request) != nil {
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
	rec, e := db.CommitDiscardCreate(ctx, q.Request, q.Proof)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(rec)
}
