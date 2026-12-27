package t3

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// Compile-time verification that *HybridBridge satisfies the exact engine.T3Bridge contract
// shared with go-server (board #10 & #11).
type t3BridgeContract interface {
	GetT3BaseURL() string
	SetT3BaseURL(url string)
	GetConnectionStatus(ctx context.Context, refresh bool) (types.T3ConnectionStatus, error)
	StartOAuth(ctx context.Context, redirectURI string, overrideT3BaseURL string) (types.OAuthStartResponse, error)
	CompleteOAuthCallback(ctx context.Context, code string, state string) (types.StoredT3OAuth, error)
	DisconnectOAuth(ctx context.Context) error
	ListRepos(ctx context.Context, environmentID string) ([]types.RepoSummary, error)
	RegisterRepo(ctx context.Context, req types.RegisterRepoRequest) (types.RepoSummary, error)
	CloneAndRegisterRepo(ctx context.Context, req types.CloneRepoRequest) (types.RepoSummary, error)
	ListThreads(ctx context.Context, projectID string, statuses []string, limit int, environmentID string) ([]types.T3ThreadSummary, int, error)
	ReadThread(ctx context.Context, threadID string, view string, limit int, environmentID string) (types.T3ThreadDetail, error)
	LaunchThread(ctx context.Context, projectID, projectPath, environmentID, title, prompt, worktreeBase, branch, providerInstanceID, model string, modelOptions map[string]any, runtimeMode string) (threadID string, link string, source string, resolvedProjectID string, err error)
	SendThreadMessage(ctx context.Context, threadID string, message string, mode types.SendMode, freshContext bool, environmentID string) (map[string]any, error)
	InterruptThread(ctx context.Context, threadID string, reason string, environmentID string) (map[string]any, error)
	OrganizeThread(ctx context.Context, threadID string, action types.OrganizeAction, environmentID string) (map[string]any, error)
	GetCapabilities(ctx context.Context, refresh bool) (types.CapabilitiesResponse, error)
	ListLinkedEnvironments(ctx context.Context) ([]types.LinkedEnvironmentSummary, error)
	ListT3Schedules(ctx context.Context, repos []types.RepoSummary, forceRefresh bool) ([]types.UnifiedSchedule, error)
	CreateT3Schedule(ctx context.Context, req types.CreateScheduleRequest, repo types.RepoSummary) (types.UnifiedSchedule, error)
	DeleteT3Schedule(ctx context.Context, scheduleID string) (bool, error)
	RunT3ScheduleNow(ctx context.Context, scheduleID string) (map[string]any, error)
	ListWorkflows(ctx context.Context) (types.WorkflowsResponse, error)
	StartWorkflow(ctx context.Context, req types.StartWorkflowRequest) (map[string]any, error)
	SignalWorkflow(ctx context.Context, req types.SignalWorkflowRequest) (types.OKResponse, error)
}

var _ t3BridgeContract = (*HybridBridge)(nil)

func newTestBridge(t *testing.T, t3Bin string) (*HybridBridge, *db.DB) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg := config.RuntimeConfig{
		OAuthStatePath: filepath.Join(t.TempDir(), "t3-oauth.json"),
		FactoryBaseURL: "http://127.0.0.1:4377",
		T3Bin:          t3Bin,
	}
	return NewHybridBridge(cfg, store), store
}

func connectBridgeToMock(t *testing.T, bridge *HybridBridge, srv *mockT3OAuthMCPServer) {
	t.Helper()
	ctx := context.Background()
	startRes, err := bridge.StartOAuth(ctx, "http://127.0.0.1:4377/api/t3/oauth/callback", srv.server.URL)
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if _, err := bridge.CompleteOAuthCallback(ctx, "auth_code_ok", startRes.State); err != nil {
		t.Fatalf("CompleteOAuthCallback: %v", err)
	}
}

