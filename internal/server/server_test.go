package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/engine"
	"github.com/jusso-dev/t3-software-factory/internal/eventbus"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

type serverMockBridge struct {
	mu                sync.Mutex
	t3BaseURL         string
	lastRedirectURI   string
	oauthErr          error
	readThreadErr     error
	workflowsErr      error
	connected         bool
	repos             []types.RepoSummary
	threads           []types.T3ThreadSummary
	details           map[string]types.T3ThreadDetail
	t3Schedules       []types.UnifiedSchedule
	nextThreadCounter int
}

var _ engine.T3Bridge = (*serverMockBridge)(nil)

func newServerMockBridge() *serverMockBridge {
	return &serverMockBridge{
		t3BaseURL: "http://127.0.0.1:3773",
		connected: true,
		repos: []types.RepoSummary{
			{ID: "proj_demo", Title: "demo-repo", WorkspaceRoot: "/repos/demo-repo", Source: types.RepoSourceMCP},
		},
		threads: []types.T3ThreadSummary{
			{ThreadID: "thr_1", ProjectID: types.StrPtr("proj_demo"), Title: "Seed thread", Status: "running"},
		},
		details: map[string]types.T3ThreadDetail{
			"thr_1": {
				Thread:     types.T3ThreadSummary{ThreadID: "thr_1", Title: "Seed thread", Status: "running"},
				Messages:   []types.T3ThreadMessage{{ID: types.StrPtr("m1"), Role: "assistant", Text: "Ready"}},
				RecentRuns: []map[string]any{},
				Source:     types.ThreadDetailSourceMCP,
			},
		},
		t3Schedules: []types.UnifiedSchedule{},
	}
}

func (m *serverMockBridge) GetT3BaseURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.t3BaseURL
}

func (m *serverMockBridge) SetT3BaseURL(u string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t3BaseURL = strings.TrimRight(u, "/")
}

func (m *serverMockBridge) GetConnectionStatus(_ context.Context, _ bool) (types.T3ConnectionStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mode := types.T3ModeDisconnected
	if m.connected {
		mode = types.T3ModeMCP
	}
	return types.T3ConnectionStatus{
		Mode:          mode,
		T3BaseURL:     m.t3BaseURL,
		MCPURL:        m.t3BaseURL + "/mcp",
		MCPConnected:  m.connected,
		MCPToolCount:  24,
		CLIAvailable:  false,
		LastCheckedAt: types.NowISO(),
	}, nil
}

func (m *serverMockBridge) StartOAuth(_ context.Context, redirectURI, _ string) (types.OAuthStartResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.oauthErr != nil {
		return types.OAuthStartResponse{}, m.oauthErr
	}
	m.lastRedirectURI = redirectURI
	return types.OAuthStartResponse{
		AuthorizeURL: m.t3BaseURL + "/oauth/authorize?redirect_uri=" + redirectURI,
		State:        "state_abc",
		MCPURL:       m.t3BaseURL + "/mcp",
	}, nil
}

func (m *serverMockBridge) CompleteOAuthCallback(_ context.Context, code, state string) (types.StoredT3OAuth, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.oauthErr != nil {
		return types.StoredT3OAuth{}, m.oauthErr
	}
	if code == "bad" {
		return types.StoredT3OAuth{}, errors.New("<script>alert(1)</script> bad code")
	}
	m.connected = true
	return types.StoredT3OAuth{
		T3BaseURL:   m.t3BaseURL,
		MCPURL:      m.t3BaseURL + "/mcp",
		AccessToken: "tok",
		TokenType:   "Bearer",
		ClientID:    "cid",
		ConnectedAt: types.NowISO(),
	}, nil
}

func (m *serverMockBridge) DisconnectOAuth(_ context.Context) error {
	m.mu.Lock()
	m.connected = false
	m.mu.Unlock()
	return nil
}

func (m *serverMockBridge) ListRepos(_ context.Context, _ string) ([]types.RepoSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]types.RepoSummary{}, m.repos...), nil
}

func (m *serverMockBridge) RegisterRepo(_ context.Context, req types.RegisterRepoRequest) (types.RepoSummary, error) {
	r := types.RepoSummary{ID: "proj_reg", Title: req.Title, WorkspaceRoot: req.WorkspaceRoot, Source: types.RepoSourceMCP}
	m.mu.Lock()
	m.repos = append(m.repos, r)
	m.mu.Unlock()
	return r, nil
}

func (m *serverMockBridge) CloneAndRegisterRepo(_ context.Context, req types.CloneRepoRequest) (types.RepoSummary, error) {
	title := req.Title
	if title == "" {
		title = "cloned"
	}
	return types.RepoSummary{ID: "proj_cloned", Title: title, WorkspaceRoot: req.DestinationPath, Source: types.RepoSourceMCP}, nil
}

func (m *serverMockBridge) ListThreads(_ context.Context, _ string, _ []string, _ int, _ string) ([]types.T3ThreadSummary, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]types.T3ThreadSummary{}, m.threads...), len(m.threads), nil
}

func (m *serverMockBridge) ReadThread(_ context.Context, threadID, _ string, _ int, _ string) (types.T3ThreadDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.readThreadErr != nil {
		return types.T3ThreadDetail{}, m.readThreadErr
	}
	if d, ok := m.details[threadID]; ok {
		return d, nil
	}
	return types.T3ThreadDetail{
		Thread:     types.T3ThreadSummary{ThreadID: threadID, Status: "running"},
		Messages:   []types.T3ThreadMessage{{Role: "assistant", Text: "msg"}},
		RecentRuns: []map[string]any{},
		Source:     types.ThreadDetailSourceMCP,
	}, nil
}

