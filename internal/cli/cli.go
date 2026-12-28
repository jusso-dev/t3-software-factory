package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/config"
)

// waitPollInterval controls how frequently "dispatch --wait" and "jobs wait"
// poll /api/jobs/:id. Tests may override it for fast execution.
var waitPollInterval = 3 * time.Second

const helpText = `t3-factory - Software Factory CLI & MCP Bridge for hosted T3 Code

USAGE
  t3-factory <command> [subcommand] [flags]

GLOBAL FLAGS
  --url <url>          Factory server URL (env: T3_FACTORY_URL, default: http://127.0.0.1:4377)
  --token <token>      Factory API key (env: T3_FACTORY_TOKEN)
  --json               Emit raw JSON (recommended for agents & scripts)
  -v, --version        Show version
  -h, --help           Show help

COMMANDS
  version                                Print CLI/server version
  serve                                  Start the T3 Software Factory web UI, API, and MCP server
  mcp                                    Run a stdio MCP server proxying to the hosted Factory /mcp endpoint
  status                                 Show Factory & T3 Code connection status and active counts
  capabilities [--refresh]               List available T3 providers, models, and linked environments
  blueprints list                        List reusable multi-stage Software Factory blueprints

  repos list                             List registered repositories
  repos add <path> --title <name>        Register a repository path on the T3 Code host
  repos clone --dest <path> [--url ...] [--repo owner/name] [--title ...]

  dispatch --repo <ref> --prompt <text>  Dispatch a task or blueprint pipeline to a repo
    [--blueprint <id>] [--worktree <ref>|--no-worktree] [--branch <name>] [--provider <id>] [--model <slug>] [--wait] [--timeout 600]
  sweep --repos <r1,r2> --prompt <text>  Fan out a task/blueprint across multiple repos

  jobs list [--status ...] [--repo ...]  List Factory jobs
  jobs show <jobId>                      Show job details and stage progress
  jobs logs <jobId> [--limit 30]         Read live T3 Code transcript for a job
  jobs send <jobId> <message> [--mode auto|queue|steer|restart]
  jobs wait <jobId> [--timeout 600]      Wait until a job succeeds, fails, or needs input
  jobs cancel <jobId> [--reason ...]     Cancel a job
  jobs retry <jobId>                     Retry a previous job

  threads list [--project <id>]          List live T3 Code threads across repos
  threads read <threadId> [--limit 30]   Read thread messages
  threads send <threadId> <message> [--mode auto|queue|steer|restart]
  threads interrupt <threadId>           Interrupt a running T3 thread
  threads settle <threadId>              Mark a T3 thread settled

  schedules list                         List all Factory + native T3 Code schedules
  schedules create --title <t> --repo <r> --prompt <p> --type cron|interval|fixed_time|once|webhook
    [--cron "0 7 * * *"] [--every-min 60] [--time 07:15] [--weekdays 1,2,3,4,5] [--run-at ISO] [--blueprint <id>] [--backend factory|t3]
  schedules pause <id> [--backend factory|t3]
  schedules resume <id> [--backend factory|t3]
  schedules trigger <id> [--backend factory|t3]
  schedules delete <id> [--backend factory|t3]

  workflows list                         List durable T3 Code workflow runs & open questions
  workflows start <name> --key <k> [--input '{}']
  workflows signal <runId> --wait <name> --value <json>

  auth connect-t3 [--t3-url <url>]       Start OAuth 2.1 PKCE link to T3 Code MCP
  keys list|create|revoke                Manage scoped API keys for external agents
`

// Run executes the t3-factory CLI and returns the process exit code.
func Run(
	ctx context.Context,
	args []string,
	stdin io.Reader,
	stdout, stderr io.Writer,
	serveFn func(context.Context, []string) error,
) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	parsed := parseArgs(args)
	cmd := ""
	sub := ""
	if len(parsed.positional) > 0 {
		cmd = parsed.positional[0]
	}
	if len(parsed.positional) > 1 {
		sub = parsed.positional[1]
	}
	asJson := parsed.boolFlag("json")

	if cmd == "version" || parsed.boolFlag("version") || parsed.boolFlag("v") {
		if asJson {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]string{
				"service": "t3-software-factory",
				"version": config.Version,
			})
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "t3-software-factory %s\n", config.Version)
		return 0
	}

	if cmd == "" || cmd == "help" || parsed.boolFlag("help") {
		_, _ = io.WriteString(stdout, helpText)
		return 0
	}

	if cmd == "serve" {
		if serveFn == nil {
			_, _ = fmt.Fprintln(stderr, "serve command is not configured")
			return 1
		}
		serveArgs := stripFirstToken(args, "serve")
		if err := serveFn(ctx, serveArgs); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}

	baseURL, cloneRemoteURL := parsed.resolveURLs(os.Getenv("T3_FACTORY_URL"))
	token := parsed.strFlagOrEmpty("token")
	if token == "" {
		token = os.Getenv("T3_FACTORY_TOKEN")
	}

	if cmd == "mcp" {
		if err := RunStdioMCPBridge(ctx, StdioMCPOptions{
			FactoryURL: baseURL,
			Token:      token,
		}, stdin, stdout); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}

	client := newAPIClient(baseURL, token)

	code, err := dispatchCommand(ctx, cmd, sub, parsed, cloneRemoteURL, asJson, client, stdout)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		if code == 0 {
			return 1
		}
		return code
	}
	return code
}

