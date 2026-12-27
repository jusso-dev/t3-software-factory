package t3

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

func writeFakeT3Binary(t *testing.T, script string) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "t3-fake")
	full := "#!/bin/sh\nset -eu\n" + script + "\n"
	if err := os.WriteFile(binPath, []byte(full), 0o755); err != nil {
		t.Fatalf("write fake t3 script: %v", err)
	}
	return binPath
}

func TestCLIAdapter_MissingBinaryDegradesGracefully(t *testing.T) {
	cli := NewCLIAdapter("/nonexistent-t3-binary-xyz-999", nil)
	ctx := context.Background()

	status := cli.CheckStatus(ctx)
	if status.Available {
		t.Fatalf("expected Available=false for missing binary")
	}
	if status.Error == nil || *status.Error == "" {
		t.Fatalf("expected non-empty error for missing binary")
	}

	questions := cli.ListWorkflowQuestions(ctx)
	if questions == nil || len(questions) != 0 {
		t.Fatalf("expected non-nil empty questions slice, got %#v", questions)
	}
}

func TestCLIAdapter_StatusAndBaseDir(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "args.log")
	bin := writeFakeT3Binary(t, `
echo "$*" >> "`+logFile+`"
case "$1" in
  status)
    echo '{"service":{"installed":true,"installedVersion":"0.1.18"},"connect":{"enabled":true},"lan":{"enabled":false}}'
    ;;
  mcp)
    echo '{"url":"http://127.0.0.1:3773/mcp"}'
    ;;
  *)
    echo "unexpected args: $*" >&2
    exit 1
    ;;
esac
`)

	baseDir := "/tmp/custom-t3-home"
	cli := NewCLIAdapter(bin, &baseDir)
	res := cli.CheckStatus(context.Background())

	if !res.Available {
		t.Fatalf("expected Available=true, got error=%v", types.DerefStr(res.Error))
	}
	if types.DerefStr(res.Version) != "0.1.18" {
		t.Fatalf("expected version 0.1.18, got %q", types.DerefStr(res.Version))
	}
	if res.ServiceInstalled == nil || !*res.ServiceInstalled {
		t.Fatalf("expected serviceInstalled=true")
	}
	if res.ConnectEnabled == nil || !*res.ConnectEnabled {
		t.Fatalf("expected connectEnabled=true")
	}
	if res.LANEnabled == nil || *res.LANEnabled {
		t.Fatalf("expected lanEnabled=false")
	}
	if types.DerefStr(res.MCPURL) != "http://127.0.0.1:3773/mcp" {
		t.Fatalf("unexpected mcpUrl: %q", types.DerefStr(res.MCPURL))
	}

	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	if !strings.Contains(string(logged), "--base-dir /tmp/custom-t3-home") {
		t.Fatalf("expected --base-dir in invocations, got:\n%s", string(logged))
	}
}

func TestCLIAdapter_StatusToleratesMCPURLFailure(t *testing.T) {
	bin := writeFakeT3Binary(t, `
case "$1" in
  status)
    echo '{"service":{"installed":false,"installedVersion":"0.1.17"}}'
    ;;
  mcp)
    echo 'mcp disabled' >&2
    exit 1
    ;;
esac
`)

	cli := NewCLIAdapter(bin, nil)
	res := cli.CheckStatus(context.Background())
	if !res.Available {
		t.Fatalf("expected Available=true even if mcp url fails")
	}
	if res.MCPURL != nil {
		t.Fatalf("expected nil mcpUrl, got %q", *res.MCPURL)
	}
	if types.DerefStr(res.Version) != "0.1.17" {
		t.Fatalf("expected version 0.1.17, got %q", types.DerefStr(res.Version))
	}
}

