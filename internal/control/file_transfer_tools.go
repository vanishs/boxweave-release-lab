package control

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
	"io"
)

type fileTransferInput struct {
	ArtifactID       string            `json:"artifact_id,omitempty"`
	Mode             string            `json:"mode"`
	Source           state.TransferRef `json:"source,omitempty"`
	Destination      state.TransferRef `json:"destination,omitempty"`
	Size             int64             `json:"size,omitempty"`
	Offset           int64             `json:"offset,omitempty"`
	SHA256           string            `json:"sha256,omitempty"`
	ChunkBytes       int64             `json:"chunk_bytes,omitempty"`
	MaxRangeAttempts int64             `json:"max_range_attempts,omitempty"`
	TransferID       string            `json:"transfer_id,omitempty"`
	ContentBase64    string            `json:"content_base64,omitempty"`
	IdempotencyKey   string            `json:"idempotency_key"`
	WorkRef          string            `json:"work_ref,omitempty"`
	AgentRef         string            `json:"agent_ref,omitempty"`
}

func transferNativeError(e error) error {
	if errors.Is(e, native.ErrGuestTransferTooLarge) {
		return state.PreDispatchError{Class: "SFTP_TRANSFER_SIZE_LIMIT"}
	}
	if errors.Is(e, native.ErrGuestFilePreDispatchDenied) && errors.Is(e, state.ErrRevoked) {
		return state.PreDispatchError{Class: "AUTH_REVOKED_BEFORE_DISPATCH"}
	}
	if errors.Is(e, native.ErrGuestFileExists) {
		return state.PreDispatchError{Class: "SFTP_EXCLUSIVE_TARGET_EXISTS"}
	}
	if errors.Is(e, native.ErrGuestFilePreDispatchDenied) {
		return state.PreDispatchError{Class: "SFTP_TRANSFER_PREFLIGHT_DENIED"}
	}
	return e
}
func (s *Service) registerFileTransfer(server *mcp.Server) {
	addStrictTool(server, &mcp.Tool{Name: "box_file_transfer", Description: "Bounded exclusive native file copy, direct publication from a sealed file artifact (from_artifact: artifact_id and destination), or persistent single-file upload (begin, chunk, commit, abort). Never overwrites, no atomic visibility or native fsync guarantee. Transfer ID is original begin Operation ID; query operation_get for verified prefix. Begin may negotiate chunk_bytes and max_range_attempts; Maximum file size 134217728 bytes, explicit chunks up to 1048576 bytes; omission retains 65536/4096 defaults. Use larger negotiated chunks for fewer original operations. Use box_file_read for download.", Annotations: mutationAnnotations(true)}, func(ctx context.Context, req *mcp.CallToolRequest, in fileTransferInput) (*mcp.CallToolResult, state.Receipt, error) {
		p, e := s.requestPrincipal(req)
		if e != nil {
			return nil, state.Receipt{}, e
		}
		if e = s.Store.RequireActiveTokenID(ctx, p.TokenID); e != nil {
			return nil, state.Receipt{}, e
		}
		r := state.TransferRequest{Mode: in.Mode, ArtifactID: in.ArtifactID, Source: in.Source, Destination: in.Destination, TransferID: in.TransferID, Size: in.Size, Offset: in.Offset, SHA256: in.SHA256, ChunkBytes: in.ChunkBytes, MaxRangeAttempts: in.MaxRangeAttempts}
		var data []byte
		if in.Mode == "chunk" {
			if len(in.ContentBase64) > base64.StdEncoding.EncodedLen(int(state.TransferChunkBytes)) {
				return nil, state.Receipt{}, inputFieldFailure("content_base64", "Encoded chunk exceeds the 1048576-byte decoded maximum.")
			}
			data, e = base64.StdEncoding.Strict().DecodeString(in.ContentBase64)
			if e != nil || len(data) == 0 || int64(len(data)) > state.TransferChunkBytes {
				return nil, state.Receipt{}, inputFieldFailure("content_base64", "Supply base64 encoding of 1..1048576 bytes.")
			}
			r.Size = int64(len(data))
		}
		work, agent, e := boundedWorkLabels(req, in.WorkRef, in.AgentRef)
		if e != nil {
			return nil, state.Receipt{}, e
		}
		tracking, e := newTrackingID()
		if e != nil {
			return nil, state.Receipt{}, e
		}
		a := state.Admission{Layer: p.Layer, ActorID: p.ActorID, TokenID: p.TokenID, Key: in.IdempotencyKey, WorkRef: work, AgentRef: agent, RequestID: tracking}
		rec, e := s.submitFileTransfer(ctx, p, a, r, data)
		if rec.ID == "" {
			return nil, rec, e
		}
		return &mcp.CallToolResult{}, rec, e
	})
}

