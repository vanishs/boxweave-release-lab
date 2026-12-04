package state

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/vanishs/boxweave/internal/peerscope"
)

// V2 is explicitly distinct from the legacy directly-starting Create.
// Options are controller-validated typed JSON, never Root native input.
type ScopedCreateIntent struct {
	Schema           int             `json:"schema"`
	Project          string          `json:"project"`
	Bridge           string          `json:"bridge"`
	Name             string          `json:"name"`
	Start            bool            `json:"start"`
	Internet         bool            `json:"internet"`
	BootAutostart    bool            `json:"boot_autostart"`
	CPU              int             `json:"cpu"`
	MemoryMiB        int64           `json:"memory_mib"`
	DiskGiB          int64           `json:"disk_gib"`
	Image            string          `json:"image,omitempty"`
	ImageID          string          `json:"image_id,omitempty"`
	CloneSourceID    string          `json:"clone_source_id,omitempty"`
	CloneSourceName  string          `json:"clone_source_name,omitempty"`
	CloneSnapshotID  string          `json:"clone_snapshot_id,omitempty"`
	ImportArtifactID string          `json:"import_artifact_id,omitempty"`
	Nesting          bool            `json:"nesting"`
	Options          json.RawMessage `json:"instance_options"`
	Description      *string         `json:"description,omitempty"`
}

type ScopedCreateOriginalProof struct {
	OriginalID, NativeID string
	Intent               ScopedCreateIntent
	Quarantine           VerifiedCreateBinding

	ImageFingerprint string `json:",omitempty"`
}

// Read the native Create receipt and exact pre-reserved static tuple in one
// snapshot. No native UUID is supplied by the restricted actor.
func readScopedCreateOriginalTx(ctx context.Context, tx *sql.Tx, id, project, bridge string) (ScopedCreateOriginalProof, error) {
	return readScopedCreateOriginalTxPhase(ctx, tx, id, project, bridge, "VERIFYING")
}

func readScopedCreateOriginalTxPhase(ctx context.Context, tx *sql.Tx, id, project, bridge, expected string) (ScopedCreateOriginalProof, error) {
	return readScopedCreateOriginalTxAuthority(ctx, tx, id, project, bridge, expected, false)
}

