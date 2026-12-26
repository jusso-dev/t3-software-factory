import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { WebStandardStreamableHTTPServerTransport } from '@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js';
import { Hono } from 'hono';
import { cors } from 'hono/cors';
import { streamSSE } from 'hono/streaming';
import type { Context, Next } from 'hono';
import type { BlueprintStage, ScheduleTrigger } from '../shared/types.js';
import type { RuntimeConfig } from './config.js';
import type { FactoryDatabase } from './db.js';
import type { FactoryEngine } from './factory/engine.js';
import type { FactoryEventBus } from './factory/event-bus.js';
import { createFactoryMcpServer } from './mcp/factory-mcp.js';
import type { HybridT3Bridge } from './t3/hybrid-bridge.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

function isLoopbackRequest(c: Context): boolean {
  if (
    c.req.header('x-forwarded-for') ||
    c.req.header('x-forwarded-host') ||
    c.req.header('x-real-ip') ||
    c.req.header('forwarded')
  ) {
    return false;
  }
  const incoming = (c.env as { incoming?: { socket?: { remoteAddress?: string } } } | undefined)
    ?.incoming;
  const remoteAddr = incoming?.socket?.remoteAddress || '';
  if (
    remoteAddr &&
    remoteAddr !== '127.0.0.1' &&
    remoteAddr !== '::1' &&
    remoteAddr !== '::ffff:127.0.0.1'
  ) {
    return false;
  }
  const host = (c.req.header('host') || '').split(':')[0].toLowerCase();
  return host === '127.0.0.1' || host === 'localhost' || host === '::1' || host === '[::1]';
}

const READONLY_MCP_TOOLS = new Set([
  'factory_status',
  'factory_repos_list',
  'factory_capabilities',
  'factory_blueprints_list',
  'factory_jobs_list',
  'factory_job_get',
  'factory_job_logs',
  'factory_threads_list',
  'factory_thread_read',
  'factory_schedules_list',
  'factory_workflows_list',
]);

