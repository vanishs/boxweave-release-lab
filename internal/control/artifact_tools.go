package control

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"github.com/vanishs/boxweave/internal/native"
	"io"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/state"
)

// Bound the duplicated legacy/structured response below the guest-file
// workflow's 512 KiB wire budget; upload requests have no duplicate payload.
const artifactReadMaxBytes int64 = 128 << 10

type artifactApplyInput struct {
	mutationBase
	Action string `json:"action"`
	state.ArtifactIntent
	ContentBase64 string `json:"content_base64,omitempty"`
}
type artifactReadInput struct {
	Mode       string `json:"mode"`
	ArtifactID string `json:"artifact_id,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Offset     int64  `json:"offset,omitempty"`
	Length     int64  `json:"length,omitempty"`
}
type artifactWireRange struct {
	ArtifactID    string `json:"artifact_id"`
	Offset        int64  `json:"offset"`
	NextOffset    int64  `json:"next_offset"`
	SHA256        string `json:"sha256"`
	EOF           bool   `json:"eof"`
	ContentBase64 string `json:"content_base64"`
}
type artifactReadResult struct {
	TrackingID          string             `json:"tracking_id"`
	Artifacts           []state.Artifact   `json:"artifacts,omitempty"`
	NextCursor          string             `json:"next_cursor,omitempty"`
	Range               *artifactWireRange `json:"range,omitempty"`
	MaxArtifactBytes    int64              `json:"max_artifact_bytes"`
	MaxUploadChunkBytes int64              `json:"max_upload_chunk_bytes"`
	MaxReadChunkBytes   int64              `json:"max_read_chunk_bytes"`
	MaxRanges           int                `json:"max_ranges"`
}

func (s *Service) registerArtifactTools(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "artifact_read", Description: "List, inspect or read a managed Artifact (mode=list/detail/read): portable image, instance backup or exported regular file. Only sealed Artifacts expose data. Read returns up to 131072 bytes as inline base64 with range digest, next_offset and eof, not an attachment. Independent of Box lifetime; declared archive kind is not format proof.", Annotations: readToolAnnotations()}, s.readArtifact)
	addStrictTool(server, &mcp.Tool{Name: "artifact_apply", Description: "Stage a portable image or instance_backup (action=begin/chunk/commit/abort/delete), or export an owned guest regular file (from_file, source_box_id and source_path). Begin declares kind, size, sha256 and optional chunk_bytes/max_range_attempts; poll operation_get for artifact_id (OPEN, not sealed). Chunk requires the next offset, size, sha256 and content_base64. Commit verifies the full digest. Abort removes open staging; delete removes sealed bytes. Use artifact_read for limits and status. Seal is not archive-format validation or import.", Annotations: mutationAnnotations(true)}, s.applyArtifact)
}
func (s *Service) readArtifact(ctx context.Context, req *mcp.CallToolRequest, in artifactReadInput) (*mcp.CallToolResult, artifactReadResult, error) {
	out := artifactReadResult{MaxArtifactBytes: state.ArtifactMaxBytes, MaxUploadChunkBytes: state.ArtifactChunkBytes, MaxReadChunkBytes: artifactReadMaxBytes, MaxRanges: state.ArtifactMaxRanges}
	p, e := s.requestPrincipal(req)
	if e != nil {
		return nil, out, e
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch in.Mode {
	case "list":
		if in.ArtifactID != "" || in.Offset != 0 || in.Length != 0 {
			return nil, out, state.ErrInvalid
		}
		out.Artifacts, out.NextCursor, e = s.Store.ListArtifacts(ctx, p.Layer, in.Cursor, in.Limit)
	case "detail":
		if in.ArtifactID == "" || in.Cursor != "" || in.Limit != 0 || in.Offset != 0 || in.Length != 0 {
			return nil, out, state.ErrInvalid
		}
		var a state.Artifact
		a, e = s.Store.Artifact(ctx, p.Layer, in.ArtifactID)
		if e == nil {
			out.Artifacts = []state.Artifact{a}
		}
	case "read":
		if in.ArtifactID == "" || in.Cursor != "" || in.Limit != 0 || in.Length < 0 || in.Length > artifactReadMaxBytes {
			return nil, out, state.ErrInvalid
		}
		if in.Length == 0 {
			in.Length = artifactReadMaxBytes
		}
		var r state.ArtifactRange
		r, e = s.Store.ReadArtifactRange(ctx, p.Layer, in.ArtifactID, in.Offset, in.Length)
		if e == nil {
			out.Range = &artifactWireRange{ArtifactID: r.ArtifactID, Offset: r.Offset, NextOffset: r.NextOffset, SHA256: r.SHA256, EOF: r.EOF, ContentBase64: base64.StdEncoding.EncodeToString(r.Data)}
		}
	default:
		return nil, out, state.ErrInvalid
	}
	if e != nil {
		return nil, out, e
	}
	out.TrackingID, e = newTrackingID()
	if e != nil {
		return nil, out, e
	}
	return privateReadReply(ctx, s, p.TokenID, out)
}
func (s *Service) applyArtifact(ctx context.Context, req *mcp.CallToolRequest, in artifactApplyInput) (*mcp.CallToolResult, state.Receipt, error) {
	var zero state.Receipt
	p, e := s.requestPrincipal(req)
	if e != nil {
		return nil, zero, e
	}
	action := "artifact_" + in.Action
	if !state.IsArtifactAction(action) {
		return nil, zero, state.ErrInvalid
	}
	if in.Action == "from_file" {
		if !validWorkflowPath(in.SourcePath) || in.SourceBoxID == "" || in.ArtifactID != "" || in.Kind != "" || in.Size != 0 || in.Offset != 0 || in.SHA256 != "" || in.ContentBase64 != "" {
			return nil, zero, state.ErrInvalid
		}
		r, dup, e := s.replayNative(ctx, req, action, in.IdempotencyKey, in.SourceBoxID, in.WorkRef, in.AgentRef, in.ArtifactIntent)
		if e != nil {
			return nil, r, e
		}
		if dup {
			return &mcp.CallToolResult{}, r, nil
		}
		box, e := s.readOwnedFor(ctx, p, in.SourceBoxID)
		if e != nil {
			return nil, zero, e
		}
		meta, e := s.Native.StatGuestFile(ctx, box.Name, box.UUID, in.SourcePath)
		if e != nil {
			return nil, zero, e
		}
		if meta.Type != "file" || meta.Size < 0 {
			return nil, zero, inputFieldFailure("source_path", "Source must be a regular file.")
		}
		if meta.Size > native.MaxGuestTransferBytes {
			return nil, zero, failure("FILE_TRANSFER_SIZE_LIMIT", "CAPACITY", "NOT_ADMITTED", "Source exceeds the 128 MiB guest-file transfer limit.", noNext("CORRECT_INPUT"))
		}
		r, e = s.admitNative(ctx, req, action, in.IdempotencyKey, box.UUID, box.Incarnation, "box:"+box.Name, in.WorkRef, in.AgentRef, in.ArtifactIntent)
		if e != nil {
			return nil, r, e
		}
		if !r.Duplicate {
			e = s.worker().SubmitFileArtifact(r.ID, func(ctx context.Context, w io.WriteSeeker) (int64, error) {
				if e := s.Store.RequireActiveTokenID(ctx, p.TokenID); e != nil {
					return 0, e
				}
				observed, e := s.Native.ExportGuestFile(ctx, box.Name, box.UUID, in.SourcePath, w)
				if e != nil {
					return 0, e
				}
				if e = s.Store.RequireActiveTokenID(ctx, p.TokenID); e != nil {
					return 0, e
				}
				return observed.Bytes, nil
			})
		}
		return &mcp.CallToolResult{}, r, e
	}
	var data []byte
	if in.Action == "chunk" {
		if in.Size <= 0 || in.Size > state.ArtifactChunkBytes {
			return nil, zero, inputFieldFailure("size", "Chunk size must be 1..1048576 bytes.")
		}
		if len(in.ContentBase64) != base64.StdEncoding.EncodedLen(int(in.Size)) {
			return nil, zero, inputFieldFailure("content_base64", "Encoded length must match the declared chunk size.")
		}
		data, e = base64.StdEncoding.Strict().DecodeString(in.ContentBase64)
		if e != nil || int64(len(data)) != in.Size || base64.StdEncoding.EncodeToString(data) != in.ContentBase64 {
			return nil, zero, inputFieldFailure("content_base64", "Use canonical base64 encoding of the declared bytes.")
		}
		h := sha256.Sum256(data)
		if hex.EncodeToString(h[:]) != in.SHA256 {
			return nil, zero, inputFieldFailure("sha256", "Chunk SHA-256 does not match the supplied bytes.")
		}
	} else if in.ContentBase64 != "" {
		return nil, zero, state.ErrInvalid
	}
	work, agent, e := boundedWorkLabels(req, in.WorkRef, in.AgentRef)
	if e != nil {
		return nil, zero, e
	}
	tracking, e := newTrackingID()
	if e != nil {
		return nil, zero, e
	}
	r, e := s.Store.AdmitArtifact(ctx, state.Admission{Layer: p.Layer, ActorID: p.ActorID, TokenID: p.TokenID, Key: in.IdempotencyKey, RequestID: tracking, WorkRef: work, AgentRef: agent}, action, in.ArtifactIntent)
	if e != nil {
		return nil, r, e
	}
	if !r.Duplicate {
		e = s.worker().SubmitArtifact(r.ID, data)
	}
	return &mcp.CallToolResult{}, r, e
}
