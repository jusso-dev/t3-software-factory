package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/eventbus"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

type launchCall struct {
	ProjectID          string
	ProjectPath        string
	EnvironmentID      string
	Title              string
	Prompt             string
	WorktreeBase       string
	Branch             string
	ProviderInstanceID string
	Model              string
	ModelOptions       map[string]any
	RuntimeMode        string
}

type sendCall struct {
	ThreadID      string
	Message       string
	Mode          types.SendMode
	FreshContext  bool
	EnvironmentID string
}

type mockBridge struct {
	mu              sync.Mutex
	t3BaseURL       string
	connStatus      types.T3ConnectionStatus
	connErr         error
	repos           []types.RepoSummary
	reposErr        error
	threads         []types.T3ThreadSummary
	totalThreads    int
	threadDetails   map[string]types.T3ThreadDetail
	readThreadHook  func(threadID string)
	t3Schedules     []types.UnifiedSchedule
	linkedEnvs      []types.LinkedEnvironmentSummary
	workflows       types.WorkflowsResponse
	launchErr       error
	sendErr         error
	nextThreadNum   int
	launches        []launchCall
	sends           []sendCall
	interrupts      []string
	deletedT3Scheds []string
	triggeredT3     []string
}

var _ T3Bridge = (*mockBridge)(nil)

func newMockBridge() *mockBridge {
	return &mockBridge{
		t3BaseURL: "http://127.0.0.1:3773",
		connStatus: types.T3ConnectionStatus{
			Mode:          types.T3ModeMCP,
			T3BaseURL:     "http://127.0.0.1:3773",
			MCPURL:        "http://127.0.0.1:3773/mcp",
			MCPConnected:  true,
			MCPToolCount:  28,
			LastCheckedAt: types.NowISO(),
		},
		repos: []types.RepoSummary{
			{
				ID:            "proj_alpha",
				Title:         "alpha-app",
				WorkspaceRoot: "/srv/repos/alpha-app",
				Source:        types.RepoSourceMCP,
			},
			{
				ID:            "proj_beta",
				Title:         "beta-api",
				WorkspaceRoot: "/srv/repos/beta-api",
				Source:        types.RepoSourceMCP,
			},
		},
		threadDetails: make(map[string]types.T3ThreadDetail),
		t3Schedules:   []types.UnifiedSchedule{},
		linkedEnvs:    []types.LinkedEnvironmentSummary{},
	}
}

func (m *mockBridge) GetT3BaseURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.t3BaseURL
}

func (m *mockBridge) SetT3BaseURL(u string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t3BaseURL = strings.TrimRight(u, "/")
}

func (m *mockBridge) GetConnectionStatus(_ context.Context, _ bool) (types.T3ConnectionStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connStatus, m.connErr
}

func (m *mockBridge) StartOAuth(_ context.Context, redirectURI, override string) (types.OAuthStartResponse, error) {
	return types.OAuthStartResponse{
		AuthorizeURL: "http://127.0.0.1:3773/oauth/authorize?redirect=" + redirectURI,
		State:        "state-1",
		MCPURL:       m.GetT3BaseURL() + "/mcp",
	}, nil
}

func (m *mockBridge) CompleteOAuthCallback(_ context.Context, _, _ string) (types.StoredT3OAuth, error) {
	return types.StoredT3OAuth{
		T3BaseURL: m.GetT3BaseURL(),
		MCPURL:    m.GetT3BaseURL() + "/mcp",
	}, nil
}

func (m *mockBridge) DisconnectOAuth(_ context.Context) error { return nil }

func (m *mockBridge) ListRepos(_ context.Context, _ string) ([]types.RepoSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reposErr != nil {
		return nil, m.reposErr
	}
	out := make([]types.RepoSummary, len(m.repos))
	copy(out, m.repos)
	return out, nil
}

func (m *mockBridge) RegisterRepo(_ context.Context, req types.RegisterRepoRequest) (types.RepoSummary, error) {
	return types.RepoSummary{ID: "proj_new", Title: req.Title, WorkspaceRoot: req.WorkspaceRoot, Source: types.RepoSourceMCP}, nil
}

func (m *mockBridge) CloneAndRegisterRepo(_ context.Context, req types.CloneRepoRequest) (types.RepoSummary, error) {
	return types.RepoSummary{ID: "proj_cloned", Title: req.Title, WorkspaceRoot: req.DestinationPath, Source: types.RepoSourceMCP}, nil
}

