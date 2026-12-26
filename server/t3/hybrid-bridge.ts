import type {
  LinkedEnvironmentSummary,
  ProviderCapabilitySummary,
  RepoSummary,
  ScheduleTrigger,
  T3ConnectionMode,
  T3ConnectionStatus,
  T3ThreadDetail,
  T3ThreadSummary,
  UnifiedSchedule,
  WorkflowRunSummary,
} from '../../shared/types.js';
import type { FactoryDatabase } from '../db.js';
import { T3CliAdapter, normalizeThread, type CliStatusResult } from './cli-adapter.js';
import { T3McpClient } from './mcp-client.js';

export interface LaunchThreadInput {
  projectId?: string | null;
  projectPath?: string | null;
  title: string;
  message: string;
  environmentId?: string | null;
  worktreeBase?: string | null;
  branch?: string | null;
  providerInstanceId?: string | null;
  model?: string | null;
  modelOptions?: Record<string, string | boolean> | null;
  runtimeMode?: string | null;
  interactionMode?: string | null;
  outputSchema?: Record<string, unknown> | null;
  clientRequestId?: string;
}

export class HybridT3Bridge {
  public readonly mcp: T3McpClient;
  public readonly cli: T3CliAdapter;
  private readonly db: FactoryDatabase;

  private cachedCliStatus: CliStatusResult | null = null;
  private cliCheckedAt = 0;
  private cachedCapabilities: {
    providers: ProviderCapabilitySummary[];
    features: Record<string, unknown>;
    fetchedAt: number;
  } | null = null;
  private capabilitiesInFlight: Promise<{
    providers: ProviderCapabilitySummary[];
    features: Record<string, unknown>;
  }> | null = null;
  private cachedWorkflowsEnabled: boolean | null = null;
  private cachedT3Schedules: { items: UnifiedSchedule[]; fetchedAt: number } | null = null;

  constructor(mcp: T3McpClient, cli: T3CliAdapter, db: FactoryDatabase) {
    this.mcp = mcp;
    this.cli = cli;
    this.db = db;
  }

  public getConfiguredT3BaseUrl(): string {
    const saved = this.db.getSetting('t3BaseUrl');
    if (saved) return saved.replace(/\/+$/, '');
    const mcpOrigin = this.mcp.getStatus().t3BaseUrl;
    if (mcpOrigin) return mcpOrigin.replace(/\/+$/, '');
    const cliMcp = this.cachedCliStatus?.mcpUrl;
    if (cliMcp) return cliMcp.replace(/\/mcp$/, '').replace(/\/+$/, '');
    return 'http://127.0.0.1:3773';
  }

  public setConfiguredT3BaseUrl(url: string): void {
    const cleaned = url.trim().replace(/\/+$/, '').replace(/\/mcp$/, '');
    this.db.setSetting('t3BaseUrl', cleaned);
  }

  public async getConnectionStatus(forceRefresh = false): Promise<T3ConnectionStatus> {
    const now = Date.now();
    if (forceRefresh || !this.cachedCliStatus || now - this.cliCheckedAt > 30_000) {
      this.cachedCliStatus = await this.cli.checkStatus();
      this.cliCheckedAt = now;
    }

    // If OAuth token exists on disk, ensure MCP session is initialized
    const mcpState = this.mcp.getStatus();
    let mcpConnected = mcpState.connected;
    if (mcpConnected && mcpState.toolCount === 0) {
      try {
        await this.mcp.initializeSession();
      } catch {
        // Keep lastError visible
      }
    }
    const freshMcp = this.mcp.getStatus();
    mcpConnected = freshMcp.connected && !freshMcp.lastError?.includes('HTTP 401');

    const cliAvailable = Boolean(this.cachedCliStatus?.available);
    const mode: T3ConnectionMode =
      mcpConnected && cliAvailable
        ? 'mcp+cli'
        : mcpConnected
          ? 'mcp'
          : cliAvailable
            ? 'cli'
            : 'disconnected';

    const t3BaseUrl = this.getConfiguredT3BaseUrl();
    return {
      mode,
      t3BaseUrl,
      mcpUrl: freshMcp.mcpUrl || `${t3BaseUrl}/mcp`,
      mcpConnected,
      mcpServerName: freshMcp.serverName,
      mcpExpiresAt: freshMcp.expiresAt,
      mcpToolCount: freshMcp.toolCount,
      cliAvailable,
      cliVersion: this.cachedCliStatus?.version ?? null,
      serviceInstalled: this.cachedCliStatus?.serviceInstalled ?? null,
      connectEnabled: this.cachedCliStatus?.connectEnabled ?? null,
      lanEnabled: this.cachedCliStatus?.lanEnabled ?? null,
      workflowsEnabled: this.cachedWorkflowsEnabled,
      lastCheckedAt: new Date().toISOString(),
      lastError: freshMcp.lastError ?? (cliAvailable ? null : this.cachedCliStatus?.error ?? null),
    };
  }

