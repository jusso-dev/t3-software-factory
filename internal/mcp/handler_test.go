package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/engine"
	"github.com/jusso-dev/t3-software-factory/internal/eventbus"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

type mcpMockBridge struct {
	mu      sync.Mutex
	baseURL string
	repos   []types.RepoSummary
	threads []types.T3ThreadSummary
	details map[string]types.T3ThreadDetail
	nextTID int
}

var _ engine.T3Bridge = (*mcpMockBridge)(nil)

func newMCPMockBridge() *mcpMockBridge {
	return &mcpMockBridge{
		baseURL: "http://127.0.0.1:3773",
		repos: []types.RepoSummary{
			{ID: "proj_1", Title: "demo-repo", WorkspaceRoot: "/repos/demo", Source: types.RepoSourceMCP},
		},
		threads: []types.T3ThreadSummary{
			{ThreadID: "thr_existing", ProjectID: types.StrPtr("proj_1"), Title: "Existing", Status: "running"},
		},
		details: map[string]types.T3ThreadDetail{
			"thr_existing": {
				Thread: types.T3ThreadSummary{ThreadID: "thr_existing", Title: "Existing", Status: "running"},
				Messages: []types.T3ThreadMessage{
					{ID: types.StrPtr("m1"), Role: "assistant", Text: "Hello from T3"},
				},
				RecentRuns: []map[string]any{},
				Source:     types.ThreadDetailSourceMCP,
			},
		},
	}
}