func (m *mockBridge) ListThreads(_ context.Context, _ string, _ []string, _ int, _ string) ([]types.T3ThreadSummary, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]types.T3ThreadSummary, len(m.threads))
	copy(out, m.threads)
	total := m.totalThreads
	if total == 0 {
		total = len(out)
	}
	return out, total, nil
}

func (m *mockBridge) ReadThread(_ context.Context, threadID, _ string, _ int, _ string) (types.T3ThreadDetail, error) {
	m.mu.Lock()
	hook := m.readThreadHook
	detail, ok := m.threadDetails[threadID]
	m.mu.Unlock()
	if hook != nil {
		hook(threadID)
	}
	if !ok {
		return types.T3ThreadDetail{}, fmt.Errorf("thread %q not found", threadID)
	}
	return detail, nil
}

func (m *mockBridge) LaunchThread(_ context.Context, projectID, projectPath, environmentID, title, prompt, worktreeBase, branch, providerInstanceID, model string, modelOptions map[string]any, runtimeMode string) (string, string, string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.launchErr != nil {
		return "", "", "", "", m.launchErr
	}
	m.nextThreadNum++
	tid := fmt.Sprintf("thr_%d", m.nextThreadNum)
	link := fmt.Sprintf("%s/threads/%s", m.t3BaseURL, tid)
	m.launches = append(m.launches, launchCall{
		ProjectID:          projectID,
		ProjectPath:        projectPath,
		EnvironmentID:      environmentID,
		Title:              title,
		Prompt:             prompt,
		WorktreeBase:       worktreeBase,
		Branch:             branch,
		ProviderInstanceID: providerInstanceID,
		Model:              model,
		ModelOptions:       modelOptions,
		RuntimeMode:        runtimeMode,
	})
	m.threadDetails[tid] = types.T3ThreadDetail{
		Thread: types.T3ThreadSummary{
			ThreadID:  tid,
			ProjectID: types.StrPtr(projectID),
			Title:     title,
			Link:      types.StrPtr(link),
			Status:    "running",
		},
		Messages:   []types.T3ThreadMessage{},
		RecentRuns: []map[string]any{},
		Source:     types.ThreadDetailSourceMCP,
	}
	return tid, link, "mcp", projectID, nil
}

func (m *mockBridge) SendThreadMessage(_ context.Context, threadID, message string, mode types.SendMode, freshContext bool, environmentID string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sendErr != nil {
		return nil, m.sendErr
	}
	m.sends = append(m.sends, sendCall{
		ThreadID:      threadID,
		Message:       message,
		Mode:          mode,
		FreshContext:  freshContext,
		EnvironmentID: environmentID,
	})
	return map[string]any{"ok": true}, nil
}

func (m *mockBridge) InterruptThread(_ context.Context, threadID, _ string, _ string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.interrupts = append(m.interrupts, threadID)
	return map[string]any{"interrupted": true}, nil
}

func (m *mockBridge) OrganizeThread(_ context.Context, _ string, _ types.OrganizeAction, _ string) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}

func (m *mockBridge) GetCapabilities(_ context.Context, _ bool) (types.CapabilitiesResponse, error) {
	return types.CapabilitiesResponse{
		Providers:    []types.ProviderCapabilitySummary{},
		Features:     map[string]any{},
		Environments: []types.LinkedEnvironmentSummary{},
	}, nil
}

func (m *mockBridge) ListLinkedEnvironments(_ context.Context) ([]types.LinkedEnvironmentSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.linkedEnvs, nil
}

func (m *mockBridge) ListT3Schedules(_ context.Context, _ []types.RepoSummary, _ bool) ([]types.UnifiedSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]types.UnifiedSchedule, len(m.t3Schedules))
	copy(out, m.t3Schedules)
	return out, nil
}

func (m *mockBridge) CreateT3Schedule(_ context.Context, req types.CreateScheduleRequest, repo types.RepoSummary) (types.UnifiedSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	id := fmt.Sprintf("t3sched_%d", len(m.t3Schedules)+1)
	s := types.UnifiedSchedule{
		ID:       id,
		Backend:  types.ScheduleBackendT3,
		Title:    req.Title,
		Enabled:  enabled,
		RepoID:   types.StrPtr(repo.ID),
		RepoName: types.StrPtr(repo.Title),
		RepoPath: types.StrPtr(repo.WorkspaceRoot),
		Prompt:   req.Prompt,
		Trigger:  req.Trigger,
	}
	m.t3Schedules = append(m.t3Schedules, s)
	return s, nil
}

func (m *mockBridge) DeleteT3Schedule(_ context.Context, scheduleID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deletedT3Scheds = append(m.deletedT3Scheds, scheduleID)
	return true, nil
}

