import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';
import test from 'node:test';
import { serve } from '@hono/node-server';

import { computeNextCronDate, computeNextRunAt, describeTrigger } from '../dist/shared/cron.js';
import { FactoryDatabase } from '../dist/server/db.js';
import { FactoryEventBus } from '../dist/server/factory/event-bus.js';
import { FactoryEngine } from '../dist/server/factory/engine.js';
import { createFactoryApp } from '../dist/server/app.js';
import { T3CliAdapter } from '../dist/server/t3/cli-adapter.js';
import { HybridT3Bridge } from '../dist/server/t3/hybrid-bridge.js';
import { T3McpClient } from '../dist/server/t3/mcp-client.js';

test('cron parser computes accurate next run dates', () => {
  const base = new Date('2026-12-27T06:30:00.000Z');
  const next = computeNextCronDate('0 7 * * *', base);
  assert.ok(next, 'expected a next date');
  assert.equal(next.getMinutes(), 0);
  assert.equal(next.getHours(), 7);

  const every15 = computeNextCronDate('*/15 * * * *', new Date('2026-12-27T06:02:00.000Z'));
  assert.ok(every15);
  assert.equal(every15.getMinutes(), 15);

  const intervalIso = computeNextRunAt({ type: 'interval', everyMs: 120_000 }, base);
  assert.ok(intervalIso);
  assert.equal(Date.parse(intervalIso) - base.getTime(), 120_000);

  assert.match(describeTrigger({ type: 'cron', expression: '0 7 * * 1-5' }), /0 7 \* \* 1-5/);
});

