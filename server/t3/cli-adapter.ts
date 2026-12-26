import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import type {
  LinkedEnvironmentSummary,
  T3ThreadDetail,
  T3ThreadSummary,
  WorkflowRunSummary,
} from '../../shared/types.js';

const execFileAsync = promisify(execFile);

export interface CliStatusResult {
  available: boolean;
  version: string | null;
  serviceInstalled: boolean | null;
  connectEnabled: boolean | null;
  lanEnabled: boolean | null;
  mcpUrl: string | null;
  error: string | null;
}

export class T3CliAdapter {
  private readonly bin: string;
  private readonly baseDir: string | null;

  constructor(bin = 't3', baseDir: string | null = null) {
    this.bin = bin;
    this.baseDir = baseDir;
  }

  private withBaseDir(args: string[]): string[] {
    if (!this.baseDir) return args;
    return [...args, '--base-dir', this.baseDir];
  }

  private async run(
    args: string[],
    timeoutMs = 25_000,
  ): Promise<{ stdout: string; stderr: string }> {
    const { stdout, stderr } = await execFileAsync(this.bin, args, {
      timeout: timeoutMs,
      maxBuffer: 10 * 1024 * 1024,
      env: process.env,
    });
    return { stdout: stdout.trim(), stderr: stderr.trim() };
  }

  public async checkStatus(): Promise<CliStatusResult> {
    try {
      const [{ stdout: statusOut }, mcpUrlRes] = await Promise.all([
        this.run(this.withBaseDir(['status', '--json']), 12_000),
        this.run(this.withBaseDir(['mcp', 'url', '--json']), 12_000).catch(() => null),
      ]);

      const status = JSON.parse(statusOut) as {
        service?: { installed?: boolean; installedVersion?: string };
        connect?: { enabled?: boolean };
        lan?: { enabled?: boolean };
      };

      let mcpUrl: string | null = null;
      if (mcpUrlRes?.stdout) {
        try {
          const parsed = JSON.parse(mcpUrlRes.stdout) as { url?: string };
          if (parsed.url) mcpUrl = parsed.url;
        } catch {
          // Ignore non-JSON
        }
      }

      return {
        available: true,
        version: status.service?.installedVersion ?? null,
        serviceInstalled: status.service?.installed ?? null,
        connectEnabled: status.connect?.enabled ?? null,
        lanEnabled: status.lan?.enabled ?? null,
        mcpUrl,
        error: null,
      };
    } catch (err) {
      return {
        available: false,
        version: null,
        serviceInstalled: null,
        connectEnabled: null,
        lanEnabled: null,
        mcpUrl: null,
        error: err instanceof Error ? err.message : String(err),
      };
    }
  }

  public async listThreads(projectRef: string): Promise<T3ThreadSummary[]> {
    const { stdout } = await this.run(
      this.withBaseDir(['thread', 'list', '--project', projectRef, '--json']),
      20_000,
    );
    if (!stdout) return [];
    const raw = JSON.parse(stdout) as Array<Record<string, unknown>>;
    return raw.map((t) => normalizeThread(t));
  }

  public async showThread(threadId: string, messages = 30): Promise<T3ThreadDetail> {
    const { stdout } = await this.run(
      this.withBaseDir(['thread', 'show', threadId, '--messages', String(messages), '--json']),
      20_000,
    );
    const parsed = JSON.parse(stdout) as {
      thread: Record<string, unknown>;
      messages?: Array<{ role?: string; runId?: string; text?: string }>;
      error?: string | null;
    };
    return {
      thread: normalizeThread(parsed.thread),
      messages: (parsed.messages ?? []).map((m, idx) => ({
        id: `cli-msg-${idx}`,
        role: m.role || 'assistant',
        type: m.role === 'user' ? 'user_message' : 'assistant_message',
        runId: m.runId ?? null,
        text: m.text ?? '',
        timestamp: null,
        status: null,
      })),
      recentRuns: [],
      source: 'cli',
    };
  }

