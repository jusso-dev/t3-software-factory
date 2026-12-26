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
        if (statusFilter === 'running' && !['running', 'starting', 'preparing', 'queued'].includes(t.status))
          return false;
        else if (statusFilter === 'waiting_input' && !t.waitingForInput && t.status !== 'waiting')
          return false;
        else if (statusFilter === 'succeeded' && t.status !== 'completed') return false;
        else if (statusFilter === 'failed' && !['failed', 'interrupted', 'cancelled'].includes(t.status))
          return false;
        else if (!['running', 'waiting_input', 'succeeded', 'failed'].includes(statusFilter) && normalized !== statusFilter)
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

  return (
    <div className="space-y-4">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex rounded-md p-0.5" style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}>
          <button
            type="button"
            onClick={() => setTab('jobs')}
            className="rounded px-3 py-1.5 text-xs font-semibold"
            style={{
              backgroundColor: tab === 'jobs' ? 'var(--bg-surface)' : 'transparent',
              color: tab === 'jobs' ? 'var(--ink-primary)' : 'var(--ink-muted)',
              cursor: 'pointer',
              border: 0,
            }}
          >
            Factory Jobs ({overview.jobs.length})
          </button>
          <button
            type="button"
            onClick={() => setTab('threads')}
            className="rounded px-3 py-1.5 text-xs font-semibold"
            style={{
              backgroundColor: tab === 'threads' ? 'var(--bg-surface)' : 'transparent',
              color: tab === 'threads' ? 'var(--ink-primary)' : 'var(--ink-muted)',
              cursor: 'pointer',
              border: 0,
            }}
          >
            All T3 Threads ({overview.counts.totalT3Threads})
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search
              size={13}
              className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2"
              style={{ color: 'var(--ink-muted)' }}
            />
            <input
              className="input-field pl-8"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Filter title, repo, ID..."
            />
          </div>
          <select
            className="input-field"
            value={repoFilter}
            onChange={(e) => setRepoFilter(e.target.value)}
          >
            <option value="all">All repos</option>
            {overview.repos.map((r) => (
              <option key={r.id} value={r.id}>
                {r.title}
              </option>
            ))}
          </select>
          <button
            type="button"
            className="btn-secondary"
            onClick={() => setShowSweep((v) => !v)}
          >
            <Layers size={13} /> Multi-Repo Sweep
          </button>
        </div>
      </div>

      {/* Inline Multi-Repo Sweep panel */}
      {showSweep && (
        <form onSubmit={handleSweepSubmit} className="surface rounded-lg p-4 space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold">Fan-Out Sweep Across Multiple Repositories</h3>
            <button type="button" className="btn-secondary" onClick={() => setShowSweep(false)}>
              <X size={13} />
            </button>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {overview.repos.map((r) => {
              const checked = sweepRepos.includes(r.id);
              return (
                <button
                  key={r.id}
                  type="button"
                  onClick={() => toggleSweepRepo(r.id)}
                  className="rounded px-2.5 py-1 text-xs font-medium"
                  style={{
                    backgroundColor: checked ? 'var(--accent-tint)' : 'var(--bg-subtle)',
                    color: checked ? 'var(--accent)' : 'var(--ink-secondary)',
                    border: checked ? '1px solid var(--accent)' : '1px solid var(--border-hairline)',
                    cursor: 'pointer',
                  }}
                >
                  {r.title}
                </button>
              );
            })}
          </div>
          <div className="grid gap-2 sm:grid-cols-[240px_1fr_auto]">
            <select
              className="input-field"
              value={sweepBlueprint}
              onChange={(e) => setSweepBlueprint(e.target.value)}
            >
              <option value="">Direct run (no blueprint)</option>
              {blueprints.map((bp) => (
                <option key={bp.id} value={bp.id}>
                  {bp.name}
                </option>
              ))}
            </select>
            <input
              className="input-field"
              value={sweepPrompt}
              onChange={(e) => setSweepPrompt(e.target.value)}
              placeholder="Instruction to execute across each selected repository..."
            />
            <button
              type="submit"
              className="btn-primary"
              disabled={sweepBusy || sweepRepos.length === 0 || !sweepPrompt.trim()}
            >
              Dispatch ({sweepRepos.length})
            </button>
          </div>
          {sweepError && (
            <div className="text-xs" style={{ color: 'var(--signal-err)' }}>
              {sweepError}
            </div>
          )}
        </form>
      )}

      {/* Status filter pills */}
      <div className="flex flex-wrap items-center gap-1.5">
        {['all', 'running', 'queued', 'waiting_input', 'succeeded', 'failed', 'cancelled'].map((s) => (
          <button
            key={s}
            type="button"
            onClick={() => setStatusFilter(s)}
            className="rounded-full px-3 py-1 text-xs font-medium capitalize"
            style={{
              backgroundColor: statusFilter === s ? 'var(--ink-primary)' : 'var(--bg-surface)',
              color: statusFilter === s ? 'var(--bg-surface)' : 'var(--ink-secondary)',
              border: '1px solid var(--border-hairline)',
              cursor: 'pointer',
            }}
          >
            {s.replace('_', ' ')}
          </button>
        ))}
      </div>

      {/* Table */}
      <div className="surface overflow-x-auto rounded-lg">
        {tab === 'jobs' ? (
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
                <th className="px-4 py-2.5">Status</th>
                <th className="px-4 py-2.5">Job & Repo</th>
                <th className="px-4 py-2.5">Pipeline</th>
                <th className="px-4 py-2.5">Branch / Model</th>
                <th className="px-4 py-2.5">Source</th>
                <th className="px-4 py-2.5 text-right">Updated</th>
              </tr>
            </thead>
            <tbody className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {filteredJobs.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-4 py-10 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
                    No matching factory jobs.
                  </td>
                </tr>
              ) : (
                filteredJobs.map((job) => (
                  <tr
                    key={job.id}
                    onClick={() => onInspect({ kind: 'job', job })}
                    className="cursor-pointer transition-colors hover:bg-black/[0.025]"
                    style={{ borderColor: 'var(--border-hairline)' }}
                  >
                    <td className="px-4 py-3 align-top">
                      <StatusPill status={job.status} compact />
                    </td>
                    <td className="px-4 py-3 align-top">
                      <div className="font-medium" style={{ color: 'var(--ink-primary)' }}>
                        {job.title}
                      </div>
                      <div className="mt-0.5 flex items-center gap-2 text-xs" style={{ color: 'var(--ink-muted)' }}>
                        <span>{job.repoName}</span>
                        <span className="font-mono-tabular">{job.id}</span>
                      </div>
                    </td>
                    <td className="px-4 py-3 align-top text-xs" style={{ color: 'var(--ink-secondary)' }}>
                      <div>{job.blueprintName || 'Direct'}</div>
                      <div className="font-mono-tabular" style={{ color: 'var(--ink-muted)' }}>
                        stage {job.currentStageIndex + 1}/{job.stages.length}
                      </div>
                    </td>
                    <td className="px-4 py-3 align-top font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                      {job.branch && (
                        <div className="inline-flex items-center gap-1">
                          <GitBranch size={11} /> {job.branch}
                        </div>
                      )}
                      {job.model && <div style={{ color: 'var(--ink-muted)' }}>{job.model}</div>}
                    </td>
                    <td className="px-4 py-3 align-top font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                      {job.source}
                    </td>
                    <td className="px-4 py-3 align-top text-right font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                      <div>{formatRelativeTime(job.updatedAt)}</div>
                      {job.startedAt && <div>{formatDuration(job.startedAt, job.completedAt)}</div>}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        ) : (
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
                <th className="px-4 py-2.5">Status</th>
                <th className="px-4 py-2.5">Thread & Repo</th>
                <th className="px-4 py-2.5">Provider / Model</th>
                <th className="px-4 py-2.5">Source</th>
                <th className="px-4 py-2.5 text-right">Updated</th>
              </tr>
            </thead>
            <tbody className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {filteredThreads.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-10 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
                    No matching T3 Code threads.
                  </td>
                </tr>
              ) : (
                filteredThreads.map((t) => (
                  <tr
                    key={t.threadId}
                    onClick={() => onInspect({ kind: 'thread', thread: t })}
                    className="cursor-pointer transition-colors hover:bg-black/[0.025]"
                    style={{ borderColor: 'var(--border-hairline)' }}
                  >
                    <td className="px-4 py-3 align-top">
                      <StatusPill status={t.waitingForInput ? 'waiting_input' : t.status} compact />
                    </td>
                    <td className="px-4 py-3 align-top">
                      <div className="font-medium">{t.title}</div>
                      <div className="mt-0.5 flex items-center gap-2 text-xs" style={{ color: 'var(--ink-muted)' }}>
                        <span>{t.projectName || t.projectId?.slice(0, 10) || 'Scratch'}</span>
                        <span className="font-mono-tabular">{t.threadId.slice(0, 18)}</span>
                      </div>
                    </td>
                    <td className="px-4 py-3 align-top font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                      <div>{t.model || 'default'}</div>
                      <div style={{ color: 'var(--ink-muted)' }}>{t.providerInstanceId || ''}</div>
                    </td>
                    <td className="px-4 py-3 align-top font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                      {t.creationSource || t.createdBy || 'user'}
                    </td>
                    <td className="px-4 py-3 align-top text-right font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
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
