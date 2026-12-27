import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Cpu,
  ExternalLink,
  FolderGit2,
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

interface TextSegment {
  kind: 'text' | 'code';
  content: string;
  lang?: string;
}

function parseTranscriptSegments(text: string): TextSegment[] {
  if (!text) return [{ kind: 'text', content: '(empty)' }];
  const fenceRegex = /```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g;
  const segments: TextSegment[] = [];
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = fenceRegex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      const preceding = text.slice(lastIndex, match.index).trimEnd();
      if (preceding) segments.push({ kind: 'text', content: preceding });
    }
    segments.push({
      kind: 'code',
      lang: match[1] || undefined,
      content: match[2].replace(/\n$/, ''),
    });
    lastIndex = fenceRegex.lastIndex;
  }

  if (lastIndex < text.length) {
    const tail = text.slice(lastIndex).trimStart();
    if (tail) segments.push({ kind: 'text', content: tail });
  }

  return segments.length > 0 ? segments : [{ kind: 'text', content: text }];
}

export const InspectorDrawer: React.FC<InspectorDrawerProps> = ({
  target,
  onClose,
  onRefresh,
}) => {
  const [view, setView] = useState<'messages' | 'activity'>('messages');
  const [loading, setLoading] = useState(false);
  const [spinning, setSpinning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [liveJob, setLiveJob] = useState<FactoryJob | null>(null);
  const [threadMeta, setThreadMeta] = useState<T3ThreadSummary | null>(null);
  const [messages, setMessages] = useState<T3ThreadDetail['messages']>([]);
  const [composer, setComposer] = useState('');
  const [sendMode, setSendMode] = useState<'auto' | 'steer' | 'queue'>('auto');
  const [busyAction, setBusyAction] = useState(false);
  const [copiedId, setCopiedId] = useState(false);

  const panelRef = useRef<HTMLElement | null>(null);
  const previousFocusRef = useRef<HTMLElement | null>(null);

  const loadLogs = useCallback(
    async (manual = false) => {
      if (!target) return;
      const started = Date.now();
      setLoading(true);
      if (manual) setSpinning(true);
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
        if (manual) {
          const elapsed = Date.now() - started;
          const remaining = Math.max(0, 350 - elapsed);
          window.setTimeout(() => setSpinning(false), remaining);
        }
      }
    },
    [target, view],
  );

  useEffect(() => {
    setMessages([]);
    setThreadMeta(null);
    setLiveJob(target?.kind === 'job' ? target.job : null);
    setCopiedId(false);
    if (!target) return;
    void loadLogs(false);
    const timer = setInterval(() => {
      void loadLogs(false);
    }, 6000);
    return () => clearInterval(timer);
  }, [target, loadLogs]);

  // Escape key close + focus management (restore trigger focus on unmount)
  useEffect(() => {
    if (!target) return;
    previousFocusRef.current = document.activeElement as HTMLElement | null;
    panelRef.current?.focus({ preventScroll: true });

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      previousFocusRef.current?.focus?.({ preventScroll: true });
    };
  }, [target, onClose]);

  if (!target) return null;

  const title =
    liveJob?.title ||
    threadMeta?.title ||
    (target.kind === 'thread' ? target.thread.title : 'Inspect Run');
  const status =
    liveJob?.status ||
    threadMeta?.status ||
    (target.kind === 'thread' ? target.thread.status : 'queued');
  const threadId =
    liveJob?.threadId ||
    threadMeta?.threadId ||
    (target.kind === 'thread' ? target.thread.threadId : null);
  const threadLink = liveJob?.threadLink || threadMeta?.link || null;
  const branch = liveJob?.branch || threadMeta?.branch || null;
  const model = liveJob?.model || threadMeta?.model || null;
  const provider = liveJob?.providerInstanceId || threadMeta?.providerInstanceId || null;
  const repoLabel = liveJob?.repoName || threadMeta?.projectName || 'Repository';
  const displayId = liveJob ? liveJob.id : threadId || '';
  const durationLabel = liveJob?.startedAt
    ? formatDuration(liveJob.startedAt, liveJob.completedAt)
    : null;

  const handleCopyId = async () => {
    if (!displayId) return;
    try {
      await navigator.clipboard.writeText(displayId);
      setCopiedId(true);
      window.setTimeout(() => setCopiedId(false), 2000);
    } catch {
      // Ignore clipboard failures
    }
  };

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
      await loadLogs(false);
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
      await loadLogs(false);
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
      await loadLogs(false);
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

  const isActiveRun = ['running', 'waiting_input', 'waiting', 'queued', 'dispatching'].includes(
    status,
  );

  return (
    <div
      className="drawer-backdrop flex justify-end"
      onClick={onClose}
      role="presentation"
    >
      <aside
        ref={panelRef}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className="drawer-panel flex h-full w-full flex-col sm:max-w-[680px]"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Structured Header */}
        <div
          className="px-5 py-4"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <StatusPill status={status} />
                {displayId && (
                  <button
                    type="button"
                    onClick={() => void handleCopyId()}
                    className="badge-mono cursor-pointer transition-colors"
                    title="Copy identifier"
                    aria-label="Copy identifier"
                  >
                    <span>{displayId.length > 22 ? `${displayId.slice(0, 20)}…` : displayId}</span>
                    {copiedId ? <Check size={11} /> : <Copy size={11} />}
                  </button>
                )}
                {liveJob?.blueprintName && (
                  <span className="badge-mono badge-mono--accent">{liveJob.blueprintName}</span>
                )}
              </div>

              <h2
                className="font-display mt-2 text-base font-semibold leading-snug"
                style={{ color: 'var(--ink-primary)' }}
              >
                {title}
              </h2>
            </div>

            <div className="flex shrink-0 items-center gap-1.5">
              {externalHref && (
                <a
                  href={externalHref}
                  target="_blank"
                  rel="noreferrer"
                  className="btn-secondary"
                  title="Open in T3 Code"
                >
                  <ExternalLink size={13} />
                  <span>T3</span>
                </a>
              )}
              <button
                type="button"
                className="btn-secondary btn-icon"
                onClick={() => void loadLogs(true)}
                title="Refresh transcript"
                aria-label="Refresh transcript"
              >
                <RefreshCw size={13} className={spinning ? 'animate-spin' : ''} />
              </button>
              <button
                type="button"
                className="btn-secondary btn-icon"
                onClick={onClose}
                title="Close inspector (Esc)"
                aria-label="Close inspector"
              >
                <X size={14} />
              </button>
            </div>
          </div>

          {/* Structured Metadata Strip */}
          <div
            className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1.5 rounded-md px-3 py-2 text-xs"
            style={{
              backgroundColor: 'var(--bg-subtle)',
              border: '1px solid var(--border-hairline)',
              color: 'var(--ink-secondary)',
            }}
          >
            <span className="inline-flex min-w-0 items-center gap-1.5 font-medium">
              <FolderGit2 size={13} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
              <span className="truncate">{repoLabel}</span>
            </span>
            {branch && (
              <span className="inline-flex min-w-0 items-center gap-1 font-mono-tabular">
                <GitBranch size={12} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                <span className="truncate">{branch}</span>
              </span>
            )}
            {model && (
              <span className="inline-flex min-w-0 items-center gap-1 font-mono-tabular">
                <Cpu size={12} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                <span className="truncate">
                  {provider ? `${provider} / ` : ''}
                  {model}
                </span>
              </span>
            )}
            {durationLabel && (
              <span className="inline-flex items-center gap-1 font-mono-tabular">
                <Clock size={12} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
                <span>{durationLabel}</span>
              </span>
            )}
          </div>
        </div>

        {/* Multi-stage Blueprint Progress */}
        {liveJob && liveJob.stages.length > 1 && (
          <div
            className="px-5 py-3"
            style={{
              backgroundColor: 'var(--bg-subtle)',
              borderBottom: '1px solid var(--border-hairline)',
            }}
          >
            <div className="mb-2 flex items-center justify-between text-[11px] font-semibold uppercase tracking-wider">
              <span style={{ color: 'var(--ink-muted)' }}>Pipeline Stages</span>
              <span className="font-mono-tabular" style={{ color: 'var(--ink-secondary)' }}>
                {liveJob.currentStageIndex + 1} / {liveJob.stages.length}
              </span>
            </div>
            <div
              className="grid gap-2"
              style={{
                gridTemplateColumns: `repeat(${Math.min(liveJob.stages.length, 4)}, minmax(0, 1fr))`,
              }}
            >
              {liveJob.stages.map((st) => {
                const isCurrent = st.stageIndex === liveJob.currentStageIndex;
                return (
                  <div
                    key={st.stageId}
                    className="min-w-0 rounded-md px-2.5 py-2"
                    style={{
                      backgroundColor: 'var(--bg-surface)',
                      border: isCurrent
                        ? '1px solid var(--accent)'
                        : '1px solid var(--border-hairline)',
                    }}
                  >
                    <div className="flex items-center justify-between gap-1.5">
                      <span
                        className="truncate text-xs font-medium"
                        style={{ color: isCurrent ? 'var(--accent)' : 'var(--ink-primary)' }}
                      >
                        {st.stageName}
                      </span>
                      <StatusPill status={st.status} compact />
                    </div>
                    {st.startedAt && (
                      <div
                        className="mt-1 font-mono-tabular text-[11px]"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        {formatDuration(st.startedAt, st.completedAt)}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        )}

        {/* Controls Toolbar — Segmented Tabs + Operational Actions */}
        <div
          className="flex flex-wrap items-center justify-between gap-2 px-5 py-2.5"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="segmented-control" role="tablist" aria-label="Transcript view">
            {(['messages', 'activity'] as const).map((tab) => (
              <button
                key={tab}
                type="button"
                role="tab"
                aria-selected={view === tab}
                onClick={() => setView(tab)}
                className="segmented-control__item capitalize"
              >
                {tab}
              </button>
            ))}
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {liveJob && (
              <button
                type="button"
                className="btn-secondary"
                disabled={busyAction}
                onClick={handleRetry}
              >
                <RotateCcw size={12} />
                <span>Retry</span>
              </button>
            )}
            {threadId && (
              <button
                type="button"
                className="btn-secondary"
                disabled={busyAction}
                onClick={handleSettle}
              >
                <CheckCircle2 size={12} />
                <span>Settle</span>
              </button>
            )}
            {isActiveRun && (
              <button
                type="button"
                className="btn-danger"
                disabled={busyAction}
                onClick={handleCancelOrInterrupt}
              >
                <Square size={12} />
                <span>{liveJob ? 'Cancel' : 'Interrupt'}</span>
              </button>
            )}
          </div>
        </div>

        {/* Error Banner */}
        {(error || liveJob?.error) && (
          <div className="px-5 pt-3">
            <div className="alert-banner alert-banner--error text-xs" role="alert">
              {error || liveJob?.error}
            </div>
          </div>
        )}

        {/* Transcript Stream */}
        <div
          className="flex-1 space-y-3 overflow-y-auto px-5 py-4"
          style={{ backgroundColor: 'var(--bg-ground)' }}
        >
          {messages.length === 0 ? (
            <div className="empty-state surface">
              <span>
                {loading
                  ? 'Reading live transcript from T3 Code…'
                  : threadId
                    ? 'No messages recorded on this thread yet.'
                    : 'Queued for dispatch onto T3 Code.'}
              </span>
            </div>
          ) : (
            messages.map((m, idx) => {
              const isUser = m.role === 'user';
              const isAssistant = m.role === 'assistant';
              const segments = parseTranscriptSegments(m.text);

              return (
                <article
                  key={m.id || idx}
                  className="surface-elevated overflow-hidden px-4 py-3"
                  style={{
                    backgroundColor: isUser ? 'var(--bg-subtle)' : 'var(--bg-surface)',
                    borderColor: isUser ? 'var(--accent-border)' : 'var(--border-hairline)',
                  }}
                >
                  <div className="mb-2 flex items-center justify-between gap-2">
                    <span
                      className={`badge-mono uppercase${isUser ? ' badge-mono--accent' : ''}`}
                      style={
                        !isUser && !isAssistant
                          ? { color: 'var(--ink-muted)' }
                          : undefined
                      }
                    >
                      {m.role}
                    </span>
                    {m.timestamp && (
                      <span
                        className="font-mono-tabular text-[11px]"
                        style={{ color: 'var(--ink-muted)' }}
                      >
                        {formatRelativeTime(m.timestamp)}
                      </span>
                    )}
                  </div>

                  <div className="space-y-2">
                    {segments.map((seg, sIdx) =>
                      seg.kind === 'code' ? (
                        <div key={sIdx} className="space-y-1">
                          {seg.lang && (
                            <div
                              className="font-mono-tabular text-[10.5px] uppercase tracking-wider"
                              style={{ color: 'var(--ink-muted)' }}
                            >
                              {seg.lang}
                            </div>
                          )}
                          <pre className="code-block whitespace-pre-wrap break-words">
                            {seg.content}
                          </pre>
                        </div>
                      ) : (
                        <pre
                          key={sIdx}
                          className="m-0 whitespace-pre-wrap break-words text-[13px] leading-relaxed"
                          style={{
                            fontFamily: 'var(--font-body)',
                            color: 'var(--ink-primary)',
                            overflowWrap: 'anywhere',
                          }}
                        >
                          {seg.content}
                        </pre>
                      ),
                    )}
                  </div>
                </article>
              );
            })
          )}
        </div>

        {/* Docked Steer / Reply / Queue Composer */}
        {threadId && (
          <form
            onSubmit={handleSend}
            className="flex flex-col gap-2.5 px-5 py-3.5"
            style={{
              backgroundColor: 'var(--bg-surface)',
              borderTop: '1px solid var(--border-hairline)',
              paddingBottom: 'max(0.875rem, env(safe-area-inset-bottom))',
            }}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label
                htmlFor="inspector-composer"
                className="text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Send instruction or reply
              </label>
              <div className="segmented-control" role="radiogroup" aria-label="Delivery mode">
                {(['auto', 'steer', 'queue'] as const).map((m) => (
                  <button
                    key={m}
                    type="button"
                    role="radio"
                    aria-checked={sendMode === m}
                    data-active={sendMode === m}
                    onClick={() => setSendMode(m)}
                    className="segmented-control__item font-mono-tabular text-[11px]"
                    style={{ padding: '3px 8px' }}
                  >
                    {m}
                  </button>
                ))}
              </div>
            </div>
            <div className="flex items-center gap-2">
              <input
                id="inspector-composer"
                className="input-field min-w-0 flex-1"
                value={composer}
                onChange={(e) => setComposer(e.target.value)}
                placeholder="Steer the active worker, answer a prompt, or queue a follow-up…"
              />
              <button
                type="submit"
                className="btn-primary shrink-0"
                disabled={busyAction || !composer.trim()}
                data-loading={busyAction ? 'true' : undefined}
              >
                <Send size={13} />
                <span>Send</span>
              </button>
            </div>
          </form>
        )}
      </aside>
    </div>
  );
};