func stripFirstToken(args []string, token string) []string {
	out := make([]string, 0, len(args))
	removed := false
	for _, a := range args {
		if !removed && a == token {
			removed = true
			continue
		}
		out = append(out, a)
	}
	return out
}

func dispatchCommand(
	ctx context.Context,
	cmd, sub string,
	parsed parsedArgs,
	cloneRemoteURL string,
	asJson bool,
	client *apiClient,
	stdout io.Writer,
) (int, error) {
	switch cmd {
	case "status":
		return 0, cmdStatus(ctx, client, asJson, stdout)
	case "capabilities":
		return 0, cmdCapabilities(ctx, parsed, client, asJson, stdout)
	case "blueprints":
		if sub != "" && sub != "list" {
			return 1, unknownCommandError(parsed.positional)
		}
		return 0, cmdBlueprints(ctx, client, asJson, stdout)
	case "repos":
		return 0, cmdRepos(ctx, sub, parsed, cloneRemoteURL, client, asJson, stdout)
	case "dispatch":
		return cmdDispatch(ctx, parsed, client, asJson, stdout)
	case "sweep":
		return 0, cmdSweep(ctx, parsed, client, asJson, stdout)
	case "jobs":
		return cmdJobs(ctx, sub, parsed, client, asJson, stdout)
	case "threads":
		return 0, cmdThreads(ctx, sub, parsed, client, asJson, stdout)
	case "schedules":
		return 0, cmdSchedules(ctx, sub, parsed, client, asJson, stdout)
	case "workflows":
		return 0, cmdWorkflows(ctx, sub, parsed, client, asJson, stdout)
	case "auth":
		if sub == "connect-t3" {
			return 0, cmdAuthConnectT3(ctx, parsed, client, asJson, stdout)
		}
	case "keys":
		return 0, cmdKeys(ctx, sub, parsed, client, asJson, stdout)
	}

	return 1, unknownCommandError(parsed.positional)
}

func unknownCommandError(positional []string) error {
	return fmt.Errorf("Unknown command %q. Run \"t3-factory --help\".", strings.Join(positional, " "))
}

func cmdStatus(ctx context.Context, client *apiClient, asJson bool, stdout io.Writer) error {
	raw, err := client.request(ctx, http.MethodGet, "/api/overview", nil)
	if err != nil {
		return err
	}

	var overviewRaw struct {
		Connection json.RawMessage `json:"connection"`
		Counts     json.RawMessage `json:"counts"`
	}
	if err := json.Unmarshal(raw, &overviewRaw); err != nil {
		return err
	}

	if asJson {
		return writePrettyJSON(stdout, overviewRaw)
	}

	var conn struct {
		Mode         string  `json:"mode"`
		T3BaseURL    string  `json:"t3BaseUrl"`
		MCPConnected bool    `json:"mcpConnected"`
		MCPToolCount int     `json:"mcpToolCount"`
		CLIAvailable bool    `json:"cliAvailable"`
		CLIVersion   *string `json:"cliVersion"`
	}
	var counts struct {
		ActiveJobs            int `json:"activeJobs"`
		QueuedJobs            int `json:"queuedJobs"`
		WaitingJobs           int `json:"waitingJobs"`
		ActiveT3Threads       int `json:"activeT3Threads"`
		TotalT3Threads        int `json:"totalT3Threads"`
		ReposCount            int `json:"reposCount"`
		EnabledSchedulesCount int `json:"enabledSchedulesCount"`
	}
	if len(overviewRaw.Connection) > 0 {
		_ = json.Unmarshal(overviewRaw.Connection, &conn)
	}
	if len(overviewRaw.Counts) > 0 {
		_ = json.Unmarshal(overviewRaw.Counts, &counts)
	}

	mcpStatus := "not connected"
	if conn.MCPConnected {
		mcpStatus = fmt.Sprintf("connected (%d tools)", conn.MCPToolCount)
	}
	cliStatus := "unavailable"
	if conn.CLIAvailable {
		ver := "ok"
		if conn.CLIVersion != nil && *conn.CLIVersion != "" {
			ver = *conn.CLIVersion
		}
		cliStatus = "v" + ver
	}

	_, _ = fmt.Fprintf(stdout, "T3 Software Factory (%s)\n", client.baseURL)
	_, _ = fmt.Fprintf(stdout, "  T3 Mode:       %s (%s)\n", conn.Mode, conn.T3BaseURL)
	_, _ = fmt.Fprintf(stdout, "  T3 MCP:        %s\n", mcpStatus)
	_, _ = fmt.Fprintf(stdout, "  Local t3 CLI:  %s\n", cliStatus)
	_, _ = fmt.Fprintf(stdout, "  Active Jobs:   %d running, %d queued, %d waiting\n", counts.ActiveJobs, counts.QueuedJobs, counts.WaitingJobs)
	_, _ = fmt.Fprintf(stdout, "  T3 Threads:    %d active / %d total\n", counts.ActiveT3Threads, counts.TotalT3Threads)
	_, _ = fmt.Fprintf(stdout, "  Repos / Sched: %d repos, %d active schedules\n", counts.ReposCount, counts.EnabledSchedulesCount)
	return nil
}