func (m *serverMockBridge) LaunchThread(_ context.Context, projectID, _, _, title, _, _, _, _, _ string, _ map[string]any, _ string) (string, string, string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextThreadCounter++
	tid := "thr_launched"
	link := m.t3BaseURL + "/threads/" + tid
	m.details[tid] = types.T3ThreadDetail{
		Thread:     types.T3ThreadSummary{ThreadID: tid, Title: title, Link: types.StrPtr(link), Status: "running"},
		Messages:   []types.T3ThreadMessage{{Role: "assistant", Text: "Started"}},
		RecentRuns: []map[string]any{},
		Source:     types.ThreadDetailSourceMCP,
	}
	return tid, link, "mcp", projectID, nil
}

func (m *serverMockBridge) SendThreadMessage(_ context.Context, threadID, _ string, _ types.SendMode, _ bool, _ string) (map[string]any, error) {
	return map[string]any{"threadId": threadID, "sent": true}, nil
}

func (m *serverMockBridge) InterruptThread(_ context.Context, threadID, _, _ string) (map[string]any, error) {
	return map[string]any{"threadId": threadID, "interrupted": true}, nil
}

func (m *serverMockBridge) OrganizeThread(_ context.Context, threadID string, action types.OrganizeAction, _ string) (map[string]any, error) {
	return map[string]any{"threadId": threadID, "action": string(action)}, nil
}

func (m *serverMockBridge) GetCapabilities(_ context.Context, _ bool) (types.CapabilitiesResponse, error) {
	return types.CapabilitiesResponse{
		Providers:    []types.ProviderCapabilitySummary{},
		Features:     map[string]any{"worktrees": true},
		Environments: []types.LinkedEnvironmentSummary{},
		Cached:       false,
	}, nil
}

func (m *serverMockBridge) ListLinkedEnvironments(_ context.Context) ([]types.LinkedEnvironmentSummary, error) {
	return []types.LinkedEnvironmentSummary{{EnvironmentID: "env_local", Label: "Local", Status: "online"}}, nil
}

func (m *serverMockBridge) ListT3Schedules(_ context.Context, _ []types.RepoSummary, _ bool) ([]types.UnifiedSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]types.UnifiedSchedule{}, m.t3Schedules...), nil
}

func (m *serverMockBridge) CreateT3Schedule(_ context.Context, req types.CreateScheduleRequest, repo types.RepoSummary) (types.UnifiedSchedule, error) {
	s := types.UnifiedSchedule{
		ID:       "t3_sched_1",
		Backend:  types.ScheduleBackendT3,
		Title:    req.Title,
		Enabled:  true,
		RepoID:   types.StrPtr(repo.ID),
		RepoName: types.StrPtr(repo.Title),
		Prompt:   req.Prompt,
		Trigger:  req.Trigger,
	}
	m.mu.Lock()
	m.t3Schedules = append(m.t3Schedules, s)
	m.mu.Unlock()
	return s, nil
}

func (m *serverMockBridge) DeleteT3Schedule(_ context.Context, _ string) (bool, error) {
	return true, nil
}
func (m *serverMockBridge) RunT3ScheduleNow(_ context.Context, id string) (map[string]any, error) {
	return map[string]any{"taskId": id, "ok": true}, nil
}

func (m *serverMockBridge) ListWorkflows(_ context.Context) (types.WorkflowsResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.workflowsErr != nil {
		return types.WorkflowsResponse{}, m.workflowsErr
	}
	return types.WorkflowsResponse{
		Enabled:   true,
		Runs:      []types.WorkflowRunSummary{},
		Questions: []map[string]any{},
	}, nil
}

func (m *serverMockBridge) StartWorkflow(_ context.Context, req types.StartWorkflowRequest) (map[string]any, error) {
	return map[string]any{"workflow": req.Workflow, "key": req.Key, "runId": "run_1"}, nil
}

func (m *serverMockBridge) SignalWorkflow(_ context.Context, _ types.SignalWorkflowRequest) (types.OKResponse, error) {
	return types.OKResponse{OK: true, Output: "ok"}, nil
}

type testEnv struct {
	srv           *httptest.Server
	store         *db.DB
	bus           *eventbus.Bus
	bridge        *serverMockBridge
	eng           *engine.Engine
	adminToken    string
	operatorToken string
	readerToken   string
}

func setupTestServer(t *testing.T, cfg config.RuntimeConfig, createKeys bool) *testEnv {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	bus := eventbus.New()
	bridge := newServerMockBridge()

	if cfg.DefaultMaxConcurrency == 0 {
		cfg.DefaultMaxConcurrency = 2
	}
	if cfg.DefaultPollIntervalMs == 0 {
		cfg.DefaultPollIntervalMs = 60000
	}
	if cfg.WebDistDir == "" {
		cfg.WebDistDir = filepath.Join(t.TempDir(), "nonexistent-web-dist")
	}

	eng := engine.New(store, bridge, bus, cfg)
	env := &testEnv{store: store, bus: bus, bridge: bridge, eng: eng}

	if createKeys {
		admin, _ := store.CreateAPIKey("test-admin", types.APIKeyRoleAdmin)
		op, _ := store.CreateAPIKey("test-operator", types.APIKeyRoleOperator)
		reader, _ := store.CreateAPIKey("test-reader", types.APIKeyRoleReader)
		env.adminToken = admin.PlaintextToken
		env.operatorToken = op.PlaintextToken
		env.readerToken = reader.PlaintextToken
	}

	h := NewHandler(cfg, store, bus, bridge, eng)
	env.srv = httptest.NewServer(h)
	eng.SetFactoryBaseURL(env.srv.URL)

	t.Cleanup(func() {
		env.srv.Close()
		eng.Stop()
		bus.Close()
		_ = store.Close()
	})
	return env
}

