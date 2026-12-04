//go:build ignore

// S2 candidate-only native black-box probe. This tool is NOT shipped with
// BoxWeave and runs exclusively inside the authorized single-use GH VM lab.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Count wire-level progress notifications on the official MCP client.
// Immediate durable Tool admission must not fabricate progress for native work.
var nativeProgressNotifications atomic.Int64

type bearer struct{ token string }

func (t bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	cp := r.Clone(r.Context())
	cp.Header.Set("Authorization", "Bearer "+t.token)
	return http.DefaultTransport.RoundTrip(cp)
}
func check(cond bool, msg string) {
	if !cond {
		fmt.Fprintln(os.Stderr, "S2_NATIVE_FAIL:", msg)
		os.Exit(40)
	}
}
func decoded(result *mcp.CallToolResult) map[string]any {
	if result == nil || result.IsError {
		panic(fmt.Sprintf("native MCP result returned error: %+v", result))
	}
	buf, err := json.Marshal(result.StructuredContent)
	if err != nil {
		panic(err)
	}
	var v map[string]any
	if err = json.Unmarshal(buf, &v); err != nil {
		panic(err)
	}
	return v
}
func field(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}
func child(m map[string]any, key string) map[string]any {
	out, _ := m[key].(map[string]any)
	return out
}
func call(ctx context.Context, s *mcp.ClientSession, name string, args map[string]any) map[string]any {
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		panic(fmt.Errorf("%s: %w", name, err))
	}
	return decoded(res)
}
func wait(ctx context.Context, s *mcp.ClientSession, opID string) map[string]any {
	deadline := time.Now().Add(210 * time.Second)
	for time.Now().Before(deadline) {
		r := child(call(ctx, s, "operation_get", map[string]any{"operation_id": opID, "wait_ms": 5000}), "operation")
		switch field(r, "state") {
		case "SUCCEEDED":
			return r
		case "FAILED", "UNKNOWN", "CANCELLED":
			panic(fmt.Sprintf("native operation %s stopped in %q: %+v", opID, field(r, "state"), r))
		}
	}
	panic("native operation wait exceeded independent 210s budget")
}
func connect(ctx context.Context, url, token string) *mcp.ClientSession {
	c := mcp.NewClient(&mcp.Implementation{Name: "s2-native-independent-prober", Version: "1"}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(context.Context, *mcp.ProgressNotificationClientRequest) {
			nativeProgressNotifications.Add(1)
		},
	})
	session, err := c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: url, HTTPClient: &http.Client{Transport: bearer{token: token}},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		panic(err)
	}
	return session
}
func id(m map[string]any) string {
	s := field(m, "operation_id")
	check(s != "", "missing original operation ID")
	return s
}

// guestRead runs actual guest argv through the candidate MCP binary. A
// nonzero guest exit is a completed native Exec, not an MCP transport error.
// Deliberate network-denial probes must never be mistaken for missing ping.
func guestRead(ctx context.Context, session *mcp.ClientSession, uuid, key, command string) (string, int) {
	request := call(ctx, session, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", command},
		"idempotency_key": key,
	})
	opID := id(request)
	final := wait(ctx, session, opID)
	result := call(ctx, session, "operation_output_get", map[string]any{
		"operation_id": opID, "stream": "stdout", "limit": 4096,
	})
	encoded := field(result, "content_base64")
	body, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		panic(err)
	}
	exit, ok := result["exit_code"].(float64)
	check(ok, "native guest network probe returned no actual exit code")
	if strings.HasPrefix(key, "native-s2-wan-") {
		check(field(final, "box_uuid") == uuid && field(final, "incarnation") == uuid &&
			len(field(final, "native_operation_id")) == 36 && len(field(final, "tracking_id")) == 32,
			"public WAN probe lacks exact original/native/Box identity")
		status := strings.TrimSpace(string(body))
		if key == "native-s2-wan-curl-available-01" {
			status = "CLIENT"
		} else if os.Getenv("BW_S2_INSTALLED_SCOPED_NATIVE") == "1" {
			// Only fixed curl write-out fields, never response body or stderr.
			fields := strings.Fields(status)
			check(len(fields) == 5, "missing public WAN timing evidence")
			status = fields[0]
			body = []byte(status)
			for _, value := range fields[1:] {
				seconds, micros, ok := strings.Cut(value, ".")
				check(ok && len(seconds) >= 1 && len(seconds) <= 3 && len(micros) == 6 &&
					strings.Trim(seconds+micros, "0123456789") == "", "invalid public WAN timing evidence")
			}
			fmt.Println("P1B_SCOPED_PUBLIC_IPV4_TIMING", key, opID, strings.Join(fields[1:], " "))
		}
		if key != "native-s2-wan-curl-available-01" && (len(status) != 3 || strings.Trim(status, "0123456789") != "") {
			status = "UNREADABLE"
		}
		fmt.Println("S2_NATIVE_PUBLIC_IPV4_ORIGINAL", key, opID, field(final, "native_operation_id"), field(final, "tracking_id"), uuid, int(exit), status)
	}
	return strings.TrimSpace(string(body)), int(exit)
}

// Keep the historical Legacy wire witness unchanged. In installed Scoped
// collect timings on the SAME curl request, not extra probes or a proxy.
// A zero timing is an observation, not proof of the cause of a timeout.
func publicWANCommand(installed bool, endpoint string) string {
	format, locale := "%{http_code}", ""
	if installed {
		format += " %{time_namelookup} %{time_connect} %{time_appconnect} %{time_total}"
		locale = "LC_ALL=C "
	}
	return locale + "curl -q -4 --noproxy '*' --proto '=https' --proto-redir '=https' -L -f -sS -o /dev/null -w '" +
		format + "' --max-time 7 --connect-timeout 5 " + endpoint
}

// Pause the installed CI fixture around the actual public HTTPS attempts.
// Independent observers may read counters, never modify the network.
func publicWANHostWitness(phase, uuid, ipv4 string) {
	dir := os.Getenv("BW_S2_WAN_WITNESS_DIR")
	if dir == "" {
		return
	}
	check(strings.HasPrefix(dir, "/tmp/bw-v1-s2-ghci.") &&
		(phase == "before" || phase == "after") &&
		net.ParseIP(ipv4) != nil && net.ParseIP(ipv4).To4() != nil,
		"invalid independent public WAN witness boundary")
	base := dir + "/wan-" + phase
	if err := os.WriteFile(base+".ready", []byte(uuid+" "+ipv4+"\n"), 0600); err != nil {
		panic(err)
	}
	for i := 0; i < 240; i++ {
		if _, err := os.Stat(base + ".release"); err == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	check(false, "independent public WAN observer did not finish")
}

// Count only a complete successful HTTPS status, never a prefix or proxy.
func publicHTTP2xx(body string) bool {
	body = strings.TrimSpace(body)
	return len(body) == 3 && body[0] == '2' && body[1] >= '0' && body[1] <= '9' && body[2] >= '0' && body[2] <= '9'
}

// Wait for guest DHCP/RA to converge after native Running. This is a LAB
// readiness test, not an inference that RUNNING proves GuestReady.
func guestAddress(ctx context.Context, session *mcp.ClientSession, uuid string, family int, name string) string {
	script := fmt.Sprintf("ip -o -%d addr show dev eth0 scope global | awk 'NR==1 {split($4,a,\"/\"); print a[1]}'", family)
	for attempt := 0; attempt < 12; attempt++ {
		key := fmt.Sprintf("native-s2-address-%s-v%d-attempt-%02d", name, family, attempt)
		result, exit := guestRead(ctx, session, uuid, key, script)
		ip := net.ParseIP(result)
		if exit == 0 && ip != nil && (family == 4 && ip.To4() != nil ||
			family == 6 && ip.To4() == nil) {
			return result
		}
		time.Sleep(time.Second)
	}
	panic(fmt.Sprintf("native IPv%d guest address absent on %s; packet isolation unverified", family, name))
}

func guestGateway(ctx context.Context, session *mcp.ClientSession, uuid, name string, family int) string {
	script := fmt.Sprintf("ip -%d route show default | awk 'NR==1 {print $3}'", family)
	for attempt := 0; attempt < 12; attempt++ {
		key := fmt.Sprintf("native-s2-gateway-%s-v%d-%02d", name, family, attempt)
		result, exit := guestRead(ctx, session, uuid, key, script)
		ip := net.ParseIP(result)
		if exit == 0 && ip != nil && (family == 4 && ip.To4() != nil ||
			family == 6 && ip.To4() == nil) {
			return result
		}
		time.Sleep(time.Second)
	}
	panic(fmt.Sprintf("no IPv%d gateway on %s: cannot distinguish ACL denial from broken guest routing", family, name))
}

func nativePing(ctx context.Context, session *mcp.ClientSession, uuid, key, destination string, family int) int {
	ip := net.ParseIP(destination)
	check(ip != nil && (family == 4 && ip.To4() != nil || family == 6 && ip.To4() == nil),
		"guest ping destination not an inspected address")
	command := fmt.Sprintf("ping -%d -n -c 1 -W 2 %s", family, destination)
	if family == 6 && ip.IsLinkLocalUnicast() {
		// A link-local gateway must be addressed with an explicit egress
		// interface, otherwise "invalid scope" looks like an ACL denial.
		command = fmt.Sprintf("ping -6 -I eth0 -n -c 1 -W 2 %s", destination)
	}
	_, exit := guestRead(ctx, session, uuid, key, command)
	return exit
}

// P1 real installed official SDK hostile protocol matrix. All calls must
// fail admission before native dispatch; foreign metadata never grants auth.
func hostileProtocolMatrix(ctx context.Context, admin, peer *mcp.ClientSession) {
	cases := []struct {
		name string
		meta mcp.Meta
		work string
	}{
		{"work-not-string", mcp.Meta{"io.boxweave.work_ref": map[string]any{"actor": "admin"}}, ""},
		{"agent-not-string", mcp.Meta{"io.boxweave.agent_ref": true}, ""},
		{"work-control", mcp.Meta{"io.boxweave.work_ref": "lab/redaction\nS2_P1_META_REDACTION_SENTINEL_110"}, ""},
		{"untrusted-work-url", mcp.Meta{"io.boxweave.work_ref": "https://not-an-actor.example"}, ""},
		{"meta-argument-conflict", mcp.Meta{"io.boxweave.work_ref": "lab/other"}, "lab/legacy"},
	}
	for i, tc := range cases {
		args := map[string]any{
			"name": fmt.Sprintf("bw-s2-meta-negative-%02d", i),
			"cpu":  1, "memory_mib": 512, "disk_gib": 2,
			"start": false, "internet": false,
			"idempotency_key": fmt.Sprintf("s2-meta-negative-%02d-once", i),
		}
		if tc.work != "" {
			args["work_ref"] = tc.work
		}
		out, err := admin.CallTool(ctx, &mcp.CallToolParams{
			Meta: tc.meta, Name: "box_create", Arguments: args,
		})
		check(err != nil || out != nil && out.IsError,
			"hostile _meta accepted native create: "+tc.name)
	}
	// A valid second Actor is not read-only. Reject conflicting metadata,
	// not the Actor's management privileges; no native effect is possible.
	forged, err := peer.CallTool(ctx, &mcp.CallToolParams{
		Meta: mcp.Meta{"io.boxweave.work_ref": "lab/spoofed-metadata"},
		Name: "box_create",
		Arguments: map[string]any{
			"name": "bw-s2-meta-invalid", "cpu": 1, "memory_mib": 512, "disk_gib": 2,
			"start": false, "internet": false,
			"idempotency_key": "s2-peer-conflicting-meta-01",
			"work_ref":        "lab/conflicting-argument",
		},
	})
	check(err != nil || (forged != nil && forged.IsError),
		"untrusted metadata conflict admitted native Create")
	badCPU, err := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "box_create", Arguments: map[string]any{
			"name": "bw-s2-schema-negative", "cpu": "not-an-integer",
			"memory_mib": 512, "disk_gib": 2,
			"idempotency_key": "s2-schema-invalid-cpu-once",
		},
	})
	check(err != nil || badCPU != nil && badCPU.IsError,
		"invalid MCP schema CPU type produced a native side effect")
	unchanged := call(ctx, admin, "box_list", map[string]any{})
	boxes, ok := unchanged["boxes"].([]any)
	check(ok && len(boxes) == 0,
		"hostile metadata or invalid schema admitted a native Box")
	fmt.Println("S2_P1_REAL_SDK_HOSTILE_META_AND_SCHEMA_NO_NATIVE_EFFECT=PASS")
}

// SDK structured result is optional for old clients. Read-only legacy JSON
// text must resolve the exact same original receipt, not a new operation.
func legacyTextReceipt(ctx context.Context, admin *mcp.ClientSession, opID string) {
	out, err := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_get", Arguments: map[string]any{"operation_id": opID},
	})
	check(err == nil && out != nil && !out.IsError,
		"old no-metadata Tool call did not return original receipt")
	structured := decoded(out)
	check(field(child(structured, "operation"), "operation_id") == opID,
		"structured receipt changed original Operation ID")
	found := false
	for _, content := range out.Content {
		text, ok := content.(*mcp.TextContent)
		if !ok {
			continue
		}
		var body map[string]any
		if json.Unmarshal([]byte(text.Text), &body) == nil &&
			field(child(body, "operation"), "operation_id") == opID {
			found = true
		}
	}
	check(found, "legacy text-only client could not decode original Operation receipt")
	fmt.Println("S2_P1_REAL_SDK_LEGACY_TEXT_AND_STRUCTURED_RECEIPT_SAME_ID=PASS")
}

// TC-004 and A-007: twelve independent official MCP client sessions racing
// the original admitted Create key must see one immutable operation. There is
// no native retry or special cancellation path in this read/replay test.
func concurrentOriginalCreate(ctx context.Context, url, token string, args map[string]any, original string) {
	const clients = 12
	var wg sync.WaitGroup
	ids := make(chan string, clients)
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			clientCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			session := connect(clientCtx, url, token)
			defer session.Close()
			result, err := session.CallTool(clientCtx, &mcp.CallToolParams{
				Name: "box_create", Arguments: args,
			})
			if err != nil || result == nil || result.IsError {
				ids <- "ERROR"
				return
			}
			ids <- field(decoded(result), "operation_id")
		}()
	}
	wg.Wait()
	close(ids)
	count := 0
	for operationID := range ids {
		count++
		check(operationID == original, "parallel same-key Create lost immutable original receipt")
	}
	check(count == clients, "parallel same-key Create sessions were not all observed")
	fmt.Println("S2_P1_NATIVE_TWELVE_INDEPENDENT_SDK_CREATE_SAME_KEY_ONE_RECEIPT=PASS")
}

