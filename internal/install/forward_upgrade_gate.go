package install

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const forwardGatePath = "/run/lock/boxweave-forward-v1.lock"
const forwardFencePath = "/var/lib/boxweave-forward-upgrade-v1.json"
const forwardCandidatePath = "/var/lib/boxweave-forward-candidate-v1"

var errForwardBusy = errors.New("FORWARD_UPGRADE_IN_PROGRESS: review upgrade-status and resume exact original")

func CheckForwardFence() error {
	if _, err := os.Lstat(forwardFencePath); !errors.Is(err, os.ErrNotExist) {
		return errForwardBusy
	}
	return nil
}

func openForwardGate(write bool) (*os.File, error) {
	flags := unix.O_RDONLY
	if write {
		flags = unix.O_RDWR
	}
	fd, err := unix.Open(forwardGatePath, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), forwardGatePath)
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG ||
		st.Mode&0777 != 0644 || st.Uid != 0 || st.Nlink != 1 {
		f.Close()
		return nil, errors.New("UPGRADE_UNTRUSTED_COORDINATION_INODE")
	}
	return f, nil
}

func ensureForwardGate() error {
	if os.Geteuid() != 0 {
		return errors.New("local root required for forward gate")
	}
	fd, err := unix.Open(forwardGatePath, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0644)
	if err == nil {
		if err = unix.Fchmod(fd, 0644); err == nil {
			err = unix.Fsync(fd)
		}
		_ = unix.Close(fd)
		if err != nil {
			return err
		}
	} else if !errors.Is(err, unix.EEXIST) {
		return err
	}
	f, err := openForwardGate(false)
	if err == nil {
		err = f.Close()
	}
	return err
}

// Every installed state/native writer (including private CLI workers and
// the separate Root lifecycle process) holds a shared lifetime flock. The
// coordinator takes its exclusive counterpart only after stopping services.
// A separate OFD byte lock covers HTTP requests and periodic retention work;
// it can drain those requests while the service lifetime lock is still held.
func AcquireForwardCommand(command string) (func(), error) {
	// A verified no-grant degraded boot is permission for Incus startup,
	// not BoxWeave mutation admission or an upgrade/recovery approval.
	switch command {
	case "build-info", "doctor", "doctor-native-worker", "native-scoped-guard-boot", "upgrade-status":
	default:
		if err := CheckScopedGuardDegraded(); err != nil {
			return nil, err
		}
	}
	noop := func() {}
	switch command {
	case "build-info", "doctor", "doctor-native-worker", "native-scoped-guard-boot",
		"upgrade-plan", "upgrade-apply", "upgrade-resume", "upgrade-status", "upgrade-cancel-before-activation":
		return noop, nil
	}
	f, err := openForwardGate(false)
	if errors.Is(err, os.ErrNotExist) {
		if CheckForwardFence() != nil {
			return nil, errForwardBusy
		}
		exe, e := os.Readlink("/proc/self/exe")
		if e != nil || exe == "/usr/local/bin/boxweave" {
			return nil, errors.New("UPGRADE_COORDINATION_GATE_MISSING")
		}
		return noop, nil // developer/old-baseline observations, not upgrade authority.
	}
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, errForwardBusy
	}
	if CheckForwardFence() != nil {
		r, e := readForwardReceipt()
		if e != nil || r.Phase != "STARTING" && r.Phase != "COMPLETE" ||
			command != "serve" && command != "native-scoped-lifecycle-serve" {
			f.Close()
			return nil, errForwardBusy
		}
		exe, _ := os.Readlink("/proc/self/exe")
		h, e := sha("/proc/self/exe")
		if exe != "/usr/local/bin/boxweave" || e != nil || h != r.Review.Target.SHA256 {
			f.Close()
			return nil, errForwardBusy
		}
	}
	return func() { _ = f.Close() }, nil
}

func forwardRequestLock(f *os.File, write bool) error {
	kind := int16(unix.F_RDLCK)
	if write {
		kind = unix.F_WRLCK
	}
	return unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK,
		&unix.Flock_t{Type: kind, Whence: io.SeekStart, Start: 0, Len: 1})
}

// A reviewed remote handoff has already returned its durable receipt.
// Wait only for competing request-byte readers; never retry native work.
// The caller holds the existing maintenance lock, excluding upgrade writers.
func waitReviewedRequestGate(ctx context.Context, f *os.File) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := forwardRequestLock(f, true)
		if err == nil {
			return nil
		}
		if !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EACCES) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func AcquireForwardRequest() (func(), error) {
	if err := CheckScopedGuardDegraded(); err != nil {
		return nil, err
	}
	f, err := openForwardGate(false)
	if errors.Is(err, os.ErrNotExist) {
		exe, e := os.Readlink("/proc/self/exe")
		if e != nil || exe == "/usr/local/bin/boxweave" {
			return nil, errors.New("UPGRADE_COORDINATION_GATE_MISSING")
		}
		return func() {}, CheckForwardFence()
	}
	if err != nil {
		return nil, err
	}
	if err = forwardRequestLock(f, false); err != nil || CheckForwardFence() != nil {
		f.Close()
		return nil, errForwardBusy
	}
	return func() { _ = f.Close() }, nil
}

func ForwardStarting() bool {
	r, err := readForwardReceipt()
	return err == nil && (r.Phase == "STARTING" || r.Phase == "COMPLETE")
}

// Even an exact target executable may only start the fixed installed service
// while the original activation is fenced; no alternate DB or listener.
func CheckForwardStartingServe(db, project, socket, listener string) error {
	if CheckForwardFence() == nil {
		return nil
	}
	r, err := readForwardReceipt()
	if err != nil || !ForwardStarting() || db != "/var/lib/boxweave/ledger.sqlite" ||
		project != r.Review.Project || socket != "/var/lib/incus/unix.socket.user" ||
		listener != "127.0.0.1:18650" {
		return errForwardBusy
	}
	return nil
}
