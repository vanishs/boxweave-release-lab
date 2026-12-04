package state

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// OwnedImage is an independent resource projected from immutable verified
// publication evidence in the existing durable Operation journal. The
// publication original's ID is the resource ID, including for clone images.
// The Box's subsequent deletion does not change this resource's ownership.
type OwnedImage struct {
	ID                 string `json:"image_id"`
	Project            string `json:"project"`
	SourceBoxID        string `json:"source_box_id,omitempty"`
	SourceArtifactID   string `json:"source_artifact_id,omitempty"`
	SourceCatalogAlias string `json:"source_catalog_alias,omitempty"`
	SourceFingerprint  string `json:"source_fingerprint,omitempty"`
	SourceSnapshotID   string `json:"source_snapshot_id,omitempty"`
	Fingerprint        string `json:"fingerprint"`
	NativeID           string `json:"native_operation_id"`
	OriginalState      string `json:"original_state"`
	Alias              string `json:"alias,omitempty"`
}

const imageEvidencePrefix = "ENV_IMAGE:"
const cloneAckPrefix = "ENV_CLONE_ACK:"

func validImageFingerprint(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil && strings.ToLower(s) == s
}

func validEnvironmentNativeID(s string) bool {
	return len(s) == 36 && validActivityBoxID(s)
}

func validPromotionSource(alias, fingerprint string) bool {
	if !validImageFingerprint(fingerprint) || len(alias) > 128 || alias == "" || !validInternalClaimKey("image:"+alias) || strings.Contains(alias, ":") {
		return false
	}
	if !((alias[0] >= 'a' && alias[0] <= 'z') || (alias[0] >= 'A' && alias[0] <= 'Z') || (alias[0] >= '0' && alias[0] <= '9')) {
		return false
	}
	for _, component := range strings.Split(alias, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return true
}
func catalogImageClaim(fp string) string { return "image:catalog:" + fp }

func imageClaim(id string) string { return "image:" + id }

const ownedImageAlias = `COALESCE((SELECT json_extract(a.safe_intent,'$.alias') FROM operations a WHERE a.layer=o.layer AND a.action='image_alias' AND a.state='SUCCEEDED' AND json_valid(a.safe_intent) AND json_extract(a.safe_intent,'$.image_id')=o.id ORDER BY a.rowid DESC LIMIT 1),'')`

const historicalImageSelect = `SELECT o.id,o.layer,
	CASE WHEN o.action='image_publish' THEN o.box_uuid ELSE COALESCE(json_extract(o.safe_intent,'$.clone_source_id'),'') END,
	COALESCE(json_extract(o.safe_intent,'$.import_artifact_id'),''),
 COALESCE(json_extract(o.safe_intent,'$.snapshot_id'),json_extract(o.safe_intent,'$.clone_snapshot_id'),''),
 COALESCE(json_extract(o.safe_intent,'$.catalog_alias'),''), COALESCE(json_extract(o.safe_intent,'$.source_fingerprint'),''),
 o.state,o.action,o.native_operation_id,e.safe_detail,` + ownedImageAlias + `
	FROM operations o JOIN operation_events e ON e.operation_id=o.id
	WHERE substr(e.safe_detail,1,10)='ENV_IMAGE:'
	AND ((o.action IN ('image_publish','image_import','image_promote') AND o.state='SUCCEEDED' AND e.state='SUCCEEDED')
	OR (o.action='box_create' AND json_valid(o.safe_intent) AND (COALESCE(json_extract(o.safe_intent,'$.clone_source_id'),'')!='' OR COALESCE(json_extract(o.safe_intent,'$.import_artifact_id'),'')!='') AND e.state='DISPATCHING'))`

const ownedImageSelect = historicalImageSelect + `
	AND NOT EXISTS(SELECT 1 FROM operations d WHERE d.layer=o.layer AND d.action='image_delete'
	 AND d.resource_key='image:'||o.id AND d.state='SUCCEEDED' AND d.native_operation_id!=''
	 AND json_valid(d.safe_intent) AND json_extract(d.safe_intent,'$.image_id')=o.id)`

func scanOwnedImage(row interface{ Scan(...any) error }) (OwnedImage, error) {
	var image OwnedImage
	var action, originalNative, evidence string
	err := row.Scan(&image.ID, &image.Project, &image.SourceBoxID, &image.SourceArtifactID, &image.SourceSnapshotID, &image.SourceCatalogAlias, &image.SourceFingerprint, &image.OriginalState, &action, &originalNative, &evidence, &image.Alias)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnedImage{}, ErrNotFound
	}
	if err != nil {
		return OwnedImage{}, err
	}
	nativeID, fingerprint, ok := strings.Cut(strings.TrimPrefix(evidence, imageEvidencePrefix), ":")
	if !ok || !validEnvironmentNativeID(nativeID) || !validImageFingerprint(fingerprint) ||
		!validHexID(image.ID) || (action != "image_promote" && image.SourceArtifactID == "" && !validActivityBoxID(image.SourceBoxID)) || (image.SourceArtifactID != "" && (!validHexID(image.SourceArtifactID) || image.SourceBoxID != "" || image.SourceSnapshotID != "" || (action != "box_create" && action != "image_import"))) ||
		((action == "image_publish" || action == "image_import" || action == "image_promote") && originalNative != nativeID) || (image.SourceSnapshotID != "" && !validHexID(image.SourceSnapshotID)) {
		return OwnedImage{}, ErrResourceLocked
	}
	if action == "image_promote" {
		if !validPromotionSource(image.SourceCatalogAlias, image.SourceFingerprint) || image.SourceFingerprint == fingerprint || image.SourceBoxID != "" || image.SourceArtifactID != "" || image.SourceSnapshotID != "" {
			return OwnedImage{}, ErrResourceLocked
		}
	} else if image.SourceCatalogAlias != "" || image.SourceFingerprint != "" {
		return OwnedImage{}, ErrResourceLocked
	}
	image.NativeID, image.Fingerprint = nativeID, fingerprint
	return image, nil
}

