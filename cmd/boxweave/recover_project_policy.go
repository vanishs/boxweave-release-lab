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

func recoverProjectPolicyCLI(args []string) error {
	f := flag.NewFlagSet("recover --project-repair", flag.ContinueOnError)
	selected := f.Bool("project-repair", false, "review current installed Project policy")
	plan := f.Bool("plan", false, "read-only review")
	guided := f.Bool("guided", false, "review and confirm at local terminal")
	apply := f.Bool("apply", false, "apply exact current reviewed preimage")
	project := f.String("project", "", "exact dedicated Project")
	prepareUpgrade := f.Bool("prepare-upgrade", false, "system-level historical capability migration using exact newer candidate, stopped controller only")
	source := f.String("source-binary", "", "absolute reviewed newer candidate")
	digest := f.String("expect-sha256", "", "exact newer candidate SHA256")
	confirm := f.String("confirm-review-sha256", "", "review digest")
	approved := f.Bool("approve-local", false, "explicit local root approval")
	if e := f.Parse(args); e != nil {
		return e
	}
	if !*selected || os.Geteuid() != 0 || f.NArg() != 0 || (*plan && (*guided || *apply)) || (*guided && *apply) || !(*plan || *guided || *apply) {
		return errors.New("exact root-local project-repair plan, guided or apply required")
	}
	a, e := resolveDoctorScope(fixedRecoveryArgs(*project))
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := doctorInstallPlan(a)
	if *prepareUpgrade {
		if *source == "" || *digest == "" {
			return errors.New("historical preparation requires exact newer candidate and SHA256")
		}
		p.SourceBinary = *source
		p.ExpectedDigest = *digest
	} else if *source != "" || *digest != "" {
		return errors.New("candidate flags require explicit --prepare-upgrade")
	}
	ctx, releaseLocal, e := install.EnterLocalReviewedRecovery(ctx, p)
	if e != nil {
		return e
	}
	defer releaseLocal()
	if *plan || *guided {
		if *approved || *confirm != "" {
			return errors.New("review mode does not accept approval flags")
		}
		r := install.ReviewProjectPolicy(ctx, p)
		if *plan {
			return json.NewEncoder(os.Stdout).Encode(r)
		}
		if e = json.NewEncoder(os.Stderr).Encode(r); e != nil {
			return e
		}
		if r.State == "MATCH" {
			return json.NewEncoder(os.Stdout).Encode(r)
		}
		if !r.Repairable {
			return errors.New("Project repair blocked; inspect review")
		}
		tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if e != nil {
			return e
		}
		defer tty.Close()
		fmt.Fprintf(tty, "Type RECOVER %s to approve the exact Project capability changes: ", r.ReviewSHA256)
		if e = readGuidedApproval(tty, r.ReviewSHA256); e != nil {
			return e
		}
		*confirm = r.ReviewSHA256
	} else if !*approved || *confirm == "" {
		return errors.New("Project repair requires explicit local approval and review digest")
	}
	release, e := acquireMaintenanceLock()
	if e != nil {
		return e
	}
	defer release()
	r, e := install.ApplyProjectPolicy(ctx, p, *confirm)
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		return err
	}
	return e
}
