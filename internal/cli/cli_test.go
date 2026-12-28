package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func runCLI(t *testing.T, args []string, serveFn func(context.Context, []string) error) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr, serveFn)
	return code, stdout.String(), stderr.String()
}

func TestHelpAndUnknownCommands(t *testing.T) {
	cases := [][]string{
		{},
		{"help"},
		{"-h"},
		{"--help"},
		{"status", "-h"},
		{"--help", "status"},
		{"jobs", "list", "--help"},
	}
	for _, args := range cases {
		code, stdout, stderr := runCLI(t, args, nil)
		if code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d (stderr=%q)", args, code, stderr)
		}
		if !strings.Contains(stdout, "t3-factory - Software Factory CLI") {
			t.Fatalf("args %v: expected help output, got %q", args, stdout)
		}
		if stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, stderr)
		}
	}

	code, _, stderr := runCLI(t, []string{"bogus", "sub"}, nil)
	if code != 1 {
		t.Fatalf("expected exit 1 for unknown command, got %d", code)
	}
	if !strings.Contains(stderr, `Unknown command "bogus sub"`) {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestServeCommand(t *testing.T) {
	var gotArgs []string
	code, _, stderr := runCLI(t, []string{"serve", "--port", "4444"}, func(_ context.Context, args []string) error {
		gotArgs = append([]string(nil), args...)
		return nil
	})
	if code != 0 || stderr != "" {
		t.Fatalf("expected exit 0, got code=%d stderr=%q", code, stderr)
	}
	if strings.Join(gotArgs, " ") != "--port 4444" {
		t.Fatalf("unexpected serveFn args: %v", gotArgs)
	}

	code, _, stderr = runCLI(t, []string{"serve"}, func(_ context.Context, _ []string) error {
		return errors.New("bind failed")
	})
	if code != 1 || !strings.Contains(stderr, "bind failed") {
		t.Fatalf("expected exit 1 with bind failed, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, []string{"serve"}, nil)
	if code != 1 || !strings.Contains(stderr, "not configured") {
		t.Fatalf("expected exit 1 when serveFn is nil, got code=%d stderr=%q", code, stderr)
	}
}

func TestFlexibleFlagParsing(t *testing.T) {
	// Boolean flags before positional subcommands must NOT swallow positionals.
	p := parseArgs([]string{"--json", "--token=tok_1", "jobs", "send", "--mode", "steer", "job_42", "continue please", "--url", "http://example:4377"})
	if got := strings.Join(p.positional, "|"); got != "jobs|send|job_42|continue please" {
		t.Fatalf("unexpected positionals: %q", got)
	}
	if !p.boolFlag("json") {
		t.Fatalf("expected --json true")
	}
	if got := p.strFlagOrEmpty("token"); got != "tok_1" {
		t.Fatalf("expected token tok_1, got %q", got)
	}
	if got := p.strFlagOrEmpty("mode"); got != "steer" {
		t.Fatalf("expected mode steer, got %q", got)
	}
	if got := p.strFlagOrEmpty("url"); got != "http://example:4377" {
		t.Fatalf("expected url, got %q", got)
	}

	// End-of-flags separator "--" preserves flag-like positionals.
	p2 := parseArgs([]string{"jobs", "send", "job_1", "--", "--not-a-flag"})
	if got := strings.Join(p2.positional, "|"); got != "jobs|send|job_1|--not-a-flag" {
		t.Fatalf("unexpected positionals after --: %q", got)
	}

	// --wait is boolean in dispatch, value flag in workflows signal (in any position).
	pDispatch := parseArgs([]string{"--wait", "dispatch", "my-repo", "fix bug"})
	if !pDispatch.boolFlag("wait") {
		t.Fatalf("expected --wait true for dispatch")
	}
	if got := strings.Join(pDispatch.positional, "|"); got != "dispatch|my-repo|fix bug" {
		t.Fatalf("dispatch positionals corrupted: %q", got)
	}

	pSignal := parseArgs([]string{"--wait", "approval", "workflows", "signal", "run_9", "--value", `{"ok":true}`})
	if got := pSignal.strFlagOrEmpty("wait"); got != "approval" {
		t.Fatalf("expected --wait=approval for workflows signal, got %q", got)
	}
	if got := strings.Join(pSignal.positional, "|"); got != "workflows|signal|run_9" {
		t.Fatalf("workflows signal positionals corrupted: %q", got)
	}
}

func TestStatusCapabilitiesBlueprintsAndAuthHeaders(t *testing.T) {
	var lastAuth string
	var lastQuery string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		lastQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/overview":
			_, _ = w.Write([]byte(`{
				"connection": {
					"mode": "mcp+cli",
					"t3BaseUrl": "http://127.0.0.1:3773",
					"mcpConnected": true,
					"mcpToolCount": 24,
					"cliAvailable": true,
					"cliVersion": "1.2.3"
				},
				"counts": {
					"activeJobs": 2,
					"queuedJobs": 1,
					"waitingJobs": 0,
					"activeT3Threads": 3,
					"totalT3Threads": 9,
					"reposCount": 4,
					"enabledSchedulesCount": 5
				},
				"jobs": [{"id":"job_extra"}],
				"repos": []
			}`))
		case "/api/capabilities":
			_, _ = w.Write([]byte(`{
				"providers": [
					{"providerInstanceId":"claude","displayName":"Claude Code","canRunChildTask":true,"models":[{"id":"opus"},{"id":"sonnet"}]},
					{"providerInstanceId":"codex","displayName":"Codex","canRunChildTask":false,"models":[]}
				],
				"environments": [
					{"environmentId":"env_1","label":"Mac Studio","status":"online"}
				]
			}`))
		case "/api/blueprints":
			_, _ = w.Write([]byte(`{
				"blueprints": [
					{"id":"feature-to-pr","name":"Feature to PR","stages":[{},{},{}],"description":"Plan, implement, review"}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Test env var fallback for URL & token
	t.Setenv("T3_FACTORY_URL", srv.URL+"/")
	t.Setenv("T3_FACTORY_TOKEN", "t3f_env_secret")

	// 1. status --json (only connection + counts, NOT jobs/repos)
	code, stdout, stderr := runCLI(t, []string{"--json", "status"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("status --json failed: code=%d stderr=%q", code, stderr)
	}
	if lastAuth != "Bearer t3f_env_secret" {
		t.Fatalf("expected Bearer token from env, got %q", lastAuth)
	}
	var statusJSON map[string]any
	if err := json.Unmarshal([]byte(stdout), &statusJSON); err != nil {
		t.Fatalf("invalid status JSON: %v\n%s", err, stdout)
	}
	if len(statusJSON) != 2 || statusJSON["connection"] == nil || statusJSON["counts"] == nil {
		t.Fatalf("expected only connection and counts keys, got: %v", statusJSON)
	}

	// 2. status human output + flag overriding env token
	code, stdout, stderr = runCLI(t, []string{"status", "--token", "t3f_flag_tok"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("status human failed: code=%d stderr=%q", code, stderr)
	}
	if lastAuth != "Bearer t3f_flag_tok" {
		t.Fatalf("expected flag token override, got %q", lastAuth)
	}
	for _, want := range []string{
		"T3 Software Factory (" + srv.URL + ")",
		"mcp+cli (http://127.0.0.1:3773)",
		"connected (24 tools)",
		"v1.2.3",
		"2 running, 1 queued, 0 waiting",
		"3 active / 9 total",
		"4 repos, 5 active schedules",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("status human output missing %q:\n%s", want, stdout)
		}
	}

	// 3. capabilities --refresh (flag before subcommand)
	code, stdout, stderr = runCLI(t, []string{"--refresh", "capabilities"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("capabilities failed: code=%d stderr=%q", code, stderr)
	}
	if lastQuery != "refresh=1" {
		t.Fatalf("expected refresh=1 query, got %q", lastQuery)
	}
	if !strings.Contains(stdout, "claude (Claude Code): 2 models") ||
		!strings.Contains(stdout, "codex (Codex): unavailable") ||
		!strings.Contains(stdout, "Mac Studio (env_1): online") {
		t.Fatalf("unexpected capabilities output:\n%s", stdout)
	}

	// 4. blueprints & blueprints list
	code, stdout, stderr = runCLI(t, []string{"blueprints"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("blueprints failed: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "feature-to-pr (3 stages) - Feature to PR") {
		t.Fatalf("unexpected blueprints output:\n%s", stdout)
	}
	code, stdout, stderr = runCLI(t, []string{"blueprints", "list", "--json"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"feature-to-pr"`) {
		t.Fatalf("blueprints list --json failed: code=%d out=%q err=%q", code, stdout, stderr)
	}
}

func TestReposCommands(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotBody = nil
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			if len(bytes.TrimSpace(b)) > 0 {
				_ = json.Unmarshal(b, &gotBody)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/repos":
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`{"repos":[{"id":"repo_1","title":"demo","workspaceRoot":"/srv/demo","source":"mcp"}]}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"repo":{"id":"repo_2","title":"my-app","workspaceRoot":"/srv/my-app","source":"local-registry"}}`))
		case "/api/repos/clone":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"repo":{"id":"repo_3","title":"cloned","workspaceRoot":"/srv/cloned","source":"mcp"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// repos list human
	code, stdout, stderr := runCLI(t, []string{"repos", "list", "--url", srv.URL}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("repos list failed: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "demo [repo_1]") || !strings.Contains(stdout, "/srv/demo") {
		t.Fatalf("unexpected repos list output:\n%s", stdout)
	}

	// repos add with derived title and --create before positional path
	code, stdout, stderr = runCLI(t, []string{"repos", "add", "--create", "/srv/my-app", "--url=" + srv.URL}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("repos add failed: code=%d stderr=%q", code, stderr)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/repos" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if gotBody["title"] != "my-app" || gotBody["workspaceRoot"] != "/srv/my-app" || gotBody["createIfMissing"] != true {
		t.Fatalf("unexpected repos add body: %#v", gotBody)
	}
	if !strings.Contains(stdout, `"id": "repo_2"`) {
		t.Fatalf("expected JSON output from repos add:\n%s", stdout)
	}

	// repos clone: global --url before "repos" AND git --url after "clone"
	code, stdout, stderr = runCLI(t, []string{
		"--url", srv.URL, "repos", "clone",
		"--dest", "/srv/cloned",
		"--url", "https://github.com/org/cloned.git",
		"--title", "cloned",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("repos clone (two --url) failed: code=%d stderr=%q", code, stderr)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/repos/clone" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if gotBody["destinationPath"] != "/srv/cloned" || gotBody["remoteUrl"] != "https://github.com/org/cloned.git" || gotBody["title"] != "cloned" {
		t.Fatalf("unexpected repos clone body: %#v", gotBody)
	}

	// repos clone: T3_FACTORY_URL env + --url <gitUrl>
	t.Setenv("T3_FACTORY_URL", srv.URL)
	code, _, stderr = runCLI(t, []string{"repos", "clone", "/srv/cloned", "--url", "git@github.com:org/cloned.git"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("repos clone (env + --url) failed: code=%d stderr=%q", code, stderr)
	}
	if gotBody["remoteUrl"] != "git@github.com:org/cloned.git" {
		t.Fatalf("expected remoteUrl from --url when T3_FACTORY_URL set, got %#v", gotBody)
	}

	// repos clone: --repo org/cloned + global --url at end
	t.Setenv("T3_FACTORY_URL", "")
	code, _, stderr = runCLI(t, []string{"repos", "clone", "--dest", "/srv/cloned", "--repo", "org/cloned", "--url", srv.URL}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("repos clone (--repo + trailing --url) failed: code=%d stderr=%q", code, stderr)
	}
	if gotBody["repository"] != "org/cloned" || gotBody["remoteUrl"] != nil {
		t.Fatalf("unexpected repos clone body: %#v", gotBody)
	}
}

func TestDispatchAndWaitExitCodes(t *testing.T) {
	origPoll := waitPollInterval
	waitPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { waitPollInterval = origPoll })

	var lastPostBody map[string]any
	var lastRawPost string
	var pollCount atomic.Int32
	var terminalStatus atomic.Value
	terminalStatus.Store("succeeded")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/jobs" {
			b, _ := io.ReadAll(r.Body)
			lastRawPost = string(b)
			lastPostBody = nil
			_ = json.Unmarshal(b, &lastPostBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"job":{"id":"job_123","status":"queued","title":"Fix bug","repoName":"/srv/app"}}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/jobs/job_123" {
			n := pollCount.Add(1)
			st := "running"
			if n >= 2 {
				st = terminalStatus.Load().(string)
			}
			_, _ = w.Write([]byte(`{"job":{"id":"job_123","status":"` + st + `","title":"Fix bug","repoName":"/srv/app","outputSummary":"done"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	// 1. Dispatch without worktree flag -> worktreeBase OMITTED in JSON
	code, stdout, stderr := runCLI(t, []string{
		"dispatch", "--url", srv.URL, "--repo", "/srv/app", "--prompt", "Fix tests", "--blueprint", "feature-to-pr",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("dispatch failed: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "Dispatched job_123 (queued) on /srv/app: Fix bug") {
		t.Fatalf("unexpected human dispatch output: %q", stdout)
	}
	if _, exists := lastPostBody["worktreeBase"]; exists {
		t.Fatalf("expected worktreeBase omitted when flag unset, raw=%s", lastRawPost)
	}
	if lastPostBody["source"] != "cli" || lastPostBody["repoPath"] != "/srv/app" || lastPostBody["runtimeMode"] != "full-access" {
		t.Fatalf("unexpected dispatch payload: %#v", lastPostBody)
	}

	// 2. Dispatch with --no-worktree -> worktreeBase explicitly null
	code, _, stderr = runCLI(t, []string{
		"dispatch", "--no-worktree", "--url", srv.URL, "my-repo", "Do task",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("dispatch --no-worktree failed: code=%d stderr=%q", code, stderr)
	}
	if val, exists := lastPostBody["worktreeBase"]; !exists || val != nil {
		t.Fatalf("expected explicit worktreeBase:null for --no-worktree, raw=%s", lastRawPost)
	}
	if lastPostBody["repoPath"] != nil {
		t.Fatalf("expected repoPath:null for non-absolute repo ref, raw=%s", lastRawPost)
	}

	// 3. Dispatch with --worktree=false -> worktreeBase explicitly null
	code, _, stderr = runCLI(t, []string{
		"dispatch", "--worktree=false", "--repo", "my-repo", "--prompt", "Do task", "--url", srv.URL,
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("dispatch --worktree=false failed: code=%d stderr=%q", code, stderr)
	}
	if val, exists := lastPostBody["worktreeBase"]; !exists || val != nil {
		t.Fatalf("expected explicit worktreeBase:null for --worktree=false, raw=%s", lastRawPost)
	}

	// 4. Dispatch with --worktree origin/main + --wait exit codes 0 / 1 / 2
	for _, tc := range []struct {
		status   string
		wantCode int
	}{
		{"succeeded", 0},
		{"failed", 1},
		{"cancelled", 1},
		{"waiting_input", 2},
	} {
		pollCount.Store(0)
		terminalStatus.Store(tc.status)
		code, stdout, stderr = runCLI(t, []string{
			"dispatch", "--repo", "my-repo", "--prompt", "Run", "--worktree", "origin/main", "--wait", "--timeout", "5", "--url", srv.URL,
		}, nil)
		if code != tc.wantCode {
			t.Fatalf("dispatch --wait (%s): expected exit %d, got %d (stderr=%q)", tc.status, tc.wantCode, code, stderr)
		}
		if lastPostBody["worktreeBase"] != "origin/main" {
			t.Fatalf("expected worktreeBase=origin/main, got %#v", lastPostBody["worktreeBase"])
		}
		// Must print UNWRAPPED job JSON (not {"job": ...})
		var unwrapped map[string]any
		if err := json.Unmarshal([]byte(stdout), &unwrapped); err != nil {
			t.Fatalf("expected valid unwrapped job JSON, got err=%v out=%q", err, stdout)
		}
		if unwrapped["id"] != "job_123" || unwrapped["status"] != tc.status {
			t.Fatalf("expected unwrapped job object with status=%s, got %#v", tc.status, unwrapped)
		}
	}

	// 5. jobs wait timeout
	pollCount.Store(0)
	terminalStatus.Store("running")
	code, _, stderr = runCLI(t, []string{"jobs", "wait", "job_123", "--timeout", "0", "--url", srv.URL}, nil)
	if code != 1 || !strings.Contains(stderr, "Timed out after 0s waiting for job job_123") {
		t.Fatalf("expected timeout exit 1, got code=%d stderr=%q", code, stderr)
	}
}

func TestSweepJobsThreadsSchedulesWorkflowsAuthKeys(t *testing.T) {
	type recordedReq struct {
		method string
		path   string
		query  string
		body   map[string]any
	}
	var last recordedReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			if len(bytes.TrimSpace(b)) > 0 {
				_ = json.Unmarshal(b, &body)
			}
		}
		last = recordedReq{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: body}
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/jobs/sweep":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"count":2,"jobs":[{"id":"job_a","repoName":"r1","status":"queued"},{"id":"job_b","repoName":"r2","status":"queued"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/jobs":
			_, _ = w.Write([]byte(`{"jobs":[{"id":"job_a","status":"running","repoName":"r1","title":"Sweep","threadId":"th_1"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/jobs/job_a":
			_, _ = w.Write([]byte(`{"job":{"id":"job_a","status":"succeeded","repoName":"r1","title":"Sweep"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/jobs/job_a/logs":
			_, _ = w.Write([]byte(`{"messages":[{"role":"assistant","text":"All tests pass."}]}`))
		case r.Method == http.MethodPost && (r.URL.Path == "/api/jobs/job_a/send" || r.URL.Path == "/api/jobs/job_a/cancel" || r.URL.Path == "/api/jobs/job_a/retry"):
			_, _ = w.Write([]byte(`{"job":{"id":"job_a","status":"running"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/threads":
			_, _ = w.Write([]byte(`{"threads":[{"threadId":"th_1","status":"running","title":"Refactor","model":"claude-sonnet"}],"total":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/threads/th_1":
			_, _ = w.Write([]byte(`{"thread":{"threadId":"th_1"},"messages":[]}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/threads/th_1/"):
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/schedules":
			_, _ = w.Write([]byte(`{"schedules":[{"id":"sch_1","backend":"factory","enabled":true,"title":"Morning","repoName":"r1","nextRunAt":"2026-12-28T07:00:00.000Z"},{"id":"sch_2","backend":"t3","enabled":false,"title":"Paused","repoName":null,"nextRunAt":null}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/schedules":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"schedule":{"id":"sch_new","title":"Nightly"},"webhookSecret":"whsec_test"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/schedules/sch_1":
			_, _ = w.Write([]byte(`{"schedule":{"id":"sch_1","enabled":false}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/schedules/sch_1/trigger":
			_, _ = w.Write([]byte(`{"job":{"id":"job_trig","status":"queued"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/schedules/sch_1":
			_, _ = w.Write([]byte(`{"deleted":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/workflows":
			_, _ = w.Write([]byte(`{"enabled":true,"runs":[],"questions":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/workflows/start":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"result":{"runId":"wf_1"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/workflows/signal":
			_, _ = w.Write([]byte(`{"ok":true,"output":"signaled"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/t3/oauth/start":
			_, _ = w.Write([]byte(`{"authorizeUrl":"https://t3.local/oauth?a=1&b=2","state":"st_1","mcpUrl":"https://t3.local/mcp"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/keys":
			_, _ = w.Write([]byte(`{"keys":[{"id":"key_1","label":"ci","prefix":"t3f_12345678","role":"operator"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/keys":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"key":{"id":"key_2","label":"bot","role":"admin"},"plaintextToken":"t3f_plain"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/keys/key_2":
			_, _ = w.Write([]byte(`{"revoked":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"Not found"}`))
		}
	}))
	defer srv.Close()
	t.Setenv("T3_FACTORY_URL", srv.URL)

	// --- sweep ---
	code, stdout, stderr := runCLI(t, []string{"sweep", "--repos", "r1, r2", "--prompt", "Run tests", "--title", "Nightly"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("sweep failed: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "Dispatched sweep across 2 repos:") || !strings.Contains(stdout, "job_a [queued] r1") {
		t.Fatalf("unexpected sweep output:\n%s", stdout)
	}
	if last.body["worktreeBase"] != "main" || last.body["titlePrefix"] != "Nightly" {
		t.Fatalf("unexpected sweep body: %#v", last.body)
	}

	// --- jobs list/show/logs/send/wait/cancel/retry ---
	code, stdout, stderr = runCLI(t, []string{"jobs", "list", "--status", "running", "--repo", "r1", "--limit", "10"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "job_a [running] r1 - Sweep (th_1)") {
		t.Fatalf("jobs list failed: code=%d out=%q err=%q", code, stdout, stderr)
	}
	if !strings.Contains(last.query, "status=running") || !strings.Contains(last.query, "repo=r1") || !strings.Contains(last.query, "limit=10") {
		t.Fatalf("unexpected jobs list query: %q", last.query)
	}

	code, stdout, stderr = runCLI(t, []string{"jobs", "show", "job_a"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"id": "job_a"`) {
		t.Fatalf("jobs show failed: code=%d out=%q err=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runCLI(t, []string{"jobs", "logs", "job_a", "--limit", "12"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "[assistant]\nAll tests pass.") || last.query != "limit=12" {
		t.Fatalf("jobs logs failed: code=%d out=%q err=%q query=%q", code, stdout, stderr, last.query)
	}

	code, _, stderr = runCLI(t, []string{"jobs", "send", "job_a", "--message", "Please add tests", "--mode", "steer"}, nil)
	if code != 0 || stderr != "" || last.body["message"] != "Please add tests" || last.body["mode"] != "steer" {
		t.Fatalf("jobs send failed: code=%d err=%q body=%#v", code, stderr, last.body)
	}

	code, stdout, stderr = runCLI(t, []string{"jobs", "wait", "job_a"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"status": "succeeded"`) {
		t.Fatalf("jobs wait failed: code=%d out=%q err=%q", code, stdout, stderr)
	}

	code, _, stderr = runCLI(t, []string{"jobs", "cancel", "job_a", "--reason", "superseded"}, nil)
	if code != 0 || stderr != "" || last.body["reason"] != "superseded" {
		t.Fatalf("jobs cancel failed: code=%d err=%q body=%#v", code, stderr, last.body)
	}

	code, _, stderr = runCLI(t, []string{"jobs", "retry", "job_a"}, nil)
	if code != 0 || stderr != "" || last.path != "/api/jobs/job_a/retry" {
		t.Fatalf("jobs retry failed: code=%d err=%q path=%q", code, stderr, last.path)
	}

	// --- threads list/read/send/interrupt/settle ---
	code, stdout, stderr = runCLI(t, []string{"threads", "list", "--project", "proj_1", "--limit", "20"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "th_1 [running] Refactor (claude-sonnet)") {
		t.Fatalf("threads list failed: code=%d out=%q err=%q", code, stdout, stderr)
	}
	if !strings.Contains(last.query, "projectId=proj_1") || !strings.Contains(last.query, "limit=20") {
		t.Fatalf("unexpected threads list query: %q", last.query)
	}

	code, _, stderr = runCLI(t, []string{"threads", "read", "th_1"}, nil)
	if code != 0 || stderr != "" || last.query != "limit=30" {
		t.Fatalf("threads read failed: code=%d err=%q query=%q", code, stderr, last.query)
	}

	code, _, stderr = runCLI(t, []string{"threads", "send", "th_1", "ship it", "--mode", "queue"}, nil)
	if code != 0 || stderr != "" || last.body["message"] != "ship it" || last.body["mode"] != "queue" {
		t.Fatalf("threads send failed: code=%d err=%q body=%#v", code, stderr, last.body)
	}

	code, _, stderr = runCLI(t, []string{"threads", "interrupt", "th_1"}, nil)
	if code != 0 || stderr != "" || last.path != "/api/threads/th_1/interrupt" {
		t.Fatalf("threads interrupt failed: code=%d err=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, []string{"threads", "settle", "th_1"}, nil)
	if code != 0 || stderr != "" || last.path != "/api/threads/th_1/organize" || last.body["action"] != "settle" {
		t.Fatalf("threads settle failed: code=%d err=%q path=%q body=%#v", code, stderr, last.path, last.body)
	}

	// --- schedules list/create (all 5 trigger types)/pause/resume/trigger/delete ---
	code, stdout, stderr = runCLI(t, []string{"schedules"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("schedules list failed: code=%d err=%q", code, stderr)
	}
	if !strings.Contains(stdout, "sch_1 [factory] ON - Morning (r1) next=2026-12-28T07:00:00.000Z") ||
		!strings.Contains(stdout, "sch_2 [t3] PAUSED - Paused (any) next=n/a") {
		t.Fatalf("unexpected schedules list output:\n%s", stdout)
	}

	// cron
	code, stdout, stderr = runCLI(t, []string{
		"schedules", "create", "--title", "Weekday", "--repo", "r1", "--prompt", "Sweep",
		"--type", "cron", "--cron", "0 7 * * 1-5", "--blueprint", "nightly-repo-sweep",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("schedules create cron failed: code=%d err=%q", code, stderr)
	}
	trig := last.body["trigger"].(map[string]any)
	if trig["type"] != "cron" || trig["expression"] != "0 7 * * 1-5" || last.body["worktreeBase"] != "main" {
		t.Fatalf("unexpected cron trigger body: %#v", last.body)
	}

	// interval
	code, _, stderr = runCLI(t, []string{
		"schedules", "create", "--title", "Every 15m", "--repo", "r1", "--prompt", "Check",
		"--type", "interval", "--every-min", "15", "--backend", "t3", "--no-worktree",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("schedules create interval failed: code=%d err=%q", code, stderr)
	}
	trig = last.body["trigger"].(map[string]any)
	if trig["type"] != "interval" || trig["everyMs"] != float64(900000) || last.body["backend"] != "t3" || last.body["worktreeBase"] != nil {
		t.Fatalf("unexpected interval body: %#v", last.body)
	}

	// fixed_time
	code, _, stderr = runCLI(t, []string{
		"schedules", "create", "--title", "Fixed", "--repo", "r1", "--prompt", "Run",
		"--type", "fixed_time", "--time", "08:30", "--weekdays", "1,3,5",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("schedules create fixed_time failed: code=%d err=%q", code, stderr)
	}
	trig = last.body["trigger"].(map[string]any)
	if trig["type"] != "fixed_time" || trig["timeOfDay"] != "08:30" || len(trig["weekdays"].([]any)) != 3 {
		t.Fatalf("unexpected fixed_time trigger: %#v", trig)
	}

	// once
	code, _, stderr = runCLI(t, []string{
		"schedules", "create", "--title", "OneShot", "--repo", "r1", "--prompt", "Run",
		"--type", "once", "--run-at", "2026-12-31T09:00:00Z",
	}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("schedules create once failed: code=%d err=%q", code, stderr)
	}
	trig = last.body["trigger"].(map[string]any)
	if trig["type"] != "once" || trig["runAt"] != "2026-12-31T09:00:00Z" {
		t.Fatalf("unexpected once trigger: %#v", trig)
	}

	// webhook
	code, stdout, stderr = runCLI(t, []string{
		"schedules", "create", "--title", "PR Hook", "--repo", "r1", "--prompt", "Review", "--type", "webhook",
	}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"webhookSecret": "whsec_test"`) {
		t.Fatalf("schedules create webhook failed: code=%d out=%q err=%q", code, stdout, stderr)
	}

	// pause / resume / trigger / delete
	code, _, stderr = runCLI(t, []string{"schedules", "pause", "sch_1"}, nil)
	if code != 0 || stderr != "" || last.method != http.MethodPatch || last.body["enabled"] != false {
		t.Fatalf("schedules pause failed: code=%d err=%q req=%#v", code, stderr, last)
	}
	code, _, stderr = runCLI(t, []string{"schedules", "resume", "sch_1", "--backend", "t3"}, nil)
	if code != 0 || stderr != "" || last.method != http.MethodPatch || last.body["enabled"] != true || last.body["backend"] != "t3" {
		t.Fatalf("schedules resume failed: code=%d err=%q req=%#v", code, stderr, last)
	}
	code, _, stderr = runCLI(t, []string{"schedules", "trigger", "sch_1"}, nil)
	if code != 0 || stderr != "" || last.method != http.MethodPost || last.path != "/api/schedules/sch_1/trigger" {
		t.Fatalf("schedules trigger failed: code=%d err=%q req=%#v", code, stderr, last)
	}
	code, _, stderr = runCLI(t, []string{"schedules", "delete", "sch_1", "--backend", "t3"}, nil)
	if code != 0 || stderr != "" || last.method != http.MethodDelete || last.query != "backend=t3" {
		t.Fatalf("schedules delete failed: code=%d err=%q req=%#v", code, stderr, last)
	}

	// --- workflows list/start/signal ---
	code, stdout, stderr = runCLI(t, []string{"workflows", "list"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"enabled": true`) {
		t.Fatalf("workflows list failed: code=%d out=%q err=%q", code, stdout, stderr)
	}
	code, _, stderr = runCLI(t, []string{"workflows", "start", "deploy", "--key", "rel-1", "--input", `{"env":"prod"}`}, nil)
	if code != 0 || stderr != "" || last.body["workflow"] != "deploy" || last.body["key"] != "rel-1" {
		t.Fatalf("workflows start failed: code=%d err=%q body=%#v", code, stderr, last.body)
	}
	code, _, stderr = runCLI(t, []string{"workflows", "signal", "wf_1", "--wait", "approve", "--value", `{"approved":true}`}, nil)
	if code != 0 || stderr != "" || last.body["runId"] != "wf_1" || last.body["wait"] != "approve" {
		t.Fatalf("workflows signal failed: code=%d err=%q body=%#v", code, stderr, last.body)
	}

	// --- auth connect-t3 ---
	code, stdout, stderr = runCLI(t, []string{"auth", "connect-t3", "--t3-url", "https://t3.local"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "https://t3.local/oauth?a=1&b=2") || last.body["t3BaseUrl"] != "https://t3.local" {
		t.Fatalf("auth connect-t3 human failed: code=%d out=%q err=%q body=%#v", code, stdout, stderr, last.body)
	}
	code, stdout, stderr = runCLI(t, []string{"auth", "connect-t3", "--json"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "https://t3.local/oauth?a=1&b=2") {
		t.Fatalf("auth connect-t3 --json must not HTML-escape '&': code=%d out=%q err=%q", code, stdout, stderr)
	}

	// --- keys list/create/revoke ---
	code, stdout, stderr = runCLI(t, []string{"keys"}, nil)
	if code != 0 || stderr != "" || !strings.Contains(stdout, `"id": "key_1"`) {
		t.Fatalf("keys list failed: code=%d out=%q err=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI(t, []string{"keys", "create", "--label", "bot", "--role", "admin"}, nil)
	if code != 0 || stderr != "" || last.body["label"] != "bot" || last.body["role"] != "admin" || !strings.Contains(stdout, `"plaintextToken": "t3f_plain"`) {
		t.Fatalf("keys create failed: code=%d out=%q err=%q body=%#v", code, stdout, stderr, last.body)
	}
	code, _, stderr = runCLI(t, []string{"keys", "create"}, nil)
	if code != 0 || stderr != "" || last.body["label"] != "Agent Key" || last.body["role"] != "operator" {
		t.Fatalf("keys create defaults failed: code=%d err=%q body=%#v", code, stderr, last.body)
	}
	code, stdout, stderr = runCLI(t, []string{"keys", "revoke", "key_2"}, nil)
	if code != 0 || stderr != "" || last.method != http.MethodDelete || last.path != "/api/keys/key_2" || !strings.Contains(stdout, `"revoked": true`) {
		t.Fatalf("keys revoke failed: code=%d out=%q err=%q req=%#v", code, stdout, stderr, last)
	}
}

func TestHTTPErrorReporting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/blueprints":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Invalid or revoked Factory API key."}`))
		case "/api/keys":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(strings.Repeat("x", 400)))
		}
	}))
	defer srv.Close()

	code, _, stderr := runCLI(t, []string{"blueprints", "--url", srv.URL}, nil)
	if code != 1 || strings.TrimSpace(stderr) != "Invalid or revoked Factory API key." {
		t.Fatalf("expected API error message, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, []string{"keys", "--url", srv.URL}, nil)
	if code != 1 || !strings.HasPrefix(stderr, "HTTP 502: ") || len(strings.TrimSpace(stderr)) > len("HTTP 502: ")+300 {
		t.Fatalf("expected truncated HTTP 502 error, got code=%d len=%d stderr=%q", code, len(stderr), stderr)
	}
}

func TestValidationErrorsDisconnectedStatusAndCancel(t *testing.T) {
	origPoll := waitPollInterval
	waitPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { waitPollInterval = origPoll })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/overview":
			_, _ = w.Write([]byte(`{
				"connection": {
					"mode": "disconnected",
					"t3BaseUrl": "http://127.0.0.1:3773",
					"mcpConnected": false,
					"mcpToolCount": 0,
					"cliAvailable": false,
					"cliVersion": null
				},
				"counts": {}
			}`))
		case "/api/jobs/job_slow":
			_, _ = w.Write([]byte(`{"job":{"id":"job_slow","status":"running"}}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	t.Setenv("T3_FACTORY_URL", srv.URL)

	// Disconnected human output
	code, stdout, stderr := runCLI(t, []string{"status"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("status disconnected failed: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "not connected") || !strings.Contains(stdout, "unavailable") {
		t.Fatalf("expected not connected + unavailable in output:\n%s", stdout)
	}

	// Nil ctx/stdin/stdout/stderr safety
	if got := Run(nil, []string{"--help"}, nil, nil, nil, nil); got != 0 {
		t.Fatalf("expected exit 0 with nil io/ctx, got %d", got)
	}

	// Context cancellation during jobs wait
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	var stdoutBuf, stderrBuf bytes.Buffer
	code = Run(ctx, []string{"jobs", "wait", "job_slow", "--timeout", "10"}, nil, &stdoutBuf, &stderrBuf, nil)
	if code != 1 || !strings.Contains(stderrBuf.String(), "context canceled") {
		t.Fatalf("expected context canceled exit 1, got code=%d stderr=%q", code, stderrBuf.String())
	}

	// Argument validation error cases
	errCases := []struct {
		args    []string
		wantSub string
	}{
		{[]string{"blueprints", "bogus"}, "Unknown command"},
		{[]string{"repos", "bogus"}, "Unknown command"},
		{[]string{"repos", "add"}, "Usage: t3-factory repos add"},
		{[]string{"repos", "clone"}, "Usage: t3-factory repos clone"},
		{[]string{"dispatch"}, "Usage: t3-factory dispatch"},
		{[]string{"sweep"}, "Usage: t3-factory sweep"},
		{[]string{"sweep", "--repos", " , ", "--prompt", "hi"}, "Usage: t3-factory sweep"},
		{[]string{"jobs", "show"}, `Missing jobId for "jobs show"`},
		{[]string{"jobs", "send", "job_1"}, "Usage: t3-factory jobs send"},
		{[]string{"jobs", "wait", "job_1", "--timeout", "abc"}, "invalid --timeout"},
		{[]string{"jobs", "bogus"}, "Unknown command"},
		{[]string{"threads", "read"}, `Missing threadId for "threads read"`},
		{[]string{"threads", "send", "th_1"}, "Usage: t3-factory threads send"},
		{[]string{"threads", "bogus"}, "Unknown command"},
		{[]string{"schedules", "create"}, "Usage: t3-factory schedules create"},
		{[]string{"schedules", "create", "--title", "t", "--repo", "r", "--prompt", "p", "--type", "cron"}, "--cron"},
		{[]string{"schedules", "create", "--title", "t", "--repo", "r", "--prompt", "p", "--type", "interval", "--every-min", "0"}, "invalid --every-min"},
		{[]string{"schedules", "create", "--title", "t", "--repo", "r", "--prompt", "p", "--type", "fixed_time", "--weekdays", "mon"}, "invalid weekday"},
		{[]string{"schedules", "create", "--title", "t", "--repo", "r", "--prompt", "p", "--type", "once"}, "--run-at"},
		{[]string{"schedules", "create", "--title", "t", "--repo", "r", "--prompt", "p", "--type", "bogus"}, "invalid schedule type"},
		{[]string{"schedules", "pause"}, `Missing scheduleId for "schedules pause"`},
		{[]string{"schedules", "bogus"}, "Unknown command"},
		{[]string{"workflows", "start"}, "Usage: t3-factory workflows start"},
		{[]string{"workflows", "start", "wf", "--key", "k", "--input", "{bad"}, "invalid --input JSON"},
		{[]string{"workflows", "signal", "run_1"}, "Usage: t3-factory workflows signal"},
		{[]string{"workflows", "signal", "run_1", "--wait", "w", "--value", "{bad"}, "invalid --value JSON"},
		{[]string{"workflows", "bogus"}, "Unknown command"},
		{[]string{"auth", "bogus"}, "Unknown command"},
		{[]string{"keys", "revoke"}, "Usage: t3-factory keys revoke"},
		{[]string{"keys", "bogus"}, "Unknown command"},
	}
	for _, tc := range errCases {
		code, _, stderr := runCLI(t, tc.args, nil)
		if code != 1 {
			t.Fatalf("args %v: expected exit 1, got %d (stderr=%q)", tc.args, code, stderr)
		}
		if !strings.Contains(stderr, tc.wantSub) {
			t.Fatalf("args %v: expected stderr containing %q, got %q", tc.args, tc.wantSub, stderr)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	for _, argv := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		code, stdout, stderr := runCLI(t, argv, nil)
		if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "t3-software-factory ") {
			t.Fatalf("args %v: code=%d stdout=%q stderr=%q", argv, code, stdout, stderr)
		}
	}
	code, stdout, stderr := runCLI(t, []string{"version", "--json"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("version --json failed: code=%d stderr=%q", code, stderr)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("invalid json output: %v (%q)", err, stdout)
	}
	if payload["service"] != "t3-software-factory" || payload["version"] == "" {
		t.Fatalf("unexpected version payload: %#v", payload)
	}
}