func readOwnedImage(ctx context.Context, q credentialRowQuery, project, id string) (OwnedImage, error) {
	if project == "" || !validHexID(id) {
		return OwnedImage{}, ErrInvalid
	}
	return scanOwnedImage(q.QueryRowContext(ctx, ownedImageSelect+" AND o.layer=? AND o.id=?", project, id))
}

// Historical verification must survive independent image deletion. This
// helper is internal to lineage audit, not current image authorization.
func readHistoricalImage(ctx context.Context, tx *sql.Tx, project, id string) (OwnedImage, error) {
	if project == "" || !validHexID(id) {
		return OwnedImage{}, ErrInvalid
	}
	image, err := scanOwnedImage(tx.QueryRowContext(ctx, historicalImageSelect+" AND o.layer=? AND o.id=?", project, id))
	if err != nil {
		return OwnedImage{}, err
	}
	if image.OriginalState != "SUCCEEDED" && image.OriginalState != "FAILED" {
		return OwnedImage{}, ErrResourceLocked
	}
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,10)='ENV_IMAGE:'", id).Scan(&n); err != nil || n != 1 {
		return OwnedImage{}, ErrResourceLocked
	}
	var action, nativeID string
	if err = tx.QueryRowContext(ctx, "SELECT action,native_operation_id FROM operations WHERE id=? AND layer=?", id, project).Scan(&action, &nativeID); err != nil {
		return OwnedImage{}, err
	}
	if action == "box_create" {
		if image.NativeID == nativeID {
			return OwnedImage{}, ErrResourceLocked
		}
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND state='DISPATCHING' AND safe_detail=?", id, cloneAckPrefix+image.NativeID).Scan(&n); err != nil || n != 1 {
			return OwnedImage{}, ErrResourceLocked
		}
	}
	return image, nil
}

func (s *Store) OwnedImage(ctx context.Context, project, id string) (OwnedImage, error) {
	return readOwnedImage(ctx, s.db, project, id)
}

func validOwnedImageAlias(alias string) bool {
	return alias != "" && len(alias) <= 96 && validInternalClaimKey("image:"+alias) && !strings.ContainsAny(alias, ":/")
}

func readOwnedImageByAlias(ctx context.Context, q credentialRowQuery, project, alias string) (OwnedImage, error) {
	if project == "" || !validOwnedImageAlias(alias) {
		return OwnedImage{}, ErrInvalid
	}
	return scanOwnedImage(q.QueryRowContext(ctx, ownedImageSelect+" AND o.layer=? AND "+ownedImageAlias+"=?", project, alias))
}

func (s *Store) OwnedImageByAlias(ctx context.Context, project, alias string) (OwnedImage, error) {
	return readOwnedImageByAlias(ctx, s.db, project, alias)
}