func (m *mockBridge) RunT3ScheduleNow(_ context.Context, scheduleID string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.triggeredT3 = append(m.triggeredT3, scheduleID)
	return map[string]any{"triggered": scheduleID}, nil
}

func (m *mockBridge) ListWorkflows(_ context.Context) (types.WorkflowsResponse, error) {
	return m.workflows, nil
}

func (m *mockBridge) StartWorkflow(_ context.Context, _ types.StartWorkflowRequest) (map[string]any, error) {
	return map[string]any{"runId": "wf_1"}, nil
}

func (m *mockBridge) SignalWorkflow(_ context.Context, _ types.SignalWorkflowRequest) (types.OKResponse, error) {
	return types.OKResponse{OK: true}, nil
}

func newTestEngine(t *testing.T, maxConcurrency int, serializePerRepo bool) (*Engine, *db.DB, *mockBridge, *eventbus.Bus) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	bridge := newMockBridge()
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	cfg := config.RuntimeConfig{
		FactoryBaseURL:          "http://127.0.0.1:4377",
		DefaultMaxConcurrency:   maxConcurrency,
		DefaultSerializePerRepo: serializePerRepo,
		DefaultPollIntervalMs:   5000,
	}
	eng := New(store, bridge, bus, cfg)
	eng.autoKick = false
	t.Cleanup(eng.Stop)
	return eng, store, bridge, bus
}

func TestEngineConfigAndDynamicPollRestart(t *testing.T) {
	eng, _, bridge, _ := newTestEngine(t, 4, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)
	eng.Start(ctx) // idempotent

	updated, err := eng.UpdateConfig(types.ConfigPatchRequest{
		T3BaseURL:        types.StrPtr("https://t3.example.test/"),
		MaxConcurrency:   types.IntPtr(99),  // clamped to 32
		PollIntervalMs:   types.IntPtr(200), // clamped to 1500
		SerializePerRepo: types.BoolPtr(false),
	})
	if err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if updated.T3BaseURL != "https://t3.example.test" || bridge.GetT3BaseURL() != "https://t3.example.test" {
		t.Fatalf("expected updated t3BaseUrl, got %q", updated.T3BaseURL)
	}
	if updated.MaxConcurrency != 32 {
		t.Fatalf("expected maxConcurrency clamped to 32, got %d", updated.MaxConcurrency)
	}
	if updated.PollIntervalMs != 1500 {
		t.Fatalf("expected pollIntervalMs clamped to 1500, got %d", updated.PollIntervalMs)
	}
	if updated.SerializePerRepo {
		t.Fatalf("expected serializePerRepo=false")
	}

	// Lower bound clamp
	updated2, err := eng.UpdateConfig(types.ConfigPatchRequest{
		MaxConcurrency: types.IntPtr(0),
		PollIntervalMs: types.IntPtr(999999),
	})
	if err != nil {
		t.Fatalf("UpdateConfig lower/upper: %v", err)
	}
	if updated2.MaxConcurrency != 1 || updated2.PollIntervalMs != 60000 {
		t.Fatalf("unexpected clamps: %+v", updated2)
	}

	eng.Stop()
	eng.Stop() // idempotent
}