func doReq(t *testing.T, method, url, token string, body any, extraHeaders map[string]string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			rdr = strings.NewReader(v)
		case []byte:
			rdr = bytes.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			rdr = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestFullFactoryAPIAuthRBACHMACAndMCPParity(t *testing.T) {
	env := setupTestServer(t, config.RuntimeConfig{
		RequireAuth:                 true,
		AllowLocalhostUIWithoutAuth: false,
	}, true)
	base := env.srv.URL

	// 1. Public /health & /api/health
	for _, p := range []string{"/health", "/api/health"} {
		resp, data := doReq(t, http.MethodGet, base+p, "", nil, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("%s expected 200, got %d", p, resp.StatusCode)
		}
		var h types.HealthResponse
		_ = json.Unmarshal(data, &h)
		if !h.OK || h.Service != "t3-software-factory" || h.Version != "0.1.0" {
			t.Fatalf("unexpected health response: %+v", h)
		}
	}

	// 2. CORS preflight OPTIONS works without auth & echoes Origin
	optResp, _ := doReq(t, http.MethodOptions, base+"/api/blueprints", "", nil, map[string]string{
		"Origin": "http://localhost:5173",
	})
	if optResp.StatusCode != http.StatusNoContent {
		t.Fatalf("OPTIONS expected 204, got %d", optResp.StatusCode)
	}
	if optResp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("expected echoed Origin, got %q", optResp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 3. Unauthenticated API call rejected 401
	unauth, _ := doReq(t, http.MethodGet, base+"/api/blueprints", "", nil, nil)
	if unauth.StatusCode != 401 {
		t.Fatalf("expected 401 unauth, got %d", unauth.StatusCode)
	}

	// Invalid Bearer rejected 401
	badKey, _ := doReq(t, http.MethodGet, base+"/api/blueprints", "t3f_bogus", nil, nil)
	if badKey.StatusCode != 401 {
		t.Fatalf("expected 401 invalid key, got %d", badKey.StatusCode)
	}

	// 4. Reader can read blueprints (5 built-ins) and invoke read-only MCP, cannot mutate REST or MCP
	bpResp, bpBody := doReq(t, http.MethodGet, base+"/api/blueprints", env.readerToken, nil, nil)
	if bpResp.StatusCode != 200 {
		t.Fatalf("reader GET blueprints expected 200, got %d", bpResp.StatusCode)
	}
	var bps types.BlueprintsResponse
	_ = json.Unmarshal(bpBody, &bps)
	if len(bps.Blueprints) < 5 {
		t.Fatalf("expected >=5 built-in blueprints, got %d", len(bps.Blueprints))
	}

	readerWrite, _ := doReq(t, http.MethodPost, base+"/api/schedules", env.readerToken, map[string]any{
		"backend": "factory",
		"title":   "Blocked",
		"prompt":  "Test",
		"trigger": map[string]any{"type": "cron", "expression": "0 7 * * *"},
	}, nil)
	if readerWrite.StatusCode != 403 {
		t.Fatalf("reader POST schedule expected 403, got %d", readerWrite.StatusCode)
	}

	readerMCPRO, _ := doReq(t, http.MethodPost, base+"/mcp", env.readerToken, map[string]any{
		"jsonrpc": "2.0",
		"id":      76,
		"method":  "tools/call",
		"params":  map[string]any{"name": "factory_blueprints_list", "arguments": map[string]any{}},
	}, nil)
	if readerMCPRO.StatusCode != 200 {
		t.Fatalf("reader read-only MCP expected 200, got %d", readerMCPRO.StatusCode)
	}

	readerMCPWrite, readerMCPBody := doReq(t, http.MethodPost, base+"/mcp", env.readerToken, map[string]any{
		"jsonrpc": "2.0",
		"id":      77,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "factory_schedule_create",
			"arguments": map[string]any{"title": "Denied", "repo": "x", "prompt": "y", "triggerType": "webhook"},
		},
	}, nil)
	if readerMCPWrite.StatusCode != 403 || !strings.Contains(string(readerMCPBody), `-32003`) {
		t.Fatalf("reader mutating MCP expected 403 -32003, got %d %s", readerMCPWrite.StatusCode, string(readerMCPBody))
	}

	// 5. Operator cannot access admin-only routes (/api/keys POST, /api/config PATCH, /api/t3/oauth/*)
	opKeyResp, _ := doReq(t, http.MethodPost, base+"/api/keys", env.operatorToken, map[string]any{"label": "escalate", "role": "admin"}, nil)
	if opKeyResp.StatusCode != 403 {
		t.Fatalf("operator POST /api/keys expected 403, got %d", opKeyResp.StatusCode)
	}
	opCfgResp, _ := doReq(t, http.MethodPatch, base+"/api/config", env.operatorToken, map[string]any{"maxConcurrency": 8}, nil)
	if opCfgResp.StatusCode != 403 {
		t.Fatalf("operator PATCH /api/config expected 403, got %d", opCfgResp.StatusCode)
	}
	opOAuthResp, _ := doReq(t, http.MethodPost, base+"/api/t3/oauth/start", env.operatorToken, map[string]any{}, nil)
	if opOAuthResp.StatusCode != 403 {
		t.Fatalf("operator POST /api/t3/oauth/start expected 403, got %d", opOAuthResp.StatusCode)
	}

	// Admin CAN mint & revoke keys, update config, and start/disconnect OAuth
	adminKeyResp, adminKeyBody := doReq(t, http.MethodPost, base+"/api/keys", env.adminToken, map[string]any{"label": "secondary", "role": "reader"}, nil)
	if adminKeyResp.StatusCode != 201 {
		t.Fatalf("admin POST /api/keys expected 201, got %d", adminKeyResp.StatusCode)
	}
	var createdKey types.CreateAPIKeyResponse
	_ = json.Unmarshal(adminKeyBody, &createdKey)

	revResp, _ := doReq(t, http.MethodDelete, base+"/api/keys/"+createdKey.Key.ID, env.adminToken, nil, nil)
	if revResp.StatusCode != 200 {
		t.Fatalf("admin revoke key expected 200, got %d", revResp.StatusCode)
	}
	revUse, _ := doReq(t, http.MethodGet, base+"/api/blueprints", createdKey.PlaintextToken, nil, nil)
	if revUse.StatusCode != 401 {
		t.Fatalf("revoked key expected 401, got %d", revUse.StatusCode)
	}

	// 6. Operator creates webhook schedule and verifies raw-body HMAC (401 on bad/missing, 202 on valid)
	whResp, whBody := doReq(t, http.MethodPost, base+"/api/schedules", env.operatorToken, map[string]any{
		"backend":  "factory",
		"title":    "PR Webhook Trigger",
		"repoName": "demo-repo",
		"prompt":   "Inspect incoming PR webhook",
		"trigger":  map[string]any{"type": "webhook"},
	}, nil)
	if whResp.StatusCode != 201 {
		t.Fatalf("create webhook schedule expected 201, got %d %s", whResp.StatusCode, string(whBody))
	}
	var whData types.CreateScheduleResponse
	_ = json.Unmarshal(whBody, &whData)
	if whData.WebhookSecret == "" || !strings.Contains(types.DerefStr(whData.Schedule.WebhookURL), "/api/webhooks/"+whData.Schedule.ID) {
		t.Fatalf("unexpected webhook schedule response: %+v", whData)
	}

	// GET /api/schedules must NEVER leak webhookSecret
	listSchedResp, listSchedBody := doReq(t, http.MethodGet, base+"/api/schedules", env.readerToken, nil, nil)
	if listSchedResp.StatusCode != 200 || strings.Contains(string(listSchedBody), whData.WebhookSecret) {
		t.Fatalf("GET /api/schedules failed or leaked secret: %d", listSchedResp.StatusCode)
	}

	// Unsigned webhook -> 401
	badWH, _ := doReq(t, http.MethodPost, base+"/api/webhooks/"+whData.Schedule.ID, "", `{"event":"opened"}`, nil)
	if badWH.StatusCode != 401 {
		t.Fatalf("unsigned webhook expected 401, got %d", badWH.StatusCode)
	}

	// Valid HMAC-SHA256 via X-Factory-Signature-256 -> 202
	rawPayload := `{"event":"opened","pr":42}`
	mac := hmac.New(sha256.New, []byte(whData.WebhookSecret))
	mac.Write([]byte(rawPayload))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	goodWH, goodWHBody := doReq(t, http.MethodPost, base+"/api/webhooks/"+whData.Schedule.ID, "", rawPayload, map[string]string{
		"X-Factory-Signature-256": sig,
	})
	if goodWH.StatusCode != 202 {
		t.Fatalf("valid HMAC webhook expected 202, got %d %s", goodWH.StatusCode, string(goodWHBody))
	}
	var whTrig types.WebhookTriggerResponse
	_ = json.Unmarshal(goodWHBody, &whTrig)
	if !whTrig.OK || !strings.HasPrefix(whTrig.JobID, "job_") {
		t.Fatalf("unexpected webhook trigger body: %+v", whTrig)
	}

	// Valid HMAC via GitHub fallback header X-Hub-Signature-256 -> 202
	hubWH, _ := doReq(t, http.MethodPost, base+"/api/webhooks/"+whData.Schedule.ID, "", rawPayload, map[string]string{
		"X-Hub-Signature-256": sig,
	})
	if hubWH.StatusCode != 202 {
		t.Fatalf("X-Hub-Signature-256 webhook expected 202, got %d", hubWH.StatusCode)
	}

	// 7. Blueprints: reject deleting built-in with 400; create & delete custom blueprint
	delBuiltin, _ := doReq(t, http.MethodDelete, base+"/api/blueprints/feature-to-pr", env.operatorToken, nil, nil)
	if delBuiltin.StatusCode != 400 {
		t.Fatalf("deleting built-in blueprint expected 400, got %d", delBuiltin.StatusCode)
	}
	bpCreate, bpCreateBody := doReq(t, http.MethodPost, base+"/api/blueprints", env.operatorToken, map[string]any{
		"name":        "Custom Check",
		"description": "Custom pipeline",
		"stages": []map[string]any{
			{"id": "s1", "name": "Run", "description": "Run", "promptTemplate": "{{task}}"},
		},
	}, nil)
	if bpCreate.StatusCode != 201 {
		t.Fatalf("create custom blueprint expected 201, got %d %s", bpCreate.StatusCode, string(bpCreateBody))
	}
	var createdBP types.BlueprintResponse
	_ = json.Unmarshal(bpCreateBody, &createdBP)
	delCustom, _ := doReq(t, http.MethodDelete, base+"/api/blueprints/"+createdBP.Blueprint.ID, env.operatorToken, nil, nil)
	if delCustom.StatusCode != 200 {
		t.Fatalf("delete custom blueprint expected 200, got %d", delCustom.StatusCode)
	}

	// 8. Stateless /mcp initialize, tools/list, tools/call + 405 on GET
	mcpGet, _ := doReq(t, http.MethodGet, base+"/mcp", env.operatorToken, nil, nil)
	if mcpGet.StatusCode != 405 {
		t.Fatalf("GET /mcp expected 405, got %d", mcpGet.StatusCode)
	}
	mcpInit, mcpInitBody := doReq(t, http.MethodPost, base+"/mcp", env.operatorToken, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": "2025-03-26"},
	}, nil)
	if mcpInit.StatusCode != 200 || !strings.Contains(string(mcpInitBody), `"t3-software-factory"`) {
		t.Fatalf("POST /mcp initialize failed: %d %s", mcpInit.StatusCode, string(mcpInitBody))
	}
	mcpTools, mcpToolsBody := doReq(t, http.MethodPost, base+"/mcp", env.operatorToken, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
		"params":  map[string]any{},
	}, nil)
	if mcpTools.StatusCode != 200 || !strings.Contains(string(mcpToolsBody), `"factory_dispatch_job"`) {
		t.Fatalf("POST /mcp tools/list failed: %d %s", mcpTools.StatusCode, string(mcpToolsBody))
	}
}

