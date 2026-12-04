package install

import (
	"errors"
	"reflect"
	"testing"
)

func TestForwardStagePersistsOriginalBeforeCandidate(t *testing.T) {
	r := testForwardReceipt()
	raw := []byte("exact reviewed candidate")
	for _, tc := range []struct {
		name                              string
		present, persistFail, publishFail bool
		want                              []string
	}{
		{"normal", false, false, false, []string{"receipt", "candidate"}},
		{"receipt-failure", false, true, false, []string{"receipt"}},
		{"candidate-failure", false, false, true, []string{"receipt", "candidate"}},
		{"legacy-exact-orphan", true, false, false, []string{"receipt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var steps []string
			e := beginForwardStage(r, raw, tc.present, func(v ForwardUpgradeReceipt) error {
				steps = append(steps, "receipt")
				if !reflect.DeepEqual(v, r) {
					t.Fatal("original changed")
				}
				if tc.persistFail {
					return errors.New("receipt failure")
				}
				return nil
			}, func(b []byte) error {
				steps = append(steps, "candidate")
				if !reflect.DeepEqual(b, raw) {
					t.Fatal("candidate changed")
				}
				if tc.publishFail {
					return errors.New("publish failure")
				}
				return nil
			})
			if !reflect.DeepEqual(steps, tc.want) || (e != nil) != (tc.persistFail || tc.publishFail) {
				t.Fatal(steps, e)
			}
		})
	}
}
func TestForwardStageRecoveryRejectsNonDrainingReplacement(t *testing.T) {
	r := testForwardReceipt()
	for _, phase := range []string{"SEALED", "ACTIVATING", "STARTING", "COMPLETE"} {
		r.Phase = phase
		if e := recoverForwardStage(Plan{SourceBinary: "/tmp/other", ExpectedDigest: r.Review.Target.SHA256}, r); e == nil || e.Error() != "UPGRADE_CANDIDATE_RESTAGE_PHASE_UNSUPPORTED" {
			t.Fatal(phase, e)
		}
		if e := recoverForwardStage(Plan{}, r); e != nil {
			t.Fatal("ordinary resume altered", phase, e)
		}
	}
	for _, p := range []Plan{{}, {SourceBinary: "relative", ExpectedDigest: r.Review.Target.SHA256}, {SourceBinary: "/tmp/other", ExpectedDigest: r.Review.Source.SHA256}} {
		if _, _, e := forwardStageSource(p, r.Review); e == nil || e.Error() != "UPGRADE_EXACT_ORIGINAL_CANDIDATE_REQUIRED" {
			t.Fatal("unbound source admitted", e)
		}
	}
}

func TestForwardStageStatusDoesNotSuggestReplacementAfterActivation(t *testing.T) {
	for _, tc := range []struct {
		phase       string
		present     bool
		err         error
		state, hint string
	}{
		{"DRAINING", false, nil, "MISSING", "RESUME_WITH_EXACT_ORIGINAL_CANDIDATE_OR_CANCEL"},
		{"DRAINING", true, nil, "", ""},
		{"DRAINING", false, errors.New("drift"), "UNVERIFIED", "REVIEW_ORIGINAL_STAGED_CANDIDATE_LOCALLY"},
		{"SEALED", false, nil, "MISSING", "REVIEW_ORIGINAL_STAGED_CANDIDATE_LOCALLY"},
		{"STARTING", false, nil, "MISSING", "REVIEW_ORIGINAL_STAGED_CANDIDATE_LOCALLY"},
		{"COMPLETE", false, nil, "NOT_REQUIRED", "RESUME_FINALIZATION"},
	} {
		got, hint := forwardStageStatus(tc.phase, tc.present, tc.err)
		if got != tc.state || hint != tc.hint {
			t.Fatal(tc.phase, got, hint)
		}
	}
}