func TestEngineConcurrencyFIFOAndSerializePerRepo(t *testing.T) {
	eng, store, bridge, _ := newTestEngine(t, 2, true)
	ctx := context.Background()

	// Use monotonic timestamps so SQLite created_at ordering is deterministic.
	baseTime := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	step := 0
	eng.nowFn = func() time.Time {
		step++
		return baseTime.Add(time.Duration(step) * time.Second)
	}

	// Enqueue 3 jobs on proj_alpha:
	// 1) Root job A (no worktree)
	// 2) Root job B (no worktree) -> should be serialized behind A!
	// 3) Worktree job C (worktree main) -> should run concurrently with A!
	// 4) Root job D on proj_beta -> waits for slot (maxConcurrency=2)
	jobA, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		Title:        "Root A",
		RepoID:       types.StrPtr("proj_alpha"),
		Prompt:       "Task A",
		WorktreeBase: types.SetNullString(),
	})
	if err != nil {
		t.Fatalf("dispatch A: %v", err)
	}
	jobB, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		Title:        "Root B",
		RepoID:       types.StrPtr("proj_alpha"),
		Prompt:       "Task B",
		WorktreeBase: types.SetNullString(),
	})
	if err != nil {
		t.Fatalf("dispatch B: %v", err)
	}
	jobC, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		Title:        "Worktree C",
		RepoID:       types.StrPtr("proj_alpha"),
		Prompt:       "Task C",
		WorktreeBase: types.SetString("main"),
	})
	if err != nil {
		t.Fatalf("dispatch C: %v", err)
	}
	jobD, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		Title:        "Root D",
		RepoID:       types.StrPtr("proj_beta"),
		Prompt:       "Task D",
		WorktreeBase: types.SetNullString(),
	})
	if err != nil {
		t.Fatalf("dispatch D: %v", err)
	}

	eng.TickJobs(ctx)

	gotA, _ := store.GetJob(jobA.ID)
	gotB, _ := store.GetJob(jobB.ID)
	gotC, _ := store.GetJob(jobC.ID)
	gotD, _ := store.GetJob(jobD.ID)

	if gotA.Status != types.JobStatusRunning {
		t.Fatalf("expected Root A running, got %s", gotA.Status)
	}
	if gotB.Status != types.JobStatusQueued {
		t.Fatalf("expected Root B queued (serialized on proj_alpha root), got %s", gotB.Status)
	}
	if gotC.Status != types.JobStatusRunning {
		t.Fatalf("expected Worktree C running concurrently with Root A, got %s", gotC.Status)
	}
	if gotD.Status != types.JobStatusQueued {
		t.Fatalf("expected Root D queued (maxConcurrency=2 exhausted), got %s", gotD.Status)
	}

	// Complete Root A; next tick should dispatch Root B (FIFO ahead of Root D).
	bridge.mu.Lock()
	d := bridge.threadDetails[*gotA.ThreadID]
	d.Thread.Status = "completed"
	d.Messages = []types.T3ThreadMessage{{Role: "assistant", Text: "Done A"}}
	bridge.threadDetails[*gotA.ThreadID] = d
	bridge.mu.Unlock()

	eng.TickJobs(ctx)

	gotA, _ = store.GetJob(jobA.ID)
	gotB, _ = store.GetJob(jobB.ID)
	gotD, _ = store.GetJob(jobD.ID)
	if gotA.Status != types.JobStatusSucceeded {
		t.Fatalf("expected Root A succeeded, got %s", gotA.Status)
	}
	if gotB.Status != types.JobStatusRunning {
		t.Fatalf("expected Root B dispatched next in FIFO order, got %s", gotB.Status)
	}
	if gotD.Status != types.JobStatusQueued {
		t.Fatalf("expected Root D still queued while B+C occupy 2 slots, got %s", gotD.Status)
	}
}

