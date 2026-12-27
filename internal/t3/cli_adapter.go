package t3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

const (
	defaultCLITimeout = 25 * time.Second
	maxCLIBufferBytes = 10 * 1024 * 1024
)

var (
	envBlockSplitRE = regexp.MustCompile(`\r?\n\s*\r?\n`)
	envHeaderRE     = regexp.MustCompile(`^(.+?)\s+\(([^)]+)\)$`)
	envStatusRE     = regexp.MustCompile(`(?i)^([^,]+),\s*access\s+([^,]+)(?:,\s*expires\s+(.+))?$`)
	workflowsOffRE  = regexp.MustCompile(`(?i)workflows are off`)
)

// CLIStatusResult represents the output of probing the co-located `t3` CLI binary.
type CLIStatusResult struct {
	Available        bool    `json:"available"`
	Version          *string `json:"version"`
	ServiceInstalled *bool   `json:"serviceInstalled"`
	ConnectEnabled   *bool   `json:"connectEnabled"`
	LANEnabled       *bool   `json:"lanEnabled"`
	MCPURL           *string `json:"mcpUrl"`
	Error            *string `json:"error"`
}

// CLIStartThreadOptions holds arguments for `t3 thread start`.
type CLIStartThreadOptions struct {
	Project  string
	Message  string
	Title    string
	Worktree string
	Branch   string
	Provider string
	Model    string
	Options  map[string]any
}

// CLIStartThreadResult holds parsed output from `t3 thread start --json`.
type CLIStartThreadResult struct {
	ThreadID string
	Link     *string
	Raw      map[string]any
}

// CLIAdapter invokes the co-located `t3` CLI binary with timeouts and optional `--base-dir`.
type CLIAdapter struct {
	bin     string
	baseDir string
}

// NewCLIAdapter creates a CLIAdapter for the given `t3` binary path and optional T3_CODE_HOME base dir.
func NewCLIAdapter(bin string, baseDir *string) *CLIAdapter {
	b := strings.TrimSpace(bin)
	if b == "" {
		b = "t3"
	}
	dir := ""
	if baseDir != nil {
		dir = strings.TrimSpace(*baseDir)
	}
	return &CLIAdapter{
		bin:     b,
		baseDir: dir,
	}
}

func (a *CLIAdapter) withBaseDir(args []string) []string {
	out := make([]string, 0, len(args)+2)
	out = append(out, args...)
	if a.baseDir != "" {
		out = append(out, "--base-dir", a.baseDir)
	}
	return out
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.limit <= 0 {
		return l.buf.Write(p)
	}
	rem := l.limit - l.buf.Len()
	if rem <= 0 {
		l.truncated = true
		return len(p), nil
	}
	if len(p) > rem {
		_, _ = l.buf.Write(p[:rem])
		l.truncated = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

func (l *limitedBuffer) String() string {
	return l.buf.String()
}

func (a *CLIAdapter) run(ctx context.Context, args []string, timeout time.Duration) (string, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, a.bin, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	stdoutBuf := &limitedBuffer{limit: maxCLIBufferBytes}
	stderrBuf := &limitedBuffer{limit: maxCLIBufferBytes}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	err := cmd.Run()
	stdout := strings.TrimSpace(stdoutBuf.String())
	stderr := strings.TrimSpace(stderrBuf.String())
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return stdout, stderr, fmt.Errorf("t3 %s timed out after %s: %w", strings.Join(args, " "), timeout, runCtx.Err())
		}
		if stderr != "" {
			return stdout, stderr, fmt.Errorf("%w: %s", err, stderr)
		}
		if stdout != "" {
			return stdout, stderr, fmt.Errorf("%w: %s", err, stdout)
		}
		return stdout, stderr, err
	}
	return stdout, stderr, nil
}

