package t3

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/config"
	"github.com/jusso-dev/t3-software-factory/internal/cron"
	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

const (
	defaultT3BaseURL       = "http://127.0.0.1:3773"
	cliStatusCacheTTL      = 30 * time.Second
	capabilitiesCacheTTL   = 120 * time.Second
	t3SchedulesCacheTTL    = 20 * time.Second
	maxProjectListPages    = 10
	maxCLIReposThreadScan  = 8
	maxT3ScheduleRepoQuery = 25
)

type cachedCapabilitiesEntry struct {
	providers []types.ProviderCapabilitySummary
	features  map[string]any
	fetchedAt time.Time
}

type capabilitiesFlight struct {
	done      chan struct{}
	providers []types.ProviderCapabilitySummary
	features  map[string]any
	err       error
}

type cachedT3SchedulesEntry struct {
	items     []types.UnifiedSchedule
	fetchedAt time.Time
}

// HybridBridge coordinates T3 Code operations across OAuth 2.1 Streamable HTTP MCP
// (primary) and the co-located `t3` CLI (fallback), with caching and single-flight coalescing.
type HybridBridge struct {
	cfg   config.RuntimeConfig
	store *db.DB
	mcp   *MCPClient
	cli   *CLIAdapter

	mu                     sync.RWMutex
	fallbackT3BaseURL      string
	cachedCLIStatus        *CLIStatusResult
	cliCheckedAt           time.Time
	cachedCapabilities     *cachedCapabilitiesEntry
	capabilitiesInFlight   *capabilitiesFlight
	cachedWorkflowsEnabled *bool
	cachedT3Schedules      *cachedT3SchedulesEntry
}

// NewHybridBridge constructs a HybridBridge using the provided RuntimeConfig and DB handle.
func NewHybridBridge(cfg config.RuntimeConfig, store *db.DB) *HybridBridge {
	mcpClient := NewMCPClient(cfg.OAuthStatePath, store)
	cliAdapter := NewCLIAdapter(cfg.T3Bin, cfg.T3BaseDir)
	return NewHybridBridgeWithClients(cfg, store, mcpClient, cliAdapter)
}

// NewHybridBridgeWithClients constructs a HybridBridge with caller-supplied MCPClient and CLIAdapter.
func NewHybridBridgeWithClients(cfg config.RuntimeConfig, store *db.DB, mcpClient *MCPClient, cliAdapter *CLIAdapter) *HybridBridge {
	if mcpClient == nil {
		mcpClient = NewMCPClient(cfg.OAuthStatePath, store)
	}
	if cliAdapter == nil {
		cliAdapter = NewCLIAdapter(cfg.T3Bin, cfg.T3BaseDir)
	}
	var fallbackURL string
	if cfg.InitialT3BaseURL != nil && strings.TrimSpace(*cfg.InitialT3BaseURL) != "" {
		cleaned := normalizeOrigin(*cfg.InitialT3BaseURL)
		fallbackURL = cleaned
		if store != nil {
			if saved, err := store.GetSetting("t3BaseUrl"); err == nil && saved == nil {
				_ = store.SetSetting("t3BaseUrl", cleaned)
			}
		}
	}
	return &HybridBridge{
		cfg:               cfg,
		store:             store,
		mcp:               mcpClient,
		cli:               cliAdapter,
		fallbackT3BaseURL: fallbackURL,
	}
}

// MCP returns the underlying T3 MCP client.
func (b *HybridBridge) MCP() *MCPClient { return b.mcp }

// CLI returns the underlying T3 CLI adapter.
func (b *HybridBridge) CLI() *CLIAdapter { return b.cli }

// GetT3BaseURL resolves the configured T3 Code base URL using precedence:
// DB setting `t3BaseUrl` -> OAuth `t3BaseUrl` -> CLI `mcp url` (strip `/mcp`) -> default `http://127.0.0.1:3773`.
func (b *HybridBridge) GetT3BaseURL() string {
	if b.store != nil {
		if saved, err := b.store.GetSetting("t3BaseUrl"); err == nil && saved != nil && strings.TrimSpace(*saved) != "" {
			return strings.TrimRight(strings.TrimSpace(*saved), "/")
		}
	}
	if mcpOrigin := b.mcp.GetStatus().T3BaseURL; mcpOrigin != nil && strings.TrimSpace(*mcpOrigin) != "" {
		return strings.TrimRight(strings.TrimSpace(*mcpOrigin), "/")
	}
	b.mu.RLock()
	cliStatus := b.cachedCLIStatus
	fallback := b.fallbackT3BaseURL
	b.mu.RUnlock()
	if cliStatus != nil && cliStatus.MCPURL != nil && strings.TrimSpace(*cliStatus.MCPURL) != "" {
		return normalizeOrigin(*cliStatus.MCPURL)
	}
	if fallback != "" {
		return fallback
	}
	return defaultT3BaseURL
}

// SetT3BaseURL normalizes and persists the configured T3 Code base URL.
func (b *HybridBridge) SetT3BaseURL(rawURL string) {
	cleaned := normalizeOrigin(rawURL)
	b.mu.Lock()
	b.fallbackT3BaseURL = cleaned
	b.mu.Unlock()
	if b.store != nil {
		_ = b.store.SetSetting("t3BaseUrl", cleaned)
	}
}

