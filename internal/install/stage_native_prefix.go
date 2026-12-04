package install

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/peerscope"
)

type stageNativePrefix struct {
	Step, Digest, Resume   string
	Origin                 nativePeerFreshJournalRecord
	Plan                   NativePeerGuardPlan
	Pre                    scopedRetirementPreimage
	Client                 incus.InstanceServer
	ProjectTag, ProfileTag string
}

func stageNativeOrigin(local Plan) (nativePeerFreshJournalRecord, NativePeerGuardPlan, error) {
	if !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "guard-verified.json")) {
		return nativePeerFreshVerifiedPlan()
	}
	var r nativePeerFreshJournalRecord
	var p NativePeerGuardPlan
	d, err := nativePeerFreshJournalOpenAt(nativePeerFreshJournalDir, 0)
	if err != nil {
		return r, p, err
	}
	defer d.Close()
	if stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "intent.json")) {
		var i freshStageIntent
		raw, _, e := stageFile(filepath.Join(nativePeerFreshJournalDir, freshStageIntentName), 0, 0600, 65536)
		if e != nil || json.Unmarshal(raw, &i) != nil {
			return r, p, errors.New("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
		}
		if _, _, e = readFreshStageIntent(local, i.Origin); e != nil {
			return r, p, e
		}
		r = i.Origin
	} else {
		r, err = nativePeerFreshJournalRead(d, "DISPATCH_UNKNOWN")
	}
	if err != nil {
		return r, p, err
	}
	h, err := migrationHostDigest()
	if err != nil || h != r.HostSHA256 {
		return r, p, errors.New("STAGE_NATIVE_HOST_CHANGED")
	}
	p, err = nativePeerFreshPlanFromRecord(r)
	return r, p, err
}

// An ordered prefix is admissible only when every observed object is exactly
// the original preimage or the original intended postimage. Never infer
// progress from the existence of an object alone.
func stageQuarantineNext(pre scopedRetirementPreimage, project api.ProjectPut, profile api.ProfilePut, aclPresent bool) (string, error) {
	pb, pa := reflect.DeepEqual(project, pre.BeforeProject), reflect.DeepEqual(project, pre.AfterProject)
	fb, fa := reflect.DeepEqual(profile, pre.BeforeProfile), reflect.DeepEqual(profile, pre.AfterProfile)
	switch {
	case !aclPresent && pb && fb:
		return "native_quarantine_acl", nil
	case aclPresent && pb && !pa && fb:
		return "native_project", nil
	case aclPresent && pa && fb:
		return "native_profile", nil
	case aclPresent && pa && fa:
		return "quarantine_receipt", nil
	default:
		return "", errors.New("STAGE_NATIVE_PREFIX_CONFLICT")
	}
}

