package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/jusso-dev/t3-software-factory/internal/db"
	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// ToolDefinition describes an MCP tool exposed by tools/list.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolContent represents a single content entry in a tools/call result.
type ToolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ToolCallResult matches the MCP CallToolResult wire shape.
type ToolCallResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

var readOnlyTools = map[string]bool{
	"factory_status":          true,
	"factory_repos_list":      true,
	"factory_capabilities":    true,
	"factory_blueprints_list": true,
	"factory_jobs_list":       true,
	"factory_job_get":         true,
	"factory_job_logs":        true,
	"factory_threads_list":    true,
	"factory_thread_read":     true,
	"factory_schedules_list":  true,
	"factory_workflows_list":  true,
}

// IsReadOnlyTool reports whether the named MCP tool is among the 11 tools allowed
// for API keys with the "reader" role.
func IsReadOnlyTool(name string) bool {
	return readOnlyTools[name]
}

// AllToolDefinitions returns the complete ordered list of all 24 factory_* MCP tool schemas.
func AllToolDefinitions() []ToolDefinition {
	runtimeModeEnum := []string{"approval-required", "auto-accept-edits", "auto", "full-access"}
	sendModeEnum := []string{"auto", "queue", "steer", "restart"}
	jobStatusEnum := []string{"queued", "dispatching", "running", "waiting_input", "succeeded", "failed", "cancelled"}
	backendEnum := []string{"factory", "t3"}

	return []ToolDefinition{
		{
			Name:        "factory_status",
			Description: "Get overall T3 Software Factory health, T3 Code connection mode (mcp+cli / mcp / cli), active jobs, schedules, and concurrency config.",
			InputSchema: objectSchema(map[string]any{}, nil),
		},
		{
			Name:        "factory_repos_list",
			Description: "List code repositories registered in T3 Code / Software Factory.",
			InputSchema: objectSchema(map[string]any{
				"environmentId": propString("Optional linked T3 environment ID"),
			}, nil),
		},
		{
			Name:        "factory_repo_register",
			Description: "Register a local repository directory on the T3 Code host so jobs and schedules can target it.",
			InputSchema: objectSchema(map[string]any{
				"title":           propString("Repository title"),
				"workspaceRoot":   propString("Absolute path to repo directory on the T3 host"),
				"createIfMissing": propBool("Create workspace directory if missing"),
				"environmentId":   propString("Optional linked T3 environment ID"),
			}, []string{"title", "workspaceRoot"}),
		},
		{
			Name:        "factory_repo_clone",
			Description: "Clone a git repository onto the T3 Code host and register it as a Factory repo.",
			InputSchema: objectSchema(map[string]any{
				"remoteUrl":       propString("Git remote URL to clone"),
				"repository":      propString("owner/repo slug when using GitHub provider"),
				"destinationPath": propString("Destination directory path on the T3 host"),
				"title":           propString("Optional display title for the registered repo"),
				"environmentId":   propString("Optional linked T3 environment ID"),
			}, []string{"destinationPath"}),
		},
		{
			Name:        "factory_capabilities",
			Description: "List available T3 Code providers, models, model options, and linked environments.",
			InputSchema: objectSchema(map[string]any{
				"refresh": propBool("Bypass capability cache and re-query T3 Code"),
			}, nil),
		},
		{
			Name:        "factory_blueprints_list",
			Description: "List reusable Software Factory multi-stage pipeline blueprints (e.g. feature-to-pr, bugfix-worktree, nightly-repo-sweep, security-audit).",
			InputSchema: objectSchema(map[string]any{}, nil),
		},
		{
			Name:        "factory_dispatch_job",
			Description: "Dispatch a single task or multi-stage blueprint pipeline to a code repository on the hosted T3 Code server.",
			InputSchema: objectSchema(map[string]any{
				"repo":               propString("Repo ID, exact title, owner/name, or absolute workspace path"),
				"prompt":             propString("Task instructions for the agent"),
				"title":              propString("Optional job title"),
				"blueprintId":        propString("Optional blueprint ID such as feature-to-pr or security-audit"),
				"worktreeBase":       propNullableString("Git ref to branch an isolated worktree from (e.g. main or origin/main). Null runs in root."),
				"branch":             propString("Branch name for the new worktree"),
				"providerInstanceId": propString("T3 provider instance ID (e.g. claude-subscription-pool, antigravity)"),
				"model":              propString("Model slug for the chosen provider"),
				"runtimeMode":        propStringEnum("Runtime permission mode", runtimeModeEnum),
				"environmentId":      propString("Optional linked T3 environment ID"),
			}, []string{"repo", "prompt"}),
		},
		{
			Name:        "factory_sweep_repos",
			Description: "Fan out the same command or blueprint across multiple code repositories simultaneously.",
			InputSchema: objectSchema(map[string]any{
				"repos": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string", "minLength": 1},
					"minItems":    1,
					"maxItems":    30,
					"description": "Repository IDs, titles, or workspace paths",
				},
				"prompt":             propString("Task instructions for each repository"),
				"blueprintId":        propString("Optional blueprint ID"),
				"titlePrefix":        propString("Optional title prefix for fanned-out jobs"),
				"worktreeBase":       propNullableString("Git ref to branch isolated worktrees from; null runs in root"),
				"providerInstanceId": propString("T3 provider instance ID"),
				"model":              propString("Model slug for the chosen provider"),
				"runtimeMode":        propStringEnum("Runtime permission mode", runtimeModeEnum),
			}, []string{"repos", "prompt"}),
		},
		{
			Name:        "factory_jobs_list",
			Description: "List Software Factory jobs, newest first, optionally filtered by status or repository.",
			InputSchema: objectSchema(map[string]any{
				"status": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "string", "enum": jobStatusEnum},
				},
				"repo":  propString("Filter by repo ID, name, or path"),
				"limit": propInt("Maximum number of jobs to return", 1, 200),
			}, nil),
		},
		{
			Name:        "factory_job_get",
			Description: "Get detailed status, stage progress, and thread link for a specific Factory job.",
			InputSchema: objectSchema(map[string]any{
				"jobId": propString("Factory job ID"),
			}, []string{"jobId"}),
		},
		{
			Name:        "factory_job_logs",
			Description: "Read the live T3 Code message transcript for a Factory job.",
			InputSchema: objectSchema(map[string]any{
				"jobId": propString("Factory job ID"),
				"limit": propInt("Maximum number of messages to return", 1, 100),
			}, []string{"jobId"}),
		},
		{
			Name:        "factory_job_send",
			Description: "Send a follow-up instruction, steering note, or answer to a running or waiting Factory job.",
			InputSchema: objectSchema(map[string]any{
				"jobId":   propString("Factory job ID"),
				"message": propString("Follow-up message or steering instruction"),
				"mode":    propStringEnum("Delivery mode", sendModeEnum),
			}, []string{"jobId", "message"}),
		},
		{
			Name:        "factory_job_cancel",
			Description: "Cancel a queued, running, or waiting Factory job (and interrupt its T3 thread when possible).",
			InputSchema: objectSchema(map[string]any{
				"jobId":  propString("Factory job ID"),
				"reason": propString("Optional cancellation reason"),
			}, []string{"jobId"}),
		},
		{
			Name:        "factory_threads_list",
			Description: "List live T3 Code threads across repositories (including threads started outside the Factory).",
			InputSchema: objectSchema(map[string]any{
				"projectId": propString("Filter by T3 project ID"),
				"statuses": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "string"},
				},
				"limit":         propInt("Maximum number of threads to return", 1, 100),
				"environmentId": propString("Optional linked T3 environment ID"),
			}, nil),
		},
		{
			Name:        "factory_thread_read",
			Description: "Read messages or activity from any T3 Code thread by threadId.",
			InputSchema: objectSchema(map[string]any{
				"threadId":      propString("T3 thread ID"),
				"view":          propStringEnum("Transcript view", []string{"messages", "activity"}),
				"limit":         propInt("Maximum number of entries to return", 1, 100),
				"environmentId": propString("Optional linked T3 environment ID"),
			}, []string{"threadId"}),
		},
		{
			Name:        "factory_thread_send",
			Description: "Send a message to any T3 Code thread (queue, steer, auto, or restart).",
			InputSchema: objectSchema(map[string]any{
				"threadId":      propString("T3 thread ID"),
				"message":       propString("Message text"),
				"mode":          propStringEnum("Delivery mode", sendModeEnum),
				"freshContext":  propBool("Start a fresh context window when restarting"),
				"environmentId": propString("Optional linked T3 environment ID"),
			}, []string{"threadId", "message"}),
		},
		{
			Name:        "factory_schedules_list",
			Description: "List all scheduled repo actions (both Factory cron/blueprint/webhook schedules and native T3 Code schedules).",
			InputSchema: objectSchema(map[string]any{}, nil),
		},
		{
			Name:        "factory_schedule_create",
			Description: "Create a recurring, one-shot, or webhook-triggered schedule that runs an action or multi-stage blueprint on a code repository.",
			InputSchema: objectSchema(map[string]any{
				"title":  propString("Schedule title"),
				"repo":   propString("Repo ID, exact title, or absolute path"),
				"prompt": propString("Prompt to execute when triggered"),
				"backend": map[string]any{
					"type":        "string",
					"enum":        backendEnum,
					"default":     "factory",
					"description": "factory supports 5-field cron, blueprints, and signed webhooks; t3 creates native T3 Code schedules (requires T3 MCP OAuth)",
				},
				"triggerType":    propStringEnum("Schedule trigger type", []string{"cron", "interval", "fixed_time", "once", "webhook"}),
				"cronExpression": propString(`5-field cron expression (e.g. "0 7 * * 1-5") when triggerType=cron`),
				"everyMinutes": map[string]any{
					"type":        "number",
					"minimum":     1,
					"description": "Interval in minutes when triggerType=interval",
				},
				"timeOfDay": propString("HH:MM (24h) when triggerType=fixed_time"),
				"weekdays": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "integer", "minimum": 0, "maximum": 6},
					"description": "0=Sun..6=Sat for fixed_time",
				},
				"runAt":              propString("ISO timestamp when triggerType=once"),
				"blueprintId":        propString("Optional Factory blueprint ID"),
				"worktreeBase":       propNullableString("Git ref for isolated worktree; null runs in root"),
				"providerInstanceId": propString("Optional T3 provider instance ID"),
				"model":              propString("Optional model slug"),
				"enabled":            propBool("Whether the schedule starts enabled (default true)"),
			}, []string{"title", "repo", "prompt", "triggerType"}),
		},
		{
			Name:        "factory_schedule_update",
			Description: "Pause, resume, or update an existing schedule.",
			InputSchema: objectSchema(map[string]any{
				"scheduleId": propString("Schedule ID"),
				"backend": map[string]any{
					"type":    "string",
					"enum":    backendEnum,
					"default": "factory",
				},
				"enabled": propBool("Enable or pause the schedule"),
				"title":   propString("Updated schedule title"),
				"prompt":  propString("Updated schedule prompt"),
			}, []string{"scheduleId"}),
		},
		{
			Name:        "factory_schedule_trigger",
			Description: "Trigger a scheduled repo action immediately.",
			InputSchema: objectSchema(map[string]any{
				"scheduleId": propString("Schedule ID"),
				"backend": map[string]any{
					"type":    "string",
					"enum":    backendEnum,
					"default": "factory",
				},
			}, []string{"scheduleId"}),
		},
		{
			Name:        "factory_schedule_delete",
			Description: "Delete a scheduled repo action.",
			InputSchema: objectSchema(map[string]any{
				"scheduleId": propString("Schedule ID"),
				"backend": map[string]any{
					"type":    "string",
					"enum":    backendEnum,
					"default": "factory",
				},
			}, []string{"scheduleId"}),
		},
		{
			Name:        "factory_workflows_list",
			Description: "List durable T3 Code workflow runs and any open human questions (when Workflows are enabled on T3 Code).",
			InputSchema: objectSchema(map[string]any{}, nil),
		},
		{
			Name:        "factory_workflow_start",
			Description: "Start a durable T3 Code workflow run with an idempotent key.",
			InputSchema: objectSchema(map[string]any{
				"workflow": propString("Workflow name"),
				"key":      propString("Idempotent workflow run key"),
				"input": map[string]any{
					"type":                 "object",
					"additionalProperties": true,
				},
			}, []string{"workflow", "key"}),
		},
		{
			Name:        "factory_workflow_signal",
			Description: "Signal a waiting durable T3 Code workflow run or answer its question.",
			InputSchema: objectSchema(map[string]any{
				"runId": propString("Workflow run ID"),
				"wait":  propString("Wait handle or question key"),
				"value": map[string]any{
					"description": "Signal payload value",
				},
			}, []string{"runId", "wait"}),
		},
	}
}