// GetConnectionStatus probes MCP + CLI status (with 30s CLI cache and lazy MCP initialization).
func (b *HybridBridge) GetConnectionStatus(ctx context.Context, refresh bool) (types.T3ConnectionStatus, error) {
	now := time.Now()
	b.mu.RLock()
	cachedCLI := b.cachedCLIStatus
	checkedAt := b.cliCheckedAt
	workflowsEnabled := b.cachedWorkflowsEnabled
	b.mu.RUnlock()

	if refresh || cachedCLI == nil || now.Sub(checkedAt) > cliStatusCacheTTL {
		res := b.cli.CheckStatus(ctx)
		b.mu.Lock()
		b.cachedCLIStatus = &res
		b.cliCheckedAt = now
		cachedCLI = &res
		b.mu.Unlock()
	}

	mcpState := b.mcp.GetStatus()
	if mcpState.Connected && mcpState.ToolCount == 0 {
		_ = b.mcp.InitializeSession(ctx)
	}
	freshMCP := b.mcp.GetStatus()
	mcpConnected := freshMCP.Connected && !(freshMCP.LastError != nil && strings.Contains(*freshMCP.LastError, "HTTP 401"))

	cliAvailable := cachedCLI != nil && cachedCLI.Available
	mode := types.T3ModeDisconnected
	switch {
	case mcpConnected && cliAvailable:
		mode = types.T3ModeMCPAndCLI
	case mcpConnected:
		mode = types.T3ModeMCP
	case cliAvailable:
		mode = types.T3ModeCLI
	}

	t3BaseURL := b.GetT3BaseURL()
	mcpURL := t3BaseURL + "/mcp"
	if freshMCP.MCPURL != nil && *freshMCP.MCPURL != "" {
		mcpURL = *freshMCP.MCPURL
	}

	lastError := freshMCP.LastError
	if lastError == nil && !cliAvailable && cachedCLI != nil {
		lastError = cachedCLI.Error
	}

	var cliVersion *string
	var serviceInstalled, connectEnabled, lanEnabled *bool
	if cachedCLI != nil {
		cliVersion = cachedCLI.Version
		serviceInstalled = cachedCLI.ServiceInstalled
		connectEnabled = cachedCLI.ConnectEnabled
		lanEnabled = cachedCLI.LANEnabled
	}

	return types.T3ConnectionStatus{
		Mode:             mode,
		T3BaseURL:        t3BaseURL,
		MCPURL:           mcpURL,
		MCPConnected:     mcpConnected,
		MCPServerName:    freshMCP.ServerName,
		MCPExpiresAt:     freshMCP.ExpiresAt,
		MCPToolCount:     freshMCP.ToolCount,
		CLIAvailable:     cliAvailable,
		CLIVersion:       cliVersion,
		ServiceInstalled: serviceInstalled,
		ConnectEnabled:   connectEnabled,
		LANEnabled:       lanEnabled,
		WorkflowsEnabled: workflowsEnabled,
		LastCheckedAt:    types.NowISO(),
		LastError:        lastError,
	}, nil
}

// StartOAuth initiates a T3 Code OAuth 2.1 + PKCE authorization flow.
func (b *HybridBridge) StartOAuth(ctx context.Context, redirectURI string, overrideT3BaseURL string) (types.OAuthStartResponse, error) {
	t3BaseURL := strings.TrimSpace(overrideT3BaseURL)
	if t3BaseURL != "" {
		b.SetT3BaseURL(t3BaseURL)
	} else {
		t3BaseURL = b.GetT3BaseURL()
	}
	return b.mcp.StartOAuthFlow(ctx, t3BaseURL, redirectURI)
}

// CompleteOAuthCallback exchanges an OAuth authorization code and initializes the MCP session.
func (b *HybridBridge) CompleteOAuthCallback(ctx context.Context, code string, state string) (types.StoredT3OAuth, error) {
	stored, _, err := b.mcp.CompleteOAuthFlow(ctx, code, state)
	if err == nil {
		b.mu.Lock()
		b.cachedCapabilities = nil
		b.cachedT3Schedules = nil
		b.mu.Unlock()
	}
	return stored, err
}

// DisconnectOAuth revokes and deletes the stored T3 Code OAuth session.
func (b *HybridBridge) DisconnectOAuth(ctx context.Context) error {
	err := b.mcp.Disconnect(ctx)
	b.mu.Lock()
	b.cachedCapabilities = nil
	b.cachedT3Schedules = nil
	b.mu.Unlock()
	return err
}

// ListRepos returns repositories from T3 MCP `t3_project_list` (paginated) or falls back to local DB repos.
func (b *HybridBridge) ListRepos(ctx context.Context, environmentID string) ([]types.RepoSummary, error) {
	var localRepos []db.LocalRepoRecord
	var factorySchedules []db.FactoryScheduleRecord
	if b.store != nil {
		if lr, err := b.store.ListLocalRepos(); err == nil {
			localRepos = lr
		}
		if fs, err := b.store.ListFactorySchedules(b.cfg.FactoryBaseURL); err == nil {
			factorySchedules = fs
		}
	}

	countFactorySchedules := func(id, root string) int {
		cnt := 0
		for _, s := range factorySchedules {
			if (s.RepoID != nil && *s.RepoID == id) || (root != "" && s.RepoPath != nil && *s.RepoPath == root) {
				cnt++
			}
		}
		return cnt
	}

	if b.mcp.IsConnected() {
		allProjects := make([]map[string]any, 0)
		var cursor any
		mcpOK := true

		for page := 0; page < maxProjectListPages; page++ {
			args := map[string]any{"limit": 100}
			if environmentID != "" {
				args["environmentId"] = environmentID
			}
			if cursor != nil {
				args["cursor"] = cursor
			}
			var res struct {
				Projects   []map[string]any `json:"projects"`
				NextCursor any              `json:"nextCursor"`
			}
			if err := b.mcp.CallToolInto(ctx, "t3_project_list", args, 20*time.Second, &res); err != nil {
				mcpOK = false
				break
			}
			allProjects = append(allProjects, res.Projects...)
			if res.NextCursor == nil {
				break
			}
			if s, ok := res.NextCursor.(string); ok && strings.TrimSpace(s) == "" {
				break
			}
			cursor = res.NextCursor
		}

		if mcpOK {
			out := make([]types.RepoSummary, 0, len(allProjects))
			for _, p := range allProjects {
				id := stringVal(p["id"])
				root := stringVal(p["workspaceRoot"])
				title := stringVal(p["title"])
				if title == "" {
					title = root
				}
				out = append(out, types.RepoSummary{
					ID:                    id,
					Title:                 title,
					WorkspaceRoot:         root,
					RepositoryDisplayName: nestedStringPtr(p, "repositoryIdentity", "displayName"),
					RemoteURL:             nestedStringPtr(p, "repositoryIdentity", "locator", "remoteUrl"),
					Provider:              nestedStringPtr(p, "repositoryIdentity", "provider"),
					DefaultThreadEnvMode:  optStringPtr(p["defaultThreadEnvMode"]),
					AutoPull:              boolVal(p["autoPull"]),
					Pinned:                truthyTimestampOrBool(p["pinnedAt"]),
					Archived:              truthyTimestampOrBool(p["archivedAt"]),
					ActiveThreadCount:     0,
					OpenPRCount:           0,
					ScheduleCount:         countFactorySchedules(id, root),
					Source:                types.RepoSourceMCP,
				})
			}
			return out, nil
		}
	}

	out := make([]types.RepoSummary, 0, len(localRepos))
	for _, r := range localRepos {
		out = append(out, types.RepoSummary{
			ID:                    r.ID,
			Title:                 r.Title,
			WorkspaceRoot:         r.WorkspaceRoot,
			RepositoryDisplayName: r.RepositoryDisplayName,
			RemoteURL:             r.RemoteURL,
			Provider:              nil,
			DefaultThreadEnvMode:  types.StrPtr("worktree"),
			AutoPull:              false,
			Pinned:                false,
			Archived:              false,
			ActiveThreadCount:     0,
			OpenPRCount:           0,
			ScheduleCount:         countFactorySchedules(r.ID, r.WorkspaceRoot),
			Source:                types.RepoSourceLocalRegistry,
		})
	}
	return out, nil
}

