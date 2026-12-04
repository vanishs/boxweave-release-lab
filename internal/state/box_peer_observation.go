package state

import (
	"context"
	"strings"
)

// BoxPeerDirection describes a durable claim, not live ACL verification.
type BoxPeerDirection struct {
	SourceBoxID string `json:"source_box_id"`
	TargetBoxID string `json:"target_box_id"`
	State       string `json:"state"`
	OperationID string `json:"operation_id"`
	Desired     bool   `json:"desired"`
}

func (s *Store) ListBoxPeerDirections(ctx context.Context, project, boxID, cursor string, limit int) ([]BoxPeerDirection, string, error) {
	if project == "" || !validActivityBoxID(boxID) || limit < 1 || limit > 20 {
		return nil, "", ErrInvalid
	}
	if cursor != "" {
		a, b, ok := strings.Cut(cursor, ":")
		if !ok || !validActivityBoxID(a) || !validActivityBoxID(b) {
			return nil, "", ErrInvalid
		}
	}
	rows, e := s.db.QueryContext(ctx, `SELECT g.source_uuid,g.target_uuid,g.status,g.operation_id,g.desired FROM peer_grants g
 JOIN owned_boxes a ON a.project=g.project AND a.uuid=g.source_uuid AND a.incarnation=g.source_incarnation AND a.state='OWNED'
 JOIN owned_boxes b ON b.project=g.project AND b.uuid=g.target_uuid AND b.incarnation=g.target_incarnation AND b.state='OWNED'
 WHERE g.project=? AND (g.source_uuid=? OR g.target_uuid=?) AND (g.source_uuid||':'||g.target_uuid)>?
 ORDER BY g.source_uuid,g.target_uuid LIMIT ?`, project, boxID, boxID, cursor, limit+1)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	out := []BoxPeerDirection{}
	next := ""
	for rows.Next() {
		var d BoxPeerDirection
		if e = rows.Scan(&d.SourceBoxID, &d.TargetBoxID, &d.State, &d.OperationID, &d.Desired); e != nil {
			return nil, "", e
		}
		if len(out) == limit {
			last := out[len(out)-1]
			next = last.SourceBoxID + ":" + last.TargetBoxID
			break
		}
		out = append(out, d)
	}
	return out, next, rows.Err()
}
