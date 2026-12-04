package state

import "encoding/json"

// A read-only review binds the authenticated Actor and exact durable
// original stream + independent native observation. It is not a credential
// or native authorization; current auth and state are rechecked at commit.
func ExecGCReleaseReviewDigest(actor string, r ExecGCReview, observation string) string {
	if !validHexID(actor) || r.State != "REVIEW_REQUIRED" || !validGCObservation(observation) {
		return ""
	}
	raw, _ := json.Marshal([]any{"exec-gc-release-review-v1", actor, r, observation})
	return digest(string(raw))
}