  public async listRepos(environmentId?: string): Promise<RepoSummary[]> {
    const localRepos = this.db.listLocalRepos();
    const factorySchedules = this.db.listFactorySchedules();

    if (this.mcp.isConnected()) {
      try {
        const allProjects: Array<Record<string, unknown>> = [];
        let cursor: number | undefined = undefined;
        for (let page = 0; page < 10; page++) {
          const args: Record<string, unknown> = { limit: 100 };
          if (environmentId) args.environmentId = environmentId;
          if (cursor !== undefined) args.cursor = cursor;
          const res = await this.mcp.callTool<{
            projects?: Array<Record<string, unknown>>;
            nextCursor?: number | null;
          }>('t3_project_list', args, 20_000);
          if (Array.isArray(res.projects)) {
            allProjects.push(...res.projects);
          }
          if (res.nextCursor === null || res.nextCursor === undefined) break;
          cursor = res.nextCursor;
        }

        return allProjects.map((p) => {
          const id = String(p.id);
          const root = String(p.workspaceRoot ?? '');
          const identity = p.repositoryIdentity as Record<string, unknown> | null | undefined;
          const locator = identity?.locator as Record<string, unknown> | undefined;
          const schedCount = factorySchedules.filter(
            (s) => s.repoId === id || (root && s.repoPath === root),
          ).length;
          return {
            id,
            title: String(p.title ?? root),
            workspaceRoot: root,
            repositoryDisplayName: (identity?.displayName as string | null) ?? null,
            remoteUrl: (locator?.remoteUrl as string | null) ?? null,
            provider: (identity?.provider as string | null) ?? null,
            defaultThreadEnvMode: (p.defaultThreadEnvMode as string | null) ?? null,
            autoPull: Boolean(p.autoPull),
            pinned: Boolean(p.pinnedAt),
            archived: Boolean(p.archivedAt),
            activeThreadCount: 0,
            openPrCount: 0,
            scheduleCount: schedCount,
            source: 'mcp',
          };
        });
      } catch {
        // Fall through to local registry
      }
    }

    return localRepos.map((r) => ({
      id: r.id,
      title: r.title,
      workspaceRoot: r.workspaceRoot,
      repositoryDisplayName: r.repositoryDisplayName,
      remoteUrl: r.remoteUrl,
      provider: null,
      defaultThreadEnvMode: 'worktree',
      autoPull: false,
      pinned: false,
      archived: false,
      activeThreadCount: 0,
      openPrCount: 0,
      scheduleCount: factorySchedules.filter(
        (s) => s.repoId === r.id || s.repoPath === r.workspaceRoot,
      ).length,
      source: 'local-registry',
    }));
  }

  public async registerRepo(input: {
    title: string;
    workspaceRoot: string;
    createIfMissing?: boolean;
    environmentId?: string;
  }): Promise<RepoSummary> {
    if (this.mcp.isConnected()) {
      const res = await this.mcp.callTool<Record<string, unknown>>('t3_project_create', {
        title: input.title,
        workspaceRoot: input.workspaceRoot,
        createWorkspaceRootIfMissing: Boolean(input.createIfMissing),
        ...(input.environmentId ? { environmentId: input.environmentId } : {}),
      });
      const proj = (res.project as Record<string, unknown> | undefined) ?? res;
      const id = String(proj.id ?? input.workspaceRoot);
      this.db.upsertLocalRepo({
        id,
        title: input.title,
        workspaceRoot: input.workspaceRoot,
      });
      return {
        id,
        title: input.title,
        workspaceRoot: input.workspaceRoot,
        repositoryDisplayName: null,
        remoteUrl: null,
        provider: null,
        defaultThreadEnvMode: null,
        autoPull: false,
        pinned: false,
        archived: false,
        activeThreadCount: 0,
        openPrCount: 0,
        scheduleCount: 0,
        source: 'mcp',
      };
    }

    // Co-located CLI fallback
    await this.cli.addProject(input.workspaceRoot, input.title);
    const local = this.db.upsertLocalRepo({
      title: input.title,
      workspaceRoot: input.workspaceRoot,
    });
    return {
      id: local.id,
      title: local.title,
      workspaceRoot: local.workspaceRoot,
      repositoryDisplayName: local.repositoryDisplayName,
      remoteUrl: local.remoteUrl,
      provider: null,
      defaultThreadEnvMode: 'worktree',
      autoPull: false,
      pinned: false,
      archived: false,
      activeThreadCount: 0,
      openPrCount: 0,
      scheduleCount: 0,
      source: 'local-registry',
    };
  }