func TestEngineMultiStageBlueprintAndStaleDoneGuard(t *testing.T) {
	eng, store, bridge, _ := newTestEngine(t, 4, true)
	ctx := context.Background()

	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	eng.nowFn = func() time.Time { return now }

	job, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		RepoID:      types.StrPtr("proj_alpha"),
		BlueprintID: types.StrPtr("feature-to-pr"),
		Prompt:      "Implement CSV export",
	})
	if err != nil {
		t.Fatalf("dispatch blueprint job: %v", err)
	}
	if len(job.Stages) != 3 {
		t.Fatalf("expected 3 stages for feature-to-pr, got %d", len(job.Stages))
	}
	if job.WorktreeBase == nil || *job.WorktreeBase != "main" {
		t.Fatalf("expected blueprint defaultWorktree 'main', got %v", job.WorktreeBase)
	}
	if job.Branch == nil || !strings.HasPrefix(*job.Branch, "factory/") {
		t.Fatalf("expected auto factory branch, got %v", job.Branch)
	}

	// Tick 1: dispatches Stage 0 (implement) via LaunchThread
	eng.TickJobs(ctx)
	if len(bridge.launches) != 1 {
		t.Fatalf("expected 1 LaunchThread call, got %d", len(bridge.launches))
	}
	if !strings.Contains(bridge.launches[0].Prompt, "Implement CSV export") ||
		!strings.Contains(bridge.launches[0].Prompt, "alpha-app") {
		t.Fatalf("expected rendered stage 0 prompt, got %q", bridge.launches[0].Prompt)
	}

	got, _ := store.GetJob(job.ID)
	tid := *got.ThreadID

	// Complete Stage 0 at t+10s
	now = now.Add(10 * time.Second)
	stage0CompletedAt := types.FormatISO(now)
	bridge.mu.Lock()
	td := bridge.threadDetails[tid]
	td.Thread.Status = "completed"
	td.Thread.UpdatedAt = types.StrPtr(stage0CompletedAt)
	td.Messages = []types.T3ThreadMessage{{Role: "assistant", Text: "Stage 1 implemented CSV export."}}
	bridge.threadDetails[tid] = td
	bridge.mu.Unlock()

	// Advance clock by 5s so stage 1 starts at t+15s while thread.updatedAt is still t+10s
	now = now.Add(5 * time.Second)
	eng.TickJobs(ctx)

	got, _ = store.GetJob(job.ID)
	if got.CurrentStageIndex != 1 || got.Status != types.JobStatusRunning {
		t.Fatalf("expected stage 1 running, got idx=%d status=%s", got.CurrentStageIndex, got.Status)
	}
	if len(bridge.sends) != 1 || bridge.sends[0].Mode != types.SendModeQueue {
		t.Fatalf("expected stage 1 reused thread via SendThreadMessage(queue), got %+v", bridge.sends)
	}
	if !strings.Contains(bridge.sends[0].Message, "Stage 1 implemented CSV export.") {
		t.Fatalf("expected stage 1 prompt to contain prev_output, got %q", bridge.sends[0].Message)
	}

	// STALE-DONE GUARD: 3s later, thread still reports old completed timestamp (t+10s + 1.5s < t+15s)
	now = now.Add(3 * time.Second)
	eng.TickJobs(ctx)
	got, _ = store.GetJob(job.ID)
	if got.CurrentStageIndex != 1 || got.Stages[1].Status != types.JobStatusRunning {
		t.Fatalf("stale-done guard failed: prematurely advanced to idx=%d status=%s", got.CurrentStageIndex, got.Stages[1].Status)
	}

	// Now Stage 1 actually updates and finishes at t+22s
	now = now.Add(4 * time.Second)
	bridge.mu.Lock()
	td = bridge.threadDetails[tid]
	td.Thread.Status = "completed"
	td.Thread.UpdatedAt = types.StrPtr(types.FormatISO(now))
	td.Messages = append(td.Messages, types.T3ThreadMessage{Role: "assistant", Text: "APPROVED"})
	bridge.threadDetails[tid] = td
	bridge.mu.Unlock()

	eng.TickJobs(ctx)
	got, _ = store.GetJob(job.ID)
	if got.CurrentStageIndex != 2 || got.Status != types.JobStatusRunning {
		t.Fatalf("expected stage 2 running, got idx=%d status=%s", got.CurrentStageIndex, got.Status)
	}

	// Complete Stage 2 at t+30s -> entire job succeeds
	now = now.Add(8 * time.Second)
	bridge.mu.Lock()
	td = bridge.threadDetails[tid]
	td.Thread.Status = "idle"
	td.Thread.UpdatedAt = types.StrPtr(types.FormatISO(now))
	td.Messages = append(td.Messages, types.T3ThreadMessage{Role: "assistant", Text: "PR ready on branch."})
	bridge.threadDetails[tid] = td
	bridge.mu.Unlock()

	eng.TickJobs(ctx)
	got, _ = store.GetJob(job.ID)
	if got.Status != types.JobStatusSucceeded || got.CompletedAt == nil {
		t.Fatalf("expected job succeeded with completedAt, got status=%s completedAt=%v", got.Status, got.CompletedAt)
	}
	if types.DerefStr(got.OutputSummary) != "PR ready on branch." {
		t.Fatalf("unexpected outputSummary: %v", got.OutputSummary)
	}
}

