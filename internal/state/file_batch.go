package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Each attempted item and its verified disposition are append-only evidence
// on the original Operation. No new ledger tables or per-item Operations.
func (s *Store) recordGuestBatchEvent(ctx context.Context, id string, box OwnedBox, index int, phase string) error {
	if index < 0 || index >= 16 {
		return ErrInvalid
	}
	if phase != "ATTEMPT" && phase != "VERIFIED" && phase != "REFUSED_NO_EFFECT" && phase != "UNVERIFIED" {
		return ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var raw []byte
	var actor, token string
	e = tx.QueryRowContext(ctx, `SELECT safe_intent,actor_id,token_id FROM operations WHERE id=? AND action='box_file_apply' AND state='DISPATCHING' AND layer=? AND box_uuid=? AND incarnation=? AND resource_key=? AND native_operation_id='' AND EXISTS(SELECT 1 FROM owned_boxes WHERE uuid=? AND project=? AND incarnation=? AND name=? AND state='OWNED')`, id, box.Project, box.UUID, box.Incarnation, "box:"+box.Name, box.UUID, box.Project, box.Incarnation, box.Name).Scan(&raw, &actor, &token)
	if e != nil {
		return e
	}
	// Admission of the next item is a dispatch boundary. A revoked
	// credential cannot authorize another item; already attempted items
	// remain recorded and are never undone.
	if phase == "ATTEMPT" {
		active, err := activeCredentialForActor(ctx, tx, actor, token)
		if err != nil {
			return err
		}
		if !active {
			return ErrRevoked
		}
	}
	var intent struct {
		Mode  string            `json:"mode"`
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(raw, &intent) != nil || intent.Mode != "batch_create" || index >= len(intent.Items) {
		return ErrState
	}
	rows, e := tx.QueryContext(ctx, `SELECT safe_detail FROM operation_events WHERE operation_id=? AND safe_detail LIKE 'SFTP_BATCH_ITEM:%' ORDER BY seq LIMIT 33`, id)
	if e != nil {
		return e
	}
	var history []string
	for rows.Next() {
		var detail string
		if e = rows.Scan(&detail); e != nil {
			rows.Close()
			return e
		}
		history = append(history, detail)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	expected := 2 * index
	if phase != "ATTEMPT" {
		expected++
	}
	if len(history) != expected {
		return ErrState
	}
	for i := 0; i < index; i++ {
		if history[2*i] != fmt.Sprintf("SFTP_BATCH_ITEM:%02d:ATTEMPT", i) || history[2*i+1] != fmt.Sprintf("SFTP_BATCH_ITEM:%02d:VERIFIED", i) {
			return ErrState
		}
	}
	if phase != "ATTEMPT" && history[2*index] != fmt.Sprintf("SFTP_BATCH_ITEM:%02d:ATTEMPT", index) {
		return ErrState
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'DISPATCHING',?)`, id, time.Now().UnixNano(), fmt.Sprintf("SFTP_BATCH_ITEM:%02d:%s", index, phase))
	if e != nil {
		return e
	}
	return tx.Commit()
}

// The worker never replays an original. A conclusive no-effect refusal at
// item N terminates FAILED, with the verified prefix retained in its events.
// Ambiguous effects or evidence persistence failures retain UNKNOWN.
func (w Worker) SubmitGuestFileBatch(id string, box OwnedBox, effects []func(context.Context) error) error {
	if w.Store == nil || len(effects) < 1 || len(effects) > 16 {
		return ErrInvalid
	}
	for _, f := range effects {
		if f == nil {
			return ErrInvalid
		}
	}
	rec, e := w.Store.Get(context.Background(), id)
	if e != nil {
		return e
	}
	if rec.State != "ADMITTED" || rec.Action != "box_file_apply" || rec.BoxUUID != box.UUID || rec.Incarnation != box.Incarnation {
		return ErrState
	}
	go func() {
		budget := w.Budget
		if budget <= 0 {
			budget = 2 * time.Minute
		}
		ctx, cancel := context.WithTimeout(context.Background(), budget)
		defer cancel()
		if w.Store.Claim(ctx, id) != nil {
			return
		}
		markUnknown := func() { _ = w.Store.Unknown(context.Background(), id, "DISPATCHING", "SFTP_BATCH_OUTCOME_UNVERIFIED") }
		for i, effect := range effects {
			if err := w.Store.recordGuestBatchEvent(ctx, id, box, i, "ATTEMPT"); err != nil {
				if errors.Is(err, ErrRevoked) {
					if w.Store.transition(context.Background(), id, "DISPATCHING", "FAILED", "", "SFTP_BATCH_AUTH_REVOKED_BEFORE_NEXT_ITEM") != nil {
						markUnknown()
					}
					return
				}
				markUnknown()
				return
			}
			err := effect(ctx)
			phase := "VERIFIED"
			var noEffect PreDispatchError
			if err != nil {
				phase = "UNVERIFIED"
				if errors.As(err, &noEffect) && noEffect.Class != "" {
					phase = "REFUSED_NO_EFFECT"
				}
			}
			if w.Store.recordGuestBatchEvent(context.Background(), id, box, i, phase) != nil {
				markUnknown()
				return
			}
			if phase == "REFUSED_NO_EFFECT" {
				if w.Store.transition(context.Background(), id, "DISPATCHING", "FAILED", "", "SFTP_BATCH_STOPPED_AT_NO_EFFECT_ITEM") != nil {
					markUnknown()
				}
				return
			}
			if phase == "UNVERIFIED" {
				markUnknown()
				return
			}
		}
		if w.Store.finalizeVerifiedGuestFile(context.Background(), id, box, "VERIFIED_SFTP_BATCH_CREATE_NO_NATIVE_OPERATION") != nil {
			markUnknown()
		}
	}()
	return nil
}