func objectSchema(props map[string]any, required []string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func propString(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func propNullableString(desc string) map[string]any {
	return map[string]any{"type": []string{"string", "null"}, "description": desc}
}

func propStringEnum(desc string, values []string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": desc}
}

func propBool(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func propInt(desc string, minVal, maxVal int) map[string]any {
	return map[string]any{"type": "integer", "minimum": minVal, "maximum": maxVal, "description": desc}
}

func jsonToolResult(data any) ToolCallResult {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return errToolResult(err)
	}
	return ToolCallResult{
		Content: []ToolContent{{Type: "text", Text: string(b)}},
	}
}

func errToolResult(err error) ToolCallResult {
	return ToolCallResult{
		IsError: true,
		Content: []ToolContent{{Type: "text", Text: err.Error()}},
	}
}

func errTextToolResult(msg string) ToolCallResult {
	return ToolCallResult{
		IsError: true,
		Content: []ToolContent{{Type: "text", Text: msg}},
	}
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

// CallTool executes one of the 24 factory_* tools against engine, bridge, and store.
func (h *Handler) CallTool(ctx context.Context, name string, rawArgs json.RawMessage) (ToolCallResult, bool) {
	switch name {
	case "factory_status":
		overview, err := h.engine.GetOverview(ctx)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(struct {
			Connection types.T3ConnectionStatus    `json:"connection"`
			Config     types.FactoryConfigSummary  `json:"config"`
			Counts     types.FactoryOverviewCounts `json:"counts"`
		}{
			Connection: overview.Connection,
			Config:     overview.Config,
			Counts:     overview.Counts,
		}), true

	case "factory_repos_list":
		var args struct {
			EnvironmentID string `json:"environmentId"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		repos, err := h.bridge.ListRepos(ctx, args.EnvironmentID)
		if err != nil {
			return errToolResult(err), true
		}
		if repos == nil {
			repos = []types.RepoSummary{}
		}
		return jsonToolResult(struct {
			Count int                 `json:"count"`
			Repos []types.RepoSummary `json:"repos"`
		}{Count: len(repos), Repos: repos}), true

	case "factory_repo_register":
		var args types.RegisterRepoRequest
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.WorkspaceRoot) == "" {
			return errTextToolResult("title and workspaceRoot are required"), true
		}
		repo, err := h.bridge.RegisterRepo(ctx, args)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(repo), true

	case "factory_repo_clone":
		var args types.CloneRepoRequest
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.DestinationPath) == "" {
			return errTextToolResult("destinationPath is required"), true
		}
		repo, err := h.bridge.CloneAndRegisterRepo(ctx, args)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(repo), true

	case "factory_capabilities":
		var args struct {
			Refresh bool `json:"refresh"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		caps, err := h.bridge.GetCapabilities(ctx, args.Refresh)
		if err != nil {
			return errToolResult(err), true
		}
		envs, err := h.bridge.ListLinkedEnvironments(ctx)
		if err != nil || envs == nil {
			envs = []types.LinkedEnvironmentSummary{}
		}
		if caps.Providers == nil {
			caps.Providers = []types.ProviderCapabilitySummary{}
		}
		if caps.Features == nil {
			caps.Features = map[string]any{}
		}
		caps.Environments = envs
		return jsonToolResult(caps), true

	case "factory_blueprints_list":
		bps, err := h.db.ListBlueprints()
		if err != nil {
			return errToolResult(err), true
		}
		if bps == nil {
			bps = []types.Blueprint{}
		}
		return jsonToolResult(types.BlueprintsResponse{Blueprints: bps}), true

	case "factory_dispatch_job":
		var args struct {
			Repo               string               `json:"repo"`
			Prompt             string               `json:"prompt"`
			Title              string               `json:"title"`
			BlueprintID        *string              `json:"blueprintId"`
			WorktreeBase       types.NullableString `json:"worktreeBase"`
			Branch             *string              `json:"branch"`
			ProviderInstanceID *string              `json:"providerInstanceId"`
			Model              *string              `json:"model"`
			RuntimeMode        *string              `json:"runtimeMode"`
			EnvironmentID      *string              `json:"environmentId"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.Repo) == "" || strings.TrimSpace(args.Prompt) == "" {
			return errTextToolResult("repo and prompt are required"), true
		}
		var repoPath *string
		if strings.HasPrefix(args.Repo, "/") {
			p := args.Repo
			repoPath = &p
		}
		runtimeMode := args.RuntimeMode
		if runtimeMode == nil || strings.TrimSpace(*runtimeMode) == "" {
			runtimeMode = types.StrPtr("full-access")
		}
		job, err := h.engine.DispatchJob(ctx, types.DispatchJobRequest{
			RepoID:             types.StrPtr(args.Repo),
			RepoPath:           repoPath,
			RepoName:           types.StrPtr(args.Repo),
			Prompt:             args.Prompt,
			Title:              args.Title,
			BlueprintID:        args.BlueprintID,
			WorktreeBase:       args.WorktreeBase,
			Branch:             args.Branch,
			ProviderInstanceID: args.ProviderInstanceID,
			Model:              args.Model,
			RuntimeMode:        runtimeMode,
			EnvironmentID:      args.EnvironmentID,
			Source:             types.JobSourceMCP,
		})
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(job), true

	case "factory_sweep_repos":
		var args struct {
			Repos              []string             `json:"repos"`
			Prompt             string               `json:"prompt"`
			BlueprintID        *string              `json:"blueprintId"`
			TitlePrefix        string               `json:"titlePrefix"`
			WorktreeBase       types.NullableString `json:"worktreeBase"`
			ProviderInstanceID *string              `json:"providerInstanceId"`
			Model              *string              `json:"model"`
			RuntimeMode        *string              `json:"runtimeMode"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if len(args.Repos) == 0 || len(args.Repos) > 30 {
			return errTextToolResult("repos must contain between 1 and 30 entries"), true
		}
		if strings.TrimSpace(args.Prompt) == "" {
			return errTextToolResult("prompt is required"), true
		}
		runtimeMode := args.RuntimeMode
		if runtimeMode == nil || strings.TrimSpace(*runtimeMode) == "" {
			runtimeMode = types.StrPtr("full-access")
		}
		jobs, err := h.engine.SweepRepos(ctx, types.SweepReposRequest{
			RepoIDs:            args.Repos,
			Prompt:             args.Prompt,
			BlueprintID:        args.BlueprintID,
			TitlePrefix:        args.TitlePrefix,
			WorktreeBase:       args.WorktreeBase,
			ProviderInstanceID: args.ProviderInstanceID,
			Model:              args.Model,
			RuntimeMode:        runtimeMode,
			Source:             types.JobSourceMCP,
		})
		if err != nil {
			return errToolResult(err), true
		}
		if jobs == nil {
			jobs = []types.FactoryJob{}
		}
		return jsonToolResult(types.SweepReposResponse{Count: len(jobs), Jobs: jobs}), true

	case "factory_jobs_list":
		var args struct {
			Status []types.JobStatus `json:"status"`
			Repo   string            `json:"repo"`
			Limit  int               `json:"limit"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		limit := args.Limit
		if limit <= 0 {
			limit = 50
		}
		if limit > 200 {
			limit = 200
		}
		jobs, err := h.db.ListJobs(db.ListJobsOptions{
			Status: args.Status,
			RepoID: args.Repo,
			Limit:  limit,
		})
		if err != nil {
			return errToolResult(err), true
		}
		if jobs == nil {
			jobs = []types.FactoryJob{}
		}
		return jsonToolResult(struct {
			Count int                `json:"count"`
			Jobs  []types.FactoryJob `json:"jobs"`
		}{Count: len(jobs), Jobs: jobs}), true

	case "factory_job_get":
		var args struct {
			JobID string `json:"jobId"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.JobID) == "" {
			return errTextToolResult("jobId is required"), true
		}
		job, err := h.db.GetJob(args.JobID)
		if err != nil {
			return errToolResult(err), true
		}
		if job == nil {
			return errTextToolResult(fmt.Sprintf("Job %q not found.", args.JobID)), true
		}
		return jsonToolResult(job), true

	case "factory_job_logs":
		var args struct {
			JobID string `json:"jobId"`
			Limit int    `json:"limit"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.JobID) == "" {
			return errTextToolResult("jobId is required"), true
		}
		job, err := h.db.GetJob(args.JobID)
		if err != nil {
			return errToolResult(err), true
		}
		if job == nil {
			return errTextToolResult(fmt.Sprintf("Job %q not found.", args.JobID)), true
		}
		if job.ThreadID == nil || strings.TrimSpace(*job.ThreadID) == "" {
			return jsonToolResult(struct {
				Job      types.FactoryJob        `json:"job"`
				Messages []types.T3ThreadMessage `json:"messages"`
				Note     string                  `json:"note"`
			}{
				Job:      *job,
				Messages: []types.T3ThreadMessage{},
				Note:     "Job has not launched a T3 thread yet.",
			}), true
		}
		limit := args.Limit
		if limit <= 0 {
			limit = 30
		}
		if limit > 100 {
			limit = 100
		}
		detail, err := h.bridge.ReadThread(ctx, *job.ThreadID, "messages", limit, types.DerefStr(job.EnvironmentID))
		if err != nil {
			return errToolResult(err), true
		}
		if detail.Messages == nil {
			detail.Messages = []types.T3ThreadMessage{}
		}
		return jsonToolResult(struct {
			Job      types.FactoryJob        `json:"job"`
			Thread   types.T3ThreadSummary   `json:"thread"`
			Messages []types.T3ThreadMessage `json:"messages"`
		}{
			Job:      *job,
			Thread:   detail.Thread,
			Messages: detail.Messages,
		}), true

	case "factory_job_send":
		var args struct {
			JobID   string         `json:"jobId"`
			Message string         `json:"message"`
			Mode    types.SendMode `json:"mode"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.JobID) == "" || strings.TrimSpace(args.Message) == "" {
			return errTextToolResult("jobId and message are required"), true
		}
		mode := args.Mode
		if mode == "" {
			mode = types.SendModeAuto
		}
		job, err := h.engine.SendToJob(ctx, args.JobID, args.Message, mode)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(job), true

	case "factory_job_cancel":
		var args struct {
			JobID  string `json:"jobId"`
			Reason string `json:"reason"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.JobID) == "" {
			return errTextToolResult("jobId is required"), true
		}
		job, err := h.engine.CancelJob(ctx, args.JobID, args.Reason)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(job), true

	case "factory_threads_list":
		var args struct {
			ProjectID     string   `json:"projectId"`
			Statuses      []string `json:"statuses"`
			Limit         int      `json:"limit"`
			EnvironmentID string   `json:"environmentId"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		limit := args.Limit
		if limit <= 0 {
			limit = 50
		}
		if limit > 100 {
			limit = 100
		}
		threads, total, err := h.bridge.ListThreads(ctx, args.ProjectID, args.Statuses, limit, args.EnvironmentID)
		if err != nil {
			return errToolResult(err), true
		}
		if threads == nil {
			threads = []types.T3ThreadSummary{}
		}
		return jsonToolResult(types.ThreadsResponse{Threads: threads, Total: total}), true

	case "factory_thread_read":
		var args struct {
			ThreadID      string `json:"threadId"`
			View          string `json:"view"`
			Limit         int    `json:"limit"`
			EnvironmentID string `json:"environmentId"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.ThreadID) == "" {
			return errTextToolResult("threadId is required"), true
		}
		limit := args.Limit
		if limit <= 0 {
			limit = 40
		}
		if limit > 100 {
			limit = 100
		}
		view := args.View
		if view == "" {
			view = "messages"
		}
		detail, err := h.bridge.ReadThread(ctx, args.ThreadID, view, limit, args.EnvironmentID)
		if err != nil {
			return errToolResult(err), true
		}
		if detail.Messages == nil {
			detail.Messages = []types.T3ThreadMessage{}
		}
		if detail.RecentRuns == nil {
			detail.RecentRuns = []map[string]any{}
		}
		return jsonToolResult(detail), true

	case "factory_thread_send":
		var args struct {
			ThreadID      string         `json:"threadId"`
			Message       string         `json:"message"`
			Mode          types.SendMode `json:"mode"`
			FreshContext  bool           `json:"freshContext"`
			EnvironmentID string         `json:"environmentId"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.ThreadID) == "" || strings.TrimSpace(args.Message) == "" {
			return errTextToolResult("threadId and message are required"), true
		}
		mode := args.Mode
		if mode == "" {
			mode = types.SendModeAuto
		}
		res, err := h.bridge.SendThreadMessage(ctx, args.ThreadID, args.Message, mode, args.FreshContext, args.EnvironmentID)
		if err != nil {
			return errToolResult(err), true
		}
		if res == nil {
			res = map[string]any{}
		}
		return jsonToolResult(res), true

	case "factory_schedules_list":
		schedules, err := h.engine.ListUnifiedSchedules(ctx, nil)
		if err != nil {
			return errToolResult(err), true
		}
		if schedules == nil {
			schedules = []types.UnifiedSchedule{}
		}
		return jsonToolResult(struct {
			Count     int                     `json:"count"`
			Schedules []types.UnifiedSchedule `json:"schedules"`
		}{Count: len(schedules), Schedules: schedules}), true

	case "factory_schedule_create":
		var args struct {
			Title              string                    `json:"title"`
			Repo               string                    `json:"repo"`
			Prompt             string                    `json:"prompt"`
			Backend            types.ScheduleBackend     `json:"backend"`
			TriggerType        types.ScheduleTriggerType `json:"triggerType"`
			CronExpression     string                    `json:"cronExpression"`
			EveryMinutes       *float64                  `json:"everyMinutes"`
			TimeOfDay          string                    `json:"timeOfDay"`
			Weekdays           []int                     `json:"weekdays"`
			RunAt              string                    `json:"runAt"`
			BlueprintID        *string                   `json:"blueprintId"`
			WorktreeBase       types.NullableString      `json:"worktreeBase"`
			ProviderInstanceID *string                   `json:"providerInstanceId"`
			Model              *string                   `json:"model"`
			Enabled            *bool                     `json:"enabled"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.Repo) == "" || strings.TrimSpace(args.Prompt) == "" {
			return errTextToolResult("title, repo, and prompt are required"), true
		}

		var trigger types.ScheduleTrigger
		switch args.TriggerType {
		case types.TriggerTypeCron:
			if strings.TrimSpace(args.CronExpression) == "" {
				return errTextToolResult("cronExpression is required for triggerType=cron"), true
			}
			trigger = types.ScheduleTrigger{Type: types.TriggerTypeCron, Expression: strings.TrimSpace(args.CronExpression)}
		case types.TriggerTypeInterval:
			mins := 60.0
			if args.EveryMinutes != nil {
				if *args.EveryMinutes < 1 {
					return errTextToolResult("everyMinutes must be >= 1"), true
				}
				mins = *args.EveryMinutes
			}
			trigger = types.ScheduleTrigger{Type: types.TriggerTypeInterval, EveryMs: int64(math.Round(mins * 60_000))}
		case types.TriggerTypeFixedTime:
			if strings.TrimSpace(args.TimeOfDay) == "" {
				return errTextToolResult("timeOfDay (HH:MM) is required for triggerType=fixed_time"), true
			}
			trigger = types.ScheduleTrigger{Type: types.TriggerTypeFixedTime, TimeOfDay: strings.TrimSpace(args.TimeOfDay), Weekdays: args.Weekdays}
		case types.TriggerTypeOnce:
			if strings.TrimSpace(args.RunAt) == "" {
				return errTextToolResult("runAt ISO timestamp is required for triggerType=once"), true
			}
			trigger = types.ScheduleTrigger{Type: types.TriggerTypeOnce, RunAt: strings.TrimSpace(args.RunAt)}
		case types.TriggerTypeWebhook:
			trigger = types.ScheduleTrigger{Type: types.TriggerTypeWebhook}
		default:
			return errTextToolResult(fmt.Sprintf("invalid triggerType %q", args.TriggerType)), true
		}

		backend := args.Backend
		if backend == "" {
			backend = types.ScheduleBackendFactory
		}
		enabled := true
		if args.Enabled != nil {
			enabled = *args.Enabled
		}
		var repoPath *string
		if strings.HasPrefix(args.Repo, "/") {
			p := args.Repo
			repoPath = &p
		}

		created, err := h.engine.CreateSchedule(ctx, types.CreateScheduleRequest{
			Backend:            backend,
			Title:              args.Title,
			Enabled:            &enabled,
			RepoID:             types.StrPtr(args.Repo),
			RepoPath:           repoPath,
			RepoName:           types.StrPtr(args.Repo),
			BlueprintID:        args.BlueprintID,
			Prompt:             args.Prompt,
			Trigger:            trigger,
			WorktreeBase:       args.WorktreeBase,
			ProviderInstanceID: args.ProviderInstanceID,
			Model:              args.Model,
		})
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(created), true

	case "factory_schedule_update":
		var args struct {
			ScheduleID string                `json:"scheduleId"`
			Backend    types.ScheduleBackend `json:"backend"`
			Enabled    *bool                 `json:"enabled"`
			Title      *string               `json:"title"`
			Prompt     *string               `json:"prompt"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.ScheduleID) == "" {
			return errTextToolResult("scheduleId is required"), true
		}
		backend := args.Backend
		if backend == "" {
			backend = types.ScheduleBackendFactory
		}
		updated, err := h.engine.UpdateSchedule(ctx, args.ScheduleID, backend, types.UpdateScheduleRequest{
			Backend: backend,
			Enabled: args.Enabled,
			Title:   args.Title,
			Prompt:  args.Prompt,
		})
		if err != nil {
			return errToolResult(err), true
		}
		if updated == nil {
			return errTextToolResult(fmt.Sprintf("Schedule %q not found.", args.ScheduleID)), true
		}
		return jsonToolResult(updated), true

	case "factory_schedule_trigger":
		var args struct {
			ScheduleID string                `json:"scheduleId"`
			Backend    types.ScheduleBackend `json:"backend"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.ScheduleID) == "" {
			return errTextToolResult("scheduleId is required"), true
		}
		backend := args.Backend
		if backend == "" {
			backend = types.ScheduleBackendFactory
		}
		res, err := h.engine.TriggerScheduleNow(ctx, args.ScheduleID, backend, "")
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(res), true

	case "factory_schedule_delete":
		var args struct {
			ScheduleID string                `json:"scheduleId"`
			Backend    types.ScheduleBackend `json:"backend"`
		}
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.ScheduleID) == "" {
			return errTextToolResult("scheduleId is required"), true
		}
		backend := args.Backend
		if backend == "" {
			backend = types.ScheduleBackendFactory
		}
		ok, err := h.engine.DeleteSchedule(ctx, args.ScheduleID, backend)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(struct {
			Deleted    bool   `json:"deleted"`
			ScheduleID string `json:"scheduleId"`
		}{Deleted: ok, ScheduleID: args.ScheduleID}), true

	case "factory_workflows_list":
		res, err := h.bridge.ListWorkflows(ctx)
		if err != nil {
			return errToolResult(err), true
		}
		if res.Runs == nil {
			res.Runs = []types.WorkflowRunSummary{}
		}
		if res.Questions == nil {
			res.Questions = []map[string]any{}
		}
		return jsonToolResult(res), true

	case "factory_workflow_start":
		var args types.StartWorkflowRequest
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.Workflow) == "" || strings.TrimSpace(args.Key) == "" {
			return errTextToolResult("workflow and key are required"), true
		}
		if args.Input == nil {
			args.Input = map[string]any{}
		}
		res, err := h.bridge.StartWorkflow(ctx, args)
		if err != nil {
			return errToolResult(err), true
		}
		if res == nil {
			res = map[string]any{}
		}
		return jsonToolResult(res), true

	case "factory_workflow_signal":
		var args types.SignalWorkflowRequest
		if err := decodeArgs(rawArgs, &args); err != nil {
			return errToolResult(err), true
		}
		if strings.TrimSpace(args.RunID) == "" || strings.TrimSpace(args.Wait) == "" {
			return errTextToolResult("runId and wait are required"), true
		}
		res, err := h.bridge.SignalWorkflow(ctx, args)
		if err != nil {
			return errToolResult(err), true
		}
		return jsonToolResult(res), true

	default:
		return ToolCallResult{}, false
	}
}
