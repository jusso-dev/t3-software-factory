import type {
  Blueprint,
  BlueprintStage,
  FactoryApiKeySummary,
  FactoryConfigSummary,
  FactoryJob,
  FactoryOverview,
  LinkedEnvironmentSummary,
  ProviderCapabilitySummary,
  RepoSummary,
  ScheduleTrigger,
  T3ThreadDetail,
  UnifiedSchedule,
  WorkflowRunSummary,
} from '@shared/types';

const TOKEN_STORAGE_KEY = 't3_factory_api_token';
const tokenListeners = new Set<() => void>();

export function getStoredToken(): string {
  try {
    return (localStorage.getItem(TOKEN_STORAGE_KEY) || '').trim();
  } catch {
    return '';
  }
}

export function setStoredToken(token: string): void {
  const normalized = token.trim();
  try {
    if (normalized) {
      localStorage.setItem(TOKEN_STORAGE_KEY, normalized);
    } else {
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Ignore storage failures
  }
  for (const listener of tokenListeners) {
    try {
      listener();
    } catch {
      // Ignore subscriber errors
    }
  }
}

export function onStoredTokenChange(listener: () => void): () => void {
  tokenListeners.add(listener);
  const handleStorage = (event: StorageEvent) => {
    if (event.key === null || event.key === TOKEN_STORAGE_KEY) {
      listener();
    }
  };
  if (typeof window !== 'undefined') {
    window.addEventListener('storage', handleStorage);
  }
  return () => {
    tokenListeners.delete(listener);
    if (typeof window !== 'undefined') {
      window.removeEventListener('storage', handleStorage);
    }
  };
}

export interface SSEFrame {
  event: string;
  data: string;
  id?: string;
}

export interface SSEParser {
  feed(chunk: string): void;
  flush(): void;
}

export function createSSEParser(onFrame: (frame: SSEFrame) => void): SSEParser {
  let buffer = '';
  let eventName = '';
  let dataLines: string[] = [];
  let lastEventId: string | undefined;

  const dispatch = () => {
    if (dataLines.length === 0) {
      eventName = '';
      return;
    }
    const frame: SSEFrame = {
      event: eventName || 'message',
      data: dataLines.join('\n'),
      ...(lastEventId !== undefined ? { id: lastEventId } : {}),
    };
    eventName = '';
    dataLines = [];
    onFrame(frame);
  };

  const processLine = (line: string) => {
    if (line === '') {
      dispatch();
      return;
    }
    if (line.startsWith(':')) {
      return;
    }

    const colonIdx = line.indexOf(':');
    let field: string;
    let value: string;
    if (colonIdx === -1) {
      field = line;
      value = '';
    } else {
      field = line.slice(0, colonIdx);
      value = line.slice(colonIdx + 1);
      if (value.startsWith(' ')) {
        value = value.slice(1);
      }
    }

    switch (field) {
      case 'event':
        eventName = value;
        break;
      case 'data':
        dataLines.push(value);
        break;
      case 'id':
        if (!value.includes('\0')) {
          lastEventId = value;
        }
        break;
      default:
        break;
    }
  };

  const drain = (isFlush: boolean) => {
    let pos = 0;
    while (pos < buffer.length) {
      let nlIdx = -1;
      let sepLen = 1;
      for (let i = pos; i < buffer.length; i++) {
        const ch = buffer.charCodeAt(i);
        if (ch === 10 /* \n */) {
          nlIdx = i;
          sepLen = 1;
          break;
        }
        if (ch === 13 /* \r */) {
          if (i + 1 === buffer.length && !isFlush) {
            // Defer trailing CR until next chunk so CRLF pairs split across chunks stay intact
            nlIdx = -1;
            break;
          }
          nlIdx = i;
          sepLen = i + 1 < buffer.length && buffer.charCodeAt(i + 1) === 10 ? 2 : 1;
          break;
        }
      }
      if (nlIdx === -1) {
        break;
      }
      const line = buffer.slice(pos, nlIdx);
      pos = nlIdx + sepLen;
      processLine(line);
    }
    buffer = buffer.slice(pos);
  };

  return {
    feed(chunk: string) {
      if (!chunk) return;
      buffer += chunk;
      drain(false);
    },
    flush() {
      if (buffer.length > 0) {
        drain(true);
      }
      buffer = '';
      eventName = '';
      dataLines = [];
    },
  };
}

export interface EventStreamHandlers {
  onFrame: (frame: SSEFrame) => void;
  onDisconnected?: () => void;
  url?: string;
  fetchImpl?: typeof fetch;
  getToken?: () => string;
  initialRetryDelayMs?: number;
  maxRetryDelayMs?: number;
}

export function subscribeEventStream(handlers: EventStreamHandlers): { close: () => void } {
  const url = handlers.url ?? '/api/events/stream';
  const fetchFn = handlers.fetchImpl ?? fetch;
  const readToken = handlers.getToken ?? getStoredToken;
  const initialDelayMs = handlers.initialRetryDelayMs ?? 1_000;
  const maxDelayMs = handlers.maxRetryDelayMs ?? 30_000;

  let closed = false;
  let activeController: AbortController | null = null;
  let activeReader: ReadableStreamDefaultReader<Uint8Array> | null = null;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;
  let attempt = 0;

  const clearRetryTimer = () => {
    if (retryTimer !== null) {
      clearTimeout(retryTimer);
      retryTimer = null;
    }
  };

  const scheduleReconnect = () => {
    if (closed) return;
    clearRetryTimer();
    const delay = Math.min(maxDelayMs, initialDelayMs * 2 ** Math.min(attempt, 10));
    attempt = Math.min(attempt + 1, 10);
    retryTimer = setTimeout(() => {
      retryTimer = null;
      if (!closed) {
        void connect();
      }
    }, delay);
  };

  const connect = async () => {
    if (closed) return;

    const controller = new AbortController();
    activeController = controller;

    const token = readToken();
    const headers: Record<string, string> = {
      Accept: 'text/event-stream',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    };

    let reader: ReadableStreamDefaultReader<Uint8Array> | null = null;

    try {
      const resp = await fetchFn(url, {
        method: 'GET',
        headers,
        cache: 'no-store',
        signal: controller.signal,
      });

      if (closed || controller.signal.aborted) {
        void resp.body?.cancel().catch(() => {});
        return;
      }

      if (resp.status === 401 || resp.status === 403) {
        void resp.body?.cancel().catch(() => {});
        handlers.onDisconnected?.();
        return;
      }

      const contentType = resp.headers.get('content-type') || '';
      if (!resp.ok || !resp.body || !contentType.toLowerCase().includes('text/event-stream')) {
        void resp.body?.cancel().catch(() => {});
        handlers.onDisconnected?.();
        scheduleReconnect();
        return;
      }

      const decoder = new TextDecoder('utf-8');
      const parser = createSSEParser((frame) => {
        if (closed || controller.signal.aborted) return;
        attempt = 0;
        handlers.onFrame(frame);
      });

      reader = resp.body.getReader();
      activeReader = reader;

      while (!closed && !controller.signal.aborted) {
        const { value, done } = await reader.read();
        if (done) {
          const tail = decoder.decode();
          if (tail) {
            parser.feed(tail);
          }
          parser.flush();
          break;
        }
        if (value) {
          parser.feed(decoder.decode(value, { stream: true }));
        }
      }

      if (!closed && !controller.signal.aborted) {
        handlers.onDisconnected?.();
        scheduleReconnect();
      }
    } catch {
      if (closed || controller.signal.aborted) {
        return;
      }
      handlers.onDisconnected?.();
      scheduleReconnect();
    } finally {
      if (activeReader === reader) {
        activeReader = null;
      }
      if (reader) {
        try {
          reader.releaseLock();
        } catch {
          // Ignore lock release errors
        }
      }
      if (activeController === controller) {
        activeController = null;
      }
    }
  };

  void connect();

  return {
    close() {
      closed = true;
      clearRetryTimer();
      const readerToCancel = activeReader;
      activeReader = null;
      const controllerToAbort = activeController;
      activeController = null;
      if (controllerToAbort) {
        controllerToAbort.abort();
      }
      if (readerToCancel) {
        void readerToCancel.cancel().catch(() => {});
      }
    },
  };
}

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const token = getStoredToken();
  const headers: Record<string, string> = {
    Accept: 'application/json',
    ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
    ...((init?.headers as Record<string, string>) || {}),
  };

  const resp = await fetch(path, { ...init, headers });
  const text = await resp.text();
  let parsed: unknown = {};
  try {
    parsed = text ? JSON.parse(text) : {};
  } catch {
    parsed = { raw: text };
  }

  if (!resp.ok) {
    const msg = (parsed as { error?: string }).error || `HTTP ${resp.status}`;
    throw new Error(msg);
  }
  return parsed as T;
}