  public async startThread(opts: {
    project: string;
    message: string;
    title?: string;
    worktree?: string | null;
    branch?: string | null;
    provider?: string | null;
    model?: string | null;
    options?: Record<string, string | boolean> | null;
  }): Promise<{ threadId: string; link: string | null; raw: Record<string, unknown> }> {
    const args: string[] = ['thread', 'start'];
    if (opts.title) args.push('--title', opts.title);
    if (opts.worktree) args.push('--worktree', opts.worktree);
    if (opts.branch) args.push('--branch', opts.branch);
    if (opts.provider && opts.model) {
      args.push('--provider', opts.provider, '--model', opts.model);
      if (opts.options) {
        for (const [k, v] of Object.entries(opts.options)) {
          args.push('--option', `${k}=${String(v)}`);
        }
      }
    }
    args.push('--json');
    const finalArgs = [...this.withBaseDir(args), opts.project, opts.message];
    const { stdout } = await this.run(finalArgs, 45_000);
    const parsed = JSON.parse(stdout) as Record<string, unknown>;
    const threadId =
      (parsed.threadId as string) ||
      (parsed.id as string) ||
      ((parsed.thread as Record<string, unknown> | undefined)?.threadId as string);
    if (!threadId) {
      throw new Error(`t3 thread start did not return a threadId: ${stdout.slice(0, 200)}`);
    }
    const link =
      (parsed.link as string | null) ??
      ((parsed.thread as Record<string, unknown> | undefined)?.link as string | null) ??
      null;
    return { threadId, link, raw: parsed };
  }

  public async sendThread(threadId: string, message: string): Promise<Record<string, unknown>> {
    const finalArgs = [...this.withBaseDir(['thread', 'send', '--json']), threadId, message];
    const { stdout } = await this.run(finalArgs, 30_000);
    try {
      return JSON.parse(stdout) as Record<string, unknown>;
    } catch {
      return { ok: true, output: stdout };
    }
  }

  public async addProject(workspacePath: string, title?: string): Promise<{ output: string }> {
    const args = ['project', 'add'];
    if (title) args.push('--title', title);
    const finalArgs = [...this.withBaseDir(args), workspacePath];
    const { stdout } = await this.run(finalArgs, 20_000);
    return { output: stdout };
  }

  public async removeProject(projectRef: string): Promise<{ output: string }> {
    const finalArgs = [...this.withBaseDir(['project', 'remove']), projectRef];
    const { stdout } = await this.run(finalArgs, 20_000);
    return { output: stdout };
  }