test('full Factory HTTP API, auth roles, HMAC webhooks, MCP endpoint, and CLI stdio bridge', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 't3-factory-test-'));
  const dbPath = path.join(tmpDir, 'factory.db');
  const oauthPath = path.join(tmpDir, 't3-oauth.json');

  const config = {
    port: 0,
    host: '127.0.0.1',
    factoryHome: tmpDir,
    dbPath,
    oauthStatePath: oauthPath,
    factoryBaseUrl: 'http://127.0.0.1:0',
    initialT3BaseUrl: 'http://127.0.0.1:3773',
    t3Bin: '/nonexistent-t3-bin-for-isolated-test',
    t3BaseDir: null,
    defaultMaxConcurrency: 2,
    defaultSerializePerRepo: true,
    defaultPollIntervalMs: 60_000,
    requireAuth: true,
    allowLocalhostUiWithoutAuth: false,
  };

  const db = new FactoryDatabase(dbPath);
  const mcpClient = new T3McpClient(oauthPath);
  const cliAdapter = new T3CliAdapter(config.t3Bin, null);
  const bridge = new HybridT3Bridge(mcpClient, cliAdapter, db);
  const bus = new FactoryEventBus();
  const engine = new FactoryEngine(db, bridge, bus, config);

  const { plaintextToken: adminToken } = db.createApiKey('test-admin', 'admin');
  const { plaintextToken: operatorToken } = db.createApiKey('test-operator', 'operator');
  const { plaintextToken: readerToken } = db.createApiKey('test-reader', 'reader');

  const app = createFactoryApp({ config, db, bridge, engine, bus });
  const server = serve({ fetch: app.fetch, hostname: '127.0.0.1', port: 0 });

  await new Promise((resolve) => server.once('listening', resolve));
  const address = server.address();
  assert.ok(address && typeof address === 'object');
  const baseUrl = `http://127.0.0.1:${address.port}`;
  config.factoryBaseUrl = baseUrl;

  try {
    // 1. Health check is public
    const health = await fetch(`${baseUrl}/health`).then((r) => r.json());
    assert.equal(health.ok, true);

    // 2. Unauthenticated API call is rejected when requireAuth=true
    const unauth = await fetch(`${baseUrl}/api/blueprints`);
    assert.equal(unauth.status, 401);

    // 3. Reader key can read blueprints but cannot mutate
    const bpResp = await fetch(`${baseUrl}/api/blueprints`, {
      headers: { Authorization: `Bearer ${readerToken}` },
    });
    assert.equal(bpResp.status, 200);
    const bpData = await bpResp.json();
    assert.ok(bpData.blueprints.length >= 5, 'built-in blueprints should be seeded');

    const forbiddenWrite = await fetch(`${baseUrl}/api/schedules`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${readerToken}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        backend: 'factory',
        title: 'Blocked',
        prompt: 'Test',
        trigger: { type: 'cron', expression: '0 7 * * *' },
      }),
    });
    assert.equal(forbiddenWrite.status, 403);

    // Operator cannot mint admin keys; admin can
    const opKeyAttempt = await fetch(`${baseUrl}/api/keys`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${operatorToken}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ label: 'escalate', role: 'admin' }),
    });
    assert.equal(opKeyAttempt.status, 403);

    const adminKeyAttempt = await fetch(`${baseUrl}/api/keys`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${adminToken}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ label: 'secondary', role: 'reader' }),
    });
    assert.equal(adminKeyAttempt.status, 201);

    // Reader cannot invoke mutating MCP tools
    const readerMcpWrite = await fetch(`${baseUrl}/mcp`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${readerToken}`,
        'Content-Type': 'application/json',
        Accept: 'application/json, text/event-stream',
      },
      body: JSON.stringify({
        jsonrpc: '2.0',
        id: 77,
        method: 'tools/call',
        params: {
          name: 'factory_schedule_create',
          arguments: { title: 'Denied', repo: 'x', prompt: 'y', triggerType: 'webhook' },
        },
      }),
    });
    assert.equal(readerMcpWrite.status, 403);

    // 4. Operator creates a webhook schedule and tests HMAC verification
    const whCreateResp = await fetch(`${baseUrl}/api/schedules`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${operatorToken}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        backend: 'factory',
        title: 'PR Webhook Trigger',
        repoName: 'demo-repo',
        prompt: 'Inspect incoming PR webhook',
        trigger: { type: 'webhook' },
      }),
    });
    assert.equal(whCreateResp.status, 201);
    const whData = await whCreateResp.json();
    assert.ok(whData.webhookSecret, 'webhook secret should be returned once');
    assert.ok(whData.schedule.webhookUrl.includes(`/api/webhooks/${whData.schedule.id}`));

    // Unsigned webhook call fails
    const badSigResp = await fetch(`${baseUrl}/api/webhooks/${whData.schedule.id}`, {
      method: 'POST',
      body: JSON.stringify({ event: 'opened' }),
    });
    assert.equal(badSigResp.status, 401);

    // Valid HMAC-SHA256 webhook call succeeds and queues a job
    const rawPayload = JSON.stringify({ event: 'opened', pr: 42 });
    const sig =
      'sha256=' +
      crypto.createHmac('sha256', whData.webhookSecret).update(rawPayload).digest('hex');
    const goodSigResp = await fetch(`${baseUrl}/api/webhooks/${whData.schedule.id}`, {
      method: 'POST',
      headers: { 'X-Factory-Signature-256': sig },
      body: rawPayload,
    });
    assert.equal(goodSigResp.status, 202);
    const goodSigJson = await goodSigResp.json();
    assert.equal(goodSigJson.ok, true);
    assert.ok(goodSigJson.jobId.startsWith('job_'));

    // 5. Streamable HTTP MCP endpoint (/mcp) handles initialize, tools/list, and tools/call
    const mcpCall = async (method, params, id) => {
      const resp = await fetch(`${baseUrl}/mcp`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${operatorToken}`,
          'Content-Type': 'application/json',
          Accept: 'application/json, text/event-stream',
        },
        body: JSON.stringify({ jsonrpc: '2.0', id, method, params }),
      });
      assert.equal(resp.status, 200);
      return resp.json();
    };

    const init = await mcpCall(
      'initialize',
      {
        protocolVersion: '2025-03-26',
        capabilities: {},
        clientInfo: { name: 'test-client', version: '1.0.0' },
      },
      1,
    );
    assert.equal(init.result.serverInfo.name, 't3-software-factory');

    const toolsList = await mcpCall('tools/list', {}, 2);
    const toolNames = toolsList.result.tools.map((t) => t.name);
    assert.ok(toolNames.includes('factory_dispatch_job'));
    assert.ok(toolNames.includes('factory_schedule_create'));
    assert.ok(toolNames.includes('factory_sweep_repos'));
    assert.ok(toolNames.length >= 20);

    const schedTool = await mcpCall(
      'tools/call',
      {
        name: 'factory_schedule_create',
        arguments: {
          title: 'MCP Scheduled Sweep',
          repo: 'demo-repo',
          backend: 'factory',
          triggerType: 'cron',
          cronExpression: '0 8 * * 1-5',
          blueprintId: 'nightly-repo-sweep',
          prompt: 'Check tests',
        },
      },
      3,
    );
    const createdSched = JSON.parse(schedTool.result.content[0].text);
    assert.equal(createdSched.schedule.title, 'MCP Scheduled Sweep');

    // 6. Test `t3-factory mcp` stdio bridge piping JSON-RPC to the hosted server
    const stdioResult = await new Promise((resolve, reject) => {
      const child = spawn(process.execPath, [path.resolve('dist/cli/index.js'), 'mcp'], {
        env: {
          ...process.env,
          T3_FACTORY_URL: baseUrl,
          T3_FACTORY_TOKEN: operatorToken,
        },
        stdio: ['pipe', 'pipe', 'pipe'],
      });
      let out = '';
      child.stdout.on('data', (chunk) => {
        out += chunk.toString();
        if (out.includes('\n')) {
          child.kill();
          resolve(JSON.parse(out.trim().split('\n')[0]));
        }
      });
      child.on('error', reject);
      child.stdin.write(
        JSON.stringify({
          jsonrpc: '2.0',
          id: 99,
          method: 'tools/list',
          params: {},
        }) + '\n',
      );
      child.stdin.end();
    });
    assert.equal(stdioResult.id, 99);
    assert.ok(stdioResult.result.tools.length >= 20);
  } finally {
    engine.stop();
    server.close();
    db.close();
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