// The separate, root-local abandonment route needs historical actor
// attribution, not renewed authority for the original remote caller.
func readScopedCreateOriginalTxAuthority(ctx context.Context, tx *sql.Tx, id, project, bridge, expected string, localDiscard bool) (ScopedCreateOriginalProof, error) {
	var zero ScopedCreateOriginalProof
	if expected != "VERIFYING" && expected != "UNKNOWN" {
		return zero, ErrInvalid
	}
	if !validHexID(id) || !strings.HasPrefix(project, "user-") || !auditName(project) || !auditName(bridge) {
		return zero, ErrInvalid
	}
	var action, phase, layer, resource, uuid, inc, nativeID, actor, token string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT action,state,layer,resource_key,box_uuid,incarnation,native_operation_id,actor_id,token_id,safe_intent FROM operations WHERE id=?`, id).Scan(&action, &phase, &layer, &resource, &uuid, &inc, &nativeID, &actor, &token, &raw)
	if err != nil {
		return zero, err
	}
	var intent ScopedCreateIntent
	if json.Unmarshal(raw, &intent) != nil {
		return zero, ErrResourceLocked
	}
	canonical, err := json.Marshal(intent)
	if err != nil || !bytes.Equal(canonical, raw) || intent.Schema != 2 || intent.Project != project || intent.Bridge != bridge ||
		!auditName(intent.Name) || resource != "box:"+intent.Name || action != "box_create" || phase != expected ||
		layer != project || uuid != "" || inc != "" || nativeID == "" || actor == "" || token == "" ||
		intent.CPU < 1 || intent.CPU > 64 || intent.MemoryMiB < 128 || intent.MemoryMiB > 262144 || intent.DiskGiB < 2 || intent.DiskGiB > 2048 ||
		intent.Description != nil && len(*intent.Description) > 512 || len(intent.Options) == 0 || len(intent.Options) > 4096 || intent.Options[0] != '{' {
		return zero, ErrResourceLocked
	}
	if expected == "UNKNOWN" {
		var released int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM recovery_audit WHERE operation_id=? AND decision='RELEASED'", id).Scan(&released); err != nil || released != 0 {
			return zero, ErrResourceLocked
		}
	}
	if localDiscard {
		var n int
		if expected != "UNKNOWN" || !validHexID(actor) || !validHexID(token) {
			return zero, ErrResourceLocked
		}
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM credentials c
			LEFT JOIN oauth_access a ON a.token_id=c.id
			LEFT JOIN oauth_grants g ON g.id=a.grant_id
			WHERE c.id=? AND COALESCE(a.grant_id,c.id)=?
			AND (a.grant_id IS NULL OR g.id=a.grant_id)`, token, actor).Scan(&n)
		if err != nil || n != 1 {
			return zero, ErrResourceLocked
		}
	} else {
		active, err := activeCredentialForActor(ctx, tx, actor, token)
		if err != nil || !active {
			return zero, ErrRevoked
		}
	}
	extra := map[string]bool{}
	fingerprint := ""
	if intent.ImageID != "" {
		if intent.Image != "" || intent.CloneSourceID != "" || intent.CloneSourceName != "" || intent.ImportArtifactID != "" {
			return zero, ErrResourceLocked
		}
		image, e := readOwnedImage(ctx, tx, project, intent.ImageID)
		if e != nil {
			return zero, e
		}
		fingerprint = image.Fingerprint
		extra[imageClaim(intent.ImageID)] = true
	}
	if intent.CloneSourceID != "" || intent.CloneSourceName != "" {
		if intent.Image != "" || intent.ImageID != "" || intent.CloneSourceName == intent.Name {
			return zero, ErrResourceLocked
		}
		box, e := readEnvironmentBox(ctx, tx, project, intent.CloneSourceID)
		if e != nil || box.State != "OWNED" || box.Name != intent.CloneSourceName || box.Incarnation != box.UUID {
			return zero, ErrResourceLocked
		}
		image, e := readOwnedImage(ctx, tx, project, id)
		if e != nil || image.SourceBoxID != box.UUID || image.SourceSnapshotID != intent.CloneSnapshotID {
			return zero, ErrResourceLocked
		}
		fingerprint = image.Fingerprint
		extra["box:"+box.Name] = true
		extra[imageClaim(id)] = true
	}
	if intent.ImportArtifactID != "" {
		if intent.Image != "" || intent.ImageID != "" || intent.CloneSourceID != "" || intent.CloneSourceName != "" {
			return zero, ErrResourceLocked
		}
		obj, e := readArtifact(ctx, tx, project, intent.ImportArtifactID)
		if e != nil || (obj.Kind != "instance_backup" && obj.Kind != "image") || obj.State != "SEALED" {
			return zero, ErrResourceLocked
		}
		image, e := readOwnedImage(ctx, tx, project, id)
		if e != nil || image.SourceArtifactID != intent.ImportArtifactID {
			return zero, ErrResourceLocked
		}
		fingerprint = image.Fingerprint
		extra[artifactClaim(intent.ImportArtifactID)] = true
		extra[imageClaim(id)] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT resource_key,layer FROM operation_resource_claims WHERE operation_id=?`, id)
	if err != nil {
		return zero, err
	}
	defer rows.Close()
	pin := VerifiedCreateBinding{Bridge: bridge}
	prefix := "create-pin:" + bridge + ":"
	seen := map[string]bool{}
	for rows.Next() {
		var key, l string
		if err = rows.Scan(&key, &l); err != nil {
			return zero, err
		}
		if l != project || seen[key] {
			return zero, ErrResourceLocked
		}
		seen[key] = true
		if key == resource || extra[key] {
			continue
		}
		if !strings.HasPrefix(key, prefix) {
			return zero, ErrResourceLocked
		}
		kind, value, ok := strings.Cut(strings.TrimPrefix(key, prefix), ":")
		if !ok {
			return zero, ErrResourceLocked
		}
		switch kind {
		case "acl":
			if pin.ACL != "" {
				return zero, ErrResourceLocked
			}
			pin.ACL = value
		case "mac":
			if pin.MAC != "" {
				return zero, ErrResourceLocked
			}
			pin.MAC = value
		case "v4":
			if pin.IPv4 != "" {
				return zero, ErrResourceLocked
			}
			pin.IPv4 = value
		case "v6":
			if pin.IPv6 != "" {
				return zero, ErrResourceLocked
			}
			pin.IPv6 = value
		default:
			return zero, ErrResourceLocked
		}
	}
	if err = rows.Err(); err != nil {
		return zero, err
	}
	if len(seen) != 5+len(extra) || !seen[resource] || !pin.valid() || pin.ACL != peerscope.QuarantineACL {
		return zero, ErrResourceLocked
	}
	for key := range extra {
		if !seen[key] {
			return zero, ErrResourceLocked
		}
	}
	if err = rows.Close(); err != nil {
		return zero, err
	}
	var busy int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM operations WHERE layer=? AND id<>? AND action IN ('box_create','box_delete','box_peer_set','box_update','box_rebuild') AND state IN ('DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`, project, id).Scan(&busy); err != nil || busy != 0 {
		return zero, ErrResourceLocked
	}
	if _, err = readScopedTerminalPeerPolicyTx(ctx, tx, project, bridge); err != nil {
		return zero, ErrResourceLocked
	}
	return ScopedCreateOriginalProof{OriginalID: id, NativeID: nativeID, Intent: intent, Quarantine: pin, ImageFingerprint: fingerprint}, nil
}

// ReadRootScopedCreateOriginal exposes only an exact original on a protected
// read-only ledger connection, never an arbitrary native mutation request.
func (s *Store) ReadRootScopedCreateOriginal(ctx context.Context, id, project, bridge string) (ScopedCreateOriginalProof, error) {
	return s.readRootScopedCreateOriginalPhase(ctx, id, project, bridge, "VERIFYING")
}

