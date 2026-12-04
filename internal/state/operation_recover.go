package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// RecoveryTarget is private evidence, never serialized to MCP. The original
// receipt and claim are separate. SafeIntent may include a guest path.
type RecoveryTarget struct {
	ID, TrackingID, Action, State, NativeID, UUID, Incarnation, ErrorClass string
	Layer, Resource, SafeIntent, Name, OwnedState                          string
	UpdatedAt                                                              int64
	Released, DependentDelete, CreatePinStaged, CreatePinRequired          bool
	Forward                                                                ForwardClaim
	ForwardReady                                                           bool
	Peer                                                                   RecoveryPeerClaim
	PeerReady                                                              bool
	ScopedPeer, ScopedLifecycle                                            bool
	LifecycleBinding                                                       VerifiedCreateBinding
	LifecyclePinStatus                                                     string
	Environment                                                            EnvironmentRecoveryEvidence
	Volume                                                                 VolumeRecoveryEvidence
}

func readRecoveryTarget(ctx context.Context, q credentialRowQuery, layer, id string) (RecoveryTarget, error) {
	var t RecoveryTarget
	if layer == "" || !validHexID(id) {
		return t, ErrInvalid
	}
	e := q.QueryRowContext(ctx, `SELECT o.id,o.tracking_id,o.action,o.state,o.native_operation_id,o.box_uuid,o.incarnation,o.error_class,
 o.layer,o.resource_key,o.safe_intent,o.updated_at,COALESCE(b.name,''),COALESCE(b.state,''),
 EXISTS(SELECT 1 FROM recovery_audit a WHERE a.operation_id=o.id AND a.decision='RELEASED'),
 EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=o.id AND c.layer=o.layer AND c.resource_key='delete-project:'||o.layer),
 EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=o.id AND c.resource_key LIKE 'create-pin:%')
 FROM operations o LEFT JOIN owned_boxes b ON b.uuid=o.box_uuid AND b.incarnation=o.incarnation AND b.project=o.layer
 WHERE o.id=? AND o.layer=?`, id, layer).Scan(&t.ID, &t.TrackingID, &t.Action, &t.State, &t.NativeID, &t.UUID, &t.Incarnation, &t.ErrorClass, &t.Layer, &t.Resource, &t.SafeIntent, &t.UpdatedAt, &t.Name, &t.OwnedState, &t.Released, &t.DependentDelete, &t.CreatePinStaged)
	if errors.Is(e, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if e != nil {
		return t, e
	}
	if t.Action == "box_create" {
		t.CreatePinRequired = requiresVerifiedCreateBinding(t.SafeIntent)
		var hdr struct{ Schema int }
		if json.Unmarshal([]byte(t.SafeIntent), &hdr) == nil && hdr.Schema == 2 {
			t.ScopedLifecycle = true
		}
	}
	if t.Action == "box_delete" && t.OwnedState == "OWNED" {
		e = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM operations WHERE layer=? AND box_uuid=? AND incarnation=? AND action='box_create' AND json_valid(safe_intent) AND json_extract(safe_intent,'$.schema')=2)`, t.Layer, t.UUID, t.Incarnation).Scan(&t.ScopedLifecycle)
		if e != nil {
			return t, e
		}
	}
	if t.Action == "box_create" && t.UUID == "" && t.Incarnation == "" {
		var in struct {
			Name string `json:"name"`
		}
		if json.Unmarshal([]byte(t.SafeIntent), &in) == nil && in.Name != "" && t.Resource == "box:"+in.Name {
			t.Name = in.Name
		}
	}
	if t.State == "UNKNOWN" && (t.Action == "port_forward_create" || t.Action == "port_forward_delete") {
		t.Forward, t.ForwardReady, e = readRecoveryForward(ctx, q, t)
		if e != nil {
			return t, e
		}
	}
	if t.State == "UNKNOWN" && t.Action == "box_peer_set" {
		var in ScopedPeerOriginalIntent
		if json.Unmarshal([]byte(t.SafeIntent), &in) == nil && in.Schema == 2 && in.Project == t.Layer && t.Resource == "peer-guard:"+in.Bridge {
			t.ScopedPeer = true
		} else {
			t.Peer, t.PeerReady, e = readRecoveryPeer(ctx, q, t)
		}
		if e != nil {
			return t, e
		}
	}
	if t.State == "UNKNOWN" && t.OwnedState == "OWNED" && (t.Action == "box_start" || t.Action == "box_restart" || t.Action == "box_stop" || t.Action == "box_update" || t.Action == "box_rebuild") {
		t.LifecycleBinding, t.LifecyclePinStatus, e = readLifecycleRecoveryPin(ctx, q, t)
		if e != nil {
			return t, e
		}
	}
	if t.State == "UNKNOWN" && IsEnvironmentRecoveryAction(t.Action) {
		t.Environment, e = readEnvironmentRecoveryEvidence(ctx, q, t)
		if e != nil {
			return t, e
		}
	}
	if t.State == "UNKNOWN" && IsVolumeAction(t.Action) {
		t.Volume, e = readVolumeRecoveryEvidence(ctx, q, t)
		if e != nil {
			return t, e
		}
		if t.Action == "volume_attach" || t.Action == "volume_detach" {
			boxTarget := t
			boxTarget.Resource = "box:" + t.Name
			t.LifecycleBinding, t.LifecyclePinStatus, e = readLifecycleRecoveryPin(ctx, q, boxTarget)
			if e != nil {
				return t, e
			}
		}
	}
	return t, nil
}

func (s *Store) ReadRecoveryTarget(ctx context.Context, layer, id string) (RecoveryTarget, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return RecoveryTarget{}, e
	}
	defer tx.Rollback()
	t, e := readRecoveryTarget(ctx, tx, layer, id)
	if e != nil {
		return t, e
	}
	return t, tx.Commit()
}

// RecoveryRequest is built by an authenticated handler or the existing
// kernel-verified host-local root worker. LocalReviewer is never a wire field.
type RecoveryRequest struct {
	Layer, ActorID, TokenID, LocalReviewer, OriginalID, Stream, Key, WorkRef, AgentRef string
	Review                                                                             *ReviewedRecoveryBinding
	DiscardReviewSHA256                                                                string // Explicit reviewed discard; never ordinary reconcile
	GCReviewSHA256                                                                     string // Explicit reviewed Exec GC release; no native retry
}
type RecoveryProof struct {
	Kind, Reason, NativeID, UUID, Fingerprint string
	Exit                                      *int
	StdoutPath, StderrPath                    string
	Forward                                   ForwardClaim
	Peer                                      RootPeerResult
	ScopedPeer                                ScopedPeerRootReceipt
	ScopedLifecycle                           ScopedLifecycleRecoveryProof
	CreateBinding                             VerifiedCreateBinding
	LifecycleBinding                          VerifiedCreateBinding
	Environment                               EnvironmentRecoveryEvidence
	Volume                                    VolumeRecoveryEvidence
	VolumeCreatedAt                           string
	GCReview                                  ExecGCReview
	GCObservation                             string
}

const (
	RecoveryGCRelease = "GC_RELEASE"
	RecoveryRepairPin = "REPAIR_PIN"
	RecoverySettle    = "SETTLE"
	RecoveryBind      = "BIND_IDENTITY"
	RecoveryApproval  = "APPROVAL_REQUIRED"
	RecoveryBlocked   = "BLOCKED"
	RecoveryNotNeeded = "NOT_REQUIRED"
)

type RecoveryRecord struct {
	Receipt     Receipt `json:"operation"`
	OriginalID  string  `json:"original_operation_id"`
	Disposition string  `json:"disposition"`
	Reason      string  `json:"reason"`
}

func recoveryAdmission(r RecoveryRequest) (Admission, error) {
	if r.Layer == "" || !validHexID(r.OriginalID) || len(r.Key) < 16 || len(r.Key) > 128 || !validRef(r.WorkRef) || !validRef(r.AgentRef) || (r.Stream != "" && r.Stream != "stdout" && r.Stream != "stderr") {
		return Admission{}, ErrInvalid
	}
	actor, token := r.ActorID, r.TokenID
	if r.LocalReviewer != "" {
		if !safeReviewer.MatchString(r.LocalReviewer) || actor != "" || token != "" {
			return Admission{}, ErrInvalid
		}
		actor, token = "host-local:"+r.LocalReviewer, "host-local"
	} else if !validHexID(actor) || !validHexID(token) {
		return Admission{}, ErrInvalid
	}
	review := ""
	if r.Review != nil {
		if r.LocalReviewer == "" || r.Stream != "" || !r.Review.valid() {
			return Admission{}, ErrInvalid
		}
		review = r.Review.ReviewSHA256
	}
	if r.DiscardReviewSHA256 != "" && (r.Stream != "" || r.Review != nil || !scopedPeerSHA(r.DiscardReviewSHA256)) {
		return Admission{}, ErrInvalid
	}
	if r.GCReviewSHA256 != "" && (r.Stream == "" || r.LocalReviewer != "" || r.Review != nil || r.DiscardReviewSHA256 != "" || !scopedPeerSHA(r.GCReviewSHA256)) {
		return Admission{}, ErrInvalid
	}
	intent, _ := json.Marshal(struct {
		Original      string `json:"original_operation_id"`
		Stream        string `json:"stream,omitempty"`
		Review        string `json:"review_sha256,omitempty"`
		DiscardReview string `json:"discard_create_review_sha256,omitempty"`
		GCReview      string `json:"gc_review_sha256,omitempty"`
	}{r.OriginalID, r.Stream, review, r.DiscardReviewSHA256, r.GCReviewSHA256})
	return Admission{Layer: r.Layer, ActorID: actor, TokenID: token, Key: r.Key, Action: "operation_recover", SafeIntent: intent, WorkRef: r.WorkRef, AgentRef: r.AgentRef}, nil
}

func recoveryAuthorized(ctx context.Context, q credentialRowQuery, r RecoveryRequest, a Admission) error {
	if r.LocalReviewer != "" {
		return nil
	}
	ok, e := activeCredentialForActor(ctx, q, a.ActorID, a.TokenID)
	if e != nil {
		return e
	}
	if !ok {
		return ErrRevoked
	}
	return nil
}

func readRecoveryReplay(ctx context.Context, q credentialRowQuery, r RecoveryRequest, a Admission) (RecoveryRecord, error) {
	var out RecoveryRecord
	var hash, detail string
	var raw []byte
	v := &out.Receipt
	e := q.QueryRowContext(ctx, `SELECT id,tracking_id,state,native_operation_id,work_ref,agent_ref,action,box_uuid,incarnation,error_class,created_at,updated_at,intent_digest,
 COALESCE((SELECT safe_detail FROM operation_events e WHERE e.operation_id=o.id ORDER BY seq DESC LIMIT 1),''),safe_intent
 FROM operations o WHERE layer=? AND actor_id=? AND key_digest=?`, a.Layer, a.ActorID, digest(a.Key)).
		Scan(&v.ID, &v.TrackingID, &v.State, &v.NativeOperationID, &v.WorkRef, &v.AgentRef, &v.Action, &v.BoxUUID, &v.Incarnation, &v.ErrorClass, &v.CreatedAt, &v.UpdatedAt, &hash, &detail, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if e != nil {
		return out, e
	}
	if v.Action != a.Action || hash != admissionIntentDigest(a, nil) || (a.WorkRef != "" && a.WorkRef != v.WorkRef) || (a.AgentRef != "" && a.AgentRef != v.AgentRef) {
		return RecoveryRecord{}, ErrConflict
	}
	d, reason, ok := strings.Cut(detail, ":")
	if (r.GCReviewSHA256 != "") != (d == "GC_RELEASED") {
		return RecoveryRecord{}, ErrConflict
	}
	if !ok || !validRecoveryDetail(d, reason) {
		return RecoveryRecord{}, ErrState
	}
	if (v.State == "SUCCEEDED") != (d == "SETTLED" || d == "IDENTITY_BOUND" || d == "DISCARDED" || d == "GC_RELEASED") || (v.State != "SUCCEEDED" && v.State != "FAILED") {
		return RecoveryRecord{}, ErrState
	}
	v.Duplicate = true
	v.NextAction = nextAction(v.State, v.Action, v.ID)
	decorateOperationResources(v, raw)
	out.OriginalID = r.OriginalID
	out.Disposition = d
	out.Reason = reason
	return out, nil
}
func (s *Store) ReplayRecovery(ctx context.Context, r RecoveryRequest) (RecoveryRecord, error) {
	a, e := recoveryAdmission(r)
	if e != nil {
		return RecoveryRecord{}, e
	}
	if e = recoveryAuthorized(ctx, s.db, r, a); e != nil {
		return RecoveryRecord{}, e
	}
	return readRecoveryReplay(ctx, s.db, r, a)
}
func validRecoveryDetail(d, reason string) bool {
	switch d {
	case "SETTLED", "IDENTITY_BOUND", "DISCARDED", "GC_RELEASED", RecoveryApproval, RecoveryBlocked, RecoveryNotNeeded:
	default:
		return false
	}
	if len(reason) == 0 || len(reason) > 80 {
		return false
	}
	for _, c := range reason {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// Recovery is a narrowly scoped, read-only-native operation. The receipt and
// any original settlement commit together. No ordinary admission barrier is
// bypassed: no native dispatch, no resource mutation, no RELEASED audit.
// An interrupted observation before commit has no effect; after commit the
// same key returns exactly the durable result, even if the original changed.
func (s *Store) CommitRecovery(ctx context.Context, r RecoveryRequest, t RecoveryTarget, p RecoveryProof) (RecoveryRecord, error) {
	return s.CommitScopedRecovery(ctx, r, t, p)
}

// CommitScopedRecovery uses the trusted installation mode for generic
// originals as well, without changing the original or replay intent.
func (s *Store) CommitScopedRecovery(ctx context.Context, r RecoveryRequest, t RecoveryTarget, p RecoveryProof) (RecoveryRecord, error) {
	return s.commitScopedRecovery(ctx, r, t, p, false)
}

func (s *Store) commitScopedRecovery(ctx context.Context, r RecoveryRequest, t RecoveryTarget, p RecoveryProof, automatic bool) (RecoveryRecord, error) {
	if r.DiscardReviewSHA256 != "" || (r.GCReviewSHA256 != "") != (p.Kind == RecoveryGCRelease) || automatic && r.GCReviewSHA256 != "" {
		return RecoveryRecord{}, ErrInvalid
	}
	a, e := recoveryAdmission(r)
	if e != nil {
		return RecoveryRecord{}, e
	}
	if automatic {
		if !AutomaticRecoveryEligible(t) || p.Kind != RecoverySettle || r.OriginalID != t.ID || r.Layer != t.Layer || r.Stream != "" || r.Review != nil {
			return RecoveryRecord{}, ErrInvalid
		}
		a.ActorID, a.TokenID = automaticRecoveryActor, "controller"
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return RecoveryRecord{}, e
	}
	defer tx.Rollback()
	if automatic {
		if e = automaticRecoveryBarrier(ctx, tx, t.Layer); e != nil {
			return RecoveryRecord{}, e
		}
	} else if e = recoveryAuthorized(ctx, tx, r, a); e != nil {
		return RecoveryRecord{}, e
	}
	if prior, err := readRecoveryReplay(ctx, tx, r, a); err == nil {
		return prior, tx.Commit()
	} else if !errors.Is(err, ErrNotFound) {
		return RecoveryRecord{}, err
	}
	nowTarget, e := readRecoveryTarget(ctx, tx, r.Layer, r.OriginalID)
	if e != nil {
		return RecoveryRecord{}, e
	}
	if nowTarget != t {
		return RecoveryRecord{}, ErrConflict
	}
	if e = requireScopedRecoveryOriginal(nowTarget, p); e != nil {
		return RecoveryRecord{}, e
	}
	if r.Review != nil {
		if e = checkReviewedRecoveryTx(ctx, tx, r, t, p); e != nil {
			return RecoveryRecord{}, e
		}
	}
	id, e := newID()
	if e != nil {
		return RecoveryRecord{}, e
	}
	tracking, e := newID()
	if e != nil {
		return RecoveryRecord{}, e
	}
	now := time.Now().UnixNano()
	outcome := p.Kind
	success := false
	if p.Kind == RecoveryGCRelease {
		if t.Action != "box_exec" || t.State != "SUCCEEDED" || t.OwnedState != "OWNED" || p.GCReview.OperationID != t.ID || p.GCReview.Project != t.Layer ||
			p.GCReview.BoxUUID != t.UUID || p.GCReview.Incarnation != t.Incarnation || p.GCReview.NativeOperationID != t.NativeID || p.GCReview.Name != t.Name ||
			p.GCReview.Stream != r.Stream || !validGCObservation(p.GCObservation) || p.Reason != "GC_REVIEWED_RELEASE_NO_NATIVE_RETRY" ||
			ExecGCReleaseReviewDigest(r.ActorID, p.GCReview, p.GCObservation) != r.GCReviewSHA256 {
			return RecoveryRecord{}, ErrConflict
		}
		if e = releaseExecGCReviewTx(ctx, tx, p.GCReview, r.ActorID, "authenticated exact review "+r.GCReviewSHA256, now); e != nil {
			return RecoveryRecord{}, e
		}
		outcome, success = "GC_RELEASED", true
	} else if t.ScopedLifecycle && p.Kind == RecoverySettle {
		if r.Stream != "" || r.Review != nil {
			return RecoveryRecord{}, ErrResourceLocked
		}
		if e = finishScopedLifecycleRecoveryTx(ctx, tx, t, p); e != nil {
			return RecoveryRecord{}, e
		}
		outcome, success = "SETTLED", true
	} else if p.Kind == RecoveryRepairPin {
		if r.Stream != "" || t.Action != "box_create" || t.State != "SUCCEEDED" {
			return RecoveryRecord{}, ErrResourceLocked
		}
		if e = finishCreatePinRepairTx(ctx, tx, t, p); e != nil {
			return RecoveryRecord{}, e
		}
		outcome, success = "SETTLED", true
	} else if p.Kind == RecoverySettle && t.Action == "box_peer_set" {
		if r.Stream != "" {
			return RecoveryRecord{}, ErrResourceLocked
		}
		if p.Reason != "SCOPED_PEER_COMPLETED_NO_REPLAY" || t.State != "UNKNOWN" || t.Released || p.ScopedPeer.OriginalID != t.ID || p.ScopedPeer.Project != t.Layer || !p.ScopedPeer.RecoveryOnly || p.Fingerprint == "" {
			return RecoveryRecord{}, ErrResourceLocked
		}
		e = finalizeScopedPeerOriginalTx(ctx, tx, p.ScopedPeer)
		if e != nil {
			return RecoveryRecord{}, e
		}
		outcome, success = "SETTLED", true
	} else if p.Kind == RecoverySettle && IsVolumeAction(t.Action) {
		if e = finishVolumeRecoveryTx(ctx, tx, t, p, r.Stream, now); e != nil {
			return RecoveryRecord{}, e
		}
		outcome, success = "SETTLED", true
	} else if p.Kind == RecoverySettle && IsEnvironmentRecoveryAction(t.Action) {
		if e = finishEnvironmentRecoveryTx(ctx, tx, t, p, r.Stream, now); e != nil {
			return RecoveryRecord{}, e
		}
		outcome, success = "SETTLED", true
	} else if p.Kind == RecoverySettle {
		parent, e := checkGenericRecoveryScopeTx(ctx, tx, t, r.Stream)
		if e != nil {
			return RecoveryRecord{}, e
		}
		if t.OwnedState != "OWNED" || t.UUID == "" || t.Incarnation == "" || p.UUID != t.UUID || t.NativeID == "" || p.NativeID != t.NativeID || p.Fingerprint == "" || p.Reason != "ORIGINAL_TERMINAL_POSTSTATE_VERIFIED" {
			return RecoveryRecord{}, ErrInvalid
		}
		box := OwnedBox{UUID: t.UUID, Project: t.Layer, Name: t.Name, Incarnation: t.Incarnation, State: "OWNED"}
		switch t.Action {
		case "port_forward_create", "port_forward_delete":
			e = finishRecoveryForwardTx(ctx, tx, t, p, parent)
		case "box_exec":
			if p.Exit == nil {
				return RecoveryRecord{}, ErrInvalid
			}
			e = finishVerifiedExecTx(ctx, tx, t.ID, box, t.NativeID, p.StdoutPath, p.StderrPath, *p.Exit, "UNKNOWN", "RECOVERY_EXEC_TERMINAL_NO_REPLAY")
		case "box_start", "box_restart", "box_stop", "box_update":
			if (t.LifecyclePinStatus != "PINNED" && t.LifecyclePinStatus != "LEGACY_UNPINNED") || p.LifecycleBinding != t.LifecycleBinding {
				return RecoveryRecord{}, ErrResourceLocked
			}
			if parent != "" {
				if e = recoveryClaimKeys(ctx, tx, t, []string{t.Resource, deleteParentKey(parent)}); e != nil {
					return RecoveryRecord{}, e
				}
			}
			var res sql.Result
			res, e = tx.ExecContext(ctx, `UPDATE operations SET state='SUCCEEDED',error_class='',updated_at=? WHERE id=? AND state='UNKNOWN' AND updated_at=?`, now, t.ID, t.UpdatedAt)
			if e == nil {
				n, x := res.RowsAffected()
				if x != nil || n != 1 {
					return RecoveryRecord{}, ErrConflict
				}
				_, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED','RECOVERY_NATIVE_TERMINAL_NO_REPLAY')", t.ID, now)
			}
		default:
			return RecoveryRecord{}, ErrInvalid
		}
		if e != nil {
			return RecoveryRecord{}, e
		}
		outcome = "SETTLED"
		success = true
	} else if p.Kind != RecoveryApproval && p.Kind != RecoveryBlocked && p.Kind != RecoveryNotNeeded {
		return RecoveryRecord{}, ErrInvalid
	}
	if !validRecoveryDetail(outcome, p.Reason) {
		return RecoveryRecord{}, ErrInvalid
	}
	phase, errClass := "FAILED", "RECOVERY_"+outcome
	if success {
		phase, errClass = "SUCCEEDED", ""
	}
	uuid, inc := t.UUID, t.Incarnation
	if outcome == "IDENTITY_BOUND" || (outcome == "SETTLED" && t.Action == "box_create") {
		uuid, inc = p.UUID, p.UUID
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO operations(id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,work_ref,agent_ref,resource_key,box_uuid,incarnation,state,error_class,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, tracking, id, a.Layer, a.ActorID, a.TokenID, digest(a.Key), a.Action, admissionIntentDigest(a, nil), a.SafeIntent, a.WorkRef, a.AgentRef, "recovery:"+t.ID, uuid, inc, phase, errClass, now, now)
	if e != nil {
		return RecoveryRecord{}, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'ADMITTED','RECOVERY_READ_ONLY_NATIVE')", id, now); e != nil {
		return RecoveryRecord{}, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,?,?)", id, now, phase, outcome+":"+p.Reason); e != nil {
		return RecoveryRecord{}, e
	}
	// Link audit to immutable original; digest includes exact recovery receipt,
	// original version and the bounded observation. No native or guest bytes.
	if success {
		evidence := []any{id, t.ID, t.UpdatedAt, t.NativeID, t.UUID, outcome, p.Reason, p.Fingerprint}
		if r.Review != nil {
			evidence = append(evidence, reviewDigestOf(r))
		}
		if r.GCReviewSHA256 != "" {
			evidence = append(evidence, r.GCReviewSHA256, p.GCObservation)
		}
		raw, _ := json.Marshal(evidence)
		if _, e = tx.ExecContext(ctx, "INSERT INTO recovery_audit(operation_id,at,reviewer,decision,evidence_digest) VALUES(?,?,?,?,?)", t.ID, now, a.ActorID, "RECOVERY_"+outcome, digest(string(raw))); e != nil {
			return RecoveryRecord{}, e
		}
	}
	if r.Review != nil && time.Now().UnixNano() >= r.Review.ExpiresNS {
		return RecoveryRecord{}, ErrConflict
	}
	if e = tx.Commit(); e != nil {
		return RecoveryRecord{}, e
	}
	record := RecoveryRecord{Receipt: Receipt{ID: id, TrackingID: tracking, State: phase, Action: a.Action, BoxUUID: uuid, Incarnation: inc, WorkRef: a.WorkRef, AgentRef: a.AgentRef, ErrorClass: errClass, CreatedAt: now, UpdatedAt: now, NextAction: nextAction(phase, a.Action, id)}, OriginalID: t.ID, Disposition: outcome, Reason: p.Reason}
	decorateOperationResources(&record.Receipt, a.SafeIntent)
	return record, nil
}

// One predicate shared by plan and writer. Old/forged originals may be
// diagnosed, never bound or settled via a legacy path.
func requireScopedRecoveryOriginal(t RecoveryTarget, p RecoveryProof) error {
	if p.Kind == RecoveryBind {
		return ErrResourceLocked
	}
	if p.Kind == RecoveryRepairPin || p.Kind == RecoverySettle {
		if (t.Action == "box_create" || t.Action == "box_delete") && !t.ScopedLifecycle ||
			t.Action == "box_peer_set" && !t.ScopedPeer {
			return ErrResourceLocked
		}
	}
	return nil
}

// Shared read-only preconditions for the existing writer and D3 plan.
func checkGenericRecoveryScopeTx(ctx context.Context, tx *sql.Tx, t RecoveryTarget, stream string) (string, error) {
	if stream != "" || t.State != "UNKNOWN" || t.Released || t.Name == "" || t.Resource != "box:"+t.Name {
		return "", ErrResourceLocked
	}
	if t.DependentDelete {
		if e := recoveryDependentDeleteReady(ctx, tx, t); e != nil {
			return "", e
		}
	}
	parent, e := recoveryDeleteChildParent(ctx, tx, t)
	if e != nil {
		return "", e
	}
	var busy int
	e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM operations o WHERE o.layer=? AND o.id<>? AND o.id<>? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN','OBSERVING') AND
   (o.action='box_peer_set' OR NOT EXISTS(SELECT 1 FROM recovery_audit a WHERE a.operation_id=o.id AND a.decision='RELEASED')) AND
   (o.action='box_peer_set' OR o.resource_key=? OR (?<>'' AND o.box_uuid=? AND o.incarnation=?) OR EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=o.id AND c.resource_key='delete-project:'||o.layer)
 OR EXISTS(SELECT 1 FROM operation_resource_claims c JOIN operation_resource_claims orig ON orig.operation_id=? AND c.layer=orig.layer AND c.resource_key=orig.resource_key WHERE c.operation_id=o.id) OR ?<>'' OR ?=1)`,
		t.Layer, t.ID, parent, t.Resource, t.UUID, t.UUID, t.Incarnation, t.ID, parent, t.DependentDelete).Scan(&busy)
	if e != nil {
		return "", e
	}
	if busy != 0 {
		return "", ErrResourceLocked
	}
	e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM exec_output_gc WHERE project=? AND state IN ('DELETE_SENT','REVIEW_REQUIRED') AND ((?<>'' AND box_uuid=?) OR name=?)`, t.Layer, t.UUID, t.UUID, t.Name).Scan(&busy)
	if e != nil {
		return "", e
	}
	if busy != 0 {
		return "", ErrResourceLocked
	}
	return parent, nil
}

// RequireReviewedRecoveryActor checks both current credential and stable
// actor at the Root helper's read-only ledger boundary. It grants no native
// dispatch authority; reviewed recovery must separately prove its effect.
func (s *Store) RequireReviewedRecoveryActor(ctx context.Context, actor, token string) error {
	if s == nil || !s.IsNetworkAuditReadOnly() {
		return ErrInvalid
	}
	ok, e := activeCredentialForActor(ctx, s.db, actor, token)
	if e != nil {
		return e
	}
	if !ok {
		return ErrRevoked
	}
	return nil
}
