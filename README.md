# T3 Software Factory

Turn a hosted **T3 Code** server (`t3 serve` / `t3 service install`) into an autonomous **Software Factory** with:

1. **Web Control Plane UI**: Monitor active workers, T3 threads across all repos, human-in-the-loop questions, multi-stage blueprint progress, schedules, webhooks, linked T3 hosts, and live agent transcripts (with inline steer, reply, interrupt, and settle controls).
2. **External Agent MCP Server** (`/mcp` Streamable HTTP + `t3-factory mcp` stdio bridge): 20+ `factory_*` tools so Claude Code, Codex, Antigravity, OpenCode, Cursor, or autonomous bots can dispatch repo tasks, run multi-stage pipelines, fan out multi-repo sweeps, and manage schedules.
3. **Remote Factory CLI (`t3-factory`)**: Machine-readable `--json` CLI that talks to a local OR remote hosted T3 Software Factory over HTTP/HTTPS with scoped Bearer API keys.
4. **Hybrid Official T3 Code Bridge**: Connects via T3 Code's official **OAuth 2.1 + PKCE Streamable HTTP MCP** (`/mcp`) AND co-located **`t3` CLI** (for zero-config local operation + Durable Workflows).
5. **Reusable Agent Skill (`skills/t3-software-factory/SKILL.md`)** + **Server Hosting Kit (`deploy/`)** for systemd (Linux), launchd (macOS), and Tailscale Serve.

## Quickstart (Local or Server)

Requires Node.js 22.5+ (tested on Node 26 with built-in `node:sqlite`) and `t3` running locally or remotely.

```bash
pnpm install
pnpm build
pnpm start
```

Open **http://127.0.0.1:4377** in your browser.

- **Works immediately** via co-located `t3` CLI if T3 Code is running on the same machine.
- Click **Connect & API -> Connect T3 Code via OAuth 2.1** (one-time browser approval) to unlock full native T3 Code MCP access across all projects, live threads, native T3 schedules, model/provider capabilities, and remote T3 Code servers.

For live development (hot-reloading web UI + server):
```bash
pnpm dev
```

## CLI & MCP Usage

```bash
# Link CLI globally (optional)
pnpm link --global

# Point at a hosted server
export T3_FACTORY_URL="https://t3-host.your-tailnet.ts.net:4377"
export T3_FACTORY_TOKEN="t3f_..."

# Status & repos
t3-factory status --json
t3-factory repos list --json

# Dispatch a 3-stage Feature-to-PR pipeline in a fresh git worktree
t3-factory dispatch --repo my-app --blueprint feature-to-pr --worktree main \
  --prompt "Add CSV export for audit logs with tests" --json

# Fan out a health sweep across multiple repos
t3-factory sweep --repos web-app,api-service,worker --blueprint nightly-repo-sweep \
  --prompt "Run unit tests and check for failing builds" --json

# Create a recurring cron schedule
t3-factory schedules create --title "Weekday Morning Sweep" --repo my-app \
  --type cron --cron "0 7 * * 1-5" --blueprint nightly-repo-sweep \
  --prompt "Run test suite and summarize regressions" --json

# Run stdio MCP bridge for Codex / Cursor / Antigravity / OpenCode
t3-factory mcp
```

## Install the Agent Skill

```bash
bash deploy/install-skill.sh
# Or install into your personal global-agent-skills directory:
# bash deploy/install-skill.sh ~/.agent-skills/skills/t3-software-factory
```

## Testing

```bash
pnpm typecheck
pnpm build
pnpm test
```