func cmdCapabilities(ctx context.Context, parsed parsedArgs, client *apiClient, asJson bool, stdout io.Writer) error {
	path := "/api/capabilities"
	if parsed.boolFlag("refresh") {
		path += "?refresh=1"
	}
	raw, err := client.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if asJson {
		return writePrettyRawJSON(stdout, raw)
	}

	var data struct {
		Providers []struct {
			ProviderInstanceID string `json:"providerInstanceId"`
			DisplayName        string `json:"displayName"`
			CanRunChildTask    bool   `json:"canRunChildTask"`
			Models             []any  `json:"models"`
		} `json:"providers"`
		Environments []struct {
			EnvironmentID string `json:"environmentId"`
			Label         string `json:"label"`
			Status        string `json:"status"`
		} `json:"environments"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}

	_, _ = fmt.Fprintln(stdout, "Providers:")
	for _, p := range data.Providers {
		avail := "unavailable"
		if p.CanRunChildTask {
			avail = fmt.Sprintf("%d models", len(p.Models))
		}
		_, _ = fmt.Fprintf(stdout, "  - %s (%s): %s\n", p.ProviderInstanceID, p.DisplayName, avail)
	}
	_, _ = fmt.Fprintln(stdout, "Linked Environments:")
	for _, e := range data.Environments {
		_, _ = fmt.Fprintf(stdout, "  - %s (%s): %s\n", e.Label, e.EnvironmentID, e.Status)
	}
	return nil
}

func cmdBlueprints(ctx context.Context, client *apiClient, asJson bool, stdout io.Writer) error {
	raw, err := client.request(ctx, http.MethodGet, "/api/blueprints", nil)
	if err != nil {
		return err
	}
	if asJson {
		return writePrettyRawJSON(stdout, raw)
	}

	var data struct {
		Blueprints []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Stages      []any  `json:"stages"`
			Description string `json:"description"`
		} `json:"blueprints"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	for _, bp := range data.Blueprints {
		_, _ = fmt.Fprintf(stdout, "%s (%d stages) - %s\n", bp.ID, len(bp.Stages), bp.Name)
		_, _ = fmt.Fprintf(stdout, "  %s\n", bp.Description)
	}
	return nil
}

func cmdRepos(
	ctx context.Context,
	sub string,
	parsed parsedArgs,
	cloneRemoteURL string,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) error {
	if sub == "" || sub == "list" {
		raw, err := client.request(ctx, http.MethodGet, "/api/repos", nil)
		if err != nil {
			return err
		}
		if asJson {
			return writePrettyRawJSON(stdout, raw)
		}
		var data struct {
			Repos []struct {
				ID            string `json:"id"`
				Title         string `json:"title"`
				WorkspaceRoot string `json:"workspaceRoot"`
			} `json:"repos"`
		}
		if err := json.Unmarshal(raw, &data); err != nil {
			return err
		}
		for _, r := range data.Repos {
			_, _ = fmt.Fprintf(stdout, "%s [%s]\n", r.Title, r.ID)
			_, _ = fmt.Fprintf(stdout, "  %s\n", r.WorkspaceRoot)
		}
		return nil
	}

	if sub == "add" {
		workspaceRoot := ""
		if len(parsed.positional) > 2 {
			workspaceRoot = parsed.positional[2]
		}
		if workspaceRoot == "" {
			workspaceRoot = parsed.strFlagOrEmpty("path")
		}
		title := parsed.strFlagOrEmpty("title")
		if title == "" && workspaceRoot != "" {
			title = lastPathSegment(workspaceRoot)
		}
		if workspaceRoot == "" || title == "" {
			return errors.New("Usage: t3-factory repos add <path> --title <name>")
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/repos", map[string]any{
			"title":           title,
			"workspaceRoot":   workspaceRoot,
			"createIfMissing": parsed.boolFlag("create"),
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	if sub == "clone" {
		dest := parsed.strFlagOrEmpty("dest")
		if dest == "" && len(parsed.positional) > 2 {
			dest = parsed.positional[2]
		}
		if dest == "" {
			return errors.New("Usage: t3-factory repos clone --dest <path> [--url <gitUrl> | --repo owner/name]")
		}
		body := map[string]any{
			"destinationPath": dest,
		}
		if cloneRemoteURL != "" {
			body["remoteUrl"] = cloneRemoteURL
		}
		if repo, ok := parsed.strFlag("repo"); ok && repo != "" {
			body["repository"] = repo
		}
		if title, ok := parsed.strFlag("title"); ok && title != "" {
			body["title"] = title
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/repos/clone", body)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	return unknownCommandError(parsed.positional)
}

func lastPathSegment(p string) string {
	parts := strings.Split(p, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "" {
			return parts[i]
		}
	}
	return ""
}

func cmdDispatch(
	ctx context.Context,
	parsed parsedArgs,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) (int, error) {
	repo := parsed.strFlagOrEmpty("repo")
	prompt := parsed.strFlagOrEmpty("prompt")
	if repo == "" && len(parsed.positional) > 1 {
		repo = parsed.positional[1]
		if prompt == "" && len(parsed.positional) > 2 {
			prompt = parsed.positional[2]
		}
	} else if prompt == "" && len(parsed.positional) > 1 {
		if len(parsed.positional) > 2 {
			prompt = parsed.positional[2]
		} else {
			prompt = parsed.positional[1]
		}
	}

	if repo == "" || prompt == "" {
		return 1, errors.New("Usage: t3-factory dispatch --repo <ref> --prompt <text> [--blueprint <id>] [--worktree main] [--wait]")
	}

	var repoPath any
	if strings.HasPrefix(repo, "/") {
		repoPath = repo
	}

	runtimeMode := parsed.strFlagOrEmpty("runtime-mode")
	if runtimeMode == "" {
		runtimeMode = "full-access"
	}

	body := map[string]any{
		"repoId":             repo,
		"repoPath":           repoPath,
		"repoName":           repo,
		"prompt":             prompt,
		"blueprintId":        nullableStringValue(parsed.strFlagOrEmpty("blueprint")),
		"branch":             nullableStringValue(parsed.strFlagOrEmpty("branch")),
		"providerInstanceId": nullableStringValue(parsed.strFlagOrEmpty("provider")),
		"model":              nullableStringValue(parsed.strFlagOrEmpty("model")),
		"runtimeMode":        runtimeMode,
		"source":             "cli",
	}
	if title := parsed.strFlagOrEmpty("title"); title != "" {
		body["title"] = title
	}
	applyWorktreeField(body, parsed, false)

	raw, err := client.request(ctx, http.MethodPost, "/api/jobs", body)
	if err != nil {
		return 1, err
	}

	var resp struct {
		Job struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Title    string `json:"title"`
			RepoName string `json:"repoName"`
		} `json:"job"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return 1, err
	}

	if parsed.boolFlag("wait") {
		timeoutSec, err := parseTimeoutSeconds(parsed.strFlagOrEmpty("timeout"), 600)
		if err != nil {
			return 1, err
		}
		finalRaw, status, err := waitForJob(ctx, client, resp.Job.ID, timeoutSec)
		if err != nil {
			return 1, err
		}
		if err := writePrettyRawJSON(stdout, finalRaw); err != nil {
			return 1, err
		}
		return waitExitCode(status), nil
	}

	if asJson {
		return 0, writePrettyRawJSON(stdout, raw)
	}
	_, _ = fmt.Fprintf(stdout, "Dispatched %s (%s) on %s: %s\n", resp.Job.ID, resp.Job.Status, resp.Job.RepoName, resp.Job.Title)
	return 0, nil
}

func cmdSweep(
	ctx context.Context,
	parsed parsedArgs,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) error {
	reposRaw := parsed.strFlagOrEmpty("repos")
	prompt := parsed.strFlagOrEmpty("prompt")
	if reposRaw == "" || prompt == "" {
		return errors.New("Usage: t3-factory sweep --repos <repo1,repo2> --prompt <text> [--blueprint <id>]")
	}

	var repoIDs []string
	for _, part := range strings.Split(reposRaw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			repoIDs = append(repoIDs, part)
		}
	}
	if len(repoIDs) == 0 {
		return errors.New("Usage: t3-factory sweep --repos <repo1,repo2> --prompt <text> [--blueprint <id>]")
	}

	body := map[string]any{
		"repoIds":            repoIDs,
		"prompt":             prompt,
		"blueprintId":        nullableStringValue(parsed.strFlagOrEmpty("blueprint")),
		"providerInstanceId": nullableStringValue(parsed.strFlagOrEmpty("provider")),
		"model":              nullableStringValue(parsed.strFlagOrEmpty("model")),
	}
	if title := parsed.strFlagOrEmpty("title"); title != "" {
		body["titlePrefix"] = title
	}
	applyWorktreeField(body, parsed, true)

	raw, err := client.request(ctx, http.MethodPost, "/api/jobs/sweep", body)
	if err != nil {
		return err
	}
	if asJson {
		return writePrettyRawJSON(stdout, raw)
	}

	var data struct {
		Count int `json:"count"`
		Jobs  []struct {
			ID       string `json:"id"`
			RepoName string `json:"repoName"`
			Status   string `json:"status"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Dispatched sweep across %d repos:\n", data.Count)
	for _, j := range data.Jobs {
		_, _ = fmt.Fprintf(stdout, "  - %s [%s] %s\n", j.ID, j.Status, j.RepoName)
	}
	return nil
}

func cmdJobs(
	ctx context.Context,
	sub string,
	parsed parsedArgs,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) (int, error) {
	if sub == "" || sub == "list" {
		qs := url.Values{}
		if v := parsed.strFlagOrEmpty("status"); v != "" {
			qs.Set("status", v)
		}
		if v := parsed.strFlagOrEmpty("repo"); v != "" {
			qs.Set("repo", v)
		}
		if v := parsed.strFlagOrEmpty("limit"); v != "" {
			qs.Set("limit", v)
		}
		path := "/api/jobs"
		if encoded := qs.Encode(); encoded != "" {
			path += "?" + encoded
		}
		raw, err := client.request(ctx, http.MethodGet, path, nil)
		if err != nil {
			return 1, err
		}
		if asJson {
			return 0, writePrettyRawJSON(stdout, raw)
		}
		var data struct {
			Jobs []struct {
				ID       string  `json:"id"`
				Status   string  `json:"status"`
				RepoName string  `json:"repoName"`
				Title    string  `json:"title"`
				ThreadID *string `json:"threadId"`
			} `json:"jobs"`
		}
		if err := json.Unmarshal(raw, &data); err != nil {
			return 1, err
		}
		for _, j := range data.Jobs {
			threadSuffix := ""
			if j.ThreadID != nil && *j.ThreadID != "" {
				threadSuffix = fmt.Sprintf(" (%s)", *j.ThreadID)
			}
			_, _ = fmt.Fprintf(stdout, "%s [%s] %s - %s%s\n", j.ID, j.Status, j.RepoName, j.Title, threadSuffix)
		}
		return 0, nil
	}

	switch sub {
	case "show", "logs", "send", "wait", "cancel", "retry":
	default:
		return 1, unknownCommandError(parsed.positional)
	}

	if len(parsed.positional) < 3 || parsed.positional[2] == "" {
		return 1, fmt.Errorf("Missing jobId for \"jobs %s\"", sub)
	}
	jobID := parsed.positional[2]
	escapedID := url.PathEscape(jobID)

	switch sub {
	case "show":
		raw, err := client.request(ctx, http.MethodGet, "/api/jobs/"+escapedID, nil)
		if err != nil {
			return 1, err
		}
		return 0, writePrettyRawJSON(stdout, raw)

	case "logs":
		limit := parsed.strFlagOrEmpty("limit")
		if limit == "" {
			limit = "30"
		}
		raw, err := client.request(ctx, http.MethodGet, "/api/jobs/"+escapedID+"/logs?limit="+url.QueryEscape(limit), nil)
		if err != nil {
			return 1, err
		}
		if asJson {
			return 0, writePrettyRawJSON(stdout, raw)
		}
		var data struct {
			Messages []struct {
				Role string `json:"role"`
				Text string `json:"text"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(raw, &data); err != nil {
			return 1, err
		}
		for _, m := range data.Messages {
			_, _ = fmt.Fprintf(stdout, "[%s]\n%s\n\n", m.Role, m.Text)
		}
		return 0, nil

	case "send":
		message := ""
		if len(parsed.positional) > 3 {
			message = parsed.positional[3]
		}
		if message == "" {
			message = parsed.strFlagOrEmpty("message")
		}
		if message == "" {
			return 1, errors.New("Usage: t3-factory jobs send <jobId> <message>")
		}
		mode := parsed.strFlagOrEmpty("mode")
		if mode == "" {
			mode = "auto"
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/jobs/"+escapedID+"/send", map[string]any{
			"message": message,
			"mode":    mode,
		})
		if err != nil {
			return 1, err
		}
		return 0, writePrettyRawJSON(stdout, raw)

	case "wait":
		timeoutSec, err := parseTimeoutSeconds(parsed.strFlagOrEmpty("timeout"), 600)
		if err != nil {
			return 1, err
		}
		finalRaw, status, err := waitForJob(ctx, client, jobID, timeoutSec)
		if err != nil {
			return 1, err
		}
		if err := writePrettyRawJSON(stdout, finalRaw); err != nil {
			return 1, err
		}
		return waitExitCode(status), nil

	case "cancel":
		body := map[string]any{}
		if reason := parsed.strFlagOrEmpty("reason"); reason != "" {
			body["reason"] = reason
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/jobs/"+escapedID+"/cancel", body)
		if err != nil {
			return 1, err
		}
		return 0, writePrettyRawJSON(stdout, raw)

	case "retry":
		raw, err := client.request(ctx, http.MethodPost, "/api/jobs/"+escapedID+"/retry", map[string]any{})
		if err != nil {
			return 1, err
		}
		return 0, writePrettyRawJSON(stdout, raw)
	}

	return 1, unknownCommandError(parsed.positional)
}

func cmdThreads(
	ctx context.Context,
	sub string,
	parsed parsedArgs,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) error {
	if sub == "" || sub == "list" {
		qs := url.Values{}
		if v := parsed.strFlagOrEmpty("project"); v != "" {
			qs.Set("projectId", v)
		}
		if v := parsed.strFlagOrEmpty("limit"); v != "" {
			qs.Set("limit", v)
		}
		path := "/api/threads"
		if encoded := qs.Encode(); encoded != "" {
			path += "?" + encoded
		}
		raw, err := client.request(ctx, http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		if asJson {
			return writePrettyRawJSON(stdout, raw)
		}
		var data struct {
			Threads []struct {
				ThreadID string  `json:"threadId"`
				Status   string  `json:"status"`
				Title    string  `json:"title"`
				Model    *string `json:"model"`
			} `json:"threads"`
		}
		if err := json.Unmarshal(raw, &data); err != nil {
			return err
		}
		for _, t := range data.Threads {
			modelSuffix := ""
			if t.Model != nil && *t.Model != "" {
				modelSuffix = fmt.Sprintf(" (%s)", *t.Model)
			}
			_, _ = fmt.Fprintf(stdout, "%s [%s] %s%s\n", t.ThreadID, t.Status, t.Title, modelSuffix)
		}
		return nil
	}

	switch sub {
	case "read", "send", "interrupt", "settle":
	default:
		return unknownCommandError(parsed.positional)
	}

	if len(parsed.positional) < 3 || parsed.positional[2] == "" {
		return fmt.Errorf("Missing threadId for \"threads %s\"", sub)
	}
	threadID := parsed.positional[2]
	escapedID := url.PathEscape(threadID)

	switch sub {
	case "read":
		limit := parsed.strFlagOrEmpty("limit")
		if limit == "" {
			limit = "30"
		}
		raw, err := client.request(ctx, http.MethodGet, "/api/threads/"+escapedID+"?limit="+url.QueryEscape(limit), nil)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)

	case "send":
		message := ""
		if len(parsed.positional) > 3 {
			message = parsed.positional[3]
		}
		if message == "" {
			message = parsed.strFlagOrEmpty("message")
		}
		if message == "" {
			return errors.New("Usage: t3-factory threads send <threadId> <message>")
		}
		mode := parsed.strFlagOrEmpty("mode")
		if mode == "" {
			mode = "auto"
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/threads/"+escapedID+"/send", map[string]any{
			"message": message,
			"mode":    mode,
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)

	case "interrupt":
		raw, err := client.request(ctx, http.MethodPost, "/api/threads/"+escapedID+"/interrupt", map[string]any{})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)

	case "settle":
		raw, err := client.request(ctx, http.MethodPost, "/api/threads/"+escapedID+"/organize", map[string]any{
			"action": "settle",
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	return unknownCommandError(parsed.positional)
}

func cmdSchedules(
	ctx context.Context,
	sub string,
	parsed parsedArgs,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) error {
	if sub == "" || sub == "list" {
		raw, err := client.request(ctx, http.MethodGet, "/api/schedules", nil)
		if err != nil {
			return err
		}
		if asJson {
			return writePrettyRawJSON(stdout, raw)
		}
		var data struct {
			Schedules []struct {
				ID        string  `json:"id"`
				Backend   string  `json:"backend"`
				Enabled   bool    `json:"enabled"`
				Title     string  `json:"title"`
				RepoName  *string `json:"repoName"`
				NextRunAt *string `json:"nextRunAt"`
			} `json:"schedules"`
		}
		if err := json.Unmarshal(raw, &data); err != nil {
			return err
		}
		for _, s := range data.Schedules {
			state := "PAUSED"
			if s.Enabled {
				state = "ON"
			}
			repoName := "any"
			if s.RepoName != nil && *s.RepoName != "" {
				repoName = *s.RepoName
			}
			nextRun := "n/a"
			if s.NextRunAt != nil && *s.NextRunAt != "" {
				nextRun = *s.NextRunAt
			}
			_, _ = fmt.Fprintf(stdout, "%s [%s] %s - %s (%s) next=%s\n", s.ID, s.Backend, state, s.Title, repoName, nextRun)
		}
		return nil
	}

	backend := "factory"
	if parsed.strFlagOrEmpty("backend") == "t3" {
		backend = "t3"
	}

	if sub == "create" {
		title := parsed.strFlagOrEmpty("title")
		repo := parsed.strFlagOrEmpty("repo")
		prompt := parsed.strFlagOrEmpty("prompt")
		schedType := parsed.strFlagOrEmpty("type")
		if schedType == "" {
			schedType = "cron"
		}
		if title == "" || repo == "" || prompt == "" {
			return errors.New("Usage: t3-factory schedules create --title <t> --repo <r> --prompt <p> --type cron|interval|fixed_time|once|webhook")
		}

		trigger, err := buildScheduleTrigger(schedType, parsed)
		if err != nil {
			return err
		}

		var repoPath any
		if strings.HasPrefix(repo, "/") {
			repoPath = repo
		}

		body := map[string]any{
			"backend":            backend,
			"title":              title,
			"repoId":             repo,
			"repoPath":           repoPath,
			"repoName":           repo,
			"prompt":             prompt,
			"trigger":            trigger,
			"blueprintId":        nullableStringValue(parsed.strFlagOrEmpty("blueprint")),
			"providerInstanceId": nullableStringValue(parsed.strFlagOrEmpty("provider")),
			"model":              nullableStringValue(parsed.strFlagOrEmpty("model")),
		}
		applyWorktreeField(body, parsed, true)

		raw, err := client.request(ctx, http.MethodPost, "/api/schedules", body)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	switch sub {
	case "pause", "resume", "trigger", "delete":
	default:
		return unknownCommandError(parsed.positional)
	}

	if len(parsed.positional) < 3 || parsed.positional[2] == "" {
		return fmt.Errorf("Missing scheduleId for \"schedules %s\"", sub)
	}
	schedID := parsed.positional[2]
	escapedID := url.PathEscape(schedID)

	switch sub {
	case "pause", "resume":
		raw, err := client.request(ctx, http.MethodPatch, "/api/schedules/"+escapedID, map[string]any{
			"backend": backend,
			"enabled": sub == "resume",
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)

	case "trigger":
		raw, err := client.request(ctx, http.MethodPost, "/api/schedules/"+escapedID+"/trigger", map[string]any{
			"backend": backend,
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)

	case "delete":
		raw, err := client.request(ctx, http.MethodDelete, "/api/schedules/"+escapedID+"?backend="+url.QueryEscape(backend), nil)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	return unknownCommandError(parsed.positional)
}

func buildScheduleTrigger(schedType string, parsed parsedArgs) (map[string]any, error) {
	switch schedType {
	case "cron":
		expr := parsed.strFlagOrEmpty("cron")
		if expr == "" {
			return nil, errors.New(`--cron "0 7 * * *" is required for --type cron`)
		}
		return map[string]any{
			"type":       "cron",
			"expression": expr,
		}, nil

	case "interval":
		everyRaw := parsed.strFlagOrEmpty("every-min")
		if everyRaw == "" {
			everyRaw = "60"
		}
		mins, err := strconv.ParseFloat(everyRaw, 64)
		if err != nil || math.IsNaN(mins) || math.IsInf(mins, 0) || mins <= 0 {
			return nil, fmt.Errorf("invalid --every-min value %q", everyRaw)
		}
		return map[string]any{
			"type":    "interval",
			"everyMs": int64(math.Round(mins * 60_000)),
		}, nil

	case "fixed_time":
		timeOfDay := parsed.strFlagOrEmpty("time")
		if timeOfDay == "" {
			timeOfDay = "07:00"
		}
		trigger := map[string]any{
			"type":      "fixed_time",
			"timeOfDay": timeOfDay,
		}
		if weekdaysRaw := parsed.strFlagOrEmpty("weekdays"); weekdaysRaw != "" {
			parts := strings.Split(weekdaysRaw, ",")
			weekdays := make([]int, 0, len(parts))
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				n, err := strconv.Atoi(part)
				if err != nil {
					return nil, fmt.Errorf("invalid weekday %q in --weekdays", part)
				}
				weekdays = append(weekdays, n)
			}
			trigger["weekdays"] = weekdays
		}
		return trigger, nil

	case "once":
		runAt := parsed.strFlagOrEmpty("run-at")
		if runAt == "" {
			return nil, errors.New("--run-at <ISO timestamp> is required for --type once")
		}
		return map[string]any{
			"type":  "once",
			"runAt": runAt,
		}, nil

	case "webhook":
		return map[string]any{
			"type": "webhook",
		}, nil

	default:
		return nil, fmt.Errorf("invalid schedule type %q (expected cron, interval, fixed_time, once, or webhook)", schedType)
	}
}

func cmdWorkflows(
	ctx context.Context,
	sub string,
	parsed parsedArgs,
	client *apiClient,
	_ bool,
	stdout io.Writer,
) error {
	if sub == "" || sub == "list" {
		raw, err := client.request(ctx, http.MethodGet, "/api/workflows", nil)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	if sub == "start" {
		workflow := ""
		if len(parsed.positional) > 2 {
			workflow = parsed.positional[2]
		}
		key := parsed.strFlagOrEmpty("key")
		if workflow == "" || key == "" {
			return errors.New(`Usage: t3-factory workflows start <name> --key <key> [--input "{}"]`)
		}
		var input any = map[string]any{}
		if rawInput := parsed.strFlagOrEmpty("input"); rawInput != "" {
			if err := json.Unmarshal([]byte(rawInput), &input); err != nil {
				return fmt.Errorf("invalid --input JSON: %w", err)
			}
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/workflows/start", map[string]any{
			"workflow": workflow,
			"key":      key,
			"input":    input,
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	if sub == "signal" {
		runID := ""
		if len(parsed.positional) > 2 {
			runID = parsed.positional[2]
		}
		waitName := parsed.strFlagOrEmpty("wait")
		valRaw, hasVal := parsed.strFlag("value")
		if runID == "" || waitName == "" || !hasVal || valRaw == "" {
			return errors.New("Usage: t3-factory workflows signal <runId> --wait <name> --value <json>")
		}
		var val any
		if err := json.Unmarshal([]byte(valRaw), &val); err != nil {
			return fmt.Errorf("invalid --value JSON: %w", err)
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/workflows/signal", map[string]any{
			"runId": runID,
			"wait":  waitName,
			"value": val,
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	return unknownCommandError(parsed.positional)
}

func cmdAuthConnectT3(
	ctx context.Context,
	parsed parsedArgs,
	client *apiClient,
	asJson bool,
	stdout io.Writer,
) error {
	body := map[string]any{}
	if t3URL := parsed.strFlagOrEmpty("t3-url"); t3URL != "" {
		body["t3BaseUrl"] = t3URL
	}
	raw, err := client.request(ctx, http.MethodPost, "/api/t3/oauth/start", body)
	if err != nil {
		return err
	}
	if asJson {
		return writePrettyRawJSON(stdout, raw)
	}
	var data struct {
		AuthorizeURL string `json:"authorizeUrl"`
		MCPURL       string `json:"mcpUrl"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Open this URL in your browser to authorize T3 Software Factory against %s:\n", data.MCPURL)
	_, _ = fmt.Fprintf(stdout, "\n  %s\n\n", data.AuthorizeURL)
	return nil
}

func cmdKeys(
	ctx context.Context,
	sub string,
	parsed parsedArgs,
	client *apiClient,
	_ bool,
	stdout io.Writer,
) error {
	if sub == "" || sub == "list" {
		raw, err := client.request(ctx, http.MethodGet, "/api/keys", nil)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	if sub == "create" {
		label := parsed.strFlagOrEmpty("label")
		if label == "" && len(parsed.positional) > 2 {
			label = parsed.positional[2]
		}
		if label == "" {
			label = "Agent Key"
		}
		role := parsed.strFlagOrEmpty("role")
		if role == "" {
			role = "operator"
		}
		raw, err := client.request(ctx, http.MethodPost, "/api/keys", map[string]any{
			"label": label,
			"role":  role,
		})
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	if sub == "revoke" {
		if len(parsed.positional) < 3 || parsed.positional[2] == "" {
			return errors.New("Usage: t3-factory keys revoke <keyId>")
		}
		id := parsed.positional[2]
		raw, err := client.request(ctx, http.MethodDelete, "/api/keys/"+url.PathEscape(id), nil)
		if err != nil {
			return err
		}
		return writePrettyRawJSON(stdout, raw)
	}

	return unknownCommandError(parsed.positional)
}

func nullableStringValue(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func applyWorktreeField(body map[string]any, parsed parsedArgs, defaultMain bool) {
	wtVal, hasWT := parsed.strFlag("worktree")
	if parsed.boolFlag("no-worktree") || (hasWT && strings.EqualFold(wtVal, "false")) {
		body["worktreeBase"] = nil
		return
	}
	if hasWT && wtVal != "" {
		body["worktreeBase"] = wtVal
		return
	}
	if defaultMain {
		body["worktreeBase"] = "main"
	}
}

func parseTimeoutSeconds(raw string, defaultSec int) (int, error) {
	if raw == "" {
		return defaultSec, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid --timeout value %q", raw)
	}
	return v, nil
}

func waitForJob(ctx context.Context, client *apiClient, jobID string, timeoutSec int) (json.RawMessage, string, error) {
	deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)
	escapedID := url.PathEscape(jobID)

	for time.Now().Before(deadline) {
		raw, err := client.request(ctx, http.MethodGet, "/api/jobs/"+escapedID, nil)
		if err != nil {
			return nil, "", err
		}
		var env struct {
			Job json.RawMessage `json:"job"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, "", err
		}
		var statusObj struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(env.Job, &statusObj); err != nil {
			return nil, "", err
		}
		switch statusObj.Status {
		case "succeeded", "failed", "cancelled", "waiting_input":
			return env.Job, statusObj.Status, nil
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		sleepFor := waitPollInterval
		if remaining < sleepFor {
			sleepFor = remaining
		}
		timer := time.NewTimer(sleepFor)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, "", ctx.Err()
		case <-timer.C:
		}
	}

	return nil, "", fmt.Errorf("Timed out after %ds waiting for job %s", timeoutSec, jobID)
}

func waitExitCode(status string) int {
	switch status {
	case "failed", "cancelled":
		return 1
	case "waiting_input":
		return 2
	default:
		return 0
	}
}
