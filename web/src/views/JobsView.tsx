import React, { useMemo, useState } from 'react';
import { GitBranch, Layers, Search, X } from 'lucide-react';
import type { Blueprint, FactoryOverview } from '@shared/types';
import type { InspectorTarget } from '../components/InspectorDrawer';
import { StatusPill } from '../components/StatusPill';
import { api, formatDuration, formatRelativeTime } from '../lib/api';

interface JobsViewProps {
  overview: FactoryOverview;
  blueprints: Blueprint[];
  onInspect: (target: InspectorTarget) => void;
  onRefresh: () => void;
}

const STATUS_FILTERS: Array<{ id: string; label: string }> = [
  { id: 'all', label: 'All' },
  { id: 'running', label: 'Running' },
  { id: 'queued', label: 'Queued' },
  { id: 'waiting_input', label: 'Needs Input' },
  { id: 'succeeded', label: 'Succeeded' },
  { id: 'failed', label: 'Failed' },
  { id: 'cancelled', label: 'Cancelled' },
];

export const JobsView: React.FC<JobsViewProps> = ({
  overview,
  blueprints,
  onInspect,
  onRefresh,
}) => {
  const [tab, setTab] = useState<'jobs' | 'threads'>('jobs');
  const [statusFilter, setStatusFilter] = useState<string>('all');
  const [repoFilter, setRepoFilter] = useState<string>('all');
  const [query, setQuery] = useState('');
  const [showSweep, setShowSweep] = useState(false);
  const [sweepRepos, setSweepRepos] = useState<string[]>([]);
  const [sweepBlueprint, setSweepBlueprint] = useState('');
  const [sweepPrompt, setSweepPrompt] = useState('');
  const [sweepBusy, setSweepBusy] = useState(false);
  const [sweepError, setSweepError] = useState<string | null>(null);

  const filteredJobs = useMemo(() => {
    const q = query.trim().toLowerCase();
    return overview.jobs.filter((j) => {
      if (statusFilter !== 'all' && j.status !== statusFilter) return false;
      if (repoFilter !== 'all' && j.repoId !== repoFilter && j.repoName !== repoFilter) return false;
      if (
        q &&
        !j.title.toLowerCase().includes(q) &&
        !j.repoName.toLowerCase().includes(q) &&
        !j.id.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [overview.jobs, statusFilter, repoFilter, query]);

  const filteredThreads = useMemo(() => {
    const q = query.trim().toLowerCase();
    return overview.threads.filter((t) => {
      const normalized = t.waitingForInput ? 'waiting_input' : t.status;
      if (statusFilter !== 'all') {
        if (
          statusFilter === 'running' &&
          !['running', 'starting', 'preparing', 'queued'].includes(t.status)
        )
          return false;
        else if (
          statusFilter === 'waiting_input' &&
          !t.waitingForInput &&
          t.status !== 'waiting'
        )
          return false;
        else if (statusFilter === 'succeeded' && t.status !== 'completed') return false;
        else if (
          statusFilter === 'failed' &&
          !['failed', 'interrupted', 'cancelled'].includes(t.status)
        )
          return false;
        else if (
          !['running', 'waiting_input', 'succeeded', 'failed'].includes(statusFilter) &&
          normalized !== statusFilter
        )
          return false;
      }
      if (repoFilter !== 'all' && t.projectId !== repoFilter) return false;
      if (
        q &&
        !t.title.toLowerCase().includes(q) &&
        !(t.projectName || '').toLowerCase().includes(q) &&
        !t.threadId.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [overview.threads, statusFilter, repoFilter, query]);

  const toggleSweepRepo = (id: string) => {
    setSweepRepos((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSweepSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (sweepRepos.length === 0 || !sweepPrompt.trim()) return;
    setSweepBusy(true);
    setSweepError(null);
    try {
      await api.sweepRepos({
        repoIds: sweepRepos,
        prompt: sweepPrompt.trim(),
        blueprintId: sweepBlueprint || null,
        worktreeBase: 'main',
      });
      setSweepPrompt('');
      setSweepRepos([]);
      setShowSweep(false);
      setTab('jobs');
      onRefresh();
    } catch (err) {
      setSweepError(err instanceof Error ? err.message : String(err));
    } finally {
      setSweepBusy(false);
    }
  };

  const hasActiveFilters = statusFilter !== 'all' || repoFilter !== 'all' || query.trim() !== '';

  const resetFilters = () => {
    setStatusFilter('all');
    setRepoFilter('all');
    setQuery('');
  };

  const handleRowKeyDown = (e: React.KeyboardEvent, action: () => void) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      action();
    }
  };

  return (
    <div className="space-y-4">
      {/* Section Header */}
      <div className="section-header">
        <div className="min-w-0">
          <h2 className="section-header__title">Jobs &amp; Live Threads</h2>
          <p className="section-header__desc">
            Inspect active factory pipelines, trigger multi-repo sweeps, and monitor T3 Code worker
            threads.
          </p>
        </div>
        <div className="section-header__actions">
          <button
            type="button"
            className={showSweep ? 'btn-primary' : 'btn-secondary'}
            onClick={() => setShowSweep((v) => !v)}
            aria-expanded={showSweep}
          >
            {showSweep ? <X size={13} /> : <Layers size={13} />}
            <span>{showSweep ? 'Close Sweep' : 'Multi-Repo Sweep'}</span>
          </button>
        </div>
      </div>

      {/* Inline Multi-Repo Sweep Panel */}
      {showSweep && (
        <form onSubmit={handleSweepSubmit} className="surface-elevated space-y-3.5 p-4 sm:p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="font-display m-0 text-sm font-semibold">
                Fan-Out Sweep Across Multiple Repositories
              </h3>
              <p className="mt-0.5 text-xs" style={{ color: 'var(--ink-secondary)' }}>
                Select target repositories to enqueue parallel worktree runs with a shared prompt.
              </p>
            </div>
            <span className="badge-mono">{sweepRepos.length} selected</span>
          </div>

          <div className="flex flex-wrap gap-1.5">
            {overview.repos.length === 0 ? (
              <span className="text-xs" style={{ color: 'var(--ink-muted)' }}>
                No registered repositories available for sweep.
              </span>
            ) : (
              overview.repos.map((r) => {
                const checked = sweepRepos.includes(r.id);
                return (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => toggleSweepRepo(r.id)}
                    aria-pressed={checked}
                    className={`badge-mono cursor-pointer transition-colors${checked ? ' badge-mono--accent' : ''}`}
                    style={{ padding: '4px 9px', fontSize: '12px' }}
                  >
                    {r.title}
                  </button>
                );
              })
            )}
          </div>

          <div className="grid gap-2.5 sm:grid-cols-[minmax(0,220px)_minmax(0,1fr)_auto]">
            <select
              className="select-field w-full"
              value={sweepBlueprint}
              onChange={(e) => setSweepBlueprint(e.target.value)}
              aria-label="Sweep blueprint"
            >
              <option value="">Direct run (no blueprint)</option>
              {blueprints.map((bp) => (
                <option key={bp.id} value={bp.id}>
                  {bp.name}
                </option>
              ))}
            </select>
            <input
              className="input-field min-w-0 w-full"
              value={sweepPrompt}
              onChange={(e) => setSweepPrompt(e.target.value)}
              placeholder="Instruction to execute across each selected repository…"
              aria-label="Sweep prompt"
            />
            <button
              type="submit"
              className="btn-primary shrink-0"
              disabled={sweepBusy || sweepRepos.length === 0 || !sweepPrompt.trim()}
              data-loading={sweepBusy ? 'true' : undefined}
            >
              {sweepBusy ? 'Dispatching…' : `Dispatch (${sweepRepos.length})`}
            </button>
          </div>

          {sweepError && (
            <div className="alert-banner alert-banner--error text-xs" role="alert">
              {sweepError}
            </div>
          )}
        </form>
      )}

      {/* Segmented Switch + Search & Repo Filters */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="segmented-control max-w-full" role="tablist" aria-label="Execution views">
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'jobs'}
            onClick={() => setTab('jobs')}
            className="segmented-control__item"
          >
            <span>Factory Jobs</span>
            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
              {overview.jobs.length}
            </span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'threads'}
            onClick={() => setTab('threads')}
            className="segmented-control__item"
          >
            <span>All T3 Threads</span>
            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
              {overview.counts.totalT3Threads}
            </span>
          </button>
        </div>

        <div className="flex w-full min-w-0 flex-wrap items-center gap-2 sm:w-auto sm:flex-initial sm:justify-end">
          <div className="relative min-w-0 flex-1 sm:w-60 sm:flex-none">
            <Search
              size={13}
              className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2"
              style={{ color: 'var(--ink-muted)' }}
              aria-hidden="true"
            />
            <input
              className="input-field w-full pl-8 pr-8"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Filter title, repo, ID…"
              aria-label="Filter jobs and threads"
            />
            {query && (
              <button
                type="button"
                onClick={() => setQuery('')}
                className="btn-ghost absolute right-1 top-1/2 -translate-y-1/2 p-1"
                style={{ minHeight: 24 }}
                aria-label="Clear filter"
              >
                <X size={12} />
              </button>
            )}
          </div>
          <select
            className="select-field min-w-0 max-w-full"
            value={repoFilter}
            onChange={(e) => setRepoFilter(e.target.value)}
            aria-label="Filter by repository"
          >
            <option value="all">All repos</option>
            {overview.repos.map((r) => (
              <option key={r.id} value={r.id}>
                {r.title}
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* Status Filter Chips */}
      <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Status filter">
        {STATUS_FILTERS.map((f) => {
          const active = statusFilter === f.id;
          return (
            <button
              key={f.id}
              type="button"
              onClick={() => setStatusFilter(f.id)}
              aria-pressed={active}
              className="rounded-full px-3 py-1 text-xs font-medium whitespace-nowrap transition-colors"
              style={{
                backgroundColor: active ? 'var(--accent-tint)' : 'var(--bg-surface)',
                color: active ? 'var(--accent)' : 'var(--ink-secondary)',
                border: active
                  ? '1px solid var(--accent-border)'
                  : '1px solid var(--border-hairline)',
                cursor: 'pointer',
              }}
            >
              {f.label}
            </button>
          );
        })}
        {hasActiveFilters && (
          <button type="button" className="btn-ghost text-xs" onClick={resetFilters}>
            Reset
          </button>
        )}
      </div>

      {/* Enterprise Data Table */}
      <div className="data-table-wrap">
        {tab === 'jobs' ? (
          <table className="data-table">
            <thead>
              <tr>
                <th>Status</th>
                <th>Job &amp; Repo</th>
                <th>Pipeline</th>
                <th>Branch / Model</th>
                <th>Source</th>
                <th className="text-right">Updated</th>
              </tr>
            </thead>
            <tbody>
              {filteredJobs.length === 0 ? (
                <tr>
                  <td colSpan={6}>
                    <div className="empty-state">
                      <span>No matching factory jobs.</span>
                      {hasActiveFilters && (
                        <button type="button" className="btn-secondary" onClick={resetFilters}>
                          Clear Filters
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ) : (
                filteredJobs.map((job) => (
                  <tr
                    key={job.id}
                    data-clickable="true"
                    tabIndex={0}
                    onClick={() => onInspect({ kind: 'job', job })}
                    onKeyDown={(e) => handleRowKeyDown(e, () => onInspect({ kind: 'job', job }))}
                  >
                    <td className="whitespace-nowrap">
                      <StatusPill status={job.status} compact />
                    </td>
                    <td className="min-w-[200px] max-w-[340px]">
                      <div
                        className="truncate font-medium"
                        style={{ color: 'var(--ink-primary)' }}
                        title={job.title}
                      >
                        {job.title}
                      </div>
                      <div
                        className="mt-1 flex flex-wrap items-center gap-1.5 text-xs"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        <span>{job.repoName}</span>
                        <span className="badge-mono">{job.id}</span>
                      </div>
                    </td>
                    <td className="whitespace-nowrap text-xs" style={{ color: 'var(--ink-secondary)' }}>
                      <div className="font-medium">{job.blueprintName || 'Direct'}</div>
                      <div
                        className="mt-0.5 font-mono-tabular text-[11px]"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        stage {job.currentStageIndex + 1}/{job.stages.length}
                      </div>
                    </td>
                    <td
                      className="max-w-[200px] font-mono-tabular text-xs"
                      style={{ color: 'var(--ink-secondary)' }}
                    >
                      {job.branch && (
                        <div className="inline-flex max-w-full items-center gap-1">
                          <GitBranch size={11} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                          <span className="truncate">{job.branch}</span>
                        </div>
                      )}
                      {job.model && (
                        <div
                          className="mt-0.5 truncate text-[11px]"
                          style={{ color: 'var(--ink-muted)' }}
                        >
                          {job.model}
                        </div>
                      )}
                      {!job.branch && !job.model && (
                        <span style={{ color: 'var(--ink-muted)' }}>—</span>
                      )}
                    </td>
                    <td className="whitespace-nowrap">
                      <span className="badge-mono">{job.source}</span>
                    </td>
                    <td
                      className="whitespace-nowrap text-right font-mono-tabular text-xs"
                      style={{ color: 'var(--ink-muted)' }}
                    >
                      <div>{formatRelativeTime(job.updatedAt)}</div>
                      {job.startedAt && (
                        <div className="mt-0.5 text-[11px]">
                          {formatDuration(job.startedAt, job.completedAt)}
                        </div>
                      )}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        ) : (
          <table className="data-table">
            <thead>
              <tr>
                <th>Status</th>
                <th>Thread &amp; Repo</th>
                <th>Provider / Model</th>
                <th>Source</th>
                <th className="text-right">Updated</th>
              </tr>
            </thead>
            <tbody>
              {filteredThreads.length === 0 ? (
                <tr>
                  <td colSpan={5}>
                    <div className="empty-state">
                      <span>No matching T3 Code threads.</span>
                      {hasActiveFilters && (
                        <button type="button" className="btn-secondary" onClick={resetFilters}>
                          Clear Filters
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ) : (
                filteredThreads.map((t) => (
                  <tr
                    key={t.threadId}
                    data-clickable="true"
                    tabIndex={0}
                    onClick={() => onInspect({ kind: 'thread', thread: t })}
                    onKeyDown={(e) =>
                      handleRowKeyDown(e, () => onInspect({ kind: 'thread', thread: t }))
                    }
                  >
                    <td className="whitespace-nowrap">
                      <StatusPill
                        status={t.waitingForInput ? 'waiting_input' : t.status}
                        compact
                      />
                    </td>
                    <td className="min-w-[200px] max-w-[360px]">
                      <div
                        className="truncate font-medium"
                        style={{ color: 'var(--ink-primary)' }}
                        title={t.title}
                      >
                        {t.title}
                      </div>
                      <div
                        className="mt-1 flex flex-wrap items-center gap-1.5 text-xs"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        <span>{t.projectName || t.projectId?.slice(0, 10) || 'Scratch'}</span>
                        <span className="badge-mono">{t.threadId.slice(0, 18)}</span>
                      </div>
                    </td>
                    <td
                      className="max-w-[200px] font-mono-tabular text-xs"
                      style={{ color: 'var(--ink-secondary)' }}
                    >
                      <div className="truncate">{t.model || 'default'}</div>
                      {t.providerInstanceId && (
                        <div
                          className="mt-0.5 truncate text-[11px]"
                          style={{ color: 'var(--ink-muted)' }}
                        >
                          {t.providerInstanceId}
                        </div>
                      )}
                    </td>
                    <td className="whitespace-nowrap">
                      <span className="badge-mono">
                        {t.creationSource || t.createdBy || 'user'}
                      </span>
                    </td>
                    <td
                      className="whitespace-nowrap text-right font-mono-tabular text-xs"
                      style={{ color: 'var(--ink-muted)' }}
                    >
                      {formatRelativeTime(t.updatedAt)}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
};