func TestHybridBridge_BaseURLPrecedenceAndConnectionModes(t *testing.T) {
	countFile := filepath.Join(t.TempDir(), "status-calls.txt")
	fakeBin := writeFakeT3Binary(t, `
case "$1" in
  status)
    echo x >> "`+countFile+`"
    echo '{"service":{"installed":true,"installedVersion":"0.1.18"},"connect":{"enabled":true},"lan":{"enabled":true}}'
    ;;
  mcp)
    echo '{"url":"http://10.0.0.5:3773/mcp"}'
    ;;
esac
`)

	bridge, _ := newTestBridge(t, fakeBin)
	ctx := context.Background()

	// 1. Default before probing CLI
	if got := bridge.GetT3BaseURL(); got != "http://127.0.0.1:3773" {
		t.Fatalf("expected default URL, got %q", got)
	}

	// 2. Probing CLI populates CLI status (mode=cli) & CLI mcpUrl precedence
	st, err := bridge.GetConnectionStatus(ctx, false)
	if err != nil {
		t.Fatalf("GetConnectionStatus: %v", err)
	}
	if st.Mode != types.T3ModeCLI || !st.CLIAvailable || st.MCPConnected {
		t.Fatalf("expected mode=cli, got %#v", st)
	}
	if got := bridge.GetT3BaseURL(); got != "http://10.0.0.5:3773" {
		t.Fatalf("expected CLI mcpUrl fallback, got %q", got)
	}

	// 3. Cached status (30s) should not re-invoke CLI unless refresh=true
	_, _ = bridge.GetConnectionStatus(ctx, false)
	_, _ = bridge.GetConnectionStatus(ctx, true)
	rawCounts, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatalf("read status count file: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(string(rawCounts)), "\n"); len(lines) != 2 {
		t.Fatalf("expected 2 CLI status invocations (1 initial + 1 forced refresh, 1 cached skipped), got %d", len(lines))
	}

	// 4. Connect MCP -> mode=mcp+cli, DB setting persisted via overrideT3BaseURL
	srv := newMockT3OAuthMCPServer(t)
	connectBridgeToMock(t, bridge, srv)
	st2, err := bridge.GetConnectionStatus(ctx, false)
	if err != nil {
		t.Fatalf("GetConnectionStatus mcp+cli: %v", err)
	}
	if st2.Mode != types.T3ModeMCPAndCLI || !st2.MCPConnected || !st2.CLIAvailable || st2.MCPToolCount != 3 {
		t.Fatalf("expected mode=mcp+cli, got %#v", st2)
	}
	if got := bridge.GetT3BaseURL(); got != srv.server.URL {
		t.Fatalf("expected override URL %q, got %q", srv.server.URL, got)
	}

	// 5. SetT3BaseURL strips /mcp and trailing slash
	bridge.SetT3BaseURL("http://127.0.0.1:9999/mcp/")
	if got := bridge.GetT3BaseURL(); got != "http://127.0.0.1:9999" {
		t.Fatalf("expected normalized URL, got %q", got)
	}

	// 6. DisconnectOAuth returns to mode=cli
	if err := bridge.DisconnectOAuth(ctx); err != nil {
		t.Fatalf("DisconnectOAuth: %v", err)
	}
	st3, _ := bridge.GetConnectionStatus(ctx, false)
	if st3.Mode != types.T3ModeCLI || st3.MCPConnected {
		t.Fatalf("expected mode=cli after disconnect, got %#v", st3)
	}
}