func (s *Store) ListOwnedImages(ctx context.Context, project, after string, limit int) ([]OwnedImage, string, error) {
	if project == "" || (after != "" && !validHexID(after)) || limit < 0 || limit > 50 {
		return nil, "", ErrInvalid
	}
	if limit == 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, ownedImageSelect+" AND o.layer=? AND o.id>? ORDER BY o.id LIMIT ?", project, after, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]OwnedImage, 0, limit)
	next := ""
	for rows.Next() {
		image, err := scanOwnedImage(rows)
		if err != nil {
			return nil, "", err
		}
		if len(out) == limit {
			next = out[len(out)-1].ID
			break
		}
		out = append(out, image)
	}
	return out, next, rows.Err()
}

// EnvironmentBoxHistory is used only to reconstruct immutable replay intent.
// Native effects still require a currently OWNED row in admission and exact
// native UUID at dispatch. A tombstone is never an authority to mutate.
func (s *Store) EnvironmentBoxHistory(ctx context.Context, project, uuid string) (OwnedBox, error) {
	return readEnvironmentBox(ctx, s.db, project, uuid)
}

func readEnvironmentBox(ctx context.Context, q credentialRowQuery, project, uuid string) (OwnedBox, error) {
	var box OwnedBox
	if project == "" || !validActivityBoxID(uuid) {
		return box, ErrInvalid
	}
	err := q.QueryRowContext(ctx, "SELECT uuid,project,name,incarnation,state FROM owned_boxes WHERE project=? AND uuid=?", project, uuid).Scan(&box.UUID, &box.Project, &box.Name, &box.Incarnation, &box.State)
	if errors.Is(err, sql.ErrNoRows) {
		return OwnedBox{}, ErrNotFound
	}
	return box, err
}

