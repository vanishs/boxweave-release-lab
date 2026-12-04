package control

import (
	"encoding/base64"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
	"unicode/utf8"
)

func execSpec(in execBoxInput) native.ExecSpec {
	return native.ExecSpec{Argv: in.Argv, Cwd: in.Cwd, UID: in.GuestUID, GID: in.GuestGID, Environment: in.Environment, TimeoutMS: in.TimeoutMS}
}

func configureUXSchema(name string, s *jsonschema.Schema) {
	bounds := func(key string, lo, hi float64) { positiveFileField(s, key, lo, hi) }
	length := func(key string, lo, hi int) {
		p := s.Properties[key]
		p.MinLength = &lo
		p.MaxLength = &hi
	}
	switch name {
	case "box_exec":
		one, n, max := 1, native.MaxExecArgs, native.MaxExecArgBytes
		a := s.Properties["argv"]
		a.MinItems = &one
		a.MaxItems = &n
		a.Items.MinLength = &one
		a.Items.MaxLength = &max
		a.Description = "1..64 nonempty arguments; each <=65536 UTF-8 bytes, combined <=262144 bytes. Byte limits also checked before admission."
		length("cwd", 0, native.MaxExecCwdBytes)
		maxEnv := native.MaxExecEnvEntries
		e := s.Properties["env"]
		e.MaxProperties = &maxEnv
		maxVal := native.MaxExecEnvValueBytes
		if e.AdditionalProperties != nil {
			e.AdditionalProperties.MaxLength = &maxVal
		}
		zero, minimum, maximum := float64(0), float64(1000), float64(native.MaxExecTimeoutMS)
		s.Properties["timeout_ms"].OneOf = []*jsonschema.Schema{{Type: "integer", Minimum: &zero, Maximum: &zero}, {Type: "integer", Minimum: &minimum, Maximum: &maximum}}
		s.Properties["timeout_ms"].Description = "0 uses default; otherwise 1000..900000 ms."
	case "operation_get":
		bounds("wait_ms", 0, 20000)
		one, max := 1, operationGetMaxBatch
		s.Properties["operation_ids"].MinItems = &one
		s.Properties["operation_ids"].MaxItems = &max
		s.Properties["operation_ids"].Type = "array"
		s.Properties["operation_ids"].Types = nil
		sectionsMax := 5
		s.Properties["sections"].MaxItems = &sectionsMax
		s.Properties["sections"].Items.Enum = []any{"receipt", "diagnostic", "recovery", "readiness", "transfer"}
		s.OneOf = []*jsonschema.Schema{{Required: []string{"operation_id"}}, {Required: []string{"operation_ids"}}}
	case "operation_output_get":
		bounds("offset", 0, float64(native.MaxRecordedOutputBytes))
		bounds("limit", 0, 65536)
		bounds("stdout_offset", 0, float64(native.MaxRecordedOutputBytes))
		bounds("stderr_offset", 0, float64(native.MaxRecordedOutputBytes))
		s.Properties["stream"].Enum = []any{"stdout", "stderr", "both"}
	case "box_log_read":
		bounds("offset", 0, float64(native.MaxLogOffset))
		bounds("limit", 0, float64(native.MaxLogRead))
		s.Properties["limit"].Description = "0 uses default; list max 128 names, instance/console max 65536 bytes."
	case "artifact_read":
		bounds("offset", 0, float64(state.ArtifactMaxBytes))
		bounds("length", 0, float64(artifactReadMaxBytes))
	case "image_list":
		s.Properties["image_id"].Description = "For detail only; choose image_id or alias, not both."
		s.Properties["alias"].Description = "Controller-local alias; detail only."
	case "image_apply":
		s.Properties["catalog_alias"].Description = "promote: exact local catalog alias."
		s.Properties["source_fingerprint"].Description = "promote: complete fingerprint from image_list catalog."
		s.Properties["source_box_id"].Description = "publish: required stopped source Box UUID."
		s.Properties["snapshot_id"].Description = "publish: optional owned snapshot of source Box."
		s.Properties["artifact_id"].Description = "import: required sealed archive ID."
		s.Properties["image_id"].Description = "export, delete or alias: required owned image ID."
		s.Properties["alias"].Description = "alias: required; empty string clears."
	case "volume_apply":
		s.Properties["volume_id"].Description = "Required for every action except create; exact owned parent Volume ID."
		s.Properties["name"].Description = "create/copy: name of new volume."
		s.Properties["size_gib"].Description = "create: default 1; resize: required larger size in GiB."
		s.Properties["box_id"].Description = "attach/detach: exact target Box UUID."
		s.Properties["path"].Description = "attach: absolute guest mount path."
	case "box_snapshot_apply", "box_backup_apply":
		s.Properties["name"].Description = "Optional create-only display label."
		s.Properties["expires_at"].Description = "Optional create-only RFC3339 expiry."
		if name == "box_snapshot_apply" {
			s.Properties["snapshot_id"].Description = "Required for restore/delete/update; omit for create."
			s.Properties["expires_at"].Description = "Create: optional RFC3339 expiry. Update: required future RFC3339 expiry at whole-second precision."
		} else {
			s.Properties["backup_id"].Description = "Required for export/delete; omit for create."
		}
	case "artifact_apply":
		bounds("offset", 0, float64(state.ArtifactMaxBytes))
		bounds("size", 0, float64(state.ArtifactMaxBytes))
		bounds("chunk_bytes", 1, float64(state.ArtifactChunkBytes))
		bounds("max_range_attempts", 1, state.ArtifactMaxRanges)
		s.Properties["size"].Description = "Begin: 1..2 GiB (bytes); chunk: 1..1048576 bytes; other actions omit."
		s.Properties["sha256"].Description = "Lowercase 64-hex SHA-256; begin and chunk require it."
		s.Properties["artifact_id"].Description = "Required for chunk/commit/abort/delete; omit for begin."
		s.Properties["kind"].Description = "Begin only: instance_backup or image; from_file produces an opaque file artifact."
		s.Properties["content_base64"].Description = "Chunk only: canonical base64 of declared bytes."
		s.Required = nil
		for _, v := range []struct{ action, required, optional string }{
			{"begin", "kind size sha256 idempotency_key", "chunk_bytes max_range_attempts work_ref agent_ref"},
			{"chunk", "artifact_id offset size sha256 content_base64 idempotency_key", "work_ref agent_ref"},
			{"commit", "artifact_id idempotency_key", "work_ref agent_ref"},
			{"abort", "artifact_id idempotency_key", "work_ref agent_ref"},
			{"delete", "artifact_id idempotency_key", "work_ref agent_ref"},
			{"from_file", "source_box_id source_path idempotency_key", "work_ref agent_ref"},
		} {
			b := fileModeSchema(s, "", v.required, v.optional)
			b.Properties["action"] = &jsonschema.Schema{Type: "string", Enum: []any{v.action}}
			b.Required = append(b.Required, "action")
			s.OneOf = append(s.OneOf, b)
		}
		s.Properties["offset"].Description = "Chunk only: exact next verified byte offset."
	case "box_get":
		s.Properties["view"].Description = "Omit for basic state; metrics, snapshots, backups. Do not combine a view with detail=true."
		s.Properties["cursor"].Description = "Only for snapshots/backups pagination."
		s.Properties["limit"].Description = "Only for snapshots/backups pagination."
	}
	if name == "operation_output_get" || name == "box_log_read" {
		s.Properties["format"].Enum = []any{"base64", "text"}
		s.Properties["format"].Description = "Omit for original base64. text returns exact UTF-8 when the byte page is valid; otherwise base64 with an explicit fallback reason."
	}
}