// submitFileTransfer is the application boundary for a trusted principal and
// decoded bounded bytes. It does not depend on the MCP wire representation.
func (s *Service) submitFileTransfer(ctx context.Context, p RequestPrincipal, a state.Admission, r state.TransferRequest, data []byte) (state.Receipt, error) {
	if p.Layer != s.Native.Project || a.Layer != p.Layer || a.ActorID != p.ActorID || a.TokenID != p.TokenID {
		return state.Receipt{}, state.ErrInvalid
	}
	if e := s.Store.RequireActiveTokenID(ctx, p.TokenID); e != nil {
		return state.Receipt{}, e
	}
	if (r.Mode == "copy" && !validWorkflowPath(r.Source.Path)) ||
		((r.Mode == "copy" || r.Mode == "begin" || r.Mode == "from_artifact") && !validWorkflowPath(r.Destination.Path)) {
		return state.Receipt{}, state.ErrInvalid
	}
	if r.Mode == "chunk" {
		if len(data) == 0 || int64(len(data)) > state.TransferChunkBytes || int64(len(data)) != r.Size {
			return state.Receipt{}, state.ErrInvalid
		}
		h := sha256.Sum256(data)
		if hex.EncodeToString(h[:]) != r.SHA256 {
			return state.Receipt{}, inputFieldFailure("sha256", "Chunk SHA-256 does not match supplied bytes.")
		}
	} else if len(data) != 0 {
		return state.Receipt{}, state.ErrInvalid
	}
	old, duplicate, e := s.Store.ReplayFileTransfer(ctx, a, r)
	if e != nil {
		return state.Receipt{}, e
	}
	if duplicate {
		return old, nil
	}
	var src, dst state.OwnedBox
	if r.Mode == "copy" || r.Mode == "begin" || r.Mode == "from_artifact" {
		dst, e = s.readOwnedFor(ctx, p, r.Destination.BoxID)
		if e != nil {
			return state.Receipt{}, e
		}
		if r.Mode == "copy" {
			src, e = s.readOwnedFor(ctx, p, r.Source.BoxID)
			if e != nil {
				return state.Receipt{}, e
			}
		}
	} else {
		original, e := s.Store.TransferDestination(ctx, p.Layer, r.TransferID)
		if e != nil {
			return state.Receipt{}, e
		}
		dst, e = s.readOwnedFor(ctx, p, original.UUID)
		if e != nil {
			return state.Receipt{}, e
		}
		if dst != original {
			return state.Receipt{}, state.ErrState
		}
	}
	rec, e := s.Store.AdmitFileTransfer(ctx, a, r, src, dst)
	if e != nil {
		return state.Receipt{}, e
	}
	if rec.Duplicate {
		return rec, nil
	}
	copyEffect := func(ctx context.Context, src state.OwnedBox, sref state.TransferRef, dst state.OwnedBox, dref state.TransferRef) (int64, string, error) {
		result, e := s.Native.CopyGuestFile(ctx, src.Name, src.UUID, sref.Path, dst.Name, dst.UUID, dref.Path, func() error { return s.Store.CheckFileTransferDispatch(ctx, rec.ID) })
		return result.Bytes, result.SHA256, transferNativeError(e)
	}
	publishEffect := func(ctx context.Context, dst state.OwnedBox, dref state.TransferRef, reader io.Reader, size int64, hash string) error {
		return transferNativeError(s.Native.PublishGuestTransfer(ctx, dst.Name, dst.UUID, dref.Path, reader, size, hash, func() error { return s.Store.CheckFileTransferDispatch(ctx, rec.ID) }))
	}
	if e = s.worker().SubmitFileTransfer(rec.ID, data, copyEffect, publishEffect); e != nil {
		return rec, errors.Join(e, state.ErrState)
	}
	return rec, nil
}