  public async cloneAndRegisterRepo(input: {
    remoteUrl?: string;
    repository?: string;
    destinationPath: string;
    title?: string;
    environmentId?: string;
  }): Promise<RepoSummary> {
    if (!this.mcp.isConnected()) {
      throw new Error(
        'Cloning remote repositories requires T3 Code MCP OAuth connection (connect in Connect & API).',
      );
    }
    await this.mcp.callTool('t3_project_clone', {
      destinationPath: input.destinationPath,
      ...(input.remoteUrl ? { remoteUrl: input.remoteUrl } : {}),
      ...(input.repository ? { repository: input.repository } : {}),
      ...(input.environmentId ? { environmentId: input.environmentId } : {}),
    });
    const derivedTitle =
      input.title ||
      input.repository?.split('/').pop() ||
      input.destinationPath.split('/').filter(Boolean).pop() ||
      'Repository';
    return this.registerRepo({
      title: derivedTitle,
      workspaceRoot: input.destinationPath,
      environmentId: input.environmentId,
    });
  }

  public async listThreads(opts?: {
    projectId?: string;
    statuses?: string[];
    limit?: number;
    environmentId?: string;
  }): Promise<{ threads: T3ThreadSummary[]; total: number }> {
    if (this.mcp.isConnected()) {
      try {
        const args: Record<string, unknown> = {
          limit: opts?.limit ?? 50,
          allProjects: !opts?.projectId,
        };
        if (opts?.projectId) args.projectId = opts.projectId;
        if (opts?.statuses?.length) args.statuses = opts.statuses;
        if (opts?.environmentId) args.environmentId = opts.environmentId;
        const res = await this.mcp.callTool<{
          threads?: Array<Record<string, unknown>>;
          total?: number;
        }>('t3_thread_list', args, 20_000);
        const threads = (res.threads ?? []).map(normalizeThread);
        return { threads, total: res.total ?? threads.length };
      } catch {
        // Fallback to CLI
      }
    }

    // CLI fallback: gather threads from locally registered repos
    const localRepos = this.db.listLocalRepos();
    const targetRepos = opts?.projectId
      ? localRepos.filter((r) => r.id === opts.projectId || r.workspaceRoot === opts.projectId)
      : localRepos.slice(0, 8);

    const collected: T3ThreadSummary[] = [];
    for (const repo of targetRepos) {
      try {
        const list = await this.cli.listThreads(repo.workspaceRoot);
        for (const t of list) {
          t.projectName = repo.title;
          collected.push(t);
        }
      } catch {
        // Skip unreachable repos
      }
    }

    collected.sort((a, b) => (b.updatedAt || '').localeCompare(a.updatedAt || ''));
    const filtered = opts?.statuses?.length
      ? collected.filter((t) => opts.statuses!.includes(t.status))
      : collected;
    const sliced = filtered.slice(0, opts?.limit ?? 50);
    return { threads: sliced, total: filtered.length };
  }

  public async readThread(
    threadId: string,
    opts?: { limit?: number; view?: 'messages' | 'activity'; environmentId?: string },
  ): Promise<T3ThreadDetail> {
    if (this.mcp.isConnected()) {
      try {
        const res = await this.mcp.callTool<{
          thread: Record<string, unknown>;
          items?: Array<Record<string, unknown>>;
          recentRuns?: Array<Record<string, unknown>>;
        }>(
          't3_thread_read',
          {
            threadId,
            view: opts?.view ?? 'messages',
            limit: opts?.limit ?? 40,
            maxCharsPerItem: 12_000,
            ...(opts?.environmentId ? { environmentId: opts.environmentId } : {}),
          },
          25_000,
        );
        const items = [...(res.items ?? [])].sort(
          (a, b) => Number(a.position ?? 0) - Number(b.position ?? 0),
        );
        return {
          thread: normalizeThread(res.thread),
          messages: items.map((item) => ({
            id: (item.itemId as string | null) ?? null,
            role:
              item.type === 'user_message'
                ? 'user'
                : item.type === 'assistant_message'
                  ? 'assistant'
                  : String(item.type ?? 'activity'),
            type: (item.type as string | null) ?? null,
            runId: (item.runId as string | null) ?? null,
            text: String(item.text ?? item.title ?? ''),
            timestamp: (item.updatedAt as string | null) ?? null,
            status: (item.status as string | null) ?? null,
            truncated: Boolean(item.textTruncated),
          })),
          recentRuns: res.recentRuns ?? [],
          source: 'mcp',
        };
      } catch {
        // Fallback to CLI
      }
    }

    return this.cli.showThread(threadId, opts?.limit ?? 30);
  }