export const api = {
  getOverview: () => req<FactoryOverview>('/api/overview'),
  getStatus: (refresh = false) =>
    req<{ connection: FactoryOverview['connection']; config: FactoryConfigSummary }>(
      `/api/status${refresh ? '?refresh=1' : ''}`,
    ),
  updateConfig: (patch: {
    t3BaseUrl?: string;
    maxConcurrency?: number;
    serializePerRepo?: boolean;
    pollIntervalMs?: number;
  }) => req<{ config: FactoryConfigSummary }>('/api/config', { method: 'PATCH', body: JSON.stringify(patch) }),

  startT3OAuth: (t3BaseUrl?: string) =>
    req<{ authorizeUrl: string; state: string; mcpUrl: string }>('/api/t3/oauth/start', {
      method: 'POST',
      body: JSON.stringify({ t3BaseUrl }),
    }),
  disconnectT3OAuth: () => req<{ ok: boolean }>('/api/t3/oauth/disconnect', { method: 'POST' }),

  listRepos: () => req<{ repos: RepoSummary[] }>('/api/repos'),
  registerRepo: (body: { title: string; workspaceRoot: string; createIfMissing?: boolean }) =>
    req<{ repo: RepoSummary }>('/api/repos', { method: 'POST', body: JSON.stringify(body) }),
  cloneRepo: (body: { remoteUrl?: string; repository?: string; destinationPath: string; title?: string }) =>
    req<{ repo: RepoSummary }>('/api/repos/clone', { method: 'POST', body: JSON.stringify(body) }),

  getCapabilities: (refresh = false) =>
    req<{
      providers: ProviderCapabilitySummary[];
      features: Record<string, unknown>;
      environments: LinkedEnvironmentSummary[];
      cached: boolean;
    }>(`/api/capabilities${refresh ? '?refresh=1' : ''}`),

  dispatchJob: (body: {
    title?: string;
    repoId?: string | null;
    repoName?: string | null;
    repoPath?: string | null;
    blueprintId?: string | null;
    prompt: string;
    worktreeBase?: string | null;
    branch?: string | null;
    providerInstanceId?: string | null;
    model?: string | null;
    runtimeMode?: string | null;
  }) => req<{ job: FactoryJob }>('/api/jobs', { method: 'POST', body: JSON.stringify(body) }),

  sweepRepos: (body: {
    repoIds: string[];
    prompt: string;
    blueprintId?: string | null;
    titlePrefix?: string;
    worktreeBase?: string | null;
    providerInstanceId?: string | null;
    model?: string | null;
  }) => req<{ count: number; jobs: FactoryJob[] }>('/api/jobs/sweep', { method: 'POST', body: JSON.stringify(body) }),

  getJobLogs: (jobId: string, view: 'messages' | 'activity' = 'messages') =>
    req<{ job: FactoryJob; thread: T3ThreadDetail['thread'] | null; messages: T3ThreadDetail['messages'] }>(
      `/api/jobs/${encodeURIComponent(jobId)}/logs?limit=50&view=${view}`,
    ),
  sendJobMessage: (jobId: string, message: string, mode: 'auto' | 'queue' | 'steer' | 'restart' = 'auto') =>
    req<{ job: FactoryJob }>(`/api/jobs/${encodeURIComponent(jobId)}/send`, {
      method: 'POST',
      body: JSON.stringify({ message, mode }),
    }),
  cancelJob: (jobId: string, reason?: string) =>
    req<{ job: FactoryJob }>(`/api/jobs/${encodeURIComponent(jobId)}/cancel`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),
  retryJob: (jobId: string) =>
    req<{ job: FactoryJob }>(`/api/jobs/${encodeURIComponent(jobId)}/retry`, { method: 'POST' }),

  readThread: (threadId: string, view: 'messages' | 'activity' = 'messages') =>
    req<T3ThreadDetail>(`/api/threads/${encodeURIComponent(threadId)}?limit=50&view=${view}`),
  sendThreadMessage: (
    threadId: string,
    message: string,
    mode: 'auto' | 'queue' | 'steer' | 'restart' = 'auto',
    freshContext = false,
  ) =>
    req<{ ok: boolean }>(`/api/threads/${encodeURIComponent(threadId)}/send`, {
      method: 'POST',
      body: JSON.stringify({ message, mode, freshContext }),
    }),
  interruptThread: (threadId: string) =>
    req<{ ok: boolean }>(`/api/threads/${encodeURIComponent(threadId)}/interrupt`, { method: 'POST' }),
  organizeThread: (threadId: string, action: 'pin' | 'unpin' | 'settle' | 'unsettle' | 'archive') =>
    req<{ ok: boolean }>(`/api/threads/${encodeURIComponent(threadId)}/organize`, {
      method: 'POST',
      body: JSON.stringify({ action }),
    }),

  listSchedules: () => req<{ schedules: UnifiedSchedule[] }>('/api/schedules'),
  createSchedule: (body: {
    backend: 'factory' | 't3';
    title: string;
    repoId?: string | null;
    repoName?: string | null;
    repoPath?: string | null;
    blueprintId?: string | null;
    prompt: string;
    trigger: ScheduleTrigger;
    worktreeBase?: string | null;
    providerInstanceId?: string | null;
    model?: string | null;
  }) =>
    req<{ schedule: UnifiedSchedule; webhookSecret?: string }>('/api/schedules', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  updateSchedule: (
    id: string,
    backend: 'factory' | 't3',
    patch: { enabled?: boolean; title?: string; prompt?: string },
  ) =>
    req<{ schedule: UnifiedSchedule }>(`/api/schedules/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ backend, ...patch }),
    }),
  deleteSchedule: (id: string, backend: 'factory' | 't3') =>
    req<{ deleted: boolean }>(`/api/schedules/${encodeURIComponent(id)}?backend=${backend}`, {
      method: 'DELETE',
    }),
  triggerSchedule: (id: string, backend: 'factory' | 't3') =>
    req<{ job?: FactoryJob; t3Result?: Record<string, unknown> }>(
      `/api/schedules/${encodeURIComponent(id)}/trigger`,
      { method: 'POST', body: JSON.stringify({ backend }) },
    ),

  listBlueprints: () => req<{ blueprints: Blueprint[] }>('/api/blueprints'),
  saveBlueprint: (body: {
    id?: string;
    name: string;
    description: string;
    category: Blueprint['category'];
    defaultWorktree: boolean;
    stages: BlueprintStage[];
  }) => req<{ blueprint: Blueprint }>('/api/blueprints', { method: 'POST', body: JSON.stringify(body) }),
  deleteBlueprint: (id: string) =>
    req<{ deleted: boolean }>(`/api/blueprints/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listWorkflows: () =>
    req<{
      enabled: boolean;
      runs: WorkflowRunSummary[];
      questions: Array<Record<string, unknown>>;
      message?: string;
    }>('/api/workflows'),
  startWorkflow: (body: { workflow: string; key: string; input?: Record<string, unknown> }) =>
    req<{ result: Record<string, unknown> }>('/api/workflows/start', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  signalWorkflow: (body: { runId: string; wait: string; value: unknown }) =>
    req<{ ok: boolean }>('/api/workflows/signal', { method: 'POST', body: JSON.stringify(body) }),

  listKeys: () => req<{ keys: FactoryApiKeySummary[] }>('/api/keys'),
  createKey: (label: string, role: 'admin' | 'operator' | 'reader') =>
    req<{ key: FactoryApiKeySummary; plaintextToken: string }>('/api/keys', {
      method: 'POST',
      body: JSON.stringify({ label, role }),
    }),
  revokeKey: (id: string) =>
    req<{ revoked: boolean }>(`/api/keys/${encodeURIComponent(id)}`, { method: 'DELETE' }),
};

export function formatRelativeTime(iso: string | null | undefined): string {
  if (!iso) return 'n/a';
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return iso;
  const diffSec = Math.round((ms - Date.now()) / 1000);
  const abs = Math.abs(diffSec);
  const suffix = diffSec < 0 ? 'ago' : 'from now';
  if (abs < 45) return diffSec < 0 ? `${abs}s ago` : `in ${abs}s`;
  const mins = Math.round(abs / 60);
  if (mins < 60) return diffSec < 0 ? `${mins}m ago` : `in ${mins}m`;
  const hrs = Math.round(mins / 60);
  if (hrs < 36) return diffSec < 0 ? `${hrs}h ago` : `in ${hrs}h`;
  const days = Math.round(hrs / 24);
  return `${days}d ${suffix}`;
}

export function formatDuration(startIso: string | null, endIso: string | null): string {
  if (!startIso) return '';
  const start = Date.parse(startIso);
  const end = endIso ? Date.parse(endIso) : Date.now();
  if (!Number.isFinite(start) || !Number.isFinite(end)) return '';
  const sec = Math.max(0, Math.round((end - start) / 1000));
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  const rem = sec % 60;
  if (min < 60) return `${min}m ${rem}s`;
  return `${Math.floor(min / 60)}h ${min % 60}m`;
}
