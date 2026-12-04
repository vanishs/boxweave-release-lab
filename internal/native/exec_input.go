package native

import "strings"

const (
	MaxExecArgs          = 64
	MaxExecArgBytes      = 64 << 10
	MaxExecArgvBytes     = 256 << 10
	MaxExecEnvEntries    = 32
	MaxExecEnvValueBytes = 4096
	MaxExecCwdBytes      = 256
	MaxExecTimeoutMS     = 900000
)

// ExecInputIssue validates both public admission and native dispatch. Reasons
// are constants, never the caller's command, environment values or path.
func ExecInputIssue(spec ExecSpec) (string, string) {
	if len(spec.Argv) == 0 || len(spec.Argv) > MaxExecArgs {
		return "argv", "Use 1..64 nonempty arguments."
	}
	total := 0
	for _, a := range spec.Argv {
		if len(a) == 0 || len(a) > MaxExecArgBytes || strings.ContainsRune(a, 0) {
			return "argv", "Each argument must be nonempty, NUL-free and at most 65536 UTF-8 bytes."
		}
		total += len(a)
	}
	if total > MaxExecArgvBytes {
		return "argv", "Combined argument bytes must not exceed 262144; upload a script with box_file_apply or box_file_transfer for larger inputs."
	}
	if spec.TimeoutMS != 0 && (spec.TimeoutMS < 1000 || spec.TimeoutMS > MaxExecTimeoutMS) {
		return "timeout_ms", "Use 0 (default) or 1000..900000 milliseconds."
	}
	if spec.Cwd != "" && (!strings.HasPrefix(spec.Cwd, "/") || len(spec.Cwd) > MaxExecCwdBytes || strings.Contains(spec.Cwd, "..")) {
		return "cwd", "Use a supported absolute guest path of at most 256 bytes without '..'."
	}
	if len(spec.Environment) > MaxExecEnvEntries {
		return "env", "Use at most 32 environment entries."
	}
	for k, v := range spec.Environment {
		if len(k) > 64 || len(v) > MaxExecEnvValueBytes || strings.ContainsAny(k, "=\x00\n\r") || strings.ContainsRune(v, 0) {
			return "env", "Environment keys are at most 64 bytes and values at most 4096 bytes; forbidden control characters are not supported."
		}
	}
	return "", ""
}
