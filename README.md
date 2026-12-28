<p align="center">
  <img src="docs/assets/readme-banner.png" alt="T3 Software Factory — Autonomous Control Plane for Hosted T3 Code" width="100%" />
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.24" />
  <img src="https://img.shields.io/badge/SQLite-Pure%20Go%20(CGO__ENABLED%3D0)-2563EB?style=flat-square" alt="Pure Go SQLite" />
  <img src="https://img.shields.io/badge/MCP-24%20Tools%20(HTTP%20%2B%20Stdio)-0F172A?style=flat-square" alt="24 MCP Tools" />
  <img src="https://img.shields.io/badge/License-MIT-334155?style=flat-square" alt="MIT License" />
</p>

# T3 Software Factory

Turn a hosted **T3 Code** server (`t3 serve` / `t3 service install`) into an autonomous **Software Factory** with:

1. **Single-Binary Go Backend & CLI (`bin/t3-factory`)**: Pure Go 1.24 server + CLI + stdio MCP bridge (pure-Go SQLite via `modernc.org/sqlite`, zero CGO required for static Linux/macOS cross-builds).
2. **Web Control Plane UI (`web/` -> `dist/web/`)**: Monitor active workers, T3 threads across all repos, human-in-the-loop questions, multi-stage blueprint progress, schedules, webhooks, linked T3 hosts, and live agent transcripts (with inline steer, reply, interrupt, and settle controls).
3. **External Agent MCP Server** (`/mcp` stateless Streamable HTTP + `t3-factory mcp` stdio bridge): 24 `factory_*` tools so Claude Code, Codex, Antigravity, OpenCode, Cursor, or autonomous bots can dispatch repo tasks, run multi-stage pipelines, fan out multi-repo sweeps, and manage schedules.
4. **Remote Factory CLI (`t3-factory`)**: Machine-readable `--json` CLI that talks to a local OR remote hosted T3 Software Factory over HTTP/HTTPS with scoped Bearer API keys.
5. **Hybrid Official T3 Code Bridge**: Connects via T3 Code's official **OAuth 2.1 + PKCE Streamable HTTP MCP** (`/mcp`) AND co-located **`t3` CLI** (for zero-config local operation + Durable Workflows).
6. **Reusable Agent Skill (`skills/t3-software-factory/SKILL.md`)** + **Server Hosting Kit (`deploy/`)** for systemd (Linux), launchd (macOS), and Tailscale Serve.

## Quickstart (Local or Server)

Requires Go 1.24+, Node.js 22+ / `pnpm` (for building the Vite web UI), and `t3` running locally or remotely.

```bash
pnpm install
make build
./bin/t3-factory serve
```

Or via `pnpm` scripts:

```bash
pnpm build
pnpm start
```

Open **http://127.0.0.1:4377** in your browser.

- **Works immediately** via co-located `t3` CLI if T3 Code is running on the same machine.
- Click **Connect & API -> Connect T3 Code via OAuth 2.1** (one-time browser approval) to unlock full native T3 Code MCP access across all projects, live threads, native T3 schedules, model/provider capabilities, and remote T3 Code servers.

For live development (hot-reloading Vite web UI + Go server):

```bash
pnpm dev
```

### Static Linux Cross-Builds

```bash
make build-linux-amd64   # outputs bin/t3-factory-linux-amd64 (CGO_ENABLED=0)
make build-linux-arm64   # outputs bin/t3-factory-linux-arm64 (CGO_ENABLED=0)
```

Deploy `bin/t3-factory-linux-amd64` alongside `dist/web/` (point `T3_FACTORY_WEB_DIR` or place `dist/web` next to the binary).

## CLI & MCP Usage

```bash
# Point at a hosted server
export T3_FACTORY_URL="https://t3-host.your-tailnet.ts.net:4377"
export T3_FACTORY_TOKEN="t3f_..."

# Status & repos
./bin/t3-factory status --json
./bin/t3-factory repos list --json

# Dispatch a 3-stage Feature-to-PR pipeline in a fresh git worktree
./bin/t3-factory dispatch --repo my-app --blueprint feature-to-pr --worktree main \
  --prompt "Add CSV export for audit logs with tests" --json

# Fan out a health sweep across multiple repos
./bin/t3-factory sweep --repos web-app,api-service,worker --blueprint nightly-repo-sweep \
  --prompt "Run unit tests and check for failing builds" --json

# Create a recurring cron schedule
./bin/t3-factory schedules create --title "Weekday Morning Sweep" --repo my-app \
  --type cron --cron "0 7 * * 1-5" --blueprint nightly-repo-sweep \
  --prompt "Run test suite and summarize regressions" --json

# Run stdio MCP bridge for Codex / Cursor / Antigravity / OpenCode
./bin/t3-factory mcp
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
make build
go vet ./...
go test -race -count=1 ./...
node --test tests/factory.test.mjs
```