func TestEngineWaitingInputSendCancelRetryAndFail(t *testing.T) {
	eng, store, bridge, _ := newTestEngine(t, 4, true)
	ctx := context.Background()

	job, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		RepoID:       types.StrPtr("proj_alpha"),
		Prompt:       "Run migration",
		WorktreeBase: types.SetNullString(),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	eng.TickJobs(ctx)

	got, _ := store.GetJob(job.ID)
	tid := *got.ThreadID

	// Transition to waiting_input
	bridge.mu.Lock()
	td := bridge.threadDetails[tid]
	td.Thread.Status = "waiting"
	td.Thread.WaitingForInput = true
	td.Messages = []types.T3ThreadMessage{{Role: "assistant", Text: "Approve schema drop?"}}
	bridge.threadDetails[tid] = td
	bridge.mu.Unlock()

	eng.TickJobs(ctx)
	got, _ = store.GetJob(job.ID)
	if got.Status != types.JobStatusWaitingInput {
		t.Fatalf("expected waiting_input, got %s", got.Status)
	}

	// SendToJob resumes running
	resumed, err := eng.SendToJob(ctx, job.ID, "Yes, proceed", types.SendModeSteer)
	if err != nil {
		t.Fatalf("SendToJob: %v", err)
	}
	if resumed.Status != types.JobStatusRunning {
		t.Fatalf("expected running after SendToJob, got %s", resumed.Status)
	}

	// CancelJob interrupts thread & marks cancelled
	cancelled, err := eng.CancelJob(ctx, job.ID, "Stop now")
	if err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	if cancelled.Status != types.JobStatusCancelled {
		t.Fatalf("expected cancelled, got %s", cancelled.Status)
	}
	if len(bridge.interrupts) != 1 || bridge.interrupts[0] != tid {
		t.Fatalf("expected InterruptThread for %s, got %v", tid, bridge.interrupts)
	}

	// RetryJob creates fresh job preserving WorktreeBase=nil
	retried, err := eng.RetryJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("RetryJob: %v", err)
	}
	if retried.ID == job.ID || types.DerefStr(retried.SourceRef) != "retry:"+job.ID {
		t.Fatalf("unexpected retried job: id=%s sourceRef=%v", retried.ID, retried.SourceRef)
	}
	if retried.WorktreeBase != nil {
		t.Fatalf("expected retried WorktreeBase nil, got %v", *retried.WorktreeBase)
	}
}

func TestEngineSchedulesFiringAtMostOnceAndWebhooks(t *testing.T) {
	eng, store, bridge, _ := newTestEngine(t, 4, true)
	ctx := context.Background()

	now := time.Date(2026, 12, 27, 6, 59, 0, 0, time.UTC)
	eng.nowFn = func() time.Time { return now }

	// 1. Create a one-shot schedule with browser datetime-local format
	onceResp, err := eng.CreateSchedule(ctx, types.CreateScheduleRequest{
		Backend: types.ScheduleBackendFactory,
		Title:   "One-shot deploy check",
		RepoID:  types.StrPtr("proj_alpha"),
		Prompt:  "Check deploy",
		Trigger: types.ScheduleTrigger{
			Type:  types.TriggerTypeOnce,
			RunAt: "2026-12-27T07:00:00Z",
		},
	})
	if err != nil {
		t.Fatalf("create once schedule: %v", err)
	}
	if onceResp.Schedule.NextRunAt == nil {
		t.Fatalf("expected nextRunAt for future once schedule")
	}

	// Before 07:00 -> must NOT fire
	eng.TickSchedules(ctx)
	jobs, _ := store.ListJobs(db.ListJobsOptions{Limit: 10})
	if len(jobs) != 0 {
		t.Fatalf("expected 0 jobs before due time, got %d", len(jobs))
	}

	// At 07:01 -> fires ONCE and auto-disables
	now = time.Date(2026, 12, 27, 7, 1, 0, 0, time.UTC)
	eng.TickSchedules(ctx)
	eng.TickSchedules(ctx) // second tick must not double-fire
	jobs, _ = store.ListJobs(db.ListJobsOptions{Limit: 10})
	if len(jobs) != 1 {
		t.Fatalf("expected exactly 1 job fired (at-most-once), got %d", len(jobs))
	}
	schedRec, _ := store.GetFactorySchedule(onceResp.Schedule.ID, eng.FactoryBaseURL())
	if schedRec.Enabled || schedRec.NextRunAt != nil {
		t.Fatalf("expected once schedule disabled with nil nextRunAt after firing, got enabled=%v next=%v", schedRec.Enabled, schedRec.NextRunAt)
	}

	// Complete the fired job -> linked schedule lastRunStatus updates to succeeded
	eng.TickJobs(ctx)
	firedJob, _ := store.GetJob(jobs[0].ID)
	bridge.mu.Lock()
	td := bridge.threadDetails[*firedJob.ThreadID]
	td.Thread.Status = "completed"
	td.Messages = []types.T3ThreadMessage{{Role: "assistant", Text: "Deploy OK"}}
	bridge.threadDetails[*firedJob.ThreadID] = td
	bridge.mu.Unlock()
	eng.TickJobs(ctx)

	schedRec, _ = store.GetFactorySchedule(onceResp.Schedule.ID, eng.FactoryBaseURL())
	if types.DerefStr(schedRec.LastRunStatus) != "succeeded" {
		t.Fatalf("expected linked schedule lastRunStatus=succeeded, got %v", schedRec.LastRunStatus)
	}

	// 2. Webhook schedule: secret returned once, stripped on list, HMAC verified over exact raw bytes
	whResp, err := eng.CreateSchedule(ctx, types.CreateScheduleRequest{
		Backend: types.ScheduleBackendFactory,
		Title:   "PR Webhook",
		RepoID:  types.StrPtr("proj_alpha"),
		Prompt:  "Review PR",
		Trigger: types.ScheduleTrigger{Type: types.TriggerTypeWebhook},
	})
	if err != nil {
		t.Fatalf("create webhook schedule: %v", err)
	}
	if !strings.HasPrefix(whResp.WebhookSecret, "whsec_") {
		t.Fatalf("expected whsec_ secret, got %q", whResp.WebhookSecret)
	}

	// Verify list never exposes secret in JSON
	listed, err := eng.ListUnifiedSchedules(ctx, nil)
	if err != nil {
		t.Fatalf("ListUnifiedSchedules: %v", err)
	}
	rawJSON, _ := json.Marshal(listed)
	if strings.Contains(string(rawJSON), whResp.WebhookSecret) {
		t.Fatalf("webhook secret leaked in ListUnifiedSchedules JSON!")
	}

	rawPayload := []byte(`{"action":"opened","pr":42}`)
	if _, err := eng.HandleIncomingWebhook(ctx, whResp.Schedule.ID, rawPayload, ""); err == nil {
		t.Fatalf("expected error on missing signature")
	}
	if _, err := eng.HandleIncomingWebhook(ctx, whResp.Schedule.ID, rawPayload, "sha256=deadbeef"); err == nil {
		t.Fatalf("expected error on invalid signature")
	}

	mac := hmac.New(sha256.New, []byte(whResp.WebhookSecret))
	mac.Write(rawPayload)
	validSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	whJob, err := eng.HandleIncomingWebhook(ctx, whResp.Schedule.ID, rawPayload, validSig)
	if err != nil {
		t.Fatalf("valid HMAC webhook failed: %v", err)
	}
	if whJob.Source != types.JobSourceWebhook || !strings.Contains(whJob.Prompt, `"pr":42`) {
		t.Fatalf("unexpected webhook job: source=%s prompt=%q", whJob.Source, whJob.Prompt)
	}

	// Pause webhook schedule -> rejects incoming calls
	if _, err := eng.UpdateSchedule(ctx, whResp.Schedule.ID, types.ScheduleBackendFactory, types.UpdateScheduleRequest{
		Enabled: types.BoolPtr(false),
	}); err != nil {
		t.Fatalf("pause webhook: %v", err)
	}
	if _, err := eng.HandleIncomingWebhook(ctx, whResp.Schedule.ID, rawPayload, validSig); err == nil {
		t.Fatalf("expected paused webhook schedule to reject incoming webhook")
	}
}

