package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type TransferRef struct {
	BoxID string `json:"box_id"`
	Path  string `json:"path"`
}
type TransferRequest struct {
	Mode             string      `json:"mode"`
	Source           TransferRef `json:"source,omitempty"`
	Destination      TransferRef `json:"destination,omitempty"`
	TransferID       string      `json:"transfer_id,omitempty"`
	Size             int64       `json:"size,omitempty"`
	Offset           int64       `json:"offset,omitempty"`
	SHA256           string      `json:"sha256,omitempty"`
	ChunkBytes       int64       `json:"chunk_bytes,omitempty"`
	MaxRangeAttempts int64       `json:"max_range_attempts,omitempty"`
	ArtifactID       string      `json:"artifact_id,omitempty"`
}
type transferOriginal struct {
	Request     TransferRequest `json:"request"`
	Source      OwnedBox        `json:"source_box,omitempty"`
	Destination OwnedBox        `json:"destination_box"`
}

func validTransferRef(r TransferRef) bool {
	return r.BoxID != "" && len(r.BoxID) <= 64 && len(r.Path) > 1 && len(r.Path) <= 512 && r.Path[0] == '/'
}
func (r TransferRequest) plan() (int64, int64) {
	chunk, attempts := r.ChunkBytes, r.MaxRangeAttempts
	if chunk == 0 {
		chunk = TransferDefaultChunkBytes
	}
	if attempts == 0 {
		attempts = TransferMaxAttempts
	}
	return chunk, attempts
}
func (r TransferRequest) valid() bool {
	if r.Mode != "begin" && (r.ChunkBytes != 0 || r.MaxRangeAttempts != 0) {
		return false
	}
	chunk, attempts := r.plan()
	zero := TransferRef{}
	if r.Mode != "from_artifact" && r.ArtifactID != "" {
		return false
	}
	switch r.Mode {
	case "from_artifact":
		return validHexID(r.ArtifactID) && r.Source == zero && validTransferRef(r.Destination) && r.TransferID == "" && r.Size == 0 && r.Offset == 0 && r.SHA256 == ""
	case "copy":
		return validTransferRef(r.Source) && validTransferRef(r.Destination) && r.TransferID == "" && r.Size == 0 && r.Offset == 0 && r.SHA256 == ""
	case "begin":
		return r.Source == zero && validTransferRef(r.Destination) && r.TransferID == "" && r.Offset == 0 && r.Size >= 0 && r.Size <= TransferMaxBytes && validTransferPlan(r.Size, chunk, attempts) && validTransferHex(r.SHA256, 64) && (r.Size != 0 || r.SHA256 == hashTransferBytes(nil))
	case "chunk":
		return r.Source == zero && r.Destination == zero && validTransferHex(r.TransferID, 32) && r.Size > 0 && r.Size <= TransferChunkBytes && r.Offset >= 0 && r.Offset <= TransferMaxBytes-r.Size && validTransferHex(r.SHA256, 64)
	case "commit", "abort":
		return r.Source == zero && r.Destination == zero && validTransferHex(r.TransferID, 32) && r.Size == 0 && r.Offset == 0 && r.SHA256 == ""
	}
	return false
}
func transferAdmission(a Admission, i transferOriginal) (Admission, error) {
	if !i.Request.valid() || i.Destination.Project != a.Layer || i.Destination.State != "OWNED" || i.Destination.UUID == "" || i.Destination.Name == "" || i.Destination.Incarnation == "" {
		return Admission{}, ErrInvalid
	}
	a.Action = "box_file_transfer"
	a.BoxUUID = i.Destination.UUID
	a.Incarnation = i.Destination.Incarnation
	a.ResourceKey = "box:" + i.Destination.Name
	a.ResourceKeys = []string{"box:" + i.Destination.UUID}
	if i.Request.Mode == "copy" {
		if i.Source.Project != a.Layer || i.Source.State != "OWNED" || i.Source.UUID != i.Request.Source.BoxID || i.Destination.UUID != i.Request.Destination.BoxID {
			return Admission{}, ErrInvalid
		}
		a.ResourceKeys = append(a.ResourceKeys, "box:"+i.Source.UUID, "box:"+i.Source.Name)
	} else if i.Request.Mode == "from_artifact" {
		if i.Destination.UUID != i.Request.Destination.BoxID {
			return Admission{}, ErrInvalid
		}
		a.ResourceKeys = append(a.ResourceKeys, artifactClaim(i.Request.ArtifactID))
	} else if i.Request.Mode == "begin" {
		if i.Request.Destination.BoxID != i.Destination.UUID {
			return Admission{}, ErrInvalid
		}
	} else {
		a.ResourceKeys = append(a.ResourceKeys, "transfer:"+i.Request.TransferID)
	}
	raw, e := json.Marshal(i)
	if e != nil {
		return Admission{}, e
	}
	a.SafeIntent = raw
	a.Transfer = &i
	return a, nil
}

func (s *Store) ReplayFileTransfer(ctx context.Context, a Admission, request TransferRequest) (Receipt, bool, error) {
	if !request.valid() || len(a.Key) < 16 || len(a.Key) > 128 {
		return Receipt{}, false, ErrInvalid
	}
	var raw []byte
	var action string
	e := s.db.QueryRowContext(ctx, "SELECT action,safe_intent FROM operations WHERE layer=? AND actor_id=? AND key_digest=?", a.Layer, a.ActorID, digest(a.Key)).Scan(&action, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return Receipt{}, false, nil
	}
	if e != nil {
		return Receipt{}, false, e
	}
	var i transferOriginal
	if action != "box_file_transfer" || json.Unmarshal(raw, &i) != nil || i.Request != request {
		return Receipt{}, false, ErrConflict
	}
	a, e = transferAdmission(a, i)
	if e != nil {
		return Receipt{}, false, e
	}
	r, e := s.Replay(ctx, a)
	return r, e == nil, e
}

func (s *Store) AdmitFileTransfer(ctx context.Context, a Admission, request TransferRequest, src, dst OwnedBox) (Receipt, error) {
	a, e := transferAdmission(a, transferOriginal{request, src, dst})
	if e != nil {
		return Receipt{}, e
	}
	return s.AdmitScoped(ctx, a)
}
