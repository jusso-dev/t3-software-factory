import React, { useState } from 'react';
import {
  AlertTriangle,
  ArrowUpRight,
  Clock,
  GitBranch,
  Play,
  Send,
  Zap,
} from 'lucide-react';
import { describeTrigger } from '@shared/cron';
import type {
  Blueprint,
  FactoryOverview,
  ProviderCapabilitySummary,
  UnifiedSchedule,
} from '@shared/types';
import type { InspectorTarget } from '../components/InspectorDrawer';
import { StatusPill } from '../components/StatusPill';
import { api, formatDuration, formatRelativeTime } from '../lib/api';

interface FloorViewProps {
  overview: FactoryOverview;
  blueprints: Blueprint[];
  providers: ProviderCapabilitySummary[];
  onInspect: (target: InspectorTarget) => void;
  onRefresh: () => void;
  onNavigate: (view: string) => void;
}

export const FloorView: React.FC<FloorViewProps> = ({
  overview,
  blueprints,
  providers,
  onInspect,
  onRefresh,
  onNavigate,
}) => {
  const [repoRef, setRepoRef] = useState(overview.repos[0]?.id || '');
  const [customRepoPath, setCustomRepoPath] = useState('');
  const [blueprintId, setBlueprintId] = useState('');
  const [worktreeBase, setWorktreeBase] = useState('main');
  const [useWorktree, setUseWorktree] = useState(true);
  const [providerId, setProviderId] = useState('');
  const [modelId, setModelId] = useState('');
  const [prompt, setPrompt] = useState('');
  const [dispatching, setDispatching] = useState(false);
  const [dispatchError, setDispatchError] = useState<string | null>(null);
  const [triggeringSched, setTriggeringSched] = useState<string | null>(null);

  const activeProviders = providers.filter((p) => p.canRunChildTask && p.models.length > 0);
  const selectedProvider = activeProviders.find((p) => p.providerInstanceId === providerId);
  const selectedRepoId = repoRef || overview.repos[0]?.id || '';

  const handleDispatch = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!prompt.trim()) return;
    setDispatching(true);
    setDispatchError(null);
    try {
      const repoObj = overview.repos.find((r) => r.id === selectedRepoId);
      const targetPath = customRepoPath.trim() || repoObj?.workspaceRoot || null;
      const targetId = customRepoPath.trim() ? null : repoObj?.id || null;
      const res = await api.dispatchJob({
        repoId: targetId,
        repoPath: targetPath,
        repoName: repoObj?.title || targetPath || 'Scratch',
        blueprintId: blueprintId || null,
        prompt: prompt.trim(),
        worktreeBase: useWorktree ? worktreeBase.trim() || 'main' : null,
        providerInstanceId: providerId || null,
        model: modelId || null,
      });
      setPrompt('');
      onRefresh();
      onInspect({ kind: 'job', job: res.job });
    } catch (err) {
      setDispatchError(err instanceof Error ? err.message : String(err));
    } finally {
      setDispatching(false);
    }
  };

  const handleRunSchedule = async (sched: UnifiedSchedule) => {
    setTriggeringSched(sched.id);
    try {
      await api.triggerSchedule(sched.id, sched.backend);
      onRefresh();
    } finally {
      setTriggeringSched(null);
    }
  };

  const needsInputCount = overview.counts.waitingJobs + overview.counts.waitingT3Threads;
  const activeWorkersCount = overview.counts.activeJobs + overview.counts.activeT3Threads;
  const waitingJobs = overview.jobs.filter((j) => j.status === 'waiting_input');
  const waitingThreads = overview.threads.filter(
    (t) => t.waitingForInput || t.status === 'waiting',
  );
  const upcomingSchedules = overview.schedules
    .filter((s) => s.enabled && s.nextRunAt)
    .slice(0, 6);

  const kpiMetrics: Array<{
    label: string;
    value: number;
    sub: string;
    alert?: 'warn';
    action: () => void;
  }> = [
    {
      label: 'Active Workers',
      value: activeWorkersCount,
      sub: `${overview.counts.activeJobs} factory · ${overview.counts.activeT3Threads} T3`,
      action: () => onNavigate('jobs'),
    },
    {
      label: 'Needs Input',
      value: needsInputCount,
      sub: `${overview.counts.queuedJobs} queued`,
      alert: needsInputCount > 0 ? 'warn' : undefined,
      action: () => onNavigate('jobs'),
    },
    {
      label: '24h Output',
      value: overview.counts.succeededJobs24h,
      sub: `${overview.counts.failedJobs24h} failed`,
      action: () => onNavigate('jobs'),
    },
    {
      label: 'Active Schedules',
      value: overview.counts.enabledSchedulesCount,
      sub: `${overview.schedules.length} total`,
      action: () => onNavigate('schedules'),
    },
    {
      label: 'Registered Repos',
      value: overview.counts.reposCount,
      sub: `${overview.counts.linkedEnvironmentsCount} linked hosts`,
      action: () => onNavigate('repos'),
    },
  ];

  return (
    <div className="space-y-6">
      {/* OAuth hint strip when in CLI-only or disconnected mode */}
      {!overview.connection.mcpConnected && (
        <div className="alert-banner alert-banner--info flex-col items-start sm:flex-row sm:items-center">
          <div className="min-w-0 flex-1">
            <span className="font-semibold" style={{ color: 'var(--accent)' }}>
              {overview.connection.cliAvailable
                ? 'Running in local t3 CLI bridge mode.'
                : 'T3 Code is not connected yet.'}
            </span>{' '}
            <span style={{ color: 'var(--ink-secondary)' }}>
              Link T3 Code MCP via OAuth 2.1 to unlock all repositories, live multi-repo threads,
              native T3 schedules, and remote server control.
            </span>
          </div>
          <button
            type="button"
            className="btn-primary shrink-0"
            onClick={() => onNavigate('connect')}
          >
            <span>Connect T3 Code</span>
            <ArrowUpRight size={14} />
          </button>
        </div>
      )}

      {/* Precision Enterprise KPI Ledger */}
      <section aria-label="Control plane metrics">
        <div className="kpi-grid">
          {kpiMetrics.map((metric) => (
            <button
              key={metric.label}
              type="button"
              onClick={metric.action}
              className="kpi-card"
              data-alert={metric.alert}
            >
              <span className="kpi-card__label">{metric.label}</span>
              <span className="kpi-card__value">{metric.value}</span>
              <span className="kpi-card__sub">{metric.sub}</span>
            </button>
          ))}
        </div>
      </section>

      {/* Command Dispatch Workbench */}
      <form onSubmit={handleDispatch} className="surface-elevated p-4 sm:p-5">
        <div className="section-header mb-4">
          <div className="flex min-w-0 items-center gap-2">
            <Zap size={15} style={{ color: 'var(--accent)', flexShrink: 0 }} />
            <h2 className="section-header__title">Dispatch Factory Command</h2>
          </div>
          <span className="badge-mono">
            {overview.config.maxConcurrency} workers max
          </span>
        </div>

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div className="min-w-0">
            <label
              htmlFor="floor-repo"
              className="mb-1 block text-xs font-medium"
              style={{ color: 'var(--ink-secondary)' }}
            >
              Target Repository
            </label>
            {overview.repos.length > 0 ? (
              <select
                id="floor-repo"
                className="select-field w-full"
                value={selectedRepoId}
                onChange={(e) => setRepoRef(e.target.value)}
              >
                {overview.repos.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.title}
                  </option>
                ))}
              </select>
            ) : (
              <input
                id="floor-repo"
                className="input-field w-full font-mono-tabular"
                value={customRepoPath}
                onChange={(e) => setCustomRepoPath(e.target.value)}
                placeholder="/abs/path/to/repo"
              />
            )}
          </div>

          <div className="min-w-0">
            <label
              htmlFor="floor-blueprint"
              className="mb-1 block text-xs font-medium"
              style={{ color: 'var(--ink-secondary)' }}
            >
              Pipeline Blueprint
            </label>
            <select
              id="floor-blueprint"
              className="select-field w-full"
              value={blueprintId}
              onChange={(e) => setBlueprintId(e.target.value)}
            >
              <option value="">Direct single run</option>
              {blueprints.map((bp) => (
                <option key={bp.id} value={bp.id}>
                  {bp.name} ({bp.stages.length} stages)
                </option>
              ))}
            </select>
          </div>

          <div className="min-w-0">
            <div className="mb-1 flex items-center justify-between gap-2">
              <label
                htmlFor="floor-worktree-ref"
                className="text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Git Isolation
              </label>
              <label
                className="inline-flex cursor-pointer items-center gap-1.5 text-xs whitespace-nowrap"
                style={{ color: 'var(--ink-secondary)' }}
              >
                <input
                  type="checkbox"
                  checked={useWorktree}
                  onChange={(e) => setUseWorktree(e.target.checked)}
                />
                <span>Worktree</span>
              </label>
            </div>
            <input
              id="floor-worktree-ref"
              className="input-field w-full font-mono-tabular"
              value={worktreeBase}
              onChange={(e) => setWorktreeBase(e.target.value)}
              disabled={!useWorktree}
              placeholder="main"
            />
          </div>

          <div className="min-w-0">
            <label
              htmlFor="floor-provider"
              className="mb-1 block text-xs font-medium"
              style={{ color: 'var(--ink-secondary)' }}
            >
              Provider &amp; Model
            </label>
            <div className="grid grid-cols-2 gap-1.5">
              <select
                id="floor-provider"
                className="select-field min-w-0 w-full"
                value={providerId}
                onChange={(e) => {
                  setProviderId(e.target.value);
                  setModelId('');
                }}
                aria-label="Provider"
              >
                <option value="">Default</option>
                {activeProviders.map((p) => (
                  <option key={p.providerInstanceId} value={p.providerInstanceId}>
                    {p.displayName}
                  </option>
                ))}
              </select>
              <select
                className="select-field min-w-0 w-full"
                value={modelId}
                onChange={(e) => setModelId(e.target.value)}
                disabled={!selectedProvider}
                aria-label="Model"
              >
                <option value="">Default</option>
                {selectedProvider?.models.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.label || m.id}
                  </option>
                ))}
              </select>
            </div>
          </div>
        </div>

        <div className="mt-3">
          <label
            htmlFor="floor-prompt"
            className="mb-1 block text-xs font-medium"
            style={{ color: 'var(--ink-secondary)' }}
          >
            Task Instruction
          </label>
          <div className="flex flex-col gap-2 sm:flex-row">
            <input
              id="floor-prompt"
              className="input-field min-w-0 flex-1"
              value={prompt}
              onChange={(e) => {
                setPrompt(e.target.value);
                if (dispatchError) setDispatchError(null);
              }}
              aria-invalid={dispatchError ? 'true' : undefined}
              placeholder="Describe the repo action, bug fix, refactor, or feature to dispatch…"
            />
            <button
              type="submit"
              className="btn-primary shrink-0"
              disabled={dispatching || !prompt.trim()}
              data-loading={dispatching ? 'true' : undefined}
            >
              <Send size={13} />
              <span>{dispatching ? 'Dispatching…' : 'Dispatch'}</span>
            </button>
          </div>
        </div>

        {dispatchError && (
          <div className="alert-banner alert-banner--error mt-3 text-xs" role="alert">
            {dispatchError}
          </div>
        )}
      </form>

      {/* Human Attention Gates */}
      {(waitingJobs.length > 0 || waitingThreads.length > 0) && (
        <section
          aria-label="Waiting on human input"
          className="surface p-4 space-y-2.5"
          style={{
            backgroundColor: 'var(--signal-warn-bg)',
            borderColor: 'var(--signal-warn-border)',
          }}
        >
          <div
            className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider"
            style={{ color: 'var(--signal-warn)' }}
          >
            <AlertTriangle size={14} />
            <span>Waiting on Human Input ({waitingJobs.length + waitingThreads.length})</span>
          </div>
          <div className="space-y-2">
            {waitingJobs.map((j) => (
              <div
                key={j.id}
                className="surface flex flex-wrap items-center justify-between gap-3 px-3.5 py-2.5 text-sm"
              >
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium" style={{ color: 'var(--ink-primary)' }}>
                    {j.title}
                  </div>
                  <div className="mt-0.5 flex items-center gap-2 text-xs" style={{ color: 'var(--ink-muted)' }}>
                    <span>{j.repoName}</span>
                    <span className="badge-mono">{j.id}</span>
                  </div>
                </div>
                <button
                  type="button"
                  className="btn-secondary shrink-0"
                  onClick={() => onInspect({ kind: 'job', job: j })}
                >
                  Respond
                </button>
              </div>
            ))}
            {waitingThreads.map((t) => (
              <div
                key={t.threadId}
                className="surface flex flex-wrap items-center justify-between gap-3 px-3.5 py-2.5 text-sm"
              >
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium" style={{ color: 'var(--ink-primary)' }}>
                    {t.title}
                  </div>
                  <div className="mt-0.5 font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                    {t.projectName || t.threadId.slice(0, 12)}
                  </div>
                </div>
                <button
                  type="button"
                  className="btn-secondary shrink-0"
                  onClick={() => onInspect({ kind: 'thread', thread: t })}
                >
                  Inspect
                </button>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Operational Two-Column Split */}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1.65fr)_minmax(290px,1fr)]">
        {/* Left: Active & Recent Runs */}
        <div className="min-w-0 space-y-5">
          {/* Recent Factory Jobs */}
          <section className="surface-elevated overflow-hidden">
            <div
              className="flex items-center justify-between gap-2 px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <div className="flex min-w-0 items-center gap-2">
                <h3 className="font-display m-0 truncate text-sm font-semibold">
                  Recent Factory Jobs
                </h3>
                <span className="badge-mono">{overview.jobs.length}</span>
              </div>
              <button
                type="button"
                className="btn-ghost text-xs"
                style={{ color: 'var(--accent)' }}
                onClick={() => onNavigate('jobs')}
              >
                View all
              </button>
            </div>

            {overview.jobs.length === 0 ? (
              <div className="empty-state">
                <span>
                  No factory jobs dispatched yet. Use the command workbench above, the CLI, or MCP
                  tools to enqueue repository work.
                </span>
              </div>
            ) : (
              <div>
                {overview.jobs.slice(0, 8).map((job, idx) => (
                  <button
                    key={job.id}
                    type="button"
                    onClick={() => onInspect({ kind: 'job', job })}
                    className="flex w-full cursor-pointer items-start justify-between gap-3 bg-transparent px-4 py-3 text-left transition-colors hover:bg-[var(--bg-hover)]"
                    style={{
                      border: 0,
                      borderTop: idx > 0 ? '1px solid var(--border-hairline)' : undefined,
                    }}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <StatusPill status={job.status} compact />
                        <span
                          className="truncate text-[13.5px] font-medium"
                          style={{ color: 'var(--ink-primary)' }}
                        >
                          {job.title}
                        </span>
                      </div>
                      <div
                        className="mt-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs"
                        style={{ color: 'var(--ink-secondary)' }}
                      >
                        <span className="font-medium">{job.repoName}</span>
                        {job.stages.length > 1 && (
                          <span className="badge-mono">
                            stage {job.currentStageIndex + 1}/{job.stages.length}
                          </span>
                        )}
                        {job.branch && (
                          <span className="inline-flex items-center gap-1 font-mono-tabular text-[11.5px]">
                            <GitBranch size={11} style={{ color: 'var(--ink-muted)' }} />
                            {job.branch}
                          </span>
                        )}
                        <span className="badge-mono">{job.source}</span>
                      </div>
                    </div>
                    <div
                      className="shrink-0 text-right font-mono-tabular text-[11.5px]"
                      style={{ color: 'var(--ink-muted)' }}
                    >
                      <div>{formatRelativeTime(job.updatedAt)}</div>
                      {job.startedAt && (
                        <div className="mt-0.5">
                          {formatDuration(job.startedAt, job.completedAt)}
                        </div>
                      )}
                    </div>
                  </button>
                ))}
              </div>
            )}
          </section>

          {/* Live T3 Code Threads */}
          <section className="surface-elevated overflow-hidden">
            <div
              className="flex items-center justify-between gap-2 px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <div className="flex min-w-0 items-center gap-2">
                <h3 className="font-display m-0 truncate text-sm font-semibold">
                  Live T3 Code Threads
                </h3>
                <span className="badge-mono">
                  {overview.counts.activeT3Threads} active / {overview.counts.totalT3Threads}
                </span>
              </div>
              <button
                type="button"
                className="btn-ghost text-xs"
                style={{ color: 'var(--accent)' }}
                onClick={() => onNavigate('jobs')}
              >
                Inspect threads
              </button>
            </div>

            {overview.threads.length === 0 ? (
              <div className="empty-state">
                <span>
                  {overview.connection.mcpConnected
                    ? 'No threads found across connected repositories.'
                    : 'Register a local repository or connect T3 MCP OAuth to stream live T3 Code threads.'}
                </span>
              </div>
            ) : (
              <div>
                {overview.threads.slice(0, 10).map((t, idx) => (
                  <button
                    key={t.threadId}
                    type="button"
                    onClick={() => onInspect({ kind: 'thread', thread: t })}
                    className="flex w-full cursor-pointer items-start justify-between gap-3 bg-transparent px-4 py-2.5 text-left transition-colors hover:bg-[var(--bg-hover)]"
                    style={{
                      border: 0,
                      borderTop: idx > 0 ? '1px solid var(--border-hairline)' : undefined,
                    }}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <StatusPill
                          status={t.waitingForInput ? 'waiting_input' : t.status}
                          compact
                        />
                        <span
                          className="truncate text-[13px] font-medium"
                          style={{ color: 'var(--ink-primary)' }}
                        >
                          {t.title}
                        </span>
                      </div>
                      <div
                        className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11.5px]"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        <span>{t.projectName || t.projectId?.slice(0, 10) || 'Scratch'}</span>
                        {t.model && <span className="badge-mono">{t.model}</span>}
                        {t.creationSource && (
                          <span className="font-mono-tabular">{t.creationSource}</span>
                        )}
                      </div>
                    </div>
                    <span
                      className="shrink-0 font-mono-tabular text-[11.5px]"
                      style={{ color: 'var(--ink-muted)' }}
                    >
                      {formatRelativeTime(t.updatedAt)}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </section>
        </div>

        {/* Right Rail: Upcoming Schedules & Live Audit Ledger */}
        <div className="min-w-0 space-y-5">
          {/* Upcoming Schedules */}
          <section className="surface-elevated overflow-hidden">
            <div
              className="flex items-center justify-between gap-2 px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <div className="flex min-w-0 items-center gap-2">
                <Clock size={14} style={{ color: 'var(--ink-secondary)', flexShrink: 0 }} />
                <h3 className="font-display m-0 truncate text-sm font-semibold">
                  Upcoming Schedules
                </h3>
              </div>
              <button
                type="button"
                className="btn-ghost text-xs"
                style={{ color: 'var(--accent)' }}
                onClick={() => onNavigate('schedules')}
              >
                Manage
              </button>
            </div>

            {upcomingSchedules.length === 0 ? (
              <div className="empty-state py-7">
                <span>No enabled recurring schedules yet.</span>
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => onNavigate('schedules')}
                >
                  Create Schedule
                </button>
              </div>
            ) : (
              <div>
                {upcomingSchedules.map((s, idx) => (
                  <div
                    key={`${s.backend}:${s.id}`}
                    className="flex items-center justify-between gap-2.5 px-4 py-2.5"
                    style={{
                      borderTop: idx > 0 ? '1px solid var(--border-hairline)' : undefined,
                    }}
                  >
                    <div className="min-w-0 flex-1">
                      <div
                        className="truncate text-[13px] font-medium"
                        style={{ color: 'var(--ink-primary)' }}
                      >
                        {s.title}
                      </div>
                      <div
                        className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono-tabular text-[11px]"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        <span>{describeTrigger(s.trigger)}</span>
                        <span aria-hidden="true">·</span>
                        <span>{formatRelativeTime(s.nextRunAt)}</span>
                      </div>
                    </div>
                    <button
                      type="button"
                      className="btn-secondary btn-icon"
                      disabled={triggeringSched === s.id}
                      onClick={() => void handleRunSchedule(s)}
                      title="Run schedule now"
                      aria-label={`Run ${s.title} now`}
                    >
                      <Play size={12} />
                    </button>
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Factory Event Ledger */}
          <section className="surface-elevated overflow-hidden">
            <div
              className="flex items-center justify-between gap-2 px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <h3 className="font-display m-0 truncate text-sm font-semibold">
                Factory Event Ledger
              </h3>
              <span className="badge-mono">live stream</span>
            </div>

            {overview.events.length === 0 ? (
              <div className="empty-state py-7">
                <span>Events stream here as commands, schedules, and stages execute.</span>
              </div>
            ) : (
              <div className="max-h-[420px] overflow-y-auto">
                {overview.events.slice(0, 20).map((ev, idx) => {
                  const dotColor =
                    ev.severity === 'error'
                      ? 'var(--signal-err)'
                      : ev.severity === 'warn'
                        ? 'var(--signal-warn)'
                        : ev.severity === 'success'
                          ? 'var(--signal-ok)'
                          : 'var(--accent)';
                  const titleColor =
                    ev.severity === 'error'
                      ? 'var(--signal-err)'
                      : ev.severity === 'warn'
                        ? 'var(--signal-warn)'
                        : ev.severity === 'success'
                          ? 'var(--signal-ok)'
                          : 'var(--ink-primary)';

                  return (
                    <div
                      key={ev.id}
                      className="flex items-start gap-2.5 px-4 py-2.5"
                      style={{
                        borderTop: idx > 0 ? '1px solid var(--border-hairline)' : undefined,
                      }}
                    >
                      <span
                        className="mt-1.5 shrink-0"
                        style={{
                          width: 6,
                          height: 6,
                          borderRadius: 'var(--radius-pill)',
                          backgroundColor: dotColor,
                        }}
                        aria-hidden="true"
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-baseline justify-between gap-2">
                          <span
                            className="truncate text-xs font-medium"
                            style={{ color: titleColor }}
                          >
                            {ev.title}
                          </span>
                          <span
                            className="shrink-0 font-mono-tabular text-[10.5px]"
                            style={{ color: 'var(--ink-muted)' }}
                          >
                            {formatRelativeTime(ev.createdAt)}
                          </span>
                        </div>
                        {ev.detail && (
                          <div
                            className="mt-0.5 truncate text-[11.5px]"
                            style={{ color: 'var(--ink-muted)' }}
                          >
                            {ev.detail}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  );
};