  public async launchThread(
    input: LaunchThreadInput,
  ): Promise<{ threadId: string; link: string | null }> {
    if (this.mcp.isConnected()) {
      const args: Record<string, unknown> = {
        title: input.title,
        message: input.message,
      };
      if (input.projectId) {
        args.projectId = input.projectId;
      } else {
        args.scratch = true;
      }
      if (input.environmentId) args.environmentId = input.environmentId;
      if (input.runtimeMode) args.runtimeMode = input.runtimeMode;
      if (input.interactionMode) args.interactionMode = input.interactionMode;
      if (input.outputSchema) args.outputSchema = input.outputSchema;
      if (input.clientRequestId) args.clientRequestId = input.clientRequestId;

      if (input.providerInstanceId && input.model) {
        args.modelSelection = {
          instanceId: input.providerInstanceId,
          model: input.model,
          ...(input.modelOptions ? { options: input.modelOptions } : {}),
        };
      }

      if (input.worktreeBase) {
        args.workspaceStrategy = {
          type: 'worktree',
          baseRef: input.worktreeBase,
          startFromOrigin: input.worktreeBase.includes('/'),
          ...(input.branch ? { branch: input.branch } : {}),
        };
      }

      const res = await this.mcp.callTool<Record<string, unknown>>('t3_thread_launch', args, 45_000);
      const threadId = String(
        res.threadId ??
          (res.thread as Record<string, unknown> | undefined)?.threadId ??
          '',
      );
      if (!threadId) {
        throw new Error('t3_thread_launch returned no threadId.');
      }
      const link =
        (res.link as string | null) ??
        ((res.thread as Record<string, unknown> | undefined)?.link as string | null) ??
        null;
      return { threadId, link };
    }

    const projectTarget = input.projectPath || input.projectId;
    if (!projectTarget) {
      throw new Error('CLI mode requires a registered repo workspace path to start a thread.');
    }
    const started = await this.cli.startThread({
      project: projectTarget,
      message: input.message,
      title: input.title,
      worktree: input.worktreeBase,
      branch: input.branch,
      provider: input.providerInstanceId,
      model: input.model,
      options: input.modelOptions,
    });
    return { threadId: started.threadId, link: started.link };
  }

  public async sendThreadMessage(
    threadId: string,
    message: string,
    opts?: {
      mode?: 'auto' | 'queue' | 'steer' | 'restart';
      freshContext?: boolean;
      outputSchema?: Record<string, unknown> | null;
      environmentId?: string;
    },
  ): Promise<Record<string, unknown>> {
    if (this.mcp.isConnected()) {
      const args: Record<string, unknown> = {
        threadId,
        message,
        mode: opts?.mode ?? 'auto',
      };
      if (opts?.freshContext) args.freshContext = true;
      if (opts?.outputSchema) args.outputSchema = opts.outputSchema;
      if (opts?.environmentId) args.environmentId = opts.environmentId;
      return this.mcp.callTool('t3_thread_send', args, 30_000);
    }
    return this.cli.sendThread(threadId, message);
  }

  public async interruptThread(
    threadId: string,
    reason?: string,
    environmentId?: string,
  ): Promise<Record<string, unknown>> {
    if (!this.mcp.isConnected()) {
      throw new Error('Interrupting a running T3 thread requires T3 MCP OAuth connection.');
    }
    return this.mcp.callTool('t3_thread_interrupt', {
      threadId,
      ...(reason ? { reason } : {}),
      ...(environmentId ? { environmentId } : {}),
    });
  }

  public async organizeThread(
    threadId: string,
    action: 'pin' | 'unpin' | 'snooze' | 'unsnooze' | 'settle' | 'unsettle' | 'archive' | 'unarchive',
    environmentId?: string,
  ): Promise<Record<string, unknown>> {
    if (!this.mcp.isConnected()) {
      throw new Error('Organizing threads requires T3 MCP OAuth connection.');
    }
    return this.mcp.callTool('t3_thread_organize', {
      threadId,
      action,
      ...(environmentId ? { environmentId } : {}),
    });
  }