func (m *mcpMockBridge) GetT3BaseURL() string { return m.baseURL }
func (m *mcpMockBridge) SetT3BaseURL(u string) {
	m.mu.Lock()
	m.baseURL = u
	m.mu.Unlock()
}
func (m *mcpMockBridge) GetConnectionStatus(_ context.Context, _ bool) (types.T3ConnectionStatus, error) {
	return types.T3ConnectionStatus{
		Mode:          types.T3ModeMCP,
		T3BaseURL:     m.baseURL,
		MCPURL:        m.baseURL + "/mcp",
		MCPConnected:  true,
		MCPToolCount:  24,
		LastCheckedAt: types.NowISO(),
	}, nil
}
func (m *mcpMockBridge) StartOAuth(_ context.Context, _, _ string) (types.OAuthStartResponse, error) {
	return types.OAuthStartResponse{}, nil
}
func (m *mcpMockBridge) CompleteOAuthCallback(_ context.Context, _, _ string) (types.StoredT3OAuth, error) {
	return types.StoredT3OAuth{}, nil
}
func (m *mcpMockBridge) DisconnectOAuth(_ context.Context) error { return nil }
func (m *mcpMockBridge) ListRepos(_ context.Context, _ string) ([]types.RepoSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]types.RepoSummary{}, m.repos...), nil
}
func (m *mcpMockBridge) RegisterRepo(_ context.Context, req types.RegisterRepoRequest) (types.RepoSummary, error) {
	r := types.RepoSummary{ID: "proj_reg", Title: req.Title, WorkspaceRoot: req.WorkspaceRoot, Source: types.RepoSourceMCP}
	m.mu.Lock()
	m.repos = append(m.repos, r)
	m.mu.Unlock()
	return r, nil
}
func (m *mcpMockBridge) CloneAndRegisterRepo(_ context.Context, req types.CloneRepoRequest) (types.RepoSummary, error) {
	return types.RepoSummary{ID: "proj_clone", Title: req.Title, WorkspaceRoot: req.DestinationPath, Source: types.RepoSourceMCP}, nil
}
func (m *mcpMockBridge) ListThreads(_ context.Context, _ string, _ []string, _ int, _ string) ([]types.T3ThreadSummary, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]types.T3ThreadSummary{}, m.threads...), len(m.threads), nil
}
func (m *mcpMockBridge) ReadThread(_ context.Context, threadID, _ string, _ int, _ string) (types.T3ThreadDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.details[threadID]; ok {
		return d, nil
	}
	return types.T3ThreadDetail{
		Thread:     types.T3ThreadSummary{ThreadID: threadID, Status: "running"},
		Messages:   []types.T3ThreadMessage{{Role: "assistant", Text: "log line"}},
		RecentRuns: []map[string]any{},
		Source:     types.ThreadDetailSourceMCP,
	}, nil
}
func (m *mcpMockBridge) LaunchThread(_ context.Context, projectID, _, _, title, _, _, _, _, _ string, _ map[string]any, _ string) (string, string, string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextTID++
	tid := "thr_launched"
	link := m.baseURL + "/threads/" + tid
	m.details[tid] = types.T3ThreadDetail{
		Thread:     types.T3ThreadSummary{ThreadID: tid, Title: title, Link: types.StrPtr(link), Status: "running"},
		Messages:   []types.T3ThreadMessage{{Role: "assistant", Text: "working"}},
		RecentRuns: []map[string]any{},
		Source:     types.ThreadDetailSourceMCP,
	}
	return tid, link, "mcp", projectID, nil
}
func (m *mcpMockBridge) SendThreadMessage(_ context.Context, threadID, msg string, mode types.SendMode, _ bool, _ string) (map[string]any, error) {
	return map[string]any{"sent": true, "threadId": threadID, "mode": string(mode), "message": msg}, nil
}
func (m *mcpMockBridge) InterruptThread(_ context.Context, threadID, _, _ string) (map[string]any, error) {
	return map[string]any{"interrupted": threadID}, nil
}
func (m *mcpMockBridge) OrganizeThread(_ context.Context, threadID string, action types.OrganizeAction, _ string) (map[string]any, error) {
	return map[string]any{"threadId": threadID, "action": string(action)}, nil
}
func (m *mcpMockBridge) GetCapabilities(_ context.Context, _ bool) (types.CapabilitiesResponse, error) {
	return types.CapabilitiesResponse{
		Providers:    []types.ProviderCapabilitySummary{{ProviderInstanceID: "claude", DriverKind: "claude", DisplayName: "Claude", Models: []types.ProviderModelInfo{}, Constraints: []string{}}},
		Features:     map[string]any{"worktrees": true},
		Environments: []types.LinkedEnvironmentSummary{},
		Cached:       false,
	}, nil
}
func (m *mcpMockBridge) ListLinkedEnvironments(_ context.Context) ([]types.LinkedEnvironmentSummary, error) {
	return []types.LinkedEnvironmentSummary{{EnvironmentID: "env_1", Label: "Primary", Status: "online"}}, nil
}
func (m *mcpMockBridge) ListT3Schedules(_ context.Context, _ []types.RepoSummary, _ bool) ([]types.UnifiedSchedule, error) {
	return []types.UnifiedSchedule{}, nil
}
func (m *mcpMockBridge) CreateT3Schedule(_ context.Context, req types.CreateScheduleRequest, _ types.RepoSummary) (types.UnifiedSchedule, error) {
	return types.UnifiedSchedule{ID: "t3s_1", Backend: types.ScheduleBackendT3, Title: req.Title, Enabled: true, Prompt: req.Prompt, Trigger: req.Trigger}, nil
}
func (m *mcpMockBridge) DeleteT3Schedule(_ context.Context, _ string) (bool, error) { return true, nil }
func (m *mcpMockBridge) RunT3ScheduleNow(_ context.Context, id string) (map[string]any, error) {
	return map[string]any{"ran": id}, nil
}
func (m *mcpMockBridge) ListWorkflows(_ context.Context) (types.WorkflowsResponse, error) {
	return types.WorkflowsResponse{
		Enabled:   true,
		Runs:      []types.WorkflowRunSummary{{ID: "wf_1", Workflow: "deploy", Status: "running"}},
		Questions: []map[string]any{},
	}, nil
}
func (m *mcpMockBridge) StartWorkflow(_ context.Context, req types.StartWorkflowRequest) (map[string]any, error) {
	return map[string]any{"runId": "wf_started", "workflow": req.Workflow, "key": req.Key}, nil
}
func (m *mcpMockBridge) SignalWorkflow(_ context.Context, req types.SignalWorkflowRequest) (types.OKResponse, error) {
	return types.OKResponse{OK: true, Output: "signalled " + req.RunID}, nil
}

func newTestMCPHandler(t *testing.T) (*Handler, *engine.Engine, *db.DB) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	bridge := newMCPMockBridge()
	eng := engine.New(store, bridge, bus, config.RuntimeConfig{
		FactoryBaseURL:        "http://127.0.0.1:4377",
		DefaultMaxConcurrency: 4,
		DefaultPollIntervalMs: 60000,
	})
	t.Cleanup(eng.Stop)
	return NewHandler(eng, bridge, store), eng, store
}