// validateEnvironmentAdmissionTx is called after exact original replay and
// inside the same writer transaction as the other resource claims.
func validateEnvironmentAdmissionTx(ctx context.Context, tx *sql.Tx, a Admission, claims []string) error {
	if a.Action == "image_publish" {
		var o struct {
			Description          *string    `json:"description"`
			ExpiresAt            *time.Time `json:"expires_at"`
			CompressionAlgorithm string     `json:"compression_algorithm"`
		}
		if json.Unmarshal(a.SafeIntent, &o) != nil || o.Description != nil && len(*o.Description) > 512 || o.ExpiresAt != nil && (!o.ExpiresAt.After(time.Unix(0, 0)) || o.ExpiresAt.Nanosecond() != 0) || o.CompressionAlgorithm != "" && o.CompressionAlgorithm != "gzip" {
			return ErrInvalid
		}
	}
	var in struct {
		CatalogAlias      string `json:"catalog_alias"`
		SourceFingerprint string `json:"source_fingerprint"`
		ImageID           string `json:"image_id"`
		CloneSourceID     string `json:"clone_source_id"`
		ImportArtifactID  string `json:"import_artifact_id"`
		SnapshotID        string `json:"snapshot_id"`
		CloneSnapshotID   string `json:"clone_snapshot_id"`
		Image             string `json:"image"`
		CloneSourceName   string `json:"clone_source_name"`
		Alias             string `json:"alias"`
	}
	if a.Action == "box_create" || a.Action == "box_rebuild" || a.Action == "image_publish" || a.Action == "image_import" || a.Action == "image_delete" || a.Action == "image_alias" || a.Action == "image_export" || a.Action == "image_promote" {
		if err := json.Unmarshal(a.SafeIntent, &in); err != nil {
			return ErrInvalid
		}
	}
	hasClaim := func(key string) bool {
		for _, claim := range claims {
			if claim == key {
				return true
			}
		}
		return false
	}
	if a.Action == "image_promote" {
		if !validPromotionSource(in.CatalogAlias, in.SourceFingerprint) || a.ResourceKey != catalogImageClaim(in.SourceFingerprint) || !hasClaim(a.ResourceKey) || a.BoxUUID != "" || a.Incarnation != "" || in.ImageID != "" || in.Image != "" || in.Alias != "" || in.ImportArtifactID != "" || in.CloneSourceID != "" || in.CloneSourceName != "" || in.SnapshotID != "" || in.CloneSnapshotID != "" {
			return ErrInvalid
		}
		return nil
	}
	if in.ImageID != "" || a.Action == "image_delete" || a.Action == "image_alias" || a.Action == "image_export" {
		if !hasClaim(imageClaim(in.ImageID)) {
			return ErrInvalid
		}
		image, err := readOwnedImage(ctx, tx, a.Layer, in.ImageID)
		if err != nil {
			return err
		}
		if image.OriginalState != "SUCCEEDED" && image.OriginalState != "FAILED" {
			return ErrResourceLocked
		}
		if a.Action == "image_alias" {
			if a.ResourceKey != imageClaim(image.ID) || a.BoxUUID != "" || a.Incarnation != "" || (in.Alias != "" && !validOwnedImageAlias(in.Alias)) {
				return ErrInvalid
			}
			if in.Alias != "" {
				other, e := readOwnedImageByAlias(ctx, tx, a.Layer, in.Alias)
				if e == nil && other.ID != image.ID {
					return ErrConflict
				}
				if e != nil && !errors.Is(e, ErrNotFound) {
					return e
				}
			}
		}
	}
	if a.Action == "image_export" {
		if !validHexID(in.ImageID) || a.ResourceKey != imageClaim(in.ImageID) || a.BoxUUID != "" || a.Incarnation != "" {
			return ErrInvalid
		}
		return reserveArtifactBytes(ctx, tx, a.Layer, ArtifactMaxBytes)
	}
	if a.Action == "image_publish" || a.Action == "box_rebuild" {
		box, err := readEnvironmentBox(ctx, tx, a.Layer, a.BoxUUID)
		if err != nil {
			return err
		}
		if box.State != "OWNED" || box.Incarnation != a.Incarnation || a.ResourceKey != "box:"+box.Name {
			return ErrNotFound
		}
	}
	if in.SnapshotID != "" {
		if a.Action != "image_publish" {
			return ErrInvalid
		}
		if _, e := readArchiveChild(ctx, tx, a.Layer, a.BoxUUID, "snapshot", in.SnapshotID); e != nil {
			return e
		}
	}
	if in.CloneSnapshotID != "" {
		if a.Action != "box_create" || in.CloneSourceID == "" || in.ImportArtifactID != "" {
			return ErrInvalid
		}
		if _, e := readArchiveChild(ctx, tx, a.Layer, in.CloneSourceID, "snapshot", in.CloneSnapshotID); e != nil {
			return e
		}
	}
	if a.Action == "image_import" && (in.ImportArtifactID == "" || a.BoxUUID != "" || a.Incarnation != "" || a.ResourceKey != artifactClaim(in.ImportArtifactID)) {
		return ErrInvalid
	}
	if in.ImportArtifactID != "" {
		if (a.Action != "box_create" && a.Action != "image_import") || in.Image != "" || in.ImageID != "" || in.CloneSourceID != "" || in.CloneSourceName != "" || !hasClaim(artifactClaim(in.ImportArtifactID)) {
			return ErrInvalid
		}
		obj, e := readArtifact(ctx, tx, a.Layer, in.ImportArtifactID)
		if e != nil {
			return e
		}
		if (obj.Kind != "instance_backup" && obj.Kind != "image") || obj.State != "SEALED" {
			return ErrState
		}
	}
	if in.CloneSourceID != "" || in.CloneSourceName != "" {
		if a.Action != "box_create" || in.ImageID != "" || !hasClaim("box:"+in.CloneSourceName) || a.ResourceKey == "box:"+in.CloneSourceName {
			return ErrInvalid
		}
		box, err := readEnvironmentBox(ctx, tx, a.Layer, in.CloneSourceID)
		if err != nil {
			return err
		}
		if box.State != "OWNED" || box.Name != in.CloneSourceName || box.Incarnation != box.UUID {
			return ErrNotFound
		}
		if err = admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o WHERE o.layer=? AND o.box_uuid=? AND o.incarnation=? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN') AND NOT EXISTS(SELECT 1 FROM recovery_audit r WHERE r.operation_id=o.id AND r.decision='RELEASED')`, a.Layer, box.UUID, box.Incarnation); err != nil {
			return err
		}
	}
	// A source is claimed by name and UUID. This also covers a caller whose
	// domain admission has only a Box UUID, rather than a native name claim.
	if a.BoxUUID != "" {
		if err := admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o WHERE o.layer=? AND o.action='box_create' AND json_valid(o.safe_intent) AND json_extract(o.safe_intent,'$.clone_source_id')=? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN') AND NOT EXISTS(SELECT 1 FROM recovery_audit r WHERE r.operation_id=o.id AND r.decision='RELEASED')`, a.Layer, a.BoxUUID); err != nil {
			return err
		}
	}
	return nil
}