  public async getCapabilities(forceRefresh = false): Promise<{
    providers: ProviderCapabilitySummary[];
    features: Record<string, unknown>;
    cached: boolean;
  }> {
    const now = Date.now();
    if (!forceRefresh && this.cachedCapabilities && now - this.cachedCapabilities.fetchedAt < 120_000) {
      return {
        providers: this.cachedCapabilities.providers,
        features: this.cachedCapabilities.features,
        cached: true,
      };
    }

    if (!this.mcp.isConnected()) {
      return { providers: [], features: {}, cached: false };
    }

    if (!this.capabilitiesInFlight) {
      this.capabilitiesInFlight = this.mcp
        .callTool<{
          providers?: ProviderCapabilitySummary[];
          features?: Record<string, unknown>;
        }>('orchestrator_capabilities', {}, 90_000)
        .then((res) => {
          const data = {
            providers: res.providers ?? [],
            features: res.features ?? {},
          };
          this.cachedCapabilities = { ...data, fetchedAt: Date.now() };
          return data;
        })
        .finally(() => {
          this.capabilitiesInFlight = null;
        });
    }

    const res = await this.capabilitiesInFlight;
    return { ...res, cached: false };
  }

  public async listLinkedEnvironments(): Promise<LinkedEnvironmentSummary[]> {
    if (this.mcp.isConnected()) {
      try {
        const res = await this.mcp.callTool<{ links?: LinkedEnvironmentSummary[] }>(
          't3_environment_links',
          {},
          15_000,
        );
        return res.links ?? [];
      } catch {
        // Fall through to CLI
      }
    }
    try {
      return await this.cli.listEnvironments();
    } catch {
      return [];
    }
  }

  public async listT3NativeSchedules(
    repos: RepoSummary[],
    forceRefresh = false,
  ): Promise<UnifiedSchedule[]> {
    if (!this.mcp.isConnected()) return [];
    const now = Date.now();
    if (!forceRefresh && this.cachedT3Schedules && now - this.cachedT3Schedules.fetchedAt < 20_000) {
      return this.cachedT3Schedules.items;
    }

    const repoMap = new Map(repos.map((r) => [r.id, r]));
    const collected = new Map<string, UnifiedSchedule>();

    // Query schedules across registered projects (capped to keep latency crisp)
    const projectIds = repos.slice(0, 25).map((r) => r.id);
    const queryTargets: Array<string | undefined> = projectIds.length > 0 ? projectIds : [undefined];

    await Promise.all(
      queryTargets.map(async (projectId) => {
        try {
          const res = await this.mcp.callTool<{ tasks?: Array<Record<string, unknown>> }>(
            'list_scheduled_tasks',
            projectId ? { projectId } : {},
            15_000,
          );
          for (const task of res.tasks ?? []) {
            const id = String(task.scheduledTaskId ?? task.id ?? '');
            if (!id || collected.has(id)) continue;
            const pid = (task.projectId as string | null) ?? projectId ?? null;
            const repo = pid ? repoMap.get(pid) : undefined;
            const rawSched = (task.schedule as Record<string, unknown> | undefined) ?? {};
            const trigger = parseT3ScheduleTrigger(rawSched);
            collected.set(id, {
              id,
              backend: 't3',
              title: String(task.title ?? 'T3 Scheduled Task'),
              enabled: Boolean(task.enabled ?? true),
              repoId: pid,
              repoName: repo?.title ?? pid ?? 'Default project',
              repoPath: repo?.workspaceRoot ?? null,
              blueprintId: null,
              prompt: String(task.prompt ?? ''),
              trigger,
              worktreeBase: null,
              branchPrefix: null,
              providerInstanceId: null,
              model: null,
              runtimeMode: null,
              environmentId: null,
              nextRunAt: (task.nextRunAt as string | null) ?? null,
              lastRunAt: (task.lastRunAt as string | null) ?? null,
              lastRunStatus: (task.lastRunStatus as string | null) ?? null,
              lastJobId: null,
              boundThreadId: (task.boundThreadId as string | null) ?? null,
              webhookUrl: (task.webhookUrl as string | null) ?? null,
              createdAt: (task.createdAt as string | null) ?? null,
              updatedAt: (task.updatedAt as string | null) ?? null,
            });
          }
        } catch {
          // Ignore individual project query errors
        }
      }),
    );

    const items = Array.from(collected.values());
    this.cachedT3Schedules = { items, fetchedAt: now };
    return items;
  }

