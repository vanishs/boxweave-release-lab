package native

import (
	"context"
	"encoding/base64"
	"io"
	"slices"
	"strings"
	"time"

	incus "github.com/lxc/incus/v7/client"
	"github.com/lxc/incus/v7/shared/api"
)

const MaxLogOffset int64 = 8 << 20
const MaxLogRead = 64 << 10
const MaxLogNames = 128

type BoxLogPage struct {
	Format         string    `json:"format,omitempty"`
	Text           *string   `json:"text,omitempty"`
	FormatFallback string    `json:"format_fallback,omitempty"`
	Mode           string    `json:"mode"`
	LogName        string    `json:"log_name,omitempty"`
	Names          []string  `json:"names,omitempty"`
	ContentBase64  string    `json:"content_base64,omitempty"`
	Bytes          int       `json:"bytes"`
	Offset         int64     `json:"offset"`
	NextOffset     int64     `json:"next_offset"`
	EOF            bool      `json:"eof"`
	Coverage       string    `json:"coverage"`
	Consistency    string    `json:"consistency"`
	ObservedAt     time.Time `json:"observed_at"`
}

type instanceLogReader interface {
	GetInstance(string) (*api.Instance, string, error)
	GetInstanceLogfiles(string) ([]string, error)
	GetInstanceLogfile(string, string) (io.ReadCloser, error)
	GetInstanceConsoleLog(string, *incus.InstanceConsoleLogArgs) (io.ReadCloser, error)
	HasExtension(string) bool
}

func validInstanceLogName(name string) bool {
	if name == "" || len(name) > 255 || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00\r\n") {
		return false
	}
	// Exec output has its own original-operation API. A native instance log
	// name is a single basename, never a path or an exec-output selector.
	return !strings.HasPrefix(name, "exec_")
}

// LogPageLimit validates selectors and bounds before any native request.
// Offset counts entries for list and raw bytes for instance/console.
func LogPageLimit(mode, name string, offset int64, limit int) (int, bool) {
	if offset < 0 || offset > MaxLogOffset || limit < 0 {
		return 0, false
	}
	switch mode {
	case "list":
		if name != "" || limit > MaxLogNames {
			return 0, false
		}
		if limit == 0 {
			limit = 64
		}
	case "instance", "console":
		if (mode == "instance" && !validInstanceLogName(name)) || (mode == "console" && name != "") || limit > MaxLogRead {
			return 0, false
		}
		if limit == 0 {
			limit = 32 << 10
		}
	default:
		return 0, false
	}
	return limit, true
}

func (r Reader) ReadExactBoxLog(ctx context.Context, name, uuid, mode, logName string, offset int64, limit int) (BoxLogPage, error) {
	if !safeName.MatchString(name) || uuid == "" {
		return BoxLogPage{}, ErrNotOwned
	}
	c, err := r.confined(ctx)
	if err != nil {
		return BoxLogPage{}, err
	}
	return readExactBoxLog(ctx, c, r.Project, name, uuid, mode, logName, offset, limit)
}

func verifyLogIdentity(c instanceLogReader, project, name, uuid string) error {
	inst, _, err := c.GetInstance(name)
	if err != nil {
		return err
	}
	if inst == nil || inst.Name != name || inst.Config["volatile.uuid"] != uuid || (inst.Project != "" && inst.Project != project) {
		return ErrNotOwned
	}
	return nil
}

func readExactBoxLog(ctx context.Context, c instanceLogReader, project, name, uuid, mode, logName string, offset int64, limit int) (BoxLogPage, error) {
	limit, ok := LogPageLimit(mode, logName, offset, limit)
	if !ok {
		return BoxLogPage{}, ErrNativeUnsupported
	}
	if !safeName.MatchString(name) || project == "" || uuid == "" {
		return BoxLogPage{}, ErrNotOwned
	}
	if err := ctx.Err(); err != nil {
		return BoxLogPage{}, err
	}
	if err := verifyLogIdentity(c, project, name, uuid); err != nil {
		return BoxLogPage{}, err
	}
	out := BoxLogPage{Mode: mode, LogName: logName, Offset: offset, NextOffset: offset, Consistency: "LIVE_MAY_ROTATE"}
	if mode == "list" {
		names, err := c.GetInstanceLogfiles(name)
		if err != nil {
			return BoxLogPage{}, err
		}
		names = slices.DeleteFunc(names, func(n string) bool { return !validInstanceLogName(n) })
		slices.Sort(names)
		names = slices.Compact(names)
		if offset >= int64(len(names)) {
			out.EOF = true
		} else {
			end := min(offset+int64(limit), int64(len(names)))
			out.Names = names[offset:end]
			out.NextOffset = end
			out.EOF = end == int64(len(names))
		}
	} else {
		var stream io.ReadCloser
		var err error
		if mode == "console" {
			if !c.HasExtension("console") {
				return BoxLogPage{}, ErrNativeUnsupported
			}
			stream, err = c.GetInstanceConsoleLog(name, nil)
		} else {
			stream, err = c.GetInstanceLogfile(name, logName)
		}
		if err != nil {
			return BoxLogPage{}, err
		}
		if stream == nil {
			return BoxLogPage{}, ErrUnverified
		}
		data, eof, err := readLogBytes(stream, offset, limit)
		closeErr := stream.Close()
		if err != nil {
			return BoxLogPage{}, err
		}
		if closeErr != nil {
			return BoxLogPage{}, closeErr
		}
		out.ContentBase64 = base64.StdEncoding.EncodeToString(data)
		out.Bytes = len(data)
		out.NextOffset = offset + int64(len(data))
		out.EOF = eof
	}
	if err := ctx.Err(); err != nil {
		return BoxLogPage{}, err
	}
	// No native response is exposed after a failed post-read identity check.
	if err := verifyLogIdentity(c, project, name, uuid); err != nil {
		return BoxLogPage{}, err
	}
	out.ObservedAt = time.Now().UTC()
	switch {
	case out.EOF:
		out.Coverage = "END_OF_OBSERVED_STREAM"
	case out.NextOffset > MaxLogOffset:
		out.Coverage = "OFFSET_LIMIT_REACHED"
	default:
		out.Coverage = "MORE_AVAILABLE"
	}
	return out, nil
}

func readLogBytes(r io.Reader, offset int64, limit int) ([]byte, bool, error) {
	if offset > 0 {
		if _, err := io.CopyN(io.Discard, r, offset); err != nil {
			if err == io.EOF {
				return nil, true, nil
			}
			return nil, false, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > limit {
		return data[:limit], false, nil
	}
	return data, true, nil
}