// FinalizePublishedImage commits independent resource ownership and original
// terminal receipt together; a native operation response alone is not proof.
func (s *Store) FinalizePublishedImage(ctx context.Context, id, nativeID, fingerprint string) error {
	if !validHexID(id) || !validEnvironmentNativeID(nativeID) || !validImageFingerprint(fingerprint) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixNano()
	res, err := tx.ExecContext(ctx, "UPDATE operations SET state='SUCCEEDED',error_class='',updated_at=? WHERE id=? AND state='VERIFYING' AND native_operation_id=? AND ((action='image_publish' AND box_uuid!='' AND box_uuid=incarnation) OR (action IN ('image_import','image_promote') AND box_uuid='' AND incarnation='' AND (action!='image_promote' OR json_extract(safe_intent,'$.source_fingerprint')<>?)))", now, id, nativeID, fingerprint)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrState
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED',?)", id, now, imageEvidencePrefix+nativeID+":"+fingerprint); err != nil {
		return err
	}
	return tx.Commit()
}

// cloneStageTx checks exact original phase/intent before recording a child
// native effect. Its native ID is distinct from the eventual target Create.
func cloneStageTx(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var layer, raw string
	err := tx.QueryRowContext(ctx, "SELECT layer,safe_intent FROM operations WHERE id=? AND action='box_create' AND state='DISPATCHING' AND native_operation_id='' AND box_uuid=''", id).Scan(&layer, &raw)
	if err != nil {
		return "", err
	}
	var in ScopedCreateIntent
	if json.Unmarshal([]byte(raw), &in) != nil || in.Schema != 2 || in.Project != layer || ((in.CloneSourceID == "" || in.CloneSourceName == "") && in.ImportArtifactID == "") {
		return "", ErrState
	}
	return layer, nil
}

func (s *Store) RecordClonePublicationAck(ctx context.Context, id, nativeID string) error {
	if !validEnvironmentNativeID(nativeID) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	layer, err := cloneStageTx(ctx, tx, id)
	if err != nil {
		return err
	}
	// The exclusive image claim is also a durable one-dispatch sentinel.
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_resource_claims(operation_id,layer,resource_key) VALUES(?,?,?)", id, layer, imageClaim(id)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'DISPATCHING',?)", id, time.Now().UnixNano(), cloneAckPrefix+nativeID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordClonePublishedImage(ctx context.Context, id, nativeID, fingerprint string) error {
	if !validEnvironmentNativeID(nativeID) || !validImageFingerprint(fingerprint) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = cloneStageTx(ctx, tx, id); err != nil {
		return err
	}
	var ack, existing int
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(safe_detail=?),0),COALESCE(SUM(substr(safe_detail,1,10)='ENV_IMAGE:'),0) FROM operation_events WHERE operation_id=? AND state='DISPATCHING'", cloneAckPrefix+nativeID, id).Scan(&ack, &existing); err != nil {
		return err
	}
	if ack != 1 || existing != 0 {
		return ErrState
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'DISPATCHING',?)", id, time.Now().UnixNano(), imageEvidencePrefix+nativeID+":"+fingerprint); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordRebuildPreparation persists the exact image and retained-policy
// witness before the destructive dispatch. No alias is re-resolved on retry.
func (s *Store) RecordRebuildPreparation(ctx context.Context, id, fingerprint, policy string) error {
	if !validImageFingerprint(fingerprint) || !validImageFingerprint(policy) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var token, actor string
	if err = tx.QueryRowContext(ctx, "SELECT token_id,actor_id FROM operations WHERE id=? AND action='box_rebuild' AND state='DISPATCHING' AND native_operation_id=''", id).Scan(&token, &actor); err != nil {
		return err
	}
	active, err := activeCredentialForActor(ctx, tx, actor, token)
	if err != nil || !active {
		return ErrRevoked
	}
	var existing int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM operation_events WHERE operation_id=? AND substr(safe_detail,1,12)='ENV_REBUILD:'", id).Scan(&existing); err != nil || existing != 0 {
		return ErrState
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'DISPATCHING',?)", id, time.Now().UnixNano(), "ENV_REBUILD:"+fingerprint+":"+policy); err != nil {
		return err
	}
	return tx.Commit()
}