func stageNativePrefixReview(ctx context.Context, local Plan) (stageNativePrefix, error) {
	var s stageNativePrefix
	refuse := func(code string) (stageNativePrefix, error) { return s, errors.New(code) }
	project := local.Project
	r, plan, err := stageNativeOrigin(local)
	if err != nil || r.Project != project {
		return refuse("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
	}
	s.Origin, s.Plan = r, plan
	if nativePeerFreshPathsAbsentExceptJournal(os.Lstat, true) != nil {
		return refuse("STAGE_NATIVE_PREFIX_LOCAL_CONFLICT")
	}
	// All accepted prefixes have the immutable candidate binding and original
	// guard intent; no later, corrupt, or unknown root artifacts are adopted.
	expected := map[string]bool{freshStageIntentName: true}
	hasIntent := !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "intent.json"))
	if hasIntent {
		expected["intent.json"] = true
	}
	guardReceipt := r.Status == "INITIAL_GUARD_VERIFIED"
	if guardReceipt {
		expected["guard-verified.json"] = true
	}
	qIntent := !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "quarantine-intent.json"))
	qPre := !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, scopedRetirementPreimageName))
	if (!hasIntent && (guardReceipt || qIntent)) || (!guardReceipt && qIntent) || (qPre && !qIntent) || !stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "quarantine-verified.json")) {
		return refuse("STAGE_NATIVE_PREFIX_HISTORY_CONFLICT")
	}
	if qIntent {
		if stagePendingQuarantineIntent(nativePeerFreshJournalDir, 0, r) != nil {
			return refuse("STAGE_QUARANTINE_INTENT_UNVERIFIED")
		}
		expected["quarantine-intent.json"] = true
	}
	if qPre {
		expected[scopedRetirementPreimageName] = true
	}
	entries, err := os.ReadDir(nativePeerFreshJournalDir)
	if err != nil || len(entries) != len(expected) {
		return refuse("STAGE_ROOT_HISTORY_UNVERIFIED")
	}
	var files []stageFileWitness
	for _, e := range entries {
		if !expected[e.Name()] {
			return refuse("STAGE_ROOT_HISTORY_UNVERIFIED")
		}
		_, w, e2 := stageFile(filepath.Join(nativePeerFreshJournalDir, e.Name()), 0, 0600, 262144)
		if e2 != nil || w.GID != 0 {
			return refuse("STAGE_ROOT_HISTORY_UNVERIFIED")
		}
		files = append(files, w)
	}
	runtime := diagnosticSystemd(ctx, "incus.service", "LoadState", "ActiveState", "MainPID")
	if runtime["LoadState"] != "loaded" || runtime["ActiveState"] != "active" || runtime["MainPID"] == "" || runtime["MainPID"] == "0" {
		return refuse("STAGE_INCUS_RUNTIME_UNVERIFIED")
	}
	c, err := prepareClient(ctx)
	if err != nil {
		return refuse("STAGE_NATIVE_UNAVAILABLE")
	}
	c = c.UseProject("default")
	own := c.UseProject(project)
	s.Client = c
	ops, err := own.GetOperations()
	if err != nil {
		return refuse("STAGE_NATIVE_OPERATIONS_UNVERIFIED")
	}
	for _, op := range ops {
		if !op.StatusCode.IsFinal() {
			return refuse("STAGE_NATIVE_OPERATIONS_ACTIVE")
		}
	}
	present, err := nativePeerFreshTableLive(ctx, plan)
	if err != nil {
		return refuse("STAGE_NATIVE_GUARD_UNVERIFIED")
	}
	if present && NativePeerGuardKernelReadback(ctx, plan) != nil {
		return refuse("STAGE_NATIVE_GUARD_OR_SCOPE_DRIFT")
	}
	if !hasIntent && present {
		return refuse("STAGE_NATIVE_EFFECT_WITHOUT_INTENT")
	}

	// Before any quarantine mutation, the entire original native digest
	// must still match. In particular absence is a successful inventory,
	// not a failed lookup or an assumption about an UNKNOWN request.
	var snapshot nativePeerFreshEvidence
	var scopeWitness any
	var v6Witness string
	if !qPre {
		snapshot, err = nativePeerFreshRootSnapshot(ctx)
		if err != nil || snapshot.NativeSHA256 != r.NativeSHA256 || snapshot.Guard != plan {
			return refuse("STAGE_NATIVE_PREIMAGE_DRIFT")
		}
		switch {
		case !hasIntent:
			s.Step = "native_guard_intent"
		case !present && !guardReceipt:
			s.Step = "native_guard"
		case !guardReceipt:
			s.Step = "guard_receipt"
		case !qIntent:
			s.Step = "native_quarantine_intent"
		default:
			s.Step = "native_quarantine_preimage"
		}
	}
	pf, ft, err := own.GetProfile("default")
	if err != nil || pf == nil || pf.Name != "default" || ft == "" || len(pf.UsedBy) != 0 {
		return refuse("STAGE_NATIVE_PROFILE_UNVERIFIED")
	}
	pr, pt, err := own.GetProject(project)
	if err != nil || pr == nil || pr.Name != project || pt == "" || !scopedProjectScopeMatches(pr.Config, r.Bridge) {
		return refuse("STAGE_NATIVE_PROJECT_UNVERIFIED")
	}
	nw, nt, err := c.GetNetwork(r.Bridge)
	if err != nil || nw == nil || nw.Name != r.Bridge || nt == "" || !nw.Managed || nw.Type != "bridge" || nw.Status != "Created" || nativePeerBridgeConsumersOwned(nw.UsedBy, project, nil) != nil {
		return refuse("STAGE_NATIVE_BRIDGE_UNVERIFIED")
	}
	owned, _, err := nativeScopedInstances(c, project, nw)
	if err != nil || len(owned) != 0 || nativePeerBridgeKernelNoLivePorts(ctx, r.Bridge) != nil {
		return refuse("STAGE_NATIVE_PROJECT_NOT_EMPTY")
	}
	names, err := c.GetNetworkACLNames()
	if err != nil {
		return refuse("STAGE_NATIVE_ACL_INVENTORY_UNVERIFIED")
	}
	names, err = scopedReservedACLNames(names)
	if err != nil || len(names) > 1 || len(names) == 1 && names[0] != peerscope.QuarantineACL {
		return refuse("STAGE_NATIVE_ACL_INVENTORY_CONFLICT")
	}
	acl, at, err := c.GetNetworkACL(peerscope.QuarantineACL)
	aclPresent := err == nil
	if (!aclPresent && !api.StatusErrorCheck(err, http.StatusNotFound)) || aclPresent != (len(names) == 1) {
		return refuse("STAGE_NATIVE_ACL_UNVERIFIED")
	}
	s.ProjectTag, s.ProfileTag = pt, ft
	if qPre {
		if !aclPresent {
			snapshot, err = nativePeerFreshRootSnapshot(ctx)
			if err != nil || snapshot.NativeSHA256 != r.NativeSHA256 || snapshot.Guard != plan {
				return refuse("STAGE_NATIVE_PREIMAGE_DRIFT")
			}
		}
		s.Pre, err = scopedPreimageReadValidated(r, scopedRetirementPreimageValid)
		if err != nil || !reflect.DeepEqual(nw.Writable(), s.Pre.Bridge) {
			return refuse("STAGE_NATIVE_PREIMAGE_UNVERIFIED")
		}
		if aclPresent {
			if acl == nil || at == "" || acl.Project != "default" || !reflect.DeepEqual(acl.Writable(), s.Pre.Quarantine.NetworkACLPut) {
				return refuse("STAGE_NATIVE_ACL_DRIFT")
			}
			attached := reflect.DeepEqual(pf.Writable(), s.Pre.AfterProfile)
			if (!attached && len(acl.UsedBy) != 0) || (attached && (len(acl.UsedBy) != 1 || !nativePeerGuardOwnedURL(acl.UsedBy[0], "profiles", "default", project))) {
				return refuse("STAGE_NATIVE_ACL_CONSUMERS_DRIFT")
			}
		}
		s.Step, err = stageQuarantineNext(s.Pre, pr.Writable(), pf.Writable(), aclPresent)
		if err != nil {
			return s, err
		}
		if s.Step == "quarantine_receipt" {
			// Use the existing full postimage observer and receipt settlement.
			s.Digest, err = stageRecoveryNativeWithGuard(ctx, project, true, !present)
			if !present {
				s.Step, s.Resume = "native_guard_restore", s.Step
			}
			return s, err
		}
		scope, e := inspectScopedIPv4(ctx, c, project, r.Bridge, false)
		if e != nil || !freshIPv4Disjoint(scope.Prefix, scope.Blocked) {
			return refuse("STAGE_NATIVE_SCOPE_DRIFT")
		}
		scopeWitness = scope
		if v6Witness, e = nativePeerFreshIPv6Snapshot(ctx, c, r.Bridge, r.IPv6CIDR); e != nil {
			return refuse("STAGE_NATIVE_SCOPE_DRIFT")
		}
	} else {
		if aclPresent {
			return refuse("STAGE_NATIVE_ACL_UNEXPECTED")
		}
		if s.Step == "native_quarantine_preimage" {
			a, e := nativePeerFreshQuarantinePolicy(r, nw)
			if e != nil {
				return s, e
			}
			origin := r
			origin.Status = "QUARANTINE_DISPATCH_UNKNOWN"
			target := NativePrepareTarget{Project: project, Pool: pf.Devices["root"]["pool"], Network: r.Bridge, ACL: peerscope.QuarantineACL}
			desired := nativePrepareProfile(target, pf.Writable())
			desired.Devices["eth0"]["security.acls.default.egress.action"] = "reject"
			s.Pre = scopedRetirementPreimage{Schema: 1, Origin: origin, BeforeProject: pr.Writable(), BeforeProfile: pf.Writable(), AfterProject: nativePrepareProject(pr.Writable()), AfterProfile: desired, Bridge: nw.Writable(), Quarantine: a}
			if !scopedRetirementPreimageValid(s.Pre, r) {
				return refuse("STAGE_NATIVE_PREIMAGE_UNVERIFIED")
			}
		}
	}
	for _, w := range files {
		_, again, e := stageFile(w.Path, 0, 0600, 262144)
		if e != nil || again != w {
			return refuse("STAGE_ROOT_HISTORY_CHANGED")
		}
	}
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	if guardReceipt && !present {
		s.Step, s.Resume = "native_guard_restore", s.Step
	}
	s.Digest = nativePrepareStateDigest("stage-native-prefix-v2", s.Step, s.Resume, r, files, runtime, present, snapshot, scopeWitness, v6Witness, pr, pt, pf, ft, nw, nt, acl, at, s.Pre)
	return s, nil
}