// RegisterRepo registers a local workspace with T3 Code via MCP `t3_project_create` or CLI `t3 project add`.
func (b *HybridBridge) RegisterRepo(ctx context.Context, req types.RegisterRepoRequest) (types.RepoSummary, error) {
	if b.mcp.IsConnected() {
		args := map[string]any{
			"title":                        req.Title,
			"workspaceRoot":                req.WorkspaceRoot,
			"createWorkspaceRootIfMissing": req.CreateIfMissing,
		}
		if req.EnvironmentID != "" {
			args["environmentId"] = req.EnvironmentID
		}
		res, err := b.mcp.CallTool(ctx, "t3_project_create", args, defaultMCPCallTimeout)
		if err != nil {
			return types.RepoSummary{}, err
		}
		proj := res
		if nested, ok := res["project"].(map[string]any); ok && nested != nil {
			proj = nested
		}
		id := firstNonEmptyString(stringVal(proj["id"]), req.WorkspaceRoot)
		if b.store != nil {
			_, _ = b.store.UpsertLocalRepo(db.UpsertLocalRepoInput{
				ID:            id,
				Title:         req.Title,
				WorkspaceRoot: req.WorkspaceRoot,
			})
		}
		return types.RepoSummary{
			ID:                    id,
			Title:                 req.Title,
			WorkspaceRoot:         req.WorkspaceRoot,
			RepositoryDisplayName: nil,
			RemoteURL:             nil,
			Provider:              nil,
			DefaultThreadEnvMode:  nil,
			AutoPull:              false,
			Pinned:                false,
			Archived:              false,
			ActiveThreadCount:     0,
			OpenPRCount:           0,
			ScheduleCount:         0,
			Source:                types.RepoSourceMCP,
		}, nil
	}

	if _, err := b.cli.AddProject(ctx, req.WorkspaceRoot, req.Title); err != nil {
		return types.RepoSummary{}, err
	}

	id := req.WorkspaceRoot
	var dispName, remoteURL *string
	if b.store != nil {
		local, err := b.store.UpsertLocalRepo(db.UpsertLocalRepoInput{
			Title:         req.Title,
			WorkspaceRoot: req.WorkspaceRoot,
		})
		if err != nil {
			return types.RepoSummary{}, err
		}
		if local != nil {
			id = local.ID
			dispName = local.RepositoryDisplayName
			remoteURL = local.RemoteURL
		}
	}

	return types.RepoSummary{
		ID:                    id,
		Title:                 req.Title,
		WorkspaceRoot:         req.WorkspaceRoot,
		RepositoryDisplayName: dispName,
		RemoteURL:             remoteURL,
		Provider:              nil,
		DefaultThreadEnvMode:  types.StrPtr("worktree"),
		AutoPull:              false,
		Pinned:                false,
		Archived:              false,
		ActiveThreadCount:     0,
		OpenPRCount:           0,
		ScheduleCount:         0,
		Source:                types.RepoSourceLocalRegistry,
	}, nil
}

// CloneAndRegisterRepo clones a remote repository via T3 MCP `t3_project_clone` and registers it.
func (b *HybridBridge) CloneAndRegisterRepo(ctx context.Context, req types.CloneRepoRequest) (types.RepoSummary, error) {
	if !b.mcp.IsConnected() {
		return types.RepoSummary{}, errors.New("Cloning remote repositories requires T3 Code MCP OAuth connection (connect in Connect & API).")
	}

	args := map[string]any{
		"destinationPath": req.DestinationPath,
	}
	if req.RemoteURL != "" {
		args["remoteUrl"] = req.RemoteURL
	}
	if req.Repository != "" {
		args["repository"] = req.Repository
	}
	if req.EnvironmentID != "" {
		args["environmentId"] = req.EnvironmentID
	}
	if _, err := b.mcp.CallTool(ctx, "t3_project_clone", args, defaultMCPCallTimeout); err != nil {
		return types.RepoSummary{}, err
	}

	derivedTitle := strings.TrimSpace(req.Title)
	if derivedTitle == "" && strings.TrimSpace(req.Repository) != "" {
		parts := strings.Split(strings.Trim(req.Repository, "/"), "/")
		derivedTitle = parts[len(parts)-1]
	}
	if derivedTitle == "" && strings.TrimSpace(req.DestinationPath) != "" {
		parts := strings.Split(strings.Trim(req.DestinationPath, "/"), "/")
		derivedTitle = parts[len(parts)-1]
	}
	if derivedTitle == "" {
		derivedTitle = "Repository"
	}

	return b.RegisterRepo(ctx, types.RegisterRepoRequest{
		Title:         derivedTitle,
		WorkspaceRoot: req.DestinationPath,
		EnvironmentID: req.EnvironmentID,
	})
}

