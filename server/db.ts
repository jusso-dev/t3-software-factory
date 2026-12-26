import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type {
  Blueprint,
  BlueprintStage,
  FactoryApiKeySummary,
  FactoryEvent,
  FactoryJob,
  FactoryJobStageRun,
  JobStatus,
  ScheduleTrigger,
  UnifiedSchedule,
} from '../shared/types.js';
import { BUILTIN_BLUEPRINTS } from './factory/blueprints.js';

export interface LocalRepoRecord {
  id: string;
  title: string;
  workspaceRoot: string;
  repositoryDisplayName: string | null;
  remoteUrl: string | null;
  createdAt: string;
}

export interface FactoryScheduleRecord extends UnifiedSchedule {
  webhookSecret: string | null;
}

export class FactoryDatabase {
  private readonly db: DatabaseSync;

  constructor(dbPath: string) {
    fs.mkdirSync(path.dirname(dbPath), { recursive: true, mode: 0o700 });
    this.db = new DatabaseSync(dbPath);
    this.db.exec('PRAGMA journal_mode = WAL;');
    this.db.exec('PRAGMA foreign_keys = ON;');
    this.migrate();
    this.seedBlueprints();
  }

  private migrate(): void {
    this.db.exec(`
      CREATE TABLE IF NOT EXISTS settings (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL,
        updated_at TEXT NOT NULL
      );

      CREATE TABLE IF NOT EXISTS local_repos (
        id TEXT PRIMARY KEY,
        title TEXT NOT NULL,
        workspace_root TEXT NOT NULL UNIQUE,
        repository_display_name TEXT,
        remote_url TEXT,
        created_at TEXT NOT NULL
      );

      CREATE TABLE IF NOT EXISTS blueprints (
        id TEXT PRIMARY KEY,
        name TEXT NOT NULL,
        description TEXT NOT NULL,
        category TEXT NOT NULL,
        built_in INTEGER NOT NULL DEFAULT 0,
        default_worktree INTEGER NOT NULL DEFAULT 1,
        stages_json TEXT NOT NULL,
        created_at TEXT NOT NULL,
        updated_at TEXT NOT NULL
      );

      CREATE TABLE IF NOT EXISTS jobs (
        id TEXT PRIMARY KEY,
        title TEXT NOT NULL,
        repo_id TEXT,
        repo_name TEXT NOT NULL,
        repo_path TEXT,
        blueprint_id TEXT,
        blueprint_name TEXT,
        prompt TEXT NOT NULL,
        status TEXT NOT NULL,
        source TEXT NOT NULL,
        source_ref TEXT,
        environment_id TEXT,
        worktree_base TEXT,
        branch TEXT,
        provider_instance_id TEXT,
        model TEXT,
        model_options_json TEXT,
        runtime_mode TEXT,
        current_stage_index INTEGER NOT NULL DEFAULT 0,
        stages_json TEXT NOT NULL,
        thread_id TEXT,
        thread_link TEXT,
        output_summary TEXT,
        structured_output_json TEXT,
        error TEXT,
        created_at TEXT NOT NULL,
        started_at TEXT,
        completed_at TEXT,
        updated_at TEXT NOT NULL
      );

      CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);
      CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs(created_at DESC);

      CREATE TABLE IF NOT EXISTS schedules (
        id TEXT PRIMARY KEY,
        title TEXT NOT NULL,
        enabled INTEGER NOT NULL DEFAULT 1,
        repo_id TEXT,
        repo_name TEXT,
        repo_path TEXT,
        blueprint_id TEXT,
        prompt TEXT NOT NULL,
        trigger_json TEXT NOT NULL,
        worktree_base TEXT,
        branch_prefix TEXT,
        provider_instance_id TEXT,
        model TEXT,
        runtime_mode TEXT,
        environment_id TEXT,
        next_run_at TEXT,
        last_run_at TEXT,
        last_run_status TEXT,
        last_job_id TEXT,
        webhook_secret TEXT,
        created_at TEXT NOT NULL,
        updated_at TEXT NOT NULL
      );

      CREATE TABLE IF NOT EXISTS events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        type TEXT NOT NULL,
        severity TEXT NOT NULL,
        title TEXT NOT NULL,
        detail TEXT,
        job_id TEXT,
        schedule_id TEXT,
        thread_id TEXT,
        repo_name TEXT,
        created_at TEXT NOT NULL
      );

      CREATE INDEX IF NOT EXISTS idx_events_created_at ON events(id DESC);

      CREATE TABLE IF NOT EXISTS api_keys (
        id TEXT PRIMARY KEY,
        label TEXT NOT NULL,
        prefix TEXT NOT NULL,
        key_hash TEXT NOT NULL UNIQUE,
        role TEXT NOT NULL,
        created_at TEXT NOT NULL,
        last_used_at TEXT,
        revoked_at TEXT
      );
    `);
  }