export function createFactoryApp(deps: {
  config: RuntimeConfig;
  db: FactoryDatabase;
  bridge: HybridT3Bridge;
  engine: FactoryEngine;
  bus: FactoryEventBus;
}): Hono {
  const { config, db, bridge, engine, bus } = deps;
  const app = new Hono();

  app.use(
    '/api/*',
    cors({
      origin: (origin) => origin || '*',
      allowHeaders: ['Content-Type', 'Authorization'],
      allowMethods: ['GET', 'POST', 'PATCH', 'PUT', 'DELETE', 'OPTIONS'],
    }),
  );

  // Auth middleware for /api/* (excluding public health, OAuth callback, and HMAC-authenticated webhooks)
  const requireApiAuth = async (c: Context, next: Next) => {
    const pathname = new URL(c.req.url).pathname;
    if (
      pathname === '/health' ||
      pathname === '/api/health' ||
      pathname === '/api/t3/oauth/callback' ||
      pathname.startsWith('/api/webhooks/')
    ) {
      return next();
    }

    const authHeader = c.req.header('authorization') || '';
    const bearer = authHeader.toLowerCase().startsWith('bearer ')
      ? authHeader.slice(7).trim()
      : null;

    if (bearer) {
      const verified = db.verifyApiKey(bearer);
      if (!verified) {
        return c.json({ error: 'Invalid or revoked Factory API key.' }, 401);
      }
      const isAdminOnlyRoute =
        (pathname.startsWith('/api/keys') && c.req.method !== 'GET') ||
        (pathname === '/api/config' && c.req.method !== 'GET') ||
        pathname.startsWith('/api/t3/oauth/');
      if (isAdminOnlyRoute && verified.role !== 'admin') {
        return c.json({ error: 'Admin role required for this endpoint.' }, 403);
      }
      if (
        verified.role === 'reader' &&
        pathname !== '/mcp' &&
        !['GET', 'HEAD', 'OPTIONS'].includes(c.req.method)
      ) {
        return c.json({ error: 'API key has reader role and cannot mutate state.' }, 403);
      }
      if (verified.role === 'reader' && pathname === '/mcp' && c.req.method === 'POST') {
        try {
          const cloned = c.req.raw.clone();
          const rpc = (await cloned.json()) as { method?: string; params?: { name?: string } };
          if (rpc.method === 'tools/call' && (!rpc.params?.name || !READONLY_MCP_TOOLS.has(rpc.params.name))) {
            return c.json(
              {
                jsonrpc: '2.0',
                error: { code: -32003, message: 'Reader API key cannot invoke mutating MCP tools.' },
                id: null,
              },
              403,
            );
          }
        } catch {
          // Let MCP parser reject malformed JSON
        }
      }
      return next();
    }

    // Allow local loopback browser UI when explicitly enabled and request is truly local TCP
    const loopback = isLoopbackRequest(c);
    if (!config.requireAuth && loopback && config.allowLocalhostUiWithoutAuth) {
      return next();
    }
    if (
      config.requireAuth &&
      config.allowLocalhostUiWithoutAuth &&
      loopback &&
      pathname.startsWith('/api/') &&
      !db.hasActiveApiKeys()
    ) {
      return next();
    }

    return c.json(
      {
        error: 'Authentication required. Pass Authorization: Bearer <t3f_token>.',
      },
      401,
    );
  };

  app.use('/api/*', requireApiAuth);
  app.use('/mcp', requireApiAuth);

  // ---- Health & Status ----

  app.get('/health', async (c) => {
    const conn = await bridge.getConnectionStatus();
    return c.json({
      ok: true,
      service: 't3-software-factory',
      version: '0.1.0',
      t3Mode: conn.mode,
      mcpConnected: conn.mcpConnected,
      cliAvailable: conn.cliAvailable,
      ts: new Date().toISOString(),
    });
  });

  app.get('/api/status', async (c) => {
    const refresh = c.req.query('refresh') === '1';
    const connection = await bridge.getConnectionStatus(refresh);
    return c.json({
      connection,
      config: engine.getConfigSummary(),
    });
  });

  app.get('/api/overview', async (c) => {
    try {
      const overview = await engine.getOverview();
      return c.json(overview);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 500);
    }
  });

  app.patch('/api/config', async (c) => {
    try {
      const body = (await c.req.json()) as {
        t3BaseUrl?: string;
        maxConcurrency?: number;
        serializePerRepo?: boolean;
        pollIntervalMs?: number;
      };
      const updated = engine.updateConfig(body);
      return c.json({ config: updated });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  // ---- Real-Time Server-Sent Events ----

  app.get('/api/events/stream', (c) => {
    return streamSSE(c, async (stream) => {
      await stream.writeSSE({
        event: 'connected',
        data: JSON.stringify({ ts: new Date().toISOString() }),
      });

      const unsubscribe = bus.subscribe((packet) => {
        void stream.writeSSE({
          event: packet.kind,
          data: JSON.stringify(packet.data),
        });
      });

      await new Promise<void>((resolve) => {
        stream.onAbort(() => {
          unsubscribe();
          resolve();
        });
      });
    });
  });

  app.get('/api/events', (c) => {
    const limit = Number.parseInt(c.req.query('limit') || '60', 10);
    return c.json({ events: db.listEvents(limit) });
  });

  // ---- T3 Code OAuth 2.1 MCP Connection ----

  app.post('/api/t3/oauth/start', async (c) => {
    try {
      const body = (await c.req.json().catch(() => ({}))) as { t3BaseUrl?: string };
      const t3BaseUrl = body.t3BaseUrl?.trim() || bridge.getConfiguredT3BaseUrl();
      if (body.t3BaseUrl?.trim()) {
        bridge.setConfiguredT3BaseUrl(t3BaseUrl);
      }

      const origin = new URL(c.req.url).origin;
      const callbackBase =
        c.req.header('x-forwarded-host') ? config.factoryBaseUrl : origin;
      const redirectUri = `${callbackBase.replace(/\/+$/, '')}/api/t3/oauth/callback`;

      const flow = await bridge.mcp.startOAuthFlow(t3BaseUrl, redirectUri);
      engine.recordEvent({
        type: 't3.oauth.started',
        severity: 'info',
        title: 'Started T3 Code MCP OAuth flow',
        detail: t3BaseUrl,
      });
      return c.json(flow);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.get('/api/t3/oauth/callback', async (c) => {
    const code = c.req.query('code');
    const state = c.req.query('state');
    const oauthErr = c.req.query('error');
    const oauthErrDesc = c.req.query('error_description');

    if (oauthErr) {
      return c.html(
        oauthResultHtml(false, `T3 Code declined authorization: ${oauthErrDesc || oauthErr}`),
        400,
      );
    }
    if (!code || !state) {
      return c.html(oauthResultHtml(false, 'Missing code or state parameter.'), 400);
    }

    try {
      const res = await bridge.mcp.completeOAuthFlow(code, state);
      engine.recordEvent({
        type: 't3.oauth.connected',
        severity: 'success',
        title: `Connected to T3 Code MCP (${res.toolCount} tools)`,
        detail: res.mcpUrl,
      });
      return c.html(
        oauthResultHtml(
          true,
          `Connected to ${res.mcpUrl} with ${res.toolCount} T3 Code MCP tools.`,
        ),
      );
    } catch (err) {
      return c.html(
        oauthResultHtml(false, err instanceof Error ? err.message : String(err)),
        400,
      );
    }
  });

  app.post('/api/t3/oauth/disconnect', async (c) => {
    await bridge.mcp.disconnect();
    engine.recordEvent({
      type: 't3.oauth.disconnected',
      severity: 'warn',
      title: 'Disconnected T3 Code MCP OAuth session',
    });
    return c.json({ ok: true });
  });

  // ---- Repos, Capabilities, Linked Environments ----

  app.get('/api/repos', async (c) => {
    try {
      const repos = await bridge.listRepos(c.req.query('environmentId') || undefined);
      return c.json({ repos });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 500);
    }
  });

  app.post('/api/repos', async (c) => {
    try {
      const body = (await c.req.json()) as {
        title: string;
        workspaceRoot: string;
        createIfMissing?: boolean;
        environmentId?: string;
      };
      if (!body.title?.trim() || !body.workspaceRoot?.trim()) {
        return c.json({ error: 'title and workspaceRoot are required.' }, 400);
      }
      const repo = await bridge.registerRepo(body);
      engine.recordEvent({
        type: 'repo.registered',
        severity: 'success',
        title: `Registered repo "${repo.title}"`,
        detail: repo.workspaceRoot,
        repoName: repo.title,
      });
      return c.json({ repo }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/repos/clone', async (c) => {
    try {
      const body = (await c.req.json()) as {
        remoteUrl?: string;
        repository?: string;
        destinationPath: string;
        title?: string;
        environmentId?: string;
      };
      if (!body.destinationPath?.trim()) {
        return c.json({ error: 'destinationPath is required.' }, 400);
      }
      const repo = await bridge.cloneAndRegisterRepo(body);
      engine.recordEvent({
        type: 'repo.cloned',
        severity: 'success',
        title: `Cloned & registered repo "${repo.title}"`,
        detail: repo.workspaceRoot,
        repoName: repo.title,
      });
      return c.json({ repo }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.get('/api/capabilities', async (c) => {
    try {
      const refresh = c.req.query('refresh') === '1';
      const [caps, environments] = await Promise.all([
        bridge.getCapabilities(refresh),
        bridge.listLinkedEnvironments(),
      ]);
      return c.json({ ...caps, environments });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 500);
    }
  });

  app.get('/api/environments', async (c) => {
    const environments = await bridge.listLinkedEnvironments();
    return c.json({ environments });
  });

  // ---- Factory Jobs ----

  app.get('/api/jobs', (c) => {
    const repo = c.req.query('repo') || undefined;
    const limit = Number.parseInt(c.req.query('limit') || '100', 10);
    const statusParam = c.req.query('status');
    const statuses = statusParam ? (statusParam.split(',') as Array<Parameters<typeof db.listJobs>[0]> & never) : undefined;
    const jobs = db.listJobs({
      repoId: repo,
      limit,
      ...(statusParam ? { status: statusParam.split(',') as never } : {}),
    });
    void statuses;
    return c.json({ jobs });
  });

  app.post('/api/jobs', async (c) => {
    try {
      const body = (await c.req.json()) as {
        title?: string;
        repoId?: string | null;
        repoName?: string | null;
        repoPath?: string | null;
        blueprintId?: string | null;
        prompt: string;
        source?: 'ui' | 'cli' | 'mcp' | 'schedule' | 'webhook' | 'sweep';
        environmentId?: string | null;
        worktreeBase?: string | null;
        branch?: string | null;
        providerInstanceId?: string | null;
        model?: string | null;
        modelOptions?: Record<string, string | boolean> | null;
        runtimeMode?: string | null;
      };
      if (!body.prompt?.trim()) {
        return c.json({ error: 'prompt is required.' }, 400);
      }
      const job = await engine.dispatchJob(body);
      return c.json({ job }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/jobs/sweep', async (c) => {
    try {
      const body = (await c.req.json()) as {
        repoIds: string[];
        prompt: string;
        blueprintId?: string | null;
        titlePrefix?: string;
        worktreeBase?: string | null;
        providerInstanceId?: string | null;
        model?: string | null;
        runtimeMode?: string | null;
      };
      if (!Array.isArray(body.repoIds) || body.repoIds.length === 0 || !body.prompt?.trim()) {
        return c.json({ error: 'repoIds (non-empty array) and prompt are required.' }, 400);
      }
      const jobs = await engine.sweepRepos(body);
      return c.json({ count: jobs.length, jobs }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.get('/api/jobs/:id', (c) => {
    const job = db.getJob(c.req.param('id'));
    if (!job) return c.json({ error: 'Job not found.' }, 404);
    return c.json({ job });
  });

  app.get('/api/jobs/:id/logs', async (c) => {
    const job = db.getJob(c.req.param('id'));
    if (!job) return c.json({ error: 'Job not found.' }, 404);
    if (!job.threadId) {
      return c.json({ job, thread: null, messages: [] });
    }
    try {
      const limit = Number.parseInt(c.req.query('limit') || '40', 10);
      const view = c.req.query('view') === 'activity' ? 'activity' : 'messages';
      const detail = await bridge.readThread(job.threadId, {
        limit,
        view,
        environmentId: job.environmentId ?? undefined,
      });
      return c.json({ job, ...detail });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 502);
    }
  });

  app.post('/api/jobs/:id/send', async (c) => {
    try {
      const body = (await c.req.json()) as {
        message: string;
        mode?: 'auto' | 'queue' | 'steer' | 'restart';
      };
      if (!body.message?.trim()) return c.json({ error: 'message is required.' }, 400);
      const job = await engine.sendToJob(c.req.param('id'), body.message, body.mode ?? 'auto');
      return c.json({ job });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/jobs/:id/cancel', async (c) => {
    try {
      const body = (await c.req.json().catch(() => ({}))) as { reason?: string };
      const job = await engine.cancelJob(c.req.param('id'), body.reason);
      return c.json({ job });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/jobs/:id/retry', async (c) => {
    try {
      const job = await engine.retryJob(c.req.param('id'));
      return c.json({ job }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  // ---- Direct T3 Threads ----

  app.get('/api/threads', async (c) => {
    try {
      const limit = Number.parseInt(c.req.query('limit') || '60', 10);
      const projectId = c.req.query('projectId') || undefined;
      const statuses = c.req.query('statuses')?.split(',').filter(Boolean);
      const res = await bridge.listThreads({ projectId, statuses, limit });
      return c.json(res);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 500);
    }
  });

  app.get('/api/threads/:id', async (c) => {
    try {
      const limit = Number.parseInt(c.req.query('limit') || '40', 10);
      const view = c.req.query('view') === 'activity' ? 'activity' : 'messages';
      const detail = await bridge.readThread(c.req.param('id'), { limit, view });
      return c.json(detail);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 502);
    }
  });

  app.post('/api/threads/:id/send', async (c) => {
    try {
      const body = (await c.req.json()) as {
        message: string;
        mode?: 'auto' | 'queue' | 'steer' | 'restart';
        freshContext?: boolean;
      };
      if (!body.message?.trim()) return c.json({ error: 'message is required.' }, 400);
      const res = await bridge.sendThreadMessage(c.req.param('id'), body.message, body);
      engine.recordEvent({
        type: 'thread.steered',
        severity: 'info',
        title: `Messaged thread ${c.req.param('id').slice(0, 12)}`,
        detail: body.message.slice(0, 160),
        threadId: c.req.param('id'),
      });
      return c.json({ ok: true, result: res });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/threads/:id/interrupt', async (c) => {
    try {
      const body = (await c.req.json().catch(() => ({}))) as { reason?: string };
      const res = await bridge.interruptThread(c.req.param('id'), body.reason);
      engine.recordEvent({
        type: 'thread.interrupted',
        severity: 'warn',
        title: `Interrupted thread ${c.req.param('id').slice(0, 12)}`,
        threadId: c.req.param('id'),
      });
      return c.json({ ok: true, result: res });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/threads/:id/organize', async (c) => {
    try {
      const body = (await c.req.json()) as {
        action:
          | 'pin'
          | 'unpin'
          | 'snooze'
          | 'unsnooze'
          | 'settle'
          | 'unsettle'
          | 'archive'
          | 'unarchive';
      };
      const res = await bridge.organizeThread(c.req.param('id'), body.action);
      return c.json({ ok: true, result: res });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  // ---- Schedules & Webhooks ----

  app.get('/api/schedules', async (c) => {
    try {
      const schedules = await engine.listUnifiedSchedules();
      return c.json({ schedules });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 500);
    }
  });

  app.post('/api/schedules', async (c) => {
    try {
      const body = (await c.req.json()) as {
        backend?: 'factory' | 't3';
        title: string;
        enabled?: boolean;
        repoId?: string | null;
        repoName?: string | null;
        repoPath?: string | null;
        blueprintId?: string | null;
        prompt: string;
        trigger: ScheduleTrigger;
        worktreeBase?: string | null;
        branchPrefix?: string | null;
        providerInstanceId?: string | null;
        model?: string | null;
        runtimeMode?: string | null;
        environmentId?: string | null;
      };
      if (!body.title?.trim() || !body.prompt?.trim() || !body.trigger?.type) {
        return c.json({ error: 'title, prompt, and trigger are required.' }, 400);
      }
      const created = await engine.createSchedule({
        backend: body.backend ?? 'factory',
        ...body,
      });
      return c.json(created, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.patch('/api/schedules/:id', async (c) => {
    try {
      const body = (await c.req.json()) as {
        backend?: 'factory' | 't3';
        title?: string;
        enabled?: boolean;
        prompt?: string;
        blueprintId?: string | null;
        trigger?: ScheduleTrigger;
        worktreeBase?: string | null;
        providerInstanceId?: string | null;
        model?: string | null;
      };
      const backend = body.backend ?? (c.req.query('backend') === 't3' ? 't3' : 'factory');
      const updated = await engine.updateSchedule(c.req.param('id'), backend, body);
      if (!updated) return c.json({ error: 'Schedule not found.' }, 404);
      return c.json({ schedule: updated });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.delete('/api/schedules/:id', async (c) => {
    try {
      const backend = c.req.query('backend') === 't3' ? 't3' : 'factory';
      const deleted = await engine.deleteSchedule(c.req.param('id'), backend);
      return c.json({ deleted });
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/schedules/:id/trigger', async (c) => {
    try {
      const body = (await c.req.json().catch(() => ({}))) as { backend?: 'factory' | 't3' };
      const backend = body.backend ?? (c.req.query('backend') === 't3' ? 't3' : 'factory');
      const res = await engine.triggerScheduleNow(c.req.param('id'), backend);
      return c.json(res);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/webhooks/:id', async (c) => {
    try {
      const rawBody = await c.req.text();
      const sig =
        c.req.header('x-factory-signature-256') ||
        c.req.header('x-hub-signature-256') ||
        null;
      const job = await engine.handleIncomingWebhook(c.req.param('id'), rawBody, sig);
      return c.json({ ok: true, jobId: job.id, status: job.status }, 202);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 401);
    }
  });

  // ---- Blueprints ----

  app.get('/api/blueprints', (c) => {
    return c.json({ blueprints: db.listBlueprints() });
  });

  app.post('/api/blueprints', async (c) => {
    try {
      const body = (await c.req.json()) as {
        id?: string;
        name: string;
        description: string;
        category?: 'delivery' | 'maintenance' | 'security' | 'review' | 'custom';
        defaultWorktree?: boolean;
        stages: BlueprintStage[];
      };
      if (!body.name?.trim() || !Array.isArray(body.stages) || body.stages.length === 0) {
        return c.json({ error: 'name and at least one stage are required.' }, 400);
      }
      const blueprint = db.saveBlueprint({
        id: body.id,
        name: body.name.trim(),
        description: body.description?.trim() || '',
        category: body.category ?? 'custom',
        defaultWorktree: body.defaultWorktree ?? true,
        stages: body.stages,
      });
      return c.json({ blueprint }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.delete('/api/blueprints/:id', (c) => {
    const deleted = db.deleteBlueprint(c.req.param('id'));
    if (!deleted) {
      return c.json({ error: 'Blueprint not found or is built-in.' }, 400);
    }
    return c.json({ deleted: true });
  });

  // ---- Durable Workflows (T3 CLI) ----

  app.get('/api/workflows', async (c) => {
    const res = await bridge.listWorkflows();
    return c.json(res);
  });

  app.post('/api/workflows/start', async (c) => {
    try {
      const body = (await c.req.json()) as {
        workflow: string;
        key: string;
        input?: Record<string, unknown>;
      };
      if (!body.workflow?.trim() || !body.key?.trim()) {
        return c.json({ error: 'workflow and key are required.' }, 400);
      }
      const result = await bridge.cli.startWorkflow(body.workflow, body.key, body.input ?? {});
      return c.json({ result }, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.post('/api/workflows/signal', async (c) => {
    try {
      const body = (await c.req.json()) as {
        runId: string;
        wait: string;
        value: unknown;
        id?: string;
      };
      if (!body.runId || !body.wait) {
        return c.json({ error: 'runId and wait are required.' }, 400);
      }
      const result = await bridge.cli.signalWorkflow(body);
      return c.json(result);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  // ---- API Keys ----

  app.get('/api/keys', (c) => {
    return c.json({ keys: db.listApiKeys() });
  });

  app.post('/api/keys', async (c) => {
    try {
      const body = (await c.req.json()) as {
        label?: string;
        role?: 'admin' | 'operator' | 'reader';
      };
      const created = db.createApiKey(body.label?.trim() || 'Agent API Key', body.role ?? 'operator');
      engine.recordEvent({
        type: 'apikey.created',
        severity: 'info',
        title: `Issued API key "${created.key.label}" (${created.key.role})`,
        detail: `Prefix ${created.key.prefix}...`,
      });
      return c.json(created, 201);
    } catch (err) {
      return c.json({ error: err instanceof Error ? err.message : String(err) }, 400);
    }
  });

  app.delete('/api/keys/:id', (c) => {
    const revoked = db.revokeApiKey(c.req.param('id'));
    return c.json({ revoked });
  });

  // ---- Streamable HTTP MCP Endpoint for Outside Agents ----

  app.all('/mcp', async (c) => {
    if (c.req.method !== 'POST') {
      return c.json(
        {
          jsonrpc: '2.0',
          error: {
            code: -32000,
            message: 'Use POST with JSON-RPC 2.0 on this stateless Streamable HTTP MCP endpoint.',
          },
          id: null,
        },
        405,
      );
    }

    const mcpServer = createFactoryMcpServer({ engine, bridge, db });
    const transport = new WebStandardStreamableHTTPServerTransport({
      sessionIdGenerator: undefined,
      enableJsonResponse: true,
    });
    await mcpServer.connect(transport);
    try {
      return await transport.handleRequest(c.req.raw);
    } finally {
      await transport.close().catch(() => undefined);
      await mcpServer.close().catch(() => undefined);
    }
  });

  // ---- Built Web Frontend Static Assets + SPA Fallback ----

  const candidateWebDirs = [
    path.resolve(__dirname, '../web'), // dist/server -> dist/web
    path.resolve(process.cwd(), 'dist/web'),
  ];
  const webDistDir = candidateWebDirs.find((dir) => fs.existsSync(path.join(dir, 'index.html')));

  if (webDistDir) {
    app.get('*', (c) => {
      const urlPath = new URL(c.req.url).pathname;
      if (urlPath.startsWith('/api/') || urlPath === '/mcp') {
        return c.json({ error: 'Not found' }, 404);
      }
      const safeRel = urlPath === '/' ? 'index.html' : urlPath.replace(/^\/+/, '');
      const resolved = path.resolve(webDistDir, safeRel);
      const target =
        resolved.startsWith(webDistDir) && fs.existsSync(resolved) && fs.statSync(resolved).isFile()
          ? resolved
          : path.join(webDistDir, 'index.html');

      const data = fs.readFileSync(target);
      return new Response(data, {
        status: 200,
        headers: { 'Content-Type': contentTypeFor(target) },
      });
    });
  } else {
    app.get('/', (c) =>
      c.text(
        'T3 Software Factory API is running. Build the web UI with `pnpm build` or run `pnpm dev` for Vite dev mode.',
      ),
    );
  }

  return app;
}

function contentTypeFor(filePath: string): string {
  const ext = path.extname(filePath).toLowerCase();
  const map: Record<string, string> = {
    '.html': 'text/html; charset=utf-8',
    '.js': 'text/javascript; charset=utf-8',
    '.mjs': 'text/javascript; charset=utf-8',
    '.css': 'text/css; charset=utf-8',
    '.json': 'application/json; charset=utf-8',
    '.svg': 'image/svg+xml',
    '.png': 'image/png',
    '.ico': 'image/x-icon',
    '.woff2': 'font/woff2',
    '.woff': 'font/woff',
  };
  return map[ext] || 'application/octet-stream';
}

function oauthResultHtml(ok: boolean, message: string): string {
  const escaped = message.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>${ok ? 'T3 Code Connected' : 'Connection Failed'} · T3 Software Factory</title>
  <style>
    body { font-family: ui-sans-serif, system-ui, sans-serif; background: #f7f5f0; color: #1b2028; display: grid; place-items: center; min-height: 100vh; margin: 0; }
    .card { max-width: 480px; background: #fffefb; border: 1px solid #d9d3c7; border-radius: 10px; padding: 28px; }
    h1 { font-size: 18px; margin: 0 0 8px; }
    p { font-size: 14px; color: #4b5563; line-height: 1.5; margin: 0 0 20px; }
    a { display: inline-block; background: #b84a1f; color: #fff; text-decoration: none; padding: 9px 16px; border-radius: 6px; font-size: 13px; font-weight: 600; }
  </style>
</head>
<body>
  <div class="card">
    <h1>${ok ? 'T3 Code MCP Connected' : 'T3 Code OAuth Error'}</h1>
    <p>${escaped}</p>
    <a href="/?view=connect">Return to Software Factory</a>
  </div>
  ${ok ? '<script>setTimeout(() => { window.location.href = "/?view=connect"; }, 1200);</script>' : ''}
</body>
</html>`;
}