// ListThreads lists T3 threads via MCP `t3_thread_list` or falls back to scanning up to 8 local repos via CLI.
func (b *HybridBridge) ListThreads(ctx context.Context, projectID string, statuses []string, limit int, environmentID string) ([]types.T3ThreadSummary, int, error) {
	if limit <= 0 {
		limit = 50
	}

	if b.mcp.IsConnected() {
		args := map[string]any{
			"limit":       limit,
			"allProjects": projectID == "",
		}
		if projectID != "" {
			args["projectId"] = projectID
		}
		if len(statuses) > 0 {
			args["statuses"] = statuses
		}
		if environmentID != "" {
			args["environmentId"] = environmentID
		}
		var res struct {
			Threads []map[string]any `json:"threads"`
			Total   *int             `json:"total"`
		}
		if err := b.mcp.CallToolInto(ctx, "t3_thread_list", args, 20*time.Second, &res); err == nil {
			threads := make([]types.T3ThreadSummary, 0, len(res.Threads))
			for _, raw := range res.Threads {
				threads = append(threads, NormalizeThread(raw))
			}
			total := len(threads)
			if res.Total != nil {
				total = *res.Total
			}
			return threads, total, nil
		}
	}

	var localRepos []db.LocalRepoRecord
	if b.store != nil {
		if lr, err := b.store.ListLocalRepos(); err == nil {
			localRepos = lr
		}
	}

	var targetRepos []db.LocalRepoRecord
	if projectID != "" {
		for _, r := range localRepos {
			if r.ID == projectID || r.WorkspaceRoot == projectID {
				targetRepos = append(targetRepos, r)
			}
		}
	} else {
		n := len(localRepos)
		if n > maxCLIReposThreadScan {
			n = maxCLIReposThreadScan
		}
		targetRepos = localRepos[:n]
	}

	collected := make([]types.T3ThreadSummary, 0)
	for _, repo := range targetRepos {
		list, err := b.cli.ListThreads(ctx, repo.WorkspaceRoot)
		if err != nil {
			continue
		}
		for _, t := range list {
			title := repo.Title
			t.ProjectName = &title
			collected = append(collected, t)
		}
	}

	sort.SliceStable(collected, func(i, j int) bool {
		return types.DerefStr(collected[i].UpdatedAt) > types.DerefStr(collected[j].UpdatedAt)
	})

	filtered := collected
	if len(statuses) > 0 {
		statusSet := make(map[string]struct{}, len(statuses))
		for _, s := range statuses {
			statusSet[s] = struct{}{}
		}
		filtered = make([]types.T3ThreadSummary, 0, len(collected))
		for _, t := range collected {
			if _, ok := statusSet[t.Status]; ok {
				filtered = append(filtered, t)
			}
		}
	}

	total := len(filtered)
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	if filtered == nil {
		filtered = []types.T3ThreadSummary{}
	}
	return filtered, total, nil
}

// ReadThread reads thread details and messages via MCP `t3_thread_read` or falls back to CLI `t3 thread show`.
func (b *HybridBridge) ReadThread(ctx context.Context, threadID string, view string, limit int, environmentID string) (types.T3ThreadDetail, error) {
	if view == "" {
		view = "messages"
	}
	mcpLimit := limit
	if mcpLimit <= 0 {
		mcpLimit = 40
	}
	cliLimit := limit
	if cliLimit <= 0 {
		cliLimit = 30
	}

	if b.mcp.IsConnected() {
		args := map[string]any{
			"threadId":        threadID,
			"view":            view,
			"limit":           mcpLimit,
			"maxCharsPerItem": 12000,
		}
		if environmentID != "" {
			args["environmentId"] = environmentID
		}
		var res struct {
			Thread     map[string]any   `json:"thread"`
			Items      []map[string]any `json:"items"`
			RecentRuns []map[string]any `json:"recentRuns"`
		}
		if err := b.mcp.CallToolInto(ctx, "t3_thread_read", args, 25*time.Second, &res); err == nil {
			items := make([]map[string]any, len(res.Items))
			copy(items, res.Items)
			sort.SliceStable(items, func(i, j int) bool {
				return intVal(items[i]["position"]) < intVal(items[j]["position"])
			})

			messages := make([]types.T3ThreadMessage, 0, len(items))
			for _, item := range items {
				itemType := stringVal(item["type"])
				role := itemType
				switch itemType {
				case "user_message":
					role = "user"
				case "assistant_message":
					role = "assistant"
				case "":
					role = "activity"
				}
				text := stringVal(item["text"])
				if text == "" {
					text = stringVal(item["title"])
				}
				messages = append(messages, types.T3ThreadMessage{
					ID:        optStringPtr(item["itemId"]),
					Role:      role,
					Type:      optStringPtr(item["type"]),
					RunID:     optStringPtr(item["runId"]),
					Text:      text,
					Timestamp: optStringPtr(item["updatedAt"]),
					Status:    optStringPtr(item["status"]),
					Truncated: boolVal(item["textTruncated"]),
				})
			}

			recentRuns := res.RecentRuns
			if recentRuns == nil {
				recentRuns = []map[string]any{}
			}
			return types.T3ThreadDetail{
				Thread:     NormalizeThread(res.Thread),
				Messages:   messages,
				RecentRuns: recentRuns,
				Source:     types.ThreadDetailSourceMCP,
			}, nil
		}
	}

	return b.cli.ShowThread(ctx, threadID, cliLimit)
}