// CheckStatus probes `t3 status --json` and best-effort `t3 mcp url --json` in parallel.
// Missing binary or command failures degrade gracefully to Available=false.
func (a *CLIAdapter) CheckStatus(ctx context.Context) CLIStatusResult {
	type cmdRes struct {
		stdout string
		err    error
	}

	statusCh := make(chan cmdRes, 1)
	mcpCh := make(chan cmdRes, 1)

	go func() {
		out, _, err := a.run(ctx, a.withBaseDir([]string{"status", "--json"}), 12*time.Second)
		statusCh <- cmdRes{stdout: out, err: err}
	}()
	go func() {
		out, _, err := a.run(ctx, a.withBaseDir([]string{"mcp", "url", "--json"}), 12*time.Second)
		mcpCh <- cmdRes{stdout: out, err: err}
	}()

	statusRes := <-statusCh
	mcpRes := <-mcpCh

	if statusRes.err != nil {
		return CLIStatusResult{
			Available: false,
			Error:     types.StrPtr(statusRes.err.Error()),
		}
	}

	var parsed struct {
		Service *struct {
			Installed        *bool   `json:"installed"`
			InstalledVersion *string `json:"installedVersion"`
		} `json:"service"`
		Connect *struct {
			Enabled *bool `json:"enabled"`
		} `json:"connect"`
		LAN *struct {
			Enabled *bool `json:"enabled"`
		} `json:"lan"`
	}
	if err := json.Unmarshal([]byte(statusRes.stdout), &parsed); err != nil {
		return CLIStatusResult{
			Available: false,
			Error:     types.StrPtr(fmt.Sprintf("parse t3 status --json: %v", err)),
		}
	}

	var mcpURL *string
	if mcpRes.err == nil && mcpRes.stdout != "" {
		var mcpParsed struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(mcpRes.stdout), &mcpParsed); err == nil && strings.TrimSpace(mcpParsed.URL) != "" {
			u := strings.TrimSpace(mcpParsed.URL)
			mcpURL = &u
		}
	}

	res := CLIStatusResult{
		Available: true,
		MCPURL:    mcpURL,
	}
	if parsed.Service != nil {
		res.Version = parsed.Service.InstalledVersion
		res.ServiceInstalled = parsed.Service.Installed
	}
	if parsed.Connect != nil {
		res.ConnectEnabled = parsed.Connect.Enabled
	}
	if parsed.LAN != nil {
		res.LANEnabled = parsed.LAN.Enabled
	}
	return res
}

// ListThreads invokes `t3 thread list --project <projectRef> --json`.
func (a *CLIAdapter) ListThreads(ctx context.Context, projectRef string) ([]types.T3ThreadSummary, error) {
	stdout, _, err := a.run(
		ctx,
		a.withBaseDir([]string{"thread", "list", "--project", projectRef, "--json"}),
		20*time.Second,
	)
	if err != nil {
		return nil, err
	}
	if stdout == "" {
		return []types.T3ThreadSummary{}, nil
	}

	var rawList []map[string]any
	if err := json.Unmarshal([]byte(stdout), &rawList); err != nil {
		var wrapped struct {
			Threads []map[string]any `json:"threads"`
		}
		if wErr := json.Unmarshal([]byte(stdout), &wrapped); wErr != nil {
			return nil, fmt.Errorf("parse t3 thread list output: %w", err)
		}
		rawList = wrapped.Threads
	}

	out := make([]types.T3ThreadSummary, 0, len(rawList))
	for _, raw := range rawList {
		out = append(out, NormalizeThread(raw))
	}
	return out, nil
}

