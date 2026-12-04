package state

import "context"

// FileLifecycleStamp observes the existing durable lifecycle journal for the
// exact owned Box. It is a read-only fence, not a lock or native snapshot.
// Call before native file access and again after closing its session. A
// changed stamp or unresolved lifecycle action invalidates the observation.
func (s *Store) FileLifecycleStamp(ctx context.Context, box OwnedBox) (int64, error) {
	if box.Project == "" || box.UUID == "" || box.Incarnation == "" || box.Name == "" || box.State != "OWNED" {
		return 0, ErrNotFound
	}
	var owned, busy int
	var stamp int64
	err := s.db.QueryRowContext(ctx,
		"SELECT (SELECT COUNT(*) FROM owned_boxes WHERE project=? AND uuid=? AND incarnation=? AND name=? AND state='OWNED'), "+
			"COALESCE(MAX((SELECT MAX(seq) FROM operation_events WHERE operation_id=o.id)),0), "+
			"COALESCE(MAX(CASE WHEN o.state NOT IN ('SUCCEEDED','FAILED','CANCELLED') THEN 1 ELSE 0 END),0) "+
			"FROM operations o WHERE o.layer=? AND o.resource_key=? AND o.box_uuid=? AND o.incarnation=? "+
			"AND o.action IN ('box_start','box_restart','box_stop','box_delete','box_update')",
		box.Project, box.UUID, box.Incarnation, box.Name,
		box.Project, "box:"+box.Name, box.UUID, box.Incarnation).Scan(&owned, &stamp, &busy)
	if err != nil {
		return 0, err
	}
	if owned != 1 {
		return 0, ErrNotFound
	}
	if busy != 0 {
		return 0, ErrResourceLocked
	}
	return stamp, nil
}
