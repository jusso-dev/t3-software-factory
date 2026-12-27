import React, { useEffect, useState } from 'react';
import {
  Cpu,
  FolderGit2,
  GitBranch,
  Globe,
  Play,
  Plus,
  RefreshCw,
  Send,
  Workflow,
  X,
} from 'lucide-react';
import type {
  FactoryOverview,
  LinkedEnvironmentSummary,
  ProviderCapabilitySummary,
  WorkflowRunSummary,
} from '@shared/types';
import { StatusPill } from '../components/StatusPill';
import { api, formatRelativeTime } from '../lib/api';

interface ReposFleetViewProps {
  overview: FactoryOverview;
  providers: ProviderCapabilitySummary[];
  environments: LinkedEnvironmentSummary[];
  onRefresh: () => void;
  onRefreshCapabilities: () => void;
  loadingCaps: boolean;
}

export const ReposFleetView: React.FC<ReposFleetViewProps> = ({
  overview,
  providers,
  environments,
  onRefresh,
  onRefreshCapabilities,
  loadingCaps,
}) => {
  const [showAddRepo, setShowAddRepo] = useState(false);
  const [addMode, setAddMode] = useState<'local' | 'clone'>('local');
  const [title, setTitle] = useState('');
  const [workspaceRoot, setWorkspaceRoot] = useState('');
  const [remoteUrl, setRemoteUrl] = useState('');
  const [createIfMissing, setCreateIfMissing] = useState(false);
  const [repoBusy, setRepoBusy] = useState(false);
  const [repoError, setRepoError] = useState<string | null>(null);

  const [workflows, setWorkflows] = useState<{
    enabled: boolean;
    runs: WorkflowRunSummary[];
    questions: Array<Record<string, unknown>>;
    message?: string;
  } | null>(null);
  const [loadingWorkflows, setLoadingWorkflows] = useState(false);
  const [showStartWorkflow, setShowStartWorkflow] = useState(false);
  const [wfName, setWfName] = useState('');
  const [wfKey, setWfKey] = useState('');
  const [wfInput, setWfInput] = useState('');
  const [wfBusy, setWfBusy] = useState(false);
  const [wfError, setWfError] = useState<string | null>(null);

  const [signalRunId, setSignalRunId] = useState<string | null>(null);
  const [signalWait, setSignalWait] = useState('');
  const [signalValue, setSignalValue] = useState('');
  const [signalBusy, setSignalBusy] = useState(false);

  const [expandedProviders, setExpandedProviders] = useState<Record<string, boolean>>({});

  const loadWorkflows = async () => {
    setLoadingWorkflows(true);
    try {
      const res = await api.listWorkflows();
      setWorkflows(res);
    } catch {
      setWorkflows(null);
    } finally {
      setLoadingWorkflows(false);
    }
  };

  useEffect(() => {
    void loadWorkflows();
  }, []);

  const handleAddRepo = async (e: React.FormEvent) => {
    e.preventDefault();
    setRepoBusy(true);
    setRepoError(null);
    try {
      if (addMode === 'local') {
        await api.registerRepo({
          title: title.trim() || workspaceRoot.split('/').filter(Boolean).pop() || 'Repo',
          workspaceRoot: workspaceRoot.trim(),
          createIfMissing,
        });
      } else {
        await api.cloneRepo({
          remoteUrl: remoteUrl.trim(),
          destinationPath: workspaceRoot.trim(),
          title: title.trim() || undefined,
        });
      }
      setTitle('');
      setWorkspaceRoot('');
      setRemoteUrl('');
      setShowAddRepo(false);
      onRefresh();
    } catch (err) {
      setRepoError(err instanceof Error ? err.message : String(err));
    } finally {
      setRepoBusy(false);
    }
  };

  const handleStartWorkflow = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!wfName.trim() || !wfKey.trim()) return;
    setWfBusy(true);
    setWfError(null);
    try {
      let parsedInput: Record<string, unknown> | undefined;
      if (wfInput.trim()) {
        const raw = JSON.parse(wfInput.trim()) as unknown;
        if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
          parsedInput = raw as Record<string, unknown>;
        } else {
          throw new Error('Workflow input must be a JSON object.');
        }
      }
      await api.startWorkflow({
        workflow: wfName.trim(),
        key: wfKey.trim(),
        ...(parsedInput ? { input: parsedInput } : {}),
      });
      setWfName('');
      setWfKey('');
      setWfInput('');
      setShowStartWorkflow(false);
      await loadWorkflows();
    } catch (err) {
      setWfError(err instanceof Error ? err.message : String(err));
    } finally {
      setWfBusy(false);
    }
  };

  const handleSignalWorkflow = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!signalRunId || !signalWait.trim()) return;
    setSignalBusy(true);
    setWfError(null);
    try {
      let parsedVal: unknown = signalValue;
      const trimmed = signalValue.trim();
      if (trimmed) {
        try {
          parsedVal = JSON.parse(trimmed);
        } catch {
          parsedVal = trimmed;
        }
      }
      await api.signalWorkflow({
        runId: signalRunId,
        wait: signalWait.trim(),
        value: parsedVal,
      });
      setSignalRunId(null);
      setSignalWait('');
      setSignalValue('');
      await loadWorkflows();
    } catch (err) {
      setWfError(err instanceof Error ? err.message : String(err));
    } finally {
      setSignalBusy(false);
    }
  };

  return (
    <div className="space-y-6">
      {/* Repositories Section */}
      <section className="space-y-4">
        <div className="section-header">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h2 className="section-header__title">Repositories</h2>
              <span className="badge-mono">{overview.repos.length}</span>
            </div>
            <p className="section-header__desc">
              Registered local workspaces and T3 Code projects available for job dispatch and schedules.
            </p>
          </div>
          <div className="section-header__actions">
            <button
              type="button"
              className={showAddRepo ? 'btn-secondary' : 'btn-primary'}
              onClick={() => {
                setRepoError(null);
                setShowAddRepo((v) => !v);
              }}
            >
              {showAddRepo ? <X size={14} /> : <Plus size={14} />}
              {showAddRepo ? 'Close' : 'Register / Clone Repo'}
            </button>
          </div>
        </div>

        {/* Register / Clone Panel */}
        {showAddRepo && (
          <form onSubmit={handleAddRepo} className="surface-elevated space-y-4 p-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="segmented-control" role="tablist" aria-label="Repository registration mode">
                <button
                  type="button"
                  role="tab"
                  aria-selected={addMode === 'local'}
                  className="segmented-control__item"
                  onClick={() => {
                    setAddMode('local');
                    setRepoError(null);
                  }}
                >
                  Register Local
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={addMode === 'clone'}
                  className="segmented-control__item"
                  onClick={() => {
                    setAddMode('clone');
                    setRepoError(null);
                  }}
                >
                  Clone Remote
                </button>
              </div>
              <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                {addMode === 'local' ? 'Existing workspace directory' : 'Git clone onto T3 host'}
              </span>
            </div>

            <div className="grid gap-3 md:grid-cols-3">
              <div className="min-w-0">
                <label
                  htmlFor="repo-title"
                  className="mb-1 block text-xs font-medium"
                  style={{ color: 'var(--ink-secondary)' }}
                >
                  Display Title
                </label>
                <input
                  id="repo-title"
                  className="input-field w-full"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g. my-app"
                />
              </div>

              <div className="min-w-0">
                <label
                  htmlFor="repo-root"
                  className="mb-1 block text-xs font-medium"
                  style={{ color: 'var(--ink-secondary)' }}
                >
                  {addMode === 'clone' ? 'Destination Path' : 'Workspace Root'}
                </label>
                <input
                  id="repo-root"
                  className="input-field font-mono-tabular w-full"
                  value={workspaceRoot}
                  onChange={(e) => setWorkspaceRoot(e.target.value)}
                  placeholder="/path/on/t3-host/repo"
                  required
                />
              </div>

              {addMode === 'clone' ? (
                <div className="min-w-0">
                  <label
                    htmlFor="repo-remote"
                    className="mb-1 block text-xs font-medium"
                    style={{ color: 'var(--ink-secondary)' }}
                  >
                    Remote Git URL
                  </label>
                  <input
                    id="repo-remote"
                    className="input-field font-mono-tabular w-full"
                    value={remoteUrl}
                    onChange={(e) => setRemoteUrl(e.target.value)}
                    placeholder="https://github.com/org/repo.git"
                    required
                  />
                </div>
              ) : (
                <div className="flex items-end pb-2">
                  <label
                    className="inline-flex cursor-pointer items-center gap-2 text-xs"
                    style={{ color: 'var(--ink-secondary)' }}
                  >
                    <input
                      type="checkbox"
                      checked={createIfMissing}
                      onChange={(e) => setCreateIfMissing(e.target.checked)}
                    />
                    Create directory if missing
                  </label>
                </div>
              )}
            </div>

            {repoError && (
              <div className="alert-banner alert-banner--error text-xs" role="alert">
                <span>{repoError}</span>
              </div>
            )}

            <div className="flex items-center justify-end gap-2">
              <button
                type="button"
                className="btn-ghost"
                onClick={() => setShowAddRepo(false)}
              >
                Cancel
              </button>
              <button
                type="submit"
                className="btn-primary"
                disabled={repoBusy}
                data-loading={repoBusy ? 'true' : undefined}
              >
                {repoBusy ? 'Saving…' : addMode === 'clone' ? 'Clone & Register' : 'Register Repo'}
              </button>
            </div>
          </form>
        )}

        {/* Repositories Enterprise Data Table */}
        <div className="data-table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>Repository</th>
                <th>Workspace Root</th>
                <th>Active</th>
                <th>Schedules</th>
                <th className="text-right">Source</th>
              </tr>
            </thead>
            <tbody>
              {overview.repos.length === 0 ? (
                <tr>
                  <td colSpan={5} style={{ padding: 0 }}>
                    <div className="empty-state">
                      <FolderGit2 size={18} style={{ color: 'var(--ink-muted)' }} />
                      <span>
                        No repositories visible yet. Register a local repo path or connect T3 Code MCP OAuth to load all T3 projects automatically.
                      </span>
                    </div>
                  </td>
                </tr>
              ) : (
                overview.repos.map((r) => (
                  <tr key={r.id}>
                    <td>
                      <div className="font-medium" style={{ color: 'var(--ink-primary)' }}>
                        {r.title}
                      </div>
                      {r.repositoryDisplayName && (
                        <div
                          className="mt-0.5 inline-flex items-center gap-1 font-mono-tabular text-[11px]"
                          style={{ color: 'var(--ink-muted)' }}
                        >
                          <GitBranch size={11} /> {r.repositoryDisplayName}
                        </div>
                      )}
                    </td>
                    <td>
                      <span
                        className="font-mono-tabular break-all text-xs"
                        style={{ color: 'var(--ink-secondary)' }}
                      >
                        {r.workspaceRoot}
                      </span>
                    </td>
                    <td>
                      <span
                        className={
                          r.activeThreadCount > 0 ? 'badge-mono badge-mono--accent' : 'badge-mono'
                        }
                      >
                        {r.activeThreadCount}
                      </span>
                    </td>
                    <td>
                      <span className="badge-mono">{r.scheduleCount}</span>
                    </td>
                    <td className="text-right">
                      <span
                        className={r.source === 'mcp' ? 'badge-mono badge-mono--accent' : 'badge-mono'}
                      >
                        {r.source}
                      </span>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* Fleet: Linked T3 Environments & Durable Workflows */}
      <div className="grid gap-5 lg:grid-cols-2">
        {/* Linked T3 Environments */}
        <section className="surface-elevated flex min-w-0 flex-col overflow-hidden">
          <div
            className="flex flex-wrap items-center justify-between gap-2 px-4 py-3"
            style={{ borderBottom: '1px solid var(--border-hairline)' }}
          >
            <div className="flex min-w-0 items-center gap-2">
              <Globe size={15} className="shrink-0" style={{ color: 'var(--ink-secondary)' }} />
              <h3 className="font-display m-0 truncate text-sm font-semibold">
                Linked T3 Environments
              </h3>
              <span className="badge-mono">{environments.length}</span>
            </div>
            <span className="badge-mono">t3 environment link</span>
          </div>

          {environments.length === 0 ? (
            <div className="empty-state flex-1">
              <Globe size={18} style={{ color: 'var(--ink-muted)' }} />
              <span>
                No linked remote T3 environments discovered. Link additional hosts with{' '}
                <code className="badge-mono">t3 environment link &lt;url&gt;</code>.
              </span>
            </div>
          ) : (
            <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {environments.map((env) => (
                <div
                  key={env.environmentId}
                  className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
                  style={{ borderColor: 'var(--border-hairline)' }}
                >
                  <div className="min-w-0 flex-1">
                    <div
                      className="truncate text-sm font-medium"
                      style={{ color: 'var(--ink-primary)' }}
                    >
                      {env.label}
                    </div>
                    <div
                      className="mt-0.5 truncate font-mono-tabular text-[11.5px]"
                      style={{ color: 'var(--ink-muted)' }}
                      title={env.url || env.environmentId}
                    >
                      {env.url || env.environmentId}
                    </div>
                    {env.lastError && (
                      <div className="mt-1 text-xs" style={{ color: 'var(--signal-err)' }}>
                        {env.lastError}
                      </div>
                    )}
                  </div>
                  <div className="flex shrink-0 flex-col items-end gap-1">
                    <StatusPill status={env.status} compact />
                    {env.access && <span className="badge-mono">{env.access}</span>}
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* T3 Durable Workflows */}
        <section className="surface-elevated flex min-w-0 flex-col overflow-hidden">
          <div
            className="flex flex-wrap items-center justify-between gap-2 px-4 py-3"
            style={{ borderBottom: '1px solid var(--border-hairline)' }}
          >
            <div className="flex min-w-0 items-center gap-2">
              <Workflow size={15} className="shrink-0" style={{ color: 'var(--ink-secondary)' }} />
              <h3 className="font-display m-0 truncate text-sm font-semibold">
                T3 Durable Workflows
              </h3>
              {workflows && (
                <span
                  className={workflows.enabled ? 'badge-mono badge-mono--accent' : 'badge-mono'}
                >
                  {workflows.enabled ? `${workflows.runs.length} runs` : 'disabled'}
                </span>
              )}
            </div>
            <div className="flex items-center gap-1.5">
              {workflows?.enabled && (
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => {
                    setWfError(null);
                    setShowStartWorkflow((v) => !v);
                  }}
                >
                  {showStartWorkflow ? <X size={12} /> : <Play size={12} />}
                  {showStartWorkflow ? 'Close' : 'Start Run'}
                </button>
              )}
              <button
                type="button"
                className="btn-secondary btn-icon"
                onClick={() => void loadWorkflows()}
                aria-label="Refresh durable workflows"
                title="Refresh workflows"
              >
                <RefreshCw size={13} className={loadingWorkflows ? 'animate-spin' : ''} />
              </button>
            </div>
          </div>

          {wfError && (
            <div className="px-4 pt-3">
              <div className="alert-banner alert-banner--error text-xs" role="alert">
                <span>{wfError}</span>
              </div>
            </div>
          )}

          {workflows?.enabled && showStartWorkflow && (
            <form
              onSubmit={handleStartWorkflow}
              className="space-y-2.5 px-4 py-3.5"
              style={{
                backgroundColor: 'var(--bg-subtle)',
                borderBottom: '1px solid var(--border-hairline)',
              }}
            >
              <div className="grid gap-2 sm:grid-cols-2">
                <input
                  className="input-field w-full min-w-0 font-mono-tabular"
                  value={wfName}
                  onChange={(e) => setWfName(e.target.value)}
                  placeholder="Workflow name"
                  required
                />
                <input
                  className="input-field w-full min-w-0 font-mono-tabular"
                  value={wfKey}
                  onChange={(e) => setWfKey(e.target.value)}
                  placeholder="Idempotency key"
                  required
                />
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <input
                  className="input-field min-w-0 flex-1 font-mono-tabular"
                  value={wfInput}
                  onChange={(e) => setWfInput(e.target.value)}
                  placeholder='Optional JSON input, e.g. {"branch":"main"}'
                />
                <button
                  type="submit"
                  className="btn-primary"
                  disabled={wfBusy || !wfName.trim() || !wfKey.trim()}
                >
                  <Play size={12} /> {wfBusy ? 'Starting…' : 'Start'}
                </button>
              </div>
            </form>
          )}

          {workflows?.enabled && signalRunId && (
            <form
              onSubmit={handleSignalWorkflow}
              className="space-y-2.5 px-4 py-3.5"
              style={{
                backgroundColor: 'var(--bg-subtle)',
                borderBottom: '1px solid var(--border-hairline)',
              }}
            >
              <div className="flex items-center justify-between gap-2 text-xs">
                <span className="font-medium" style={{ color: 'var(--ink-primary)' }}>
                  Signal run <code className="badge-mono">{signalRunId}</code>
                </span>
                <button
                  type="button"
                  className="btn-ghost"
                  onClick={() => setSignalRunId(null)}
                >
                  <X size={12} /> Cancel
                </button>
              </div>
              <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
                <input
                  className="input-field w-full min-w-0 font-mono-tabular"
                  value={signalWait}
                  onChange={(e) => setSignalWait(e.target.value)}
                  placeholder="Wait handle name"
                  required
                />
                <input
                  className="input-field w-full min-w-0 font-mono-tabular"
                  value={signalValue}
                  onChange={(e) => setSignalValue(e.target.value)}
                  placeholder="Value (text or JSON)"
                />
                <button
                  type="submit"
                  className="btn-primary"
                  disabled={signalBusy || !signalWait.trim()}
                >
                  <Send size={12} /> {signalBusy ? 'Sending…' : 'Signal'}
                </button>
              </div>
            </form>
          )}

          {!workflows ? (
            <div className="empty-state flex-1">
              <Workflow size={18} style={{ color: 'var(--ink-muted)' }} />
              <span>
                Local <code className="badge-mono">t3</code> CLI unavailable on this host.
              </span>
            </div>
          ) : !workflows.enabled ? (
            <div className="empty-state flex-1">
              <Workflow size={18} style={{ color: 'var(--ink-muted)' }} />
              <div className="max-w-md space-y-1.5">
                <p className="m-0 font-medium" style={{ color: 'var(--ink-secondary)' }}>
                  Durable Workflows are turned off on this T3 Code host.
                </p>
                <p className="m-0 text-xs" style={{ color: 'var(--ink-muted)' }}>
                  Enable in T3 Code Settings → Labs → Workflows, or set{' '}
                  <code className="badge-mono">"workflowsEnabled": true</code> in{' '}
                  <code className="badge-mono">~/.t3/userdata/settings.json</code>.
                </p>
              </div>
            </div>
          ) : workflows.runs.length === 0 ? (
            <div className="empty-state flex-1">
              <Workflow size={18} style={{ color: 'var(--ink-muted)' }} />
              <span>Workflows enabled. No durable workflow runs recorded yet.</span>
            </div>
          ) : (
            <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {workflows.runs.slice(0, 8).map((r) => (
                <div
                  key={r.id}
                  className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-xs"
                  style={{ borderColor: 'var(--border-hairline)' }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium" style={{ color: 'var(--ink-primary)' }}>
                      {r.workflow}
                    </div>
                    <div
                      className="mt-0.5 truncate font-mono-tabular text-[11px]"
                      style={{ color: 'var(--ink-muted)' }}
                    >
                      {r.key || r.id}
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <div className="text-right">
                      <StatusPill status={r.status} compact />
                      {r.updatedAt && (
                        <div
                          className="mt-0.5 font-mono-tabular text-[10.5px]"
                          style={{ color: 'var(--ink-muted)' }}
                        >
                          {formatRelativeTime(r.updatedAt)}
                        </div>
                      )}
                    </div>
                    <button
                      type="button"
                      className="btn-ghost"
                      onClick={() => {
                        setSignalRunId(r.id);
                        setSignalWait('');
                        setSignalValue('');
                        setWfError(null);
                      }}
                      title="Send signal to workflow run"
                    >
                      <Send size={12} /> Signal
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      {/* T3 Provider & Model Matrix — Responsive Multi-Column Provider Grid */}
      <section className="surface-elevated overflow-hidden">
        <div
          className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="flex min-w-0 items-center gap-2">
            <Cpu size={15} className="shrink-0" style={{ color: 'var(--ink-secondary)' }} />
            <h3 className="font-display m-0 text-sm font-semibold">
              T3 Provider &amp; Model Matrix
            </h3>
            <span className="badge-mono">{providers.length}</span>
          </div>
          <button
            type="button"
            className="btn-secondary"
            disabled={loadingCaps || !overview.connection.mcpConnected}
            onClick={onRefreshCapabilities}
          >
            <RefreshCw size={12} className={loadingCaps ? 'animate-spin' : ''} />
            Probe Providers
          </button>
        </div>

        {providers.length === 0 ? (
          <div className="empty-state">
            <Cpu size={18} style={{ color: 'var(--ink-muted)' }} />
            <span>
              {overview.connection.mcpConnected
                ? 'Click Probe Providers to fetch live authenticated models from T3 Code.'
                : 'Connect T3 Code MCP OAuth to inspect live provider and model capabilities.'}
            </span>
          </div>
        ) : (
          <div
            className="p-4"
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 280px), 1fr))',
              gap: 'var(--space-xs)',
            }}
          >
            {providers.map((p) => {
              const isExpanded = Boolean(expandedProviders[p.providerInstanceId]);
              const visibleModels = isExpanded ? p.models : p.models.slice(0, 8);
              const hiddenCount = Math.max(0, p.models.length - visibleModels.length);

              return (
                <article
                  key={p.providerInstanceId}
                  className="surface-subtle flex min-w-0 flex-col justify-between gap-3 p-3.5"
                >
                  <div className="space-y-2.5">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <h4
                          className="font-display m-0 truncate text-sm font-semibold"
                          style={{ color: 'var(--ink-primary)' }}
                        >
                          {p.displayName}
                        </h4>
                        <div className="mt-1 flex flex-wrap items-center gap-1.5">
                          <span className="badge-mono">{p.providerInstanceId}</span>
                          {p.driverKind && p.driverKind !== p.providerInstanceId && (
                            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                              {p.driverKind}
                            </span>
                          )}
                        </div>
                      </div>
                      <StatusPill status={p.canRunChildTask ? 'connected' : 'paused'} compact />
                    </div>

                    {p.constraints.length > 0 && (
                      <div
                        className="rounded px-2.5 py-1.5 text-xs leading-snug"
                        style={{
                          backgroundColor: p.canRunChildTask
                            ? 'var(--bg-surface)'
                            : 'var(--signal-warn-bg)',
                          border: `1px solid ${
                            p.canRunChildTask
                              ? 'var(--border-hairline)'
                              : 'var(--signal-warn-border)'
                          }`,
                          color: p.canRunChildTask ? 'var(--ink-secondary)' : 'var(--signal-warn)',
                        }}
                      >
                        {p.constraints[0]}
                      </div>
                    )}
                  </div>

                  {p.models.length > 0 ? (
                    <div className="space-y-1.5">
                      <div
                        className="font-mono-tabular text-[10.5px] uppercase tracking-wider"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        {p.models.length} {p.models.length === 1 ? 'model' : 'models'}
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {visibleModels.map((m) => (
                          <span
                            key={m.id}
                            className="badge-mono"
                            style={{ backgroundColor: 'var(--bg-surface)' }}
                            title={m.label || m.id}
                          >
                            {m.id}
                          </span>
                        ))}
                        {hiddenCount > 0 && (
                          <button
                            type="button"
                            className="badge-mono badge-mono--accent"
                            style={{ cursor: 'pointer' }}
                            onClick={() =>
                              setExpandedProviders((prev) => ({
                                ...prev,
                                [p.providerInstanceId]: true,
                              }))
                            }
                          >
                            +{hiddenCount} more
                          </button>
                        )}
                        {isExpanded && p.models.length > 8 && (
                          <button
                            type="button"
                            className="badge-mono"
                            style={{ cursor: 'pointer' }}
                            onClick={() =>
                              setExpandedProviders((prev) => ({
                                ...prev,
                                [p.providerInstanceId]: false,
                              }))
                            }
                          >
                            show less
                          </button>
                        )}
                      </div>
                    </div>
                  ) : (
                    <div className="font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                      No models advertised
                    </div>
                  )}
                </article>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
};
