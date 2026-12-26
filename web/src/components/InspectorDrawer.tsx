import React, { useCallback, useEffect, useState } from 'react';
import {
  CheckCircle2,
  ExternalLink,
  GitBranch,
  RefreshCw,
  RotateCcw,
  Send,
  Square,
  X,
} from 'lucide-react';
import type { FactoryJob, T3ThreadDetail, T3ThreadSummary } from '@shared/types';
import { api, formatDuration, formatRelativeTime } from '../lib/api';
import { StatusPill } from './StatusPill';

export type InspectorTarget =
  | { kind: 'job'; job: FactoryJob }
  | { kind: 'thread'; thread: T3ThreadSummary };

interface InspectorDrawerProps {
  target: InspectorTarget | null;
  onClose: () => void;
  onRefresh: () => void;
}

export const InspectorDrawer: React.FC<InspectorDrawerProps> = ({
  target,
  onClose,
  onRefresh,
}) => {
  const [view, setView] = useState<'messages' | 'activity'>('messages');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [liveJob, setLiveJob] = useState<FactoryJob | null>(null);
  const [threadMeta, setThreadMeta] = useState<T3ThreadSummary | null>(null);
  const [messages, setMessages] = useState<T3ThreadDetail['messages']>([]);
  const [composer, setComposer] = useState('');
  const [sendMode, setSendMode] = useState<'auto' | 'steer' | 'queue'>('auto');
  const [busyAction, setBusyAction] = useState(false);

  const loadLogs = useCallback(async () => {
    if (!target) return;
    setLoading(true);
    setError(null);
    try {
      if (target.kind === 'job') {
        const res = await api.getJobLogs(target.job.id, view);
        setLiveJob(res.job);
        setThreadMeta(res.thread);
        setMessages(res.messages);
      } else {
        const res = await api.readThread(target.thread.threadId, view);
        setLiveJob(null);
        setThreadMeta(res.thread);
        setMessages(res.messages);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [target, view]);

  useEffect(() => {
    setMessages([]);
    setThreadMeta(null);
    setLiveJob(target?.kind === 'job' ? target.job : null);
    if (!target) return;
    void loadLogs();
    const timer = setInterval(() => {
      void loadLogs();
    }, 6000);
    return () => clearInterval(timer);
  }, [target, loadLogs]);

  if (!target) return null;

  const title = liveJob?.title || threadMeta?.title || (target.kind === 'thread' ? target.thread.title : '');
  const status = liveJob?.status || threadMeta?.status || (target.kind === 'thread' ? target.thread.status : 'queued');
  const threadId = liveJob?.threadId || threadMeta?.threadId || (target.kind === 'thread' ? target.thread.threadId : null);
  const threadLink = liveJob?.threadLink || threadMeta?.link || null;
  const branch = liveJob?.branch || threadMeta?.branch || null;
  const model = liveJob?.model || threadMeta?.model || null;
  const provider = liveJob?.providerInstanceId || threadMeta?.providerInstanceId || null;

  const handleSend = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!composer.trim()) return;
    setBusyAction(true);
    setError(null);
    try {
      if (liveJob) {
        await api.sendJobMessage(liveJob.id, composer.trim(), sendMode);
      } else if (threadId) {
        await api.sendThreadMessage(threadId, composer.trim(), sendMode);
      }
      setComposer('');
      await loadLogs();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyAction(false);
    }
  };

  const handleCancelOrInterrupt = async () => {
    setBusyAction(true);
    setError(null);
    try {
      if (liveJob) {
        await api.cancelJob(liveJob.id);
      } else if (threadId) {
        await api.interruptThread(threadId);
      }
      await loadLogs();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyAction(false);
    }
  };

  const handleSettle = async () => {
    if (!threadId) return;
    setBusyAction(true);
    setError(null);
    try {
      await api.organizeThread(threadId, 'settle');
      await loadLogs();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyAction(false);
    }
  };

  const handleRetry = async () => {
    if (!liveJob) return;
    setBusyAction(true);
    setError(null);
    try {
      await api.retryJob(liveJob.id);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyAction(false);
    }
  };

  const externalHref =
    threadLink && (threadLink.startsWith('http://') || threadLink.startsWith('https://'))
      ? threadLink
      : null;

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end"
      style={{ backgroundColor: 'color-mix(in oklch, var(--ink-primary) 26%, transparent)' }}
      onClick={onClose}
    >
      <aside
        className="flex h-full w-full max-w-2xl flex-col"
        style={{
          backgroundColor: 'var(--bg-surface)',
          borderLeft: '1px solid var(--border-hairline)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div
          className="flex items-start justify-between gap-3 px-5 py-4"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <StatusPill status={status} />
              <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                {liveJob ? liveJob.id : threadId?.slice(0, 18)}
              </span>
              {liveJob?.blueprintName && (
                <span
                  className="rounded px-1.5 py-0.5 text-[11px] font-medium"
                  style={{ backgroundColor: 'var(--bg-subtle)', color: 'var(--ink-secondary)' }}
                >
                  {liveJob.blueprintName}
                </span>
              )}
            </div>
            <h2 className="mt-1.5 truncate text-base font-semibold" style={{ color: 'var(--ink-primary)' }}>
              {title}
            </h2>
            <div
              className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs"
              style={{ color: 'var(--ink-secondary)' }}
            >
              <span>{liveJob?.repoName || threadMeta?.projectName || 'Repository'}</span>
              {branch && (
                <span className="inline-flex items-center gap-1 font-mono-tabular">
                  <GitBranch size={12} /> {branch}
                </span>
              )}
              {model && (
                <span className="font-mono-tabular">
                  {provider ? `${provider} / ` : ''}
                  {model}
                </span>
              )}
              {liveJob?.startedAt && (
                <span className="font-mono-tabular">
                  {formatDuration(liveJob.startedAt, liveJob.completedAt)}
                </span>
              )}
            </div>
          </div>

          <div className="flex items-center gap-1.5">
            {externalHref && (
              <a
                href={externalHref}
                target="_blank"
                rel="noreferrer"
                className="btn-secondary"
                title="Open in T3 Code"
              >
                <ExternalLink size={13} /> T3
              </a>
            )}
            <button type="button" className="btn-secondary" onClick={() => void loadLogs()}>
              <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
            </button>
            <button type="button" className="btn-secondary" onClick={onClose} aria-label="Close">
              <X size={14} />
            </button>
          </div>
        </div>

        {/* Multi-stage blueprint progress */}
        {liveJob && liveJob.stages.length > 1 && (
          <div
            className="px-5 py-3"
            style={{
              backgroundColor: 'var(--bg-subtle)',
              borderBottom: '1px solid var(--border-hairline)',
            }}
          >
            <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider" style={{ color: 'var(--ink-muted)' }}>
              Pipeline Stages ({liveJob.currentStageIndex + 1} / {liveJob.stages.length})
            </div>
            <div className="grid gap-2" style={{ gridTemplateColumns: `repeat(${liveJob.stages.length}, minmax(0, 1fr))` }}>
              {liveJob.stages.map((st) => (
                <div
                  key={st.stageId}
                  className="rounded-md px-2.5 py-2"
                  style={{
                    backgroundColor: 'var(--bg-surface)',
                    border:
                      st.stageIndex === liveJob.currentStageIndex
                        ? '1px solid var(--accent)'
                        : '1px solid var(--border-hairline)',
                  }}
                >
                  <div className="flex items-center justify-between gap-1">
                    <span className="truncate text-xs font-medium">{st.stageName}</span>
                    <StatusPill status={st.status} compact />
                  </div>
                  {st.startedAt && (
                    <div className="mt-1 font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                      {formatDuration(st.startedAt, st.completedAt)}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}

        {/* Controls toolbar */}
        <div
          className="flex flex-wrap items-center justify-between gap-2 px-5 py-2.5"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="inline-flex rounded-md p-0.5" style={{ backgroundColor: 'var(--bg-subtle)' }}>
            {(['messages', 'activity'] as const).map((tab) => (
              <button
                key={tab}
                type="button"
                onClick={() => setView(tab)}
                className="rounded px-2.5 py-1 text-xs font-medium capitalize"
                style={{
                  backgroundColor: view === tab ? 'var(--bg-surface)' : 'transparent',
                  color: view === tab ? 'var(--ink-primary)' : 'var(--ink-muted)',
                  border: view === tab ? '1px solid var(--border-hairline)' : '1px solid transparent',
                  cursor: 'pointer',
                }}
              >
                {tab}
              </button>
            ))}
          </div>

          <div className="flex items-center gap-1.5">
            {liveJob && (
              <button type="button" className="btn-secondary" disabled={busyAction} onClick={handleRetry}>
                <RotateCcw size={12} /> Retry
              </button>
            )}
            {threadId && (
              <button type="button" className="btn-secondary" disabled={busyAction} onClick={handleSettle}>
                <CheckCircle2 size={12} /> Settle
              </button>
            )}
            {['running', 'waiting_input', 'waiting', 'queued', 'dispatching'].includes(status) && (
              <button
                type="button"
                className="btn-danger"
                disabled={busyAction}
                onClick={handleCancelOrInterrupt}
              >
                <Square size={12} /> {liveJob ? 'Cancel' : 'Interrupt'}
              </button>
            )}
          </div>
        </div>

        {/* Error banner */}
        {(error || liveJob?.error) && (
          <div
            className="mx-5 mt-3 rounded-md px-3 py-2 text-xs"
            style={{
              backgroundColor: 'var(--signal-err-bg)',
              color: 'var(--signal-err)',
              border: '1px solid color-mix(in oklch, var(--signal-err) 30%, transparent)',
            }}
          >
            {error || liveJob?.error}
          </div>
        )}

        {/* Transcript stream */}
        <div className="flex-1 overflow-y-auto px-5 py-4 space-y-3">
          {messages.length === 0 ? (
            <div className="py-12 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
              {loading
                ? 'Reading live transcript from T3 Code...'
                : threadId
                  ? 'No messages recorded on this thread yet.'
                  : 'Queued for dispatch onto T3 Code.'}
            </div>
          ) : (
            messages.map((m, idx) => {
              const isUser = m.role === 'user';
              return (
                <div
                  key={m.id || idx}
                  className="rounded-md px-3.5 py-2.5"
                  style={{
                    backgroundColor: isUser ? 'var(--bg-subtle)' : 'var(--bg-surface)',
                    border: '1px solid var(--border-hairline)',
                  }}
                >
                  <div className="mb-1 flex items-center justify-between text-[11px]">
                    <span
                      className="font-mono-tabular font-semibold uppercase"
                      style={{ color: isUser ? 'var(--accent)' : 'var(--ink-secondary)' }}
                    >
                      {m.role}
                    </span>
                    {m.timestamp && (
                      <span className="font-mono-tabular" style={{ color: 'var(--ink-muted)' }}>
                        {formatRelativeTime(m.timestamp)}
                      </span>
                    )}
                  </div>
                  <pre
                    className="m-0 whitespace-pre-wrap break-words text-[12.5px] leading-relaxed"
                    style={{ fontFamily: 'var(--font-sans)', color: 'var(--ink-primary)' }}
                  >
                    {m.text || '(empty)'}
                  </pre>
                </div>
              );
            })
          )}
        </div>

        {/* Inline Steer / Reply Composer */}
        {threadId && (
          <form
            onSubmit={handleSend}
            className="flex flex-col gap-2 px-5 py-3.5"
            style={{
              backgroundColor: 'var(--bg-subtle)',
              borderTop: '1px solid var(--border-hairline)',
            }}
          >
            <div className="flex items-center justify-between text-xs">
              <span style={{ color: 'var(--ink-secondary)' }}>Send instruction or answer to agent</span>
              <div className="flex items-center gap-1">
                {(['auto', 'steer', 'queue'] as const).map((m) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setSendMode(m)}
                    className="rounded px-2 py-0.5 font-mono-tabular text-[11px]"
                    style={{
                      backgroundColor: sendMode === m ? 'var(--accent-tint)' : 'transparent',
                      color: sendMode === m ? 'var(--accent)' : 'var(--ink-muted)',
                      border: '1px solid var(--border-hairline)',
                      cursor: 'pointer',
                    }}
                  >
                    {m}
                  </button>
                ))}
              </div>
            </div>
            <div className="flex gap-2">
              <input
                className="input-field flex-1"
                value={composer}
                onChange={(e) => setComposer(e.target.value)}
                placeholder="Steer the running agent, answer a question, or queue the next step..."
              />
              <button type="submit" className="btn-primary" disabled={busyAction || !composer.trim()}>
                <Send size={13} /> Send
              </button>
            </div>
          </form>
        )}
      </aside>
    </div>
  );
};
