import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';
import test from 'node:test';

const BINARY_PATH = path.resolve('bin/t3-factory');

function startGoFactoryServer({ tmpDir, adminToken }) {
  return new Promise((resolve, reject) => {
    const child = spawn(BINARY_PATH, ['serve', '--host', '127.0.0.1', '--port', '0'], {
      env: {
        ...process.env,
        T3_FACTORY_HOST: '127.0.0.1',
        T3_FACTORY_HOME: tmpDir,
        T3_FACTORY_DB_PATH: path.join(tmpDir, 'factory.db'),
        T3_CODE_URL: 'http://127.0.0.1:3773',
        T3_BIN: '/nonexistent-t3-bin-for-isolated-test',
        T3_FACTORY_MAX_CONCURRENCY: '2',
        T3_FACTORY_SERIALIZE_PER_REPO: 'true',
        T3_FACTORY_POLL_INTERVAL_MS: '60000',
        T3_FACTORY_REQUIRE_AUTH: 'true',
        T3_FACTORY_ALLOW_LOCALHOST_UI: 'false',
        T3_FACTORY_BOOTSTRAP_ADMIN_KEY: adminToken,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    });

    let stdout = '';
    let stderr = '';
    let settled = false;

    const timer = setTimeout(() => {
      if (!settled) {
        settled = true;
        child.kill('SIGKILL');
        reject(new Error(`Timed out waiting for Go server to start.\nstdout:\n${stdout}\nstderr:\n${stderr}`));
      }
    }, 15_000);

    const checkListening = (chunk) => {
      stdout += chunk.toString();
      const match = stdout.match(/T3 Software Factory listening on (http:\/\/127\.0\.0\.1:\d+)/);
      if (match && !settled) {
        settled = true;
        clearTimeout(timer);
        resolve({ child, baseUrl: match[1] });
      }
    };

    child.stdout.on('data', checkListening);
    child.stderr.on('data', (chunk) => {
      stderr += chunk.toString();
    });
    child.on('error', (err) => {
      if (!settled) {
        settled = true;
        clearTimeout(timer);
        reject(err);
      }
    });
    child.on('exit', (code, signal) => {
      if (!settled) {
        settled = true;
        clearTimeout(timer);
        reject(new Error(`Go server exited early (code=${code}, signal=${signal}).\nstdout:\n${stdout}\nstderr:\n${stderr}`));
      }
    });
  });
}

async function stopProcess(child) {
  if (!child || child.exitCode !== null) return;
  await new Promise((resolve) => {
    const force = setTimeout(() => {
      child.kill('SIGKILL');
      resolve();
    }, 5000);
    child.once('exit', () => {
      clearTimeout(force);
      resolve();
    });
    child.kill('SIGTERM');
  });
}

test('full Factory HTTP API, auth roles, HMAC webhooks, schedules/cron, MCP endpoint, and CLI stdio bridge (Go binary)', async () => {
  assert.ok(fs.existsSync(BINARY_PATH), `Expected compiled Go binary at ${BINARY_PATH} (run \`make build-go\` first)`);

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 't3-factory-go-test-'));
  const adminToken = `t3f_${crypto.randomBytes(24).toString('base64url')}`;
  const { child: serverProc, baseUrl } = await startGoFactoryServer({ tmpDir, adminToken });

  try {
    // 1. Health check is public
    const health = await fetch(`${baseUrl}/health`).then((r) => r.json());
    assert.equal(health.ok, true);
    assert.equal(health.service, 't3-software-factory');

    // 2. Unauthenticated API call is rejected when requireAuth=true
    const unauth = await fetch(`${baseUrl}/api/blueprints`);
    assert.equal(unauth.status, 401);

    // Mint operator and reader keys using the bootstrap admin key
    const mintKey = async (label, role) => {
      const resp = await fetch(`${baseUrl}/api/keys`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${adminToken}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ label, role }),
      });
      assert.equal(resp.status, 201);
      return resp.json();
    };
    const { plaintextToken: operatorToken } = await mintKey('test-operator', 'operator');
    const { plaintextToken: readerToken } = await mintKey('test-reader', 'reader');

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

    // Built-in blueprints cannot be deleted
    const deleteBuiltin = await fetch(`${baseUrl}/api/blueprints/feature-to-pr`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${operatorToken}` },
    });
    assert.equal(deleteBuiltin.status, 400);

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

    // 4. Cron & interval schedule nextRunAt computation via Go engine
    const cronSchedResp = await fetch(`${baseUrl}/api/schedules`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${operatorToken}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        backend: 'factory',
        title: 'Weekday Cron Check',
        repoName: 'demo-repo',
        prompt: 'Check status',
        trigger: { type: 'cron', expression: '*/15 * * * *' },
      }),
    });
    assert.equal(cronSchedResp.status, 201);
    const cronSchedData = await cronSchedResp.json();
    assert.ok(cronSchedData.schedule.nextRunAt, 'cron schedule should have computed nextRunAt');
    assert.equal(new Date(cronSchedData.schedule.nextRunAt).getUTCMinutes() % 15, 0);

    // 5. Operator creates a webhook schedule and tests HMAC verification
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

    // 6. Streamable HTTP MCP endpoint (/mcp) handles initialize, tools/list, and tools/call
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

    // 7. Test `t3-factory mcp` Go stdio bridge piping JSON-RPC to the hosted Go server
    const stdioResult = await new Promise((resolve, reject) => {
      const child = spawn(BINARY_PATH, ['mcp'], {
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
    await stopProcess(serverProc);
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
