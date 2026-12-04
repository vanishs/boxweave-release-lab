package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

type EnvironmentRecoveryEvidence struct {
	ImageID, Fingerprint, Policy, CatalogAlias, SourceFingerprint string
}

func IsEnvironmentRecoveryAction(action string) bool {
	switch action {
	case "image_publish", "image_import", "image_promote", "image_delete", "box_rebuild":
		return true
	}
	return false
}

func readEnvironmentRecoveryEvidence(ctx context.Context, q credentialRowQuery, t RecoveryTarget) (EnvironmentRecoveryEvidence, error) {
	var out EnvironmentRecoveryEvidence
	var in struct {
		ImageID           string `json:"image_id"`
		CatalogAlias      string `json:"catalog_alias"`
		SourceFingerprint string `json:"source_fingerprint"`
		Image             string `json:"image"`
	}
	if json.Unmarshal([]byte(t.SafeIntent), &in) != nil {
		return out, nil
	}
	switch t.Action {
	case "image_publish", "image_import":
		out.ImageID = t.ID
	case "image_promote":
		if !validPromotionSource(in.CatalogAlias, in.SourceFingerprint) {
			return out, nil
		}
		out.ImageID, out.CatalogAlias, out.SourceFingerprint = t.ID, in.CatalogAlias, in.SourceFingerprint
	case "image_delete", "box_rebuild":
		if in.ImageID != "" {
			image, err := readOwnedImage(ctx, q, t.Layer, in.ImageID)
			if errors.Is(err, ErrNotFound) {
				return out, nil
			}
			if err != nil {
				return out, err
			}
			out.ImageID, out.Fingerprint = image.ID, image.Fingerprint
		}
		if t.Action == "box_rebuild" {
			var detail string
			err := q.QueryRowContext(ctx, "SELECT safe_detail FROM operation_events WHERE operation_id=? AND state='DISPATCHING' AND substr(safe_detail,1,12)='ENV_REBUILD:' ORDER BY seq DESC LIMIT 1", t.ID).Scan(&detail)
			if errors.Is(err, sql.ErrNoRows) {
				return EnvironmentRecoveryEvidence{}, nil
			}
			if err != nil {
				return out, err
			}
			fp, policy, ok := strings.Cut(strings.TrimPrefix(detail, "ENV_REBUILD:"), ":")
			if !ok || !validImageFingerprint(fp) || !validImageFingerprint(policy) || (in.ImageID != "" && out.Fingerprint != fp) {
				return EnvironmentRecoveryEvidence{}, nil
			}
			out.Fingerprint, out.Policy = fp, policy
			out.CatalogAlias = strings.TrimPrefix(in.Image, "local:")
		}
	}
	return out, nil
}

// Reconcile only the exact durable original and a successful independent
// native readback. Missing terminal native evidence leaves UNKNOWN latched.
func finishEnvironmentRecoveryTx(ctx context.Context, tx *sql.Tx, t RecoveryTarget, p RecoveryProof, stream string, now int64) error {
	if stream != "" || t.State != "UNKNOWN" || t.Released || !validEnvironmentNativeID(t.NativeID) || p.NativeID != t.NativeID || p.UUID != t.UUID || p.Reason != "ENVIRONMENT_TERMINAL_NO_REPLAY" || !validImageFingerprint(p.Environment.Fingerprint) || p.Fingerprint != p.Environment.Fingerprint {
		return ErrResourceLocked
	}
	detail := "ENVIRONMENT_TERMINAL_NO_REPLAY"
	if t.Action == "image_delete" {
		if t.UUID != "" || t.Incarnation != "" || !validHexID(t.Environment.ImageID) || t.Resource != imageClaim(t.Environment.ImageID) || p.Environment != t.Environment {
			return ErrResourceLocked
		}
		if err := admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o JOIN operation_resource_claims c ON c.operation_id=o.id WHERE o.layer=? AND o.id<>? AND c.resource_key=? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`, t.Layer, t.ID, t.Resource); err != nil {
			return err
		}
	} else if t.Action == "image_promote" {
		e := t.Environment
		if t.UUID != "" || t.Incarnation != "" || e.ImageID != t.ID || !validPromotionSource(e.CatalogAlias, e.SourceFingerprint) || t.Resource != catalogImageClaim(e.SourceFingerprint) || p.Environment.ImageID != e.ImageID || p.Environment.CatalogAlias != e.CatalogAlias || p.Environment.SourceFingerprint != e.SourceFingerprint || p.Environment.Fingerprint == e.SourceFingerprint || p.Environment.Policy != "" {
			return ErrResourceLocked
		}
		if err := admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o JOIN operation_resource_claims c ON c.operation_id=o.id WHERE o.layer=? AND o.id<>? AND c.resource_key=? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`, t.Layer, t.ID, t.Resource); err != nil {
			return err
		}
		detail = imageEvidencePrefix + t.NativeID + ":" + p.Environment.Fingerprint
	} else if t.Action == "image_import" {
		var in struct {
			ArtifactID string `json:"import_artifact_id"`
		}
		if json.Unmarshal([]byte(t.SafeIntent), &in) != nil || !validHexID(in.ArtifactID) || t.Resource != artifactClaim(in.ArtifactID) || t.UUID != "" || t.Incarnation != "" || t.Environment.ImageID != t.ID || p.Environment.ImageID != t.ID || p.Environment.Policy != "" || p.Environment.CatalogAlias != "" {
			return ErrResourceLocked
		}
		obj, e := readArtifact(ctx, tx, t.Layer, in.ArtifactID)
		if e != nil || obj.State != "SEALED" {
			return ErrResourceLocked
		}
		if e = admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o JOIN operation_resource_claims c ON c.operation_id=o.id WHERE o.layer=? AND o.id<>? AND c.resource_key=? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`, t.Layer, t.ID, t.Resource); e != nil {
			return e
		}
		detail = imageEvidencePrefix + t.NativeID + ":" + p.Environment.Fingerprint
	} else {
		if t.OwnedState != "OWNED" || t.UUID == "" || t.UUID != t.Incarnation {
			return ErrResourceLocked
		}
		if _, err := checkGenericRecoveryScopeTx(ctx, tx, t, stream); err != nil {
			return err
		}
		if t.Action == "image_publish" {
			if t.Environment.ImageID != t.ID || p.Environment.ImageID != t.ID || p.Environment.Policy != "" || p.Environment.CatalogAlias != "" {
				return ErrResourceLocked
			}
			detail = imageEvidencePrefix + t.NativeID + ":" + p.Environment.Fingerprint
		} else if t.Action == "box_rebuild" {
			if p.Environment != t.Environment || !validImageFingerprint(t.Environment.Policy) || (t.LifecyclePinStatus != "PINNED" && t.LifecyclePinStatus != "LEGACY_UNPINNED") || p.LifecycleBinding != t.LifecycleBinding {
				return ErrResourceLocked
			}
		} else {
			return ErrInvalid
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE operations SET state='SUCCEEDED',error_class='',updated_at=? WHERE id=? AND state='UNKNOWN' AND updated_at=?", now, t.ID, t.UpdatedAt)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED',?)", t.ID, now, detail)
	return err
}