func stageApplyNativePrefix(ctx context.Context, p Plan, r StageRecoveryReview) (StageRecoveryReview, error) {
	pending := stageRecoveryAbsent(filepath.Join(nativePeerFreshJournalDir, "quarantine-verified.json"))
	s, e := stageNativeReview(ctx, p, pending)
	if e != nil || s.Digest != r.NativeSHA256 || s.Step != r.MissingArtifacts[0] || ctx.Err() != nil {
		return r, errors.New("STAGE_NATIVE_PREFIX_REVIEW_CHANGED")
	}
	publish := func(status string) error {
		origin := s.Origin
		origin.Status = status
		data, e := json.Marshal(origin)
		if e != nil {
			return e
		}
		return stageRecoveryPublishMode(filepath.Join(nativePeerFreshJournalDir, nativePeerFreshJournalName(status)), append(data, '\n'), 0600)
	}
	switch s.Step {
	case "native_guard_intent":
		e = publish("DISPATCH_UNKNOWN")
	case "native_guard", "native_guard_restore":
		e = nativePeerFreshGuardInstall(ctx, s.Plan)
	case "guard_receipt":
		e = publish("INITIAL_GUARD_VERIFIED")
	case "native_quarantine_intent":
		e = publish("QUARANTINE_DISPATCH_UNKNOWN")
	case "native_quarantine_preimage":
		data, er := json.Marshal(s.Pre)
		if er != nil || len(data) > 262143 {
			return r, errors.New("STAGE_NATIVE_PREIMAGE_UNVERIFIED")
		}
		e = stageRecoveryPublishMode(filepath.Join(nativePeerFreshJournalDir, scopedRetirementPreimageName), append(data, '\n'), 0600)
	case "native_quarantine_acl":
		e = s.Client.CreateNetworkACL(s.Pre.Quarantine)
	case "native_project":
		e = s.Client.UseProject(p.Project).UpdateProject(p.Project, s.Pre.AfterProject, s.ProjectTag)
	case "native_profile":
		e = s.Client.UseProject(p.Project).UpdateProfile("default", s.Pre.AfterProfile, s.ProfileTag)
	default:
		return r, errors.New("STAGE_NATIVE_PREFIX_STEP_UNSUPPORTED")
	}
	if e != nil {
		return r, e
	}
	after := ReviewStageRecovery(ctx, p)
	advanced := stageNativePrefixAdvanced(s.Step, after.MissingArtifacts)
	if s.Step == "native_guard_restore" {
		if s.Resume != "" {
			advanced = len(after.MissingArtifacts) > 0 && after.MissingArtifacts[0] == s.Resume && reflect.DeepEqual(after.MissingArtifacts[1:], r.MissingArtifacts[1:])
		} else {
			advanced = reflect.DeepEqual(after.MissingArtifacts, r.MissingArtifacts[1:]) || (len(after.MissingArtifacts) == 0 && len(r.MissingArtifacts) == 1)
		}
	}
	if (after.State != "REVIEW_READY" && !(s.Step == "native_guard_restore" && s.Resume == "" && after.State == "STAGED")) || after.IntentSHA256 != r.IntentSHA256 || after.ManifestSHA256 != r.ManifestSHA256 || after.BinarySHA256 != r.BinarySHA256 || after.FilesSHA256 != r.FilesSHA256 || !advanced || after.ReviewSHA256 == r.ReviewSHA256 {
		return after, errors.New("STAGE_NATIVE_PREFIX_POSTCONDITION_UNVERIFIED")
	}
	return after, nil
}

