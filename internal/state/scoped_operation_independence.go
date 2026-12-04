package state

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"unicode/utf8"

	"github.com/vanishs/boxweave/internal/peerscope"
)

// Only the exact typed native Update intent with no other requested changes
// qualifies. Explicit false/zero is not omission. Unknown fields fail closed.
func descriptionOnlyUpdate(raw []byte, uuid string) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || len(top) != 2 || uuid == "" {
		return false
	}
	var id string
	var changes map[string]json.RawMessage
	if json.Unmarshal(top["box_id"], &id) != nil || id != uuid || json.Unmarshal(top["changes"], &changes) != nil {
		return false
	}
	var description string
	if len(changes["Description"]) == 0 || changes["Description"][0] != '"' || json.Unmarshal(changes["Description"], &description) != nil || !utf8.ValidString(description) || len(description) > 512 {
		return false
	}
	for k, v := range changes {
		switch k {
		case "Description":
		case "CPU", "MemoryMiB", "DiskGiB", "Nesting", "Internet":
			if !bytes.Equal(v, []byte("null")) {
				return false
			}
		case "Options":
			if !bytes.Equal(v, []byte("{}")) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// This is an independence predicate, not recovery or release. Reuse the
// exact original/quarantine claim proof and require a separate, fully pinned
// owned target. The original's state, claims and recovery evidence stay intact.
func independentUnknownCreateForBox(ctx context.Context, tx *sql.Tx, block AdmissionBlock, project, uuid, inc, resource string) bool {
	if block.State != "UNKNOWN" || uuid == "" || inc != uuid || !validActivityBoxID(uuid) {
		return false
	}
	var bridge string
	if err := tx.QueryRowContext(ctx, `SELECT json_extract(safe_intent,'$.bridge') FROM operations WHERE id=? AND layer=? AND action='box_create' AND state='UNKNOWN' AND json_valid(safe_intent)`, block.OriginalID, project).Scan(&bridge); err != nil {
		return false
	}
	p, err := readScopedCreateOriginalTxAuthority(ctx, tx, block.OriginalID, project, bridge, "UNKNOWN", true)
	if err != nil || p.Intent.ImageID != "" || p.Intent.CloneSourceID != "" || p.Intent.CloneSourceName != "" || p.Intent.CloneSnapshotID != "" || p.Intent.ImportArtifactID != "" || resource == "box:"+p.Intent.Name {
		return false
	}
	var owned int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM owned_boxes WHERE project=? AND uuid=? AND incarnation=? AND state='OWNED' AND 'box:'||name=?", project, uuid, inc, resource).Scan(&owned); err != nil || owned != 1 {
		return false
	}
	pinned, err := verifyDeletePinned(ctx, tx, project, uuid, inc)
	if err != nil || !pinned {
		return false
	}
	var target VerifiedCreateBinding
	if err = tx.QueryRowContext(ctx, "SELECT bridge,acl,mac,ipv4,ipv6 FROM network_bindings WHERE project=? AND box_uuid=? AND incarnation=? AND nic='eth0' AND state='PINNED'", project, uuid, inc).Scan(&target.Bridge, &target.ACL, &target.MAC, &target.IPv4, &target.IPv6); err != nil {
		return false
	}
	acl, err := peerscope.ACLName(project, bridge, uuid)
	if err != nil || target.Bridge != bridge || target.ACL != acl || target.MAC == p.Quarantine.MAC || target.IPv4 == p.Quarantine.IPv4 || target.IPv6 == p.Quarantine.IPv6 {
		return false
	}
	return true
}

// Volume attachment has two independent claims: the exact owned volume and
// the target Box name. The normal volume admission validator still checks
// both claims, attachment history and the full typed intent transactionally.
func independentCreateAdmissionTarget(a Admission) (string, bool) {
	switch a.Action {
	case "box_update":
		return a.ResourceKey, descriptionOnlyUpdate(a.SafeIntent, a.BoxUUID)
	case "volume_attach", "volume_detach":
		var in VolumeIntent
		if json.Unmarshal(a.SafeIntent, &in) != nil || in.BoxID != a.BoxUUID || in.BoxID != a.Incarnation || !validHexID(in.VolumeID) || a.ResourceKey != volumeClaim(in.VolumeID) || len(a.ResourceKeys) != 1 {
			return "", false
		}
		canonical, e := json.Marshal(in)
		if e != nil || !bytes.Equal(canonical, a.SafeIntent) {
			return "", false
		}
		return a.ResourceKeys[0], true
	default:
		return "", false
	}
}
