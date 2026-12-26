# T3 Software Factory: CLI & MCP Tool Reference

## MCP Tools (`/mcp` or `t3-factory mcp`)

| Tool | Purpose |
| --- | --- |
| `factory_status` | Overall factory health, T3 connection mode (`mcp+cli`, `mcp`, `cli`), worker counts, concurrency config |
| `factory_repos_list` | List registered repositories on the T3 Code host (or a linked environment) |
| `factory_repo_register` | Register an existing workspace directory on the T3 Code host |
| `factory_repo_clone` | Clone a git URL or GitHub `owner/repo` onto the T3 Code host and register it |
| `factory_capabilities` | List authenticated T3 Code providers, model slugs, model options, and linked environments |
| `factory_blueprints_list` | List reusable multi-stage blueprints (`feature-to-pr`, `bugfix-worktree`, `nightly-repo-sweep`, `security-audit`, `dependabot-triage`, custom) |
| `factory_dispatch_job` | Enqueue a single task or multi-stage blueprint job targeting a repo and optional git worktree/branch/model |
| `factory_sweep_repos` | Fan out one command or blueprint across up to 30 repositories concurrently |
| `factory_jobs_list` | List Factory jobs with optional `status`, `repo`, and `limit` filters |
| `factory_job_get` | Inspect a job's current stage, thread link, output summary, and errors |
| `factory_job_logs` | Read the live T3 Code message transcript for a Factory job |
| `factory_job_send` | Steer, queue a follow-up, or answer a waiting question on a Factory job |
| `factory_job_cancel` | Cancel a queued/running job and interrupt its underlying T3 thread |
| `factory_threads_list` | List live T3 Code threads across all repositories (including non-factory threads) |
| `factory_thread_read` | Read messages or tool activity from any T3 Code thread |
| `factory_thread_send` | Send `auto`, `steer`, `queue`, or `restart` messages to any T3 Code thread |
| `factory_schedules_list` | Unified list of Factory schedules and native T3 Code schedules |
| `factory_schedule_create` | Create a cron, interval, fixed_time, once, or signed webhook schedule (`backend: "factory" \| "t3"`) |
| `factory_schedule_update` | Pause, resume, rename, or update an existing schedule |
| `factory_schedule_trigger` | Run a schedule immediately |
| `factory_schedule_delete` | Delete a schedule |
| `factory_workflows_list` | List durable T3 Code workflow runs and open human questions |
| `factory_workflow_start` | Start a durable T3 Code workflow with an idempotent `--key` |
| `factory_workflow_signal` | Wake a waiting workflow or answer its question |

## CLI Cheatsheet (`t3-factory`)

Environment variables:
- `T3_FACTORY_URL` — Factory origin (default `http://127.0.0.1:4377`)
- `T3_FACTORY_TOKEN` — Scoped Bearer API key (`t3f_...`) for remote servers

```bash
# Status & discovery
t3-factory status --json
t3-factory repos list --json
t3-factory blueprints list --json
t3-factory capabilities --json

# Dispatch single job or blueprint
t3-factory dispatch --repo my-app --worktree main --blueprint feature-to-pr \
  --prompt "Add CSV export for audit logs" --json

# Dispatch & block until completion (0=ok, 1=failed, 2=needs input)
t3-factory dispatch --repo my-app --worktree main --prompt "Fix failing lint" --wait --json

# Fan-out sweep
t3-factory sweep --repos web-app,api-service,worker --blueprint nightly-repo-sweep \
  --prompt "Run test suite and summarize any failures" --json

# Inspect & steer
t3-factory jobs list --status running --json
t3-factory jobs logs <jobId> --limit 30
t3-factory jobs send <jobId> "Use pnpm test instead of npm test" --mode steer

# Schedules
t3-factory schedules list --json
t3-factory schedules create --title "Daily Audit" --repo my-app \
  --type cron --cron "0 7 * * 1-5" --blueprint security-audit \
  --prompt "Audit recent commits for auth regressions" --json
t3-factory schedules trigger <scheduleId> --json
t3-factory schedules pause <scheduleId> --json

# Stdio MCP bridge for Codex / Cursor / Antigravity / OpenCode
t3-factory mcp
```
