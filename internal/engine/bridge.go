package engine

import (
	"context"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// T3Bridge is the consumer interface satisfied by *t3.HybridBridge for talking to
// a hosted or co-located T3 Code instance (via Streamable HTTP MCP OAuth 2.1 and/or t3 CLI).
type T3Bridge interface {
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
