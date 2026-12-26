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

export function getStoredToken(): string {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY) || '';
  } catch {
    return '';
  }
}

export function setStoredToken(token: string): void {
  try {
    if (token.trim()) {
      localStorage.setItem(TOKEN_STORAGE_KEY, token.trim());
    } else {
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Ignore storage failures
  }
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