func TestHybridBridge_MCPPrimaryAndPagination(t *testing.T) {
	srv := newMockT3OAuthMCPServer(t)
	var (
		mu             sync.Mutex
		lastLaunchArgs map[string]any
		lastSendArgs   map[string]any
		lastRunTaskArg map[string]any
		schedListCalls int
	)

	srv.toolHandler = func(name string, args map[string]any) (map[string]any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch name {
		case "t3_project_list":
			if args["cursor"] == nil {
				return map[string]any{
					"structuredContent": map[string]any{
						"projects": []map[string]any{
							{
								"id":            "proj_1",
								"title":         "Mitt",
								"workspaceRoot": "/repos/mitt",
								"autoPull":      true,
								"pinnedAt":      "2026-12-27T00:00:00.000Z",
								"repositoryIdentity": map[string]any{
									"displayName": "developit/mitt",
									"provider":    "github",
									"locator":     map[string]any{"remoteUrl": "https://github.com/developit/mitt.git"},
								},
							},
						},
						"nextCursor": 1,
					},
				}, nil
			}
			return map[string]any{
				"structuredContent": map[string]any{
					"projects": []map[string]any{
						{"id": "proj_2", "title": "Factory", "workspaceRoot": "/repos/factory"},
					},
					"nextCursor": nil,
				},
			}, nil

		case "t3_project_clone":
			return map[string]any{"structuredContent": map[string]any{"ok": true}}, nil

		case "t3_project_create":
			return map[string]any{
				"structuredContent": map[string]any{
					"project": map[string]any{"id": "proj_cloned"},
				},
			}, nil

		case "t3_thread_list":
			return map[string]any{
				"structuredContent": map[string]any{
					"threads": []map[string]any{
						{"threadId": "thr_a", "projectId": "proj_1", "title": "A", "status": "running"},
					},
					"total": 42,
				},
			}, nil

		case "t3_thread_read":
			return map[string]any{
				"structuredContent": map[string]any{
					"thread": map[string]any{"threadId": "thr_a", "title": "A", "status": "completed"},
					"items": []map[string]any{
						{"itemId": "i2", "position": 2, "type": "assistant_message", "text": "Second"},
						{"itemId": "i1", "position": 1, "type": "user_message", "text": "First"},
					},
				},
			}, nil

		case "t3_thread_launch":
			lastLaunchArgs = args
			return map[string]any{
				"structuredContent": map[string]any{
					"threadId":  "thr_launched",
					"link":      "http://127.0.0.1:3773/t/thr_launched",
					"projectId": "proj_1",
				},
			}, nil

		case "t3_thread_send":
			lastSendArgs = args
			return map[string]any{"structuredContent": map[string]any{"accepted": true}}, nil

		case "t3_thread_interrupt":
			return map[string]any{"structuredContent": map[string]any{"interrupted": true}}, nil

		case "t3_thread_organize":
			return map[string]any{"structuredContent": map[string]any{"organized": args["action"]}}, nil

		case "t3_environment_links":
			return map[string]any{
				"structuredContent": map[string]any{
					"links": []map[string]any{
						{"environmentId": "env_1", "label": "Remote", "status": "connected"},
					},
				},
			}, nil

		case "list_scheduled_tasks":
			schedListCalls++
			return map[string]any{
				"structuredContent": map[string]any{
					"tasks": []map[string]any{
						{
							"scheduledTaskId": "t3task_1",
							"projectId":       args["projectId"],
							"title":           "Nightly Check",
							"prompt":          "Run tests",
							"enabled":         true,
							"schedule":        map[string]any{"type": "interval", "everyMs": 3600000},
						},
					},
				},
			}, nil

		case "schedule_task":
			return map[string]any{
				"structuredContent": map[string]any{
					"scheduledTaskId": "t3task_created",
					"nextRunAt":       "2026-12-28T07:00:00.000Z",
				},
			}, nil

		case "delete_scheduled_task":
			return map[string]any{"structuredContent": map[string]any{"deleted": true}}, nil

		case "run_scheduled_task_now":
			lastRunTaskArg = args
			return map[string]any{"structuredContent": map[string]any{"triggered": true}}, nil

		default:
			return nil, errors.New("unexpected tool: " + name)
		}
	}

	bridge, _ := newTestBridge(t, "/nonexistent-t3")
	connectBridgeToMock(t, bridge, srv)
	ctx := context.Background()

	// Paginated ListRepos
	repos, err := bridge.ListRepos(ctx, "")
	if err != nil || len(repos) != 2 {
		t.Fatalf("expected 2 paginated repos, got %#v err=%v", repos, err)
	}
	if !repos[0].Pinned || !repos[0].AutoPull || types.DerefStr(repos[0].RepositoryDisplayName) != "developit/mitt" || repos[0].Source != types.RepoSourceMCP {
		t.Fatalf("unexpected repo[0]: %#v", repos[0])
	}

	// CloneAndRegisterRepo derives title from repository
	cloned, err := bridge.CloneAndRegisterRepo(ctx, types.CloneRepoRequest{
		Repository:      "org/my-lib",
		DestinationPath: "/repos/my-lib",
	})
	if err != nil || cloned.ID != "proj_cloned" || cloned.Title != "my-lib" {
		t.Fatalf("CloneAndRegisterRepo unexpected: %#v err=%v", cloned, err)
	}

	// ListThreads
	threads, total, err := bridge.ListThreads(ctx, "", []string{"running"}, 20, "")
	if err != nil || total != 42 || len(threads) != 1 || threads[0].ThreadID != "thr_a" {
		t.Fatalf("ListThreads unexpected: threads=%#v total=%d err=%v", threads, total, err)
	}

	// ReadThread sorts by position ASC and maps roles + non-nil RecentRuns
	detail, err := bridge.ReadThread(ctx, "thr_a", "messages", 10, "")
	if err != nil {
		t.Fatalf("ReadThread: %v", err)
	}
	if detail.Source != types.ThreadDetailSourceMCP || detail.RecentRuns == nil || len(detail.Messages) != 2 {
		t.Fatalf("unexpected detail: %#v", detail)
	}
	if detail.Messages[0].Role != "user" || detail.Messages[0].Text != "First" ||
		detail.Messages[1].Role != "assistant" || detail.Messages[1].Text != "Second" {
		t.Fatalf("expected messages sorted by position ASC, got %#v", detail.Messages)
	}

	// LaunchThread (with worktree containing '/' -> startFromOrigin=true, modelSelection)
	tid, link, source, resolvedPID, err := bridge.LaunchThread(
		ctx, "proj_1", "/repos/mitt", "env_1", "Task", "Do work", "origin/main", "factory/b1",
		"claude", "sonnet", map[string]any{"effort": "high"}, "full-access",
	)
	if err != nil || tid != "thr_launched" || link == "" || source != "mcp" || resolvedPID != "proj_1" {
		t.Fatalf("LaunchThread unexpected: tid=%q link=%q src=%q pid=%q err=%v", tid, link, source, resolvedPID, err)
	}
	mu.Lock()
	ws, _ := lastLaunchArgs["workspaceStrategy"].(map[string]any)
	ms, _ := lastLaunchArgs["modelSelection"].(map[string]any)
	mu.Unlock()
	if ws["startFromOrigin"] != true || ws["baseRef"] != "origin/main" || ws["branch"] != "factory/b1" {
		t.Fatalf("unexpected workspaceStrategy: %#v", ws)
	}
	if ms["instanceId"] != "claude" || ms["model"] != "sonnet" {
		t.Fatalf("unexpected modelSelection: %#v", ms)
	}

	// Send / Interrupt / Organize
	if _, err := bridge.SendThreadMessage(ctx, "thr_a", "hello", types.SendModeSteer, true, "env_1"); err != nil {
		t.Fatalf("SendThreadMessage: %v", err)
	}
	mu.Lock()
	if lastSendArgs["mode"] != "steer" || lastSendArgs["freshContext"] != true {
		t.Fatalf("unexpected send args: %#v", lastSendArgs)
	}
	mu.Unlock()

	if _, err := bridge.InterruptThread(ctx, "thr_a", "stop", ""); err != nil {
		t.Fatalf("InterruptThread: %v", err)
	}
	if orgRes, err := bridge.OrganizeThread(ctx, "thr_a", types.OrganizeSettle, ""); err != nil || orgRes["organized"] != "settle" {
		t.Fatalf("OrganizeThread unexpected: %#v err=%v", orgRes, err)
	}

	// Linked environments
	envs, err := bridge.ListLinkedEnvironments(ctx)
	if err != nil || len(envs) != 1 || envs[0].EnvironmentID != "env_1" {
		t.Fatalf("ListLinkedEnvironments unexpected: %#v err=%v", envs, err)
	}

	// T3 native schedules: caching + dedupe + create + reject cron + trigger taskId + delete
	scheds, err := bridge.ListT3Schedules(ctx, repos, false)
	if err != nil || len(scheds) != 1 || scheds[0].ID != "t3task_1" || scheds[0].Trigger.EveryMs != 3600000 {
		t.Fatalf("ListT3Schedules unexpected: %#v err=%v", scheds, err)
	}
	// Second call hits 20s cache
	mu.Lock()
	beforeCachedCalls := schedListCalls
	mu.Unlock()
	if _, err := bridge.ListT3Schedules(ctx, repos, false); err != nil {
		t.Fatalf("cached ListT3Schedules: %v", err)
	}
	mu.Lock()
	if schedListCalls != beforeCachedCalls {
		t.Fatalf("expected ListT3Schedules to use 20s cache")
	}
	mu.Unlock()

	// Cron rejected for T3 native schedule
	if _, err := bridge.CreateT3Schedule(ctx, types.CreateScheduleRequest{
		Title:   "Bad Cron",
		Prompt:  "test",
		Trigger: types.ScheduleTrigger{Type: types.TriggerTypeCron, Expression: "0 7 * * *"},
	}, repos[0]); err == nil {
		t.Fatalf("expected cron trigger to be rejected for native T3 schedule")
	}

	createdSched, err := bridge.CreateT3Schedule(ctx, types.CreateScheduleRequest{
		Title:   "Morning Sweep",
		Prompt:  "check deps",
		Trigger: types.ScheduleTrigger{Type: types.TriggerTypeFixedTime, TimeOfDay: "07:00", Weekdays: []int{1, 2, 3, 4, 5}},
	}, repos[0])
	if err != nil || createdSched.ID != "t3task_created" || createdSched.Backend != types.ScheduleBackendT3 {
		t.Fatalf("CreateT3Schedule unexpected: %#v err=%v", createdSched, err)
	}

	runRes, err := bridge.RunT3ScheduleNow(ctx, "t3task_created")
	if err != nil || runRes["triggered"] != true {
		t.Fatalf("RunT3ScheduleNow unexpected: %#v err=%v", runRes, err)
	}
	mu.Lock()
	if lastRunTaskArg["taskId"] != "t3task_created" {
		t.Fatalf("expected taskId arg in run_scheduled_task_now, got %#v", lastRunTaskArg)
	}
	mu.Unlock()

	deleted, err := bridge.DeleteT3Schedule(ctx, "t3task_created")
	if err != nil || !deleted {
		t.Fatalf("DeleteT3Schedule unexpected: deleted=%v err=%v", deleted, err)
	}
}