// Reject malformed typed requests across all S2 public method classes using
// the real official MCP SDK, not a local schema-only mock. Never use valid
// mutation arguments or guess a resource identity in a negative test.
func hostileTypedToolMatrix(ctx context.Context, admin *mcp.ClientSession) {
	invalid := []struct {
		name string
		args map[string]any
	}{
		{"box_create", map[string]any{"name": 17, "idempotency_key": "s2-schema-negative-create"}},
		{"box_list", map[string]any{"limit": "not-a-number"}},
		{"box_get", map[string]any{"box_id": false}},
		{"box_update", map[string]any{"box_id": 99, "idempotency_key": "s2-schema-negative-update", "cpu": 2}},
		{"box_start", map[string]any{"box_id": []string{"unsafe"}, "idempotency_key": "s2-schema-negative-start"}},
		{"box_stop", map[string]any{"box_id": true, "idempotency_key": "s2-schema-negative-stop"}},
		{"box_delete", map[string]any{"box_id": map[string]string{"target": "unsafe"}, "idempotency_key": "s2-schema-negative-delete"}},
		{"box_exec", map[string]any{"box_id": "no-such-owned-box", "argv": "not-typed-argv", "idempotency_key": "s2-schema-negative-exec"}},
		{"operation_get", map[string]any{"operation_id": 42}},
		{"operation_list", map[string]any{"limit": []string{"50"}}},
		{"box_activity_get", map[string]any{"limit": "not-a-number"}},
		{"operation_output_get", map[string]any{"operation_id": 42, "stream": "stdout"}},
		{"operation_cancel", map[string]any{"target_operation_id": 1, "idempotency_key": "s2-schema-negative-cancel"}},
	}
	for _, test := range invalid {
		result, err := admin.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: test.args})
		check(err != nil || result != nil && result.IsError,
			"untyped invalid public MCP method unexpectedly succeeded: "+test.name)
	}
	boxes := call(ctx, admin, "box_list", map[string]any{})
	visible, ok := boxes["boxes"].([]any)
	check(ok && len(visible) == 0,
		"malformed public tool matrix produced native Box side effect")
	// A real SDK must advertise and enforce a single type-derived closed
	// argument object for every public tool, not silently ignore an
	// unsupported native Project or root-pool selection.
	list, err := admin.ListTools(ctx, nil)
	check(err == nil && len(list.Tools) == 37, "strict schema discovery unavailable")
	for _, tool := range list.Tools {
		schema, marshalErr := json.Marshal(tool.InputSchema)
		check(marshalErr == nil && bytes.Contains(schema, []byte("\"additionalProperties\":false")),
			"tool silently permits unsupported top-level arguments: "+tool.Name)
	}
	for _, test := range []struct {
		name string
		args map[string]any
	}{
		{"host_status", map[string]any{"native_project": "foreign-project"}},
		{"box_list", map[string]any{"native_project": "foreign-project"}},
		{"box_create", map[string]any{
			"name": "bw-s2-unknown-pool-must-not-create",
			"cpu":  1, "memory_mib": 512, "disk_gib": 2,
			"start": false, "internet": false,
			"idempotency_key": "s2-unknown-pool-must-not-create-01",
			"root_pool":       "foreign-storage-pool",
		}},
	} {
		result, callErr := admin.CallTool(ctx, &mcp.CallToolParams{
			Name: test.name, Arguments: test.args,
		})
		check(callErr != nil || result != nil && result.IsError,
			"SDK silently ignored unsupported top-level argument on "+test.name)
	}
	boxList := call(ctx, admin, "box_list", map[string]any{})
	items, ok := boxList["boxes"].([]any)
	check(ok && len(items) == 0,
		"unsupported root_pool attempted a native Create despite schema refusal")
	fmt.Println("S2_NATIVE_MCP_ALL_24_CLOSED_INPUT_SCHEMAS=PASS")
	fmt.Println("S2_P1_REAL_OFFICIAL_SDK_13_TYPED_TOOL_NEGATIVES_NO_NATIVE_EFFECT=PASS")
}

