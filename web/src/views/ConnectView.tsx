import React, { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  KeyRound,
  Link2,
  Plus,
  Server,
  Trash2,
  Unlink,
} from 'lucide-react';
import type { FactoryApiKeySummary, FactoryOverview } from '@shared/types';
import { StatusPill } from '../components/StatusPill';
import { api, formatRelativeTime, getStoredToken, setStoredToken } from '../lib/api';

interface ConnectViewProps {
  overview: FactoryOverview;
  onRefresh: () => void;
}

export const ConnectView: React.FC<ConnectViewProps> = ({ overview, onRefresh }) => {
  const [t3Url, setT3Url] = useState(overview.config.t3BaseUrl);
  const [maxConc, setMaxConc] = useState(String(overview.config.maxConcurrency));
  const [serializeRepo, setSerializeRepo] = useState(overview.config.serializePerRepo);
  const [savingCfg, setSavingCfg] = useState(false);
  const [oauthBusy, setOauthBusy] = useState(false);
  const [oauthErr, setOauthErr] = useState<string | null>(null);

  const [keys, setKeys] = useState<FactoryApiKeySummary[]>([]);
  const [newKeyLabel, setNewKeyLabel] = useState('');
  const [newKeyRole, setNewKeyRole] = useState<'operator' | 'admin' | 'reader'>('operator');
  const [freshToken, setFreshToken] = useState<string | null>(null);
  const [browserToken, setBrowserToken] = useState(getStoredToken());
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const loadKeys = async () => {
    try {
      const res = await api.listKeys();
      setKeys(res.keys);
    } catch {
      // Ignore if unauthorized
    }
  };

  useEffect(() => {
    void loadKeys();
  }, []);

  const copyText = (id: string, text: string) => {
    void navigator.clipboard.writeText(text);
    setCopiedId(id);
    setTimeout(() => setCopiedId((prev) => (prev === id ? null : prev)), 1500);
  };

  const handleConnectT3 = async () => {
    setOauthBusy(true);
    setOauthErr(null);
    try {
      const flow = await api.startT3OAuth(t3Url.trim());
      window.location.href = flow.authorizeUrl;
    } catch (err) {
      setOauthErr(err instanceof Error ? err.message : String(err));
      setOauthBusy(false);
    }
  };

  const handleDisconnectT3 = async () => {
    await api.disconnectT3OAuth();
    onRefresh();
  };

  const handleSaveConfig = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingCfg(true);
    try {
      await api.updateConfig({
        t3BaseUrl: t3Url.trim(),
        maxConcurrency: Number.parseInt(maxConc, 10) || 4,
        serializePerRepo: serializeRepo,
      });
      onRefresh();
    } finally {
      setSavingCfg(false);
    }
  };

  const handleCreateKey = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await api.createKey(newKeyLabel.trim() || 'External Agent', newKeyRole);
    setFreshToken(res.plaintextToken);
    setNewKeyLabel('');
    await loadKeys();
  };

  const handleRevokeKey = async (id: string) => {
    await api.revokeKey(id);
    await loadKeys();
  };

  const origin =
    typeof window !== 'undefined' && window.location.origin
      ? window.location.origin
      : overview.config.factoryBaseUrl;

  const claudeHttpSnippet = `claude mcp add --transport http t3-factory ${origin}/mcp \\
  --header "Authorization: Bearer \${T3_FACTORY_TOKEN}"`;

  const stdioMcpJson = JSON.stringify(
    {
      mcpServers: {
        't3-factory': {
          command: 't3-factory',
          args: ['mcp'],
          env: {
            T3_FACTORY_URL: origin,
            T3_FACTORY_TOKEN: '<your-t3f-token>',
          },
        },
      },
    },
    null,
    2,
  );

  const cliSnippet = `export T3_FACTORY_URL="${origin}"
export T3_FACTORY_TOKEN="<your-t3f-token>"

# Check factory status
t3-factory status --json

# Dispatch a 3-stage Feature-to-PR pipeline in an isolated worktree
t3-factory dispatch --repo my-app --blueprint feature-to-pr --worktree main \\
  --prompt "Add CSV export for audit logs with unit tests"

# Schedule a daily 07:00 repo health sweep
t3-factory schedules create --title "Morning Health Sweep" --repo my-app \\
  --type cron --cron "0 7 * * 1-5" --blueprint nightly-repo-sweep \\
  --prompt "Run test suite and report any regressions"`;

  return (
    <div className="space-y-6">
      {/* T3 Code Connection */}
      <section className="surface rounded-lg p-5 space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <Server size={16} style={{ color: 'var(--accent)' }} />
              <h2 className="text-base font-semibold">Hosted T3 Code Connection</h2>
              <StatusPill status={overview.connection.mcpConnected ? 'connected' : overview.connection.cliAvailable ? 'queued' : 'disconnected'} compact />
            </div>
            <p className="mt-1 text-xs" style={{ color: 'var(--ink-secondary)' }}>
              Connect via T3 Code's official OAuth 2.1 Streamable HTTP MCP endpoint (<code className="font-mono-tabular">/mcp</code>). Works with localhost or remote servers over Tailscale or HTTPS.
            </p>
          </div>

          <div className="flex items-center gap-2">
            {overview.connection.mcpConnected ? (
              <button type="button" className="btn-danger" onClick={() => void handleDisconnectT3()}>
                <Unlink size={13} /> Disconnect OAuth
              </button>
            ) : (
              <button type="button" className="btn-primary" disabled={oauthBusy} onClick={() => void handleConnectT3()}>
                <Link2 size={13} /> {oauthBusy ? 'Redirecting to T3 Code...' : 'Connect T3 Code via OAuth 2.1'}
              </button>
            )}
          </div>
        </div>

        <div
          className="grid gap-3 rounded-md p-3.5 text-xs sm:grid-cols-3"
          style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
        >
          <div>
            <div style={{ color: 'var(--ink-muted)' }}>Transport Mode</div>
            <div className="mt-0.5 font-mono-tabular font-semibold">{overview.connection.mode}</div>
          </div>
          <div>
            <div style={{ color: 'var(--ink-muted)' }}>T3 MCP Tools Loaded</div>
            <div className="mt-0.5 font-mono-tabular font-semibold">
              {overview.connection.mcpConnected ? `${overview.connection.mcpToolCount} tools` : 'Not linked'}
            </div>
          </div>
          <div>
            <div style={{ color: 'var(--ink-muted)' }}>Local t3 CLI</div>
            <div className="mt-0.5 font-mono-tabular font-semibold">
              {overview.connection.cliAvailable ? `v${overview.connection.cliVersion || 'ready'}` : 'Not co-located'}
            </div>
          </div>
        </div>

        {oauthErr && (
          <div className="text-xs" style={{ color: 'var(--signal-err)' }}>
            {oauthErr}
          </div>
        )}

        <form onSubmit={handleSaveConfig} className="grid gap-3 pt-1 sm:grid-cols-[1fr_140px_auto_auto] sm:items-end">
          <div>
            <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
              T3 Code Server Origin
            </label>
            <input
              className="input-field w-full font-mono-tabular"
              value={t3Url}
              onChange={(e) => setT3Url(e.target.value)}
              placeholder="http://127.0.0.1:3773 or https://t3-host.your-tailnet.ts.net"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
              Max Workers
            </label>
            <input
              type="number"
              min={1}
              max={32}
              className="input-field w-full font-mono-tabular"
              value={maxConc}
              onChange={(e) => setMaxConc(e.target.value)}
            />
          </div>
          <label className="inline-flex items-center gap-2 pb-2 text-xs" style={{ color: 'var(--ink-secondary)' }}>
            <input
              type="checkbox"
              checked={serializeRepo}
              onChange={(e) => setSerializeRepo(e.target.checked)}
            />
            Lock root repo per job
          </label>
          <button type="submit" className="btn-secondary" disabled={savingCfg}>
            {savingCfg ? 'Saving...' : 'Save Settings'}
          </button>
        </form>
      </section>

      {/* External Agent Integration Snippets */}
      <section className="surface rounded-lg p-5 space-y-4">
        <h2 className="text-base font-semibold">Connect External Agents (MCP & CLI)</h2>

        <div className="grid gap-4 lg:grid-cols-2">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">Streamable HTTP MCP (Claude Code)</span>
              <button
                type="button"
                className="btn-secondary"
                onClick={() => copyText('claude', claudeHttpSnippet)}
              >
                {copiedId === 'claude' ? <Check size={12} /> : <Copy size={12} />} Copy
              </button>
            </div>
            <pre
              className="m-0 overflow-x-auto rounded-md p-3 font-mono-tabular text-[11.5px]"
              style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
            >
              {claudeHttpSnippet}
            </pre>
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">Stdio MCP Bridge (Codex / Cursor / Antigravity / OpenCode)</span>
              <button
                type="button"
                className="btn-secondary"
                onClick={() => copyText('stdio', stdioMcpJson)}
              >
                {copiedId === 'stdio' ? <Check size={12} /> : <Copy size={12} />} Copy
              </button>
            </div>
            <pre
              className="m-0 overflow-x-auto rounded-md p-3 font-mono-tabular text-[11.5px]"
              style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
            >
              {stdioMcpJson}
            </pre>
          </div>
        </div>

        <div className="space-y-1.5">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold">Remote CLI Usage (Agents, CI, Cron, Automation Bots)</span>
            <button type="button" className="btn-secondary" onClick={() => copyText('cli', cliSnippet)}>
              {copiedId === 'cli' ? <Check size={12} /> : <Copy size={12} />} Copy
            </button>
          </div>
          <pre
            className="m-0 overflow-x-auto rounded-md p-3 font-mono-tabular text-[11.5px]"
            style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
          >
            {cliSnippet}
          </pre>
        </div>
      </section>

      {/* Scoped API Keys */}
      <section className="surface rounded-lg p-5 space-y-4">
        <div className="flex items-center gap-2">
          <KeyRound size={16} style={{ color: 'var(--ink-secondary)' }} />
          <h2 className="text-base font-semibold">Factory Agent API Keys</h2>
        </div>

        <form onSubmit={handleCreateKey} className="flex flex-wrap items-center gap-2">
          <input
            className="input-field flex-1 min-w-[200px]"
            value={newKeyLabel}
            onChange={(e) => setNewKeyLabel(e.target.value)}
            placeholder="Key label (e.g. claude-laptop, github-actions, ops-bot)"
          />
          <select
            className="input-field"
            value={newKeyRole}
            onChange={(e) => setNewKeyRole(e.target.value as 'operator' | 'admin' | 'reader')}
          >
            <option value="operator">operator (dispatch + schedules)</option>
            <option value="reader">reader (read-only)</option>
            <option value="admin">admin (full access)</option>
          </select>
          <button type="submit" className="btn-primary">
            <Plus size={13} /> Issue Key
          </button>
        </form>

        {freshToken && (
          <div
            className="rounded-md p-3.5 text-xs space-y-1.5"
            style={{
              backgroundColor: 'var(--signal-ok-bg)',
              border: '1px solid color-mix(in oklch, var(--signal-ok) 35%, transparent)',
            }}
          >
            <div className="font-semibold" style={{ color: 'var(--signal-ok)' }}>
              New API key issued (copy now, stored only as a SHA-256 hash):
            </div>
            <div className="flex items-center gap-2 font-mono-tabular">
              <span className="break-all">{freshToken}</span>
              <button
                type="button"
                className="btn-secondary shrink-0"
                onClick={() => copyText('token', freshToken)}
              >
                {copiedId === 'token' ? <Check size={11} /> : <Copy size={11} />} Copy
              </button>
            </div>
          </div>
        )}

        <div className="divide-y rounded-md border" style={{ borderColor: 'var(--border-hairline)' }}>
          {keys.length === 0 ? (
            <div className="px-4 py-5 text-xs" style={{ color: 'var(--ink-muted)' }}>
              No API keys issued yet. Local loopback access works directly; issue keys before exposing over Tailscale or LAN.
            </div>
          ) : (
            keys.map((k) => (
              <div
                key={k.id}
                className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs"
                style={{ borderColor: 'var(--border-hairline)' }}
              >
                <div>
                  <span className="font-medium">{k.label}</span>{' '}
                  <span className="font-mono-tabular" style={{ color: 'var(--ink-muted)' }}>
                    {k.prefix}... · {k.role}
                  </span>
                </div>
                <div className="flex items-center gap-3">
                  <span className="font-mono-tabular" style={{ color: 'var(--ink-muted)' }}>
                    {k.revokedAt ? 'revoked' : k.lastUsedAt ? `used ${formatRelativeTime(k.lastUsedAt)}` : 'unused'}
                  </span>
                  {!k.revokedAt && (
                    <button type="button" className="btn-danger" onClick={() => void handleRevokeKey(k.id)}>
                      <Trash2 size={11} /> Revoke
                    </button>
                  )}
                </div>
              </div>
            ))
          )}
        </div>

        {/* Browser token setting for remote access */}
        <div className="pt-2 flex flex-wrap items-center gap-2 text-xs">
          <span style={{ color: 'var(--ink-secondary)' }}>Browser Bearer Token (when opening UI remotely):</span>
          <input
            type="password"
            className="input-field w-64 font-mono-tabular"
            value={browserToken}
            onChange={(e) => setBrowserToken(e.target.value)}
            placeholder="t3f_..."
          />
          <button
            type="button"
            className="btn-secondary"
            onClick={() => {
              setStoredToken(browserToken);
              onRefresh();
            }}
          >
            Apply Token
          </button>
        </div>
      </section>
    </div>
  );
};
