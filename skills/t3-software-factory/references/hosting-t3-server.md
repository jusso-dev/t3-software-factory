# Hosting T3 Code + T3 Software Factory on a Server

## Architecture

```
External Agents (Claude / Codex / Antigravity / OpenCode / CI / Webhooks)
   │  Streamable HTTP MCP (/mcp)  OR  t3-factory CLI  OR  Browser Web UI
   ▼
T3 Software Factory Control Plane (:4377, SQLite + Queue + Cron + Web UI)
   │  1) Official OAuth 2.1 Streamable HTTP MCP  ->  T3 Code Server (:3773/mcp)
   │  2) Co-located `t3` CLI                     ->  Local threads & Durable Workflows
   ▼
Hosted T3 Code Daemon (`t3 service install` / `t3 serve`)
   │  Multi-provider coding agents in isolated git worktrees
   ▼
Code Repositories on Server + Linked T3 Environments (Tailnet Fleet)
```

## 1. Host T3 Code Headlessly on Linux (Ubuntu / Debian) or macOS

1. Install `t3` on the server and configure your model providers (`claude`, `codex`, `opencode`, `antigravity`, etc.).
2. Install T3 Code as a persistent user background service:
   ```bash
   t3 service install
   t3 status --json
   ```
3. On Linux with systemd, protect the T3 Code server from agent OOM kills:
   ```bash
   t3 service protect
   ```
4. (Optional) Enable Durable Workflows in `~/.t3/userdata/settings.json`:
   ```json
   { "workflowsEnabled": true }
   ```
   Then restart: `t3 service restart`.
5. Keep T3 Code bound to loopback (`127.0.0.1:3773`) when co-located with `t3-factory`, OR expose over your Tailnet with `t3 up --lan` / `t3 serve --tailscale-serve`.

## 2. Run T3 Software Factory Alongside T3 Code

Build once:
```bash
pnpm install
pnpm build
```

Start with systemd (`deploy/systemd/t3-factory.service`) on Linux or launchd (`deploy/launchd/com.t3factory.server.plist`) on macOS.

Recommended environment variables for a hosted Tailnet server:
```bash
T3_FACTORY_HOST=127.0.0.1            # Put Tailscale Serve or Caddy in front for HTTPS
T3_FACTORY_PORT=4377
T3_FACTORY_BASE_URL=https://t3-host.your-tailnet.ts.net:4377
T3_CODE_URL=http://127.0.0.1:3773
T3_FACTORY_REQUIRE_AUTH=true         # Enforce Bearer t3f_* keys on all non-loopback requests
T3_FACTORY_MAX_CONCURRENCY=4
T3_FACTORY_SERIALIZE_PER_REPO=true
```

Expose privately over Tailscale HTTPS (LAN/Tailnet only, never Funnel/public):
```bash
tailscale serve --bg --https=4377 http://127.0.0.1:4377
```

## 3. Link T3 Code MCP via OAuth 2.1 (One-Time Approval)

1. Open the Factory Web UI (`https://<tailnet-host>:4377/?view=connect` or `http://127.0.0.1:4377/?view=connect`).
2. Confirm the **T3 Code Server Origin** (`http://127.0.0.1:3773` or remote Tailnet URL).
3. Click **Connect T3 Code via OAuth 2.1** (or run `t3-factory auth connect-t3`).
4. Approve the OAuth prompt in T3 Code. The token is stored mode `0600` in `~/.t3-factory/t3-oauth.json`.

## 4. Issue Scoped Agent Keys & Connect Remote Agents

Issue a key in **Connect & API** or via CLI:
```bash
t3-factory keys create --label "claude-macbook" --role operator
```
Store the `t3f_...` token in your secrets manager (never commit to git or `.env` files).

Connect remote agents:
- **Claude Code (HTTP MCP)**:
  ```bash
  claude mcp add --transport http t3-factory https://<tailnet-host>:4377/mcp \
    --header "Authorization: Bearer ${T3_FACTORY_TOKEN}"
  ```
- **Codex / Cursor / Antigravity / OpenCode (Stdio MCP Bridge)**:
  Run `t3-factory mcp` with `T3_FACTORY_URL` and `T3_FACTORY_TOKEN` injected from your secrets manager or environment.
