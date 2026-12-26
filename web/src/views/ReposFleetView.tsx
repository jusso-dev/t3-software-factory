import React, { useEffect, useState } from 'react';
import {
  Cpu,
  FolderGit2,
  GitBranch,
  Globe,
  Plus,
  RefreshCw,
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

  const loadWorkflows = async () => {
    try {
      const res = await api.listWorkflows();
      setWorkflows(res);
    } catch {
      setWorkflows(null);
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

  return (
    <div className="space-y-6">
      {/* Repositories */}
      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <FolderGit2 size={16} style={{ color: 'var(--accent)' }} />
            <h2 className="text-base font-semibold">Repositories ({overview.repos.length})</h2>
          </div>
          <button
            type="button"
            className="btn-primary"
            onClick={() => setShowAddRepo((v) => !v)}
          >
            {showAddRepo ? <X size={14} /> : <Plus size={14} />}
            {showAddRepo ? 'Close' : 'Register / Clone Repo'}
          </button>
        </div>

        {showAddRepo && (
          <form onSubmit={handleAddRepo} className="surface rounded-lg p-4 space-y-3">
            <div className="inline-flex rounded-md p-0.5" style={{ backgroundColor: 'var(--bg-subtle)' }}>
              <button
                type="button"
                className="rounded px-3 py-1 text-xs font-medium"
                style={{
                  backgroundColor: addMode === 'local' ? 'var(--bg-surface)' : 'transparent',
                  border: 0,
                  cursor: 'pointer',
                }}
                onClick={() => setAddMode('local')}
              >
                Register Existing Path
              </button>
              <button
                type="button"
                className="rounded px-3 py-1 text-xs font-medium"
                style={{
                  backgroundColor: addMode === 'clone' ? 'var(--bg-surface)' : 'transparent',
                  border: 0,
                  cursor: 'pointer',
                }}
                onClick={() => setAddMode('clone')}
              >
                Clone Remote Git URL
              </button>
            </div>

            <div className="grid gap-3 sm:grid-cols-3">
              <input
                className="input-field"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="Display title (e.g. my-app)"
              />
              <input
                className="input-field font-mono-tabular"
                value={workspaceRoot}
                onChange={(e) => setWorkspaceRoot(e.target.value)}
                placeholder="/path/on/t3-host/repo"
                required
              />
              {addMode === 'clone' ? (
                <input
                  className="input-field font-mono-tabular"
                  value={remoteUrl}
                  onChange={(e) => setRemoteUrl(e.target.value)}
                  placeholder="https://github.com/org/repo.git"
                  required
                />
              ) : (
                <label className="inline-flex items-center gap-2 text-xs" style={{ color: 'var(--ink-secondary)' }}>
                  <input
                    type="checkbox"
                    checked={createIfMissing}
                    onChange={(e) => setCreateIfMissing(e.target.checked)}
                  />
                  Create directory if missing
                </label>
              )}
            </div>

            {repoError && (
              <div className="text-xs" style={{ color: 'var(--signal-err)' }}>
                {repoError}
              </div>
            )}

            <div className="flex justify-end">
              <button type="submit" className="btn-primary" disabled={repoBusy}>
                {repoBusy ? 'Saving...' : addMode === 'clone' ? 'Clone & Register' : 'Register Repo'}
              </button>
            </div>
          </form>
        )}

        <div className="surface overflow-x-auto rounded-lg">
          <table className="w-full border-collapse text-left text-sm">
            <thead>
              <tr
                className="text-[11px] font-semibold uppercase tracking-wider"
                style={{
                  color: 'var(--ink-muted)',
                  backgroundColor: 'var(--bg-subtle)',
                  borderBottom: '1px solid var(--border-hairline)',
                }}
              >
                <th className="px-4 py-2.5">Repository</th>
                <th className="px-4 py-2.5">Workspace Root</th>
                <th className="px-4 py-2.5">Active</th>
                <th className="px-4 py-2.5">Schedules</th>
                <th className="px-4 py-2.5 text-right">Source</th>
              </tr>
            </thead>
            <tbody className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {overview.repos.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-8 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
                    No repositories visible yet. Register a local repo path or connect T3 Code MCP OAuth to load all T3 projects automatically.
                  </td>
                </tr>
              ) : (
                overview.repos.map((r) => (
                  <tr key={r.id} style={{ borderColor: 'var(--border-hairline)' }}>
                    <td className="px-4 py-2.5">
                      <div className="font-medium">{r.title}</div>
                      {r.repositoryDisplayName && (
                        <div className="inline-flex items-center gap-1 font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                          <GitBranch size={11} /> {r.repositoryDisplayName}
                        </div>
                      )}
                    </td>
                    <td className="px-4 py-2.5 font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                      {r.workspaceRoot}
                    </td>
                    <td className="px-4 py-2.5 font-mono-tabular text-xs">{r.activeThreadCount}</td>
                    <td className="px-4 py-2.5 font-mono-tabular text-xs">{r.scheduleCount}</td>
                    <td className="px-4 py-2.5 text-right font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                      {r.source}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* Fleet: Linked T3 Environments & Durable Workflows */}
      <div className="grid gap-6 lg:grid-cols-2">
        <section className="surface overflow-hidden rounded-lg">
          <div
            className="flex items-center justify-between px-4 py-3"
            style={{ borderBottom: '1px solid var(--border-hairline)' }}
          >
            <div className="flex items-center gap-2">
              <Globe size={15} style={{ color: 'var(--ink-secondary)' }} />
              <h3 className="text-sm font-semibold">Linked T3 Environments ({environments.length})</h3>
            </div>
            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
              t3 environment link
            </span>
          </div>
          {environments.length === 0 ? (
            <div className="px-4 py-6 text-xs" style={{ color: 'var(--ink-muted)' }}>
              No linked remote T3 environments discovered. Link additional servers with{' '}
              <code className="font-mono-tabular">t3 environment link &lt;url&gt;</code>.
            </div>
          ) : (
            <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {environments.map((env) => (
                <div
                  key={env.environmentId}
                  className="flex items-center justify-between gap-3 px-4 py-3"
                  style={{ borderColor: 'var(--border-hairline)' }}
                >
                  <div className="min-w-0">
                    <div className="font-medium text-sm">{env.label}</div>
                    <div className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                      {env.url || env.environmentId}
                    </div>
                  </div>
                  <div className="text-right">
                    <StatusPill status={env.status} compact />
                    {env.access && (
                      <div className="mt-0.5 font-mono-tabular text-[10.5px]" style={{ color: 'var(--ink-muted)' }}>
                        {env.access}
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>

        <section className="surface overflow-hidden rounded-lg">
          <div
            className="flex items-center justify-between px-4 py-3"
            style={{ borderBottom: '1px solid var(--border-hairline)' }}
          >
            <div className="flex items-center gap-2">
              <Workflow size={15} style={{ color: 'var(--ink-secondary)' }} />
              <h3 className="text-sm font-semibold">T3 Durable Workflows</h3>
            </div>
            <button type="button" className="btn-secondary" onClick={() => void loadWorkflows()}>
              <RefreshCw size={12} />
            </button>
          </div>
          {!workflows ? (
            <div className="px-4 py-6 text-xs" style={{ color: 'var(--ink-muted)' }}>
              Local <code className="font-mono-tabular">t3</code> CLI unavailable on this host.
            </div>
          ) : !workflows.enabled ? (
            <div className="px-4 py-5 text-xs space-y-1.5" style={{ color: 'var(--ink-secondary)' }}>
              <p className="m-0 font-medium">Durable Workflows are turned off on this T3 Code host.</p>
              <p className="m-0" style={{ color: 'var(--ink-muted)' }}>
                Enable in T3 Code Settings → Labs → Workflows, or set{' '}
                <code className="font-mono-tabular">"workflowsEnabled": true</code> in{' '}
                <code className="font-mono-tabular">~/.t3/userdata/settings.json</code>.
              </p>
            </div>
          ) : workflows.runs.length === 0 ? (
            <div className="px-4 py-6 text-xs" style={{ color: 'var(--ink-muted)' }}>
              Workflows enabled. No durable workflow runs recorded yet.
            </div>
          ) : (
            <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {workflows.runs.slice(0, 8).map((r) => (
                <div key={r.id} className="flex items-center justify-between px-4 py-2.5 text-xs">
                  <div>
                    <div className="font-medium">{r.workflow}</div>
                    <div className="font-mono-tabular" style={{ color: 'var(--ink-muted)' }}>
                      {r.key || r.id}
                    </div>
                  </div>
                  <div className="text-right">
                    <StatusPill status={r.status} compact />
                    {r.updatedAt && (
                      <div className="mt-0.5 font-mono-tabular text-[10.5px]" style={{ color: 'var(--ink-muted)' }}>
                        {formatRelativeTime(r.updatedAt)}
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      {/* Provider & Model Matrix */}
      <section className="surface overflow-hidden rounded-lg">
        <div
          className="flex items-center justify-between px-4 py-3"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="flex items-center gap-2">
            <Cpu size={15} style={{ color: 'var(--ink-secondary)' }} />
            <h3 className="text-sm font-semibold">T3 Provider & Model Matrix</h3>
          </div>
          <button
            type="button"
            className="btn-secondary"
            disabled={loadingCaps || !overview.connection.mcpConnected}
            onClick={onRefreshCapabilities}
          >
            <RefreshCw size={12} className={loadingCaps ? 'animate-spin' : ''} /> Probe Providers
          </button>
        </div>
        {providers.length === 0 ? (
          <div className="px-4 py-6 text-xs" style={{ color: 'var(--ink-muted)' }}>
            {overview.connection.mcpConnected
              ? 'Click Probe Providers to fetch live authenticated models from T3 Code.'
              : 'Connect T3 Code MCP OAuth to inspect live provider and model capabilities.'}
          </div>
        ) : (
          <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
            {providers.map((p) => (
              <div
                key={p.providerInstanceId}
                className="flex flex-wrap items-start justify-between gap-3 px-4 py-3"
                style={{ borderColor: 'var(--border-hairline)' }}
              >
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-sm font-medium">{p.displayName}</span>
                    <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                      {p.providerInstanceId}
                    </span>
                  </div>
                  {p.constraints.length > 0 && (
                    <div className="mt-1 text-xs" style={{ color: 'var(--ink-muted)' }}>
                      {p.constraints[0]}
                    </div>
                  )}
                  {p.models.length > 0 && (
                    <div className="mt-1.5 flex flex-wrap gap-1.5">
                      {p.models.slice(0, 8).map((m) => (
                        <span
                          key={m.id}
                          className="rounded px-2 py-0.5 font-mono-tabular text-[11px]"
                          style={{
                            backgroundColor: 'var(--bg-subtle)',
                            color: 'var(--ink-secondary)',
                            border: '1px solid var(--border-hairline)',
                          }}
                        >
                          {m.id}
                        </span>
                      ))}
                      {p.models.length > 8 && (
                        <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                          +{p.models.length - 8} more
                        </span>
                      )}
                    </div>
                  )}
                </div>
                <StatusPill status={p.canRunChildTask ? 'connected' : 'paused'} compact />
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
};