// LaunchThread starts a new T3 thread via MCP `t3_thread_launch` or falls back to CLI `t3 thread start`.
func (b *HybridBridge) LaunchThread(
	ctx context.Context,
	projectID, projectPath, environmentID, title, prompt, worktreeBase, branch, providerInstanceID, model string,
	modelOptions map[string]any,
	runtimeMode string,
) (threadID string, link string, source string, resolvedProjectID string, err error) {
	if b.mcp.IsConnected() {
		args := map[string]any{
			"title":   title,
			"message": prompt,
		}
		if projectID != "" {
			args["projectId"] = projectID
		} else {
			args["scratch"] = true
		}
		if environmentID != "" {
			args["environmentId"] = environmentID
		}
		if runtimeMode != "" {
			args["runtimeMode"] = runtimeMode
		}
		if providerInstanceID != "" && model != "" {
			sel := map[string]any{
				"instanceId": providerInstanceID,
				"model":      model,
			}
			if len(modelOptions) > 0 {
				sel["options"] = modelOptions
			}
			args["modelSelection"] = sel
		}
		if worktreeBase != "" {
			ws := map[string]any{
				"type":            "worktree",
				"baseRef":         worktreeBase,
				"startFromOrigin": strings.Contains(worktreeBase, "/"),
			}
			if branch != "" {
				ws["branch"] = branch
			}
			args["workspaceStrategy"] = ws
		}

		res, callErr := b.mcp.CallTool(ctx, "t3_thread_launch", args, 45*time.Second)
		if callErr != nil {
			return "", "", "", "", callErr
		}
		tid := firstNonEmptyString(
			stringVal(res["threadId"]),
			nestedString(res, "thread", "threadId"),
			stringVal(res["id"]),
			nestedString(res, "thread", "id"),
		)
		if tid == "" {
			return "", "", "", "", errors.New("t3_thread_launch returned no threadId.")
		}
		lnk := firstNonEmptyString(
			stringVal(res["link"]),
			nestedString(res, "thread", "link"),
		)
		resolved := firstNonEmptyString(
			stringVal(res["projectId"]),
			nestedString(res, "thread", "projectId"),
			projectID,
		)
		return tid, lnk, "mcp", resolved, nil
	}

	projectTarget := firstNonEmptyString(projectPath, projectID)
	if projectTarget == "" {
		return "", "", "", "", errors.New("CLI mode requires a registered repo workspace path to start a thread.")
	}
	started, cliErr := b.cli.StartThread(ctx, CLIStartThreadOptions{
		Project:  projectTarget,
		Message:  prompt,
		Title:    title,
		Worktree: worktreeBase,
		Branch:   branch,
		Provider: providerInstanceID,
		Model:    model,
		Options:  modelOptions,
	})
	if cliErr != nil {
		return "", "", "", "", cliErr
	}
	resolved := firstNonEmptyString(
		stringVal(started.Raw["projectId"]),
		nestedString(started.Raw, "thread", "projectId"),
		projectID,
	)
	return started.ThreadID, types.DerefStr(started.Link), "cli", resolved, nil
}

// SendThreadMessage sends a follow-up message to a thread via MCP `t3_thread_send` or CLI `t3 thread send`.
func (b *HybridBridge) SendThreadMessage(ctx context.Context, threadID string, message string, mode types.SendMode, freshContext bool, environmentID string) (map[string]any, error) {
	if b.mcp.IsConnected() {
		if mode == "" {
			mode = types.SendModeAuto
		}
		args := map[string]any{
			"threadId": threadID,
			"message":  message,
			"mode":     string(mode),
		}
		if freshContext {
			args["freshContext"] = true
		}
		if environmentID != "" {
			args["environmentId"] = environmentID
		}
		return b.mcp.CallTool(ctx, "t3_thread_send", args, 30*time.Second)
	}
	return b.cli.SendThread(ctx, threadID, message)
}

// InterruptThread interrupts a running thread via MCP `t3_thread_interrupt`.
func (b *HybridBridge) InterruptThread(ctx context.Context, threadID string, reason string, environmentID string) (map[string]any, error) {
	if !b.mcp.IsConnected() {
		return nil, errors.New("Interrupting a running T3 thread requires T3 MCP OAuth connection.")
	}
	args := map[string]any{"threadId": threadID}
	if reason != "" {
		args["reason"] = reason
	}
	if environmentID != "" {
		args["environmentId"] = environmentID
	}
	return b.mcp.CallTool(ctx, "t3_thread_interrupt", args, defaultMCPCallTimeout)
}

// OrganizeThread performs a thread organization action via MCP `t3_thread_organize`.
func (b *HybridBridge) OrganizeThread(ctx context.Context, threadID string, action types.OrganizeAction, environmentID string) (map[string]any, error) {
	if !b.mcp.IsConnected() {
		return nil, errors.New("Organizing threads requires T3 MCP OAuth connection.")
	}
	args := map[string]any{
		"threadId": threadID,
		"action":   string(action),
	}
	if environmentID != "" {
		args["environmentId"] = environmentID
	}
	return b.mcp.CallTool(ctx, "t3_thread_organize", args, defaultMCPCallTimeout)
}

// GetCapabilities fetches provider capabilities and features with 120s caching and single-flight coalescing,
// along with linked environments.
func (b *HybridBridge) GetCapabilities(ctx context.Context, refresh bool) (types.CapabilitiesResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	envCh := make(chan []types.LinkedEnvironmentSummary, 1)
	go func() {
		envs, _ := b.ListLinkedEnvironments(ctx)
		if envs == nil {
			envs = []types.LinkedEnvironmentSummary{}
		}
		envCh <- envs
	}()

	now := time.Now()
	b.mu.Lock()
	if !refresh && b.cachedCapabilities != nil && now.Sub(b.cachedCapabilities.fetchedAt) < capabilitiesCacheTTL {
		providers := cloneProviders(b.cachedCapabilities.providers)
		features := cloneMap(b.cachedCapabilities.features)
		b.mu.Unlock()
		return types.CapabilitiesResponse{
			Providers:    providers,
			Features:     features,
			Environments: <-envCh,
			Cached:       true,
		}, nil
	}

	if !b.mcp.IsConnected() {
		b.mu.Unlock()
		return types.CapabilitiesResponse{
			Providers:    []types.ProviderCapabilitySummary{},
			Features:     map[string]any{},
			Environments: <-envCh,
			Cached:       false,
		}, nil
	}

	if b.capabilitiesInFlight != nil {
		flight := b.capabilitiesInFlight
		b.mu.Unlock()

		select {
		case <-flight.done:
			envs := <-envCh
			if flight.err != nil {
				return types.CapabilitiesResponse{
					Providers:    []types.ProviderCapabilitySummary{},
					Features:     map[string]any{},
					Environments: envs,
					Cached:       false,
				}, flight.err
			}
			return types.CapabilitiesResponse{
				Providers:    cloneProviders(flight.providers),
				Features:     cloneMap(flight.features),
				Environments: envs,
				Cached:       false,
			}, nil
		case <-ctx.Done():
			return types.CapabilitiesResponse{
				Providers:    []types.ProviderCapabilitySummary{},
				Features:     map[string]any{},
				Environments: []types.LinkedEnvironmentSummary{},
				Cached:       false,
			}, ctx.Err()
		}
	}

	flight := &capabilitiesFlight{done: make(chan struct{})}
	b.capabilitiesInFlight = flight
	b.mu.Unlock()

	var rawRes struct {
		Providers []types.ProviderCapabilitySummary `json:"providers"`
		Features  map[string]any                    `json:"features"`
	}
	// Detach cancellation so one cancelled caller does not abort coalesced waiters;
	// CallToolInto enforces the 90s timeout.
	fetchErr := b.mcp.CallToolInto(context.WithoutCancel(ctx), "orchestrator_capabilities", map[string]any{}, 90*time.Second, &rawRes)

	providers := normalizeProviders(rawRes.Providers)
	features := rawRes.Features
	if features == nil {
		features = map[string]any{}
	}

	b.mu.Lock()
	if fetchErr == nil {
		b.cachedCapabilities = &cachedCapabilitiesEntry{
			providers: cloneProviders(providers),
			features:  cloneMap(features),
			fetchedAt: time.Now(),
		}
	}
	flight.providers = providers
	flight.features = features
	flight.err = fetchErr
	b.capabilitiesInFlight = nil
	close(flight.done)
	b.mu.Unlock()

	envs := <-envCh
	if fetchErr != nil {
		return types.CapabilitiesResponse{
			Providers:    []types.ProviderCapabilitySummary{},
			Features:     map[string]any{},
			Environments: envs,
			Cached:       false,
		}, fetchErr
	}
	return types.CapabilitiesResponse{
		Providers:    providers,
		Features:     features,
		Environments: envs,
		Cached:       false,
	}, nil
}