func (s *Store) ReadRootScopedCreateUnknownOriginal(ctx context.Context, id, project, bridge string) (ScopedCreateOriginalProof, error) {
	return s.readRootScopedCreateOriginalPhase(ctx, id, project, bridge, "UNKNOWN")
}

func (s *Store) readRootScopedCreateOriginalPhase(ctx context.Context, id, project, bridge, expected string) (ScopedCreateOriginalProof, error) {
	var zero ScopedCreateOriginalProof
	if s == nil || s.db == nil || !s.IsNetworkAuditReadOnly() {
		return zero, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	p, err := readScopedCreateOriginalTxPhase(ctx, tx, id, project, bridge, expected)
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(); err != nil {
		return zero, err
	}
	return p, nil
}

// Exchange only the provisional ACL claim after independently verifying
// the native UUID and derived ACL. Address and MAC holds never change.
// This must be within the same transaction as original Create finalization.
func exchangeScopedCreateACL(ctx context.Context, tx *sql.Tx, id, project, name, uuid string, b VerifiedCreateBinding) error {
	return exchangeScopedCreateACLPhase(ctx, tx, id, project, name, uuid, b, "VERIFYING")
}

func exchangeScopedCreateACLPhase(ctx context.Context, tx *sql.Tx, id, project, name, uuid string, b VerifiedCreateBinding, expected string) error {
	p, err := readScopedCreateOriginalTxPhase(ctx, tx, id, project, b.Bridge, expected)
	if err != nil {
		return err
	}
	acl, err := peerscope.ACLName(project, b.Bridge, uuid)
	if err != nil || b.ACL != acl || p.Intent.Name != name || p.Quarantine.Bridge != b.Bridge ||
		p.Quarantine.MAC != b.MAC || p.Quarantine.IPv4 != b.IPv4 || p.Quarantine.IPv6 != b.IPv6 ||
		p.Quarantine.ACL == b.ACL {
		return ErrResourceLocked
	}
	oldKey := p.Quarantine.reservationKeys()[3]
	newKey := b.reservationKeys()[3]
	var n int
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM network_bindings WHERE bridge=? AND acl=?)+(SELECT COUNT(*) FROM operation_resource_claims WHERE resource_key=?)`, b.Bridge, b.ACL, newKey).Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return ErrResourceLocked
	}
	res, err := tx.ExecContext(ctx, `UPDATE operation_resource_claims SET resource_key=? WHERE operation_id=? AND layer=? AND resource_key=?`, newKey, id, project, oldKey)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrResourceLocked
	}
	return nil
}
func scopedCreateIntentSchema(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT safe_intent FROM operations WHERE id=?", id).Scan(&raw); err != nil {
		return 0, err
	}
	var hdr struct {
		Schema int `json:"schema"`
	}
	if json.Unmarshal(raw, &hdr) != nil {
		return 0, ErrInvalid
	}
	return hdr.Schema, nil
}

func scopedCreateAdmissionBarrier(ctx context.Context, tx *sql.Tx, a Admission) error {
	if a.Action != "box_create" && a.Action != "box_delete" && a.Action != "box_update" && a.Action != "box_peer_set" && a.Action != "box_rebuild" && a.Action != "volume_attach" && a.Action != "volume_detach" {
		return nil
	}
	const pendingCreate = `SELECT o.id,o.state FROM operations o WHERE o.layer=? AND o.action='box_create' AND json_valid(o.safe_intent) AND json_extract(o.safe_intent,'$.schema')=2 AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`
	if e := admissionBlock(ctx, tx, pendingCreate, a.Layer); e != nil {
		var blocker AdmissionBlock
		resource, independent := independentCreateAdmissionTarget(a)
		if !errors.As(e, &blocker) || !independent ||
			!independentUnknownCreateForBox(ctx, tx, blocker, a.Layer, a.BoxUUID, a.Incarnation, resource) {
			return e
		}
		// Ignore only the exact independently proven original, not all
		// UNKNOWNs or other live Creates.
		if e = admissionBlock(ctx, tx, pendingCreate+" AND o.id<>?", a.Layer, blocker.OriginalID); e != nil {
			return e
		}
	}
	if a.Action != "box_create" {
		return nil
	}
	var h struct {
		Schema int `json:"schema"`
	}
	if json.Unmarshal(a.SafeIntent, &h) != nil || h.Schema != 2 {
		return nil
	}
	capacity, e := readScopedIdentityCapacity(ctx, tx, a.Layer)
	if e != nil {
		return e
	}
	if capacity.RemainingNewIdentities == 0 {
		return ErrScopedIdentityCapacity
	}
	return admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o WHERE o.layer=? AND o.action IN ('box_create','box_delete','box_update','box_peer_set','box_rebuild','volume_attach','volume_detach') AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`, a.Layer)
}
