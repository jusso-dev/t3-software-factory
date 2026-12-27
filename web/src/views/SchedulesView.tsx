import React, { useState } from 'react';
import { Check, Copy, Pause, Play, Plus, Trash2, Webhook, X } from 'lucide-react';
import { describeTrigger } from '@shared/cron';
import type { Blueprint, FactoryOverview, ScheduleTrigger, UnifiedSchedule } from '@shared/types';
import { StatusPill } from '../components/StatusPill';
import { api, formatRelativeTime } from '../lib/api';

interface SchedulesViewProps {
  overview: FactoryOverview;
  blueprints: Blueprint[];
  onRefresh: () => void;
}

const CRON_PRESETS: Array<{ label: string; expr: string }> = [
  { label: 'Weekday 07:00', expr: '0 7 * * 1-5' },
  { label: 'Hourly', expr: '0 * * * *' },
  { label: 'Daily 02:00', expr: '0 2 * * *' },
  { label: 'Every 4h', expr: '0 */4 * * *' },
  { label: 'Monday 09:00', expr: '0 9 * * 1' },
];

const TRIGGER_OPTIONS: Array<{
  type: ScheduleTrigger['type'];
  label: string;
  factoryOnly?: boolean;
}> = [
  { type: 'cron', label: 'Cron', factoryOnly: true },
  { type: 'fixed_time', label: 'Fixed Time' },
  { type: 'interval', label: 'Interval' },
  { type: 'once', label: 'One-Shot' },
  { type: 'webhook', label: 'Webhook' },
];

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
  const [rowBusyId, setRowBusyId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [newWebhookInfo, setNewWebhookInfo] = useState<{ url: string; secret: string } | null>(
    null,
  );
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const copyValue = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      window.setTimeout(() => {
        setCopiedKey((prev) => (prev === key ? null : prev));
      }, 2000);
    } catch {
      // Ignore clipboard failures
    }
  };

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
    setRowBusyId(s.id);
    try {
      await api.updateSchedule(s.id, s.backend, { enabled: !s.enabled });
      onRefresh();
    } finally {
      setRowBusyId(null);
    }
  };

  const handleTrigger = async (s: UnifiedSchedule) => {
    setRowBusyId(s.id);
    try {
      await api.triggerSchedule(s.id, s.backend);
      onRefresh();
    } finally {
      setRowBusyId(null);
    }
  };

  const handleDelete = async (s: UnifiedSchedule) => {
    setRowBusyId(s.id);
    try {
      await api.deleteSchedule(s.id, s.backend);
      onRefresh();
    } finally {
      setRowBusyId(null);
    }
  };

  const visibleTriggers = TRIGGER_OPTIONS.filter((t) => !(t.factoryOnly && backend === 't3'));

  return (
    <div className="space-y-4">
      {/* Section Header */}
      <div className="section-header">
        <div className="min-w-0">
          <h2 className="section-header__title">Schedules &amp; Webhook Triggers</h2>
          <p className="section-header__desc">
            Unified view of Factory cron pipelines, signed webhooks, and native T3 Code schedules.
          </p>
        </div>
        <div className="section-header__actions">
          <button
            type="button"
            className="btn-primary"
            onClick={() => setShowCreate((v) => !v)}
            aria-expanded={showCreate}
          >
            {showCreate ? <X size={14} /> : <Plus size={14} />}
            <span>{showCreate ? 'Close Builder' : 'New Schedule'}</span>
          </button>
        </div>
      </div>

      {/* One-time webhook secret callout after creating a webhook schedule */}
      {newWebhookInfo && (
        <div className="alert-banner alert-banner--ok flex-col items-stretch gap-2.5 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-semibold" style={{ color: 'var(--signal-ok)' }}>
              Webhook trigger created. Copy this HMAC signing secret now (displayed once):
            </span>
            <button
              type="button"
              className="btn-ghost text-xs"
              onClick={() => setNewWebhookInfo(null)}
            >
              Dismiss
            </button>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md px-3 py-2 surface">
            <span className="font-mono-tabular min-w-0 break-all">
              <span style={{ color: 'var(--ink-muted)' }}>URL: </span>
              {newWebhookInfo.url}
            </span>
            <button
              type="button"
              className="btn-secondary shrink-0"
              onClick={() => void copyValue('new-webhook-url', newWebhookInfo.url)}
            >
              {copiedKey === 'new-webhook-url' ? <Check size={12} /> : <Copy size={12} />}
              <span>{copiedKey === 'new-webhook-url' ? 'Copied' : 'Copy URL'}</span>
            </button>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md px-3 py-2 surface">
            <span className="font-mono-tabular min-w-0 break-all">
              <span style={{ color: 'var(--ink-muted)' }}>Secret: </span>
              {newWebhookInfo.secret}
            </span>
            <button
              type="button"
              className="btn-secondary shrink-0"
              onClick={() => void copyValue('new-webhook-secret', newWebhookInfo.secret)}
            >
              {copiedKey === 'new-webhook-secret' ? <Check size={12} /> : <Copy size={12} />}
              <span>{copiedKey === 'new-webhook-secret' ? 'Copied' : 'Copy Secret'}</span>
            </button>
          </div>
          <div style={{ color: 'var(--ink-secondary)' }}>
            Sign POST payloads with header{' '}
            <code className="badge-mono">X-Factory-Signature-256: sha256=&lt;hmac-hex&gt;</code>.
          </div>
        </div>
      )}

      {/* Collapsible Enterprise Schedule Builder */}
      {showCreate && (
        <form onSubmit={handleCreate} className="surface-elevated space-y-4 p-4 sm:p-5">
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div className="min-w-0">
              <label
                htmlFor="sched-title"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Schedule Name
              </label>
              <input
                id="sched-title"
                className="input-field w-full"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="Morning Dependabot & Test Sweep"
                required
              />
            </div>

            <div className="min-w-0">
              <label
                htmlFor="sched-repo"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Repository
              </label>
              {overview.repos.length > 0 ? (
                <select
                  id="sched-repo"
                  className="select-field w-full"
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
                  id="sched-repo"
                  className="input-field w-full font-mono-tabular"
                  value={customRepoPath}
                  onChange={(e) => setCustomRepoPath(e.target.value)}
                  placeholder="/abs/path/to/repo"
                />
              )}
            </div>

            <div className="min-w-0">
              <label
                htmlFor="sched-backend"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Scheduler Backend
              </label>
              <select
                id="sched-backend"
                className="select-field w-full"
                value={backend}
                onChange={(e) => {
                  const val = e.target.value as 'factory' | 't3';
                  setBackend(val);
                  if (val === 't3' && triggerType === 'cron') setTriggerType('fixed_time');
                }}
              >
                <option value="factory">Factory Scheduler (cron, blueprints, webhooks)</option>
                <option value="t3" disabled={!overview.connection.mcpConnected}>
                  T3 Native Scheduler{' '}
                  {!overview.connection.mcpConnected ? '(requires T3 MCP OAuth)' : ''}
                </option>
              </select>
            </div>
          </div>

          {/* Segmented Trigger Type Switcher */}
          <div className="space-y-1.5">
            <span className="block text-xs font-medium" style={{ color: 'var(--ink-secondary)' }}>
              Trigger Type
            </span>
            <div
              className="segmented-control max-w-full flex-wrap"
              role="radiogroup"
              aria-label="Trigger type"
            >
              {visibleTriggers.map((opt) => (
                <button
                  key={opt.type}
                  type="button"
                  role="radio"
                  aria-checked={triggerType === opt.type}
                  data-active={triggerType === opt.type}
                  onClick={() => setTriggerType(opt.type)}
                  className="segmented-control__item"
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="min-w-0">
              <label
                htmlFor="sched-trigger-val"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                {triggerType === 'cron'
                  ? '5-Field Cron Expression'
                  : triggerType === 'fixed_time'
                    ? 'Daily Run Time'
                    : triggerType === 'interval'
                      ? 'Interval (Minutes)'
                      : triggerType === 'once'
                        ? 'Run At Timestamp'
                        : 'Webhook Endpoint'}
              </label>
              {triggerType === 'cron' && (
                <input
                  id="sched-trigger-val"
                  className="input-field w-full font-mono-tabular"
                  value={cronExpr}
                  onChange={(e) => setCronExpr(e.target.value)}
                  placeholder="0 7 * * 1-5"
                />
              )}
              {triggerType === 'fixed_time' && (
                <input
                  id="sched-trigger-val"
                  type="time"
                  className="input-field w-full font-mono-tabular"
                  value={timeOfDay}
                  onChange={(e) => setTimeOfDay(e.target.value)}
                />
              )}
              {triggerType === 'interval' && (
                <input
                  id="sched-trigger-val"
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
                  id="sched-trigger-val"
                  type="datetime-local"
                  className="input-field w-full font-mono-tabular"
                  value={runAt}
                  onChange={(e) => setRunAt(e.target.value)}
                />
              )}
              {triggerType === 'webhook' && (
                <div
                  id="sched-trigger-val"
                  className="input-field flex items-center gap-2 text-xs"
                  style={{ color: 'var(--ink-muted)' }}
                >
                  <Webhook size={13} />
                  <span>Generates an HMAC-SHA256 signed POST endpoint</span>
                </div>
              )}
            </div>

            {backend === 'factory' && (
              <div className="min-w-0">
                <label
                  htmlFor="sched-blueprint"
                  className="mb-1 block text-xs font-medium"
                  style={{ color: 'var(--ink-secondary)' }}
                >
                  Blueprint Pipeline
                </label>
                <select
                  id="sched-blueprint"
                  className="select-field w-full"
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

          {/* Cron Presets */}
          {triggerType === 'cron' && (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs font-medium" style={{ color: 'var(--ink-muted)' }}>
                Presets:
              </span>
              {CRON_PRESETS.map((p) => {
                const selected = cronExpr.trim() === p.expr;
                return (
                  <button
                    key={p.expr}
                    type="button"
                    className={`badge-mono cursor-pointer transition-colors${selected ? ' badge-mono--accent' : ''}`}
                    style={{ padding: '3px 8px' }}
                    onClick={() => setCronExpr(p.expr)}
                  >
                    <span>{p.label}</span>
                    <span style={{ opacity: 0.75 }}>({p.expr})</span>
                  </button>
                );
              })}
            </div>
          )}

          <div>
            <label
              htmlFor="sched-prompt"
              className="mb-1 block text-xs font-medium"
              style={{ color: 'var(--ink-secondary)' }}
            >
              Scheduled Agent Prompt
            </label>
            <textarea
              id="sched-prompt"
              rows={3}
              className="input-field w-full"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="Run unit tests and inspect open Dependabot PRs; fix safe upgrades in a worktree branch and summarize findings."
              required
            />
          </div>

          {error && (
            <div className="alert-banner alert-banner--error text-xs" role="alert">
              {error}
            </div>
          )}

          <div className="flex flex-wrap justify-end gap-2">
            <button type="button" className="btn-secondary" onClick={() => setShowCreate(false)}>
              Cancel
            </button>
            <button
              type="submit"
              className="btn-primary"
              disabled={busy}
              data-loading={busy ? 'true' : undefined}
            >
              {busy ? 'Saving…' : 'Create Schedule'}
            </button>
          </div>
        </form>
      )}

      {/* Enterprise Schedules Table */}
      <div className="data-table-wrap">
        <table className="data-table">
          <thead>
            <tr>
              <th>State</th>
              <th>Schedule &amp; Repo</th>
              <th>Trigger</th>
              <th>Next Run</th>
              <th>Last Run</th>
              <th className="text-right">Actions</th>
            </tr>
          </thead>
          <tbody>
            {overview.schedules.length === 0 ? (
              <tr>
                <td colSpan={6}>
                  <div className="empty-state">
                    <span>
                      No schedules registered yet. Create a recurring cron, interval, fixed-time, or
                      webhook trigger.
                    </span>
                    {!showCreate && (
                      <button
                        type="button"
                        className="btn-secondary"
                        onClick={() => setShowCreate(true)}
                      >
                        <Plus size={13} />
                        <span>New Schedule</span>
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ) : (
              overview.schedules.map((s) => {
                const isBusy = rowBusyId === s.id;
                const urlCopyId = `webhook-url:${s.id}`;
                const copiedUrl = copiedKey === urlCopyId;
                return (
                  <tr key={`${s.backend}:${s.id}`}>
                    <td className="whitespace-nowrap">
                      <div className="flex flex-col items-start gap-1.5">
                        <StatusPill status={s.enabled ? 'healthy' : 'paused'} compact />
                        <span className="badge-mono uppercase">{s.backend}</span>
                      </div>
                    </td>
                    <td className="min-w-[210px] max-w-[360px]">
                      <div className="font-medium" style={{ color: 'var(--ink-primary)' }}>
                        {s.title}
                      </div>
                      <div
                        className="mt-1 flex flex-wrap items-center gap-1.5 text-xs"
                        style={{ color: 'var(--ink-secondary)' }}
                      >
                        <span>{s.repoName || 'Default'}</span>
                        {s.blueprintId && (
                          <span className="badge-mono badge-mono--accent">{s.blueprintId}</span>
                        )}
                      </div>
                      {s.webhookUrl && (
                        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                          <code
                            className="badge-mono max-w-[260px] truncate"
                            title={`POST ${s.webhookUrl}`}
                          >
                            POST {s.webhookUrl}
                          </code>
                          <button
                            type="button"
                            className="btn-ghost px-2 py-0.5 text-[11px]"
                            style={{ minHeight: 24 }}
                            onClick={() => void copyValue(urlCopyId, s.webhookUrl!)}
                            aria-label={`Copy webhook URL for ${s.title}`}
                          >
                            {copiedUrl ? <Check size={11} /> : <Copy size={11} />}
                            <span>{copiedUrl ? 'Copied' : 'Copy'}</span>
                          </button>
                        </div>
                      )}
                    </td>
                    <td
                      className="whitespace-nowrap font-mono-tabular text-xs"
                      style={{ color: 'var(--ink-secondary)' }}
                    >
                      {describeTrigger(s.trigger)}
                    </td>
                    <td
                      className="whitespace-nowrap font-mono-tabular text-xs"
                      style={{ color: 'var(--ink-secondary)' }}
                    >
                      {s.nextRunAt
                        ? formatRelativeTime(s.nextRunAt)
                        : s.trigger.type === 'webhook'
                          ? 'on webhook'
                          : 'n/a'}
                    </td>
                    <td className="whitespace-nowrap text-xs">
                      {s.lastRunStatus ? (
                        <StatusPill status={s.lastRunStatus} compact />
                      ) : (
                        <span style={{ color: 'var(--ink-muted)' }}>never</span>
                      )}
                      {s.lastRunAt && (
                        <div
                          className="mt-1 font-mono-tabular text-[11px]"
                          style={{ color: 'var(--ink-muted)' }}
                        >
                          {formatRelativeTime(s.lastRunAt)}
                        </div>
                      )}
                    </td>
                    <td className="whitespace-nowrap text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          className="btn-secondary"
                          disabled={isBusy}
                          onClick={() => void handleTrigger(s)}
                          title="Run schedule now"
                        >
                          <Play size={12} />
                          <span>Run</span>
                        </button>
                        <button
                          type="button"
                          className="btn-secondary btn-icon"
                          disabled={isBusy}
                          onClick={() => void handleToggle(s)}
                          title={s.enabled ? 'Pause schedule' : 'Resume schedule'}
                          aria-label={s.enabled ? `Pause ${s.title}` : `Resume ${s.title}`}
                        >
                          {s.enabled ? <Pause size={12} /> : <Play size={12} />}
                        </button>
                        <button
                          type="button"
                          className="btn-danger btn-icon"
                          disabled={isBusy}
                          onClick={() => void handleDelete(s)}
                          title="Delete schedule"
                          aria-label={`Delete ${s.title}`}
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
};