// Keep byte offsets and original data lossless, including UTF-8 sequences
// split at a page boundary. Never substitute replacement characters.
func outputEncoding(data []byte, requested string) (encoded string, plain *string, format, reason string) {
	if requested == "text" {
		if utf8.Valid(data) {
			value := string(data)
			return "", &value, "text", ""
		}
		reason = "PAGE_NOT_VALID_UTF8"
	}
	if requested != "" {
		format = "base64"
	}
	return base64.StdEncoding.EncodeToString(data), nil, format, reason
}

// These are historical identifiers from a successful creation receipt, not
// current availability assertions. Never derive IDs from a pending or UNKNOWN.
func withResourceIDs(r state.Receipt) state.Receipt {
	for i := range r.Resources {
		ref := &r.Resources[i]
		if ref.Type == "file" {
			if uri, ok := (fileResourceRef{ref.BoxID, ref.Incarnation, ref.Path}).uri(); ok {
				ref.ID = uri
			}
		}
	}
	if r.State != "SUCCEEDED" || !validPrincipalID(r.ID) {
		return r
	}
	switch r.Action {
	case "box_create":
		if r.BoxUUID != "" {
			r.BoxID = r.BoxUUID
		}
	case "image_publish", "image_import", "image_promote":
		r.ImageID = r.ID
	case "volume_create", "volume_copy":
		r.VolumeID = r.ID
	case "snapshot_create", "volume_snapshot_create":
		r.SnapshotID = r.ID
	case "backup_create":
		r.BackupID = r.ID
	case "backup_export", "artifact_begin", "artifact_from_file", "image_export":
		r.ArtifactID = r.ID
	}
	return r
}