  public async upsertT3NativeSchedule(input: {
    scheduledTaskId?: string;
    projectId?: string | null;
    title: string;
    prompt: string;
    enabled?: boolean;
    trigger: ScheduleTrigger;
    freshSession?: boolean;
    environmentId?: string | null;
  }): Promise<Record<string, unknown>> {
    if (!this.mcp.isConnected()) {
      throw new Error('Creating native T3 schedules requires T3 Code MCP OAuth connection.');
    }
    let scheduleObj: Record<string, unknown>;
    if (input.trigger.type === 'interval') {
      scheduleObj = { type: 'interval', everyMs: Math.max(60_000, input.trigger.everyMs) };
    } else if (input.trigger.type === 'fixed_time') {
      scheduleObj = {
        type: 'fixed_time',
        timeOfDay: input.trigger.timeOfDay,
        ...(input.trigger.weekdays?.length ? { weekdays: input.trigger.weekdays } : {}),
      };
    } else if (input.trigger.type === 'once') {
      scheduleObj = { type: 'once', runAt: input.trigger.runAt };
    } else if (input.trigger.type === 'webhook') {
      scheduleObj = {
        type: 'webhook',
        ...(input.trigger.filters?.length ? { filters: input.trigger.filters } : {}),
      };
    } else {
      throw new Error(
        'Native T3 Code schedules support interval, fixed_time, once, and webhook. Use backend="factory" for full cron expressions and multi-stage blueprints.',
      );
    }

    this.cachedT3Schedules = null;
    return this.mcp.callTool('schedule_task', {
      title: input.title,
      prompt: input.prompt,
      schedule: scheduleObj,
      enabled: input.enabled ?? true,
      bindToCurrentThread: false,
      freshSession: input.freshSession ?? true,
      ...(input.projectId ? { projectId: input.projectId } : {}),
      ...(input.scheduledTaskId ? { scheduledTaskId: input.scheduledTaskId } : {}),
      ...(input.environmentId ? { environmentId: input.environmentId } : {}),
    });
  }

  public async deleteT3NativeSchedule(scheduledTaskId: string, environmentId?: string): Promise<void> {
    if (!this.mcp.isConnected()) {
      throw new Error('Deleting native T3 schedules requires T3 Code MCP OAuth connection.');
    }
    this.cachedT3Schedules = null;
    await this.mcp.callTool('delete_scheduled_task', {
      scheduledTaskId,
      ...(environmentId ? { environmentId } : {}),
    });
  }

  public async triggerT3NativeSchedule(taskId: string, environmentId?: string): Promise<Record<string, unknown>> {
    if (!this.mcp.isConnected()) {
      throw new Error('Triggering native T3 schedules requires T3 Code MCP OAuth connection.');
    }
    return this.mcp.callTool('run_scheduled_task_now', {
      taskId,
      ...(environmentId ? { environmentId } : {}),
    });
  }

  public async listWorkflows(): Promise<{
    enabled: boolean;
    runs: WorkflowRunSummary[];
    questions: Array<Record<string, unknown>>;
    message?: string;
  }> {
    try {
      const res = await this.cli.listWorkflows({ limit: 50 });
      this.cachedWorkflowsEnabled = res.enabled;
      const questions = res.enabled ? await this.cli.listWorkflowQuestions() : [];
      return { ...res, questions };
    } catch (err) {
      return {
        enabled: false,
        runs: [],
        questions: [],
        message: err instanceof Error ? err.message : String(err),
      };
    }
  }
}

function parseT3ScheduleTrigger(raw: Record<string, unknown>): ScheduleTrigger {
  const type = String(raw.type ?? 'fixed_time');
  if (type === 'interval') {
    return { type: 'interval', everyMs: Number(raw.everyMs ?? 3_600_000) };
  }
  if (type === 'once') {
    return { type: 'once', runAt: String(raw.runAt ?? '') };
  }
  if (type === 'webhook') {
    return {
      type: 'webhook',
      filters: Array.isArray(raw.filters)
        ? (raw.filters as Array<{ path: string; op: string; value?: string | string[] }>)
        : undefined,
    };
  }
  return {
    type: 'fixed_time',
    timeOfDay: String(raw.timeOfDay ?? '08:00'),
    weekdays: Array.isArray(raw.weekdays) ? (raw.weekdays as number[]) : undefined,
  };
}