// Inspect the actual stateless MCP HTTP response, not merely a source-level
// SetCacheable declaration: private operations must not be reusable by shared
// HTTP intermediaries or sent with positive public freshness.
func privateHTTPMCPResponse(ctx context.Context, endpoint, token string) {
	raw := []byte(`{"jsonrpc":"2.0","id":711,"method":"tools/call","params":{"name":"host_status","arguments":{}}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	check(err == nil, "cannot build real MCP cache-control request")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	check(err == nil && resp != nil, "real authenticated HTTP cache-control response unavailable")
	defer resp.Body.Close()
	check(resp.StatusCode == http.StatusOK, "real authenticated MCP HTTP response was not 200")
	cache := strings.ToLower(resp.Header.Get("Cache-Control"))
	check(strings.Contains(cache, "private") && !strings.Contains(cache, "public") &&
		(strings.Contains(cache, "no-store") || strings.Contains(cache, "no-cache") ||
			strings.Contains(cache, "max-age=0")),
		fmt.Sprintf("MCP private response cache policy insufficient (cache_control=%q)", cache))
	fmt.Println("S2_P1_REAL_AUTHENTICATED_HTTP_PRIVATE_ZERO_TTL_CACHE_CONTROL=PASS")
}

// The original full native probe and installed Scoped subset share the exact
// discovery and Exec assertions; a subset never emits the full S2 verdict.
func verifyToolCatalog(ctx context.Context, admin *mcp.ClientSession) {
	inv, err := admin.ListTools(ctx, nil)
	if err != nil {
		panic(err)
	}
	expected := map[string]bool{
		"host_status": true, "box_create": true, "box_list": true, "box_get": true, "box_log_read": true, "image_list": true, "volume_list": true, "image_apply": true, "box_clone": true, "box_rebuild": true, "volume_apply": true, "artifact_read": true, "artifact_apply": true, "box_snapshot_apply": true, "box_backup_apply": true, "box_import": true,
		"box_update": true, "box_start": true, "box_stop": true, "box_delete": true,
		"box_exec": true, "operation_get": true, "operation_list": true,
		"operation_output_get": true, "operation_cancel": true, "operation_recover": true,
		"box_file_list": true, "box_file_read": true, "box_file_apply": true, "box_file_search": true, "box_file_transfer": true,
		"box_peer_set": true, "box_activity_get": true,
		"port_forward_list": true, "port_forward_create": true, "port_forward_delete": true, "box_wait_ready": true,
	}
	check(len(inv.Tools) == len(expected), "exact 32 public MCP Tools including Activity and native forwards discovery")
	seenTools := map[string]bool{}
	for _, t := range inv.Tools {
		check(expected[t.Name] && !seenTools[t.Name], "unexpected or duplicate Tool "+t.Name)
		seenTools[t.Name] = true
		// A real SDK ListTools over HTTP must advertise safety/caching
		// annotations, not just tool names in local registration code.
		read := map[string]bool{
			"host_status": true, "box_list": true, "box_get": true, "box_log_read": true, "image_list": true, "volume_list": true, "artifact_read": true,
			"operation_get": true, "operation_list": true, "box_activity_get": true,
			"operation_output_get": true, "box_file_list": true,
			"box_file_read": true, "box_file_search": true, "port_forward_list": true,
		}[t.Name]
		check(t.Annotations != nil && t.Annotations.ReadOnlyHint == read &&
			t.Annotations.IdempotentHint == read &&
			t.Annotations.OpenWorldHint != nil && !*t.Annotations.OpenWorldHint &&
			t.Annotations.DestructiveHint != nil,
			"actual advertised MCP annotations do not match tool mutation/reader contract: "+t.Name)
		if read {
			check(!*t.Annotations.DestructiveHint,
				"read-only MCP Tool advertised destructive action: "+t.Name)
		}
	}
	fmt.Println("S2_NATIVE_MCP_DISCOVERY_24_OF_24=PASS")
	fmt.Println("S2_NATIVE_MCP_TOOL_ANNOTATIONS_ACTUALLY_ADVERTISED=PASS")
}

// P1 checks the real installed MCP -> exact native read path, not the SDK
// fixture alone. Empty console data is valid; do not claim a missing log.
func verifyObservability(ctx context.Context, admin *mcp.ClientSession, uuid string, running bool) {
	result := call(ctx, admin, "box_get", map[string]any{"box_id": uuid, "view": "metrics"})
	metrics := child(result, "metrics")
	check(field(child(result, "box"), "box_id") == uuid && field(result, "observed_at") != "" &&
		field(metrics, "source") == "INCUS_INSTANCE_FULL" && field(metrics, "kind") == "POINT_SAMPLE" &&
		result["instance_full"] == nil, "P1 metrics scope or observation mismatch")
	if running {
		check(field(metrics, "state") == "Running" && child(metrics, "cpu") != nil &&
			child(metrics, "memory") != nil && metrics["processes"] != nil, "P1 running metrics missing")
	} else {
		check(metrics["cpu"] == nil && metrics["memory"] == nil && metrics["processes"] == nil,
			"P1 stopped state invented runtime counters")
	}
	list := call(ctx, admin, "box_log_read", map[string]any{"box_id": uuid, "mode": "list", "limit": 128})
	logs := child(list, "log")
	check(field(list, "box_id") == uuid && field(logs, "mode") == "list" &&
		field(logs, "observed_at") != "", "P1 log listing lacks exact identity")
	names, _ := logs["names"].([]any)
	if running {
		check(len(names) > 0, "P1 running fixture did not expose any named native instance log")
	}
	readPage := func(mode, name string) {
		args := map[string]any{"box_id": uuid, "mode": mode, "limit": 128}
		if name != "" {
			args["log_name"] = name
		}
		out := call(ctx, admin, "box_log_read", args)
		page := child(out, "log")
		data, err := base64.StdEncoding.DecodeString(field(page, "content_base64"))
		check(err == nil && field(out, "box_id") == uuid && field(page, "mode") == mode &&
			len(data) <= 128 && page["bytes"] == float64(len(data)) &&
			page["next_offset"] == float64(len(data)) && field(page, "consistency") == "LIVE_MAY_ROTATE" &&
			field(page, "observed_at") != "", "P1 log page scope or bounds mismatch")
		if page["eof"] == false {
			args["offset"] = len(data)
			next := child(call(ctx, admin, "box_log_read", args), "log")
			check(next["offset"] == float64(len(data)), "P1 next log offset mismatch")
		}
	}
	if len(names) > 0 {
		name, ok := names[0].(string)
		check(ok && name != "", "P1 native log name invalid")
		readPage("instance", name)
	}
	readPage("console", "")
	for _, sample := range []struct {
		tool string
		args map[string]any
	}{
		{"box_log_read", map[string]any{"box_id": "00000000-0000-4000-8000-000000000204", "mode": "list"}},
		{"box_log_read", map[string]any{"box_id": uuid, "mode": "instance", "log_name": "../lxc.log"}},
		{"box_log_read", map[string]any{"box_id": uuid, "mode": "console", "limit": 65537}},
		{"box_get", map[string]any{"box_id": uuid, "view": "metrics", "detail": true}},
		{"box_get", map[string]any{"box_id": "00000000-0000-4000-8000-000000000204", "view": "metrics"}},
	} {
		res, err := admin.CallTool(ctx, &mcp.CallToolParams{Name: sample.tool, Arguments: sample.args})
		check(err != nil || res != nil && res.IsError, "P1 invalid or unauthorized observation accepted")
	}
	fmt.Printf("PR204_P1_NATIVE_OBSERVABILITY=PASS running=%t uuid=%s names=%d\n", running, uuid, len(names))
}

func verifyExecOutputs(ctx context.Context, admin *mcp.ClientSession, url, token, uuid string) *mcp.ClientSession {
	cmd := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "printf s2-out; printf s2-err >&2; exit 7"},
		"idempotency_key": "native-s2-exec-nonzero-001",
		"work_ref":        "lab/s2", "agent_ref": "prober-02"})
	execID := id(cmd)
	er := wait(ctx, admin, execID)
	check(field(er, "state") == "SUCCEEDED", "guest command execution not recorded")
	admin.Close()
	admin = connect(ctx, url, token)
	for _, mode := range []struct{ name, want string }{{"stdout", "s2-out"}, {"stderr", "s2-err"}} {
		stream := call(ctx, admin, "operation_output_get", map[string]any{
			"operation_id": execID, "stream": mode.name, "limit": 4096})
		raw, err := base64.StdEncoding.DecodeString(field(stream, "content_base64"))
		if err != nil {
			panic(err)
		}
		check(strings.Contains(string(raw), mode.want), mode.name+" recorded output mismatch")
		check(stream["exit_code"] == float64(7), mode.name+" did not retain observed guest exit 7")
		check(stream["command_success"] == false, mode.name+" falsely marked guest exit 7 as success")
	}
	fmt.Println("S2_NATIVE_EXEC_RECONNECT_EXIT_7_STDOUT_STDERR=PASS")

	noisy := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "yes x | head -c 70000"},
		"idempotency_key": "native-s2-noisy-paginated-exec-001"})
	noisyID := id(noisy)
	wait(ctx, admin, noisyID)
	firstPage := call(ctx, admin, "operation_output_get", map[string]any{
		"operation_id": noisyID, "stream": "stdout", "offset": 0, "limit": 65536})
	firstBytes, err := base64.StdEncoding.DecodeString(field(firstPage, "content_base64"))
	if err != nil {
		panic(err)
	}
	check(len(firstBytes) == 65536 && firstPage["ended"] == false,
		"noisy output first page must be bounded, not silently truncated")
	secondPage := call(ctx, admin, "operation_output_get", map[string]any{
		"operation_id": noisyID, "stream": "stdout", "offset": 65536, "limit": 65536})
	secondBytes, err := base64.StdEncoding.DecodeString(field(secondPage, "content_base64"))
	if err != nil {
		panic(err)
	}
	check(len(firstBytes)+len(secondBytes) == 70000 && secondPage["ended"] == true,
		"noisy output second page did not resume original native evidence")
	fmt.Println("S2_NATIVE_NOISY_EXEC_PAGINATION_70K=PASS")

	// Read cap is a public API budget, not proof that Incus truncated its
	// underlying recorded files. Produce >16MiB on each real guest stream,
	// then demand an exactly bounded page and explicit truncation marker.
	large := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c",
			"head -c 16777220 /dev/zero | tr '\\000' Z; head -c 16777220 /dev/zero | tr '\\000' Z >&2"},
		"idempotency_key": "native-s2-dual-stream-over-16m-001",
	})
	largeID := id(large)
	largeFinal := wait(ctx, admin, largeID)
	for _, stream := range []string{"stdout", "stderr"} {
		bounded := call(ctx, admin, "operation_output_get", map[string]any{
			"operation_id": largeID, "stream": stream,
			"offset": 16777200, "limit": 65536,
		})
		chunk, e := base64.StdEncoding.DecodeString(field(bounded, "content_base64"))
		if e != nil {
			panic(e)
		}
		fmt.Printf("S2_NATIVE_DUAL_STREAM_META stream=%s got=%d ended=%v truncated=%v next=%v exit=%v\n",
			stream, len(chunk), bounded["ended"], bounded["truncated"], bounded["next_offset"], bounded["exit_code"])
		check(len(chunk) == 16 && strings.Trim(string(chunk), "Z") == "" &&
			bounded["ended"] == true && bounded["truncated"] == true &&
			bounded["next_offset"] == float64(16777216),
			"real recorded "+stream+" breached 16MiB public read cap or hid truncation")
	}
	tooLarge, tooLargeErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_output_get", Arguments: map[string]any{
			"operation_id": largeID, "stream": "stdout",
			"offset": 16777217, "limit": 1,
		}})
	check(tooLargeErr != nil || tooLarge != nil && tooLarge.IsError,
		"oversized native recorded output offset unexpectedly accepted")
	fmt.Println("S2_NATIVE_DUAL_STREAM_16M_OUTPUT_READ_BUDGET=PASS")

	// Only the single-use CI test harness requests this rendezvous. Keep the
	// original completed native Exec logs present until an *independent* host
	// witness has measured the actual spool files and backing filesystem.
	// The MCP byte cap alone cannot establish any physical storage bound.
	if dir := os.Getenv("BW_S2_OUTPUT_WITNESS_DIR"); dir != "" {
		check(strings.HasPrefix(dir, "/tmp/bw-v1-s2-ghci."),
			"native output witness requires the disposable GitHub CI workspace")
		nativeID := field(largeFinal, "native_operation_id")
		check(nativeID != "", "completed large Exec has no original native operation ID")
		if err := os.WriteFile(dir+"/output-witness.ready", []byte(nativeID), 0600); err != nil {
			panic(err)
		}
		released := false
		for n := 0; n < 180; n++ {
			if _, err := os.Stat(dir + "/output-witness.release"); err == nil {
				released = true
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		check(released, "independent native disk witness did not release the original completed Exec")
	}

	delayed := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "sleep 1; printf delayed-ok"},
		"timeout_ms": 5000, "idempotency_key": "native-s2-delayed-time-bounded-exec-01"})
	delayedID := id(delayed)
	wait(ctx, admin, delayedID)
	delayedOut := call(ctx, admin, "operation_output_get", map[string]any{
		"operation_id": delayedID, "stream": "stdout"})
	delayedData, err := base64.StdEncoding.DecodeString(field(delayedOut, "content_base64"))
	if err != nil {
		panic(err)
	}
	check(string(delayedData) == "delayed-ok" && delayedOut["exit_code"] == float64(0) &&
		delayedOut["command_success"] == true, "bounded delayed Exec lost exit/output")
	fmt.Println("S2_NATIVE_DELAYED_EXEC_TIMEOUT_BUDGET=PASS")

	quiet := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/true"},
		"idempotency_key": "native-s2-quiet-exec-zero-001"})
	quietID := id(quiet)
	wait(ctx, admin, quietID)
	quietOut := call(ctx, admin, "operation_output_get", map[string]any{
		"operation_id": quietID, "stream": "stdout"})
	check(field(quietOut, "content_base64") == "" && quietOut["ended"] == true &&
		quietOut["exit_code"] == float64(0), "quiet Exec fabricated output or lost return")
	fmt.Println("S2_NATIVE_QUIET_EXEC_RECORDED_ZERO_EXIT=PASS")

	// A command that emits continuously for far longer than its admitted
	// timeout must stop on the guest budget, not on the MCP request lifetime.
	// The guest command also has a finite outer loop so a broken timeout yields
	// an explicit failed assertion rather than trapping the disposable runner.
	// The native Operation can finish successfully while the guest command
	// has the distinct nonzero timeout exit and bounded recorded stdout.
	continuous := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c",
			"i=0; while [ \"$i\" -lt 200 ]; do printf 'continuous-guest-stdout-110x\\n'; i=$((i+1)); sleep 0.05; done"},
		"timeout_ms":      1600,
		"idempotency_key": "native-s2-continuous-output-timeout-01",
	})
	continuousID := id(continuous)
	continuousFinal := wait(ctx, admin, continuousID)
	check(field(continuousFinal, "state") == "SUCCEEDED",
		"guest timeout falsely marked native Operation as unknown or failed")
	continuousOut := call(ctx, admin, "operation_output_get", map[string]any{
		"operation_id": continuousID, "stream": "stdout", "offset": 0, "limit": 65536,
	})
	continuousBytes, continuousErr := base64.StdEncoding.DecodeString(field(continuousOut, "content_base64"))
	check(continuousErr == nil && len(continuousBytes) > 0 &&
		len(continuousBytes) <= 65536 &&
		strings.Contains(string(continuousBytes), "continuous-guest-stdout-110x") &&
		continuousOut["command_success"] == false &&
		continuousOut["exit_code"] == float64(124),
		"bounded continuously emitting guest did not stop with GNU timeout exit 124")
	fmt.Println("S2_P2_REAL_CONTINUOUS_STDOUT_GUEST_TIMEOUT_NOT_MCP_CANCELLATION=PASS")

	// A deliberately cancelled read-side long poll cannot cancel or undo
	// the already accepted native Exec. Use a fresh client for the broken
	// HTTP request so the original actor session remains independent.
	slow := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "sleep 3; printf still-ran"},
		"idempotency_key": "native-s2-cancel-only-read-poll-001"})
	slowID := id(slow)
	poller := connect(ctx, url, token)
	readCtx, stopReading := context.WithTimeout(ctx, 250*time.Millisecond)
	_, waitErr := poller.CallTool(readCtx, &mcp.CallToolParams{Name: "operation_get",
		Arguments: map[string]any{"operation_id": slowID, "wait_ms": 20000}})
	stopReading()
	_ = poller.Close()
	check(waitErr != nil, "canceled long read unexpectedly claimed native completion")
	finished := wait(ctx, admin, slowID)
	check(field(finished, "state") == "SUCCEEDED",
		"canceled read-side poll changed original native execution")
	pollOut := call(ctx, admin, "operation_output_get", map[string]any{
		"operation_id": slowID, "stream": "stdout"})
	pollBytes, pollErr := base64.StdEncoding.DecodeString(field(pollOut, "content_base64"))
	if pollErr != nil {
		panic(pollErr)
	}
	check(string(pollBytes) == "still-ran" && pollOut["exit_code"] == float64(0),
		"client read cancellation propagated to guest Exec")
	fmt.Println("S2_NATIVE_CANCELLED_LONG_POLL_IS_READ_ONLY=PASS")

	// Native detached/recorded Exec cannot be cancelled after it finishes.
	// The cancellation request has its own failed receipt and must not
	// retroactively change the original verified guest completion.
	cancelled := call(ctx, admin, "operation_cancel", map[string]any{
		"target_operation_id": execID, "idempotency_key": "native-s2-exec-late-cancel-01"})
	cancelReceipt := child(cancelled, "cancel_operation")
	cancelID := field(cancelReceipt, "operation_id")
	check(cancelID != "" && cancelID != execID, "cancellation forged original operation ID")
	var cancelState string
	for i := 0; i < 30; i++ {
		cancelState = field(child(call(ctx, admin, "operation_get", map[string]any{
			"operation_id": cancelID, "wait_ms": 300}), "operation"), "state")
		if cancelState == "FAILED" || cancelState == "UNKNOWN" || cancelState == "SUCCEEDED" {
			break
		}
	}
	check(cancelState == "FAILED", "detached Exec cancellation lied: "+cancelState)
	execAgain := child(call(ctx, admin, "operation_get", map[string]any{"operation_id": execID}), "operation")
	check(field(execAgain, "state") == "SUCCEEDED",
		"unsupported cancellation rewrote original Exec")
	fmt.Println("S2_NATIVE_EXEC_UNSUPPORTED_CANCEL_TRUTHFUL=PASS")

	return admin
}

// Only the guarded one-use installed CI fixture runs this subset.
func installedExecOutputOnly() {
	check(os.Getenv("GITHUB_ACTIONS") == "true" &&
		os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted", "one-use hosted CI required")
	url, token := os.Getenv("BW_S2_MCP_URL"), os.Getenv("BW_S2_ADMIN_TOKEN")
	check(url == "http://127.0.0.1:18650/mcp" && token != "", "installed loopback actor required")
	check(os.Getenv("BW_S2_OUTPUT_WITNESS_DIR") == "", "full S2 physical spool witness uses original lane")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	admin := connect(ctx, url, token)
	defer admin.Close()
	status := call(ctx, admin, "host_status", map[string]any{})
	check(field(status, "peer_mode") == "SCOPED_V2", "installed Scoped service required")
	verifyToolCatalog(ctx, admin)
	check(len(call(ctx, admin, "box_list", map[string]any{})["boxes"].([]any)) == 0,
		"installed subset requires empty native inventory")
	created := call(ctx, admin, "box_create", map[string]any{
		"name": "bw-s2-scoped-sdk-output", "cpu": 1, "memory_mib": 512, "disk_gib": 2,
		"start": true, "internet": false, "idempotency_key": "pr191-sdk-output-create-01"})
	uuid := field(wait(ctx, admin, id(created)), "box_uuid")
	check(uuid != "", "missing exact created UUID")
	admin = verifyExecOutputs(ctx, admin, url, token, uuid)
	verifyObservability(ctx, admin, uuid, true)
	defer admin.Close()
	stopped := call(ctx, admin, "box_stop", map[string]any{
		"box_id": uuid, "idempotency_key": "pr191-sdk-output-stop-01"})
	wait(ctx, admin, id(stopped))
	verifyObservability(ctx, admin, uuid, false)
	deleted := call(ctx, admin, "box_delete", map[string]any{
		"box_id": uuid, "idempotency_key": "pr191-sdk-output-delete-01"})
	wait(ctx, admin, id(deleted))
	check(len(call(ctx, admin, "box_list", map[string]any{})["boxes"].([]any)) == 0,
		"installed subset left an owned Box")
	fmt.Printf("P1B_SCOPED_CURRENT_SDK_OUTPUT_SUBSET=PASS %s %s %s\n", uuid, id(created), id(deleted))
}

func main() {
	if os.Getenv("BW_PR204_P4_MCP_ONLY") == "1" {
		verifyArchiveWorkflows()
		return
	}
	if os.Getenv("BW_PR204_P3_MCP_ONLY") == "1" {
		verifyVolumeWorkflows()
		return
	}
	if os.Getenv("BW_PR204_P2_MCP_ONLY") == "1" {
		verifyEnvironmentWorkflows()
		return
	}
	if os.Getenv("BW_S2_INSTALLED_EXEC_OUTPUT_ONLY") == "1" {
		installedExecOutputOnly()
		return
	}
	url, token := os.Getenv("BW_S2_MCP_URL"), os.Getenv("BW_S2_ADMIN_TOKEN")
	installed := os.Getenv("BW_S2_INSTALLED_SCOPED_NATIVE") == "1"
	if installed {
		check(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" &&
			url == "http://127.0.0.1:18650/mcp", "installed Scoped test requires one-use hosted runner")
	}
	peer := os.Getenv("BW_S2_PEER_TOKEN")
	admin2Token := os.Getenv("BW_S2_ADMIN2_TOKEN")
	admin1ID := os.Getenv("BW_S2_ADMIN1_ID")
	admin2ID := os.Getenv("BW_S2_ADMIN2_ID")
	expiredToken := os.Getenv("BW_S2_EXPIRED_TOKEN")
	revokedToken := os.Getenv("BW_S2_REVOKED_TOKEN")
	foreignLayerID := os.Getenv("BW_S2_FOREIGN_LAYER_OPID")
	check(strings.HasPrefix(url, "http://127.0.0.1:"), "MCP must be loopback")
	check(token != "" && peer != "" && admin2Token != "" && len(admin1ID) == 32 &&
		len(admin2ID) == 32 && admin1ID != admin2ID &&
		expiredToken != "" && revokedToken != "" && len(foreignLayerID) == 32,
		"independent credential/layer identities required")
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Minute)
	defer cancel()
	admin := connect(ctx, url, token)
	defer admin.Close()
	admin2 := connect(ctx, url, admin2Token)
	defer admin2.Close()
	peerSession := connect(ctx, url, peer)
	defer peerSession.Close()
	if installed {
		status := call(ctx, admin, "host_status", map[string]any{})
		check(field(status, "peer_mode") == "SCOPED_V2", "installed Scoped service required")
	}
	verifyToolCatalog(ctx, admin)
	hostileProtocolMatrix(ctx, admin, peerSession)
	hostileTypedToolMatrix(ctx, admin)
	privateHTTPMCPResponse(ctx, url, token)

	// An authorized peer must still fail validation of malformed typed inputs.
	denied, err := peerSession.CallTool(ctx, &mcp.CallToolParams{Name: "box_create",
		Arguments: map[string]any{"name": "s2-invalid-schema", "cpu": "invalid",
			"idempotency_key": "native-peer-invalid-schema-01"}})
	check(err != nil || (denied != nil && denied.IsError), "invalid typed Create admitted")
	fmt.Println("S2_NATIVE_INVALID_SCHEMA_CREATE_REFUSED=PASS")

	// Deterministic original ADMITTED but never dispatched, seeded using the
	// exact candidate's SQLite Store under the same nonroot service actor.
	// Official SDK cancellation must return a *separate* durable receipt and
	// cannot fabricate an Incus operation or undo an already running guest.
	queuedID := os.Getenv("BW_S2_QUEUED_CANCEL_OPID")
	check(len(queuedID) == 32, "missing one-use original queued Operation")
	legacyTextReceipt(ctx, admin, queuedID)
	queued := child(call(ctx, admin, "operation_get", map[string]any{
		"operation_id": queuedID}), "operation")
	check(field(queued, "state") == "ADMITTED" &&
		field(queued, "native_operation_id") == "",
		"test fixture already dispatched; cancellation cannot be proven")
	cancelArgs := map[string]any{
		"target_operation_id": queuedID,
		"idempotency_key":     "native-s2-queued-cancel-tool-original-01",
	}
	queuedCancelResponse := call(ctx, admin, "operation_cancel", cancelArgs)
	cancelOp := child(queuedCancelResponse, "cancel_operation")
	queuedCancelID := id(cancelOp)
	check(queuedCancelID != queuedID, "cancel forged original native Operation")
	cancelFinal := wait(ctx, admin, queuedCancelID)
	check(field(cancelFinal, "native_operation_id") == "",
		"queued cancellation invented a native Incus operation")
	originalCancelled := child(call(ctx, admin, "operation_get", map[string]any{
		"operation_id": queuedID}), "operation")
	check(field(originalCancelled, "state") == "CANCELLED" &&
		field(originalCancelled, "native_operation_id") == "",
		"original queued claim not cancelled without native dispatch")
	cancelReplay := call(ctx, admin, "operation_cancel", cancelArgs)
	check(id(child(cancelReplay, "cancel_operation")) == queuedCancelID &&
		child(cancelReplay, "cancel_operation")["duplicate"] == true,
		"same cancel key did not replay original cancellation")
	queuedPage := child(call(ctx, admin, "operation_list", map[string]any{
		"work_ref": "lab/queued-cancel", "state": "CANCELLED", "limit": 10}), "page")
	queuedRows, ok := queuedPage["operations"].([]any)
	check(ok && len(queuedRows) == 1 &&
		field(queuedRows[0].(map[string]any), "operation_id") == queuedID,
		"cancelled queued operation absent from scoped indexed history")

	fmt.Println("S2_NATIVE_QUEUED_UNDISPATCHED_CANCEL_NO_NATIVE_EFFECT=PASS")

	// TC-005 negative/indexed pagination of >100 fully durable records
	// seeded in the same disposable ledger, observed only through the
	// authenticated official MCP Go SDK and a distinct admin actor.
	historyIDs := map[string]bool{}
	historyCursor := ""
	for pageNumber := 0; pageNumber < 3; pageNumber++ {
		args := map[string]any{
			"work_ref": "lab/history-120", "state": "CANCELLED", "limit": 50,
		}
		if historyCursor != "" {
			args["cursor"] = historyCursor
		}
		historyPage := child(call(ctx, admin, "operation_list", args), "page")
		rows, ok := historyPage["operations"].([]any)
		want := 50
		if pageNumber == 2 {
			want = 20
		}
		check(ok && len(rows) == want, "native indexed >100 history page length mismatch")
		for _, raw := range rows {
			rec, ok := raw.(map[string]any)
			check(ok && field(rec, "state") == "CANCELLED" &&
				field(rec, "work_ref") == "lab/history-120" &&
				field(rec, "native_operation_id") == "",
				"history pagination admitted unrequested original or native ID")
			opID := id(rec)
			check(!historyIDs[opID], "history cursor repeated a prior immutable original")
			historyIDs[opID] = true
		}
		historyCursor = field(historyPage, "next_cursor")
		check((pageNumber == 2 && historyCursor == "") ||
			(pageNumber < 2 && historyCursor != ""),
			"native history cursor missing, stale or fabricating fourth page")
		if pageNumber == 0 {
			// The cursor is HMAC bound to original requester, role and filters.
			otherActorAttempt, otherActorErr := admin2.CallTool(ctx, &mcp.CallToolParams{
				Name: "operation_list", Arguments: map[string]any{
					"work_ref": "lab/history-120", "state": "CANCELLED",
					"limit": 50, "cursor": historyCursor},
			})
			check(otherActorErr != nil ||
				otherActorAttempt != nil && otherActorAttempt.IsError,
				"native HMAC history cursor crossed authenticated actor")
			wrongFilterAttempt, wrongFilterErr := admin.CallTool(ctx, &mcp.CallToolParams{
				Name: "operation_list", Arguments: map[string]any{
					"work_ref": "lab/history-120", "state": "FAILED",
					"limit": 50, "cursor": historyCursor},
			})
			check(wrongFilterErr != nil ||
				wrongFilterAttempt != nil && wrongFilterAttempt.IsError,
				"native HMAC cursor was reused with a different state filter")
			// Before requesting page two, a separate non-root process commits
			// 12 more operations to the same original SQLite while MCP serve
			// stays active. The original signed cursor must not shift its page.
			dir := os.Getenv("BW_S2_HISTORY_CURSOR_WITNESS_DIR")
			check(strings.HasPrefix(dir, "/tmp/bw-v1-s2-ghci."),
				"concurrent SQLite witness needs one-use CI workspace")
			if err := os.WriteFile(dir+"/history-cursor.ready", []byte("first-page-observed"), 0600); err != nil {
				panic(err)
			}
			released := false
			for i := 0; i < 200; i++ {
				if _, err := os.Stat(dir + "/history-cursor.release"); err == nil {
					released = true
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			check(released, "independent SQLite concurrent writer failed to release cursor")
		}
	}
	check(len(historyIDs) == 120, "failed durable history total 120")
	// A fresh unpaginated request MUST now expose the 12 newer rows while
	// the previously issued cursor returned only the 120 originals.
	// A new cursor traverses ALL 132 rows in ascending original order.
	// Later inserts cannot appear at the beginning of the first page.
	// The new 12 rows are visible only on that cursor's final page.
	newlyVisible := 0
	freshCount := 0
	freshCursor := ""
	for pageNumber := 0; pageNumber < 3; pageNumber++ {
		args := map[string]any{
			"work_ref": "lab/history-120", "state": "CANCELLED", "limit": 50,
		}
		if freshCursor != "" {
			args["cursor"] = freshCursor
		}
		recent := child(call(ctx, admin, "operation_list", args), "page")
		recentRows, ok := recent["operations"].([]any)
		want := 50
		if pageNumber == 2 {
			want = 32
		}
		check(ok && len(recentRows) == want, "fresh history page count changed after concurrent append")
		for _, raw := range recentRows {
			rec, ok := raw.(map[string]any)
			check(ok, "concurrent history response malformed")
			if !historyIDs[id(rec)] {
				newlyVisible++
			}
			freshCount++
		}
		freshCursor = field(recent, "next_cursor")
		check((pageNumber == 2 && freshCursor == "") ||
			(pageNumber < 2 && freshCursor != ""), "fresh history cursor termination invalid")
	}
	check(newlyVisible == 12 && freshCount == 132,
		"new signed cursor did not expose exactly 12 additional durable rows")
	fmt.Println("S2_NATIVE_CONCURRENT_HISTORY_PAGING_STABLE_NEW_ROWS_VISIBLE=PASS")
	future := time.Now().Add(time.Hour).UnixNano()
	past := time.Now().Add(-time.Hour).UnixNano()
	historyFuture := child(call(ctx, admin, "operation_list", map[string]any{
		"work_ref": "lab/history-120", "since_ns": future, "limit": 50,
	}), "page")
	futureRows, ok := historyFuture["operations"].([]any)
	check(ok && len(futureRows) == 0, "future time boundary returned past operations")
	historyPast := child(call(ctx, admin, "operation_list", map[string]any{
		"work_ref": "lab/history-120", "until_ns": past, "limit": 50,
	}), "page")
	pastRows, ok := historyPast["operations"].([]any)
	check(ok && len(pastRows) == 0, "historic time boundary leaked later operations")
	invalidTime, invalidTimeErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_list", Arguments: map[string]any{
			"work_ref": "lab/history-120", "since_ns": future, "until_ns": past},
	})
	check(invalidTimeErr != nil || invalidTime != nil && invalidTime.IsError,
		"reversed native history time filter accepted")
	peerHistory := child(call(ctx, peerSession, "operation_list", map[string]any{
		"work_ref": "lab/history-120", "state": "CANCELLED", "limit": 50,
	}), "page")
	peerHistoryRows, ok := peerHistory["operations"].([]any)
	check(ok && len(peerHistoryRows) > 0,
		"authorized independent Actor cannot inspect same-Layer cancelled history")
	fmt.Println("S2_NATIVE_INDEXED_120_HISTORY_STATE_TIME_HMAC_SCOPE=PASS")

	// The same authenticated actor ID in a different controller layer is
	// not permission to access that original, even for a scoped admin.
	foreignRead, foreignErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_get", Arguments: map[string]any{"operation_id": foreignLayerID},
	})
	check(foreignErr != nil || foreignRead != nil && foreignRead.IsError,
		"configured Project admin read cross-layer original by exact ID")
	foreignPage := child(call(ctx, admin, "operation_list", map[string]any{
		"work_ref": "lab/foreign-layer", "limit": 10,
	}), "page")
	foreignRows, ok := foreignPage["operations"].([]any)
	check(ok && len(foreignRows) == 0,
		"configured Project admin borrowed foreign-layer work label")
	foreignCancel, foreignCancelErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_cancel", Arguments: map[string]any{
			"target_operation_id": foreignLayerID,
			"idempotency_key":     "native-s2-foreign-layer-cancel-denied-0001"},
	})
	check(foreignCancelErr != nil || foreignCancel != nil && foreignCancel.IsError,
		"configured Project admin requested cancellation of foreign-layer record")
	fmt.Println("S2_NATIVE_SAME_ACTOR_DIFFERENT_LAYER_DENIED=PASS")

	// A revoked or expired token must not invoke the indexed operation API.
	// These requests go over the actual loopback MCP HTTP gate, while the
	// positive functional reads above use the official SDK.
	time.Sleep(2 * time.Second)
	for _, forbidden := range []struct{ token, label string }{
		{expiredToken, "expired"}, {revokedToken, "revoked"},
	} {
		body := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"operation_list","arguments":{"work_ref":"lab/history-120"}}}`)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
		check(err == nil, "cannot construct expired/revoked history request")
		req.Header.Set("Authorization", "Bearer "+forbidden.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		check(err == nil && resp != nil, forbidden.label+" token request transport failed")
		check(resp.StatusCode == http.StatusUnauthorized,
			forbidden.label+" token accessed native MCP history after disqualification")
		_ = resp.Body.Close()
	}
	fmt.Println("S2_NATIVE_EXPIRED_AND_REVOKED_TOKENS_HISTORY_DENIED=PASS")

	name := "bw-s2-ghci-110a"
	key := "native-s2-create-once-20261110"
	args := map[string]any{"name": name, "cpu": 1, "memory_mib": 512, "disk_gib": 2,
		"start": false, "idempotency_key": key, "work_ref": "lab/s2", "agent_ref": "prober-01"}
	// Official SDK progress-token request: native asynchronous admission is
	// immediately durable and is not a long-lived MCP progress stream.
	createWithProgress := &mcp.CallToolParams{Name: "box_create", Arguments: args}
	createWithProgress.SetProgressToken("s2-native-create-optional-progress-001")
	createResponse, createErr := admin.CallTool(ctx, createWithProgress)
	check(createErr == nil && createResponse != nil && !createResponse.IsError,
		"progress-token native create failed immediate durable admission")
	created := decoded(createResponse)
	original := id(created)
	concurrentOriginalCreate(ctx, url, token, args, original)
	again := call(ctx, admin, "box_create", args)
	check(id(again) == original, "same key unexpectedly created second operation")
	fmt.Println("S2_NATIVE_CREATE_IDEMPOTENCY=PASS")
	contradictory := map[string]any{}
	for k, v := range args {
		contradictory[k] = v
	}
	contradictory["cpu"] = 2
	conflict, conflictErr := admin.CallTool(ctx, &mcp.CallToolParams{Name: "box_create", Arguments: contradictory})
	check(conflictErr != nil || conflict != nil && conflict.IsError,
		"same actor/key with different native create intent was accepted")
	distinctKey := map[string]any{}
	for k, v := range args {
		distinctKey[k] = v
	}
	distinctKey["idempotency_key"] = "native-s2-conflicting-name-second-key-01"
	other, otherErr := admin.CallTool(ctx, &mcp.CallToolParams{Name: "box_create", Arguments: distinctKey})
	if otherErr == nil && other != nil && !other.IsError {
		// If original create already completed, the new key may be
		// admitted but MUST fail before any duplicate native create.
		retryOp := id(decoded(other))
		outcome := ""
		for i := 0; i < 50; i++ {
			receipt := child(call(ctx, admin, "operation_get", map[string]any{
				"operation_id": retryOp, "wait_ms": 300}), "operation")
			outcome = field(receipt, "state")
			if outcome == "FAILED" || outcome == "UNKNOWN" || outcome == "SUCCEEDED" {
				break
			}
		}
		check(outcome == "FAILED", "different key made duplicate native create: "+outcome)
	}
	fmt.Println("S2_NATIVE_SAME_KEY_CONFLICT_AND_DIFFERENT_KEY_DUPLICATE_DENIED=PASS")
	cr := wait(ctx, admin, original)
	uuid := field(cr, "box_uuid")
	check(uuid != "", "verified native create did not persist UUID")
	box := child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "box_id") == uuid && field(box, "native_state") == "Stopped",
		"created native UUID/stopped state not confirmed")
	check(box["guest_ready"] == false, "stopped Box claimed guest readiness without a guest probe")
	check(box["internet"] == true,
		"omitted internet must create a Box with effective egress allow")
	fmt.Println("S2_NATIVE_CREATE_DEFAULT_INTERNET_ALLOW=PASS")
	fmt.Println("S2_NATIVE_CREATE_STOPPED_UUID=PASS")

	noopStop := call(ctx, admin, "box_stop", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-already-stopped-noop-001"})
	noopStopResult := wait(ctx, admin, id(noopStop))
	check(field(noopStopResult, "native_operation_id") == "",
		"already-stopped no-op invented a native Operation ID")
	fmt.Println("S2_NATIVE_STOP_ALREADY_STOPPED_NOOP=PASS")

	// Real client->HTTP MCP->typed server metadata extraction, not a
	// fabricated in-process CallToolRequest. A non-meta legacy caller is
	// already checked above; metadata labels are attribution, not auth.
	metaStop, metaErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Meta: mcp.Meta{
			"io.boxweave.work_ref":  "lab/native-meta",
			"io.boxweave.agent_ref": "native-agent-meta",
		},
		Name: "box_stop",
		Arguments: map[string]any{
			"box_id": uuid, "idempotency_key": "native-s2-meta-attribution-stop-01",
		},
	})
	check(metaErr == nil && metaStop != nil && !metaStop.IsError,
		"official Go SDK metadata-only request rejected unexpectedly")
	metaID := id(decoded(metaStop))
	metaReceipt := wait(ctx, admin, metaID)
	check(field(metaReceipt, "work_ref") == "lab/native-meta" &&
		field(metaReceipt, "agent_ref") == "native-agent-meta",
		"metadata labels were not immutably stored in original receipt")
	metaPage := child(call(ctx, admin, "operation_list", map[string]any{
		"work_ref": "lab/native-meta", "agent_ref": "native-agent-meta"}), "page")
	foundMeta := false
	if records, ok := metaPage["operations"].([]any); ok {
		for _, raw := range records {
			if op, ok := raw.(map[string]any); ok && field(op, "operation_id") == metaID {
				foundMeta = true
			}
		}
	}
	check(foundMeta, "metadata-correlated original cannot be found by authorized list")
	conflictingMeta, metaConflictErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Meta: mcp.Meta{"io.boxweave.work_ref": "lab/native-meta"},
		Name: "box_stop",
		Arguments: map[string]any{
			"box_id": uuid, "idempotency_key": "native-s2-meta-mismatch-deny-01",
			"work_ref": "lab/conflicting-client-arg",
		},
	})
	check(metaConflictErr != nil || conflictingMeta != nil && conflictingMeta.IsError,
		"metadata/argument mismatch escaped typed conflict validation")
	fmt.Println("S2_NATIVE_SDK_META_FALLBACK_CONFLICT_AND_INDEXED_SEARCH=PASS")

	foreignList := call(ctx, peerSession, "operation_list", map[string]any{"work_ref": "lab/s2"})
	private, _ := json.Marshal(foreignList)
	check(strings.Contains(string(private), original), "authorized peer could not recover same-Layer original work_ref")
	fmt.Println("S2_NATIVE_OPERATION_WORK_SCOPE=PASS")

	// The real installed server must list only its bound native UUID, not
	// an unrelated Project, guessed instance name, or database-only identity.
	listed := call(ctx, admin, "box_list", map[string]any{"limit": 20})
	foundBoxes, ok := listed["boxes"].([]any)
	check(ok && len(foundBoxes) == 1, "box_list did not return exactly the owned native Box")
	foundBox, ok := foundBoxes[0].(map[string]any)
	check(ok && field(foundBox, "box_id") == uuid, "box_list returned a foreign or stale Box")
	fmt.Println("S2_NATIVE_BOX_LIST_UUID=PASS")

	// Change CPU and RAM in a single typed native UpdateInstance without
	// replacing inherited NIC/root disk configuration.
	changed := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "cpu": 2, "memory_mib": 768,
		"idempotency_key": "native-s2-update-cpu-memory-01"})
	wait(ctx, admin, id(changed))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "cpu") == "2" && field(box, "memory") == "768MiB" &&
		field(box, "root_disk_size") == "2GiB",
		"CPU/RAM update erased omitted disk or did not persist")
	fmt.Println("S2_NATIVE_CPU_MEMORY_UPDATE_PRESERVES_DISK=PASS")

	internetOff := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "internet": false,
		"idempotency_key": "native-s2-internet-explicit-deny-001"})
	wait(ctx, admin, id(internetOff))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(box["internet"] == false && field(box, "cpu") == "2" &&
		field(box, "memory") == "768MiB" && field(box, "root_disk_size") == "2GiB",
		"per-box internet=false lost typed resource config or failed native readback")
	internetOn := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "internet": true,
		"idempotency_key": "native-s2-internet-explicit-allow-001"})
	wait(ctx, admin, id(internetOn))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(box["internet"] == true && field(box, "cpu") == "2" &&
		field(box, "memory") == "768MiB" && field(box, "root_disk_size") == "2GiB",
		"per-box internet=true lost typed resource config or failed native readback")
	fmt.Println("S2_NATIVE_INTERNET_EGRESS_FALSE_TRUE_READBACK_PRESERVES_RESOURCES=PASS")

	grown := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "disk_gib": 3,
		"idempotency_key": "native-s2-grow-owned-disk-01"})
	wait(ctx, admin, id(grown))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "root_disk_size") == "3GiB" && field(box, "cpu") == "2",
		"disk growth failed or wiped CPU setting")
	fmt.Println("S2_NATIVE_DISK_GROWTH_PRESERVES_CPU=PASS")

	nestingOn := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "security.nesting": true,
		"idempotency_key": "native-s2-opt-in-nesting-on-0001"})
	wait(ctx, admin, id(nestingOn))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(box["nesting"] == true && field(box, "cpu") == "2",
		"approved native nesting did not take effect or erased CPU")
	nestingOff := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "security.nesting": false,
		"idempotency_key": "native-s2-opt-in-nesting-off-001"})
	wait(ctx, admin, id(nestingOff))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(box["nesting"] == false && field(box, "root_disk_size") == "3GiB",
		"explicitly disabled nesting not effective or erased disk size")
	fmt.Println("S2_NATIVE_OPT_IN_NESTING_ENABLE_DISABLE=PASS")

	shrink := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "disk_gib": 2,
		"idempotency_key": "native-s2-shrink-must-be-denied-01"})
	shrinkID := id(shrink)
	var shrinkState string
	for i := 0; i < 30; i++ {
		shrinkState = field(child(call(ctx, admin, "operation_get", map[string]any{
			"operation_id": shrinkID, "wait_ms": 300}), "operation"), "state")
		if shrinkState == "FAILED" || shrinkState == "UNKNOWN" || shrinkState == "SUCCEEDED" {
			break
		}
	}
	check(shrinkState == "FAILED", "disk shrink was accepted or ambiguously dispatched: "+shrinkState)
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "root_disk_size") == "3GiB", "disk shrink changed native root device")
	fmt.Println("S2_NATIVE_DISK_SHRINK_DENIED=PASS")

	start := call(ctx, admin, "box_start", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-start-000000001"})
	sr := wait(ctx, admin, id(start))
	check(field(sr, "state") == "SUCCEEDED", "native start failed")
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "native_state") == "Running", "native box did not start")
	check(box["guest_ready"] == nil,
		"native Running must report unknown guest readiness (JSON null), not false/true without a real probe")
	fmt.Println("S2_NATIVE_RUNNING_NOT_CONFUSED_WITH_GUEST_READY=PASS")
	fmt.Println("S2_NATIVE_START=PASS")

	noopStart := call(ctx, admin, "box_start", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-already-running-noop-001"})
	noopStartResult := wait(ctx, admin, id(noopStart))
	check(field(noopStartResult, "native_operation_id") == "",
		"already-running no-op invented a native Operation ID")
	fmt.Println("S2_NATIVE_START_ALREADY_RUNNING_NOOP=PASS")

	// S2 first-start packet gate: both Boxes are created through official
	// MCP calls; only the installed non-root Project is used. The existing
	// native shared ACL has no peer-allow rules. A/B must each reach their
	// assigned bridge gateway (working routing), but not one another.
	peerCreate := call(ctx, admin, "box_create", map[string]any{
		"name": "bw-s2-peer-native-110c", "cpu": 1, "memory_mib": 512,
		"disk_gib": 2, "start": true, "internet": true,
		"idempotency_key": "native-s2-second-private-box-start-001",
	})
	peerReceipt := wait(ctx, admin, id(peerCreate))
	peerUUID := field(peerReceipt, "box_uuid")
	check(peerUUID != "" && peerUUID != uuid,
		"new native peer did not get its separate true incarnation")
	peerBox := child(call(ctx, admin, "box_get", map[string]any{"box_id": peerUUID}), "box")
	check(field(peerBox, "native_state") == "Running" && peerBox["internet"] == true,
		"native first-start peer not running with internet=true")
	for _, entry := range []struct{ boxID, label string }{{uuid, "a"}, {peerUUID, "b"}} {
		_, pingExit := guestRead(ctx, admin, entry.boxID,
			"native-s2-ping-capability-"+entry.label+"-01", "command -v ping")
		check(pingExit == 0, "guest ping missing; cannot count missing executable as ACL denial")
	}
	a4 := guestAddress(ctx, admin, uuid, 4, "a")
	a6 := guestAddress(ctx, admin, uuid, 6, "a")
	b4 := guestAddress(ctx, admin, peerUUID, 4, "b")
	b6 := guestAddress(ctx, admin, peerUUID, 6, "b")
	check(a4 != b4 && a6 != b6, "two native guest NICs inherited the same address")
	ga4 := guestGateway(ctx, admin, uuid, "a", 4)
	gb4 := guestGateway(ctx, admin, peerUUID, "b", 4)
	ga6 := guestGateway(ctx, admin, uuid, "a", 6)
	gb6 := guestGateway(ctx, admin, peerUUID, "b", 6)
	check(nativePing(ctx, admin, uuid, "native-s2-gateway-a4-positive", ga4, 4) == 0 &&
		nativePing(ctx, admin, peerUUID, "native-s2-gateway-b4-positive", gb4, 4) == 0,
		"baseline egress cannot even reach each guest's native bridge gateway")
	check(nativePing(ctx, admin, uuid, "native-s2-gateway-a6-positive", ga6, 6) == 0 &&
		nativePing(ctx, admin, peerUUID, "native-s2-gateway-b6-positive", gb6, 6) == 0,
		"IPv6 baseline cannot reach assigned native gateway; no valid egress control")
	fmt.Println("S2_NATIVE_PACKET_IPV6_GATEWAY_BASELINE=PASS")
	check(nativePing(ctx, admin, uuid, "native-s2-private-a-to-b-v4-deny", b4, 4) == 1 &&
		nativePing(ctx, admin, peerUUID, "native-s2-private-b-to-a-v4-deny", a4, 4) == 1,
		"default ingress ACL did not deny IPv4 between owned Boxes")
	check(nativePing(ctx, admin, uuid, "native-s2-private-a-to-b-v6-deny", b6, 6) == 1 &&
		nativePing(ctx, admin, peerUUID, "native-s2-private-b-to-a-v6-deny", a6, 6) == 1,
		"default ingress ACL did not deny IPv6 between owned Boxes")
	fmt.Println("S2_NATIVE_PACKET_IPV4_IPV6_SAME_BRIDGE_DEFAULT_DENY=PASS")

	// Optional external WAN control, never part of a fake PASS. A known
	// fixed HTTPS endpoint with guest curl proves real public routing only
	// when online control succeeds *before* and *after* the offline test.
	// Some ephemeral hosted runners cannot provide guest WAN reachability.
	if installed {
		publicWANHostWitness("before", uuid, a4)
	}
	externalSupported := false
	externalURL := ""
	_, hasCurl := guestRead(ctx, admin, uuid, "native-s2-wan-curl-available-01",
		"command -v curl")
	if hasCurl == 0 {
		// Public HTTPS endpoints can be individually blocked by upstream
		// policies on hosted runners. Count only a genuine verified IPv4/TLS
		// 2xx, never an HTTP proxy error or gateway-only packet success.
		for i, candidate := range []string{
			"https://example.com",
			"https://www.google.com/generate_204",
			"https://www.cloudflare.com/cdn-cgi/trace",
			"https://github.com",
		} {
			body, status := guestRead(ctx, admin, uuid,
				fmt.Sprintf("native-s2-wan-online-before-%02d", i+1),
				publicWANCommand(installed, candidate))
			if status == 0 && publicHTTP2xx(body) {
				externalURL = candidate
				externalSupported = true
				break
			}
		}
		if !externalSupported {
			fmt.Println("S2_NATIVE_EXTERNAL_IPV4_WAN_BASELINE=UNVERIFIED")
		} else {
			fmt.Println("S2_NATIVE_EXTERNAL_IPV4_WAN_HTTPS_POSITIVE_CONTROL=PASS")
		}
	} else {
		fmt.Println("S2_NATIVE_EXTERNAL_IPV4_WAN_CURL=UNVERIFIED_MISSING_CLIENT")
	}

	if installed {
		publicWANHostWitness("after", uuid, a4)
	}

	// One-use isolated HTTPS WAN emulator: NOT real public Internet. A
	// distinct namespace, veth, routed 198.18.0.2/30 address and trusted
	// test-local TLS certificate live OUTSIDE the guest's Incus bridge.
	// Host bootstraps this route independently and counts genuine guest GETs.
	caB64 := os.Getenv("BW_S2_SIMULATED_WAN_CA_CERT_B64")
	ca, caErr := base64.StdEncoding.DecodeString(caB64)
	check(caErr == nil && len(ca) > 400 && len(ca) < 8192 &&
		strings.Contains(string(ca), "BEGIN CERTIFICATE"),
		"missing/invalid one-use independently generated simulated WAN TLS CA")
	_, caExit := guestRead(ctx, admin, uuid,
		"native-s2-simulated-wan-ca-bundle-write-01",
		"printf '%s' '"+caB64+"' | base64 -d > /tmp/s2-wan-test-ca.pem")
	check(caExit == 0, "failed to stage public-only test CA in owned Guest")
	simulatedWANRequest := "curl -4 --noproxy '*' -f -sS " +
		"--cacert /tmp/s2-wan-test-ca.pem " +
		"--resolve s2-wan.example.test:18443:198.18.0.2 " +
		"--connect-timeout 3 --max-time 8 https://s2-wan.example.test:18443/s2-probe"
	simulatedBefore, simulatedBeforeExit := guestRead(ctx, admin, uuid,
		"native-s2-simulated-wan-online-before-01", simulatedWANRequest+" 2>&1")
	if installed {
		// The benchmark subnet is deliberately forbidden by Scoped ACL.
		check(simulatedBeforeExit != 0 && simulatedBefore != "S2_SIMULATED_WAN_HTTPS_OK",
			"Scoped internet=true reached reserved IPv4 destination")
		fmt.Println("P1B_SCOPED_RESERVED_WAN_TLS_ON_DENIED=PASS")
	} else {
		if simulatedBeforeExit != 0 || simulatedBefore != "S2_SIMULATED_WAN_HTTPS_OK" {
			route, _ := guestRead(ctx, admin, uuid, "native-s2-simulated-wan-routed-guest-diag-01",
				"ip -4 route get 198.18.0.2; ip -4 route show default; ip -4 addr show dev eth0")
			if len(route) > 700 {
				route = route[:700]
			}
			if len(simulatedBefore) > 700 {
				simulatedBefore = simulatedBefore[:700]
			}
			fmt.Fprintf(os.Stderr, "S2_P1_SIMULATED_WAN_GUEST_DIAG: exit=%d curl=%q route=%q\\n",
				simulatedBeforeExit, simulatedBefore, route)
		}
		check(simulatedBeforeExit == 0 && simulatedBefore == "S2_SIMULATED_WAN_HTTPS_OK",
			"isolated routed HTTPS WAN emulator has no independent positive TLS baseline")
		fmt.Println("S2_P1_SIMULATED_WAN_HTTPS_POSITIVE_TLS_BEFORE=PASS")
	}

	// Real IPv4 traffic must change with the per-Box internet flag, while
	// the separate private-peer default ingress denial remains unchanged.
	offline := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "internet": false,
		"idempotency_key": "native-s2-running-offline-packets-01",
	})
	wait(ctx, admin, id(offline))
	check(nativePing(ctx, admin, uuid,
		"native-s2-running-offline-gateway-denied", ga4, 4) != 0,
		"internet=false still sent IPv4 packets to native gateway")
	check(nativePing(ctx, admin, uuid,
		"native-s2-running-offline-ipv6-gateway-denied", ga6, 6) != 0,
		"internet=false still sent IPv6 packets to native gateway")
	simulatedOffline, simulatedOfflineExit := guestRead(ctx, admin, uuid,
		"native-s2-simulated-wan-disabled-01", simulatedWANRequest)
	check(simulatedOfflineExit != 0 && simulatedOffline != "S2_SIMULATED_WAN_HTTPS_OK",
		"isolated HTTPS destination reachable with the Box's internet=false")
	fmt.Println("S2_P1_SIMULATED_WAN_HTTPS_OFFLINE_DENIED=PASS")
	if externalSupported {
		publicOffline, publicOfflineExit := guestRead(ctx, admin, uuid,
			"native-s2-wan-offline-01",
			publicWANCommand(installed, externalURL))
		check(publicOfflineExit != 0 && strings.TrimSpace(publicOffline) == "000", "public HTTPS received response despite internet=false")
	}
	online := call(ctx, admin, "box_update", map[string]any{
		"box_id": uuid, "internet": true,
		"idempotency_key": "native-s2-running-online-packets-01",
	})
	wait(ctx, admin, id(online))
	check(nativePing(ctx, admin, uuid,
		"native-s2-running-online-gateway-restored", ga4, 4) == 0 &&
		nativePing(ctx, admin, uuid,
			"native-s2-running-online-ipv6-gateway-restored", ga6, 6) == 0,
		"internet=true did not restore real native IPv4 AND IPv6 gateway egress")
	fmt.Println("S2_NATIVE_PACKET_INTERNET_TOGGLE_IPV4_IPV6_GATEWAY_EGRESS=PASS")
	check(nativePing(ctx, admin, uuid,
		"native-s2-peer-still-denied-after-internet-on-v4", b4, 4) == 1 &&
		nativePing(ctx, admin, uuid,
			"native-s2-peer-still-denied-after-internet-on-v6", b6, 6) == 1,
		"re-enabling internet bypassed default private peer IPv4/IPv6 ingress")
	fmt.Println("S2_NATIVE_PACKET_INTERNET_ON_DOES_NOT_UNBLOCK_PEERS=PASS")
	simulatedAfter, simulatedAfterExit := guestRead(ctx, admin, uuid,
		"native-s2-simulated-wan-online-after-01", simulatedWANRequest)
	if installed {
		check(simulatedAfterExit != 0 && simulatedAfter != "S2_SIMULATED_WAN_HTTPS_OK",
			"Scoped internet re-enable reached reserved IPv4 destination")
		fmt.Println("P1B_SCOPED_RESERVED_WAN_TLS_OFF_ON_DENIED=PASS")
		if !externalSupported {
			fmt.Println("P1B_SCOPED_PUBLIC_IPV4_TLS=UNVERIFIED")
		}
	} else {
		check(simulatedAfterExit == 0 && simulatedAfter == "S2_SIMULATED_WAN_HTTPS_OK",
			"isolated routed HTTPS WAN failed to recover after re-enabling Internet")
		fmt.Println("S2_P1_SIMULATED_WAN_HTTPS_ON_OFF_ON_GUEST=PASS")
	}
	if externalSupported {
		publicOnline, publicExit := guestRead(ctx, admin, uuid,
			"native-s2-wan-online-after-01",
			publicWANCommand(installed, externalURL))
		check(publicExit == 0 && publicHTTP2xx(publicOnline),
			"public WAN did not recover after internet=true")
		fmt.Println("S2_NATIVE_PUBLIC_WAN_HTTPS_TOGGLE=PASS")
	}
	// Incus 7.6 supports guest-originated Ready via /dev/incus, which is
	// separate from native Running and does not need a VM-only incus-agent.
	// This is a real command inside the *owned guest* through durable MCP Exec.
	// Never spoof volatile.last_state.ready from the host or infer Ready from
	// a successful unrelated host-side GET.
	markReady := "test -S /dev/incus/sock && curl -f -sS --noproxy '*' " +
		"--unix-socket /dev/incus/sock -X PATCH -H 'Content-Type: application/json' " +
		"-d '{\"state\":\"Ready\"}' http://incus/1.0"
	_, readyExit := guestRead(ctx, admin, peerUUID,
		"native-s2-guest-ready-explicit-guest-socket-01", markReady)
	check(readyExit == 0, "actual guest Incus /dev/incus Ready PATCH failed")
	peerBox = child(call(ctx, admin, "box_get", map[string]any{"box_id": peerUUID}), "box")
	check(peerBox["guest_ready"] == true && field(peerBox, "native_state") == "Running",
		"real guest-declared Incus Ready did not produce public positive guest_ready=true")
	fmt.Println("S2_P1_NATIVE_GUEST_ORIGIN_READY_TRUE_ACTUAL_SOCKET_AND_MCP=PASS")

	peerStop := call(ctx, admin, "box_stop", map[string]any{
		"box_id": peerUUID, "idempotency_key": "native-s2-peer-clean-stop-01"})
	wait(ctx, admin, id(peerStop))
	peerBox = child(call(ctx, admin, "box_get", map[string]any{"box_id": peerUUID}), "box")
	check(peerBox["guest_ready"] == false && field(peerBox, "native_state") == "Stopped",
		"stopped guest retained stale positive Ready")
	peerRestart := call(ctx, admin, "box_start", map[string]any{
		"box_id": peerUUID, "idempotency_key": "native-s2-peer-guest-ready-reset-start-01"})
	wait(ctx, admin, id(peerRestart))
	peerBox = child(call(ctx, admin, "box_get", map[string]any{"box_id": peerUUID}), "box")
	check(peerBox["guest_ready"] == nil && field(peerBox, "native_state") == "Running",
		"restarted native Running Box inherited stale guest Ready without a fresh guest mark")
	peerStopAgain := call(ctx, admin, "box_stop", map[string]any{
		"box_id": peerUUID, "idempotency_key": "native-s2-peer-guest-ready-reset-stop-01"})
	wait(ctx, admin, id(peerStopAgain))
	fmt.Println("S2_P1_NATIVE_GUEST_READY_RESTART_CLEARS_STALE_TRUE=PASS")
	peerDelete := call(ctx, admin, "box_delete", map[string]any{
		"box_id": peerUUID, "idempotency_key": "native-s2-peer-clean-delete-01"})
	wait(ctx, admin, id(peerDelete))
	fmt.Println("S2_NATIVE_PACKET_PEER_EXACT_CLEANUP=PASS")

	// TC-006: Two distinct authenticated admin identities intentionally share
	// a self-declared work label. That label is *not* an identity credential.
	// Separate guest effects and indexed actor filters must retain exact
	// original operation IDs while both authorized Actors can inspect same-Layer history.
	const sharedWork = "lab/shared-actor-label-not-authentication"
	actorOne := call(ctx, admin, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "printf actor-one"},
		"idempotency_key": "native-s2-actor-one-shared-work-exec-01",
		"work_ref":        sharedWork, "agent_ref": "claimed-agent-alpha",
	})
	actorOneID := id(actorOne)
	actorOneFinal := wait(ctx, admin, actorOneID)
	check(field(actorOneFinal, "work_ref") == sharedWork &&
		field(actorOneFinal, "agent_ref") == "claimed-agent-alpha",
		"first independent actor lost immutable correlation labels")
	actorTwo := call(ctx, admin2, "box_exec", map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "printf actor-two"},
		"idempotency_key": "native-s2-actor-two-shared-work-exec-01",
		"work_ref":        sharedWork, "agent_ref": "claimed-agent-beta",
	})
	actorTwoID := id(actorTwo)
	actorTwoFinal := wait(ctx, admin2, actorTwoID)
	check(actorOneID != actorTwoID &&
		field(actorTwoFinal, "work_ref") == sharedWork &&
		field(actorTwoFinal, "agent_ref") == "claimed-agent-beta",
		"second authenticated actor borrowed first immutable native Operation")
	for _, scoped := range []struct {
		actorID, operation string
	}{{admin1ID, actorOneID}, {admin2ID, actorTwoID}} {
		page := child(call(ctx, admin, "operation_list", map[string]any{
			"work_ref": sharedWork, "actor_id": scoped.actorID, "limit": 10}), "page")
		rows, ok := page["operations"].([]any)
		check(ok && len(rows) == 1, "attributed same-work actor scope leaked/missed original")
		row, ok := rows[0].(map[string]any)
		check(ok && field(row, "operation_id") == scoped.operation,
			"client work labels forged authenticated actor ownership")
	}
	peerPage := child(call(ctx, peerSession, "operation_list", map[string]any{
		"work_ref": sharedWork, "limit": 10}), "page")
	peerRows, ok := peerPage["operations"].([]any)
	check(ok && len(peerRows) == 2,
		"authorized peer cannot inspect both same-Layer original Operations")
	borrowedResult, borrowedErr := peerSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_get", Arguments: map[string]any{"operation_id": actorOneID},
	})
	check(borrowedErr == nil && borrowedResult != nil && !borrowedResult.IsError,
		"authorized peer could not inspect same-Layer original by ID")
	spoofResult, spoofErr := peerSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_list", Arguments: map[string]any{
			"work_ref": sharedWork, "actor_id": admin2ID, "limit": 10},
	})
	check(spoofErr == nil && spoofResult != nil && !spoofResult.IsError,
		"authorized peer cannot filter other Actor history by verified actor_id")
	fmt.Println("S2_NATIVE_TWO_AUTHENTICATED_ACTORS_SAME_WORK_SCOPED=PASS")

	// Cross-actor idempotency cannot be borrowed by intentionally choosing
	// the SAME untrusted key. Each authenticated principal owns its own
	// original durable effect, native ID and typed output. Only the same
	// principal replay returns that exact original receipt without new Exec.
	sharedKey := "native-s2-same-key-two-independent-admin-actors-01"
	crossActorArgs := map[string]any{
		"box_id": uuid, "argv": []string{"/bin/sh", "-c", "printf cross-actor-original"},
		"idempotency_key": sharedKey, "work_ref": sharedWork,
		"agent_ref": "cross-actor-independent",
	}
	crossOne := call(ctx, admin, "box_exec", crossActorArgs)
	crossOneID := id(crossOne)
	wait(ctx, admin, crossOneID)
	crossTwo := call(ctx, admin2, "box_exec", crossActorArgs)
	crossTwoID := id(crossTwo)
	wait(ctx, admin2, crossTwoID)
	check(crossOneID != crossTwoID, "second authenticated actor borrowed first actor's idempotency key")
	for _, proof := range []struct {
		session  *mcp.ClientSession
		original string
	}{{admin, crossOneID}, {admin2, crossTwoID}} {
		replay := call(ctx, proof.session, "box_exec", crossActorArgs)
		check(id(replay) == proof.original && replay["duplicate"] == true,
			"same principal key did not reuse exact original receipt")
		output := call(ctx, proof.session, "operation_output_get", map[string]any{
			"operation_id": proof.original, "stream": "stdout", "limit": 4096,
		})
		decodedOutput, err := base64.StdEncoding.DecodeString(field(output, "content_base64"))
		check(err == nil && string(decodedOutput) == "cross-actor-original",
			"one authenticated actor lost immutable guest stdout after replay")
	}
	fmt.Println("S2_NATIVE_SAME_KEY_DISTINCT_ACTOR_CANNOT_BORROW_ORIGINAL=PASS")

	admin = verifyExecOutputs(ctx, admin, url, token, uuid)
	verifyObservability(ctx, admin, uuid, true)
	defer admin.Close()

	stop := call(ctx, admin, "box_stop", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-stop-0000000001"})
	wait(ctx, admin, id(stop))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "native_state") == "Stopped", "native Box failed to stop")
	verifyObservability(ctx, admin, uuid, false)
	fmt.Println("S2_NATIVE_STOP=PASS")

	// A prior completed stop must not permanently lock the same UUID.
	// Its duplicate key is immutable, but subsequent legitimate Start/Stop
	// with distinct keys must really reach native Incus again.
	stopReplay := call(ctx, admin, "box_stop", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-stop-0000000001"})
	check(id(stopReplay) == id(stop) && stopReplay["duplicate"] == true,
		"original Stop key was wrongly re-executed")
	secondStart := call(ctx, admin, "box_start", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-start-second-cycle-001"})
	wait(ctx, admin, id(secondStart))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "native_state") == "Running", "second cycle failed to start original Box")
	secondStop := call(ctx, admin, "box_stop", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-stop-second-cycle-001"})
	wait(ctx, admin, id(secondStop))
	box = child(call(ctx, admin, "box_get", map[string]any{"box_id": uuid}), "box")
	check(field(box, "native_state") == "Stopped", "second cycle failed to stop original Box")
	check(id(secondStop) != id(stop) && id(secondStart) != id(stop),
		"new keys returned stale completed Operation instead of native lifecycle")
	fmt.Println("S2_NATIVE_STOP_START_STOP_DISTINCT_KEYS=PASS")

	// Cursor comes from actual SQLite history on a real restricted native
	// service, not a fake in-process store. Its scope must be bound to
	// authenticated actor/layer/filter and cannot be transplanted.
	first := child(call(ctx, admin, "operation_list", map[string]any{
		"limit": 2}), "page")
	firstRows, ok := first["operations"].([]any)
	check(ok && len(firstRows) == 2, "first operation history page was not bounded")
	cursor := field(first, "next_cursor")
	check(cursor != "", "cursor missing despite known additional operations")
	second := child(call(ctx, admin, "operation_list", map[string]any{
		"limit": 2, "cursor": cursor}), "page")
	secondRows, ok := second["operations"].([]any)
	check(ok && len(secondRows) != 0 && len(secondRows) <= 2,
		"cursor continuation returned an empty/unbounded page")
	seen := map[string]bool{}
	for _, raw := range firstRows {
		if row, ok := raw.(map[string]any); ok {
			seen[field(row, "operation_id")] = true
		}
	}
	for _, raw := range secondRows {
		row, ok := raw.(map[string]any)
		check(ok && field(row, "operation_id") != "" &&
			!seen[field(row, "operation_id")],
			"cursor returned repeated original Operation")
	}
	mismatched, mismatchErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_list", Arguments: map[string]any{
			"limit": 2, "cursor": cursor, "work_ref": "lab/native-meta"}})
	check(mismatchErr != nil || mismatched != nil && mismatched.IsError,
		"cursor from another filter was accepted")
	borrowed, borrowedErr := peerSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_list", Arguments: map[string]any{
			"limit": 2, "cursor": cursor}})
	check(borrowedErr != nil || borrowed != nil && borrowed.IsError,
		"peer reused administrator's HMAC cursor")
	forged, forgedErr := admin.CallTool(ctx, &mcp.CallToolParams{
		Name: "operation_list", Arguments: map[string]any{
			"limit": 2, "cursor": cursor + "x"}})
	check(forgedErr != nil || forged != nil && forged.IsError,
		"tampered operation-list cursor accepted")
	fmt.Println("S2_NATIVE_PRIVATE_INDEXED_CURSOR_TAMPER_AND_PAGINATION=PASS")

	del := call(ctx, admin, "box_delete", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-delete-00000001"})
	wait(ctx, admin, id(del))
	replayedDelete := call(ctx, admin, "box_delete", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-delete-00000001"})
	check(id(replayedDelete) == id(del) && replayedDelete["duplicate"] == true,
		"original delete did not replay after native instance disappeared")
	fmt.Println("S2_NATIVE_DELETE_VERIFIED_AND_REPLAY=PASS")

	empty := call(ctx, admin, "box_list", map[string]any{})
	remaining, ok := empty["boxes"].([]any)
	check(ok && len(remaining) == 0, "tombstoned Box still appeared in owned inventory")
	fmt.Println("S2_NATIVE_DELETED_BOX_NOT_LISTED=PASS")

	// A native name may be reused only by a NEW independently verified
	// incarnation. The tombstoned UUID and original Delete key must never
	// acquire authority over the new guest.
	reused := call(ctx, admin, "box_create", map[string]any{
		"name": name, "cpu": 1, "memory_mib": 512, "disk_gib": 2, "start": false,
		"internet":        false,
		"idempotency_key": "native-s2-reused-name-fresh-uuid-01"})
	reuseOutcome := wait(ctx, admin, id(reused))
	newUUID := field(reuseOutcome, "box_uuid")
	check(newUUID != "" && newUUID != uuid,
		"same-name new Box adopted the old native UUID or failed to create")
	stale, staleErr := admin.CallTool(ctx, &mcp.CallToolParams{Name: "box_get",
		Arguments: map[string]any{"box_id": uuid}})
	check(staleErr != nil || stale != nil && stale.IsError,
		"old tombstoned UUID accessed a new same-name Box")
	priorDelete := call(ctx, admin, "box_delete", map[string]any{"box_id": uuid,
		"idempotency_key": "native-s2-delete-00000001"})
	check(id(priorDelete) == id(del) && priorDelete["duplicate"] == true,
		"original Delete key lost immutability after name reuse")
	newBox := child(call(ctx, admin, "box_get", map[string]any{"box_id": newUUID}), "box")
	check(field(newBox, "box_id") == newUUID &&
		field(newBox, "native_state") == "Stopped" && newBox["internet"] == false,
		"old Delete incorrectly removed or modified new incarnation")
	lastDelete := call(ctx, admin, "box_delete", map[string]any{"box_id": newUUID,
		"idempotency_key": "native-s2-delete-new-incarnation-01"})
	wait(ctx, admin, id(lastDelete))
	fmt.Println("S2_NATIVE_NAME_REUSE_OLD_UUID_AND_DELETE_KEY_DENIED=PASS")

	// The original SDK request had a legitimate progress token. S2 does not
	// advertise or send synthetic progress for detached native operations.
	// A finite post-completion grace period also catches delayed notifications.
	time.Sleep(200 * time.Millisecond)
	check(nativeProgressNotifications.Load() == 0,
		"native async operation emitted unexpected MCP progress notification")
	fmt.Println("S2_NATIVE_ASYNC_PROGRESS_OPTIONAL_NO_FAKE_EVENTS=PASS")
	if installed {
		fmt.Println("P1B_SCOPED_S2_NATIVE_PROBE=PASS")
	} else {
		fmt.Println("S2_NATIVE_END_TO_END=PASS")
	}
}

// P2 installed MCP product witness, separate from the native R0.2 research.
func verifyEnvironmentWorkflows() {
	url, token := os.Getenv("BW_S2_MCP_URL"), os.Getenv("BW_S2_ADMIN_TOKEN")
	check(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" &&
		url == "http://127.0.0.1:18650/mcp" && token != "", "P2 installed fixture only")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	s := connect(ctx, url, token)
	defer s.Close()
	check(field(call(ctx, s, "host_status", map[string]any{}), "peer_mode") == "SCOPED_V2", "P2 requires installed Scoped service")
	mutate := func(name, key string, args map[string]any) map[string]any {
		args["idempotency_key"] = "pr204-p2-" + key
		first := call(ctx, s, name, args)
		final := wait(ctx, s, id(first))
		check(len(field(final, "native_operation_id")) == 36, "P2 original native receipt missing "+name)
		replay := call(ctx, s, name, args)
		check(id(replay) == id(first) && replay["duplicate"] == true, "P2 original key did not replay "+name)
		fmt.Println("PR204_P2_MCP_ORIGINAL", name, id(first), field(final, "native_operation_id"), field(final, "box_uuid"))
		return final
	}
	deny := func(name string, args map[string]any) {
		res, e := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		check(e != nil || res != nil && res.IsError, "P2 invalid or unowned resource accepted "+name)
	}
	detail := func(imageID string) map[string]any {
		out := call(ctx, s, "image_list", map[string]any{"mode": "detail", "image_id": imageID})
		images, ok := out["images"].([]any)
		check(ok && len(images) == 1, "P2 owned image detail absent")
		img, ok := images[0].(map[string]any)
		check(ok && field(img, "image_id") == imageID && img["available"] == true && len(field(img, "fingerprint")) == 64, "P2 exact image proof unavailable")
		return img
	}
	nic := func(uuid string) map[string]any {
		full := child(call(ctx, s, "box_get", map[string]any{"box_id": uuid, "detail": true}), "instance_full")
		check(field(child(full, "config"), "volatile.uuid") == uuid, "P2 exact native UUID readback missing")
		out := child(child(full, "expanded_devices"), "eth0")
		for _, k := range []string{"hwaddr", "ipv4.address", "ipv6.address", "security.acls"} {
			check(field(out, k) != "", "P2 native NIC evidence missing "+k)
		}
		return out
	}
	independent := func(a, b map[string]any) {
		for _, k := range []string{"hwaddr", "ipv4.address", "ipv6.address", "security.acls"} {
			check(field(a, k) != field(b, k), "P2 target inherited source NIC "+k)
		}
	}
	createArgs := func(name string) map[string]any {
		return map[string]any{"name": name, "cpu": 1, "memory_mib": 512, "disk_gib": 10, "start": true, "internet": false, "boot.autostart": false}
	}
	catalog := call(ctx, s, "image_list", map[string]any{"mode": "catalog", "limit": 50})
	entries, _ := catalog["catalog"].([]any)
	base := ""
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		if field(entry, "alias") == "boxweave-ubuntu-24.04" {
			base = field(entry, "fingerprint")
		}
	}
	check(len(base) == 64, "P2 fixture base image alias missing")
	deny("image_list", map[string]any{"mode": "detail", "image_id": "00000000000000000000000000000204"})
	deny("image_apply", map[string]any{"action": "delete", "image_id": "00000000000000000000000000000204", "idempotency_key": "pr204-p2-foreign-image-delete"})
	deny("box_clone", map[string]any{"source_box_id": "00000000-0000-4000-8000-000000000204", "name": "pr204-absent-clone", "idempotency_key": "pr204-p2-foreign-clone"})

	source := field(mutate("box_create", "source-create", createArgs("pr204-mcp-source")), "box_uuid")
	check(source != "", "P2 source missing UUID")
	marker := "pr204-owned-root-marker"
	body, exit := guestRead(ctx, s, source, "pr204-p2-source-marker-write", "printf '%s' "+marker+" > /root/pr204-marker; cat /root/pr204-marker")
	check(exit == 0 && body == marker, "P2 source root fixture write failed")
	mutate("box_stop", "source-stop", map[string]any{"box_id": source})
	sourceNIC := nic(source)
	pub := mutate("image_apply", "publish-source", map[string]any{"action": "publish", "source_box_id": source})
	imageID := id(pub)
	image := detail(imageID)
	check(field(image, "source_box_id") == source && field(image, "fingerprint") != base, "P2 wrong publication lineage")
	aliasArgs := map[string]any{"action": "alias", "image_id": imageID, "alias": "pr204-owned", "idempotency_key": "pr204-p2-alias-source"}
	alias := call(ctx, s, "image_apply", aliasArgs)
	check(field(alias, "state") == "SUCCEEDED" && field(alias, "native_operation_id") == "", "P2 alias must be local metadata")
	aliasReplay := call(ctx, s, "image_apply", aliasArgs)
	check(id(aliasReplay) == id(alias) && aliasReplay["duplicate"] == true, "P2 alias replay")
	aliased := call(ctx, s, "image_list", map[string]any{"mode": "detail", "alias": "pr204-owned"})
	aliasImages, _ := aliased["images"].([]any)
	check(len(aliasImages) == 1 && field(aliasImages[0].(map[string]any), "image_id") == imageID, "P2 alias lookup")
	fmt.Println("PR204_P2_MCP_ALIAS=PASS")
	args := createArgs("pr204-mcp-image")
	args["image_id"] = imageID
	target := field(mutate("box_create", "owned-image-create", args), "box_uuid")
	check(target != "" && target != source, "P2 image create reused source UUID")
	targetNIC := nic(target)
	independent(sourceNIC, targetNIC)
	body, exit = guestRead(ctx, s, target, "pr204-p2-image-root-read", "cat /root/pr204-marker")
	check(exit == 0 && body == marker, "P2 published root data not preserved")
	fmt.Println("PR204_P2_MCP_PUBLISH_CREATE=PASS")

	cloneArgs := createArgs("pr204-mcp-clone")
	cloneArgs["source_box_id"] = source
	cloneReceipt := mutate("box_clone", "clone-source", cloneArgs)
	clone := field(cloneReceipt, "box_uuid")
	check(clone != "" && clone != source && clone != target, "P2 clone UUID not fresh")
	cloneImage := id(cloneReceipt)
	check(field(detail(cloneImage), "source_box_id") == source, "P2 clone publication not independently registered")
	cloneNIC := nic(clone)
	independent(sourceNIC, cloneNIC)
	independent(targetNIC, cloneNIC)
	body, exit = guestRead(ctx, s, clone, "pr204-p2-clone-root-read", "cat /root/pr204-marker")
	check(exit == 0 && body == marker, "P2 cloned root data not preserved")
	fmt.Println("PR204_P2_MCP_CLONE=PASS")

	mutate("box_stop", "target-stop", map[string]any{"box_id": target})
	preRebuild := child(call(ctx, s, "box_get", map[string]any{"box_id": target, "detail": true}), "instance_full")
	// Capture key names only on a failed verification. Do not leak config
	// values, and never turn a failed or UNKNOWN original into a PASS.
	rebuildCompleted := false
	defer func() {
		if rebuildCompleted {
			return
		}
		failure := recover()
		if failure == nil {
			return
		}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "box_get", Arguments: map[string]any{"box_id": target, "detail": true}})
		if err == nil && res != nil && !res.IsError {
			after := child(decoded(res), "instance_full")
			for _, section := range []string{"config", "expanded_config"} {
				beforeMap, afterMap := child(preRebuild, section), child(after, section)
				for k, before := range beforeMap {
					if fmt.Sprint(before) != fmt.Sprint(afterMap[k]) {
						fmt.Println("PR204_P2_REBUILD_CHANGED_KEY", section, k)
					}
				}
				for k := range afterMap {
					if _, exists := beforeMap[k]; !exists {
						fmt.Println("PR204_P2_REBUILD_ADDED_KEY", section, k)
					}
				}
			}
			for _, section := range []string{"devices", "expanded_devices", "profiles", "architecture", "ephemeral", "stateful", "description", "type", "project", "name", "status"} {
				a, _ := json.Marshal(preRebuild[section])
				b, _ := json.Marshal(after[section])
				if !bytes.Equal(a, b) {
					fmt.Println("PR204_P2_REBUILD_CHANGED_SECTION", section)
				}
			}
		}
		panic(failure)
	}()
	rebuilt := mutate("box_rebuild", "rebuild-target", map[string]any{"box_id": target, "image": "local:boxweave-ubuntu-24.04"})
	rebuildCompleted = true
	check(field(rebuilt, "box_uuid") == target && field(rebuilt, "incarnation") == target, "P2 rebuild lost identity")
	afterNIC := nic(target)
	for _, k := range []string{"hwaddr", "ipv4.address", "ipv6.address", "security.acls"} {
		check(field(afterNIC, k) == field(targetNIC, k), "P2 rebuild changed NIC "+k)
	}
	full := child(call(ctx, s, "box_get", map[string]any{"box_id": target, "detail": true}), "instance_full")
	check(field(child(full, "config"), "volatile.base_image") == base, "P2 rebuilt fingerprint not pinned")
	mutate("box_start", "rebuilt-start", map[string]any{"box_id": target})
	body, exit = guestRead(ctx, s, target, "pr204-p2-rebuilt-root-read", "test ! -e /root/pr204-marker && printf absent")
	check(exit == 0 && body == "absent", "P2 rebuild did not replace root filesystem")
	fmt.Println("PR204_P2_MCP_REBUILD=PASS")

	mutate("box_delete", "source-delete", map[string]any{"box_id": source})
	replayed := call(ctx, s, "image_apply", map[string]any{"action": "publish", "source_box_id": source, "idempotency_key": "pr204-p2-publish-source"})
	check(id(replayed) == imageID && replayed["duplicate"] == true, "P2 publication replay lost after source deletion")
	detail(imageID)
	for _, fixture := range []struct{ uuid, label string }{{target, "target"}, {clone, "clone"}} {
		mutate("box_stop", fixture.label+"-cleanup-stop", map[string]any{"box_id": fixture.uuid})
		mutate("box_delete", fixture.label+"-cleanup-delete", map[string]any{"box_id": fixture.uuid})
	}
	for _, fixture := range []struct{ id, label string }{{imageID, "published"}, {cloneImage, "clone"}} {
		mutate("image_apply", fixture.label+"-image-delete", map[string]any{"action": "delete", "image_id": fixture.id})
		deny("image_list", map[string]any{"mode": "detail", "image_id": fixture.id})
	}
	boxes := call(ctx, s, "box_list", map[string]any{})["boxes"]
	remaining, ok := boxes.([]any)
	check(ok && len(remaining) == 0, "P2 residual owned Box")
	owned := call(ctx, s, "image_list", map[string]any{"mode": "owned"})
	images, _ := owned["images"].([]any)
	check(len(images) == 0, "P2 residual owned image")
	fmt.Println("PR204_P2_MCP_END_TO_END=PASS")
}