func TestHybridBridge_CapabilitiesSingleFlightAndCache(t *testing.T) {
	srv := newMockT3OAuthMCPServer(t)
	var capCalls atomic.Int32
	srv.toolHandler = func(name string, args map[string]any) (map[string]any, error) {
		switch name {
		case "orchestrator_capabilities":
			capCalls.Add(1)
			time.Sleep(80 * time.Millisecond)
			return map[string]any{
				"structuredContent": map[string]any{
					"providers": []map[string]any{
						{
							"providerInstanceId": "claude-code",
							"driverKind":         "claude",
							"displayName":        "Claude Code",
							"canRunChildTask":    true,
						},
					},
					"features": map[string]any{"worktrees": true},
				},
			}, nil
		case "t3_environment_links":
			return map[string]any{"structuredContent": map[string]any{"links": []any{}}}, nil
		default:
			return map[string]any{}, nil
		}
	}

	bridge, _ := newTestBridge(t, "/nonexistent-t3")
	connectBridgeToMock(t, bridge, srv)
	ctx := context.Background()

	// Fire 8 concurrent GetCapabilities calls -> single-flight coalesces into 1 MCP call
	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			caps, err := bridge.GetCapabilities(ctx, false)
			if err != nil {
				errs <- err
				return
			}
			if len(caps.Providers) != 1 || caps.Providers[0].Models == nil || caps.Providers[0].Constraints == nil || caps.Environments == nil {
				errs <- errors.New("unexpected nil slice in capabilities")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent GetCapabilities error: %v", err)
	}
	if got := capCalls.Load(); got != 1 {
		t.Fatalf("expected single-flight to make 1 orchestrator_capabilities call, got %d", got)
	}

	// Cached call should return Cached=true without calling MCP again
	cached, err := bridge.GetCapabilities(ctx, false)
	if err != nil || !cached.Cached || capCalls.Load() != 1 {
		t.Fatalf("expected cached capabilities: cached=%v calls=%d err=%v", cached.Cached, capCalls.Load(), err)
	}

	// Refresh=true bypasses cache
	fresh, err := bridge.GetCapabilities(ctx, true)
	if err != nil || fresh.Cached || capCalls.Load() != 2 {
		t.Fatalf("expected refresh to bypass cache: cached=%v calls=%d err=%v", fresh.Cached, capCalls.Load(), err)
	}
}

