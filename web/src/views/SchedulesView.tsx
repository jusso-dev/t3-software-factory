import React, { useState } from 'react';
import { Copy, Pause, Play, Plus, Trash2, Webhook, X } from 'lucide-react';
import { describeTrigger } from '@shared/cron';
import type { Blueprint, FactoryOverview, ScheduleTrigger, UnifiedSchedule } from '@shared/types';
import { StatusPill } from '../components/StatusPill';
import { api, formatRelativeTime } from '../lib/api';

interface SchedulesViewProps {
  overview: FactoryOverview;
  blueprints: Blueprint[];
  onRefresh: () => void;
}

export const SchedulesView: React.FC<SchedulesViewProps> = ({
  overview,
  blueprints,
  onRefresh,
}) => {
  const [showCreate, setShowCreate] = useState(false);
  const [backend, setBackend] = useState<'factory' | 't3'>('factory');
  const [title, setTitle] = useState('');
  const [repoId, setRepoId] = useState(overview.repos[0]?.id || '');
  const [customRepoPath, setCustomRepoPath] = useState('');
  const [blueprintId, setBlueprintId] = useState('');
  const [triggerType, setTriggerType] = useState<ScheduleTrigger['type']>('cron');
  const [cronExpr, setCronExpr] = useState('0 7 * * 1-5');
  const [everyMin, setEveryMin] = useState('60');
  const [timeOfDay, setTimeOfDay] = useState('07:15');
  const [runAt, setRunAt] = useState('');
  const [prompt, setPrompt] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [newWebhookInfo, setNewWebhookInfo] = useState<{ url: string; secret: string } | null>(null);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim() || !prompt.trim()) return;
    setBusy(true);
    setError(null);
    setNewWebhookInfo(null);
    try {
      let trigger: ScheduleTrigger;
      if (triggerType === 'cron') {
        trigger = { type: 'cron', expression: cronExpr.trim() };
      } else if (triggerType === 'interval') {
        trigger = { type: 'interval', everyMs: Math.max(1, Number(everyMin) || 60) * 60_000 };
      } else if (triggerType === 'fixed_time') {
        trigger = { type: 'fixed_time', timeOfDay };
      } else if (triggerType === 'once') {
        trigger = { type: 'once', runAt };
      } else {
        trigger = { type: 'webhook' };
      }

      const repoObj = overview.repos.find((r) => r.id === (repoId || overview.repos[0]?.id));
      const res = await api.createSchedule({
        backend,
        title: title.trim(),
        repoId: customRepoPath.trim() ? null : repoObj?.id || null,
        repoPath: customRepoPath.trim() || repoObj?.workspaceRoot || null,
        repoName: repoObj?.title || customRepoPath.trim() || 'Default',
        blueprintId: backend === 'factory' ? blueprintId || null : null,
        prompt: prompt.trim(),
        trigger,
        worktreeBase: 'main',
      });

      if (res.webhookSecret && res.schedule.webhookUrl) {
        setNewWebhookInfo({ url: res.schedule.webhookUrl, secret: res.webhookSecret });
      }
      setTitle('');
      setPrompt('');
      setShowCreate(false);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const handleToggle = async (s: UnifiedSchedule) => {
    await api.updateSchedule(s.id, s.backend, { enabled: !s.enabled });
    onRefresh();
  };

  const handleTrigger = async (s: UnifiedSchedule) => {
    await api.triggerSchedule(s.id, s.backend);
    onRefresh();
  };

  const handleDelete = async (s: UnifiedSchedule) => {
    await api.deleteSchedule(s.id, s.backend);
    onRefresh();
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold">Schedules & Webhook Triggers</h2>
          <p className="mt-0.5 text-xs" style={{ color: 'var(--ink-secondary)' }}>
            Unified view of Factory cron/blueprint schedules and native T3 Code schedules across repositories.
          </p>
        </div>
        <button type="button" className="btn-primary" onClick={() => setShowCreate((v) => !v)}>
          {showCreate ? <X size={14} /> : <Plus size={14} />}
          {showCreate ? 'Close Builder' : 'New Schedule'}
        </button>
      </div>

      {/* One-time webhook secret callout after creating webhook schedule */}
      {newWebhookInfo && (
        <div
          className="rounded-lg p-4 text-xs space-y-2"
          style={{
            backgroundColor: 'var(--signal-ok-bg)',
            border: '1px solid color-mix(in oklch, var(--signal-ok) 35%, transparent)',
          }}
        >
          <div className="font-semibold" style={{ color: 'var(--signal-ok)' }}>
            Webhook trigger created. Copy this HMAC signing secret now (shown once):
          </div>
          <div className="font-mono-tabular break-all">URL: {newWebhookInfo.url}</div>
          <div className="flex items-center gap-2 font-mono-tabular">
            <span>Secret: {newWebhookInfo.secret}</span>
            <button
              type="button"
              className="btn-secondary"
              onClick={() => void navigator.clipboard.writeText(newWebhookInfo.secret)}
            >
              <Copy size={11} /> Copy
            </button>
          </div>
          <div style={{ color: 'var(--ink-secondary)' }}>
            Send POST requests signed with header <code className="font-mono-tabular">X-Factory-Signature-256: sha256=&lt;hmac-hex&gt;</code>.
          </div>
        </div>
      )}

      {/* Inline Create Schedule Builder */}
      {showCreate && (
        <form onSubmit={handleCreate} className="surface rounded-lg p-4 space-y-3">
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
                Schedule Name
              </label>
              <input
                className="input-field w-full"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="Morning Dependabot & Test Sweep"
                required
              />
            </div>

            <div>
              <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
                Repository
              </label>
              {overview.repos.length > 0 ? (
                <select
                  className="input-field w-full"
                  value={repoId || overview.repos[0]?.id || ''}
                  onChange={(e) => setRepoId(e.target.value)}
                >
                  {overview.repos.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.title}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  className="input-field w-full font-mono-tabular"
                  value={customRepoPath}
                  onChange={(e) => setCustomRepoPath(e.target.value)}
                  placeholder="/abs/path/to/repo"
                />
              )}
            </div>

            <div>
              <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
                Scheduler Backend
              </label>
              <select
                className="input-field w-full"
                value={backend}
                onChange={(e) => {
                  const val = e.target.value as 'factory' | 't3';
                  setBackend(val);
                  if (val === 't3' && triggerType === 'cron') setTriggerType('fixed_time');
                }}
              >
                <option value="factory">Factory Scheduler (cron, blueprints, webhooks)</option>
                <option value="t3" disabled={!overview.connection.mcpConnected}>
                  T3 Native Scheduler {!overview.connection.mcpConnected ? '(requires T3 MCP OAuth)' : ''}
                </option>
              </select>
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
                Trigger Type
              </label>
              <select
                className="input-field w-full"
                value={triggerType}
                onChange={(e) => setTriggerType(e.target.value as ScheduleTrigger['type'])}
              >
                {backend === 'factory' && <option value="cron">5-field Cron Expression</option>}
                <option value="fixed_time">Daily Fixed Time</option>
                <option value="interval">Fixed Interval (minutes)</option>
                <option value="once">One-Shot Timestamp</option>
                <option value="webhook">Incoming Webhook</option>
              </select>
            </div>

            <div>
              <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
                Trigger Value
              </label>
              {triggerType === 'cron' && (
                <input
                  className="input-field w-full font-mono-tabular"
                  value={cronExpr}
                  onChange={(e) => setCronExpr(e.target.value)}
                  placeholder="0 7 * * 1-5"
                />
              )}
              {triggerType === 'fixed_time' && (
                <input
                  type="time"
                  className="input-field w-full font-mono-tabular"
                  value={timeOfDay}
                  onChange={(e) => setTimeOfDay(e.target.value)}
                />
              )}
              {triggerType === 'interval' && (
                <input
                  type="number"
                  min={1}
                  className="input-field w-full font-mono-tabular"
                  value={everyMin}
                  onChange={(e) => setEveryMin(e.target.value)}
                  placeholder="60"
                />
              )}
              {triggerType === 'once' && (
                <input
                  type="datetime-local"
                  className="input-field w-full font-mono-tabular"
                  value={runAt}
                  onChange={(e) => setRunAt(e.target.value)}
                />
              )}
              {triggerType === 'webhook' && (
                <div className="input-field flex items-center gap-2 text-xs" style={{ color: 'var(--ink-muted)' }}>
                  <Webhook size={13} /> Generates signed POST endpoint
                </div>
              )}
            </div>

            {backend === 'factory' && (
              <div>
                <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
                  Blueprint Pipeline
                </label>
                <select
                  className="input-field w-full"
                  value={blueprintId}
                  onChange={(e) => setBlueprintId(e.target.value)}
                >
                  <option value="">Single run (no blueprint)</option>
                  {blueprints.map((bp) => (
                    <option key={bp.id} value={bp.id}>
                      {bp.name}
                    </option>
                  ))}
                </select>
              </div>
            )}
          </div>

          {triggerType === 'cron' && (
            <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
              <span style={{ color: 'var(--ink-muted)' }}>Presets:</span>
              {[
                { label: 'Weekdays 07:00', expr: '0 7 * * 1-5' },
                { label: 'Daily 02:00', expr: '0 2 * * *' },
                { label: 'Every 4h', expr: '0 */4 * * *' },
                { label: 'Mondays 09:00', expr: '0 9 * * 1' },
              ].map((p) => (
                <button
                  key={p.expr}
                  type="button"
                  className="rounded px-2 py-0.5 font-mono-tabular"
                  style={{
                    backgroundColor: 'var(--bg-subtle)',
                    border: '1px solid var(--border-hairline)',
                    color: 'var(--ink-secondary)',
                    cursor: 'pointer',
                  }}
                  onClick={() => setCronExpr(p.expr)}
                >
                  {p.label} ({p.expr})
                </button>
              ))}
            </div>
          )}

          <div>
            <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
              Scheduled Agent Prompt
            </label>
            <textarea
              rows={3}
              className="input-field w-full"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="Run unit tests and check open Dependabot PRs; fix safe upgrades in a branch and summarize findings."
              required
            />
          </div>

          {error && (
            <div className="text-xs" style={{ color: 'var(--signal-err)' }}>
              {error}
            </div>
          )}

          <div className="flex justify-end gap-2">
            <button type="button" className="btn-secondary" onClick={() => setShowCreate(false)}>
              Cancel
            </button>
            <button type="submit" className="btn-primary" disabled={busy}>
              {busy ? 'Saving...' : 'Create Schedule'}
            </button>
          </div>
        </form>
      )}

      {/* Schedules Table */}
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
              <th className="px-4 py-2.5">State</th>
              <th className="px-4 py-2.5">Schedule & Repo</th>
              <th className="px-4 py-2.5">Trigger</th>
              <th className="px-4 py-2.5">Next Run</th>
              <th className="px-4 py-2.5">Last Run</th>
              <th className="px-4 py-2.5 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
            {overview.schedules.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-4 py-10 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
                  No schedules registered. Create a recurring cron, interval, fixed-time, or webhook trigger above.
                </td>
              </tr>
            ) : (
              overview.schedules.map((s) => (
                <tr key={`${s.backend}:${s.id}`} style={{ borderColor: 'var(--border-hairline)' }}>
                  <td className="px-4 py-3 align-top">
                    <StatusPill status={s.enabled ? 'healthy' : 'paused'} compact />
                    <div className="mt-1 font-mono-tabular text-[10.5px] uppercase" style={{ color: 'var(--ink-muted)' }}>
                      {s.backend}
                    </div>
                  </td>
                  <td className="px-4 py-3 align-top">
                    <div className="font-medium">{s.title}</div>
                    <div className="mt-0.5 text-xs" style={{ color: 'var(--ink-secondary)' }}>
                      {s.repoName || 'Default'}
                      {s.blueprintId ? ` · blueprint: ${s.blueprintId}` : ''}
                    </div>
                    {s.webhookUrl && (
                      <div className="mt-1 font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                        POST {s.webhookUrl}
                      </div>
                    )}
                  </td>
                  <td className="px-4 py-3 align-top font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                    {describeTrigger(s.trigger)}
                  </td>
                  <td className="px-4 py-3 align-top font-mono-tabular text-xs" style={{ color: 'var(--ink-secondary)' }}>
                    {s.nextRunAt ? formatRelativeTime(s.nextRunAt) : s.trigger.type === 'webhook' ? 'on webhook' : 'n/a'}
                  </td>
                  <td className="px-4 py-3 align-top text-xs">
                    {s.lastRunStatus ? (
                      <StatusPill status={s.lastRunStatus} compact />
                    ) : (
                      <span style={{ color: 'var(--ink-muted)' }}>never</span>
                    )}
                    {s.lastRunAt && (
                      <div className="mt-0.5 font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                        {formatRelativeTime(s.lastRunAt)}
                      </div>
                    )}
                  </td>
                  <td className="px-4 py-3 align-top text-right">
                    <div className="inline-flex items-center gap-1.5">
                      <button
                        type="button"
                        className="btn-secondary"
                        onClick={() => void handleTrigger(s)}
                        title="Run now"
                      >
                        <Play size={12} /> Run
                      </button>
                      <button
                        type="button"
                        className="btn-secondary"
                        onClick={() => void handleToggle(s)}
                        title={s.enabled ? 'Pause' : 'Resume'}
                      >
                        {s.enabled ? <Pause size={12} /> : <Play size={12} />}
                      </button>
                      <button
                        type="button"
                        className="btn-danger"
                        onClick={() => void handleDelete(s)}
                        title="Delete schedule"
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
};