// P3 product witness through the actual installed official MCP SDK.
func verifyVolumeWorkflows() {
	url, token := os.Getenv("BW_S2_MCP_URL"), os.Getenv("BW_S2_ADMIN_TOKEN")
	check(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" &&
		url == "http://127.0.0.1:18650/mcp" && token != "", "P3 installed fixture only")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	s := connect(ctx, url, token)
	defer s.Close()
	mutate := func(tool, key string, args map[string]any, sync bool) map[string]any {
		args["idempotency_key"] = "pr204-p3-" + key
		first := call(ctx, s, tool, args)
		final := wait(ctx, s, id(first))
		if sync {
			check(field(final, "native_operation_id") == "", "fabricated synchronous native receipt")
		} else {
			check(len(field(final, "native_operation_id")) == 36, "missing original async receipt")
		}
		replay := call(ctx, s, tool, args)
		check(id(replay) == id(first) && replay["duplicate"] == true, "P3 replay mismatch")
		fmt.Println("PR204_P3_MCP_ORIGINAL", tool, key, id(first), field(final, "native_operation_id"))
		return final
	}
	deny := func(tool string, args map[string]any) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		check(err != nil || res != nil && res.IsError, "P3 invalid dependency or ownership accepted")
	}
	detail := func(volumeID, mode string) map[string]any {
		res := call(ctx, s, "volume_list", map[string]any{"mode": mode, "volume_id": volumeID})
		volumes, ok := res["volumes"].([]any)
		check(ok && len(volumes) == 1, "P3 volume detail missing")
		v, ok := volumes[0].(map[string]any)
		check(ok && field(v, "volume_id") == volumeID && v["available"] == true, "P3 volume identity unavailable")
		return v
	}
	createBox := func(name string) string {
		return field(mutate("box_create", name+"-create", map[string]any{"name": name, "cpu": 1, "memory_mib": 512, "disk_gib": 10, "start": false, "internet": false, "boot.autostart": false}, false), "box_uuid")
	}
	power := func(action, uuid, key string) {
		mutate("box_"+action, key, map[string]any{"box_id": uuid}, false)
	}
	const path = "/mnt/pr204-volume"
	const marker = "p3-independent-root-external-data"
	attach := func(volume, box, key string) {
		mutate("volume_apply", key, map[string]any{"action": "attach", "volume_id": volume, "box_id": box, "path": path}, false)
		v := detail(volume, "attachments")
		check(field(child(v, "attachment"), "box_id") == box && field(child(v, "attachment"), "path") == path, "P3 attachment readback mismatch")
	}
	detach := func(volume, box, key string) {
		mutate("volume_apply", key, map[string]any{"action": "detach", "volume_id": volume, "box_id": box}, false)
		check(detail(volume, "attachments")["attachment"] == nil, "P3 detach readback mismatch")
	}
	read := func(box, key string) {
		body, exit := guestRead(ctx, s, box, "pr204-p3-"+key, "cat "+path+"/marker")
		check(exit == 0 && body == marker, "P3 persistent file content mismatch")
	}
	deny("volume_list", map[string]any{"mode": "detail", "volume_id": "00000000000000000000000000000304"})
	deny("volume_apply", map[string]any{"action": "delete", "volume_id": "00000000000000000000000000000304", "idempotency_key": "pr204-p3-absent-volume-delete"})
	v := id(mutate("volume_apply", "create-data", map[string]any{"action": "create", "name": "p3-data", "size_gib": 1}, true))
	check(field(detail(v, "detail"), "configured_size") != "", "P3 configured size missing")
	deny("volume_apply", map[string]any{"action": "create", "name": "p3-data", "size_gib": 1, "idempotency_key": "pr204-p3-duplicate-volume-name"})
	box := createBox("pr204-p3-data-a")
	deny("volume_apply", map[string]any{"action": "attach", "volume_id": "00000000000000000000000000000304", "box_id": box, "path": path, "idempotency_key": "pr208-c6-missing-volume-attach"})
	check(field(child(call(ctx, s, "box_get", map[string]any{"box_id": box}), "box"), "native_state") == "Stopped", "C6 failed attach did not leave the created Box stopped")
	attach(v, box, "a-attach-data")
	deny("volume_apply", map[string]any{"action": "delete", "volume_id": v, "idempotency_key": "pr204-p3-attached-volume-delete"})
	power("start", box, "a-start-with-data")
	mutate("box_wait_ready", "a-ready-with-data", map[string]any{"box_id": box}, false)
	body, exit := guestRead(ctx, s, box, "pr204-p3-write-volume-marker", "printf '%s' "+marker+" > "+path+"/marker; cat "+path+"/marker")
	check(exit == 0 && body == marker, "P3 persistent data write failed")
	power("stop", box, "a-stop-before-detach")
	detach(v, box, "a-detach-data")
	fmt.Println("PR204_P3_MCP_CREATE_ATTACH_DETACH=PASS")
	mutate("volume_apply", "grow-data", map[string]any{"action": "resize", "volume_id": v, "size_gib": 2}, true)
	usage := detail(v, "usage")
	check(field(usage, "usage_status") != "" && field(usage, "configured_size") != "", "P3 native usage status missing")
	fmt.Println("PR204_P3_MCP_RESIZE=PASS", field(usage, "usage_status"))
	copyID := id(mutate("volume_apply", "copy-data", map[string]any{"action": "copy", "volume_id": v, "name": "p3-copy"}, false))
	check(copyID != v, "P3 copy reused identity")
	check(field(detail(copyID, "detail"), "configured_size") == field(usage, "configured_size"), "P3 copy size mismatch")
	attach(copyID, box, "a-attach-copy")
	power("start", box, "a-start-copy")
	read(box, "read-copy")
	power("stop", box, "a-stop-copy")
	detach(copyID, box, "a-detach-copy")
	fmt.Println("PR204_P3_MCP_COPY=PASS")
	snapshot := id(mutate("volume_apply", "c6-snapshot-create", map[string]any{"action": "snapshot_create", "volume_id": v}, false))
	list := call(ctx, s, "volume_list", map[string]any{"mode": "snapshots", "volume_id": v})["snapshots"].([]any)
	check(len(list) == 1 && field(list[0].(map[string]any), "snapshot_id") == snapshot && list[0].(map[string]any)["available"] == true, "C6 managed snapshot missing")
	deny("volume_apply", map[string]any{"action": "snapshot_restore", "volume_id": copyID, "snapshot_id": snapshot, "idempotency_key": "pr208-c6-wrong-volume-snapshot"})
	attach(v, box, "c6-attach-to-change")
	power("start", box, "c6-start-to-change")
	body, exit = guestRead(ctx, s, box, "pr208-c6-change-marker", "printf changed > "+path+"/marker; cat "+path+"/marker")
	check(exit == 0 && body == "changed", "C6 volume test never changed original bytes")
	power("stop", box, "c6-stop-to-restore")
	detach(v, box, "c6-detach-to-restore")
	mutate("volume_apply", "c6-restore", map[string]any{"action": "snapshot_restore", "volume_id": v, "snapshot_id": snapshot}, true)
	mutate("volume_apply", "c6-snapshot-delete", map[string]any{"action": "snapshot_delete", "volume_id": v, "snapshot_id": snapshot}, false)
	mutate("volume_apply", "c6-attach-readonly", map[string]any{"action": "attach", "volume_id": v, "box_id": box, "path": path, "readonly": true}, false)
	check(child(detail(v, "attachments"), "attachment")["readonly"] == true, "C6 read-only ledger/native readback missing")
	power("start", box, "c6-start-readonly")
	read(box, "c6-after-restore")
	body, exit = guestRead(ctx, s, box, "pr208-c6-readonly-mount", "findmnt -n -o OPTIONS --mountpoint "+path+" | grep -Eq '(^|,)ro(,|$)' && ! touch "+path+"/c6-write-test && test ! -e "+path+"/c6-write-test")
	_ = body
	check(exit == 0, "C6 read-only mount or write refusal not observed")
	pid1 := func(key string) string {
		body, exit := guestRead(ctx, s, box, key, "awk '{print $22}' /proc/1/stat")
		check(exit == 0 && strings.TrimSpace(body) != "", "C6 PID 1 start timestamp missing")
		return strings.TrimSpace(body)
	}
	before := pid1("pr208-c6-before-restart")
	mutate("box_start", "c6-restart", map[string]any{"box_id": box, "mode": "restart"}, false)
	mutate("box_wait_ready", "c6-ready-after-restart", map[string]any{"box_id": box}, false)
	check(pid1("pr208-c6-after-restart") != before, "C6 restart did not replace PID 1")
	read(box, "c6-after-restart")
	power("stop", box, "c6-stop-readonly")
	detach(v, box, "c6-detach-readonly")
	fmt.Println("PR208_C6_MCP_LIFECYCLE_VOLUME=PASS")
	attach(v, box, "a-attach-original")
	// Delete while attached: independent storage must survive.
	mutate("box_delete", "a-delete-with-volume", map[string]any{"box_id": box}, false)
	check(detail(v, "attachments")["attachment"] == nil, "P3 deleted Box retained active attachment")
	second := createBox("pr204-p3-data-b")
	attach(v, second, "b-attach-original")
	power("start", second, "b-start-original")
	read(second, "read-original-after-box-delete")
	power("stop", second, "b-stop-original")
	detach(v, second, "b-detach-original")
	mutate("box_delete", "b-delete", map[string]any{"box_id": second}, false)
	for _, item := range []struct{ id, label string }{{v, "source"}, {copyID, "copy"}} {
		mutate("volume_apply", "delete-"+item.label, map[string]any{"action": "delete", "volume_id": item.id}, true)
		deny("volume_list", map[string]any{"mode": "detail", "volume_id": item.id})
	}
	remaining, ok := call(ctx, s, "volume_list", map[string]any{"mode": "list"})["volumes"].([]any)
	check(ok && len(remaining) == 0, "P3 residual owned volume")
	fmt.Println("PR204_P3_MCP_END_TO_END=PASS")
}