func TestLoopbackBypassAndAntiSpoofing(t *testing.T) {
	// Case A: requireAuth=false, allowLocalhostUiWithoutAuth=true
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()
	bus := eventbus.New()
	defer bus.Close()
	bridge := newServerMockBridge()
	cfg := config.RuntimeConfig{
		FactoryBaseURL:              "http://127.0.0.1:4377",
		RequireAuth:                 false,
		AllowLocalhostUIWithoutAuth: true,
		WebDistDir:                  filepath.Join(t.TempDir(), "none"),
	}
	eng := engine.New(store, bridge, bus, cfg)
	defer eng.Stop()
	h := NewHandler(cfg, store, bus, bridge, eng)

	runProbe := func(remoteAddr, host, path string, headers map[string]string) int {
		req := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		req.RemoteAddr = remoteAddr
		req.Host = host
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := runProbe("127.0.0.1:54321", "localhost:4377", "/api/blueprints", nil); code != 200 {
		t.Fatalf("genuine loopback expected 200, got %d", code)
	}
	if code := runProbe("[::1]:54321", "[::1]:4377", "/api/blueprints", nil); code != 200 {
		t.Fatalf("IPv6 loopback expected 200, got %d", code)
	}
	for _, hdr := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"} {
		if code := runProbe("127.0.0.1:54321", "localhost:4377", "/api/blueprints", map[string]string{hdr: "1.2.3.4"}); code != 401 {
			t.Fatalf("spoofed header %s must reject with 401, got %d", hdr, code)
		}
	}
	if code := runProbe("192.0.2.10:54321", "localhost:4377", "/api/blueprints", nil); code != 401 {
		t.Fatalf("non-loopback RemoteAddr must reject 401, got %d", code)
	}
	if code := runProbe("127.0.0.1:54321", "evil.example.com", "/api/blueprints", nil); code != 401 {
		t.Fatalf("non-loopback Host must reject 401, got %d", code)
	}

	// Case B: requireAuth=true, allowLocalhostUiWithoutAuth=true -> allowed on /api/* ONLY while 0 active keys exist
	cfg.RequireAuth = true
	h2 := NewHandler(cfg, store, bus, bridge, eng)

	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4377/api/blueprints", nil)
	req1.RemoteAddr = "127.0.0.1:1234"
	req1.Host = "127.0.0.1:4377"
	rec1 := httptest.NewRecorder()
	h2.ServeHTTP(rec1, req1)
	if rec1.Code != 200 {
		t.Fatalf("bootstrap loopback /api/* with 0 keys expected 200, got %d", rec1.Code)
	}

	// /mcp is NOT bypassed under the !HasActiveAPIKeys rule
	reqMCP := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4377/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	reqMCP.RemoteAddr = "127.0.0.1:1234"
	reqMCP.Host = "127.0.0.1:4377"
	recMCP := httptest.NewRecorder()
	h2.ServeHTTP(recMCP, reqMCP)
	if recMCP.Code != 401 {
		t.Fatalf("bootstrap loopback /mcp with requireAuth=true expected 401, got %d", recMCP.Code)
	}

	// Once an active API key exists, unauthenticated loopback /api/* must be rejected 401
	_, _ = store.CreateAPIKey("first", types.APIKeyRoleAdmin)
	rec2 := httptest.NewRecorder()
	h2.ServeHTTP(rec2, req1)
	if rec2.Code != 401 {
		t.Fatalf("loopback /api/* after key created expected 401, got %d", rec2.Code)
	}

	// Path normalization bypass attempts must never bypass auth
	for _, trick := range []string{"//api/keys", "/api/webhooks/../keys"} {
		reqTrick := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4377"+trick, nil)
		reqTrick.RemoteAddr = "127.0.0.1:1234"
		reqTrick.Host = "127.0.0.1:4377"
		recTrick := httptest.NewRecorder()
		h2.ServeHTTP(recTrick, reqTrick)
		if recTrick.Code != 401 {
			t.Fatalf("path trick %q expected 401, got %d", trick, recTrick.Code)
		}
	}
}

