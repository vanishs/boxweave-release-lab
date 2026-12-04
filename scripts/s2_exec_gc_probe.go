//go:build ignore

// One-use nonroot native+MCP S2 retention witness; never shipped or used on a
// shared host. Only exact disposable CI records may be artificially backdated.
package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vanishs/boxweave/internal/control"
	"github.com/vanishs/boxweave/internal/native"
	"github.com/vanishs/boxweave/internal/state"
)

func require(ok bool, why string) {
	if !ok {
		panic("S2_RETENTION_FAIL: " + why)
	}
}

type authTransport struct{ token string }

func (a authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(req)
}
func sdkCall(ctx context.Context, s *mcp.ClientSession, tool string, args map[string]any) map[string]any {
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	require(err == nil && res != nil && !res.IsError, "official MCP tool "+tool+" failed")
	b, err := json.Marshal(res.StructuredContent)
	require(err == nil, "invalid structured SDK receipt")
	var v map[string]any
	require(json.Unmarshal(b, &v) == nil, "unparseable structured original receipt")
	return v
}
func attr(v map[string]any, key string) string { s, _ := v[key].(string); return s }
func receipt(v map[string]any) map[string]any {
	x, _ := v["operation"].(map[string]any)
	require(x != nil, "original operation missing")
	return x
}
func main() {
	require(len(os.Args) == 2, "one explicit CI mode required")
	mode := os.Args[1]
	require(mode == "create" || mode == "create-loss" || mode == "age" || mode == "sweep" ||
		mode == "check" || mode == "loss-check" || mode == "lossy-sweep" ||
		mode == "release-test-fixture" || mode == "create-loss-mcp" || mode == "mcp-release", "unknown mode")
	db, token := os.Getenv("BW_S2_GC_DB"), os.Getenv("BW_S2_GC_TOKEN")
	project, uuid := os.Getenv("BW_S2_GC_PROJECT"), os.Getenv("BW_S2_GC_UUID")
	opID, nativeID := os.Getenv("BW_S2_GC_OPERATION"), os.Getenv("BW_S2_GC_NATIVE")
	socket := os.Getenv("BW_S2_GC_SOCKET")
	require(os.Getenv("GITHUB_ACTIONS") == "true" &&
		os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" && os.Geteuid() != 0,
		"disposable nonroot GH runner only")
	installed := os.Getenv("BW_S2_INSTALLED_SCOPED_GC") == "1"
	endpoint := "http://127.0.0.1:18656/mcp"
	if installed {
		account, err := user.Lookup("boxweave")
		info, statErr := os.Lstat(db)
		dir := os.Getenv("BW_S2_GC_INSTALLED_WORK")
		require(err == nil && account.Uid == strconv.Itoa(os.Geteuid()) &&
			project == "user-"+account.Uid && db == "/var/lib/boxweave/ledger.sqlite" &&
			statErr == nil && info.Mode().IsRegular() &&
			strings.HasPrefix(dir, "/tmp/bw-v1-s2-ghci.") && filepath.Clean(dir) == dir &&
			(socket == "/var/lib/incus/unix.socket.user" || socket == filepath.Join(dir, "ledger", "gc-delete-proxy.sock")) &&
			strings.HasPrefix(token, "bw1_") && len(uuid) == 36 &&
			mode != "release-test-fixture",
			"exact installed disposable nonroot GC original required")
		endpoint = "http://127.0.0.1:18650/mcp"
	} else {
		require(strings.HasPrefix(db, "/tmp/bw-v1-s2-ghci.") &&
			strings.HasSuffix(db, "/mcp-quota-ledger/ledger.sqlite") && filepath.Clean(db) == db &&
			strings.HasPrefix(project, "user-") && strings.HasPrefix(token, "bw1_") &&
			len(uuid) == 36 &&
			(socket == "/var/lib/incus/unix.socket.user" ||
				socket == filepath.Join(filepath.Dir(filepath.Dir(db)), "ledger", "gc-delete-proxy.sock")),
			"exact CI-only DB, Project, UUID and restricted socket required")
	}
	require(installed || (mode != "create-loss-mcp" && mode != "mcp-release"), "installed GC MCP witness only")
	if mode != "create" && mode != "create-loss-mcp" {
		require(len(opID) == 32 && len(nativeID) == 36, "original immutable receipt required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if mode == "create" || mode == "create-loss" || mode == "create-loss-mcp" || mode == "check" || mode == "loss-check" || mode == "mcp-release" {
		c := mcp.NewClient(&mcp.Implementation{Name: "s2-seven-day-retention-test", Version: "1"}, nil)
		session, err := c.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:             endpoint,
			HTTPClient:           &http.Client{Transport: authTransport{token}},
			DisableStandaloneSSE: true, MaxRetries: -1,
		}, nil)
		require(err == nil, "official authenticated SDK connection unavailable")
		defer session.Close()
		if mode == "create" || mode == "create-loss" || mode == "create-loss-mcp" {
			key := "native-s2-gc-native-both-streams-once-001"
			if mode == "create-loss" {
				key = "native-s2-gc-native-lost-delete-ack-001"
			} else if mode == "create-loss-mcp" {
				key = "native-s2-gc-mcp-reviewed-release-001"
			}
			arg := map[string]any{"box_id": uuid,
				"argv":            []string{"/bin/sh", "-c", "printf retained-out; printf retained-err >&2"},
				"idempotency_key": key}
			start := sdkCall(ctx, session, "box_exec", arg)
			original := attr(start, "operation_id")
			require(len(original) == 32, "missing immutable original operation id")
			var op map[string]any
			for i := 0; i < 90; i++ {
				op = receipt(sdkCall(ctx, session, "operation_get", map[string]any{"operation_id": original, "wait_ms": 1000}))
				if attr(op, "state") == "SUCCEEDED" {
					break
				}
				require(attr(op, "state") != "UNKNOWN" && attr(op, "state") != "FAILED",
					"original guest effect never verified terminal")
			}
			require(attr(op, "state") == "SUCCEEDED", "recorded output original not final")
			nativeOp := attr(op, "native_operation_id")
			require(len(nativeOp) == 36, "missing original native operation id")
			for _, stream := range []string{"stdout", "stderr"} {
				out := sdkCall(ctx, session, "operation_output_get", map[string]any{
					"operation_id": original, "stream": stream, "limit": 128})
				data, e := base64.StdEncoding.DecodeString(attr(out, "content_base64"))
				want := "retained-out"
				if stream == "stderr" {
					want = "retained-err"
				}
				require(e == nil && string(data) == want && attr(out, "availability") == "available" &&
					out["command_success"] == true, "original output not available before seven-day TTL")
			}
			fmt.Println("S2_GC_ORIGINAL_ID=" + original)
			fmt.Println("S2_GC_NATIVE_ID=" + nativeOp)
			fmt.Println("S2_GC_PUBLIC_FRESH_BOTH_STREAMS=PASS")
			return
		}
		op := receipt(sdkCall(ctx, session, "operation_get", map[string]any{"operation_id": opID}))
		require(attr(op, "state") == "SUCCEEDED" && attr(op, "native_operation_id") == nativeID,
			"original receipt changed after native GC")
		if mode == "mcp-release" {
			plan := sdkCall(ctx, session, "operation_recover", map[string]any{
				"operation_id": opID, "mode": "gc_release_plan", "stream": "stdout"})
			review, _ := plan["gc_release"].(map[string]any)
			require(review != nil && attr(review, "operation_id") == opID &&
				attr(review, "box_id") == uuid && attr(review, "stream") == "stdout" &&
				attr(review, "state") == "REVIEW_READY" &&
				attr(review, "native_observation") == "NATIVE_MISSING" &&
				review["native_retried"] == false && review["expiry_inferred"] == false,
				"exact authenticated GC review unavailable")
			sha := attr(review, "review_sha256")
			require(regexp.MustCompile("^[0-9a-f]{64}$").MatchString(sha), "invalid reviewed digest")
			fmt.Println("S2_GC_INSTALLED_MCP_EXACT_REVIEW=PASS")
			applied := sdkCall(ctx, session, "operation_recover", map[string]any{
				"operation_id": opID, "mode": "gc_release_apply", "stream": "stdout",
				"review_sha256": sha, "idempotency_key": "native-s2-gc-mcp-reviewed-apply-001"})
			recovery, _ := applied["recovery"].(map[string]any)
			diagnosis, _ := applied["diagnosis"].(map[string]any)
			require(recovery != nil && diagnosis != nil && attr(recovery, "original_operation_id") == opID &&
				attr(recovery, "disposition") == "GC_RELEASED" &&
				attr(diagnosis, "claim_protection") == "GC_REVIEWED_RELEASED" &&
				attr(diagnosis, "native_observation") == "NATIVE_MISSING" &&
				applied["native_retried"] == false, "reviewed release not verified")
			attempt := receipt(recovery)
			rid := attr(attempt, "operation_id")
			require(regexp.MustCompile("^[0-9a-f]{32}$").MatchString(rid) &&
				rid != opID && attr(attempt, "state") == "SUCCEEDED", "missing separate recovery receipt")
			final := receipt(sdkCall(ctx, session, "operation_get", map[string]any{"operation_id": rid}))
			original := receipt(sdkCall(ctx, session, "operation_get", map[string]any{"operation_id": opID}))
			require(attr(final, "operation_id") == rid && attr(final, "state") == "SUCCEEDED" &&
				attr(final, "native_operation_id") == "" &&
				attr(original, "state") == "SUCCEEDED" && attr(original, "native_operation_id") == nativeID,
				"original or recovery receipt changed")
			fmt.Println("S2_GC_INSTALLED_MCP_RECOVERY_ID=" + rid)
			fmt.Println("S2_GC_INSTALLED_MCP_REVIEWED_RELEASE_NO_NATIVE_RETRY=PASS")
			return
		}
		if mode == "loss-check" {
			stdout := sdkCall(ctx, session, "operation_output_get", map[string]any{
				"operation_id": opID, "stream": "stdout", "limit": 128})
			stderr := sdkCall(ctx, session, "operation_output_get", map[string]any{
				"operation_id": opID, "stream": "stderr", "limit": 128})
			// This fixture was aged beyond the seven-day read window before
			// physical GC. Do not infer physical deletion from logical TTL.
			for _, out := range []map[string]any{stdout, stderr} {
				require(attr(out, "availability") == "expired" && attr(out, "unavailable_reason") == "RETENTION_WINDOW_ELAPSED" && attr(out, "content_base64") == "" && out["exit_code"] == float64(0) && out["command_success"] == true,
					"expired read window leaked bytes or falsely claimed verified native GC")
			}
			fmt.Println("S2_GC_PUBLIC_LOST_ACK_TTL_ELAPSED_NOT_PHYSICAL_EXPIRY=PASS")
			return
		}
		for _, stream := range []string{"stdout", "stderr"} {
			out := sdkCall(ctx, session, "operation_output_get", map[string]any{
				"operation_id": opID, "stream": stream, "limit": 128})
			require(attr(out, "availability") == "expired" &&
				attr(out, "unavailable_reason") == "RETENTION_EXPIRED_VERIFIED" &&
				out["ended"] == true && attr(out, "content_base64") == "" &&
				out["exit_code"] == float64(0) && out["command_success"] == true,
				"expired original stream invented data or lost final exit")
		}
		fmt.Println("S2_GC_PUBLIC_ORIGINAL_TWO_STREAMS_EXPIRED=PASS")
		return
	}
	s, err := state.Open(db)
	if err != nil {
		panic(err)
	}
	defer s.Close()
	actor, err := s.VerifyToken(ctx, token)
	require(err == nil && actor.ActorID != "" && actor.ID != "", "exact authenticated Actor and live credential required")
	op, err := s.GetScopedOperation(ctx, project, actor.ActorID, opID)
	require(err == nil && op.State == "SUCCEEDED" && op.Action == "box_exec" &&
		op.BoxUUID == uuid && op.NativeOperationID == nativeID, "unsafe GC original identity")
	box, err := s.OwnedBox(ctx, project, uuid)
	require(err == nil && box.Name == "bw-s2-mcp-quota-110i" && box.Incarnation == op.Incarnation,
		"foreign/stale named Box")
	r := native.Reader{Socket: socket, Project: project}
	observed, _, err := r.GetExactBox(ctx, box.Name, box.UUID)
	require(err == nil && observed.UUID == uuid, "native UUID was not independently reobserved")
	out, err := s.ExecOutput(ctx, opID)
	require(err == nil && out.ExitCode != nil && *out.ExitCode == 0, "original durable command exit unavailable")
	for _, stream := range []string{"stdout", "stderr"} {
		path := out.StdoutPath
		if stream == "stderr" {
			path = out.StderrPath
		}
		require(path == fmt.Sprintf("/1.0/instances/%s/logs/exec-output/exec_%s.%s",
			box.Name, nativeID, stream), "untrusted original native stream path")
	}
	if mode == "age" {
		ids, e := s.ExecGCCandidates(ctx, time.Now(), 16)
		require(e == nil && len(ids) == 0, "unaged original incorrectly eligible for GC")
		// The actual 7-day policy is not shortened. Backdate only this
		// one disposable output witness under a stopped controller.
		dbh, e := sql.Open("sqlite3", db)
		if e != nil {
			panic(e)
		}
		defer dbh.Close()
		res, e := dbh.ExecContext(ctx, "UPDATE exec_outputs SET observed_at=? WHERE operation_id=?",
			time.Now().Add(-8*24*time.Hour).UnixNano(), opID)
		if e != nil {
			panic(e)
		}
		n, e := res.RowsAffected()
		require(e == nil && n == 1, "did not age exactly one original output witness")
		fmt.Println("S2_GC_SEVEN_DAYS_NOT_PREMATURELY_EXPIRED=PASS")
		return
	}
	if mode == "release-test-fixture" {
		review, e := s.ExecGCReviewInspect(ctx, opID, "stdout")
		require(e == nil && review.Project == project && review.BoxUUID == uuid &&
			review.NativeOperationID == nativeID, "lost ACK original review identity changed")
		_, _, e = r.ReadRecordedOutput(ctx, out.StdoutPath, 0, 1)
		require(errors.Is(e, native.ErrRecordedOutputUnavailable),
			"lost ACK review must independently re-observe native stdout absence")
		_, _, e = r.ReadRecordedOutput(ctx, out.StderrPath, 0, 1)
		require(e == nil, "untouched native stderr lost during review")
		challenge, e := s.IssueExecGCReviewChallenge(ctx, review, "ci-reviewer", "NATIVE_MISSING")
		require(e == nil, "scoped reviewer challenge failed")
		reason := "Disposable CI original native stdout DELETE ACK was lost; no retry."
		e = s.ReleaseExecGCReview(ctx, review, "ci-reviewer", challenge, uuid,
			reason, "NATIVE_MISSING", true)
		require(e == nil, "reviewed fixture coordination release failed")
		st, e := s.ExecGCStreamState(ctx, opID, "stdout")
		require(e == nil && st == "REVIEWED_RELEASED", "review did not preserve audited decision")
		ids, e := s.ExecGCCandidates(ctx, time.Now(), 16)
		require(e == nil && len(ids) == 0, "reviewed DELETE was requeued for automatic cleanup")
		fmt.Println("S2_GC_DISPOSABLE_LEDGER_REVIEW_RELEASE_NO_NATIVE_RETRY=PASS")
		return
	}
	ids, e := s.ExecGCCandidates(ctx, time.Now(), 16)
	require(e == nil && len(ids) == 1 && ids[0] == opID, "only one aged authorized operation eligible")
	svc := control.Service{Store: s, Native: r}
	if mode == "lossy-sweep" {
		n, e := svc.SweepExecRetention(ctx, time.Now())
		require(e == nil && n == 0, "uncertain native DELETE was falsely counted as expiry")
		stdoutState, e := s.ExecGCStreamState(ctx, opID, "stdout")
		require(e == nil && stdoutState == "REVIEW_REQUIRED",
			"lost ACK did not persist REVIEW_REQUIRED")
		stderrState, e := s.ExecGCStreamState(ctx, opID, "stderr")
		require(e == nil && stderrState == "", "sibling stream was automatically deleted")
		_, _, e = r.ReadRecordedOutput(ctx, out.StdoutPath, 0, 1)
		require(errors.Is(e, native.ErrRecordedOutputUnavailable),
			"upstream ACK loss did not follow a real native stdout deletion")
		_, _, e = r.ReadRecordedOutput(ctx, out.StderrPath, 0, 1)
		require(e == nil, "uncertain first DELETE incorrectly erased stderr")
		other, e := svc.SweepExecRetention(ctx, time.Now())
		require(e == nil && other == 0, "repeat sweep re-dispatched a lost native DELETE")
		ids, e = s.ExecGCCandidates(ctx, time.Now(), 16)
		require(e == nil && len(ids) == 0, "lost ACK left original or sibling auto-eligible")
		_, e = s.ExecGCReviewInspect(ctx, opID, "stdout")
		require(e == nil, "durable exact original stream missing from manual-review queue")
		fmt.Println("S2_GC_REAL_NATIVE_DELETE_ACK_LOSS_REVIEW_REQUIRED_SIBLING_LOCKED=PASS")
		return
	}
	n, e := svc.SweepExecRetention(ctx, time.Now())
	require(e == nil && n == 2, "two-stream exact SDK DELETE and native recheck failed")
	for _, stream := range []string{"stdout", "stderr"} {
		st, e := s.ExecGCStreamState(ctx, opID, stream)
		require(e == nil && st == "EXPIRED", "original GC receipt is not EXPIRED")
		path := out.StdoutPath
		if stream == "stderr" {
			path = out.StderrPath
		}
		_, _, e = r.ReadRecordedOutput(ctx, path, 0, 1)
		require(errors.Is(e, native.ErrRecordedOutputUnavailable),
			"native spool file still present after a completed recorded deletion")
	}
	second, e := svc.SweepExecRetention(ctx, time.Now())
	require(e == nil && second == 0, "expired native original was re-dispatched")
	fmt.Println("S2_GC_NATIVE_7D_TWO_STREAMS_DELETE_AUDIT_404_NO_REPLAY=PASS")
}