// ListLinkedEnvironments lists linked environments via MCP `t3_environment_links` or CLI `t3 environment list`.
func (b *HybridBridge) ListLinkedEnvironments(ctx context.Context) ([]types.LinkedEnvironmentSummary, error) {
	if b.mcp.IsConnected() {
		var res struct {
			Links []types.LinkedEnvironmentSummary `json:"links"`
		}
		if err := b.mcp.CallToolInto(ctx, "t3_environment_links", map[string]any{}, 15*time.Second, &res); err == nil {
			if res.Links == nil {
				return []types.LinkedEnvironmentSummary{}, nil
			}
			return res.Links, nil
		}
	}
	envs, err := b.cli.ListEnvironments(ctx)
	if err != nil || envs == nil {
		return []types.LinkedEnvironmentSummary{}, nil
	}
	return envs, nil
}

// ListT3Schedules queries native T3 scheduled tasks across up to 25 repos (parallel) with a 20s cache.
func (b *HybridBridge) ListT3Schedules(ctx context.Context, repos []types.RepoSummary, forceRefresh bool) ([]types.UnifiedSchedule, error) {
	if !b.mcp.IsConnected() {
		return []types.UnifiedSchedule{}, nil
	}

	now := time.Now()
	b.mu.RLock()
	if !forceRefresh && b.cachedT3Schedules != nil && now.Sub(b.cachedT3Schedules.fetchedAt) < t3SchedulesCacheTTL {
		out := make([]types.UnifiedSchedule, len(b.cachedT3Schedules.items))
		copy(out, b.cachedT3Schedules.items)
		b.mu.RUnlock()
		return out, nil
	}
	b.mu.RUnlock()

	repoMap := make(map[string]types.RepoSummary, len(repos))
	for _, r := range repos {
		repoMap[r.ID] = r
	}

	targets := make([]string, 0, maxT3ScheduleRepoQuery)
	limit := len(repos)
	if limit > maxT3ScheduleRepoQuery {
		limit = maxT3ScheduleRepoQuery
	}
	for i := 0; i < limit; i++ {
		targets = append(targets, repos[i].ID)
	}
	if len(targets) == 0 {
		targets = []string{""}
	}

	var (
		wg        sync.WaitGroup
		collMu    sync.Mutex
		collected = make(map[string]types.UnifiedSchedule)
	)

	for _, targetID := range targets {
		wg.Add(1)
		go func(pid string) {
			defer wg.Done()
			args := map[string]any{}
			if pid != "" {
				args["projectId"] = pid
			}
			var res struct {
				Tasks []map[string]any `json:"tasks"`
			}
			if err := b.mcp.CallToolInto(ctx, "list_scheduled_tasks", args, 15*time.Second, &res); err != nil {
				return
			}
			for _, task := range res.Tasks {
				id := firstNonEmptyString(stringVal(task["scheduledTaskId"]), stringVal(task["id"]))
				if id == "" {
					continue
				}
				taskPID := firstNonEmptyString(stringVal(task["projectId"]), pid)
				var repoIDPtr, repoNamePtr, repoPathPtr *string
				if taskPID != "" {
					p := taskPID
					repoIDPtr = &p
				}
				if repo, ok := repoMap[taskPID]; ok {
					t := repo.Title
					repoNamePtr = &t
					if repo.WorkspaceRoot != "" {
						w := repo.WorkspaceRoot
						repoPathPtr = &w
					}
				} else if taskPID != "" {
					p := taskPID
					repoNamePtr = &p
				} else {
					def := "Default project"
					repoNamePtr = &def
				}

				rawSched, _ := task["schedule"].(map[string]any)
				trigger := parseT3ScheduleTrigger(rawSched)
				enabled := true
				if _, exists := task["enabled"]; exists && task["enabled"] != nil {
					enabled = boolVal(task["enabled"])
				}
				title := stringVal(task["title"])
				if title == "" {
					title = "T3 Scheduled Task"
				}

				sched := types.UnifiedSchedule{
					ID:                 id,
					Backend:            types.ScheduleBackendT3,
					Title:              title,
					Enabled:            enabled,
					RepoID:             repoIDPtr,
					RepoName:           repoNamePtr,
					RepoPath:           repoPathPtr,
					BlueprintID:        nil,
					Prompt:             stringVal(task["prompt"]),
					Trigger:            trigger,
					WorktreeBase:       nil,
					BranchPrefix:       nil,
					ProviderInstanceID: nil,
					Model:              nil,
					RuntimeMode:        nil,
					EnvironmentID:      nil,
					NextRunAt:          optStringPtr(task["nextRunAt"]),
					LastRunAt:          optStringPtr(task["lastRunAt"]),
					LastRunStatus:      optStringPtr(task["lastRunStatus"]),
					LastJobID:          nil,
					BoundThreadID:      optStringPtr(task["boundThreadId"]),
					WebhookURL:         optStringPtr(task["webhookUrl"]),
					CreatedAt:          optStringPtr(task["createdAt"]),
					UpdatedAt:          optStringPtr(task["updatedAt"]),
				}

				collMu.Lock()
				if _, exists := collected[id]; !exists {
					collected[id] = sched
				}
				collMu.Unlock()
			}
		}(targetID)
	}
	wg.Wait()

	items := make([]types.UnifiedSchedule, 0, len(collected))
	for _, s := range collected {
		items = append(items, s)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].ID < items[j].ID
	})

	b.mu.Lock()
	b.cachedT3Schedules = &cachedT3SchedulesEntry{
		items:     items,
		fetchedAt: now,
	}
	b.mu.Unlock()

	out := make([]types.UnifiedSchedule, len(items))
	copy(out, items)
	return out, nil
}

