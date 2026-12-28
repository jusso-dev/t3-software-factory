package t3

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

type mockT3OAuthMCPServer struct {
	server *httptest.Server

	mu                sync.Mutex
	dcrBody           map[string]any
	lastCodeChallenge string
	lastRevokedToken  string
	lastRevokedClient string
	initCount         int
	initializedNotifs int
	toolsListCount    int
	toolCalls         []string
	activeSessionID   string
	staleSessions     map[string]int // sessionID -> HTTP status code (400 or 404)
	useSSEResponse    bool
	toolHandler       func(name string, args map[string]any) (map[string]any, error)
}

func newMockT3OAuthMCPServer(t *testing.T) *mockT3OAuthMCPServer {
	t.Helper()
	m := &mockT3OAuthMCPServer{
		staleSessions: make(map[string]int),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":              m.server.URL + "/mcp",
			"authorization_servers": []string{m.server.URL},
			"scopes_supported":      []string{"orchestration:read", "orchestration:operate"},
		})
	})

	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 m.server.URL,
			"authorization_endpoint": m.server.URL + "/oauth/authorize",
			"token_endpoint":         m.server.URL + "/oauth/token",
			"registration_endpoint":  m.server.URL + "/oauth/register",
			"revocation_endpoint":    m.server.URL + "/oauth/revoke",
		})
	})

	mux.HandleFunc("/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.mu.Lock()
		m.dcrBody = body
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id": "client_dcr_123",
		})
	})

	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		vals, _ := url.ParseQuery(string(raw))
		if vals.Get("grant_type") != "authorization_code" || vals.Get("code") != "auth_code_ok" {
			http.Error(w, "invalid_grant", http.StatusBadRequest)
			return
		}
		if vals.Get("resource") != m.server.URL+"/mcp" {
			http.Error(w, "invalid_resource", http.StatusBadRequest)
			return
		}
		verifier := vals.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])

		m.mu.Lock()
		expectedChallenge := m.lastCodeChallenge
		m.mu.Unlock()
		if expectedChallenge != "" && challenge != expectedChallenge {
			http.Error(w, "pkce_mismatch", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "tok_access_xyz",
			"refresh_token": "tok_refresh_xyz",
			"token_type":    "Bearer",
			"expires_in":    3600,
			"scope":         "orchestration:read orchestration:operate",
		})
	})

	mux.HandleFunc("/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		vals, _ := url.ParseQuery(string(raw))
		m.mu.Lock()
		m.lastRevokedToken = vals.Get("token")
		m.lastRevokedClient = vals.Get("client_id")
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok_access_xyz" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !strings.Contains(r.Header.Get("Accept"), "application/json") ||
			!strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			http.Error(w, "missing Accept header", http.StatusNotAcceptable)
			return
		}

		var rpc struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  map[string]any  `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}

		reqSession := r.Header.Get("Mcp-Session-Id")

		switch rpc.Method {
		case "initialize":
			if reqSession != "" {
				http.Error(w, "initialize must not send Mcp-Session-Id", http.StatusBadRequest)
				return
			}
			m.mu.Lock()
			m.initCount++
			sess := fmt.Sprintf("sess-%d", m.initCount)
			m.activeSessionID = sess
			useSSE := m.useSSEResponse
			m.mu.Unlock()

			w.Header().Set("Mcp-Session-Id", sess)
			writeRPCResponse(w, useSSE, rpc.ID, map[string]any{
				"protocolVersion": "2025-03-26",
				"serverInfo":      map[string]any{"name": "T3 Code", "version": "0.1.18"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			})

		case "notifications/initialized":
			m.mu.Lock()
			m.initializedNotifs++
			m.mu.Unlock()
			w.WriteHeader(http.StatusAccepted)

		case "tools/list":
			m.mu.Lock()
			m.toolsListCount++
			useSSE := m.useSSEResponse
			sess := m.activeSessionID
			m.mu.Unlock()
			w.Header().Set("Mcp-Session-Id", sess)
			writeRPCResponse(w, useSSE, rpc.ID, map[string]any{
				"tools": []map[string]any{
					{"name": "t3_project_list"},
					{"name": "t3_thread_list"},
					{"name": "orchestrator_capabilities"},
				},
			})

		case "tools/call":
			m.mu.Lock()
			staleStatus, isStale := m.staleSessions[reqSession]
			useSSE := m.useSSEResponse
			handler := m.toolHandler
			name := stringVal(rpc.Params["name"])
			args, _ := rpc.Params["arguments"].(map[string]any)
			m.toolCalls = append(m.toolCalls, name+"@"+reqSession)
			m.mu.Unlock()

			if isStale {
				http.Error(w, "stale session", staleStatus)
				return
			}

			var result map[string]any
			if handler != nil {
				var err error
				result, err = handler(name, args)
				if err != nil {
					writeRPCResponse(w, useSSE, rpc.ID, map[string]any{
						"isError": true,
						"content": []map[string]any{{"type": "text", "text": err.Error()}},
					})
					return
				}
			} else {
				result = map[string]any{
					"structuredContent": map[string]any{"ok": true, "tool": name},
					"content":           []map[string]any{{"type": "text", "text": `{"fallback":true}`}},
				}
			}
			writeRPCResponse(w, useSSE, rpc.ID, result)

		default:
			http.Error(w, "unknown method", http.StatusBadRequest)
		}
	})

	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func writeRPCResponse(w http.ResponseWriter, useSSE bool, id json.RawMessage, result any) {
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
	if useSSE {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, ": heartbeat\n\n")
		_, _ = fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{}}\n\n")
		_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(payload))
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(payload)
}

func TestMCPClient_OAuthFullFlowPersistenceAndRevoke(t *testing.T) {
	srv := newMockT3OAuthMCPServer(t)
	tmpDir := t.TempDir()
	oauthDir := filepath.Join(tmpDir, "nested-oauth")
	oauthPath := filepath.Join(oauthDir, "t3-oauth.json")

	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	client := NewMCPClient(oauthPath, store)
	ctx := context.Background()

	// 1. Start OAuth flow (Discovery + DCR + PKCE S256)
	startRes, err := client.StartOAuthFlow(ctx, srv.server.URL, "http://127.0.0.1:4377/api/t3/oauth/callback")
	if err != nil {
		t.Fatalf("StartOAuthFlow: %v", err)
	}
	if startRes.MCPURL != srv.server.URL+"/mcp" || startRes.State == "" {
		t.Fatalf("unexpected startRes: %#v", startRes)
	}

	// Verify DCR body
	srv.mu.Lock()
	dcr := srv.dcrBody
	srv.mu.Unlock()
	if dcr["client_name"] != "T3 Software Factory" || dcr["token_endpoint_auth_method"] != "none" {
		t.Fatalf("unexpected DCR payload: %#v", dcr)
	}

	// Verify authorizeUrl query params & record code_challenge for token verification
	parsedAuthURL, err := url.Parse(startRes.AuthorizeURL)
	if err != nil {
		t.Fatalf("parse authorizeUrl: %v", err)
	}
	q := parsedAuthURL.Query()
	if q.Get("response_type") != "code" ||
		q.Get("client_id") != "client_dcr_123" ||
		q.Get("code_challenge_method") != "S256" ||
		q.Get("resource") != srv.server.URL+"/mcp" ||
		q.Get("state") != startRes.State ||
		q.Get("code_challenge") == "" {
		t.Fatalf("unexpected authorizeUrl query: %s", parsedAuthURL.RawQuery)
	}
	srv.mu.Lock()
	srv.lastCodeChallenge = q.Get("code_challenge")
	srv.mu.Unlock()

	// 2. Complete OAuth flow from a NEW MCPClient instance backed by the same DB
	// (proves pending OAuth PKCE state persists across restart in DB!)
	restartedClient := NewMCPClient(oauthPath, store)
	stored, toolCount, err := restartedClient.CompleteOAuthFlow(ctx, "auth_code_ok", startRes.State)
	if err != nil {
		t.Fatalf("CompleteOAuthFlow: %v", err)
	}
	if stored.AccessToken != "tok_access_xyz" || toolCount != 3 {
		t.Fatalf("unexpected stored=%#v toolCount=%d", stored, toolCount)
	}

	// Verify directory 0700 and file 0600 permissions
	dirInfo, err := os.Stat(oauthDir)
	if err != nil {
		t.Fatalf("stat oauthDir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("expected dir perm 0700, got %o", perm)
	}
	fileInfo, err := os.Stat(oauthPath)
	if err != nil {
		t.Fatalf("stat oauthPath: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file perm 0600, got %o", perm)
	}

	// Verify DB synced
	dbSaved, err := store.GetOAuthState("default")
	if err != nil || dbSaved == nil || dbSaved.AccessToken != "tok_access_xyz" {
		t.Fatalf("expected OAuth state synced to DB, got %#v err=%v", dbSaved, err)
	}

	// Verify status + HasTool
	st := restartedClient.GetStatus()
	if !st.Connected || types.DerefStr(st.ServerName) != "T3 Code 0.1.18" || st.ToolCount != 3 || !restartedClient.HasTool("t3_project_list") {
		t.Fatalf("unexpected status: %#v", st)
	}

	// Verify replay of consumed state fails
	if _, _, err := restartedClient.CompleteOAuthFlow(ctx, "auth_code_ok", startRes.State); err == nil {
		t.Fatalf("expected replay of consumed OAuth state to fail")
	}

	// 3. Disconnect revokes token and cleans file + DB
	if err := restartedClient.Disconnect(ctx); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	srv.mu.Lock()
	revTok, revClient := srv.lastRevokedToken, srv.lastRevokedClient
	srv.mu.Unlock()
	if revTok != "tok_access_xyz" || revClient != "client_dcr_123" {
		t.Fatalf("expected revocation POST, got token=%q client=%q", revTok, revClient)
	}
	if restartedClient.IsConnected() {
		t.Fatalf("expected IsConnected=false after disconnect")
	}
	if _, err := os.Stat(oauthPath); !os.IsNotExist(err) {
		t.Fatalf("expected oauth file deleted, stat err=%v", err)
	}
	if dbAfter, _ := store.GetOAuthState("default"); dbAfter != nil {
		t.Fatalf("expected DB oauth state deleted")
	}
}

func TestMCPClient_StreamableHTTP_JSON_SSE_AndSessionRetry(t *testing.T) {
	srv := newMockT3OAuthMCPServer(t)
	oauthPath := filepath.Join(t.TempDir(), "t3-oauth.json")
	client := NewMCPClient(oauthPath, nil)
	ctx := context.Background()

	// Seed connected OAuth state directly via flow
	startRes, err := client.StartOAuthFlow(ctx, srv.server.URL, "http://127.0.0.1:4377/cb")
	if err != nil {
		t.Fatalf("StartOAuthFlow: %v", err)
	}
	if _, _, err := client.CompleteOAuthFlow(ctx, "auth_code_ok", startRes.State); err != nil {
		t.Fatalf("CompleteOAuthFlow: %v", err)
	}

	// 1. JSON mode: prefers structuredContent over text content
	res, err := client.CallTool(ctx, "t3_project_list", map[string]any{"limit": 10}, 5*time.Second)
	if err != nil {
		t.Fatalf("CallTool JSON: %v", err)
	}
	if res["ok"] != true || res["tool"] != "t3_project_list" {
		t.Fatalf("expected structuredContent to be preferred, got %#v", res)
	}

	// 2. SSE mode + text JSON parsing + plain text fallback + isError
	srv.mu.Lock()
	srv.useSSEResponse = true
	srv.toolHandler = func(name string, args map[string]any) (map[string]any, error) {
		switch name {
		case "text_json":
			return map[string]any{
				"content": []map[string]any{{"type": "text", "text": `{"threads":[{"id":"t1"}],"total":1}`}},
			}, nil
		case "plain_text":
			return map[string]any{
				"content": []map[string]any{{"type": "text", "text": "plain output line"}},
			}, nil
		case "fail_tool":
			return nil, fmt.Errorf("tool boom")
		default:
			return map[string]any{"structuredContent": map[string]any{"sse": true}}, nil
		}
	}
	srv.mu.Unlock()

	sseRes, err := client.CallTool(ctx, "text_json", nil, 5*time.Second)
	if err != nil || sseRes["total"] != float64(1) {
		t.Fatalf("SSE text_json failed: res=%#v err=%v", sseRes, err)
	}

	plainRes, err := client.CallTool(ctx, "plain_text", nil, 5*time.Second)
	if err != nil || plainRes["text"] != "plain output line" {
		t.Fatalf("SSE plain_text failed: res=%#v err=%v", plainRes, err)
	}

	if _, err := client.CallTool(ctx, "fail_tool", nil, 5*time.Second); err == nil || !strings.Contains(err.Error(), "tool boom") {
		t.Fatalf("expected tool error 'tool boom', got %v", err)
	}

	// 3. Stale session HTTP 404 retry ONCE -> re-initializes session and succeeds
	srv.mu.Lock()
	srv.staleSessions["sess-1"] = http.StatusNotFound
	srv.mu.Unlock()

	retryRes, err := client.CallTool(ctx, "retry_404", nil, 5*time.Second)
	if err != nil || retryRes["sse"] != true {
		t.Fatalf("expected 404 session retry to succeed, res=%#v err=%v", retryRes, err)
	}

	// 4. Stale session HTTP 400 retry ONCE -> re-initializes session and succeeds
	srv.mu.Lock()
	srv.staleSessions["sess-2"] = http.StatusBadRequest
	srv.mu.Unlock()

	retry400Res, err := client.CallTool(ctx, "retry_400", nil, 5*time.Second)
	if err != nil || retry400Res["sse"] != true {
		t.Fatalf("expected 400 session retry to succeed, res=%#v err=%v", retry400Res, err)
	}

	srv.mu.Lock()
	initCount := srv.initCount
	srv.mu.Unlock()
	if initCount != 3 {
		t.Fatalf("expected 3 initialize calls (initial + 404 retry + 400 retry), got %d", initCount)
	}
}

func TestMCPClient_ExpiredTokenIsNotConnected(t *testing.T) {
	oauthPath := filepath.Join(t.TempDir(), "t3-oauth.json")
	past := types.FormatISO(time.Now().Add(-1 * time.Hour))
	data := types.StoredT3OAuth{
		T3BaseURL:     "http://127.0.0.1:3773",
		MCPURL:        "http://127.0.0.1:3773/mcp",
		AccessToken:   "expired_tok",
		TokenType:     "Bearer",
		ExpiresAt:     &past,
		ClientID:      "c1",
		TokenEndpoint: "http://127.0.0.1:3773/oauth/token",
		ConnectedAt:   past,
	}
	raw, _ := json.Marshal(data)
	if err := os.WriteFile(oauthPath, raw, 0o600); err != nil {
		t.Fatalf("write oauth file: %v", err)
	}

	client := NewMCPClient(oauthPath, nil)
	if client.IsConnected() {
		t.Fatalf("expected expired token to report IsConnected=false")
	}
}

func TestMCPClient_RetryExhaustionAndConcurrentLazyInit(t *testing.T) {
	srv := newMockT3OAuthMCPServer(t)
	oauthPath := filepath.Join(t.TempDir(), "t3-oauth.json")

	// Pre-populate stored OAuth on disk WITHOUT initializing session yet
	future := types.FormatISO(time.Now().Add(1 * time.Hour))
	stored := types.StoredT3OAuth{
		T3BaseURL:     srv.server.URL,
		MCPURL:        srv.server.URL + "/mcp",
		AccessToken:   "tok_access_xyz",
		TokenType:     "Bearer",
		ExpiresAt:     &future,
		ClientID:      "c1",
		TokenEndpoint: srv.server.URL + "/oauth/token",
		ConnectedAt:   types.NowISO(),
	}
	raw, _ := json.Marshal(stored)
	if err := os.WriteFile(oauthPath, raw, 0o600); err != nil {
		t.Fatalf("write oauth file: %v", err)
	}

	client := NewMCPClient(oauthPath, nil)
	ctx := context.Background()

	// 1. Concurrent CallTool triggers lazy InitializeSession ONCE under -race
	const n = 10
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := client.CallTool(ctx, "t3_project_list", nil, 5*time.Second)
			if err != nil {
				errs <- err
				return
			}
			if res["ok"] != true {
				errs <- fmt.Errorf("unexpected res: %#v", res)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent CallTool error: %v", err)
	}
	srv.mu.Lock()
	if srv.initCount != 1 {
		t.Fatalf("expected exactly 1 lazy initialize across %d concurrent callers, got %d", n, srv.initCount)
	}
	// Mark BOTH sess-1 and sess-2 stale so retry fails cleanly after 1 retry (no infinite loop)
	srv.staleSessions["sess-1"] = http.StatusNotFound
	srv.staleSessions["sess-2"] = http.StatusNotFound
	srv.mu.Unlock()

	if _, err := client.CallTool(ctx, "t3_project_list", nil, 5*time.Second); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error after single retry exhaustion, got %v", err)
	}
	srv.mu.Lock()
	if srv.initCount != 2 {
		t.Fatalf("expected exactly 1 re-initialize (total 2), got %d", srv.initCount)
	}
	srv.mu.Unlock()
}

func TestMCPClientAutoRefreshToken(t *testing.T) {
	var (
		mu           sync.Mutex
		refreshCount int
		activeToken  = "tok-initial"
	)

	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") == "" {
				http.Error(w, "invalid refresh grant", http.StatusBadRequest)
				return
			}
			mu.Lock()
			refreshCount++
			n := refreshCount
			activeToken = fmt.Sprintf("tok-refreshed-%d", n)
			tok := activeToken
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  tok,
				"refresh_token": fmt.Sprintf("ref-%d", n),
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "/mcp":
			mu.Lock()
			wantAuth := "Bearer " + activeToken
			mu.Unlock()
			if r.Header.Get("Authorization") != wantAuth {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Mcp-Session-Id", "sess-refreshed")
			switch req.Method {
			case "initialize":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"serverInfo": map[string]any{"name": "T3 Code", "version": "0.1.18"},
					},
				})
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"tools": []map[string]any{{"name": "t3_project_list"}},
					},
				})
			case "tools/call":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"structuredContent": map[string]any{"ok": true},
					},
				})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	// Seed an already-expired access token WITH a valid refresh_token.
	expiredAt := types.FormatISO(time.Now().UTC().Add(-5 * time.Minute))
	oauthPath := filepath.Join(t.TempDir(), "t3-oauth.json")
	stored := types.StoredT3OAuth{
		T3BaseURL:     ts.URL,
		MCPURL:        ts.URL + "/mcp",
		AccessToken:   "tok-expired",
		RefreshToken:  types.StrPtr("ref-initial"),
		TokenType:     "Bearer",
		ExpiresAt:     &expiredAt,
		ClientID:      "client-1",
		TokenEndpoint: ts.URL + "/oauth/token",
		ConnectedAt:   types.NowISO(),
	}
	raw, _ := json.Marshal(stored)
	if err := os.WriteFile(oauthPath, raw, 0o600); err != nil {
		t.Fatalf("write oauth file: %v", err)
	}

	client := NewMCPClient(oauthPath, nil)
	ctx := context.Background()

	// 1. Proactive refresh on expired token succeeds transparently on CallTool.
	res, err := client.CallTool(ctx, "t3_project_list", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("CallTool with expired token should auto-refresh, got: %v", err)
	}
	if res["ok"] != true {
		t.Fatalf("unexpected CallTool response: %#v", res)
	}

	// 2. Simulate server revoking active token -> HTTP 401 triggers reactive refresh + retry once.
	mu.Lock()
	activeToken = "tok-force-401"
	mu.Unlock()
	res2, err := client.CallTool(ctx, "t3_project_list", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("CallTool after 401 should auto-refresh and retry, got: %v", err)
	}
	if res2["ok"] != true {
		t.Fatalf("unexpected CallTool retry response: %#v", res2)
	}

	mu.Lock()
	gotRefreshes := refreshCount
	mu.Unlock()
	if gotRefreshes != 2 {
		t.Fatalf("expected 2 OAuth token refreshes (proactive + reactive 401), got %d", gotRefreshes)
	}
}