func TestHybridBridge_CLIFallbackAndNonNilJSONSlices(t *testing.T) {
	fakeBin := writeFakeT3Binary(t, `
case "$1 $2" in
  "project add")
    echo "ok"
    ;;
  "thread list")
    echo '[{"threadId":"cli_t1","title":"Old","status":"completed","updatedAt":"2026-12-26T10:00:00.000Z"},{"threadId":"cli_t2","title":"New","status":"running","updatedAt":"2026-12-27T10:00:00.000Z"}]'
    ;;
  "thread show")
    echo '{"thread":{"threadId":"cli_t2","title":"New","status":"running"},"messages":[{"role":"assistant","text":"Working"}]}'
    ;;
  "thread start")
    echo '{"threadId":"cli_started","link":"http://127.0.0.1:3773/t/cli_started"}'
    ;;
  "thread send")
    echo '{"ok":true}'
    ;;
  "environment list")
    echo "Local Host (env_local)"
    echo "connected, access full"
    echo "http://127.0.0.1:3773"
    ;;
  "workflow list")
    echo "workflows are off" >&2
    exit 1
    ;;
  *)
    exit 1
    ;;
esac
`)

	bridge, _ := newTestBridge(t, fakeBin)
	ctx := context.Background()

	// RegisterRepo falls back to CLI + local DB
	repo, err := bridge.RegisterRepo(ctx, types.RegisterRepoRequest{
		Title:         "Demo",
		WorkspaceRoot: "/repos/demo",
	})
	if err != nil || repo.Source != types.RepoSourceLocalRegistry {
		t.Fatalf("RegisterRepo CLI fallback unexpected: %#v err=%v", repo, err)
	}

	// ListRepos returns local DB repo
	repos, err := bridge.ListRepos(ctx, "")
	if err != nil || len(repos) != 1 || repos[0].Title != "Demo" {
		t.Fatalf("ListRepos CLI fallback unexpected: %#v err=%v", repos, err)
	}

	// ListThreads falls back to CLI, sorts updatedAt DESC, filters status
	threads, total, err := bridge.ListThreads(ctx, "", nil, 10, "")
	if err != nil || total != 2 || len(threads) != 2 || threads[0].ThreadID != "cli_t2" || types.DerefStr(threads[0].ProjectName) != "Demo" {
		t.Fatalf("ListThreads CLI fallback unexpected: threads=%#v total=%d err=%v", threads, total, err)
	}

	// ReadThread falls back to CLI
	detail, err := bridge.ReadThread(ctx, "cli_t2", "messages", 10, "")
	if err != nil || detail.Source != types.ThreadDetailSourceCLI || len(detail.Messages) != 1 {
		t.Fatalf("ReadThread CLI fallback unexpected: %#v err=%v", detail, err)
	}

	// LaunchThread falls back to CLI (and rejects empty project target)
	if _, _, _, _, err := bridge.LaunchThread(ctx, "", "", "", "t", "p", "", "", "", "", nil, ""); err == nil {
		t.Fatalf("expected CLI LaunchThread without projectPath/projectId to error")
	}
	tid, link, src, _, err := bridge.LaunchThread(ctx, "", "/repos/demo", "", "t", "p", "main", "", "", "", nil, "")
	if err != nil || tid != "cli_started" || link == "" || src != "cli" {
		t.Fatalf("LaunchThread CLI fallback unexpected: tid=%q link=%q src=%q err=%v", tid, link, src, err)
	}

	// SendThreadMessage falls back to CLI
	if res, err := bridge.SendThreadMessage(ctx, "cli_t2", "ping", types.SendModeAuto, false, ""); err != nil || res["ok"] != true {
		t.Fatalf("SendThreadMessage CLI fallback unexpected: %#v err=%v", res, err)
	}

	// MCP-only operations fail cleanly when disconnected
	if _, err := bridge.CloneAndRegisterRepo(ctx, types.CloneRepoRequest{DestinationPath: "/tmp/x"}); err == nil {
		t.Fatalf("expected CloneAndRegisterRepo error when disconnected")
	}
	if _, err := bridge.InterruptThread(ctx, "cli_t2", "", ""); err == nil {
		t.Fatalf("expected InterruptThread error when disconnected")
	}
	if _, err := bridge.OrganizeThread(ctx, "cli_t2", types.OrganizePin, ""); err == nil {
		t.Fatalf("expected OrganizeThread error when disconnected")
	}
	if _, err := bridge.DeleteT3Schedule(ctx, "s1"); err == nil {
		t.Fatalf("expected DeleteT3Schedule error when disconnected")
	}
	if _, err := bridge.RunT3ScheduleNow(ctx, "s1"); err == nil {
		t.Fatalf("expected RunT3ScheduleNow error when disconnected")
	}

	// Disconnected capabilities & schedules return non-nil slices (never JSON null!)
	caps, err := bridge.GetCapabilities(ctx, false)
	if err != nil {
		t.Fatalf("GetCapabilities disconnected: %v", err)
	}
	capsJSON, _ := json.Marshal(caps)
	if strings.Contains(string(capsJSON), `"providers":null`) || strings.Contains(string(capsJSON), `"environments":null`) {
		t.Fatalf("capabilities JSON must not contain null slices: %s", string(capsJSON))
	}

	// ListWorkflows degrades gracefully when workflows are off AND when CLI binary is missing
	wf, err := bridge.ListWorkflows(ctx)
	if err != nil || wf.Enabled {
		t.Fatalf("expected graceful workflows-off response, got %#v err=%v", wf, err)
	}
	wfJSON, _ := json.Marshal(wf)
	if strings.Contains(string(wfJSON), `"runs":null`) || strings.Contains(string(wfJSON), `"questions":null`) {
		t.Fatalf("workflows JSON must not contain null slices: %s", string(wfJSON))
	}

	// Missing CLI binary also degrades gracefully in ListWorkflows
	missingBridge, _ := newTestBridge(t, "/nonexistent-t3-missing")
	wfMissing, err := missingBridge.ListWorkflows(ctx)
	if err != nil || wfMissing.Enabled || wfMissing.Runs == nil || wfMissing.Questions == nil || wfMissing.Message == "" {
		t.Fatalf("expected graceful missing-binary workflows response, got %#v err=%v", wfMissing, err)
	}

	// StartWorkflow & SignalWorkflow validation
	if _, err := bridge.StartWorkflow(ctx, types.StartWorkflowRequest{Workflow: "", Key: "k"}); err == nil {
		t.Fatalf("expected StartWorkflow validation error")
	}
	if _, err := bridge.SignalWorkflow(ctx, types.SignalWorkflowRequest{RunID: "", Wait: "w"}); err == nil {
		t.Fatalf("expected SignalWorkflow validation error")
	}
}