func verifyArchiveWorkflows() {
	url, token := os.Getenv("BW_S2_MCP_URL"), os.Getenv("BW_S2_ADMIN_TOKEN")
	check(os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" && url == "http://127.0.0.1:18650/mcp" && token != "", "P4 installed fixture only")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	s := connect(ctx, url, token)
	defer s.Close()
	mutate := func(tool, key string, args map[string]any, sync bool) map[string]any {
		args["idempotency_key"] = "pr204-p4-mcp-" + key
		first := call(ctx, s, tool, args)
		final := wait(ctx, s, id(first))
		if sync {
			check(field(final, "native_operation_id") == "", "P4 sync fabricated native receipt")
		} else {
			check(len(field(final, "native_operation_id")) == 36, "P4 missing native original")
		}
		replay := call(ctx, s, tool, args)
		check(id(replay) == id(first) && replay["duplicate"] == true, "P4 replay mismatch")
		fmt.Println("PR204_P4_MCP_ORIGINAL", tool, key, id(first), field(final, "native_operation_id"))
		return final
	}
	box := field(mutate("box_create", "create", map[string]any{"name": "pr204-p4-mcp-a", "cpu": 1, "memory_mib": 512, "disk_gib": 10, "start": true, "internet": false, "boot.autostart": false}, false), "box_uuid")
	power := func(action, key string) { mutate("box_"+action, key, map[string]any{"box_id": box}, false) }
	guest := func(key, cmd, expected string) {
		body, exit := guestRead(ctx, s, box, "pr204-p4-mcp-"+key, cmd)
		check(exit == 0 && body == expected, "P4 root marker mismatch")
	}
	guest("first-write", "printf snapshot-root > /root/pr204-p4-marker; cat /root/pr204-p4-marker", "snapshot-root")
	power("stop", "stop-before-snapshot")
	snap := id(mutate("box_snapshot_apply", "snapshot-create", map[string]any{"box_id": box, "action": "create", "name": "p4-root"}, false))
	view := call(ctx, s, "box_get", map[string]any{"box_id": box, "view": "snapshots"})
	rows, ok := view["archive_children"].([]any)
	check(ok && len(rows) == 1 && field(rows[0].(map[string]any), "id") == snap && rows[0].(map[string]any)["available"] == true, "P4 snapshot view mismatch")
	power("start", "start-change")
	guest("change-root", "printf changed-root > /root/pr204-p4-marker; cat /root/pr204-p4-marker", "changed-root")
	power("stop", "stop-before-restore")
	pub := id(mutate("image_apply", "snapshot-publish", map[string]any{"action": "publish", "source_box_id": box, "snapshot_id": snap}, false))
	pubRows := call(ctx, s, "image_list", map[string]any{"mode": "detail", "image_id": pub})["images"].([]any)
	check(len(pubRows) == 1 && field(pubRows[0].(map[string]any), "source_snapshot_id") == snap, "P4 snapshot publication lineage")
	mutate("image_apply", "snapshot-image-delete", map[string]any{"action": "delete", "image_id": pub}, false)
	cloneReceipt := mutate("box_clone", "snapshot-clone", map[string]any{"source_box_id": box, "snapshot_id": snap, "name": "pr204-p4-snapshot-clone", "cpu": 1, "memory_mib": 512, "disk_gib": 10, "start": true, "internet": false, "boot.autostart": false}, false)
	cloned := field(cloneReceipt, "box_uuid")
	check(cloned != "" && cloned != box, "P4 snapshot clone identity")
	clonedRoot, clonedExit := guestRead(ctx, s, cloned, "pr204-p4-snapshot-clone-root", "cat /root/pr204-p4-marker")
	check(clonedExit == 0 && clonedRoot == "snapshot-root", "P4 clone used current root rather than snapshot")
	mutate("box_stop", "snapshot-clone-stop", map[string]any{"box_id": cloned}, false)
	mutate("box_delete", "snapshot-clone-delete", map[string]any{"box_id": cloned}, false)
	mutate("image_apply", "snapshot-clone-image-delete", map[string]any{"action": "delete", "image_id": id(cloneReceipt)}, false)
	fmt.Println("PR204_P4_MCP_SNAPSHOT_SOURCE=PASS")

	mutate("box_update", "change-cpu", map[string]any{"box_id": box, "cpu": 2}, false)
	mutate("box_snapshot_apply", "snapshot-restore", map[string]any{"box_id": box, "action": "restore", "snapshot_id": snap}, false)
	got := child(call(ctx, s, "box_get", map[string]any{"box_id": box}), "box")
	check(field(got, "box_id") == box && field(got, "cpu") == "2", "P4 restore current policy or identity changed")
	power("start", "start-after-restore")
	guest("read-restored-root", "cat /root/pr204-p4-marker", "snapshot-root")
	power("stop", "stop-before-backup")
	fmt.Println("PR204_P4_MCP_SNAPSHOT_RESTORE=PASS")
	v := id(mutate("volume_apply", "volume-create", map[string]any{"action": "create", "name": "p4-independent", "size_gib": 1}, true))
	mutate("volume_apply", "volume-attach", map[string]any{"action": "attach", "volume_id": v, "box_id": box, "path": "/mnt/p4-independent"}, false)
	power("start", "volume-start")
	guest("volume-write", "printf independent > /mnt/p4-independent/marker; cat /mnt/p4-independent/marker", "independent")
	power("stop", "volume-stop")
	for _, tool := range []string{"box_snapshot_apply", "box_backup_apply"} {
		args := map[string]any{"action": "create", "box_id": box, "name": "p4-attached-denial", "idempotency_key": "pr204-p4-attached-denial-" + tool}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err == nil && res != nil && !res.IsError {
			op := id(decoded(res))
			for {
				state := child(call(ctx, s, "operation_get", map[string]any{"operation_id": op, "wait_ms": 1000}), "operation")
				if field(state, "state") == "FAILED" {
					check(field(state, "native_operation_id") == "", "P4 attached refusal dispatched")
					break
				}
				check(field(state, "state") != "SUCCEEDED" && field(state, "state") != "UNKNOWN", "P4 attached archive not refused before dispatch")
				check(ctx.Err() == nil, "P4 attached refusal timed out")
			}
		}
	}
	power("start", "volume-recheck")
	guest("volume-read", "cat /mnt/p4-independent/marker", "independent")
	power("stop", "volume-recheck-stop")
	mutate("volume_apply", "volume-detach", map[string]any{"action": "detach", "volume_id": v, "box_id": box}, false)
	mutate("volume_apply", "volume-delete", map[string]any{"action": "delete", "volume_id": v}, true)
	fmt.Println("PR204_P4_MCP_VOLUME_EXCLUSION=PASS")

	backup := id(mutate("box_backup_apply", "backup-create", map[string]any{"box_id": box, "action": "create", "name": "p4-portable"}, false))
	artifact := id(mutate("box_backup_apply", "backup-export", map[string]any{"box_id": box, "action": "export", "backup_id": backup}, true))
	mutate("box_backup_apply", "backup-delete", map[string]any{"box_id": box, "action": "delete", "backup_id": backup}, false)
	mutate("box_snapshot_apply", "snapshot-delete", map[string]any{"box_id": box, "action": "delete", "snapshot_id": snap}, false)
	mutate("box_delete", "source-delete", map[string]any{"box_id": box}, false)
	detail := call(ctx, s, "artifact_read", map[string]any{"mode": "detail", "artifact_id": artifact})
	a := detail["artifacts"].([]any)[0].(map[string]any)
	check(field(a, "state") == "SEALED" && field(a, "source_box_id") == box && field(a, "source_backup_id") == backup, "P4 exported artifact lineage unavailable")
	size := int64(a["size"].(float64))
	check(size > 0, "P4 archive empty")
	check(size <= 2<<30, "P4 archive exceeds probe budget")
	witness, err := os.CreateTemp("", "p4-archive-witness-*.tar.gz")
	check(err == nil, "P4 witness spool")
	defer os.Remove(witness.Name())
	defer witness.Close()

	h := sha256.New()
	var offset int64
	for {
		page := child(call(ctx, s, "artifact_read", map[string]any{"mode": "read", "artifact_id": artifact, "offset": offset}), "range")
		b, e := base64.StdEncoding.DecodeString(field(page, "content_base64"))
		check(e == nil, "P4 base64 mismatch")
		ph := sha256.Sum256(b)
		check(fmt.Sprintf("%x", ph) == field(page, "sha256"), "P4 page digest mismatch")
		next := int64(page["next_offset"].(float64))
		check(next == offset+int64(len(b)) && next <= size, "P4 page offset mismatch")
		_, err = witness.Write(b)
		check(err == nil, "P4 witness spool write")
		h.Write(b)
		offset = next
		if page["eof"] == true {
			break
		}
		check(len(b) > 0, "P4 empty nonterminal page")
	}
	check(offset == size && fmt.Sprintf("%x", h.Sum(nil)) == field(a, "sha256"), "P4 archive digest mismatch")
	fmt.Println("PR204_P4_MCP_BACKUP_EXPORT=PASS bytes", size)
	_, err = witness.Seek(0, io.SeekStart)
	check(err == nil, "P4 witness rewind")
	gz, err := gzip.NewReader(witness)
	check(err == nil, "P4 witness gzip")
	tr := tar.NewReader(io.LimitReader(gz, 16<<30))
	rootUID, markerUID := -1, -1
	hasMetadata := false
	pathBackslashes := 0
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		check(err == nil, "P4 witness tar header")
		member := strings.TrimSuffix(header.Name, "/")
		if strings.ContainsRune(member, '\\') {
			pathBackslashes++
		}
		// The controlled fixture contains no private user data; report only
		// outer native volume sidecars, never rootfs names or file contents.
		if member != "backup/container/rootfs" && !strings.HasPrefix(member, "backup/container/rootfs/") && strings.Count(member, "/") <= 2 {
			fmt.Printf("PR204_P4_ARCHIVE_OUTER member=%q type=%d\n", member, header.Typeflag)
		}
		switch member {
		case "backup/container/metadata.yaml":
			hasMetadata = true
		case "backup/container/rootfs":
			rootUID = header.Uid
		case "backup/container/rootfs/root/pr204-p4-marker":
			markerUID = header.Uid
		}
	}
	gz.Close()
	fmt.Printf("PR204_P4_ARCHIVE_SHAPE metadata=%t root_uid=%d marker_uid=%d backslash_paths=%d\n", hasMetadata, rootUID, markerUID, pathBackslashes)
	check(rootUID >= 0 && markerUID >= 0, "P4 witness root or marker missing")

	imported := mutate("box_import", "import-new", map[string]any{"artifact_id": artifact, "name": "pr204-p4-imported", "cpu": 1, "memory_mib": 512, "disk_gib": 10, "start": true, "internet": false, "boot.autostart": false}, false)
	importedBox := field(imported, "box_uuid")
	check(importedBox != "" && importedBox != box, "P4 import did not create fresh UUID")
	body, exit := guestRead(ctx, s, importedBox, "pr204-p4-mcp-imported-root", "test $(stat -c %u /root/pr204-p4-marker) = 0 && cat /root/pr204-p4-marker")
	check(exit == 0 && body == "snapshot-root", "P4 imported root marker or ownership missing")
	importedState := child(call(ctx, s, "box_get", map[string]any{"box_id": importedBox}), "box")
	check(field(importedState, "cpu") == "1" && importedState["internet"] == false, "P4 imported source authority or resource limits")
	mutate("box_stop", "import-stop", map[string]any{"box_id": importedBox}, false)
	mutate("box_delete", "import-delete", map[string]any{"box_id": importedBox}, false)
	mutate("image_apply", "import-image-delete", map[string]any{"action": "delete", "image_id": id(imported)}, false)
	fmt.Println("PR204_P4_MCP_IMPORT=PASS")
	image := id(mutate("image_apply", "artifact-image-import", map[string]any{"action": "import", "artifact_id": artifact}, false))
	imageRows := call(ctx, s, "image_list", map[string]any{"mode": "detail", "image_id": image})["images"].([]any)
	check(len(imageRows) == 1 && field(imageRows[0].(map[string]any), "source_artifact_id") == artifact && imageRows[0].(map[string]any)["available"] == true, "P4 independent image import lineage")

	mutate("artifact_apply", "artifact-delete", map[string]any{"action": "delete", "artifact_id": artifact}, true)
	imageRows = call(ctx, s, "image_list", map[string]any{"mode": "detail", "image_id": image})["images"].([]any)
	check(len(imageRows) == 1 && imageRows[0].(map[string]any)["available"] == true, "P4 image did not survive artifact deletion")
	imageBox := field(mutate("box_create", "artifact-image-create", map[string]any{"image_id": image, "name": "pr204-p4-image-created", "cpu": 1, "memory_mib": 512, "disk_gib": 10, "start": true, "internet": false, "boot.autostart": false}, false), "box_uuid")
	root, rootExit := guestRead(ctx, s, imageBox, "pr204-p4-artifact-image-root", "test $(stat -c %u /root/pr204-p4-marker) = 0 && cat /root/pr204-p4-marker")
	check(rootExit == 0 && root == "snapshot-root", "P4 independent imported image data or ownership mismatch")
	mutate("box_stop", "artifact-image-box-stop", map[string]any{"box_id": imageBox}, false)
	mutate("box_delete", "artifact-image-box-delete", map[string]any{"box_id": imageBox}, false)
	mutate("image_apply", "artifact-image-delete", map[string]any{"action": "delete", "image_id": image}, false)
	fmt.Println("PR204_P4_MCP_IMAGE_IMPORT=PASS")
	fmt.Println("PR204_P4_MCP_END_TO_END=PASS")
}