func TestEngineOverviewNoDoubleCountAndNonNilSlices(t *testing.T) {
	eng, _, bridge, _ := newTestEngine(t, 4, true)
	ctx := context.Background()

	// Simulate bridge returning pre-populated ScheduleCount (the TS double-count bug).
	bridge.mu.Lock()
	bridge.repos[0].ScheduleCount = 5
	bridge.t3Schedules = []types.UnifiedSchedule{
		{
			ID:      "t3_1",
			Backend: types.ScheduleBackendT3,
			Title:   "Native T3 Task",
			Enabled: true,
			RepoID:  types.StrPtr("proj_alpha"),
			Trigger: types.ScheduleTrigger{Type: types.TriggerTypeInterval, EveryMs: 60000},
		},
	}
	bridge.mu.Unlock()

	_, err := eng.CreateSchedule(ctx, types.CreateScheduleRequest{
		Backend: types.ScheduleBackendFactory,
		Title:   "Factory Cron",
		RepoID:  types.StrPtr("proj_alpha"),
		Prompt:  "Lint",
		Trigger: types.ScheduleTrigger{Type: types.TriggerTypeCron, Expression: "0 7 * * *"},
	})
	if err != nil {
		t.Fatalf("create factory schedule: %v", err)
	}

	ov, err := eng.GetOverview(ctx)
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}
	if ov.Repos[0].ScheduleCount != 2 {
		t.Fatalf("expected exactly 2 schedules (1 factory + 1 t3, no double-count), got %d", ov.Repos[0].ScheduleCount)
	}
	if ov.Counts.EnabledSchedulesCount != 2 {
		t.Fatalf("expected enabledSchedulesCount=2, got %d", ov.Counts.EnabledSchedulesCount)
	}

	// Empty state must serialize all slices as [] not null
	bridge.mu.Lock()
	bridge.repos = nil
	bridge.threads = nil
	bridge.t3Schedules = nil
	bridge.linkedEnvs = nil
	bridge.mu.Unlock()

	ovEmpty, err := eng.GetOverview(ctx)
	if err != nil {
		t.Fatalf("GetOverview empty: %v", err)
	}
	b, _ := json.Marshal(ovEmpty)
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	for _, key := range []string{"jobs", "threads", "schedules", "events", "repos"} {
		if _, ok := raw[key].([]any); !ok {
			t.Fatalf("expected %q to serialize as JSON array, got %#v", key, raw[key])
		}
	}
}