func postRPC(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func callToolRPC(t *testing.T, h http.Handler, id int, name string, args map[string]any) (ToolCallResult, *rpcError) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      name,
			"arguments": args,
		},
	})
	rec := postRPC(t, h, string(payload))
	if rec.Code != http.StatusOK {
		t.Fatalf("tool %s expected HTTP 200, got %d: %s", name, rec.Code, rec.Body.String())
	}
	var resp struct {
		JSONRPC string         `json:"jsonrpc"`
		Result  ToolCallResult `json:"result"`
		Error   *rpcError      `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal tool %s resp: %v", name, err)
	}
	return resp.Result, resp.Error
}

func TestIsReadOnlyToolExact11AndTotal24(t *testing.T) {
	tools := AllToolDefinitions()
	if len(tools) != 24 {
		t.Fatalf("expected exactly 24 MCP tools, got %d", len(tools))
	}

	seen := make(map[string]bool)
	roCount := 0
	for _, tool := range tools {
		if seen[tool.Name] {
			t.Fatalf("duplicate tool definition %q", tool.Name)
		}
		seen[tool.Name] = true
		if IsReadOnlyTool(tool.Name) {
			roCount++
		}
		if tool.InputSchema["type"] != "object" {
			t.Fatalf("tool %q inputSchema type must be object", tool.Name)
		}
	}
	if roCount != 11 {
		t.Fatalf("expected exactly 11 read-only tools, got %d", roCount)
	}
	if IsReadOnlyTool("factory_dispatch_job") || IsReadOnlyTool("factory_schedule_create") || IsReadOnlyTool("unknown") {
		t.Fatalf("mutating/unknown tools must not be read-only")
	}
}

func TestStatelessProtocolAndErrors(t *testing.T) {
	h, _, _ := newTestMCPHandler(t)

	// Non-POST -> 405 with JSON-RPC error -32000
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPut} {
		req := httptest.NewRequest(method, "/mcp", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s expected 405, got %d", method, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"code":-32000`) {
			t.Fatalf("%s expected code -32000, got %s", method, rec.Body.String())
		}
	}

	// Stateless tools/list WITHOUT prior initialize or Mcp-Session-Id!
	listRec := postRPC(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if listRec.Code != http.StatusOK {
		t.Fatalf("tools/list status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Result struct {
			Tools []ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listResp.Result.Tools) != 24 {
		t.Fatalf("expected 24 tools in tools/list, got %d", len(listResp.Result.Tools))
	}

	// initialize
	initRec := postRPC(t, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if initRec.Code != http.StatusOK {
		t.Fatalf("initialize status=%d", initRec.Code)
	}
	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	_ = json.Unmarshal(initRec.Body.Bytes(), &initResp)
	if initResp.Result.ProtocolVersion != "2025-03-26" ||
		initResp.Result.ServerInfo.Name != "t3-software-factory" ||
		initResp.Result.ServerInfo.Version != "0.1.0" {
		t.Fatalf("unexpected initialize response: %+v", initResp)
	}

	// Notification (no id) -> 202 empty body
	notifRec := postRPC(t, h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if notifRec.Code != http.StatusAccepted || notifRec.Body.Len() != 0 {
		t.Fatalf("expected 202 empty body for notification, got %d %q", notifRec.Code, notifRec.Body.String())
	}

	// ping
	pingRec := postRPC(t, h, `{"jsonrpc":"2.0","id":"p1","method":"ping"}`)
	if pingRec.Code != http.StatusOK || !bytes.Contains(pingRec.Body.Bytes(), []byte(`"result":{}`)) {
		t.Fatalf("unexpected ping response: %d %s", pingRec.Code, pingRec.Body.String())
	}

	// Parse error -> 400 -32700
	badJSON := postRPC(t, h, `{invalid`)
	if badJSON.Code != http.StatusBadRequest || !strings.Contains(badJSON.Body.String(), `"code":-32700`) {
		t.Fatalf("expected 400 -32700, got %d %s", badJSON.Code, badJSON.Body.String())
	}

	// Unknown method -> -32601
	unkMethod := postRPC(t, h, `{"jsonrpc":"2.0","id":9,"method":"nonexistent/method"}`)
	if !strings.Contains(unkMethod.Body.String(), `"code":-32601`) {
		t.Fatalf("expected -32601, got %s", unkMethod.Body.String())
	}

	// Unknown tool -> -32602
	_, rpcErr := callToolRPC(t, h, 10, "factory_does_not_exist", map[string]any{})
	if rpcErr == nil || rpcErr.Code != -32602 {
		t.Fatalf("expected -32602 for unknown tool, got %+v", rpcErr)
	}
}

func TestAll24ToolsEndToEnd(t *testing.T) {
	h, eng, _ := newTestMCPHandler(t)

	mustCall := func(id int, name string, args map[string]any) map[string]any {
		t.Helper()
		res, rpcErr := callToolRPC(t, h, id, name, args)
		if rpcErr != nil {
			t.Fatalf("tool %s returned RPC error: %+v", name, rpcErr)
		}
		if res.IsError {
			t.Fatalf("tool %s returned isError=true: %s", name, res.Content[0].Text)
		}
		if len(res.Content) != 1 || res.Content[0].Type != "text" {
			t.Fatalf("tool %s unexpected content: %+v", name, res.Content)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].Text), &parsed); err != nil {
			t.Fatalf("tool %s output not valid JSON object: %v (%s)", name, err, res.Content[0].Text)
		}
		return parsed
	}

	// 1. factory_status
	st := mustCall(1, "factory_status", map[string]any{})
	if _, ok := st["connection"]; !ok {
		t.Fatalf("factory_status missing connection")
	}

	// 2. factory_repos_list
	repos := mustCall(2, "factory_repos_list", map[string]any{})
	if repos["count"].(float64) < 1 {
		t.Fatalf("expected >=1 repo")
	}

	// 3. factory_repo_register
	reg := mustCall(3, "factory_repo_register", map[string]any{"title": "new-repo", "workspaceRoot": "/repos/new"})
	if reg["title"] != "new-repo" {
		t.Fatalf("unexpected registered repo: %+v", reg)
	}

	// 4. factory_repo_clone
	cloned := mustCall(4, "factory_repo_clone", map[string]any{"remoteUrl": "https://example.com/a.git", "destinationPath": "/repos/cloned", "title": "cloned"})
	if cloned["workspaceRoot"] != "/repos/cloned" {
		t.Fatalf("unexpected cloned repo: %+v", cloned)
	}

	// 5. factory_capabilities
	caps := mustCall(5, "factory_capabilities", map[string]any{"refresh": true})
	if _, ok := caps["environments"].([]any); !ok {
		t.Fatalf("factory_capabilities missing environments array")
	}

	// 6. factory_blueprints_list
	bps := mustCall(6, "factory_blueprints_list", map[string]any{})
	if len(bps["blueprints"].([]any)) < 5 {
		t.Fatalf("expected >=5 built-in blueprints")
	}

	// 7. factory_dispatch_job
	dispatched := mustCall(7, "factory_dispatch_job", map[string]any{
		"repo":   "demo-repo",
		"prompt": "Add tests",
	})
	jobID := dispatched["id"].(string)
	if !strings.HasPrefix(jobID, "job_") || dispatched["source"] != "mcp" {
		t.Fatalf("unexpected dispatched job: %+v", dispatched)
	}

	// Ensure job has launched a thread so logs/send/cancel work
	eng.TickJobs(context.Background())

	// 8. factory_sweep_repos
	swept := mustCall(8, "factory_sweep_repos", map[string]any{
		"repos":  []string{"demo-repo", "/repos/new"},
		"prompt": "Check lint",
	})
	if int(swept["count"].(float64)) != 2 {
		t.Fatalf("expected 2 swept jobs, got %+v", swept)
	}

	// 9. factory_jobs_list
	jList := mustCall(9, "factory_jobs_list", map[string]any{"limit": 10})
	if int(jList["count"].(float64)) < 3 {
		t.Fatalf("expected >=3 jobs, got %+v", jList)
	}

	// 10. factory_job_get
	jGet := mustCall(10, "factory_job_get", map[string]any{"jobId": jobID})
	if jGet["id"] != jobID {
		t.Fatalf("unexpected job_get: %+v", jGet)
	}

	// 11. factory_job_logs
	jLogs := mustCall(11, "factory_job_logs", map[string]any{"jobId": jobID, "limit": 20})
	if _, ok := jLogs["messages"].([]any); !ok {
		t.Fatalf("expected messages array in job_logs: %+v", jLogs)
	}

	// 12. factory_job_send
	jSend := mustCall(12, "factory_job_send", map[string]any{"jobId": jobID, "message": "Focus on edge cases", "mode": "steer"})
	if jSend["status"] != "running" {
		t.Fatalf("expected running after job_send, got %+v", jSend)
	}

	// 13. factory_job_cancel
	jCancel := mustCall(13, "factory_job_cancel", map[string]any{"jobId": jobID, "reason": "done testing"})
	if jCancel["status"] != "cancelled" {
		t.Fatalf("expected cancelled, got %+v", jCancel)
	}

	// 14. factory_threads_list
	tList := mustCall(14, "factory_threads_list", map[string]any{"limit": 10})
	if int(tList["total"].(float64)) < 1 {
		t.Fatalf("expected >=1 thread: %+v", tList)
	}

	// 15. factory_thread_read
	tRead := mustCall(15, "factory_thread_read", map[string]any{"threadId": "thr_existing", "view": "messages"})
	if len(tRead["messages"].([]any)) != 1 {
		t.Fatalf("unexpected thread_read: %+v", tRead)
	}

	// 16. factory_thread_send
	tSend := mustCall(16, "factory_thread_send", map[string]any{"threadId": "thr_existing", "message": "hi"})
	if tSend["sent"] != true {
		t.Fatalf("unexpected thread_send: %+v", tSend)
	}

	// 17. factory_schedule_create (cron)
	sCreate := mustCall(17, "factory_schedule_create", map[string]any{
		"title":          "MCP Scheduled Sweep",
		"repo":           "demo-repo",
		"backend":        "factory",
		"triggerType":    "cron",
		"cronExpression": "0 8 * * 1-5",
		"blueprintId":    "nightly-repo-sweep",
		"prompt":         "Check tests",
	})
	schedObj := sCreate["schedule"].(map[string]any)
	schedID := schedObj["id"].(string)
	if schedObj["title"] != "MCP Scheduled Sweep" {
		t.Fatalf("unexpected created schedule: %+v", schedObj)
	}

	// 18. factory_schedules_list
	sList := mustCall(18, "factory_schedules_list", map[string]any{})
	if int(sList["count"].(float64)) < 1 {
		t.Fatalf("expected >=1 schedule")
	}

	// 19. factory_schedule_update
	sUpd := mustCall(19, "factory_schedule_update", map[string]any{"scheduleId": schedID, "enabled": false})
	if sUpd["enabled"] != false {
		t.Fatalf("expected paused schedule: %+v", sUpd)
	}

	// 20. factory_schedule_trigger
	sTrig := mustCall(20, "factory_schedule_trigger", map[string]any{"scheduleId": schedID})
	if _, ok := sTrig["job"]; !ok {
		t.Fatalf("expected job in schedule_trigger: %+v", sTrig)
	}

	// 21. factory_schedule_delete
	sDel := mustCall(21, "factory_schedule_delete", map[string]any{"scheduleId": schedID})
	if sDel["deleted"] != true || sDel["scheduleId"] != schedID {
		t.Fatalf("unexpected schedule_delete: %+v", sDel)
	}

	// 22. factory_workflows_list
	wfList := mustCall(22, "factory_workflows_list", map[string]any{})
	if wfList["enabled"] != true {
		t.Fatalf("unexpected workflows_list: %+v", wfList)
	}

	// 23. factory_workflow_start
	wfStart := mustCall(23, "factory_workflow_start", map[string]any{"workflow": "deploy", "key": "k1"})
	if wfStart["runId"] != "wf_started" {
		t.Fatalf("unexpected workflow_start: %+v", wfStart)
	}

	// 24. factory_workflow_signal
	wfSig := mustCall(24, "factory_workflow_signal", map[string]any{"runId": "wf_started", "wait": "approve", "value": true})
	if wfSig["ok"] != true {
		t.Fatalf("unexpected workflow_signal: %+v", wfSig)
	}

	// Verify tool error returns isError=true
	errRes, rpcErr := callToolRPC(t, h, 25, "factory_job_get", map[string]any{"jobId": "missing-id"})
	if rpcErr != nil || !errRes.IsError {
		t.Fatalf("expected isError=true for missing job, got res=%+v err=%+v", errRes, rpcErr)
	}
}
