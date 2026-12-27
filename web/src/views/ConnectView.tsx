import React, { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  KeyRound,
  Link2,
  Plus,
  Server,
  Shield,
  Terminal,
  Trash2,
  Unlink,
  X,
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
  const [pollInterval, setPollInterval] = useState(String(overview.config.pollIntervalMs));
  const [serializeRepo, setSerializeRepo] = useState(overview.config.serializePerRepo);
  const [savingCfg, setSavingCfg] = useState(false);
  const [cfgError, setCfgError] = useState<string | null>(null);
  const [oauthBusy, setOauthBusy] = useState(false);
  const [oauthErr, setOauthErr] = useState<string | null>(null);

  const [keys, setKeys] = useState<FactoryApiKeySummary[]>([]);
  const [newKeyLabel, setNewKeyLabel] = useState('');
  const [newKeyRole, setNewKeyRole] = useState<'operator' | 'admin' | 'reader'>('operator');
  const [issuingKey, setIssuingKey] = useState(false);
  const [keyError, setKeyError] = useState<string | null>(null);
  const [freshToken, setFreshToken] = useState<string | null>(null);
  const [browserToken, setBrowserToken] = useState(getStoredToken());
  const [hasStoredToken, setHasStoredToken] = useState(Boolean(getStoredToken()));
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
    window.setTimeout(() => setCopiedId((prev) => (prev === id ? null : prev)), 2000);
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
    setOauthErr(null);
    try {
      await api.disconnectT3OAuth();
      onRefresh();
    } catch (err) {
      setOauthErr(err instanceof Error ? err.message : String(err));
    }
  };

  const handleSaveConfig = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingCfg(true);
    setCfgError(null);
    try {
      const parsedPoll = Number.parseInt(pollInterval, 10);
      await api.updateConfig({
        t3BaseUrl: t3Url.trim(),
        maxConcurrency: Number.parseInt(maxConc, 10) || 4,
        serializePerRepo: serializeRepo,
        ...(Number.isFinite(parsedPoll) && parsedPoll > 0 ? { pollIntervalMs: parsedPoll } : {}),
      });
      onRefresh();
    } catch (err) {
      setCfgError(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingCfg(false);
    }
  };

  const handleApplyBrowserToken = () => {
    setStoredToken(browserToken);
    setHasStoredToken(Boolean(browserToken.trim()));
    onRefresh();
    void loadKeys();
  };

  const handleClearBrowserToken = () => {
    setBrowserToken('');
    setStoredToken('');
    setHasStoredToken(false);
    onRefresh();
    void loadKeys();
  };

  const handleCreateKey = async (e: React.FormEvent) => {
    e.preventDefault();
    setIssuingKey(true);
    setKeyError(null);
    try {
      const res = await api.createKey(newKeyLabel.trim() || 'External Agent', newKeyRole);
      setFreshToken(res.plaintextToken);
      setNewKeyLabel('');
      await loadKeys();
    } catch (err) {
      setKeyError(err instanceof Error ? err.message : String(err));
    } finally {
      setIssuingKey(false);
    }
  };

  const handleRevokeKey = async (id: string) => {
    await api.revokeKey(id);
    await loadKeys();
  };

  const origin =
    typeof window !== 'undefined' && window.location.origin
      ? window.location.origin
      : overview.config.factoryBaseUrl;

  const callbackUri = `${origin.replace(/\/$/, '')}/api/t3/oauth/callback`;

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

  const roleBadgeStyle = (role: FactoryApiKeySummary['role']): React.CSSProperties | undefined => {
    if (role === 'admin') {
      return {
        backgroundColor: 'var(--signal-warn-bg)',
        borderColor: 'var(--signal-warn-border)',
        color: 'var(--signal-warn)',
      };
    }
    return undefined;
  };

  const connectionPillStatus = overview.connection.mcpConnected
    ? 'connected'
    : overview.connection.cliAvailable
      ? 'queued'
      : 'disconnected';

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      {/* Page Header */}
      <div className="section-header">
        <div className="min-w-0">
          <h2 className="section-header__title">Connect &amp; Security Configuration</h2>
          <p className="section-header__desc">
            Manage the T3 Code OAuth 2.1 bridge, control-plane runtime settings, scoped agent keys, and MCP integrations.
          </p>
        </div>
      </div>

      {/* 1. T3 Code OAuth 2.1 Bridge Card */}
      <section className="surface-elevated space-y-4 p-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <Server size={16} className="shrink-0" style={{ color: 'var(--accent)' }} />
              <h3 className="font-display m-0 text-base font-semibold">
                T3 Code OAuth 2.1 Bridge
              </h3>
              <StatusPill status={connectionPillStatus} compact />
            </div>
            <p className="mt-1 text-xs leading-relaxed" style={{ color: 'var(--ink-secondary)' }}>
              Connect via T3 Code&apos;s official OAuth 2.1 Streamable HTTP MCP endpoint (
              <code className="badge-mono">/mcp</code>). Works with localhost or remote servers over Tailscale or HTTPS.
            </p>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            {overview.connection.mcpConnected ? (
              <button
                type="button"
                className="btn-danger"
                onClick={() => void handleDisconnectT3()}
              >
                <Unlink size={13} /> Disconnect OAuth
              </button>
            ) : (
              <button
                type="button"
                className="btn-primary"
                disabled={oauthBusy}
                data-loading={oauthBusy ? 'true' : undefined}
                onClick={() => void handleConnectT3()}
              >
                <Link2 size={13} />
                {oauthBusy ? 'Redirecting to T3 Code…' : 'Connect T3 Code via OAuth 2.1'}
              </button>
            )}
          </div>
        </div>

        {/* Live Mode / Tools / CLI / Callback Metadata Strip */}
        <div className="surface-subtle grid gap-3 p-3.5 text-xs sm:grid-cols-2 lg:grid-cols-4">
          <div className="min-w-0">
            <div
              className="text-[10.5px] font-semibold uppercase tracking-wider"
              style={{ color: 'var(--ink-muted)' }}
            >
              Transport Mode
            </div>
            <div className="mt-1 font-mono-tabular font-semibold" style={{ color: 'var(--ink-primary)' }}>
              {overview.connection.mode}
            </div>
          </div>

          <div className="min-w-0">
            <div
              className="text-[10.5px] font-semibold uppercase tracking-wider"
              style={{ color: 'var(--ink-muted)' }}
            >
              T3 MCP Tools
            </div>
            <div className="mt-1 font-mono-tabular font-semibold" style={{ color: 'var(--ink-primary)' }}>
              {overview.connection.mcpConnected
                ? `${overview.connection.mcpToolCount} tools`
                : 'Not linked'}
            </div>
          </div>

          <div className="min-w-0">
            <div
              className="text-[10.5px] font-semibold uppercase tracking-wider"
              style={{ color: 'var(--ink-muted)' }}
            >
              Local t3 CLI
            </div>
            <div className="mt-1 font-mono-tabular font-semibold" style={{ color: 'var(--ink-primary)' }}>
              {overview.connection.cliAvailable
                ? `v${overview.connection.cliVersion || 'ready'}`
                : 'Not co-located'}
            </div>
          </div>

          <div className="min-w-0">
            <div
              className="text-[10.5px] font-semibold uppercase tracking-wider"
              style={{ color: 'var(--ink-muted)' }}
            >
              OAuth Callback Status
            </div>
            <div
              className="mt-1 truncate font-mono-tabular font-semibold"
              style={{
                color: overview.connection.mcpConnected
                  ? 'var(--signal-ok)'
                  : 'var(--ink-secondary)',
              }}
              title={
                overview.connection.mcpConnected
                  ? overview.connection.mcpUrl
                  : callbackUri
              }
            >
              {overview.connection.mcpConnected
                ? overview.connection.mcpExpiresAt
                  ? `Linked · exp ${formatRelativeTime(overview.connection.mcpExpiresAt)}`
                  : 'Authorized'
                : 'Awaiting authorization'}
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex max-w-full min-w-0 flex-wrap items-center gap-1.5">
            <span style={{ color: 'var(--ink-muted)' }}>Callback URI:</span>
            <code
              className="badge-mono max-w-full break-all"
              style={{ whiteSpace: 'normal' }}
            >
              {callbackUri}
            </code>
          </div>
          {overview.connection.lastCheckedAt && (
            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
              Checked {formatRelativeTime(overview.connection.lastCheckedAt)}
            </span>
          )}
        </div>

        {overview.connection.lastError && (
          <div className="alert-banner alert-banner--warn text-xs" role="status">
            <span>Last bridge check: {overview.connection.lastError}</span>
          </div>
        )}

        {oauthErr && (
          <div className="alert-banner alert-banner--error text-xs" role="alert">
            <span>{oauthErr}</span>
          </div>
        )}
      </section>

      {/* 2. Factory Access Token & Runtime Config Card */}
      <section className="surface-elevated space-y-5 p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Shield size={16} className="shrink-0" style={{ color: 'var(--ink-secondary)' }} />
            <h3 className="font-display m-0 text-base font-semibold">
              Factory Access Token &amp; Runtime Config
            </h3>
          </div>
          <span className={hasStoredToken ? 'badge-mono badge-mono--accent' : 'badge-mono'}>
            {hasStoredToken ? 'Session token active' : 'No browser token'}
          </span>
        </div>

        {/* Browser Session Bearer Token */}
        <div className="surface-subtle space-y-2.5 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label
              htmlFor="browser-bearer-token"
              className="text-xs font-semibold"
              style={{ color: 'var(--ink-primary)' }}
            >
              Browser Session Bearer Token
            </label>
            <span className="text-[11.5px]" style={{ color: 'var(--ink-muted)' }}>
              Required when accessing the Factory UI remotely over Tailscale or LAN
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <input
              id="browser-bearer-token"
              type="password"
              autoComplete="off"
              className="input-field font-mono-tabular w-full min-w-0 sm:w-auto sm:min-w-[220px] sm:flex-1"
              value={browserToken}
              onChange={(e) => setBrowserToken(e.target.value)}
              placeholder="t3f_..."
            />
            <button
              type="button"
              className="btn-secondary"
              onClick={handleApplyBrowserToken}
            >
              Apply Token
            </button>
            <button
              type="button"
              className="btn-ghost"
              disabled={!browserToken && !hasStoredToken}
              onClick={handleClearBrowserToken}
            >
              Clear
            </button>
          </div>
        </div>

        {/* Runtime Config Form */}
        <form
          onSubmit={handleSaveConfig}
          className="space-y-4 pt-1"
          style={{ borderTop: '1px solid var(--border-hairline)' }}
        >
          <div className="grid gap-3 pt-3 sm:grid-cols-2 lg:grid-cols-[minmax(0,1fr)_130px_150px]">
            <div className="min-w-0 sm:col-span-2 lg:col-span-1">
              <label
                htmlFor="cfg-t3-url"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                T3 Code Server Origin
              </label>
              <input
                id="cfg-t3-url"
                className="input-field font-mono-tabular w-full"
                value={t3Url}
                onChange={(e) => setT3Url(e.target.value)}
                placeholder="http://127.0.0.1:3773 or https://t3-host.your-tailnet.ts.net"
              />
            </div>

            <div className="min-w-0">
              <label
                htmlFor="cfg-max-conc"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Max Workers
              </label>
              <input
                id="cfg-max-conc"
                type="number"
                min={1}
                max={32}
                className="input-field font-mono-tabular w-full"
                value={maxConc}
                onChange={(e) => setMaxConc(e.target.value)}
              />
            </div>

            <div className="min-w-0">
              <label
                htmlFor="cfg-poll-ms"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Poll Interval (ms)
              </label>
              <input
                id="cfg-poll-ms"
                type="number"
                min={1000}
                step={500}
                className="input-field font-mono-tabular w-full"
                value={pollInterval}
                onChange={(e) => setPollInterval(e.target.value)}
              />
            </div>
          </div>

          {cfgError && (
            <div className="alert-banner alert-banner--error text-xs" role="alert">
              <span>{cfgError}</span>
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-3">
            <label
              className="inline-flex cursor-pointer items-center gap-2 text-xs"
              style={{ color: 'var(--ink-secondary)' }}
            >
              <input
                type="checkbox"
                checked={serializeRepo}
                onChange={(e) => setSerializeRepo(e.target.checked)}
              />
              Lock root repo per job (<code className="badge-mono">serializePerRepo</code>)
            </label>

            <button
              type="submit"
              className="btn-primary"
              disabled={savingCfg}
              data-loading={savingCfg ? 'true' : undefined}
            >
              {savingCfg ? 'Saving…' : 'Save Settings'}
            </button>
          </div>
        </form>
      </section>

      {/* 3. Scoped API Keys Card */}
      <section className="surface-elevated space-y-4 p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <KeyRound size={16} className="shrink-0" style={{ color: 'var(--ink-secondary)' }} />
            <h3 className="font-display m-0 text-base font-semibold">Scoped API Keys</h3>
            <span className="badge-mono">{keys.length}</span>
          </div>
          <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
            SHA-256 hashed at rest
          </span>
        </div>

        <form onSubmit={handleCreateKey} className="grid gap-2.5 sm:grid-cols-[minmax(0,1fr)_minmax(0,230px)_auto]">
          <input
            aria-label="API key label"
            className="input-field w-full min-w-0"
            value={newKeyLabel}
            onChange={(e) => setNewKeyLabel(e.target.value)}
            placeholder="Key label (e.g. claude-laptop, github-actions, ops-bot)"
          />
          <select
            aria-label="API key role"
            className="select-field w-full min-w-0"
            value={newKeyRole}
            onChange={(e) => setNewKeyRole(e.target.value as 'operator' | 'admin' | 'reader')}
          >
            <option value="operator">operator (dispatch + schedules)</option>
            <option value="reader">reader (read-only)</option>
            <option value="admin">admin (full access)</option>
          </select>
          <button
            type="submit"
            className="btn-primary"
            disabled={issuingKey}
            data-loading={issuingKey ? 'true' : undefined}
          >
            <Plus size={13} /> {issuingKey ? 'Issuing…' : 'Issue Key'}
          </button>
        </form>

        {keyError && (
          <div className="alert-banner alert-banner--error text-xs" role="alert">
            <span>{keyError}</span>
          </div>
        )}

        {freshToken && (
          <div className="alert-banner alert-banner--ok flex-col items-stretch gap-2.5" role="status">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold" style={{ color: 'var(--signal-ok)' }}>
                New API key issued — copy it now. It is stored only as a SHA-256 hash and cannot be shown again.
              </span>
              <button
                type="button"
                className="btn-ghost btn-icon"
                onClick={() => setFreshToken(null)}
                aria-label="Dismiss token banner"
              >
                <X size={13} />
              </button>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <code
                className="code-block min-w-0 flex-1 break-all py-2"
                style={{ backgroundColor: 'var(--bg-surface)' }}
              >
                {freshToken}
              </code>
              <button
                type="button"
                className="btn-secondary shrink-0"
                onClick={() => copyText('token', freshToken)}
              >
                {copiedId === 'token' ? <Check size={12} /> : <Copy size={12} />}
                {copiedId === 'token' ? 'Copied' : 'Copy'}
              </button>
            </div>
          </div>
        )}

        <div className="data-table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>Label</th>
                <th>Role</th>
                <th>Key Prefix</th>
                <th>Created</th>
                <th>Last Used</th>
                <th className="text-right">Action</th>
              </tr>
            </thead>
            <tbody>
              {keys.length === 0 ? (
                <tr>
                  <td colSpan={6} style={{ padding: 0 }}>
                    <div className="empty-state">
                      <KeyRound size={18} style={{ color: 'var(--ink-muted)' }} />
                      <span>
                        No API keys issued yet. Local loopback access works directly; issue scoped keys before exposing over Tailscale or LAN.
                      </span>
                    </div>
                  </td>
                </tr>
              ) : (
                keys.map((k) => (
                  <tr key={k.id}>
                    <td>
                      <span
                        className="font-medium"
                        style={{
                          color: k.revokedAt ? 'var(--ink-muted)' : 'var(--ink-primary)',
                        }}
                      >
                        {k.label}
                      </span>
                    </td>
                    <td>
                      <span
                        className={
                          k.role === 'operator' ? 'badge-mono badge-mono--accent' : 'badge-mono'
                        }
                        style={roleBadgeStyle(k.role)}
                      >
                        {k.role}
                      </span>
                    </td>
                    <td>
                      <span className="badge-mono">{k.prefix}…</span>
                    </td>
                    <td>
                      <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                        {formatRelativeTime(k.createdAt)}
                      </span>
                    </td>
                    <td>
                      {k.revokedAt ? (
                        <StatusPill status="cancelled" compact />
                      ) : (
                        <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                          {k.lastUsedAt ? formatRelativeTime(k.lastUsedAt) : 'unused'}
                        </span>
                      )}
                    </td>
                    <td className="text-right">
                      {k.revokedAt ? (
                        <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                          revoked
                        </span>
                      ) : (
                        <button
                          type="button"
                          className="btn-danger"
                          onClick={() => void handleRevokeKey(k.id)}
                        >
                          <Trash2 size={12} /> Revoke
                        </button>
                      )}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* 4. CLI & External Agent MCP Setup Card */}
      <section className="surface-elevated space-y-5 p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Terminal size={16} className="shrink-0" style={{ color: 'var(--ink-secondary)' }} />
            <h3 className="font-display m-0 text-base font-semibold">
              CLI &amp; External Agent MCP Setup
            </h3>
          </div>
          <span
            className="badge-mono max-w-full break-all"
            style={{ whiteSpace: 'normal' }}
          >
            {origin}
          </span>
        </div>

        <div className="grid gap-4 lg:grid-cols-2">
          <div className="min-w-0 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold" style={{ color: 'var(--ink-primary)' }}>
                Streamable HTTP MCP (Claude Code)
              </span>
              <button
                type="button"
                className="btn-secondary"
                onClick={() => copyText('claude', claudeHttpSnippet)}
              >
                {copiedId === 'claude' ? <Check size={12} /> : <Copy size={12} />}
                {copiedId === 'claude' ? 'Copied' : 'Copy'}
              </button>
            </div>
            <pre className="code-block">{claudeHttpSnippet}</pre>
          </div>

          <div className="min-w-0 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold" style={{ color: 'var(--ink-primary)' }}>
                Stdio MCP Bridge (Codex / Cursor / Antigravity / OpenCode)
              </span>
              <button
                type="button"
                className="btn-secondary"
                onClick={() => copyText('stdio', stdioMcpJson)}
              >
                {copiedId === 'stdio' ? <Check size={12} /> : <Copy size={12} />}
                {copiedId === 'stdio' ? 'Copied' : 'Copy'}
              </button>
            </div>
            <pre className="code-block">{stdioMcpJson}</pre>
          </div>
        </div>

        <div className="min-w-0 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold" style={{ color: 'var(--ink-primary)' }}>
              Remote CLI Usage (Agents, CI, Cron, Automation Bots)
            </span>
            <button
              type="button"
              className="btn-secondary"
              onClick={() => copyText('cli', cliSnippet)}
            >
              {copiedId === 'cli' ? <Check size={12} /> : <Copy size={12} />}
              {copiedId === 'cli' ? 'Copied' : 'Copy'}
            </button>
          </div>
          <pre className="code-block">{cliSnippet}</pre>
        </div>
      </section>
    </div>
  );
};
