package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStdioMCPBridgeJSONAndHeaders(t *testing.T) {
	var gotAuth, gotAccept, gotCT string
	var gotRequests atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		gotRequests.Add(1)
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		gotCT = r.Header.Get("Content-Type")

		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(raw, &req)

		if _, hasID := req["id"]; !hasID {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"jsonrpc": "2.0",
			"id":      req["id"],
			"result":  map[string]any{"ok": true, "method": req["method"]},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	// Include blank lines, notification, JSON request, and final line without trailing newline.
	input := strings.Join([]string{
		"",
		"   ",
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":"req-2","method":"tools/list","params":{}}`,
	}, "\n")

	var stdout, stderr bytes.Buffer
	code := Run(
		context.Background(),
		[]string{"mcp", "--url", srv.URL, "--token", "t3f_mcp_tok"},
		strings.NewReader(input),
		&stdout,
		&stderr,
		nil,
	)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("mcp command failed: code=%d stderr=%q", code, stderr.String())
	}
	if gotRequests.Load() != 3 {
		t.Fatalf("expected 3 HTTP POSTs (1 notification + 2 requests), got %d", gotRequests.Load())
	}
	if gotAuth != "Bearer t3f_mcp_tok" {
		t.Fatalf("expected Bearer header, got %q", gotAuth)
	}
	if gotAccept != "application/json, text/event-stream" {
		t.Fatalf("unexpected Accept header: %q", gotAccept)
	}
	if gotCT != "application/json" {
		t.Fatalf("unexpected Content-Type header: %q", gotCT)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 response lines (notification must produce no stdout), got %d:\n%s", len(lines), stdout.String())
	}

	var r1, r2 map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &r1); err != nil {
		t.Fatalf("invalid line 1 JSON: %v", err)
	}
	if r1["id"] != float64(1) {
		t.Fatalf("unexpected line 1 id: %#v", r1)
	}
	if err := json.Unmarshal([]byte(lines[1]), &r2); err != nil {
		t.Fatalf("invalid line 2 JSON: %v", err)
	}
	if r2["id"] != "req-2" {
		t.Fatalf("unexpected line 2 id: %#v", r2)
	}
}

func TestStdioMCPBridgeSSEAndLargeLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(raw, &req)
		if req["method"] == "large" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":99,"result":{"bytes":` + jsonInt(len(raw)) + `}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, ": comment\r\n")
		_, _ = io.WriteString(w, "event: message\r\n")
		_, _ = io.WriteString(w, "data: \r\n")
		_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0","id":7,"result":{"step":1}}`+"\r\n")
		_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0","id":7,"result":{"step":2}}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	largePayload := strings.Repeat("a", 100_000)
	input := `{"jsonrpc":"2.0","id":7,"method":"tools/call"}` + "\n" +
		`{"jsonrpc":"2.0","id":99,"method":"large","params":{"blob":"` + largePayload + `"}}` + "\n"

	var stdout bytes.Buffer
	err := RunStdioMCPBridge(context.Background(), StdioMCPOptions{
		FactoryURL: srv.URL,
	}, strings.NewReader(input), &stdout)
	if err != nil {
		t.Fatalf("bridge failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 output lines (2 SSE frames + 1 large JSON), got %d:\n%s", len(lines), stdout.String())
	}
	if !strings.Contains(lines[0], `"step":1`) || !strings.Contains(lines[1], `"step":2`) {
		t.Fatalf("unexpected SSE frames: %v", lines[:2])
	}
	if !strings.Contains(lines[2], `"id":99`) {
		t.Fatalf("expected large payload response, got %q", lines[2])
	}
}

func TestStdioMCPBridgeErrorCodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(raw, &req)
		switch req["method"] {
		case "forbidden":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("Reader API key cannot invoke mutating MCP tools."))
		case "slow":
			time.Sleep(150 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		case "notify-fail":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(strings.Repeat("E", 450)))
		}
	}))
	defer srv.Close()

	// 1. -32700 Parse error, -32001 HTTP error (with int id, null id, truncation), notification error ignored
	input := strings.Join([]string{
		`{invalid json`,
		`{"jsonrpc":"2.0","method":"notify-fail"}`,
		`{"jsonrpc":"2.0","id":77,"method":"forbidden"}`,
		`{"jsonrpc":"2.0","id":null,"method":"boom"}`,
	}, "\n") + "\n"

	var stdout bytes.Buffer
	if err := RunStdioMCPBridge(context.Background(), StdioMCPOptions{
		FactoryURL: srv.URL,
	}, strings.NewReader(input), &stdout); err != nil {
		t.Fatalf("bridge error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 error lines (notification suppressed), got %d:\n%s", len(lines), stdout.String())
	}

	// Line 0: -32700 Parse error
	var e0 struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &e0); err != nil {
		t.Fatalf("bad JSON line 0: %v", err)
	}
	if e0.JSONRPC != "2.0" || string(e0.ID) != "null" || e0.Error.Code != -32700 || e0.Error.Message != "Parse error" {
		t.Fatalf("unexpected -32700 response: %s", lines[0])
	}

	// Line 1: -32001 with id 77
	var e1 struct {
		ID    json.RawMessage `json:"id"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(lines[1]), &e1)
	if string(e1.ID) != "77" || e1.Error.Code != -32001 || !strings.Contains(e1.Error.Message, "Factory HTTP 403:") {
		t.Fatalf("unexpected -32001 response: %s", lines[1])
	}

	// Line 2: -32001 with explicit null id and 300-char truncated body
	var e2 struct {
		ID    json.RawMessage `json:"id"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(lines[2]), &e2)
	if string(e2.ID) != "null" || e2.Error.Code != -32001 || !strings.HasPrefix(e2.Error.Message, "Factory HTTP 500: ") {
		t.Fatalf("unexpected -32001 null-id response: %s", lines[2])
	}
	if len(e2.Error.Message) != len("Factory HTTP 500: ")+300 {
		t.Fatalf("expected body truncated to 300 chars, got len %d", len(e2.Error.Message))
	}

	// 2. -32002 Timeout / network failure
	stdout.Reset()
	err := RunStdioMCPBridge(context.Background(), StdioMCPOptions{
		FactoryURL: srv.URL,
		Timeout:    25 * time.Millisecond,
	}, strings.NewReader(`{"jsonrpc":"2.0","id":"t1","method":"slow"}`+"\n"), &stdout)
	if err != nil {
		t.Fatalf("bridge timeout test error: %v", err)
	}
	var eTimeout struct {
		ID    json.RawMessage `json:"id"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &eTimeout); err != nil {
		t.Fatalf("invalid timeout error JSON: %v (%q)", err, stdout.String())
	}
	if string(eTimeout.ID) != `"t1"` || eTimeout.Error.Code != -32002 || !strings.Contains(eTimeout.Error.Message, "Failed to reach Factory at "+srv.URL+"/mcp:") {
		t.Fatalf("unexpected -32002 timeout response: %s", stdout.String())
	}

	// 3. -32002 Connection refused (closed server), notification suppressed
	closedSrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	stdout.Reset()
	err = RunStdioMCPBridge(context.Background(), StdioMCPOptions{
		FactoryURL: closedURL,
	}, strings.NewReader(
		`{"jsonrpc":"2.0","method":"notify-unreachable"}`+"\n"+
			`{"jsonrpc":"2.0","id":42,"method":"ping"}`+"\n",
	), &stdout)
	if err != nil {
		t.Fatalf("bridge unreachable test error: %v", err)
	}
	outLines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(outLines) != 1 {
		t.Fatalf("expected 1 error line (notification suppressed), got %d: %q", len(outLines), stdout.String())
	}
	var eConn struct {
		ID    json.RawMessage `json:"id"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(outLines[0]), &eConn)
	if string(eConn.ID) != "42" || eConn.Error.Code != -32002 {
		t.Fatalf("unexpected -32002 unreachable response: %s", outLines[0])
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