// A successful apply must observe precisely the next ordered effect. Project
// can be an original no-op (BeforeProject equals AfterProject).
func stageNativePrefixAdvanced(before string, missing []string) bool {
	if len(missing) == 0 {
		return false
	}
	switch before {
	case "native_guard_intent":
		return missing[0] == "native_guard"
	case "native_guard":
		return missing[0] == "guard_receipt"
	case "guard_receipt":
		return missing[0] == "native_quarantine_intent"
	case "native_quarantine_intent":
		return missing[0] == "native_quarantine_preimage"
	case "native_quarantine_preimage":
		return missing[0] == "native_quarantine_acl"
	case "native_quarantine_acl":
		return missing[0] == "native_project" || missing[0] == "native_profile"
	case "native_project":
		return missing[0] == "native_profile"
	case "native_profile":
		return missing[0] == "quarantine_receipt"
	}
	return false
}

func stageGuardWitness(ctx context.Context, plan NativePeerGuardPlan, absent bool) error {
	if absent {
		return nativePeerFreshGuardAbsent(ctx, plan)
	}
	return NativePeerGuardKernelReadback(ctx, plan)
}

func stageNativeReview(ctx context.Context, p Plan, pending bool) (stageNativePrefix, error) {
	if pending {
		return stageNativePrefixReview(ctx, p)
	}
	var s stageNativePrefix
	r, plan, err := nativePeerFreshVerifiedPlan()
	if err != nil || r.Project != p.Project {
		return s, errors.New("STAGE_NATIVE_ORIGINAL_UNVERIFIED")
	}
	s.Origin, s.Plan = r, plan
	present, err := nativePeerFreshTableLive(ctx, plan)
	if err != nil {
		return s, err
	}
	s.Digest, err = stageRecoveryNativeWithGuard(ctx, p.Project, false, !present)
	if !present {
		s.Step = "native_guard_restore"
	}
	return s, err
}
