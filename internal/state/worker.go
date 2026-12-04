package state

import (
	"context"
	"errors"
	"strings"
	"time"
)

// NativeEffect is injected by a specific, typed domain handler. There is no
// public generic command runner or automatic replay after an ambiguous failure.
type NativeEffect func(context.Context) (nativeOperationID string, err error)
type VerifyEffect func(context.Context) error

// VerifiedEffectFailure is returned only after a native operation has a
// terminal FAILED result and independent readback proves the relevant
// resource is absent. Ambiguous or residual outcomes must stay UNKNOWN.
type VerifiedEffectFailure struct{ Class string }

func (e VerifiedEffectFailure) Error() string { return e.Class }

// VerificationUncertain carries a bounded internal diagnostic class only.
// It is not native evidence and NEVER permits releasing an UNKNOWN claim.
type VerificationUncertain struct{ Class string }

func (e VerificationUncertain) Error() string { return e.Class }

// A local validation error is eligible for a terminal pre-dispatch failure
// only if the implementation proves no Incus mutation request was sent.
type PreDispatchError struct{ Class string }

func (e PreDispatchError) Error() string { return e.Class }

// An already achieved state is not a native Operation ID. Call verify again
// before acknowledging it, and never invent a native operation receipt.
var ErrNoNativeChange = errors.New("native readback proves no change necessary")

// ErrVolumeSyncAck represents a successful synchronous Incus response, not a no-op.
var ErrVolumeSyncAck = errors.New("native volume synchronous acknowledgement")

// ErrVerifiedExecCommitted is an internal verifier control result returned
// ONLY after FinalizeVerifiedExec has committed the original verified native
// Exec exit/output and SUCCEEDED event in one SQLite transaction. Worker
// checks the same original ID/state/native ID before treating it as finished.
var ErrVerifiedExecCommitted = errors.New("original native Exec terminal committed atomically")

// The Create/Deleted identity+business-state finalization is also one
// transaction. These sentinels are internal verifier control flow ONLY.
var ErrVerifiedCreateCommitted = errors.New("original native Create UUID/terminal committed atomically")
var ErrVerifiedDeleteCommitted = errors.New("original native Delete tombstone/terminal committed atomically")
var ErrVerifiedForwardCommitted = errors.New("original native Forward terminal committed atomically")
var ErrVerifiedImageCommitted = errors.New("original native image publication committed atomically")

type Worker struct {
	Store        *Store
	Budget       time.Duration
	AfterExecute func(string)
}