  private seedBlueprints(): void {
    const now = new Date().toISOString();
    const stmt = this.db.prepare(`
      INSERT OR IGNORE INTO blueprints
      (id, name, description, category, built_in, default_worktree, stages_json, created_at, updated_at)
      VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?)
    `);
    for (const bp of BUILTIN_BLUEPRINTS) {
      stmt.run(
        bp.id,
        bp.name,
        bp.description,
        bp.category,
        bp.defaultWorktree ? 1 : 0,
        JSON.stringify(bp.stages),
        now,
        now,
      );
    }
  }

  public close(): void {
    this.db.close();
  }

  // ---- Settings ----

  public getSetting(key: string): string | null {
    const row = this.db.prepare('SELECT value FROM settings WHERE key = ?').get(key) as
      | { value: string }
      | undefined;
    return row ? row.value : null;
  }

  public setSetting(key: string, value: string): void {
    const now = new Date().toISOString();
    this.db
      .prepare(
        `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
         ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
      )
      .run(key, value, now);
  }

  // ---- Local Repos ----

  public listLocalRepos(): LocalRepoRecord[] {
    const rows = this.db
      .prepare('SELECT * FROM local_repos ORDER BY title COLLATE NOCASE ASC')
      .all() as Array<Record<string, unknown>>;
    return rows.map((r) => ({
      id: String(r.id),
      title: String(r.title),
      workspaceRoot: String(r.workspace_root),
      repositoryDisplayName: (r.repository_display_name as string | null) ?? null,
      remoteUrl: (r.remote_url as string | null) ?? null,
      createdAt: String(r.created_at),
    }));
  }

  public upsertLocalRepo(input: {
    id?: string;
    title: string;
    workspaceRoot: string;
    repositoryDisplayName?: string | null;
    remoteUrl?: string | null;
  }): LocalRepoRecord {
    const existing = this.db
      .prepare('SELECT * FROM local_repos WHERE workspace_root = ?')
      .get(input.workspaceRoot) as Record<string, unknown> | undefined;
    const id = existing ? String(existing.id) : input.id || `repo_${crypto.randomUUID().slice(0, 8)}`;
    const now = existing ? String(existing.created_at) : new Date().toISOString();
    this.db
      .prepare(
        `INSERT INTO local_repos (id, title, workspace_root, repository_display_name, remote_url, created_at)
         VALUES (?, ?, ?, ?, ?, ?)
         ON CONFLICT(workspace_root) DO UPDATE SET
           title = excluded.title,
           repository_display_name = COALESCE(excluded.repository_display_name, local_repos.repository_display_name),
           remote_url = COALESCE(excluded.remote_url, local_repos.remote_url)`,
      )
      .run(
        id,
        input.title,
        input.workspaceRoot,
        input.repositoryDisplayName ?? null,
        input.remoteUrl ?? null,
        now,
      );
    return {
      id,
      title: input.title,
      workspaceRoot: input.workspaceRoot,
      repositoryDisplayName: input.repositoryDisplayName ?? null,
      remoteUrl: input.remoteUrl ?? null,
      createdAt: now,
    };
  }

  public deleteLocalRepo(idOrPath: string): void {
    this.db
      .prepare('DELETE FROM local_repos WHERE id = ? OR workspace_root = ?')
      .run(idOrPath, idOrPath);
  }

  // ---- Blueprints ----

  public listBlueprints(): Blueprint[] {
    const rows = this.db
      .prepare('SELECT * FROM blueprints ORDER BY built_in DESC, name COLLATE NOCASE ASC')
      .all() as Array<Record<string, unknown>>;
    return rows.map(mapBlueprintRow);
  }

  public getBlueprint(id: string): Blueprint | null {
    const row = this.db.prepare('SELECT * FROM blueprints WHERE id = ?').get(id) as
      | Record<string, unknown>
      | undefined;
    return row ? mapBlueprintRow(row) : null;
  }

  public saveBlueprint(input: {
    id?: string;
    name: string;
    description: string;
    category: Blueprint['category'];
    defaultWorktree: boolean;
    stages: BlueprintStage[];
  }): Blueprint {
    const now = new Date().toISOString();
    const id =
      input.id?.trim() ||
      input.name
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-|-$/g, '') ||
      `bp-${crypto.randomUUID().slice(0, 8)}`;

    const existing = this.getBlueprint(id);
    this.db
      .prepare(
        `INSERT INTO blueprints
          (id, name, description, category, built_in, default_worktree, stages_json, created_at, updated_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
         ON CONFLICT(id) DO UPDATE SET
           name = excluded.name,
           description = excluded.description,
           category = excluded.category,
           default_worktree = excluded.default_worktree,
           stages_json = excluded.stages_json,
           updated_at = excluded.updated_at`,
      )
      .run(
        id,
        input.name,
        input.description,
        input.category,
        existing?.builtIn ? 1 : 0,
        input.defaultWorktree ? 1 : 0,
        JSON.stringify(input.stages),
        existing?.createdAt ?? now,
        now,
      );

    return this.getBlueprint(id)!;
  }

  public deleteBlueprint(id: string): boolean {
    const bp = this.getBlueprint(id);
    if (!bp || bp.builtIn) return false;
    this.db.prepare('DELETE FROM blueprints WHERE id = ?').run(id);
    return true;
  }

  // ---- Jobs ----

  public insertJob(job: FactoryJob): FactoryJob {
    this.db
      .prepare(
        `INSERT INTO jobs (
          id, title, repo_id, repo_name, repo_path, blueprint_id, blueprint_name,
          prompt, status, source, source_ref, environment_id, worktree_base, branch,
          provider_instance_id, model, model_options_json, runtime_mode,
          current_stage_index, stages_json, thread_id, thread_link,
          output_summary, structured_output_json, error,
          created_at, started_at, completed_at, updated_at
        ) VALUES (
          ?, ?, ?, ?, ?, ?, ?,
          ?, ?, ?, ?, ?, ?, ?,
          ?, ?, ?, ?,
          ?, ?, ?, ?,
          ?, ?, ?,
          ?, ?, ?, ?
        )`,
      )
      .run(
        job.id,
        job.title,
        job.repoId,
        job.repoName,
        job.repoPath,
        job.blueprintId,
        job.blueprintName,
        job.prompt,
        job.status,
        job.source,
        job.sourceRef,
        job.environmentId,
        job.worktreeBase,
        job.branch,
        job.providerInstanceId,
        job.model,
        job.modelOptions ? JSON.stringify(job.modelOptions) : null,
        job.runtimeMode,
        job.currentStageIndex,
        JSON.stringify(job.stages),
        job.threadId,
        job.threadLink,
        job.outputSummary,
        job.structuredOutput !== null ? JSON.stringify(job.structuredOutput) : null,
        job.error,
        job.createdAt,
        job.startedAt,
        job.completedAt,
        job.updatedAt,
      );
    return job;
  }

  public updateJob(job: FactoryJob): FactoryJob {
    job.updatedAt = new Date().toISOString();
    this.db
      .prepare(
        `UPDATE jobs SET
          status = ?, current_stage_index = ?, stages_json = ?,
          thread_id = ?, thread_link = ?, output_summary = ?,
          structured_output_json = ?, error = ?,
          started_at = ?, completed_at = ?, updated_at = ?
        WHERE id = ?`,
      )
      .run(
        job.status,
        job.currentStageIndex,
        JSON.stringify(job.stages),
        job.threadId,
        job.threadLink,
        job.outputSummary,
        job.structuredOutput !== null ? JSON.stringify(job.structuredOutput) : null,
        job.error,
        job.startedAt,
        job.completedAt,
        job.updatedAt,
        job.id,
      );
    return job;
  }

  public getJob(id: string): FactoryJob | null {
    const row = this.db.prepare('SELECT * FROM jobs WHERE id = ?').get(id) as
      | Record<string, unknown>
      | undefined;
    return row ? mapJobRow(row) : null;
  }

  public listJobs(opts?: {
    status?: JobStatus[];
    repoId?: string;
    limit?: number;
  }): FactoryJob[] {
    const clauses: string[] = [];
    const params: Array<string | number> = [];

    if (opts?.status?.length) {
      clauses.push(`status IN (${opts.status.map(() => '?').join(', ')})`);
      params.push(...opts.status);
    }
    if (opts?.repoId) {
      clauses.push('(repo_id = ? OR repo_path = ? OR repo_name = ?)');
      params.push(opts.repoId, opts.repoId, opts.repoId);
    }

    const where = clauses.length > 0 ? `WHERE ${clauses.join(' AND ')}` : '';
    const limit = Math.max(1, Math.min(500, opts?.limit ?? 100));
    params.push(limit);

    const rows = this.db
      .prepare(`SELECT * FROM jobs ${where} ORDER BY created_at DESC LIMIT ?`)
      .all(...params) as Array<Record<string, unknown>>;
    return rows.map(mapJobRow);
  }

  // ---- Factory Schedules ----

  public listFactorySchedules(factoryBaseUrl = ''): FactoryScheduleRecord[] {
    const rows = this.db
      .prepare('SELECT * FROM schedules ORDER BY created_at DESC')
      .all() as Array<Record<string, unknown>>;
    return rows.map((r) => mapScheduleRow(r, factoryBaseUrl));
  }

  public getFactorySchedule(id: string, factoryBaseUrl = ''): FactoryScheduleRecord | null {
    const row = this.db.prepare('SELECT * FROM schedules WHERE id = ?').get(id) as
      | Record<string, unknown>
      | undefined;
    return row ? mapScheduleRow(row, factoryBaseUrl) : null;
  }

  public insertFactorySchedule(input: {
    id: string;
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
    webhookSecret: string | null;
  }, factoryBaseUrl = ''): FactoryScheduleRecord {
    const now = new Date().toISOString();
    this.db
      .prepare(
        `INSERT INTO schedules (
          id, title, enabled, repo_id, repo_name, repo_path, blueprint_id,
          prompt, trigger_json, worktree_base, branch_prefix,
          provider_instance_id, model, runtime_mode, environment_id,
          next_run_at, last_run_at, last_run_status, last_job_id,
          webhook_secret, created_at, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL, ?, ?, ?)`,
      )
      .run(
        input.id,
        input.title,
        input.enabled ? 1 : 0,
        input.repoId,
        input.repoName,
        input.repoPath,
        input.blueprintId,
        input.prompt,
        JSON.stringify(input.trigger),
        input.worktreeBase,
        input.branchPrefix,
        input.providerInstanceId,
        input.model,
        input.runtimeMode,
        input.environmentId,
        input.nextRunAt,
        input.webhookSecret,
        now,
        now,
      );
    return this.getFactorySchedule(input.id, factoryBaseUrl)!;
  }

  public updateFactorySchedule(
    id: string,
    patch: Partial<{
      title: string;
      enabled: boolean;
      prompt: string;
      blueprintId: string | null;
      trigger: ScheduleTrigger;
      worktreeBase: string | null;
      branchPrefix: string | null;
      providerInstanceId: string | null;
      model: string | null;
      runtimeMode: string | null;
      nextRunAt: string | null;
      lastRunAt: string | null;
      lastRunStatus: string | null;
      lastJobId: string | null;
    }>,
    factoryBaseUrl = '',
  ): FactoryScheduleRecord | null {
    const existing = this.getFactorySchedule(id, factoryBaseUrl);
    if (!existing) return null;

    const now = new Date().toISOString();
    this.db
      .prepare(
        `UPDATE schedules SET
          title = ?, enabled = ?, prompt = ?, blueprint_id = ?, trigger_json = ?,
          worktree_base = ?, branch_prefix = ?, provider_instance_id = ?, model = ?,
          runtime_mode = ?, next_run_at = ?, last_run_at = ?, last_run_status = ?,
          last_job_id = ?, updated_at = ?
        WHERE id = ?`,
      )
      .run(
        patch.title ?? existing.title,
        (patch.enabled ?? existing.enabled) ? 1 : 0,
        patch.prompt ?? existing.prompt,
        patch.blueprintId !== undefined ? patch.blueprintId : existing.blueprintId,
        JSON.stringify(patch.trigger ?? existing.trigger),
        patch.worktreeBase !== undefined ? patch.worktreeBase : existing.worktreeBase,
        patch.branchPrefix !== undefined ? patch.branchPrefix : existing.branchPrefix,
        patch.providerInstanceId !== undefined ? patch.providerInstanceId : existing.providerInstanceId,
        patch.model !== undefined ? patch.model : existing.model,
        patch.runtimeMode !== undefined ? patch.runtimeMode : existing.runtimeMode,
        patch.nextRunAt !== undefined ? patch.nextRunAt : existing.nextRunAt,
        patch.lastRunAt !== undefined ? patch.lastRunAt : existing.lastRunAt,
        patch.lastRunStatus !== undefined ? patch.lastRunStatus : existing.lastRunStatus,
        patch.lastJobId !== undefined ? patch.lastJobId : existing.lastJobId,
        now,
        id,
      );
    return this.getFactorySchedule(id, factoryBaseUrl);
  }

  public deleteFactorySchedule(id: string): boolean {
    const res = this.db.prepare('DELETE FROM schedules WHERE id = ?').run(id);
    return Number(res.changes) > 0;
  }

  // ---- Events ----

  public addEvent(input: {
    type: string;
    severity: FactoryEvent['severity'];
    title: string;
    detail?: string | null;
    jobId?: string | null;
    scheduleId?: string | null;
    threadId?: string | null;
    repoName?: string | null;
  }): FactoryEvent {
    const now = new Date().toISOString();
    const res = this.db
      .prepare(
        `INSERT INTO events (type, severity, title, detail, job_id, schedule_id, thread_id, repo_name, created_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      )
      .run(
        input.type,
        input.severity,
        input.title,
        input.detail ?? null,
        input.jobId ?? null,
        input.scheduleId ?? null,
        input.threadId ?? null,
        input.repoName ?? null,
        now,
      );
    return {
      id: Number(res.lastInsertRowid),
      type: input.type,
      severity: input.severity,
      title: input.title,
      detail: input.detail ?? null,
      jobId: input.jobId ?? null,
      scheduleId: input.scheduleId ?? null,
      threadId: input.threadId ?? null,
      repoName: input.repoName ?? null,
      createdAt: now,
    };
  }

  public listEvents(limit = 60): FactoryEvent[] {
    const rows = this.db
      .prepare('SELECT * FROM events ORDER BY id DESC LIMIT ?')
      .all(Math.max(1, Math.min(250, limit))) as Array<Record<string, unknown>>;
    return rows.map((r) => ({
      id: Number(r.id),
      type: String(r.type),
      severity: String(r.severity) as FactoryEvent['severity'],
      title: String(r.title),
      detail: (r.detail as string | null) ?? null,
      jobId: (r.job_id as string | null) ?? null,
      scheduleId: (r.schedule_id as string | null) ?? null,
      threadId: (r.thread_id as string | null) ?? null,
      repoName: (r.repo_name as string | null) ?? null,
      createdAt: String(r.created_at),
    }));
  }

  // ---- API Keys ----

  public createApiKey(
    label: string,
    role: FactoryApiKeySummary['role'] = 'operator',
  ): { key: FactoryApiKeySummary; plaintextToken: string } {
    const id = `key_${crypto.randomUUID().slice(0, 8)}`;
    const randomPart = crypto.randomBytes(24).toString('base64url');
    const plaintextToken = `t3f_${randomPart}`;
    const prefix = plaintextToken.slice(0, 12);
    const keyHash = crypto.createHash('sha256').update(plaintextToken).digest('hex');
    const now = new Date().toISOString();

    this.db
      .prepare(
        `INSERT INTO api_keys (id, label, prefix, key_hash, role, created_at)
         VALUES (?, ?, ?, ?, ?, ?)`,
      )
      .run(id, label, prefix, keyHash, role, now);

    return {
      key: {
        id,
        label,
        prefix,
        role,
        createdAt: now,
        lastUsedAt: null,
        revokedAt: null,
      },
      plaintextToken,
    };
  }

  public listApiKeys(): FactoryApiKeySummary[] {
    const rows = this.db
      .prepare('SELECT id, label, prefix, role, created_at, last_used_at, revoked_at FROM api_keys ORDER BY created_at DESC')
      .all() as Array<Record<string, unknown>>;
    return rows.map((r) => ({
      id: String(r.id),
      label: String(r.label),
      prefix: String(r.prefix),
      role: String(r.role) as FactoryApiKeySummary['role'],
      createdAt: String(r.created_at),
      lastUsedAt: (r.last_used_at as string | null) ?? null,
      revokedAt: (r.revoked_at as string | null) ?? null,
    }));
  }

  public hasActiveApiKeys(): boolean {
    const row = this.db
      .prepare('SELECT COUNT(*) as cnt FROM api_keys WHERE revoked_at IS NULL')
      .get() as { cnt: number };
    return Number(row.cnt) > 0;
  }

  public verifyApiKey(token: string): { id: string; role: FactoryApiKeySummary['role']; label: string } | null {
    const keyHash = crypto.createHash('sha256').update(token).digest('hex');
    const row = this.db
      .prepare('SELECT id, label, role FROM api_keys WHERE key_hash = ? AND revoked_at IS NULL')
      .get(keyHash) as { id: string; label: string; role: FactoryApiKeySummary['role'] } | undefined;
    if (!row) return null;
    this.db
      .prepare('UPDATE api_keys SET last_used_at = ? WHERE id = ?')
      .run(new Date().toISOString(), row.id);
    return row;
  }

  public revokeApiKey(id: string): boolean {
    const res = this.db
      .prepare('UPDATE api_keys SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL')
      .run(new Date().toISOString(), id);
    return Number(res.changes) > 0;
  }
}

function mapBlueprintRow(r: Record<string, unknown>): Blueprint {
  return {
    id: String(r.id),
    name: String(r.name),
    description: String(r.description),
    category: String(r.category) as Blueprint['category'],
    builtIn: Boolean(r.built_in),
    defaultWorktree: Boolean(r.default_worktree),
    stages: JSON.parse(String(r.stages_json)) as BlueprintStage[],
    createdAt: String(r.created_at),
    updatedAt: String(r.updated_at),
  };
}

function mapJobRow(r: Record<string, unknown>): FactoryJob {
  return {
    id: String(r.id),
    title: String(r.title),
    repoId: (r.repo_id as string | null) ?? null,
    repoName: String(r.repo_name),
    repoPath: (r.repo_path as string | null) ?? null,
    blueprintId: (r.blueprint_id as string | null) ?? null,
    blueprintName: (r.blueprint_name as string | null) ?? null,
    prompt: String(r.prompt),
    status: String(r.status) as JobStatus,
    source: String(r.source) as FactoryJob['source'],
    sourceRef: (r.source_ref as string | null) ?? null,
    environmentId: (r.environment_id as string | null) ?? null,
    worktreeBase: (r.worktree_base as string | null) ?? null,
    branch: (r.branch as string | null) ?? null,
    providerInstanceId: (r.provider_instance_id as string | null) ?? null,
    model: (r.model as string | null) ?? null,
    modelOptions: r.model_options_json
      ? (JSON.parse(String(r.model_options_json)) as Record<string, string | boolean>)
      : null,
    runtimeMode: (r.runtime_mode as string | null) ?? null,
    currentStageIndex: Number(r.current_stage_index ?? 0),
    stages: JSON.parse(String(r.stages_json)) as FactoryJobStageRun[],
    threadId: (r.thread_id as string | null) ?? null,
    threadLink: (r.thread_link as string | null) ?? null,
    outputSummary: (r.output_summary as string | null) ?? null,
    structuredOutput: r.structured_output_json ? JSON.parse(String(r.structured_output_json)) : null,
    error: (r.error as string | null) ?? null,
    createdAt: String(r.created_at),
    startedAt: (r.started_at as string | null) ?? null,
    completedAt: (r.completed_at as string | null) ?? null,
    updatedAt: String(r.updated_at),
  };
}

function mapScheduleRow(r: Record<string, unknown>, factoryBaseUrl: string): FactoryScheduleRecord {
  const trigger = JSON.parse(String(r.trigger_json)) as ScheduleTrigger;
  const id = String(r.id);
  const webhookSecret = (r.webhook_secret as string | null) ?? null;
  if (trigger.type === 'webhook') {
    trigger.secretConfigured = Boolean(webhookSecret);
  }
  return {
    id,
    backend: 'factory',
    title: String(r.title),
    enabled: Boolean(r.enabled),
    repoId: (r.repo_id as string | null) ?? null,
    repoName: (r.repo_name as string | null) ?? null,
    repoPath: (r.repo_path as string | null) ?? null,
    blueprintId: (r.blueprint_id as string | null) ?? null,
    prompt: String(r.prompt),
    trigger,
    worktreeBase: (r.worktree_base as string | null) ?? null,
    branchPrefix: (r.branch_prefix as string | null) ?? null,
    providerInstanceId: (r.provider_instance_id as string | null) ?? null,
    model: (r.model as string | null) ?? null,
    runtimeMode: (r.runtime_mode as string | null) ?? null,
    environmentId: (r.environment_id as string | null) ?? null,
    nextRunAt: (r.next_run_at as string | null) ?? null,
    lastRunAt: (r.last_run_at as string | null) ?? null,
    lastRunStatus: (r.last_run_status as string | null) ?? null,
    lastJobId: (r.last_job_id as string | null) ?? null,
    boundThreadId: null,
    webhookUrl:
      trigger.type === 'webhook' && factoryBaseUrl
        ? `${factoryBaseUrl.replace(/\/+$/, '')}/api/webhooks/${id}`
        : null,
    webhookSecret,
    createdAt: String(r.created_at),
    updatedAt: String(r.updated_at),
  };
}
