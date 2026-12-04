package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/vanishs/boxweave/internal/install"
)

func recoverInstallStageCLI(args []string) error {
	f := flag.NewFlagSet("recover --install-stage", flag.ContinueOnError)
	selected := f.Bool("install-stage", false, "review interrupted fresh local Stage")
	plan := f.Bool("plan", false, "read-only review")
	guided := f.Bool("guided", false, "review and approve exact missing Stage artifacts")
	apply := f.Bool("apply", false, "publish only the reviewed missing Stage artifacts")
	project := f.String("project", "", "exact dedicated Project")
	source := f.String("source-binary", "", "absolute path to original exact candidate when installed binary is absent")
	confirm := f.String("confirm-review-sha256", "", "exact review digest")
	approved := f.Bool("approve-local", false, "explicit root-local approval")
	if err := f.Parse(args); err != nil {
		return err
	}
	if !*selected || os.Geteuid() != 0 || f.NArg() != 0 || (*plan && (*guided || *apply)) || (*guided && *apply) || !(*plan || *guided || *apply) {
		return errors.New("exact root-local install-stage plan, guided or apply required")
	}
	a, err := resolveDoctorScope(fixedRecoveryArgs(*project))
	if err != nil {
		return err
	}
	p := doctorInstallPlan(a)
	p.SourceBinary = *source
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if *plan || *guided {
		if *confirm != "" || *approved {
			return errors.New("review does not accept approval flags")
		}
		r := install.ReviewStageRecovery(ctx, p)
		if *plan || r.State != "REVIEW_READY" {
			if err = json.NewEncoder(os.Stdout).Encode(r); err != nil {
				return err
			}
			if r.State == "BLOCKED" {
				return errors.New("stage recovery blocked; inspect original evidence")
			}
			return nil
		}
		if err = json.NewEncoder(os.Stderr).Encode(r); err != nil {
			return err
		}
		tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if e != nil {
			return e
		}
		defer tty.Close()
		fmt.Fprintf(tty, "Type RECOVER %s to publish only the exact reviewed missing Stage artifacts: ", r.ReviewSHA256)
		if err = readGuidedApproval(tty, r.ReviewSHA256); err != nil {
			return err
		}
		*confirm = r.ReviewSHA256
		*approved = true
	}
	if !*approved || *confirm == "" {
		return errors.New("stage recovery requires explicit approval and review digest")
	}
	release, err := acquireMaintenanceLock()
	if err != nil {
		return err
	}
	defer release()
	r, err := install.ApplyStageRecovery(ctx, p, *confirm, *approved)
	if e := json.NewEncoder(os.Stdout).Encode(r); e != nil {
		return e
	}
	return err
}
