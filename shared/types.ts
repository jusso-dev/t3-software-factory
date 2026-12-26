export type T3ConnectionMode = 'mcp+cli' | 'mcp' | 'cli' | 'disconnected';

export interface T3ConnectionStatus {
  mode: T3ConnectionMode;
  t3BaseUrl: string;
  mcpUrl: string;
  mcpConnected: boolean;
  mcpServerName: string | null;
  mcpExpiresAt: string | null;
  mcpToolCount: number;
  cliAvailable: boolean;
  cliVersion: string | null;
  serviceInstalled: boolean | null;
  connectEnabled: boolean | null;
  lanEnabled: boolean | null;
  workflowsEnabled: boolean | null;
  lastCheckedAt: string;
  lastError: string | null;
}

export interface RepoSummary {
  id: string;
  title: string;
  workspaceRoot: string;
  repositoryDisplayName: string | null;
  remoteUrl: string | null;
  provider: string | null;
  defaultThreadEnvMode: string | null;
  autoPull: boolean;
  pinned: boolean;
  archived: boolean;
  activeThreadCount: number;
  openPrCount: number;
  scheduleCount: number;
  source: 'mcp' | 'local-registry';
}

export interface T3ThreadSummary {
  threadId: string;
  projectId: string | null;
  projectName?: string | null;
  title: string;
  link: string | null;
  createdBy: string | null;
  creationSource: string | null;
  status: string;
  latestRunId: string | null;
  providerInstanceId: string | null;
  model: string | null;
  runtimeMode: string | null;
  interactionMode: string | null;
  branch: string | null;
  worktreePath: string | null;
  pullRequestCount: number;
  openPullRequestCount: number;
  settled: boolean;
  snoozed: boolean;
  pinned: boolean;
  waitingForInput: boolean;
  blockedOnThreadWait: boolean;
  itemCount: number;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface T3ThreadMessage {
  id: string | null;
  role: string;
  type: string | null;
  runId: string | null;
  text: string;
  timestamp: string | null;
  status: string | null;
  truncated?: boolean;
}

export interface T3ThreadDetail {
  thread: T3ThreadSummary;
  messages: T3ThreadMessage[];
  recentRuns: Array<Record<string, unknown>>;
  source: 'mcp' | 'cli';
}

export interface BlueprintStage {
  id: string;
  name: string;
  description: string;
  promptTemplate: string;
  useWorktree?: boolean;
  freshThread?: boolean;
  providerInstanceId?: string | null;
  model?: string | null;
  modelOptions?: Record<string, string | boolean>;
  runtimeMode?: 'approval-required' | 'auto-accept-edits' | 'auto' | 'full-access';
  interactionMode?: 'default' | 'plan';
  outputSchema?: Record<string, unknown> | null;
}

export interface Blueprint {
  id: string;
  name: string;
  description: string;
  category: 'delivery' | 'maintenance' | 'security' | 'review' | 'custom';
  builtIn: boolean;
  defaultWorktree: boolean;
  stages: BlueprintStage[];
  createdAt: string;
  updatedAt: string;
}

export type JobStatus =
  | 'queued'
  | 'dispatching'
  | 'running'
  | 'waiting_input'
  | 'succeeded'
  | 'failed'
  | 'cancelled';

export interface FactoryJobStageRun {
  stageId: string;
  stageName: string;
  stageIndex: number;
  status: JobStatus;
  threadId: string | null;
  threadLink: string | null;
  providerInstanceId: string | null;
  model: string | null;
  startedAt: string | null;
  completedAt: string | null;
  outputSummary: string | null;
  structuredOutput: unknown | null;
  error: string | null;
}

export interface FactoryJob {
  id: string;
  title: string;
  repoId: string | null;
  repoName: string;
  repoPath: string | null;
  blueprintId: string | null;
  blueprintName: string | null;
  prompt: string;
  status: JobStatus;
  source: 'ui' | 'cli' | 'mcp' | 'schedule' | 'webhook' | 'sweep';
  sourceRef: string | null;
  environmentId: string | null;
  worktreeBase: string | null;
  branch: string | null;
  providerInstanceId: string | null;
  model: string | null;
  modelOptions: Record<string, string | boolean> | null;
  runtimeMode: string | null;
  currentStageIndex: number;
  stages: FactoryJobStageRun[];
  threadId: string | null;
  threadLink: string | null;
  outputSummary: string | null;
  structuredOutput: unknown | null;
  error: string | null;
  createdAt: string;
  startedAt: string | null;
  completedAt: string | null;
  updatedAt: string;
}

export type ScheduleTrigger =
  | { type: 'cron'; expression: string; timezone?: string }
  | { type: 'interval'; everyMs: number }
  | { type: 'fixed_time'; timeOfDay: string; weekdays?: number[] }
  | { type: 'once'; runAt: string }
  | {
      type: 'webhook';
      secretConfigured?: boolean;
      signatureHeader?: string;
      filters?: Array<{ path: string; op: string; value?: string | string[] }>;
    };

export interface UnifiedSchedule {
  id: string;
  backend: 'factory' | 't3';
  title: string;
  enabled: boolean;
  repoId: string | null;
  repoName: string | null;
  repoPath: string | null;
  blueprintId: string | null;
  prompt: string;
  trigger: ScheduleTrigger;
  worktreeBase: string | null;
  branchPrefix: string | null;
  providerInstanceId: string | null;
  model: string | null;
  runtimeMode: string | null;
  environmentId: string | null;
  nextRunAt: string | null;
  lastRunAt: string | null;
  lastRunStatus: string | null;
  lastJobId: string | null;
  boundThreadId: string | null;
  webhookUrl: string | null;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface FactoryEvent {
  id: number;
  type: string;
  severity: 'info' | 'success' | 'warn' | 'error';
  title: string;
  detail: string | null;
  jobId: string | null;
  scheduleId: string | null;
  threadId: string | null;
  repoName: string | null;
  createdAt: string;
}

export interface FactoryApiKeySummary {
  id: string;
  label: string;
  prefix: string;
  role: 'admin' | 'operator' | 'reader';
  createdAt: string;
  lastUsedAt: string | null;
  revokedAt: string | null;
}

export interface ProviderModelInfo {
  id: string;
  label?: string;
  favorite?: boolean;
  options?: Array<{ id: string; values?: Array<string | boolean>; default?: string | boolean }>;
}

export interface ProviderCapabilitySummary {
  providerInstanceId: string;
  driverKind: string;
  displayName: string;
  models: ProviderModelInfo[];
  canRunChildTask: boolean;
  constraints: string[];
}

export interface LinkedEnvironmentSummary {
  environmentId: string;
  label: string;
  status: string;
  access: string | null;
  expiresAt: string | null;
  url?: string | null;
  lastError?: string | null;
}

export interface WorkflowRunSummary {
  id: string;
  workflow: string;
  key?: string | null;
  status: string;
  createdAt?: string | null;
  updatedAt?: string | null;
  subject?: string | null;
  tags?: string[];
  raw?: Record<string, unknown>;
}

export interface FactoryConfigSummary {
  t3BaseUrl: string;
  factoryBaseUrl: string;
  maxConcurrency: number;
  serializePerRepo: boolean;
  pollIntervalMs: number;
  requireAuth: boolean;
  allowLocalhostUiWithoutAuth: boolean;
  hasApiKeys: boolean;
}

export interface FactoryOverview {
  connection: T3ConnectionStatus;
  config: FactoryConfigSummary;
  counts: {
    activeJobs: number;
    queuedJobs: number;
    waitingJobs: number;
    failedJobs24h: number;
    succeededJobs24h: number;
    activeT3Threads: number;
    waitingT3Threads: number;
    totalT3Threads: number;
    reposCount: number;
    enabledSchedulesCount: number;
    linkedEnvironmentsCount: number;
  };
  jobs: FactoryJob[];
  threads: T3ThreadSummary[];
  schedules: UnifiedSchedule[];
  events: FactoryEvent[];
  repos: RepoSummary[];
}