// CreateT3Schedule creates a native T3 scheduled task via MCP `schedule_task`.
func (b *HybridBridge) CreateT3Schedule(ctx context.Context, req types.CreateScheduleRequest, repo types.RepoSummary) (types.UnifiedSchedule, error) {
	if !b.mcp.IsConnected() {
		return types.UnifiedSchedule{}, errors.New("Creating native T3 schedules requires T3 Code MCP OAuth connection.")
	}

	scheduleObj, err := buildT3ScheduleObject(req.Trigger)
	if err != nil {
		return types.UnifiedSchedule{}, err
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	projectID := strings.TrimSpace(repo.ID)
	if projectID == "" && req.RepoID != nil {
		projectID = strings.TrimSpace(*req.RepoID)
	}

	args := map[string]any{
		"title":               req.Title,
		"prompt":              req.Prompt,
		"schedule":            scheduleObj,
		"enabled":             enabled,
		"bindToCurrentThread": false,
		"freshSession":        true,
	}
	if projectID != "" {
		args["projectId"] = projectID
	}
	if req.EnvironmentID != nil && *req.EnvironmentID != "" {
		args["environmentId"] = *req.EnvironmentID
	}

	b.mu.Lock()
	b.cachedT3Schedules = nil
	b.mu.Unlock()

	res, err := b.mcp.CallTool(ctx, "schedule_task", args, defaultMCPCallTimeout)
	if err != nil {
		return types.UnifiedSchedule{}, err
	}

	id := firstNonEmptyString(
		stringVal(res["scheduledTaskId"]),
		stringVal(res["id"]),
		fmt.Sprintf("t3-sched-%d", time.Now().UnixMilli()),
	)

	nextRunAt := optStringPtr(res["nextRunAt"])
	if nextRunAt == nil {
		if computed, err := cron.ComputeNextRunAt(req.Trigger, time.Now()); err == nil {
			nextRunAt = computed
		}
	}

	var repoIDPtr, repoNamePtr, repoPathPtr *string
	if projectID != "" {
		p := projectID
		repoIDPtr = &p
	}
	repoName := strings.TrimSpace(repo.Title)
	if repoName == "" && req.RepoName != nil {
		repoName = strings.TrimSpace(*req.RepoName)
	}
	if repoName != "" {
		repoNamePtr = &repoName
	}
	repoPath := strings.TrimSpace(repo.WorkspaceRoot)
	if repoPath == "" && req.RepoPath != nil {
		repoPath = strings.TrimSpace(*req.RepoPath)
	}
	if repoPath != "" {
		repoPathPtr = &repoPath
	}

	nowISO := types.NowISO()
	return types.UnifiedSchedule{
		ID:                 id,
		Backend:            types.ScheduleBackendT3,
		Title:              req.Title,
		Enabled:            enabled,
		RepoID:             repoIDPtr,
		RepoName:           repoNamePtr,
		RepoPath:           repoPathPtr,
		BlueprintID:        nil,
		Prompt:             req.Prompt,
		Trigger:            req.Trigger,
		WorktreeBase:       nil,
		BranchPrefix:       nil,
		ProviderInstanceID: nil,
		Model:              nil,
		RuntimeMode:        nil,
		EnvironmentID:      req.EnvironmentID,
		NextRunAt:          nextRunAt,
		LastRunAt:          nil,
		LastRunStatus:      nil,
		LastJobID:          nil,
		BoundThreadID:      optStringPtr(res["boundThreadId"]),
		WebhookURL:         optStringPtr(res["webhookUrl"]),
		CreatedAt:          &nowISO,
		UpdatedAt:          &nowISO,
	}, nil
}

// DeleteT3Schedule deletes a native T3 scheduled task via MCP `delete_scheduled_task`.
func (b *HybridBridge) DeleteT3Schedule(ctx context.Context, scheduleID string) (bool, error) {
	if !b.mcp.IsConnected() {
		return false, errors.New("Deleting native T3 schedules requires T3 Code MCP OAuth connection.")
	}
	b.mu.Lock()
	b.cachedT3Schedules = nil
	b.mu.Unlock()

	if _, err := b.mcp.CallTool(ctx, "delete_scheduled_task", map[string]any{
		"scheduledTaskId": scheduleID,
	}, defaultMCPCallTimeout); err != nil {
		return false, err
	}
	return true, nil
}

// RunT3ScheduleNow triggers immediate execution of a native T3 scheduled task via MCP `run_scheduled_task_now`.
func (b *HybridBridge) RunT3ScheduleNow(ctx context.Context, scheduleID string) (map[string]any, error) {
	if !b.mcp.IsConnected() {
		return nil, errors.New("Triggering native T3 schedules requires T3 Code MCP OAuth connection.")
	}
	return b.mcp.CallTool(ctx, "run_scheduled_task_now", map[string]any{
		"taskId": scheduleID,
	}, defaultMCPCallTimeout)
}

// ListWorkflows queries durable workflows and pending questions via the co-located `t3` CLI.
// Degrades gracefully with Enabled=false and empty slices when the CLI is missing or workflows are off.
func (b *HybridBridge) ListWorkflows(ctx context.Context) (types.WorkflowsResponse, error) {
	enabled, runs, message, err := b.cli.ListWorkflows(ctx, "", 50)
	if err != nil {
		return types.WorkflowsResponse{
			Enabled:   false,
			Runs:      []types.WorkflowRunSummary{},
			Questions: []map[string]any{},
			Message:   err.Error(),
		}, nil
	}

	b.mu.Lock()
	b.cachedWorkflowsEnabled = types.BoolPtr(enabled)
	b.mu.Unlock()

	questions := []map[string]any{}
	if enabled {
		questions = b.cli.ListWorkflowQuestions(ctx)
	}
	if runs == nil {
		runs = []types.WorkflowRunSummary{}
	}
	if questions == nil {
		questions = []map[string]any{}
	}

	return types.WorkflowsResponse{
		Enabled:   enabled,
		Runs:      runs,
		Questions: questions,
		Message:   message,
	}, nil
}

// StartWorkflow launches a durable workflow via `t3 workflow start`.
func (b *HybridBridge) StartWorkflow(ctx context.Context, req types.StartWorkflowRequest) (map[string]any, error) {
	if strings.TrimSpace(req.Workflow) == "" || strings.TrimSpace(req.Key) == "" {
		return nil, errors.New("workflow and key are required.")
	}
	return b.cli.StartWorkflow(ctx, req.Workflow, req.Key, req.Input)
}

// SignalWorkflow sends a signal to a waiting durable workflow via `t3 workflow signal`.
func (b *HybridBridge) SignalWorkflow(ctx context.Context, req types.SignalWorkflowRequest) (types.OKResponse, error) {
	if strings.TrimSpace(req.RunID) == "" || strings.TrimSpace(req.Wait) == "" {
		return types.OKResponse{}, errors.New("runId and wait are required.")
	}
	return b.cli.SignalWorkflow(ctx, req)
}

// ---- Schedule & Capability helpers ----

func buildT3ScheduleObject(trigger types.ScheduleTrigger) (map[string]any, error) {
	switch trigger.Type {
	case types.TriggerTypeInterval:
		everyMs := trigger.EveryMs
		if everyMs < 60_000 {
			everyMs = 60_000
		}
		return map[string]any{
			"type":    "interval",
			"everyMs": everyMs,
		}, nil
	case types.TriggerTypeFixedTime:
		obj := map[string]any{
			"type":      "fixed_time",
			"timeOfDay": trigger.TimeOfDay,
		}
		if len(trigger.Weekdays) > 0 {
			obj["weekdays"] = trigger.Weekdays
		}
		return obj, nil
	case types.TriggerTypeOnce:
		return map[string]any{
			"type":  "once",
			"runAt": trigger.RunAt,
		}, nil
	case types.TriggerTypeWebhook:
		obj := map[string]any{"type": "webhook"}
		if len(trigger.Filters) > 0 {
			obj["filters"] = trigger.Filters
		}
		return obj, nil
	default:
		return nil, errors.New(`Native T3 Code schedules support interval, fixed_time, once, and webhook. Use backend="factory" for full cron expressions and multi-stage blueprints.`)
	}
}

func parseT3ScheduleTrigger(raw map[string]any) types.ScheduleTrigger {
	if raw == nil {
		return types.ScheduleTrigger{
			Type:      types.TriggerTypeFixedTime,
			TimeOfDay: "08:00",
		}
	}
	kind := stringVal(raw["type"])
	if kind == "" {
		kind = "fixed_time"
	}

	switch types.ScheduleTriggerType(kind) {
	case types.TriggerTypeInterval:
		return types.ScheduleTrigger{
			Type:    types.TriggerTypeInterval,
			EveryMs: int64Val(raw["everyMs"], 3_600_000),
		}
	case types.TriggerTypeOnce:
		return types.ScheduleTrigger{
			Type:  types.TriggerTypeOnce,
			RunAt: stringVal(raw["runAt"]),
		}
	case types.TriggerTypeWebhook:
		var filters []types.WebhookFilter
		if rawFilters, ok := raw["filters"].([]any); ok {
			filters = make([]types.WebhookFilter, 0, len(rawFilters))
			for _, rf := range rawFilters {
				m, ok := rf.(map[string]any)
				if !ok {
					continue
				}
				filters = append(filters, types.WebhookFilter{
					Path:  stringVal(m["path"]),
					Op:    stringVal(m["op"]),
					Value: m["value"],
				})
			}
		}
		return types.ScheduleTrigger{
			Type:    types.TriggerTypeWebhook,
			Filters: filters,
		}
	default:
		timeOfDay := stringVal(raw["timeOfDay"])
		if timeOfDay == "" {
			timeOfDay = "08:00"
		}
		var weekdays []int
		if rawDays, ok := raw["weekdays"].([]any); ok {
			weekdays = make([]int, 0, len(rawDays))
			for _, d := range rawDays {
				weekdays = append(weekdays, intVal(d))
			}
		}
		return types.ScheduleTrigger{
			Type:      types.TriggerTypeFixedTime,
			TimeOfDay: timeOfDay,
			Weekdays:  weekdays,
		}
	}
}

func normalizeProviders(in []types.ProviderCapabilitySummary) []types.ProviderCapabilitySummary {
	if len(in) == 0 {
		return []types.ProviderCapabilitySummary{}
	}
	out := make([]types.ProviderCapabilitySummary, len(in))
	for i, p := range in {
		if p.Models == nil {
			p.Models = []types.ProviderModelInfo{}
		}
		if p.Constraints == nil {
			p.Constraints = []string{}
		}
		out[i] = p
	}
	return out
}

func cloneProviders(in []types.ProviderCapabilitySummary) []types.ProviderCapabilitySummary {
	if len(in) == 0 {
		return []types.ProviderCapabilitySummary{}
	}
	out := make([]types.ProviderCapabilitySummary, len(in))
	for i, p := range in {
		cp := p
		if p.Models != nil {
			cp.Models = make([]types.ProviderModelInfo, len(p.Models))
			copy(cp.Models, p.Models)
		} else {
			cp.Models = []types.ProviderModelInfo{}
		}
		if p.Constraints != nil {
			cp.Constraints = make([]string, len(p.Constraints))
			copy(cp.Constraints, p.Constraints)
		} else {
			cp.Constraints = []string{}
		}
		out[i] = cp
	}
	return out
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