  public async listEnvironments(): Promise<LinkedEnvironmentSummary[]> {
    const { stdout } = await this.run(this.withBaseDir(['environment', 'list']), 15_000);
    if (!stdout) return [];
    const blocks = stdout.split(/\n\s*\n/).map((b) => b.trim()).filter(Boolean);
    const results: LinkedEnvironmentSummary[] = [];
    for (const block of blocks) {
      const lines = block.split('\n').map((l) => l.trim());
      const headerMatch = /^(.+?)\s+\(([^)]+)\)$/.exec(lines[0] || '');
      if (!headerMatch) continue;
      const statusLine = lines[1] || '';
      const statusMatch = /^([^,]+),\s*access\s+([^,]+)(?:,\s*expires\s+(.+))?$/i.exec(statusLine);
      results.push({
        label: headerMatch[1].trim(),
        environmentId: headerMatch[2].trim(),
        status: statusMatch?.[1]?.trim() || 'unknown',
        access: statusMatch?.[2]?.trim() || null,
        expiresAt: statusMatch?.[3]?.trim() || null,
        url: lines[2] || null,
        lastError: null,
      });
    }
    return results;
  }

  public async listWorkflows(opts?: {
    status?: string;
    limit?: number;
  }): Promise<{ enabled: boolean; runs: WorkflowRunSummary[]; message?: string }> {
    const args = ['workflow', 'list', '--json'];
    if (opts?.status) args.push('--status', opts.status);
    if (opts?.limit) args.push('--limit', String(opts.limit));
    try {
      const { stdout, stderr } = await this.run(this.withBaseDir(args), 15_000);
      const combined = `${stdout}\n${stderr}`;
      if (/workflows are off/i.test(combined)) {
        return { enabled: false, runs: [], message: combined.trim() };
      }
      if (!stdout) return { enabled: true, runs: [] };
      const parsed = JSON.parse(stdout) as unknown;
      const arr = Array.isArray(parsed)
        ? parsed
        : ((parsed as { runs?: unknown[] }).runs ?? []);
      return {
        enabled: true,
        runs: arr.map((r) => {
          const item = r as Record<string, unknown>;
          return {
            id: String(item.id ?? item.runId ?? ''),
            workflow: String(item.workflow ?? item.name ?? 'workflow'),
            key: (item.key as string | null) ?? null,
            status: String(item.status ?? 'unknown'),
            createdAt: (item.createdAt as string | null) ?? null,
            updatedAt: (item.updatedAt as string | null) ?? null,
            subject: (item.subject as string | null) ?? null,
            tags: Array.isArray(item.tags) ? (item.tags as string[]) : [],
            raw: item,
          };
        }),
      };
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      if (/workflows are off/i.test(msg)) {
        return { enabled: false, runs: [], message: msg };
      }
      throw err;
    }
  }

  public async startWorkflow(
    workflow: string,
    key: string,
    input: Record<string, unknown> = {},
  ): Promise<Record<string, unknown>> {
    const args = this.withBaseDir([
      'workflow',
      'start',
      '--key',
      key,
      '--input',
      JSON.stringify(input),
      '--json',
      workflow,
    ]);
    const { stdout } = await this.run(args, 20_000);
    return JSON.parse(stdout) as Record<string, unknown>;
  }

  public async signalWorkflow(opts: {
    runId: string;
    wait: string;
    value: unknown;
    id?: string;
  }): Promise<{ ok: boolean; output: string }> {
    const args = ['workflow', 'signal', '--run', opts.runId, '--wait', opts.wait];
    if (opts.id) args.push('--id', opts.id);
    const finalArgs = [...this.withBaseDir(args), JSON.stringify(opts.value)];
    const { stdout } = await this.run(finalArgs, 15_000);
    return { ok: true, output: stdout };
  }

  public async listWorkflowQuestions(): Promise<Array<Record<string, unknown>>> {
    try {
      const { stdout, stderr } = await this.run(
        this.withBaseDir(['workflow', 'questions', '--json']),
        15_000,
      );
      if (/workflows are off/i.test(`${stdout}\n${stderr}`) || !stdout) return [];
      const parsed = JSON.parse(stdout) as unknown;
      return Array.isArray(parsed) ? (parsed as Array<Record<string, unknown>>) : [];
    } catch {
      return [];
    }
  }
}

export function normalizeThread(raw: Record<string, unknown>): T3ThreadSummary {
  return {
    threadId: String(raw.threadId ?? raw.id ?? ''),
    projectId: (raw.projectId as string | null) ?? null,
    title: String(raw.title ?? 'Untitled thread'),
    link: (raw.link as string | null) ?? null,
    createdBy: (raw.createdBy as string | null) ?? null,
    creationSource: (raw.creationSource as string | null) ?? null,
    status: String(raw.status ?? 'idle'),
    latestRunId: (raw.latestRunId as string | null) ?? null,
    providerInstanceId: (raw.providerInstanceId as string | null) ?? null,
    model: (raw.model as string | null) ?? null,
    runtimeMode: (raw.runtimeMode as string | null) ?? null,
    interactionMode: (raw.interactionMode as string | null) ?? null,
    branch: (raw.branch as string | null) ?? null,
    worktreePath: (raw.worktreePath as string | null) ?? null,
    pullRequestCount: Number(raw.pullRequestCount ?? 0),
    openPullRequestCount: Number(raw.openPullRequestCount ?? 0),
    settled: Boolean(raw.settled),
    snoozed: Boolean(raw.snoozed),
    pinned: Boolean(raw.pinned),
    waitingForInput: Boolean(raw.waitingForInput),
    blockedOnThreadWait: Boolean(raw.blockedOnThreadWait),
    itemCount: Number(raw.itemCount ?? 0),
    createdAt: (raw.createdAt as string | null) ?? null,
    updatedAt: (raw.updatedAt as string | null) ?? null,
  };
}
