package native

import (
	"encoding/json"
	"slices"
	"sort"
)

// Only backup rootfs header ownership is normalized. Never apply the
// archive's source idmap to Incus or to the new instance's configuration.
// Incus 7.6's backup writer can retain disk-shifted header IDs when a
// rootfs is archived as backup/container/rootfs. Its ACL/capability xattr
// conversion is separate; do not apply a second shift to those attributes.
type backupIDMapConfig struct {
	LastState string `yaml:"volatile.last_state.idmap"`
}

type backupIDMapEntry struct {
	Isuid    bool
	Isgid    bool
	Hostid   int64
	Nsid     int64
	Maprange int64
}

type backupIDRange struct {
	host   int64
	guest  int64
	length int64
}

type backupOwnership struct {
	uid []backupIDRange
	gid []backupIDRange
}

const backupOwnerLimit int64 = 1 << 31

func orderedBackupRanges(ranges []backupIDRange) bool {
	if len(ranges) == 0 {
		return false
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].host < ranges[j].host })
	for i := 1; i < len(ranges); i++ {
		if ranges[i-1].host+ranges[i-1].length > ranges[i].host {
			return false
		}
	}
	guest := slices.Clone(ranges)
	sort.Slice(guest, func(i, j int) bool { return guest[i].guest < guest[j].guest })
	for i := 1; i < len(guest); i++ {
		if guest[i-1].guest+guest[i-1].length > guest[i].guest {
			return false
		}
	}
	return true
}

func parseBackupOwnership(raw string) (*backupOwnership, error) {
	var entries []backupIDMapEntry
	if json.Unmarshal([]byte(raw), &entries) != nil || len(entries) == 0 || len(entries) > 4096 {
		return nil, archiveFormatError("ARCHIVE_IDMAP")
	}
	m := &backupOwnership{}
	for _, e := range entries {
		if (!e.Isuid && !e.Isgid) || e.Hostid < 0 || e.Nsid < 0 || e.Maprange <= 0 ||
			e.Hostid >= backupOwnerLimit || e.Nsid >= backupOwnerLimit ||
			e.Maprange > backupOwnerLimit-e.Hostid || e.Maprange > backupOwnerLimit-e.Nsid {
			return nil, archiveFormatError("ARCHIVE_IDMAP")
		}
		r := backupIDRange{host: e.Hostid, guest: e.Nsid, length: e.Maprange}
		if e.Isuid {
			m.uid = append(m.uid, r)
		}
		if e.Isgid {
			m.gid = append(m.gid, r)
		}
	}
	if !orderedBackupRanges(m.uid) || !orderedBackupRanges(m.gid) {
		return nil, archiveFormatError("ARCHIVE_IDMAP")
	}
	return m, nil
}

func equalBackupOwnership(a, b *backupOwnership) bool {
	if a == nil || b == nil {
		return a == b
	}
	return slices.Equal(a.uid, b.uid) && slices.Equal(a.gid, b.gid)
}

func mapBackupOwner(ranges []backupIDRange, owner int) (int, bool) {
	n := int64(owner)
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].host+ranges[i].length > n })
	if i == len(ranges) || n < ranges[i].host {
		return 0, false
	}
	return int(ranges[i].guest + n - ranges[i].host), true
}

// A root directory owned by guest 0:0 is the normal portable representation
// and needs no remapping, even if source metadata contains an idmap. For
// a shifted representation require matching maps from both native metadata
// members, a root directory resolving to guest 0:0, and complete coverage
// of every rootfs header owner. Unknown/ambiguous layouts fail before upload.
func matchingBackupOwnership(index, config string, rootUID, rootGID int, uids, gids map[int]struct{}) (*backupOwnership, error) {
	a, err := parseBackupOwnership(index)
	if err != nil {
		return nil, err
	}
	b, err := parseBackupOwnership(config)
	if err != nil || !equalBackupOwnership(a, b) {
		return nil, archiveFormatError("ARCHIVE_IDMAP")
	}
	uid, uok := mapBackupOwner(a.uid, rootUID)
	gid, gok := mapBackupOwner(a.gid, rootGID)
	if !uok || !gok || uid != 0 || gid != 0 {
		return nil, archiveFormatError("ARCHIVE_IDMAP")
	}
	for id := range uids {
		if _, ok := mapBackupOwner(a.uid, id); !ok {
			return nil, archiveFormatError("ARCHIVE_IDMAP")
		}
	}
	for id := range gids {
		if _, ok := mapBackupOwner(a.gid, id); !ok {
			return nil, archiveFormatError("ARCHIVE_IDMAP")
		}
	}
	return a, nil
}