func TestAllRoutesOAuthWorkflowsJobsThreadsAndSchedules(t *testing.T) {
	env := setupTestServer(t, config.RuntimeConfig{
		RequireAuth:                 true,
		AllowLocalhostUIWithoutAuth: false,
	}, true)
	base := env.srv.URL

	// Status & Overview & Config & Events
	resp, _ := doReq(t, http.MethodGet, base+"/api/status?refresh=1", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/status: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/overview", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/overview: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPatch, base+"/api/config", env.adminToken, map[string]any{"maxConcurrency": 6}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("PATCH /api/config: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/events?limit=10", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/events: %d", resp.StatusCode)
	}

	// OAuth Start (with X-Forwarded-Host -> uses factoryBaseUrl), Callback (error, missing, XSS-escaped error, success), Disconnect
	resp, _ = doReq(t, http.MethodPost, base+"/api/t3/oauth/start", env.adminToken, map[string]any{"t3BaseUrl": "http://127.0.0.1:3773"}, map[string]string{
		"X-Forwarded-Host": "factory.example.com",
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/t3/oauth/start: %d", resp.StatusCode)
	}
	if !strings.HasPrefix(env.bridge.lastRedirectURI, base+"/api/t3/oauth/callback") {
		t.Fatalf("expected X-Forwarded-Host to use factoryBaseUrl, got %q", env.bridge.lastRedirectURI)
	}

	cbErr, cbErrBody := doReq(t, http.MethodGet, base+"/api/t3/oauth/callback?error=access_denied", "", nil, nil)
	if cbErr.StatusCode != 400 || !strings.Contains(string(cbErrBody), "access_denied") {
		t.Fatalf("OAuth error callback expected 400 HTML, got %d", cbErr.StatusCode)
	}
	cbMissing, _ := doReq(t, http.MethodGet, base+"/api/t3/oauth/callback", "", nil, nil)
	if cbMissing.StatusCode != 400 {
		t.Fatalf("OAuth missing params expected 400, got %d", cbMissing.StatusCode)
	}
	cbXSS, cbXSSBody := doReq(t, http.MethodGet, base+"/api/t3/oauth/callback?code=bad&state=s", "", nil, nil)
	if cbXSS.StatusCode != 400 || strings.Contains(string(cbXSSBody), "<script>alert(1)</script>") {
		t.Fatalf("OAuth callback must HTML-escape errors, got %d %s", cbXSS.StatusCode, string(cbXSSBody))
	}
	cbOK, cbOKBody := doReq(t, http.MethodGet, base+"/api/t3/oauth/callback?code=good&state=s", "", nil, nil)
	if cbOK.StatusCode != 200 || !strings.Contains(string(cbOKBody), `href="/?view=connect"`) || !strings.Contains(string(cbOKBody), `window.location.href = "/?view=connect"`) {
		t.Fatalf("OAuth success callback missing redirect/link: %d %s", cbOK.StatusCode, string(cbOKBody))
	}
	disc, _ := doReq(t, http.MethodPost, base+"/api/t3/oauth/disconnect", env.adminToken, nil, nil)
	if disc.StatusCode != 200 {
		t.Fatalf("POST /api/t3/oauth/disconnect: %d", disc.StatusCode)
	}

	// Repos, Capabilities, Environments
	resp, _ = doReq(t, http.MethodGet, base+"/api/repos", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/repos: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/repos", env.operatorToken, map[string]any{"title": "repo2", "workspaceRoot": "/repos/2"}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/repos: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/repos/clone", env.operatorToken, map[string]any{"destinationPath": "/repos/cloned", "repository": "o/r"}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/repos/clone: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/capabilities?refresh=1", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/capabilities: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/environments", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/environments: %d", resp.StatusCode)
	}

	// Jobs lifecycle: create, sweep, list, get, logs, send, cancel, retry
	jCreate, jCreateBody := doReq(t, http.MethodPost, base+"/api/jobs", env.operatorToken, map[string]any{
		"repoId": "proj_demo",
		"prompt": "Fix bug",
	}, nil)
	if jCreate.StatusCode != 201 {
		t.Fatalf("POST /api/jobs: %d %s", jCreate.StatusCode, string(jCreateBody))
	}
	var jResp types.JobResponse
	_ = json.Unmarshal(jCreateBody, &jResp)
	jobID := jResp.Job.ID

	// Wait briefly for async kick or invoke TickJobs so job has a thread
	env.eng.TickJobs(context.Background())

	resp, _ = doReq(t, http.MethodGet, base+"/api/jobs?status=running,queued&limit=10", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/jobs: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/jobs/"+jobID, env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/jobs/:id: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/jobs/nonexistent", env.readerToken, nil, nil)
	if resp.StatusCode != 404 {
		t.Fatalf("GET /api/jobs/nonexistent expected 404, got %d", resp.StatusCode)
	}
	resp, logsBody := doReq(t, http.MethodGet, base+"/api/jobs/"+jobID+"/logs", env.readerToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(logsBody), `"recentRuns":[]`) {
		t.Fatalf("GET /api/jobs/:id/logs: %d %s", resp.StatusCode, string(logsBody))
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/jobs/"+jobID+"/send", env.operatorToken, map[string]any{"message": "continue"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/jobs/:id/send: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/jobs/"+jobID+"/cancel", env.operatorToken, map[string]any{"reason": "stop"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/jobs/:id/cancel: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/jobs/"+jobID+"/retry", env.operatorToken, nil, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/jobs/:id/retry: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/jobs/sweep", env.operatorToken, map[string]any{
		"repoIds": []string{"proj_demo"},
		"prompt":  "Sweep test",
	}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/jobs/sweep: %d", resp.StatusCode)
	}

	// Threads endpoints
	resp, _ = doReq(t, http.MethodGet, base+"/api/threads?limit=10", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/threads: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodGet, base+"/api/threads/thr_1?view=messages", env.readerToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/threads/:id: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/threads/thr_1/send", env.operatorToken, map[string]any{"message": "hello"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/threads/:id/send: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/threads/thr_1/interrupt", env.operatorToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/threads/:id/interrupt: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/threads/thr_1/organize", env.operatorToken, map[string]any{"action": "settle"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/threads/:id/organize: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/threads/thr_1/organize", env.operatorToken, map[string]any{"action": "bogus"}, nil)
	if resp.StatusCode != 400 {
		t.Fatalf("invalid organize action expected 400, got %d", resp.StatusCode)
	}

	// Workflows graceful degradation when bridge returns error!
	env.bridge.mu.Lock()
	env.bridge.workflowsErr = errors.New("t3 binary not found")
	env.bridge.mu.Unlock()
	wfResp, wfBody := doReq(t, http.MethodGet, base+"/api/workflows", env.readerToken, nil, nil)
	if wfResp.StatusCode != 200 {
		t.Fatalf("GET /api/workflows must degrade gracefully with 200, got %d", wfResp.StatusCode)
	}
	var wfData types.WorkflowsResponse
	_ = json.Unmarshal(wfBody, &wfData)
	if wfData.Enabled || wfData.Runs == nil || wfData.Questions == nil || !strings.Contains(wfData.Message, "t3 binary not found") {
		t.Fatalf("unexpected degraded workflows response: %+v", wfData)
	}

	resp, _ = doReq(t, http.MethodPost, base+"/api/workflows/start", env.operatorToken, map[string]any{"workflow": "release", "key": "r1"}, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/workflows/start: %d", resp.StatusCode)
	}
	resp, _ = doReq(t, http.MethodPost, base+"/api/workflows/signal", env.operatorToken, map[string]any{"runId": "run_1", "wait": "ok", "value": true}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/workflows/signal: %d", resp.StatusCode)
	}

	// Unmatched /api/* returns JSON 404
	notFound, nfBody := doReq(t, http.MethodGet, base+"/api/does-not-exist", env.readerToken, nil, nil)
	if notFound.StatusCode != 404 || !strings.Contains(string(nfBody), `"Not found"`) {
		t.Fatalf("unmatched /api/* expected 404 JSON, got %d %s", notFound.StatusCode, string(nfBody))
	}
}

func TestSSEEventStreamNamedEvents(t *testing.T) {
	env := setupTestServer(t, config.RuntimeConfig{
		RequireAuth:                 false,
		AllowLocalhostUIWithoutAuth: true,
	}, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.srv.URL+"/api/events/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE status/header: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	scanner := bufio.NewScanner(resp.Body)
	readEvent := func() (string, string) {
		t.Helper()
		var evName, evData string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if evName != "" || evData != "" {
					return evName, evData
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				evName = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				evData = strings.TrimPrefix(line, "data: ")
			}
		}
		t.Fatalf("SSE stream ended before event arrived (err=%v)", scanner.Err())
		return "", ""
	}

	// First frame must be connected
	ev, data := readEvent()
	if ev != "connected" || !strings.Contains(data, `"ts"`) {
		t.Fatalf("expected connected event, got %q %q", ev, data)
	}

	// Emit job, schedule, event, heartbeat packets on the bus
	env.bus.Emit(eventbus.NewJobPacket(types.FactoryJob{ID: "job_sse", Title: "SSE Job", Status: types.JobStatusQueued, Stages: []types.FactoryJobStageRun{}}))
	env.bus.Emit(eventbus.NewSchedulePacket(types.UnifiedSchedule{ID: "sched_sse", Backend: types.ScheduleBackendFactory, Title: "SSE Sched"}))
	env.bus.Emit(eventbus.NewEventPacket(types.FactoryEvent{ID: 1, Type: "test", Severity: types.EventSeverityInfo, Title: "Hello"}))
	env.bus.Emit(eventbus.NewHeartbeatPacket(types.NowISO()))

	for _, want := range []string{"job", "schedule", "event", "heartbeat"} {
		gotEv, _ := readEvent()
		if gotEv != want {
			t.Fatalf("expected SSE event %q, got %q", want, gotEv)
		}
	}

	cancel()
}

func TestSPAStaticFallbackAndPathTraversalProtection(t *testing.T) {
	parentDir := t.TempDir()
	secretFile := filepath.Join(parentDir, "secret.txt")
	_ = os.WriteFile(secretFile, []byte("TOP-SECRET"), 0o600)

	webDir := filepath.Join(parentDir, "web")
	_ = os.MkdirAll(filepath.Join(webDir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>SPA-INDEX</html>"), 0o644)
	_ = os.WriteFile(filepath.Join(webDir, "assets", "app.js"), []byte("console.log('ok');"), 0o644)
	_ = os.Symlink(secretFile, filepath.Join(webDir, "escape.txt"))

	env := setupTestServer(t, config.RuntimeConfig{
		RequireAuth:                 false,
		AllowLocalhostUIWithoutAuth: true,
		WebDistDir:                  webDir,
	}, false)

	// Static JS asset with exact MIME type
	jsResp, jsBody := doReq(t, http.MethodGet, env.srv.URL+"/assets/app.js", "", nil, nil)
	if jsResp.StatusCode != 200 || !strings.Contains(jsResp.Header.Get("Content-Type"), "text/javascript") || string(jsBody) != "console.log('ok');" {
		t.Fatalf("unexpected static JS response: %d %q %q", jsResp.StatusCode, jsResp.Header.Get("Content-Type"), string(jsBody))
	}

	// SPA client route falls back to index.html
	spaResp, spaBody := doReq(t, http.MethodGet, env.srv.URL+"/jobs/job_123", "", nil, nil)
	if spaResp.StatusCode != 200 || string(spaBody) != "<html>SPA-INDEX</html>" {
		t.Fatalf("SPA fallback expected index.html, got %d %q", spaResp.StatusCode, string(spaBody))
	}

	// Symlink escaping web root must NEVER serve secret.txt
	symResp, symBody := doReq(t, http.MethodGet, env.srv.URL+"/escape.txt", "", nil, nil)
	if strings.Contains(string(symBody), "TOP-SECRET") || symResp.StatusCode != 200 {
		t.Fatalf("symlink traversal must fall back to index.html, got %d %q", symResp.StatusCode, string(symBody))
	}

	// Encoded dot-dot traversal must NEVER serve secret.txt
	travResp, travBody := doReq(t, http.MethodGet, env.srv.URL+"/..%2fsecret.txt", "", nil, nil)
	if strings.Contains(string(travBody), "TOP-SECRET") {
		t.Fatalf("path traversal leaked secret! status=%d body=%q", travResp.StatusCode, string(travBody))
	}

	// Unbuilt Vite source root (has src/main.tsx alongside index.html) must be rejected
	viteSrcDir := filepath.Join(parentDir, "vite-src")
	_ = os.MkdirAll(filepath.Join(viteSrcDir, "src"), 0o755)
	_ = os.WriteFile(filepath.Join(viteSrcDir, "index.html"), []byte(`<script type="module" src="/src/main.tsx"></script>`), 0o644)
	_ = os.WriteFile(filepath.Join(viteSrcDir, "src", "main.tsx"), []byte("export {}"), 0o644)
	if resolved := resolveWebDistDir(viteSrcDir); resolved != "" {
		t.Fatalf("expected unbuilt Vite source dir to be rejected, got %q", resolved)
	}

	// Missing web dir fallback: GET / returns 200 text/plain
	envNoWeb := setupTestServer(t, config.RuntimeConfig{
		RequireAuth:                 false,
		AllowLocalhostUIWithoutAuth: true,
		WebDistDir:                  filepath.Join(parentDir, "missing"),
	}, false)
	rootResp, rootBody := doReq(t, http.MethodGet, envNoWeb.srv.URL+"/", "", nil, nil)
	if rootResp.StatusCode != 200 || !strings.Contains(rootResp.Header.Get("Content-Type"), "text/plain") || !strings.Contains(string(rootBody), "T3 Software Factory") {
		t.Fatalf("no-web-dir fallback failed: %d %q %q", rootResp.StatusCode, rootResp.Header.Get("Content-Type"), string(rootBody))
	}
}

func TestListenAndServeBootstrapAndGracefulShutdown(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	bus := eventbus.New()
	defer bus.Close()
	bridge := newServerMockBridge()

	cfg := config.RuntimeConfig{
		Host:                        "127.0.0.1",
		Port:                        0,
		FactoryHome:                 t.TempDir(),
		FactoryBaseURL:              "http://127.0.0.1:0",
		DefaultMaxConcurrency:       2,
		DefaultSerializePerRepo:     true,
		DefaultPollIntervalMs:       60000,
		RequireAuth:                 true,
		AllowLocalhostUIWithoutAuth: false,
		BootstrapAdminKey:           "t3f_test_bootstrap_key_1234567890",
		WebDistDir:                  filepath.Join(t.TempDir(), "none"),
	}
	eng := engine.New(store, bridge, bus, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- ListenAndServe(ctx, cfg, store, bus, bridge, eng)
	}()

	// Wait for bootstrap key to be imported and server to bind
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !strings.HasSuffix(eng.FactoryBaseURL(), ":0") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	baseURL := eng.FactoryBaseURL()
	if strings.HasSuffix(baseURL, ":0") {
		cancel()
		t.Fatalf("ListenAndServe did not bind port in time")
	}

	// Verify imported bootstrap key works over HTTP
	resp, _ := doReq(t, http.MethodGet, baseURL+"/api/blueprints", cfg.BootstrapAdminKey, nil, nil)
	if resp.StatusCode != 200 {
		cancel()
		t.Fatalf("expected 200 using bootstrap admin key, got %d", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("ListenAndServe returned error on graceful shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("ListenAndServe did not exit on ctx cancel")
	}
}

func TestHardenedCORSSecurityHeadersCacheControlAndRecovery(t *testing.T) {
	webDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(webDir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>ok</html>"), 0o644)
	_ = os.WriteFile(filepath.Join(webDir, "assets", "app-abc123.js"), []byte("console.log(1);"), 0o644)

	env := setupTestServer(t, config.RuntimeConfig{
		Host:                        "127.0.0.1",
		Port:                        4377,
		FactoryBaseURL:              "https://factory.internal.example",
		RequireAuth:                 true,
		AllowLocalhostUIWithoutAuth: false,
		WebDistDir:                  webDir,
	}, true)

	// 1. Security headers present on responses
	resp, _ := doReq(t, http.MethodGet, env.srv.URL+"/health", "", nil, nil)
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff")
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing X-Frame-Options: DENY")
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing Referrer-Policy: no-referrer")
	}

	// 2. Untrusted third-party CORS Origin is blocked (403 on OPTIONS, no ACAO on GET)
	evilPreflight, _ := doReq(t, http.MethodOptions, env.srv.URL+"/api/jobs", "", nil, map[string]string{
		"Origin": "https://evil.example",
	})
	if evilPreflight.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted CORS preflight, got %d", evilPreflight.StatusCode)
	}
	if evilPreflight.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("must not reflect untrusted Origin, got %q", evilPreflight.Header.Get("Access-Control-Allow-Origin"))
	}

	// 3. Configured FactoryBaseURL origin IS allowed
	trustedPreflight, _ := doReq(t, http.MethodOptions, env.srv.URL+"/api/jobs", "", nil, map[string]string{
		"Origin": "https://factory.internal.example",
	})
	if trustedPreflight.StatusCode != http.StatusNoContent ||
		trustedPreflight.Header.Get("Access-Control-Allow-Origin") != "https://factory.internal.example" {
		t.Fatalf("expected FactoryBaseURL origin allowed, got status=%d acao=%q",
			trustedPreflight.StatusCode, trustedPreflight.Header.Get("Access-Control-Allow-Origin"))
	}

	// 4. Static Cache-Control: index.html -> no-cache, /assets/* -> immutable
	idxResp, _ := doReq(t, http.MethodGet, env.srv.URL+"/", "", nil, nil)
	if idxResp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected index.html Cache-Control=no-cache, got %q", idxResp.Header.Get("Cache-Control"))
	}
	assetResp, _ := doReq(t, http.MethodGet, env.srv.URL+"/assets/app-abc123.js", "", nil, nil)
	if !strings.Contains(assetResp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("expected hashed asset Cache-Control immutable, got %q", assetResp.Header.Get("Cache-Control"))
	}

	// 5. Panic recovery middleware catches panics cleanly with JSON 500 on /api/*
	panicHandler := withRecoveryAndSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/panic", nil)
	panicHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("expected recovered JSON 500, got code=%d body=%q", rec.Code, rec.Body.String())
	}

	// 6. requestOrigin respects X-Forwarded-Proto: https
	fwdReq := httptest.NewRequest(http.MethodGet, "/api/t3/oauth/start", nil)
	fwdReq.Host = "factory.tailnet.ts.net"
	fwdReq.Header.Set("X-Forwarded-Proto", "https")
	if got := requestOrigin(fwdReq, "http://127.0.0.1:4377"); got != "https://factory.tailnet.ts.net" {
		t.Fatalf("expected https forwarded origin, got %q", got)
	}

	// 7. OAuth callback HTML uses Hallmark palette & dark mode support (no legacy warm beige)
	okHTML := oauthResultHTML(true, "Connected")
	if strings.Contains(okHTML, "#b84a1f") || !strings.Contains(okHTML, "prefers-color-scheme: dark") {
		t.Fatalf("oauthResultHTML should use Hallmark palette with dark-mode support")
	}
}
