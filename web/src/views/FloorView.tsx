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

  const waitingJobs = overview.jobs.filter((j) => j.status === 'waiting_input');
  const waitingThreads = overview.threads.filter(
    (t) => t.waitingForInput || t.status === 'waiting',
  );
  const upcomingSchedules = overview.schedules
    .filter((s) => s.enabled && s.nextRunAt)
    .slice(0, 6);

  return (
    <div className="space-y-6">
      {/* OAuth hint strip when in CLI-only mode */}
      {!overview.connection.mcpConnected && (
        <div
          className="flex flex-wrap items-center justify-between gap-3 rounded-lg px-4 py-3 text-sm"
          style={{
            backgroundColor: 'var(--accent-tint)',
            border: '1px solid color-mix(in oklch, var(--accent) 30%, transparent)',
          }}
        >
          <div>
            <span className="font-semibold" style={{ color: 'var(--accent)' }}>
              {overview.connection.cliAvailable
                ? 'Running in local t3 CLI bridge mode.'
                : 'T3 Code is not connected yet.'}
            </span>{' '}
            <span style={{ color: 'var(--ink-secondary)' }}>
              Link T3 Code MCP via OAuth 2.1 to unlock all repositories, live multi-repo threads, native T3 schedules, and remote server control.
            </span>
          </div>
          <button
            type="button"
            className="btn-primary shrink-0"
            onClick={() => onNavigate('connect')}
          >
            Connect T3 Code <ArrowUpRight size={14} />
          </button>
        </div>
      )}

      {/* Inline Factory Ledger Strip */}
      <div
        className="surface grid grid-cols-2 divide-y rounded-lg sm:grid-cols-5 sm:divide-x sm:divide-y-0"
        style={{ borderColor: 'var(--border-hairline)' }}
      >
        {[
          {
            label: 'Active Workers',
            value: overview.counts.activeJobs + overview.counts.activeT3Threads,
            sub: `${overview.counts.activeJobs} factory, ${overview.counts.activeT3Threads} T3`,
            action: () => onNavigate('jobs'),
          },
          {
            label: 'Needs Input',
            value: overview.counts.waitingJobs + overview.counts.waitingT3Threads,
            sub: `${overview.counts.queuedJobs} queued`,
            highlight: overview.counts.waitingJobs + overview.counts.waitingT3Threads > 0,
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
        ].map((metric) => (
          <button
            key={metric.label}
            type="button"
            onClick={metric.action}
            className="flex flex-col items-start px-4 py-3 text-left transition-colors"
            style={{
              backgroundColor: 'transparent',
              borderColor: 'var(--border-hairline)',
              cursor: 'pointer',
            }}
          >
            <span className="text-[11px] font-medium uppercase tracking-wider" style={{ color: 'var(--ink-muted)' }}>
              {metric.label}
            </span>
            <span
              className="mt-1 font-mono-tabular text-2xl font-semibold leading-none"
              style={{ color: metric.highlight ? 'var(--signal-warn)' : 'var(--ink-primary)' }}
            >
              {metric.value}
            </span>
            <span className="mt-1 text-[11.5px]" style={{ color: 'var(--ink-secondary)' }}>
              {metric.sub}
            </span>
          </button>
        ))}
      </div>

      {/* Inline Quick Dispatch Bar */}
      <form onSubmit={handleDispatch} className="surface rounded-lg p-4">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Zap size={15} style={{ color: 'var(--accent)' }} />
            <h2 className="text-sm font-semibold">Dispatch Factory Command</h2>
          </div>
          <span className="font-mono-tabular text-[11.5px]" style={{ color: 'var(--ink-muted)' }}>
            Concurrency cap {overview.config.maxConcurrency} workers
          </span>
        </div>

        <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
          {overview.repos.length > 0 ? (
            <select
              className="input-field"
              value={selectedRepoId}
              onChange={(e) => setRepoRef(e.target.value)}
              aria-label="Target repository"
            >
              {overview.repos.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.title}
                </option>
              ))}
            </select>
          ) : (
            <input
              className="input-field font-mono-tabular"
              value={customRepoPath}
              onChange={(e) => setCustomRepoPath(e.target.value)}
              placeholder="/abs/path/to/repo"
              aria-label="Repository absolute path"
            />
          )}

          <select
            className="input-field"
            value={blueprintId}
            onChange={(e) => setBlueprintId(e.target.value)}
            aria-label="Blueprint pipeline"
          >
            <option value="">Direct single run (no blueprint)</option>
            {blueprints.map((bp) => (
              <option key={bp.id} value={bp.id}>
                {bp.name} ({bp.stages.length} stages)
              </option>
            ))}
          </select>

          <div className="flex items-center gap-2">
            <label className="inline-flex items-center gap-1.5 text-xs whitespace-nowrap" style={{ color: 'var(--ink-secondary)' }}>
              <input
                type="checkbox"
                checked={useWorktree}
                onChange={(e) => setUseWorktree(e.target.checked)}
              />
              Worktree
            </label>
            {useWorktree && (
              <input
                className="input-field w-full font-mono-tabular"
                value={worktreeBase}
                onChange={(e) => setWorktreeBase(e.target.value)}
                placeholder="main"
              />
            )}
          </div>

          <div className="flex items-center gap-1.5">
            <select
              className="input-field w-1/2"
              value={providerId}
              onChange={(e) => {
                setProviderId(e.target.value);
                setModelId('');
              }}
              aria-label="Provider"
            >
              <option value="">Default provider</option>
              {activeProviders.map((p) => (
                <option key={p.providerInstanceId} value={p.providerInstanceId}>
                  {p.displayName}
                </option>
              ))}
            </select>
            <select
              className="input-field w-1/2"
              value={modelId}
              onChange={(e) => setModelId(e.target.value)}
              disabled={!selectedProvider}
              aria-label="Model"
            >
              <option value="">Default model</option>
              {selectedProvider?.models.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.label || m.id}
                </option>
              ))}
            </select>
          </div>
        </div>

        <div className="mt-2.5 flex flex-col gap-2 sm:flex-row">
          <input
            className="input-field flex-1"
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            placeholder="Describe the repo action, bug fix, refactor, or feature to dispatch to T3 Code..."
          />
          <button type="submit" className="btn-primary justify-center" disabled={dispatching || !prompt.trim()}>
            <Send size={13} /> {dispatching ? 'Dispatching...' : 'Dispatch'}
          </button>
        </div>

        {dispatchError && (
          <div className="mt-2 text-xs" style={{ color: 'var(--signal-err)' }}>
            {dispatchError}
          </div>
        )}
      </form>

      {/* Human Attention Gates */}
      {(waitingJobs.length > 0 || waitingThreads.length > 0) && (
        <div
          className="rounded-lg p-4"
          style={{
            backgroundColor: 'var(--signal-warn-bg)',
            border: '1px solid color-mix(in oklch, var(--signal-warn) 35%, transparent)',
          }}
        >
          <div className="mb-2 flex items-center gap-2 text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--signal-warn)' }}>
            <AlertTriangle size={14} /> Waiting on Human Input
          </div>
          <div className="space-y-1.5">
            {waitingJobs.map((j) => (
              <div
                key={j.id}
                className="flex items-center justify-between gap-3 rounded px-3 py-2 text-sm"
                style={{ backgroundColor: 'var(--bg-surface)', border: '1px solid var(--border-hairline)' }}
              >
                <div className="min-w-0">
                  <span className="font-medium">{j.title}</span>{' '}
                  <span className="text-xs" style={{ color: 'var(--ink-muted)' }}>
                    in {j.repoName}
                  </span>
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
                className="flex items-center justify-between gap-3 rounded px-3 py-2 text-sm"
                style={{ backgroundColor: 'var(--bg-surface)', border: '1px solid var(--border-hairline)' }}
              >
                <div className="min-w-0 truncate">
                  <span className="font-medium">{t.title}</span>{' '}
                  <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                    {t.projectName || t.threadId.slice(0, 10)}
                  </span>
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
        </div>
      )}

      {/* Main 2-column shop floor layout */}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1.65fr)_minmax(290px,0.9fr)]">
        {/* Left: Active & Recent Runs */}
        <div className="space-y-5 min-w-0">
          {/* Factory Jobs section */}
          <section className="surface overflow-hidden rounded-lg">
            <div
              className="flex items-center justify-between px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <h3 className="text-sm font-semibold">Recent Factory Jobs</h3>
              <button
                type="button"
                className="text-xs font-medium"
                style={{ color: 'var(--accent)', background: 'none', border: 0, cursor: 'pointer' }}
                onClick={() => onNavigate('jobs')}
              >
                View all ({overview.jobs.length})
              </button>
            </div>
            {overview.jobs.length === 0 ? (
              <div className="px-4 py-8 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
                No factory jobs dispatched yet. Use the dispatch bar above, the CLI, or MCP tools to enqueue repo work.
              </div>
            ) : (
              <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
                {overview.jobs.slice(0, 8).map((job) => (
                  <button
                    key={job.id}
                    type="button"
                    onClick={() => onInspect({ kind: 'job', job })}
                    className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition-colors"
                    style={{
                      backgroundColor: 'transparent',
                      borderColor: 'var(--border-hairline)',
                      cursor: 'pointer',
                    }}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <StatusPill status={job.status} compact />
                        <span className="truncate text-sm font-medium" style={{ color: 'var(--ink-primary)' }}>
                          {job.title}
                        </span>
                      </div>
                      <div
                        className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs"
                        style={{ color: 'var(--ink-secondary)' }}
                      >
                        <span>{job.repoName}</span>
                        {job.stages.length > 1 && (
                          <span className="font-mono-tabular">
                            stage {job.currentStageIndex + 1}/{job.stages.length}
                          </span>
                        )}
                        {job.branch && (
                          <span className="inline-flex items-center gap-1 font-mono-tabular">
                            <GitBranch size={11} /> {job.branch}
                          </span>
                        )}
                        <span className="font-mono-tabular" style={{ color: 'var(--ink-muted)' }}>
                          via {job.source}
                        </span>
                      </div>
                    </div>
                    <div className="shrink-0 text-right font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                      <div>{formatRelativeTime(job.updatedAt)}</div>
                      {job.startedAt && <div>{formatDuration(job.startedAt, job.completedAt)}</div>}
                    </div>
                  </button>
                ))}
              </div>
            )}
          </section>

          {/* Live T3 Code Threads across repos */}
          <section className="surface overflow-hidden rounded-lg">
            <div
              className="flex items-center justify-between px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <div className="flex items-center gap-2">
                <h3 className="text-sm font-semibold">Live T3 Code Threads</h3>
                <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                  {overview.counts.activeT3Threads} active / {overview.counts.totalT3Threads} total
                </span>
              </div>
              <button
                type="button"
                className="text-xs font-medium"
                style={{ color: 'var(--accent)', background: 'none', border: 0, cursor: 'pointer' }}
                onClick={() => onNavigate('jobs')}
              >
                Inspect threads
              </button>
            </div>
            {overview.threads.length === 0 ? (
              <div className="px-4 py-8 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
                {overview.connection.mcpConnected
                  ? 'No threads found.'
                  : 'Register a local repo or connect T3 MCP OAuth to stream live T3 Code threads across all repositories.'}
              </div>
            ) : (
              <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
                {overview.threads.slice(0, 10).map((t) => (
                  <button
                    key={t.threadId}
                    type="button"
                    onClick={() => onInspect({ kind: 'thread', thread: t })}
                    className="flex w-full items-center justify-between gap-3 px-4 py-2.5 text-left"
                    style={{
                      backgroundColor: 'transparent',
                      borderColor: 'var(--border-hairline)',
                      cursor: 'pointer',
                    }}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <StatusPill status={t.waitingForInput ? 'waiting_input' : t.status} compact />
                        <span className="truncate text-[13px] font-medium" style={{ color: 'var(--ink-primary)' }}>
                          {t.title}
                        </span>
                      </div>
                      <div className="mt-0.5 flex flex-wrap items-center gap-x-3 text-[11.5px]" style={{ color: 'var(--ink-muted)' }}>
                        <span>{t.projectName || t.projectId?.slice(0, 10) || 'Scratch'}</span>
                        {t.model && <span className="font-mono-tabular">{t.model}</span>}
                        {t.creationSource && <span>source: {t.creationSource}</span>}
                      </div>
                    </div>
                    <span className="shrink-0 font-mono-tabular text-[11.5px]" style={{ color: 'var(--ink-muted)' }}>
                      {formatRelativeTime(t.updatedAt)}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </section>
        </div>

        {/* Right Rail: Upcoming Schedules + Live Audit Ledger */}
        <div className="space-y-5 min-w-0">
          <section className="surface overflow-hidden rounded-lg">
            <div
              className="flex items-center justify-between px-4 py-3"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <div className="flex items-center gap-1.5">
                <Clock size={14} style={{ color: 'var(--ink-secondary)' }} />
                <h3 className="text-sm font-semibold">Upcoming Schedules</h3>
              </div>
              <button
                type="button"
                className="text-xs font-medium"
                style={{ color: 'var(--accent)', background: 'none', border: 0, cursor: 'pointer' }}
                onClick={() => onNavigate('schedules')}
              >
                Manage
              </button>
            </div>
            {upcomingSchedules.length === 0 ? (
              <div className="px-4 py-6 text-center text-xs" style={{ color: 'var(--ink-muted)' }}>
                No enabled recurring schedules yet.
              </div>
            ) : (
              <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
                {upcomingSchedules.map((s) => (
                  <div
                    key={`${s.backend}:${s.id}`}
                    className="flex items-center justify-between gap-2 px-4 py-2.5"
                    style={{ borderColor: 'var(--border-hairline)' }}
                  >
                    <div className="min-w-0">
                      <div className="truncate text-[13px] font-medium">{s.title}</div>
                      <div className="mt-0.5 flex items-center gap-2 text-[11.5px]" style={{ color: 'var(--ink-muted)' }}>
                        <span className="font-mono-tabular">{describeTrigger(s.trigger)}</span>
                        <span>·</span>
                        <span className="font-mono-tabular">{formatRelativeTime(s.nextRunAt)}</span>
                      </div>
                    </div>
                    <button
                      type="button"
                      className="btn-secondary shrink-0"
                      disabled={triggeringSched === s.id}
                      onClick={() => void handleRunSchedule(s)}
                      title="Run now"
                    >
                      <Play size={11} />
                    </button>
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
              <h3 className="text-sm font-semibold">Factory Event Ledger</h3>
              <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                live stream
              </span>
            </div>
            {overview.events.length === 0 ? (
              <div className="px-4 py-6 text-center text-xs" style={{ color: 'var(--ink-muted)' }}>
                Events will stream here as commands, schedules, and stages run.
              </div>
            ) : (
              <div className="max-h-96 divide-y overflow-y-auto" style={{ borderColor: 'var(--border-hairline)' }}>
                {overview.events.slice(0, 20).map((ev) => (
                  <div key={ev.id} className="px-4 py-2.5" style={{ borderColor: 'var(--border-hairline)' }}>
                    <div className="flex items-center justify-between gap-2">
                      <span
                        className="truncate text-xs font-medium"
                        style={{
                          color:
                            ev.severity === 'error'
                              ? 'var(--signal-err)'
                              : ev.severity === 'warn'
                                ? 'var(--signal-warn)'
                                : ev.severity === 'success'
                                  ? 'var(--signal-ok)'
                                  : 'var(--ink-primary)',
                        }}
                      >
                        {ev.title}
                      </span>
                      <span className="shrink-0 font-mono-tabular text-[10.5px]" style={{ color: 'var(--ink-muted)' }}>
                        {formatRelativeTime(ev.createdAt)}
                      </span>
                    </div>
                    {ev.detail && (
                      <div className="mt-0.5 truncate text-[11.5px]" style={{ color: 'var(--ink-muted)' }}>
                        {ev.detail}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  );
};