func TestHybridBridge_MCPErrorFallbacksAnd401Status(t *testing.T) {
	srv := newMockT3OAuthMCPServer(t)
	fakeBin := writeFakeT3Binary(t, `
case "$1 $2" in
  "thread list")
    echo '[{"threadId":"fb_t1","title":"Fallback Thread","status":"idle","updatedAt":"2026-12-27T01:00:00.000Z"}]'
    ;;
  "thread show")
    echo '{"thread":{"threadId":"fb_t1","title":"Fallback Thread","status":"idle"},"messages":[{"role":"user","text":"hi"}]}'
    ;;
  "environment list")
    echo "Fallback Host (env_fb)"
    echo "connected, access read"
    echo "http://127.0.0.1:3773"
    ;;
  "workflow start")
    echo '{"runId":"wf_ok"}'
    ;;
  "workflow signal")
    echo 'ok'
    ;;
  "status --json"|"status ")
    echo '{"service":{"installed":true,"installedVersion":"0.1.18"}}'
    ;;
  *)
    if [ "$1" = "status" ]; then
      echo '{"service":{"installed":true,"installedVersion":"0.1.18"}}'
    else
      exit 1
    fi
    ;;
esac
`)

	bridge, store := newTestBridge(t, fakeBin)
	_, _ = store.UpsertLocalRepo(db.UpsertLocalRepoInput{
		ID:            "local_1",
		Title:         "Local Repo",
		WorkspaceRoot: "/repos/local",
	})
	connectBridgeToMock(t, bridge, srv)
	ctx := context.Background()

	// Force MCP tool errors -> verify ListRepos, ListThreads, ReadThread, ListLinkedEnvironments fall back cleanly
	srv.mu.Lock()
	srv.toolHandler = func(name string, args map[string]any) (map[string]any, error) {
		if name == "t3_thread_launch" {
			return map[string]any{
				"structuredContent": map[string]any{
					"threadId": "thr_scratch",
				},
			}, nil
		}
		if name == "schedule_task" {
			// Verify interval clamping to >= 60000ms
			sched, _ := args["schedule"].(map[string]any)
			if sched["type"] == "interval" && int64Val(sched["everyMs"], 0) < 60000 {
				return nil, errors.New("everyMs not clamped")
			}
			return map[string]any{"structuredContent": map[string]any{"scheduledTaskId": "t3_clamped"}}, nil
		}
		return nil, errors.New("simulated MCP outage")
	}
	srv.mu.Unlock()

	repos, err := bridge.ListRepos(ctx, "")
	if err != nil || len(repos) != 1 || repos[0].Source != types.RepoSourceLocalRegistry {
		t.Fatalf("expected ListRepos fallback to local DB, got %#v err=%v", repos, err)
	}

	threads, total, err := bridge.ListThreads(ctx, "", nil, 10, "")
	if err != nil || total != 1 || len(threads) != 1 || threads[0].ThreadID != "fb_t1" {
		t.Fatalf("expected ListThreads fallback to CLI, got threads=%#v total=%d err=%v", threads, total, err)
	}

	detail, err := bridge.ReadThread(ctx, "fb_t1", "messages", 10, "")
	if err != nil || detail.Source != types.ThreadDetailSourceCLI {
		t.Fatalf("expected ReadThread fallback to CLI, got %#v err=%v", detail, err)
	}

	envs, err := bridge.ListLinkedEnvironments(ctx)
	if err != nil || len(envs) != 1 || envs[0].EnvironmentID != "env_fb" {
		t.Fatalf("expected ListLinkedEnvironments fallback to CLI, got %#v err=%v", envs, err)
	}

	// Scratch launch (empty projectID) and interval schedule clamping (< 60000ms -> 60000ms)
	tid, _, src, _, err := bridge.LaunchThread(ctx, "", "", "", "Scratch", "Prompt", "main", "", "", "", nil, "")
	if err != nil || tid != "thr_scratch" || src != "mcp" {
		t.Fatalf("scratch LaunchThread unexpected: tid=%q src=%q err=%v", tid, src, err)
	}
	clampedSched, err := bridge.CreateT3Schedule(ctx, types.CreateScheduleRequest{
		Title:   "Fast Interval",
		Prompt:  "ping",
		Trigger: types.ScheduleTrigger{Type: types.TriggerTypeInterval, EveryMs: 5000},
	}, types.RepoSummary{ID: "local_1", Title: "Local Repo", WorkspaceRoot: "/repos/local"})
	if err != nil || clampedSched.ID != "t3_clamped" {
		t.Fatalf("CreateT3Schedule interval clamp unexpected: %#v err=%v", clampedSched, err)
	}

	// StartWorkflow / SignalWorkflow via HybridBridge
	if res, err := bridge.StartWorkflow(ctx, types.StartWorkflowRequest{Workflow: "audit", Key: "k1"}); err != nil || res["runId"] != "wf_ok" {
		t.Fatalf("HybridBridge.StartWorkflow unexpected: %#v err=%v", res, err)
	}
	if okRes, err := bridge.SignalWorkflow(ctx, types.SignalWorkflowRequest{RunID: "wf_ok", Wait: "confirm", Value: true}); err != nil || !okRes.OK {
		t.Fatalf("HybridBridge.SignalWorkflow unexpected: %#v err=%v", okRes, err)
	}

	// Simulate HTTP 401 on MCP -> GetConnectionStatus must mark mcpConnected=false (mode=cli)
	bridge.MCP().mu.Lock()
	bridge.MCP().stored.AccessToken = "revoked_tok"
	bridge.MCP().mu.Unlock()
	_, _ = bridge.MCP().CallTool(ctx, "t3_project_list", nil, 5*time.Second)
	st, err := bridge.GetConnectionStatus(ctx, false)
	if err != nil {
		t.Fatalf("GetConnectionStatus after 401: %v", err)
	}
	if st.MCPConnected || st.Mode != types.T3ModeCLI || st.LastError == nil || !strings.Contains(*st.LastError, "HTTP 401") {
		t.Fatalf("expected HTTP 401 to drop mcpConnected to false (mode=cli), got %#v", st)
	}
}