func TestCLIAdapter_ThreadsProjectsEnvironmentsWorkflows(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "args.log")
	bin := writeFakeT3Binary(t, `
printf '%s\n' "$*" >> "`+logFile+`"
case "$1 $2" in
  "thread list")
    echo '[{"threadId":"thr_1","projectId":"proj_1","title":"Fix tests","status":"running","pullRequestCount":2,"openPullRequestCount":1,"waitingForInput":true,"updatedAt":"2026-12-27T12:00:00.000Z"}]'
    ;;
  "thread show")
    echo '{"thread":{"id":"thr_1","title":"Fix tests","status":"completed"},"messages":[{"role":"user","text":"Fix bug"},{"role":"assistant","runId":"run_9","text":"Done!"}]}'
    ;;
  "thread start")
    echo '{"thread":{"threadId":"thr_new","link":"http://127.0.0.1:3773/threads/thr_new"}}'
    ;;
  "thread send")
    echo 'sent ok'
    ;;
  "project add")
    echo 'Added project'
    ;;
  "project remove")
    echo 'Removed project'
    ;;
  "environment list")
    cat <<'EOF'
MacBook Pro (env_mac)
connected, access read-write, expires 2027-01-01T00:00:00Z
https://mac.example.ts.net

EC2 Runner (env_ec2)
offline, access read-only
https://ec2.example.ts.net

Malformed header line without parens
ignored
EOF
    ;;
  "workflow list")
    echo '{"runs":[{"runId":"wf_1","name":"nightly-audit","key":"k1","status":"running","tags":["sec","auto"]}]}'
    ;;
  "workflow questions")
    echo '[{"runId":"wf_1","wait":"approve","prompt":"Ship it?"}]'
    ;;
  "workflow start")
    echo '{"runId":"wf_2","status":"started"}'
    ;;
  "workflow signal")
    echo 'signaled'
    ;;
  *)
    echo "unhandled: $*" >&2
    exit 1
    ;;
esac
`)

	baseDir := "/data/t3"
	cli := NewCLIAdapter(bin, &baseDir)
	ctx := context.Background()

	// ListThreads
	threads, err := cli.ListThreads(ctx, "/repos/app")
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 1 || threads[0].ThreadID != "thr_1" || !threads[0].WaitingForInput || threads[0].PullRequestCount != 2 {
		t.Fatalf("unexpected threads: %#v", threads)
	}

	// ShowThread
	detail, err := cli.ShowThread(ctx, "thr_1", 25)
	if err != nil {
		t.Fatalf("ShowThread: %v", err)
	}
	if detail.Source != types.ThreadDetailSourceCLI || detail.Thread.ThreadID != "thr_1" {
		t.Fatalf("unexpected detail header: %#v", detail)
	}
	if len(detail.Messages) != 2 || types.DerefStr(detail.Messages[0].ID) != "cli-msg-0" || types.DerefStr(detail.Messages[0].Type) != "user_message" || types.DerefStr(detail.Messages[1].Type) != "assistant_message" {
		t.Fatalf("unexpected messages: %#v", detail.Messages)
	}
	if detail.RecentRuns == nil {
		t.Fatalf("RecentRuns must be non-nil")
	}

	// StartThread with provider+model+options
	started, err := cli.StartThread(ctx, CLIStartThreadOptions{
		Project:  "/repos/app",
		Message:  "Implement feature",
		Title:    "Feature",
		Worktree: "main",
		Branch:   "factory/abc",
		Provider: "claude-code",
		Model:    "claude-sonnet-4-6",
		Options:  map[string]any{"effort": "high", "fast": false},
	})
	if err != nil {
		t.Fatalf("StartThread: %v", err)
	}
	if started.ThreadID != "thr_new" || types.DerefStr(started.Link) != "http://127.0.0.1:3773/threads/thr_new" {
		t.Fatalf("unexpected started result: %#v", started)
	}

	// StartThread with provider ONLY (no model) must NOT pass --provider/--model/--option
	_, err = cli.StartThread(ctx, CLIStartThreadOptions{
		Project:  "/repos/app",
		Message:  "No model",
		Provider: "claude-code",
		Options:  map[string]any{"effort": "high"},
	})
	if err != nil {
		t.Fatalf("StartThread without model: %v", err)
	}

	// SendThread plain text fallback
	sendRes, err := cli.SendThread(ctx, "thr_1", "continue")
	if err != nil {
		t.Fatalf("SendThread: %v", err)
	}
	if sendRes["ok"] != true || sendRes["output"] != "sent ok" {
		t.Fatalf("unexpected sendRes: %#v", sendRes)
	}

	// AddProject / RemoveProject
	if out, err := cli.AddProject(ctx, "/repos/app", "App"); err != nil || out != "Added project" {
		t.Fatalf("AddProject: %q, %v", out, err)
	}
	if out, err := cli.RemoveProject(ctx, "/repos/app"); err != nil || out != "Removed project" {
		t.Fatalf("RemoveProject: %q, %v", out, err)
	}

	// ListEnvironments block regex parser
	envs, err := cli.ListEnvironments(ctx)
	if err != nil {
		t.Fatalf("ListEnvironments: %v", err)
	}
	if len(envs) != 2 {
		t.Fatalf("expected 2 environments, got %d: %#v", len(envs), envs)
	}
	if envs[0].Label != "MacBook Pro" || envs[0].EnvironmentID != "env_mac" || envs[0].Status != "connected" ||
		types.DerefStr(envs[0].Access) != "read-write" || types.DerefStr(envs[0].ExpiresAt) != "2027-01-01T00:00:00Z" ||
		types.DerefStr(envs[0].URL) != "https://mac.example.ts.net" {
		t.Fatalf("unexpected env[0]: %#v", envs[0])
	}
	if envs[1].EnvironmentID != "env_ec2" || envs[1].Status != "offline" || types.DerefStr(envs[1].Access) != "read-only" || envs[1].ExpiresAt != nil {
		t.Fatalf("unexpected env[1]: %#v", envs[1])
	}

	// Workflows
	enabled, runs, msg, err := cli.ListWorkflows(ctx, "running", 10)
	if err != nil || !enabled || msg != "" || len(runs) != 1 || runs[0].ID != "wf_1" || runs[0].Workflow != "nightly-audit" || len(runs[0].Tags) != 2 {
		t.Fatalf("ListWorkflows unexpected: enabled=%v runs=%#v msg=%q err=%v", enabled, runs, msg, err)
	}
	questions := cli.ListWorkflowQuestions(ctx)
	if len(questions) != 1 || questions[0]["wait"] != "approve" {
		t.Fatalf("ListWorkflowQuestions unexpected: %#v", questions)
	}
	wfStarted, err := cli.StartWorkflow(ctx, "nightly-audit", "k2", map[string]any{"repo": "mitt"})
	if err != nil || wfStarted["runId"] != "wf_2" {
		t.Fatalf("StartWorkflow unexpected: %#v err=%v", wfStarted, err)
	}
	sigRes, err := cli.SignalWorkflow(ctx, types.SignalWorkflowRequest{
		RunID: "wf_1",
		Wait:  "approve",
		Value: map[string]any{"approved": true},
		ID:    "sig_1",
	})
	if err != nil || !sigRes.OK || sigRes.Output != "signaled" {
		t.Fatalf("SignalWorkflow unexpected: %#v err=%v", sigRes, err)
	}

	// Verify exact CLI arg ordering in log
	rawLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawLog)), "\n")
	// Check startThread with provider+model+options placed --base-dir before positional args
	foundFullStart := false
	foundNoModelStart := false
	for _, line := range lines {
		if strings.Contains(line, "Implement feature") {
			foundFullStart = true
			wantSub := "--provider claude-code --model claude-sonnet-4-6 --option effort=high --option fast=false --json --base-dir /data/t3 /repos/app Implement feature"
			if !strings.Contains(line, wantSub) {
				t.Fatalf("unexpected thread start args:\ngot:  %s\nwant substring: %s", line, wantSub)
			}
		}
		if strings.Contains(line, "No model") {
			foundNoModelStart = true
			if strings.Contains(line, "--provider") || strings.Contains(line, "--model") || strings.Contains(line, "--option") {
				t.Fatalf("provider/model/option must not be passed when model is empty: %s", line)
			}
		}
	}
	if !foundFullStart || !foundNoModelStart {
		t.Fatalf("expected both thread start invocations in log:\n%s", string(rawLog))
	}
}

func TestCLIAdapter_WorkflowsOffGracefulDetection(t *testing.T) {
	bin := writeFakeT3Binary(t, `
echo "Error: Workflows are off in user settings" >&2
exit 1
`)
	cli := NewCLIAdapter(bin, nil)
	enabled, runs, msg, err := cli.ListWorkflows(context.Background(), "", 50)
	if err != nil {
		t.Fatalf("expected nil error when workflows are off, got: %v", err)
	}
	if enabled {
		t.Fatalf("expected enabled=false")
	}
	if runs == nil || len(runs) != 0 {
		t.Fatalf("expected non-nil empty runs, got %#v", runs)
	}
	if !strings.Contains(strings.ToLower(msg), "workflows are off") {
		t.Fatalf("expected message explaining workflows are off, got %q", msg)
	}
}

func TestCLIAdapter_Timeout(t *testing.T) {
	bin := writeFakeT3Binary(t, `sleep 5`)
	cli := NewCLIAdapter(bin, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, _, err := cli.run(ctx, []string{"status"}, 5*time.Second)
	if err == nil {
		t.Fatalf("expected timeout error")
	}
}