func TestEngineNonReentrantTickJobs(t *testing.T) {
	eng, _, bridge, _ := newTestEngine(t, 4, true)
	ctx := context.Background()

	_, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		RepoID: types.StrPtr("proj_alpha"),
		Prompt: "Long poll",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	eng.TickJobs(ctx) // moves job to running

	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	bridge.mu.Lock()
	bridge.readThreadHook = func(string) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
	}
	bridge.mu.Unlock()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		eng.TickJobs(ctx)
	}()

	<-entered
	// Concurrent second call must skip immediately because tickingJobs CAS fails.
	eng.TickJobs(ctx)
	close(release)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected non-reentrant TickJobs to read thread once, got %d", calls.Load())
	}

	// Also verify bridge launch error marks job failed cleanly
	bridge.mu.Lock()
	bridge.readThreadHook = nil
	bridge.launchErr = errors.New("t3 unreachable")
	bridge.mu.Unlock()

	failJob, err := eng.DispatchJob(ctx, types.DispatchJobRequest{
		RepoID: types.StrPtr("proj_beta"),
		Prompt: "Will fail",
	})
	if err != nil {
		t.Fatalf("dispatch failJob: %v", err)
	}
	eng.TickJobs(ctx)
	gotFail, _ := eng.db.GetJob(failJob.ID)
	if gotFail.Status != types.JobStatusFailed || !strings.Contains(types.DerefStr(gotFail.Error), "t3 unreachable") {
		t.Fatalf("expected failed job with error, got status=%s err=%v", gotFail.Status, gotFail.Error)
	}
}

func TestRecoverStuckDispatchingJobs(t *testing.T) {
	eng, store, _, _ := newTestEngine(t, 2, true)

	now := types.NowISO()
	// 1. Orphaned dispatching job WITHOUT a thread ID -> should requeue
	noThreadJob := types.FactoryJob{
		ID:       "job_stuck_nothread",
		Title:    "Stuck Before Launch",
		RepoName: "alpha",
		Prompt:   "Fix build",
		Status:   types.JobStatusDispatching,
		Source:   types.JobSourceUI,
		Stages: []types.FactoryJobStageRun{
			{StageID: "s1", StageName: "Execute", Status: types.JobStatusDispatching, StartedAt: &now},
		},
		CreatedAt: now,
		StartedAt: &now,
		UpdatedAt: now,
	}
	if _, err := store.InsertJob(&noThreadJob); err != nil {
		t.Fatalf("insert noThreadJob: %v", err)
	}

	// 2. Orphaned dispatching job WITH a thread ID -> should resume as running
	tid := "thr_resumed_1"
	withThreadJob := types.FactoryJob{
		ID:       "job_stuck_withthread",
		Title:    "Stuck After Launch",
		RepoName: "alpha",
		Prompt:   "Run tests",
		Status:   types.JobStatusDispatching,
		Source:   types.JobSourceUI,
		ThreadID: &tid,
		Stages: []types.FactoryJobStageRun{
			{StageID: "s1", StageName: "Execute", Status: types.JobStatusDispatching, ThreadID: &tid, StartedAt: &now},
		},
		CreatedAt: now,
		StartedAt: &now,
		UpdatedAt: now,
	}
	if _, err := store.InsertJob(&withThreadJob); err != nil {
		t.Fatalf("insert withThreadJob: %v", err)
	}

	recovered := eng.RecoverStuckJobs()
	if recovered != 2 {
		t.Fatalf("expected 2 recovered jobs, got %d", recovered)
	}

	j1, _ := store.GetJob(noThreadJob.ID)
	if j1.Status != types.JobStatusQueued || j1.Stages[0].Status != types.JobStatusQueued || j1.Stages[0].StartedAt != nil {
		t.Fatalf("expected no-thread job requeued cleanly, got %+v", j1)
	}
	j2, _ := store.GetJob(withThreadJob.ID)
	if j2.Status != types.JobStatusRunning || j2.Stages[0].Status != types.JobStatusRunning {
		t.Fatalf("expected with-thread job resumed as running, got %+v", j2)
	}
}