// ShowThread invokes `t3 thread show <threadId> --messages <N> --json`.
func (a *CLIAdapter) ShowThread(ctx context.Context, threadID string, messages int) (types.T3ThreadDetail, error) {
	if messages <= 0 {
		messages = 30
	}
	stdout, _, err := a.run(
		ctx,
		a.withBaseDir([]string{"thread", "show", threadID, "--messages", strconv.Itoa(messages), "--json"}),
		20*time.Second,
	)
	if err != nil {
		return types.T3ThreadDetail{}, err
	}

	var parsed struct {
		Thread   map[string]any `json:"thread"`
		Messages []struct {
			Role  string  `json:"role"`
			RunID *string `json:"runId"`
			Text  string  `json:"text"`
		} `json:"messages"`
		Error *string `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return types.T3ThreadDetail{}, fmt.Errorf("parse t3 thread show output: %w", err)
	}

	msgs := make([]types.T3ThreadMessage, 0, len(parsed.Messages))
	for idx, m := range parsed.Messages {
		role := m.Role
		if role == "" {
			role = "assistant"
		}
		msgType := "assistant_message"
		if m.Role == "user" {
			msgType = "user_message"
		}
		msgs = append(msgs, types.T3ThreadMessage{
			ID:        types.StrPtr(fmt.Sprintf("cli-msg-%d", idx)),
			Role:      role,
			Type:      types.StrPtr(msgType),
			RunID:     m.RunID,
			Text:      m.Text,
			Timestamp: nil,
			Status:    nil,
		})
	}

	return types.T3ThreadDetail{
		Thread:     NormalizeThread(parsed.Thread),
		Messages:   msgs,
		RecentRuns: []map[string]any{},
		Source:     types.ThreadDetailSourceCLI,
	}, nil
}

// StartThread invokes `t3 thread start ... --json [--base-dir D] <project> <message>`.
func (a *CLIAdapter) StartThread(ctx context.Context, opts CLIStartThreadOptions) (CLIStartThreadResult, error) {
	args := []string{"thread", "start"}
	if opts.Title != "" {
		args = append(args, "--title", opts.Title)
	}
	if opts.Worktree != "" {
		args = append(args, "--worktree", opts.Worktree)
	}
	if opts.Branch != "" {
		args = append(args, "--branch", opts.Branch)
	}
	if opts.Provider != "" && opts.Model != "" {
		args = append(args, "--provider", opts.Provider, "--model", opts.Model)
		if len(opts.Options) > 0 {
			keys := make([]string, 0, len(opts.Options))
			for k := range opts.Options {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := opts.Options[k]
				if v == nil {
					continue
				}
				args = append(args, "--option", fmt.Sprintf("%s=%v", k, v))
			}
		}
	}
	args = append(args, "--json")
	finalArgs := append(a.withBaseDir(args), opts.Project, opts.Message)

	stdout, _, err := a.run(ctx, finalArgs, 45*time.Second)
	if err != nil {
		return CLIStartThreadResult{}, err
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return CLIStartThreadResult{}, fmt.Errorf("parse t3 thread start output: %w", err)
	}

	threadID := firstNonEmptyString(
		stringVal(parsed["threadId"]),
		stringVal(parsed["id"]),
		nestedString(parsed, "thread", "threadId"),
		nestedString(parsed, "thread", "id"),
	)
	if threadID == "" {
		return CLIStartThreadResult{}, fmt.Errorf("t3 thread start did not return a threadId: %s", truncateStr(stdout, 200))
	}

	linkStr := firstNonEmptyString(
		stringVal(parsed["link"]),
		nestedString(parsed, "thread", "link"),
	)
	var link *string
	if linkStr != "" {
		link = &linkStr
	}

	return CLIStartThreadResult{
		ThreadID: threadID,
		Link:     link,
		Raw:      parsed,
	}, nil
}

// SendThread invokes `t3 thread send --json [--base-dir D] <threadId> <message>`.
func (a *CLIAdapter) SendThread(ctx context.Context, threadID, message string) (map[string]any, error) {
	finalArgs := append(a.withBaseDir([]string{"thread", "send", "--json"}), threadID, message)
	stdout, _, err := a.run(ctx, finalArgs, 30*time.Second)
	if err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(stdout), &parsed); err == nil && parsed != nil {
		return parsed, nil
	}
	return map[string]any{
		"ok":     true,
		"output": stdout,
	}, nil
}

// AddProject invokes `t3 project add [--title T] [--base-dir D] <workspacePath>`.
func (a *CLIAdapter) AddProject(ctx context.Context, workspacePath, title string) (string, error) {
	args := []string{"project", "add"}
	if title != "" {
		args = append(args, "--title", title)
	}
	finalArgs := append(a.withBaseDir(args), workspacePath)
	stdout, _, err := a.run(ctx, finalArgs, 20*time.Second)
	return stdout, err
}

// RemoveProject invokes `t3 project remove [--base-dir D] <projectRef>`.
func (a *CLIAdapter) RemoveProject(ctx context.Context, projectRef string) (string, error) {
	finalArgs := append(a.withBaseDir([]string{"project", "remove"}), projectRef)
	stdout, _, err := a.run(ctx, finalArgs, 20*time.Second)
	return stdout, err
}

// ListEnvironments invokes `t3 environment list` and parses blank-line-separated environment blocks.
func (a *CLIAdapter) ListEnvironments(ctx context.Context) ([]types.LinkedEnvironmentSummary, error) {
	stdout, _, err := a.run(ctx, a.withBaseDir([]string{"environment", "list"}), 15*time.Second)
	if err != nil {
		return nil, err
	}
	if stdout == "" {
		return []types.LinkedEnvironmentSummary{}, nil
	}

	blocks := envBlockSplitRE.Split(stdout, -1)
	results := make([]types.LinkedEnvironmentSummary, 0, len(blocks))
	for _, rawBlock := range blocks {
		block := strings.TrimSpace(rawBlock)
		if block == "" {
			continue
		}
		rawLines := strings.Split(block, "\n")
		lines := make([]string, len(rawLines))
		for i, l := range rawLines {
			lines[i] = strings.TrimSpace(l)
		}
		headerMatch := envHeaderRE.FindStringSubmatch(lines[0])
		if headerMatch == nil {
			continue
		}

		status := "unknown"
		var access *string
		var expiresAt *string
		if len(lines) > 1 && lines[1] != "" {
			if statusMatch := envStatusRE.FindStringSubmatch(lines[1]); statusMatch != nil {
				if s := strings.TrimSpace(statusMatch[1]); s != "" {
					status = s
				}
				if acc := strings.TrimSpace(statusMatch[2]); acc != "" {
					access = &acc
				}
				if len(statusMatch) > 3 {
					if exp := strings.TrimSpace(statusMatch[3]); exp != "" {
						expiresAt = &exp
					}
				}
			}
		}

		var envURL *string
		if len(lines) > 2 && lines[2] != "" {
			u := lines[2]
			envURL = &u
		}

		results = append(results, types.LinkedEnvironmentSummary{
			Label:         strings.TrimSpace(headerMatch[1]),
			EnvironmentID: strings.TrimSpace(headerMatch[2]),
			Status:        status,
			Access:        access,
			ExpiresAt:     expiresAt,
			URL:           envURL,
			LastError:     nil,
		})
	}
	return results, nil
}

// ListWorkflows invokes `t3 workflow list --json` and detects disabled workflows gracefully.
func (a *CLIAdapter) ListWorkflows(ctx context.Context, status string, limit int) (bool, []types.WorkflowRunSummary, string, error) {
	args := []string{"workflow", "list", "--json"}
	if status != "" {
		args = append(args, "--status", status)
	}
	if limit > 0 {
		args = append(args, "--limit", strconv.Itoa(limit))
	}

	stdout, stderr, err := a.run(ctx, a.withBaseDir(args), 15*time.Second)
	if err != nil {
		combined := strings.TrimSpace(strings.Join(nonEmptyStrings(stdout, stderr, err.Error()), "\n"))
		if workflowsOffRE.MatchString(combined) {
			return false, []types.WorkflowRunSummary{}, combined, nil
		}
		return false, []types.WorkflowRunSummary{}, "", err
	}

	combined := strings.TrimSpace(stdout + "\n" + stderr)
	if workflowsOffRE.MatchString(combined) {
		return false, []types.WorkflowRunSummary{}, combined, nil
	}
	if stdout == "" {
		return true, []types.WorkflowRunSummary{}, "", nil
	}

	var rawItems []map[string]any
	if err := json.Unmarshal([]byte(stdout), &rawItems); err != nil {
		var wrapped struct {
			Runs []map[string]any `json:"runs"`
		}
		if wErr := json.Unmarshal([]byte(stdout), &wrapped); wErr != nil {
			return false, []types.WorkflowRunSummary{}, "", fmt.Errorf("parse t3 workflow list output: %w", err)
		}
		rawItems = wrapped.Runs
	}

	runs := make([]types.WorkflowRunSummary, 0, len(rawItems))
	for _, item := range rawItems {
		id := firstNonEmptyString(stringVal(item["id"]), stringVal(item["runId"]))
		workflow := firstNonEmptyString(stringVal(item["workflow"]), stringVal(item["name"]), "workflow")
		runStatus := firstNonEmptyString(stringVal(item["status"]), "unknown")
		tags := stringSliceVal(item["tags"])
		runs = append(runs, types.WorkflowRunSummary{
			ID:        id,
			Workflow:  workflow,
			Key:       optStringPtr(item["key"]),
			Status:    runStatus,
			CreatedAt: optStringPtr(item["createdAt"]),
			UpdatedAt: optStringPtr(item["updatedAt"]),
			Subject:   optStringPtr(item["subject"]),
			Tags:      tags,
			Raw:       item,
		})
	}
	return true, runs, "", nil
}

// ListWorkflowQuestions invokes `t3 workflow questions --json` and degrades gracefully to an empty slice.
func (a *CLIAdapter) ListWorkflowQuestions(ctx context.Context) []map[string]any {
	stdout, stderr, err := a.run(ctx, a.withBaseDir([]string{"workflow", "questions", "--json"}), 15*time.Second)
	if err != nil {
		return []map[string]any{}
	}
	if workflowsOffRE.MatchString(stdout+"\n"+stderr) || stdout == "" {
		return []map[string]any{}
	}
	var parsed []map[string]any
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil || parsed == nil {
		return []map[string]any{}
	}
	return parsed
}

// StartWorkflow invokes `t3 workflow start --key <k> --input <json> --json [--base-dir D] <workflow>`.
func (a *CLIAdapter) StartWorkflow(ctx context.Context, workflow, key string, input map[string]any) (map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshal workflow input: %w", err)
	}
	args := a.withBaseDir([]string{
		"workflow",
		"start",
		"--key",
		key,
		"--input",
		string(inputBytes),
		"--json",
	})
	finalArgs := append(args, workflow)

	stdout, _, err := a.run(ctx, finalArgs, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, fmt.Errorf("parse t3 workflow start output: %w", err)
	}
	if parsed == nil {
		parsed = map[string]any{}
	}
	return parsed, nil
}

// SignalWorkflow invokes `t3 workflow signal --run <runId> --wait <wait> [--id <id>] [--base-dir D] <jsonVal>`.
func (a *CLIAdapter) SignalWorkflow(ctx context.Context, req types.SignalWorkflowRequest) (types.OKResponse, error) {
	args := []string{"workflow", "signal", "--run", req.RunID, "--wait", req.Wait}
	if req.ID != "" {
		args = append(args, "--id", req.ID)
	}
	valBytes, err := json.Marshal(req.Value)
	if err != nil {
		return types.OKResponse{}, fmt.Errorf("marshal workflow signal value: %w", err)
	}
	finalArgs := append(a.withBaseDir(args), string(valBytes))

	stdout, _, err := a.run(ctx, finalArgs, 15*time.Second)
	if err != nil {
		return types.OKResponse{}, err
	}
	return types.OKResponse{
		OK:     true,
		Output: stdout,
	}, nil
}

// NormalizeThread converts a raw T3 CLI or MCP thread object into a types.T3ThreadSummary.
func NormalizeThread(raw map[string]any) types.T3ThreadSummary {
	if raw == nil {
		return types.T3ThreadSummary{
			Title:  "Untitled thread",
			Status: "idle",
		}
	}
	threadID := firstNonEmptyString(stringVal(raw["threadId"]), stringVal(raw["id"]))
	title := stringVal(raw["title"])
	if title == "" {
		title = "Untitled thread"
	}
	status := stringVal(raw["status"])
	if status == "" {
		status = "idle"
	}

	return types.T3ThreadSummary{
		ThreadID:             threadID,
		ProjectID:            optStringPtr(raw["projectId"]),
		ProjectName:          optStringPtr(raw["projectName"]),
		Title:                title,
		Link:                 optStringPtr(raw["link"]),
		CreatedBy:            optStringPtr(raw["createdBy"]),
		CreationSource:       optStringPtr(raw["creationSource"]),
		Status:               status,
		LatestRunID:          optStringPtr(raw["latestRunId"]),
		ProviderInstanceID:   optStringPtr(raw["providerInstanceId"]),
		Model:                optStringPtr(raw["model"]),
		RuntimeMode:          optStringPtr(raw["runtimeMode"]),
		InteractionMode:      optStringPtr(raw["interactionMode"]),
		Branch:               optStringPtr(raw["branch"]),
		WorktreePath:         optStringPtr(raw["worktreePath"]),
		PullRequestCount:     intVal(raw["pullRequestCount"]),
		OpenPullRequestCount: intVal(raw["openPullRequestCount"]),
		Settled:              boolVal(raw["settled"]),
		Snoozed:              boolVal(raw["snoozed"]),
		Pinned:               boolVal(raw["pinned"]),
		WaitingForInput:      boolVal(raw["waitingForInput"]),
		BlockedOnThreadWait:  boolVal(raw["blockedOnThreadWait"]),
		ItemCount:            intVal(raw["itemCount"]),
		CreatedAt:            optStringPtr(raw["createdAt"]),
		UpdatedAt:            optStringPtr(raw["updatedAt"]),
	}
}

// ---- Value extraction helpers ----

func stringVal(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case json.Number:
		return s.String()
	case fmt.Stringer:
		return s.String()
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	case int:
		return strconv.Itoa(s)
	case int64:
		return strconv.FormatInt(s, 10)
	case bool:
		return strconv.FormatBool(s)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func optStringPtr(v any) *string {
	if v == nil {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return nil
	}
	return &s
}

func intVal(v any) int {
	if v == nil {
		return 0
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
		if f, err := n.Float64(); err == nil {
			return int(f)
		}
		return 0
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		if err != nil {
			return 0
		}
		return i
	default:
		return 0
	}
}

func int64Val(v any, fallback int64) int64 {
	if v == nil {
		return fallback
	}
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
		return fallback
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return fallback
		}
		return i
	default:
		return fallback
	}
}

func boolVal(v any) bool {
	if v == nil {
		return false
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true") || b == "1"
	case float64:
		return b != 0
	case int:
		return b != 0
	default:
		return false
	}
}

func truthyTimestampOrBool(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.TrimSpace(x) != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	default:
		return true
	}
}

func stringSliceVal(v any) []string {
	out := []string{}
	arr, ok := v.([]any)
	if !ok {
		if strArr, ok2 := v.([]string); ok2 && strArr != nil {
			cp := make([]string, len(strArr))
			copy(cp, strArr)
			return cp
		}
		return out
	}
	for _, elem := range arr {
		if s, ok := elem.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func nestedString(m map[string]any, keys ...string) string {
	cur := any(m)
	for i, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok || obj == nil {
			return ""
		}
		val, exists := obj[k]
		if !exists || val == nil {
			return ""
		}
		if i == len(keys)-1 {
			return stringVal(val)
		}
		cur = val
	}
	return ""
}

func nestedStringPtr(m map[string]any, keys ...string) *string {
	cur := any(m)
	for i, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok || obj == nil {
			return nil
		}
		val, exists := obj[k]
		if !exists || val == nil {
			return nil
		}
		if i == len(keys)-1 {
			return optStringPtr(val)
		}
		cur = val
	}
	return nil
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func nonEmptyStrings(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
