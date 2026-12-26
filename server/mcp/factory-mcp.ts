import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { z } from 'zod';
import type { ScheduleTrigger } from '../../shared/types.js';
import type { FactoryDatabase } from '../db.js';
import type { FactoryEngine } from '../factory/engine.js';
import type { HybridT3Bridge } from '../t3/hybrid-bridge.js';

function jsonResult(data: unknown) {
  return {
    content: [{ type: 'text' as const, text: JSON.stringify(data, null, 2) }],
  };
}

function errorResult(err: unknown) {
  return {
    isError: true,
    content: [
      {
        type: 'text' as const,
        text: err instanceof Error ? err.message : String(err),
      },
    ],
  };
}

export function createFactoryMcpServer(deps: {
  engine: FactoryEngine;
  bridge: HybridT3Bridge;
  db: FactoryDatabase;
}): McpServer {
  const { engine, bridge, db } = deps;
  const server = new McpServer({
    name: 't3-software-factory',
    version: '0.1.0',
  });

  server.tool(
    'factory_status',
    'Get overall T3 Software Factory health, T3 Code connection mode (mcp+cli / mcp / cli), active jobs, schedules, and concurrency config.',
    {},
    async () => {
      try {
        const overview = await engine.getOverview();
        return jsonResult({
          connection: overview.connection,
          config: overview.config,
          counts: overview.counts,
        });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_repos_list',
    'List code repositories registered in T3 Code / Software Factory.',
    {
      environmentId: z.string().optional().describe('Optional linked T3 environment ID'),
    },
    async ({ environmentId }) => {
      try {
        const repos = await bridge.listRepos(environmentId);
        return jsonResult({ count: repos.length, repos });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_repo_register',
    'Register a local repository directory on the T3 Code host so jobs and schedules can target it.',
    {
      title: z.string().min(1),
      workspaceRoot: z.string().min(1).describe('Absolute path to repo directory on the T3 host'),
      createIfMissing: z.boolean().optional(),
      environmentId: z.string().optional(),
    },
    async (args) => {
      try {
        const repo = await bridge.registerRepo(args);
        return jsonResult(repo);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_repo_clone',
    'Clone a git repository onto the T3 Code host and register it as a Factory repo.',
    {
      remoteUrl: z.string().optional(),
      repository: z.string().optional().describe('owner/repo slug when using GitHub provider'),
      destinationPath: z.string().min(1),
      title: z.string().optional(),
      environmentId: z.string().optional(),
    },
    async (args) => {
      try {
        const repo = await bridge.cloneAndRegisterRepo(args);
        return jsonResult(repo);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_capabilities',
    'List available T3 Code providers, models, model options, and linked environments.',
    {
      refresh: z.boolean().optional(),
    },
    async ({ refresh }) => {
      try {
        const [caps, environments] = await Promise.all([
          bridge.getCapabilities(Boolean(refresh)),
          bridge.listLinkedEnvironments(),
        ]);
        return jsonResult({ ...caps, environments });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_blueprints_list',
    'List reusable Software Factory multi-stage pipeline blueprints (e.g. feature-to-pr, bugfix-worktree, nightly-repo-sweep, security-audit).',
    {},
    async () => {
      try {
        return jsonResult({ blueprints: db.listBlueprints() });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_dispatch_job',
    'Dispatch a single task or multi-stage blueprint pipeline to a code repository on the hosted T3 Code server.',
    {
      repo: z.string().min(1).describe('Repo ID, exact title, owner/name, or absolute workspace path'),
      prompt: z.string().min(1).describe('Task instructions for the agent'),
      title: z.string().optional(),
      blueprintId: z.string().optional().describe('Optional blueprint ID such as feature-to-pr or security-audit'),
      worktreeBase: z.string().nullable().optional().describe('Git ref to branch an isolated worktree from (e.g. main or origin/main). Null runs in root.'),
      branch: z.string().optional().describe('Branch name for the new worktree'),
      providerInstanceId: z.string().optional().describe('T3 provider instance ID (e.g. claude-subscription-pool, antigravity)'),
      model: z.string().optional().describe('Model slug for the chosen provider'),
      runtimeMode: z.enum(['approval-required', 'auto-accept-edits', 'auto', 'full-access']).optional(),
      environmentId: z.string().optional(),
    },
    async (args) => {
      try {
        const job = await engine.dispatchJob({
          repoId: args.repo,
          repoPath: args.repo.startsWith('/') ? args.repo : null,
          repoName: args.repo,
          prompt: args.prompt,
          title: args.title,
          blueprintId: args.blueprintId ?? null,
          worktreeBase: args.worktreeBase,
          branch: args.branch ?? null,
          providerInstanceId: args.providerInstanceId ?? null,
          model: args.model ?? null,
          runtimeMode: args.runtimeMode ?? 'full-access',
          environmentId: args.environmentId ?? null,
          source: 'mcp',
        });
        return jsonResult(job);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_sweep_repos',
    'Fan out the same command or blueprint across multiple code repositories simultaneously.',
    {
      repos: z.array(z.string().min(1)).min(1).max(30),
      prompt: z.string().min(1),
      blueprintId: z.string().optional(),
      titlePrefix: z.string().optional(),
      worktreeBase: z.string().nullable().optional(),
      providerInstanceId: z.string().optional(),
      model: z.string().optional(),
      runtimeMode: z.enum(['approval-required', 'auto-accept-edits', 'auto', 'full-access']).optional(),
    },
    async (args) => {
      try {
        const jobs = await engine.sweepRepos({
          repoIds: args.repos,
          prompt: args.prompt,
          blueprintId: args.blueprintId ?? null,
          titlePrefix: args.titlePrefix,
          worktreeBase: args.worktreeBase,
          providerInstanceId: args.providerInstanceId ?? null,
          model: args.model ?? null,
          runtimeMode: args.runtimeMode ?? 'full-access',
          source: 'mcp',
        });
        return jsonResult({ count: jobs.length, jobs });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_jobs_list',
    'List Software Factory jobs, newest first, optionally filtered by status or repository.',
    {
      status: z
        .array(
          z.enum(['queued', 'dispatching', 'running', 'waiting_input', 'succeeded', 'failed', 'cancelled']),
        )
        .optional(),
      repo: z.string().optional(),
      limit: z.number().int().min(1).max(200).optional(),
    },
    async ({ status, repo, limit }) => {
      try {
        const jobs = db.listJobs({ status, repoId: repo, limit: limit ?? 50 });
        return jsonResult({ count: jobs.length, jobs });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_job_get',
    'Get detailed status, stage progress, and thread link for a specific Factory job.',
    {
      jobId: z.string().min(1),
    },
    async ({ jobId }) => {
      try {
        const job = db.getJob(jobId);
        if (!job) return errorResult(`Job "${jobId}" not found.`);
        return jsonResult(job);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_job_logs',
    'Read the live T3 Code message transcript for a Factory job.',
    {
      jobId: z.string().min(1),
      limit: z.number().int().min(1).max(100).optional(),
    },
    async ({ jobId, limit }) => {
      try {
        const job = db.getJob(jobId);
        if (!job) return errorResult(`Job "${jobId}" not found.`);
        if (!job.threadId) return jsonResult({ job, messages: [], note: 'Job has not launched a T3 thread yet.' });
        const detail = await bridge.readThread(job.threadId, {
          limit: limit ?? 30,
          environmentId: job.environmentId ?? undefined,
        });
        return jsonResult({ job, thread: detail.thread, messages: detail.messages });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_job_send',
    'Send a follow-up instruction, steering note, or answer to a running or waiting Factory job.',
    {
      jobId: z.string().min(1),
      message: z.string().min(1),
      mode: z.enum(['auto', 'queue', 'steer', 'restart']).optional(),
    },
    async ({ jobId, message, mode }) => {
      try {
        const job = await engine.sendToJob(jobId, message, mode ?? 'auto');
        return jsonResult(job);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_job_cancel',
    'Cancel a queued, running, or waiting Factory job (and interrupt its T3 thread when possible).',
    {
      jobId: z.string().min(1),
      reason: z.string().optional(),
    },
    async ({ jobId, reason }) => {
      try {
        const job = await engine.cancelJob(jobId, reason);
        return jsonResult(job);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_threads_list',
    'List live T3 Code threads across repositories (including threads started outside the Factory).',
    {
      projectId: z.string().optional(),
      statuses: z.array(z.string()).optional(),
      limit: z.number().int().min(1).max(100).optional(),
      environmentId: z.string().optional(),
    },
    async (args) => {
      try {
        const res = await bridge.listThreads(args);
        return jsonResult(res);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_thread_read',
    'Read messages or activity from any T3 Code thread by threadId.',
    {
      threadId: z.string().min(1),
      view: z.enum(['messages', 'activity']).optional(),
      limit: z.number().int().min(1).max(100).optional(),
      environmentId: z.string().optional(),
    },
    async ({ threadId, view, limit, environmentId }) => {
      try {
        const detail = await bridge.readThread(threadId, { view, limit, environmentId });
        return jsonResult(detail);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_thread_send',
    'Send a message to any T3 Code thread (queue, steer, auto, or restart).',
    {
      threadId: z.string().min(1),
      message: z.string().min(1),
      mode: z.enum(['auto', 'queue', 'steer', 'restart']).optional(),
      freshContext: z.boolean().optional(),
      environmentId: z.string().optional(),
    },
    async ({ threadId, message, mode, freshContext, environmentId }) => {
      try {
        const res = await bridge.sendThreadMessage(threadId, message, {
          mode,
          freshContext,
          environmentId,
        });
        return jsonResult(res);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_schedules_list',
    'List all scheduled repo actions (both Factory cron/blueprint/webhook schedules and native T3 Code schedules).',
    {},
    async () => {
      try {
        const schedules = await engine.listUnifiedSchedules();
        return jsonResult({ count: schedules.length, schedules });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_schedule_create',
    'Create a recurring, one-shot, or webhook-triggered schedule that runs an action or multi-stage blueprint on a code repository.',
    {
      title: z.string().min(1),
      repo: z.string().min(1).describe('Repo ID, exact title, or absolute path'),
      prompt: z.string().min(1),
      backend: z.enum(['factory', 't3']).default('factory').describe('factory supports 5-field cron, blueprints, and signed webhooks; t3 creates native T3 Code schedules (requires T3 MCP OAuth)'),
      triggerType: z.enum(['cron', 'interval', 'fixed_time', 'once', 'webhook']),
      cronExpression: z.string().optional().describe('5-field cron expression (e.g. "0 7 * * 1-5") when triggerType=cron'),
      everyMinutes: z.number().min(1).optional().describe('Interval in minutes when triggerType=interval'),
      timeOfDay: z.string().optional().describe('HH:MM (24h) when triggerType=fixed_time'),
      weekdays: z.array(z.number().int().min(0).max(6)).optional().describe('0=Sun..6=Sat for fixed_time'),
      runAt: z.string().optional().describe('ISO timestamp when triggerType=once'),
      blueprintId: z.string().optional(),
      worktreeBase: z.string().nullable().optional(),
      providerInstanceId: z.string().optional(),
      model: z.string().optional(),
      enabled: z.boolean().optional(),
    },
    async (args) => {
      try {
        let trigger: ScheduleTrigger;
        switch (args.triggerType) {
          case 'cron':
            if (!args.cronExpression) throw new Error('cronExpression is required for triggerType=cron');
            trigger = { type: 'cron', expression: args.cronExpression };
            break;
          case 'interval':
            trigger = { type: 'interval', everyMs: Math.round((args.everyMinutes ?? 60) * 60_000) };
            break;
          case 'fixed_time':
            if (!args.timeOfDay) throw new Error('timeOfDay (HH:MM) is required for triggerType=fixed_time');
            trigger = { type: 'fixed_time', timeOfDay: args.timeOfDay, weekdays: args.weekdays };
            break;
          case 'once':
            if (!args.runAt) throw new Error('runAt ISO timestamp is required for triggerType=once');
            trigger = { type: 'once', runAt: args.runAt };
            break;
          case 'webhook':
            trigger = { type: 'webhook' };
            break;
        }
        const created = await engine.createSchedule({
          backend: args.backend,
          title: args.title,
          enabled: args.enabled ?? true,
          repoId: args.repo,
          repoPath: args.repo.startsWith('/') ? args.repo : null,
          repoName: args.repo,
          blueprintId: args.blueprintId ?? null,
          prompt: args.prompt,
          trigger,
          worktreeBase: args.worktreeBase,
          providerInstanceId: args.providerInstanceId ?? null,
          model: args.model ?? null,
        });
        return jsonResult(created);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_schedule_update',
    'Pause, resume, or update an existing schedule.',
    {
      scheduleId: z.string().min(1),
      backend: z.enum(['factory', 't3']).default('factory'),
      enabled: z.boolean().optional(),
      title: z.string().optional(),
      prompt: z.string().optional(),
    },
    async ({ scheduleId, backend, enabled, title, prompt }) => {
      try {
        const updated = await engine.updateSchedule(scheduleId, backend, {
          enabled,
          title,
          prompt,
        });
        if (!updated) return errorResult(`Schedule "${scheduleId}" not found.`);
        return jsonResult(updated);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_schedule_trigger',
    'Trigger a scheduled repo action immediately.',
    {
      scheduleId: z.string().min(1),
      backend: z.enum(['factory', 't3']).default('factory'),
    },
    async ({ scheduleId, backend }) => {
      try {
        const res = await engine.triggerScheduleNow(scheduleId, backend);
        return jsonResult(res);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_schedule_delete',
    'Delete a scheduled repo action.',
    {
      scheduleId: z.string().min(1),
      backend: z.enum(['factory', 't3']).default('factory'),
    },
    async ({ scheduleId, backend }) => {
      try {
        const ok = await engine.deleteSchedule(scheduleId, backend);
        return jsonResult({ deleted: ok, scheduleId });
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_workflows_list',
    'List durable T3 Code workflow runs and any open human questions (when Workflows are enabled on T3 Code).',
    {},
    async () => {
      try {
        const res = await bridge.listWorkflows();
        return jsonResult(res);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_workflow_start',
    'Start a durable T3 Code workflow run with an idempotent key.',
    {
      workflow: z.string().min(1),
      key: z.string().min(1),
      input: z.record(z.unknown()).optional(),
    },
    async ({ workflow, key, input }) => {
      try {
        const res = await bridge.cli.startWorkflow(workflow, key, input ?? {});
        return jsonResult(res);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  server.tool(
    'factory_workflow_signal',
    'Signal a waiting durable T3 Code workflow run or answer its question.',
    {
      runId: z.string().min(1),
      wait: z.string().min(1),
      value: z.unknown(),
    },
    async ({ runId, wait, value }) => {
      try {
        const res = await bridge.cli.signalWorkflow({ runId, wait, value });
        return jsonResult(res);
      } catch (err) {
        return errorResult(err);
      }
    },
  );

  return server;
}