// Execute is started in its own goroutine by the internal worker, never on
// the inbound MCP context. S1 exposes no mutation tool; S2 will supply typed effects.
func (w Worker) Execute(operationID string, effect NativeEffect, verify VerifyEffect) {
	if w.Budget <= 0 {
		w.Budget = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), w.Budget)
	defer cancel()
	if err := w.Store.Claim(ctx, operationID); err != nil {
		return
	}
	if w.AfterExecute != nil {
		defer w.AfterExecute(operationID)
	}
	nativeID, err := effect(ctx)
	if nativeID == "" && errors.Is(err, ErrVolumeSyncAck) {
		if e := w.Store.RecordVolumeSyncAck(context.Background(), operationID); e != nil {
			_ = w.Store.Unknown(context.Background(), operationID, "DISPATCHING", "VOLUME_SYNC_ACK_UNVERIFIED")
			_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", "VOLUME_SYNC_ACK_UNVERIFIED")
			return
		}
		if verify(ctx) != nil {
			_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", "VOLUME_SYNC_POSTCONDITION_UNVERIFIED")
			return
		}
		if w.Store.Verified(context.Background(), operationID) != nil {
			_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", "VOLUME_SYNC_FINAL_RECEIPT_UNVERIFIED")
		}
		return
	}
	if err != nil {
		// A native Operation ID contradicts even a typed pre-dispatch claim:
		// the request may have reached Incus. Preserve the original receipt,
		// leave the resource claim locked and never send a second effect.
		if nativeID != "" {
			if recordErr := w.Store.NativeEffectErrorUnknown(context.Background(), operationID, nativeID); recordErr != nil {
				_ = w.Store.Unknown(context.Background(), operationID, "DISPATCHING", "NATIVE_RECEIPT_RECORDING_UNVERIFIED")
			}
			return
		}
		var pre PreDispatchError
		if errors.As(err, &pre) {
			_ = w.Store.FailPreDispatch(context.Background(), operationID, pre.Class)
			return
		}
		if errors.Is(err, ErrNoNativeChange) {
			if verify(ctx) == nil {
				_ = w.Store.CompleteWithoutNative(context.Background(), operationID)
			} else {
				_ = w.Store.Unknown(context.Background(), operationID,
					"DISPATCHING", "NOOP_POSTCONDITION_UNVERIFIED")
			}
			return
		}
		// A native SDK error/timeout cannot prove the request was not dispatched.
		reason := "NATIVE_OUTCOME_AMBIGUOUS"
		var partial VerificationUncertain
		if errors.As(err, &partial) && (strings.HasPrefix(partial.Class, "DELETE_DEPENDENCY_") || strings.HasPrefix(partial.Class, "CLONE_PUBLICATION_")) && len(partial.Class) <= 100 && !strings.ContainsAny(partial.Class, "\x00\n\r") {
			reason = partial.Class
		}
		_ = w.Store.Unknown(context.Background(), operationID, "DISPATCHING", reason)
		return
	}
	if nativeID == "" {
		_ = w.Store.Unknown(context.Background(), operationID, "DISPATCHING", "NO_NATIVE_OPERATION_RECEIPT")
		return
	}
	if err = w.Store.NativeAck(context.Background(), operationID, nativeID); err != nil {
		// The native effect may already have committed. The SQLite ACK
		// transaction may have rolled back, committed with a lost reply, or
		// remained inaccessible. Best-effort mark either possible journal
		// state UNKNOWN; NEVER retry the native effect or release its lock.
		markErr := w.Store.NativeAckUnknown(context.Background(), operationID, nativeID)
		if markErr != nil {
			// A failed ACK and failed receipt-preserving fallback do NOT
			// leave an apparently running operation indefinitely when a
			// state-only UNKNOWN can still be committed. Race-safe against
			// either prior commit outcome; no native effect is repeated.
			_ = w.Store.Unknown(context.Background(), operationID, "DISPATCHING", "NATIVE_ACK_DURABILITY_UNVERIFIED")
			_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", "NATIVE_ACK_DURABILITY_UNVERIFIED")
		}
		return
	}
	if err = verify(ctx); err != nil {
		if errors.Is(err, ErrVerifiedExecCommitted) ||
			errors.Is(err, ErrVerifiedCreateCommitted) ||
			errors.Is(err, ErrVerifiedDeleteCommitted) ||
			errors.Is(err, ErrVerifiedForwardCommitted) || errors.Is(err, ErrVerifiedImageCommitted) {
			// A domain verifier claims to have atomically finalized a native
			// effect. Confirm the same original receipt before returning;
			// never call Verified again or manufacture a second terminal event.
			wantAction, reason := "box_exec", "ATOMIC_EXEC_TERMINAL_UNVERIFIED"
			switch {
			case errors.Is(err, ErrVerifiedCreateCommitted):
				wantAction, reason = "box_create", "ATOMIC_CREATE_TERMINAL_UNVERIFIED"
			case errors.Is(err, ErrVerifiedDeleteCommitted):
				wantAction, reason = "box_delete", "ATOMIC_DELETE_TERMINAL_UNVERIFIED"
			case errors.Is(err, ErrVerifiedImageCommitted):
				wantAction, reason = "image_publish", "ATOMIC_IMAGE_TERMINAL_UNVERIFIED"

			case errors.Is(err, ErrVerifiedForwardCommitted):
				wantAction, reason = "port_forward_create", "ATOMIC_FORWARD_TERMINAL_UNVERIFIED"
			}
			rec, readErr := w.Store.Get(context.Background(), operationID)
			if errors.Is(err, ErrVerifiedImageCommitted) && readErr == nil && (rec.Action == "image_import" || rec.Action == "image_promote") {
				wantAction = rec.Action
			}
			if errors.Is(err, ErrVerifiedForwardCommitted) && readErr == nil {
				wantAction = rec.Action
				if wantAction != "port_forward_create" && wantAction != "port_forward_delete" {
					wantAction = ""
				}
			}
			if readErr == nil && rec.Action == wantAction &&
				rec.State == "SUCCEEDED" && rec.NativeOperationID == nativeID &&
				(wantAction == "box_exec" || ((wantAction == "image_import" || wantAction == "image_promote") && rec.BoxUUID == "" && rec.Incarnation == "") || (rec.BoxUUID != "" && rec.Incarnation != "")) {
				return
			}
			_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", reason)
			return
		}
		var proved VerifiedEffectFailure
		if errors.As(err, &proved) && proved.Class != "" {
			if w.Store.VerifiedFailed(context.Background(), operationID, proved.Class) == nil {
				return
			}
		}
		reason := "POSTCONDITION_UNVERIFIED"
		var uncertain VerificationUncertain
		if errors.As(err, &uncertain) && len(uncertain.Class) <= 100 &&
			strings.HasPrefix(uncertain.Class, "NATIVE_CREATE_") &&
			!strings.ContainsAny(uncertain.Class, "\x00\n\r") {
			reason = uncertain.Class
		}
		if errors.As(err, &uncertain) {
			switch uncertain.Class {
			case "SCOPED_DELETE_NATIVE_TERMINAL_UNVERIFIED", "SCOPED_DELETE_NATIVE_ABSENCE_UNVERIFIED", "SCOPED_DELETE_ROOT_ACL_UNVERIFIED", "SCOPED_DELETE_TOMBSTONE_UNVERIFIED",
				"EXEC_NATIVE_RECEIPT_MISSING", "EXEC_NATIVE_OBSERVATION_DEADLINE", "EXEC_NATIVE_READ_UNVERIFIED", "EXEC_NATIVE_IDENTITY_UNVERIFIED", "EXEC_TERMINAL_EVIDENCE_UNVERIFIED", "EXEC_SQLITE_FINALIZATION_UNVERIFIED":
				reason = uncertain.Class
			}
		}
		_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", reason)
		return
	}
	if err = w.Store.Verified(context.Background(), operationID); err != nil {
		// A lost final SQLite COMMIT acknowledgment must not be reported as
		// success without a durable receipt. If it did commit, this guarded
		// transition cannot overwrite the terminal SUCCEEDED state.
		_ = w.Store.Unknown(context.Background(), operationID, "VERIFYING", "FINAL_RECEIPT_DURABILITY_UNVERIFIED")
	}
}

func (w Worker) Submit(id string, effect NativeEffect, verify VerifyEffect) error {
	if w.Store == nil || effect == nil || verify == nil {
		return errors.New("worker not configured")
	}
	// Only a previously admitted task can be submitted. Duplicate submits
	// cannot trigger dispatch because Claim requires exactly ADMITTED.
	r, err := w.Store.Get(context.Background(), id)
	if err != nil {
		return err
	}
	if r.State != "ADMITTED" {
		return ErrState
	}
	go w.Execute(id, effect, verify)
	return nil
}
