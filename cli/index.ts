#!/usr/bin/env node
import { startFactoryServer } from '../server/index.js';
import { runStdioMcpBridge } from './stdio-mcp.js';

interface ParsedArgs {
  positional: string[];
  flags: Record<string, string | boolean | string[]>;
}

function parseArgs(argv: string[]): ParsedArgs {
  const positional: string[] = [];
  const flags: Record<string, string | boolean | string[]> = {};

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--') {
      positional.push(...argv.slice(i + 1));
      break;
    }
    if (arg.startsWith('--')) {
      const eqIdx = arg.indexOf('=');
      if (eqIdx !== -1) {
        const key = arg.slice(2, eqIdx);
        const val = arg.slice(eqIdx + 1);
        setFlag(flags, key, val);
      } else {
        const key = arg.slice(2);
        const next = argv[i + 1];
        if (next !== undefined && !next.startsWith('--')) {
          setFlag(flags, key, next);
          i++;
        } else {
          flags[key] = true;
        }
      }
    } else if (arg === '-h') {
      flags.help = true;
    } else {
      positional.push(arg);
    }
  }
  return { positional, flags };
}

function setFlag(
  flags: Record<string, string | boolean | string[]>,
  key: string,
  val: string,
): void {
  const existing = flags[key];
  if (existing === undefined) {
    flags[key] = val;
  } else if (Array.isArray(existing)) {
    existing.push(val);
  } else if (typeof existing === 'string') {
    flags[key] = [existing, val];
  } else {
    flags[key] = val;
  }
}

function strFlag(flags: ParsedArgs['flags'], key: string): string | undefined {
  const v = flags[key];
  if (typeof v === 'string') return v;
  if (Array.isArray(v)) return v[0];
  return undefined;
}

function boolFlag(flags: ParsedArgs['flags'], key: string): boolean {
  return flags[key] === true || flags[key] === 'true';
}

function getBaseUrl(flags: ParsedArgs['flags']): string {
  return (
    strFlag(flags, 'url') ||
    process.env.T3_FACTORY_URL ||
    'http://127.0.0.1:4377'
  ).replace(/\/+$/, '');
}

function getToken(flags: ParsedArgs['flags']): string | undefined {
  return strFlag(flags, 'token') || process.env.T3_FACTORY_TOKEN || undefined;
}

async function apiRequest<T = Record<string, unknown>>(
  baseUrl: string,
  token: string | undefined,
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (token) headers.Authorization = `Bearer ${token}`;

  const resp = await fetch(`${baseUrl}${path}`, {
    method,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(90_000),
  });

  const text = await resp.text();
  let parsed: unknown = {};
  try {
    parsed = text ? JSON.parse(text) : {};
  } catch {
    parsed = { raw: text };
  }

  if (!resp.ok) {
    const errMsg =
      (parsed as { error?: string }).error || `HTTP ${resp.status}: ${text.slice(0, 300)}`;
    throw new Error(errMsg);
  }
  return parsed as T;
}

function printOutput(data: unknown, asJson: boolean, humanPrinter?: () => void): void {
  if (asJson || !humanPrinter) {
    console.log(JSON.stringify(data, null, 2));
  } else {
    humanPrinter();
  }
}

function printHelp(): void {
  console.log(`t3-factory - Software Factory CLI & MCP Bridge for hosted T3 Code

USAGE
  t3-factory <command> [subcommand] [flags]

GLOBAL FLAGS
  --url <url>          Factory server URL (env: T3_FACTORY_URL, default: http://127.0.0.1:4377)
  --token <token>      Factory API key (env: T3_FACTORY_TOKEN)
  --json               Emit raw JSON (recommended for agents & scripts)
  -h, --help           Show help

COMMANDS
  serve                                  Start the T3 Software Factory web UI, API, and MCP server
  mcp                                    Run a stdio MCP server proxying to the hosted Factory /mcp endpoint
  status                                 Show Factory & T3 Code connection status and active counts
  capabilities [--refresh]               List available T3 providers, models, and linked environments
  blueprints list                        List reusable multi-stage Software Factory blueprints

  repos list                             List registered repositories
  repos add <path> --title <name>        Register a repository path on the T3 Code host
  repos clone --dest <path> [--url ...] [--repo owner/name] [--title ...]

  dispatch --repo <ref> --prompt <text>  Dispatch a task or blueprint pipeline to a repo
    [--blueprint <id>] [--worktree <ref>] [--branch <name>] [--provider <id>] [--model <slug>] [--wait]
  sweep --repos <r1,r2> --prompt <text>  Fan out a task/blueprint across multiple repos

  jobs list [--status ...] [--repo ...]  List Factory jobs
  jobs show <jobId>                      Show job details and stage progress
  jobs logs <jobId> [--limit 30]         Read live T3 Code transcript for a job
  jobs send <jobId> <message> [--mode auto|queue|steer|restart]
  jobs wait <jobId> [--timeout 600]      Wait until a job succeeds, fails, or needs input
  jobs cancel <jobId> [--reason ...]     Cancel a job
  jobs retry <jobId>                     Retry a previous job

  threads list [--project <id>]          List live T3 Code threads across repos
  threads read <threadId> [--limit 30]   Read thread messages
  threads send <threadId> <message> [--mode auto|queue|steer|restart]
  threads interrupt <threadId>           Interrupt a running T3 thread
  threads settle <threadId>              Mark a T3 thread settled

  schedules list                         List all Factory + native T3 Code schedules
  schedules create --title <t> --repo <r> --prompt <p> --type cron|interval|fixed_time|once|webhook
    [--cron "0 7 * * *"] [--every-min 60] [--time 07:15] [--run-at ISO] [--blueprint <id>] [--backend factory|t3]
  schedules pause <id> [--backend factory|t3]
  schedules resume <id> [--backend factory|t3]
  schedules trigger <id> [--backend factory|t3]
  schedules delete <id> [--backend factory|t3]

  workflows list                         List durable T3 Code workflow runs & open questions
  workflows start <name> --key <k> [--input '{}']
  workflows signal <runId> --wait <name> --value <json>

  auth connect-t3 [--t3-url <url>]       Start OAuth 2.1 PKCE link to T3 Code MCP
  keys list|create|revoke                Manage scoped API keys for external agents`);
}

async function main(): Promise<void> {
  const { positional, flags } = parseArgs(process.argv.slice(2));
  const cmd = positional[0];
  const sub = positional[1];
  const asJson = boolFlag(flags, 'json');

  if (!cmd || cmd === 'help' || boolFlag(flags, 'help')) {
    printHelp();
    return;
  }

  if (cmd === 'serve') {
    startFactoryServer();
    return;
  }

  const baseUrl = getBaseUrl(flags);
  const token = getToken(flags);

  if (cmd === 'mcp') {
    await runStdioMcpBridge({ factoryUrl: baseUrl, token });
    return;
  }

  if (cmd === 'status') {
    const data = await apiRequest<{
      connection: { mode: string; t3BaseUrl: string; mcpConnected: boolean; mcpToolCount: number; cliAvailable: boolean; cliVersion?: string };
      counts: Record<string, number>;
    }>(baseUrl, token, 'GET', '/api/overview');
    const summary = { connection: data.connection, counts: data.counts };
    printOutput(summary, asJson, () => {
      console.log(`T3 Software Factory (${baseUrl})`);
      console.log(`  T3 Mode:       ${data.connection.mode} (${data.connection.t3BaseUrl})`);
      console.log(`  T3 MCP:        ${data.connection.mcpConnected ? `connected (${data.connection.mcpToolCount} tools)` : 'not connected'}`);
      console.log(`  Local t3 CLI:  ${data.connection.cliAvailable ? `v${data.connection.cliVersion || 'ok'}` : 'unavailable'}`);
      console.log(`  Active Jobs:   ${data.counts.activeJobs} running, ${data.counts.queuedJobs} queued, ${data.counts.waitingJobs} waiting`);
      console.log(`  T3 Threads:    ${data.counts.activeT3Threads} active / ${data.counts.totalT3Threads} total`);
      console.log(`  Repos / Sched: ${data.counts.reposCount} repos, ${data.counts.enabledSchedulesCount} active schedules`);
    });
    return;
  }

  if (cmd === 'capabilities') {
    const refresh = boolFlag(flags, 'refresh') ? '?refresh=1' : '';
    const data = await apiRequest<{
      providers: Array<{ providerInstanceId: string; displayName: string; canRunChildTask: boolean; models: Array<{ id: string }> }>;
      environments: Array<{ environmentId: string; label: string; status: string }>;
    }>(baseUrl, token, 'GET', `/api/capabilities${refresh}`);
    printOutput(data, asJson, () => {
      console.log('Providers:');
      for (const p of data.providers) {
        console.log(`  - ${p.providerInstanceId} (${p.displayName}): ${p.canRunChildTask ? `${p.models.length} models` : 'unavailable'}`);
      }
      console.log('Linked Environments:');
      for (const e of data.environments) {
        console.log(`  - ${e.label} (${e.environmentId}): ${e.status}`);
      }
    });
    return;
  }

  if (cmd === 'blueprints') {
    const data = await apiRequest<{ blueprints: Array<{ id: string; name: string; stages: unknown[]; description: string }> }>(
      baseUrl,
      token,
      'GET',
      '/api/blueprints',
    );
    printOutput(data, asJson, () => {
      for (const bp of data.blueprints) {
        console.log(`${bp.id} (${bp.stages.length} stages) - ${bp.name}`);
        console.log(`  ${bp.description}`);
      }
    });
    return;
  }

  if (cmd === 'repos') {
    if (sub === 'list' || !sub) {
      const data = await apiRequest<{ repos: Array<{ id: string; title: string; workspaceRoot: string; source: string }> }>(
        baseUrl,
        token,
        'GET',
        '/api/repos',
      );
      printOutput(data, asJson, () => {
        for (const r of data.repos) {
          console.log(`${r.title} [${r.id}]`);
          console.log(`  ${r.workspaceRoot}`);
        }
      });
      return;
    }
    if (sub === 'add') {
      const workspaceRoot = positional[2] || strFlag(flags, 'path');
      const title = strFlag(flags, 'title') || workspaceRoot?.split('/').filter(Boolean).pop();
      if (!workspaceRoot || !title) throw new Error('Usage: t3-factory repos add <path> --title <name>');
      const data = await apiRequest(baseUrl, token, 'POST', '/api/repos', {
        title,
        workspaceRoot,
        createIfMissing: boolFlag(flags, 'create'),
      });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'clone') {
      const destinationPath = strFlag(flags, 'dest') || positional[2];
      if (!destinationPath) throw new Error('Usage: t3-factory repos clone --dest <path> [--url <gitUrl> | --repo owner/name]');
      const data = await apiRequest(baseUrl, token, 'POST', '/api/repos/clone', {
        destinationPath,
        remoteUrl: strFlag(flags, 'url'),
        repository: strFlag(flags, 'repo'),
        title: strFlag(flags, 'title'),
      });
      printOutput(data, asJson);
      return;
    }
  }

  if (cmd === 'dispatch') {
    const repo = strFlag(flags, 'repo') || positional[1];
    const prompt = strFlag(flags, 'prompt') || positional[2];
    if (!repo || !prompt) {
      throw new Error('Usage: t3-factory dispatch --repo <ref> --prompt <text> [--blueprint <id>] [--worktree main] [--wait]');
    }
    const worktree = flags.worktree === 'false' || boolFlag(flags, 'no-worktree')
      ? null
      : strFlag(flags, 'worktree');
    const data = await apiRequest<{ job: { id: string; status: string; title: string; repoName: string } }>(
      baseUrl,
      token,
      'POST',
      '/api/jobs',
      {
        repoId: repo,
        repoPath: repo.startsWith('/') ? repo : null,
        repoName: repo,
        prompt,
        title: strFlag(flags, 'title'),
        blueprintId: strFlag(flags, 'blueprint') || null,
        worktreeBase: worktree,
        branch: strFlag(flags, 'branch') || null,
        providerInstanceId: strFlag(flags, 'provider') || null,
        model: strFlag(flags, 'model') || null,
        runtimeMode: strFlag(flags, 'runtime-mode') || 'full-access',
        source: 'cli',
      },
    );

    if (boolFlag(flags, 'wait')) {
      const timeoutSec = Number.parseInt(strFlag(flags, 'timeout') || '600', 10);
      const finalJob = await waitForJob(baseUrl, token, data.job.id, timeoutSec);
      printOutput(finalJob, asJson);
      if (finalJob.status === 'failed' || finalJob.status === 'cancelled') process.exitCode = 1;
      if (finalJob.status === 'waiting_input') process.exitCode = 2;
      return;
    }

    printOutput(data, asJson, () => {
      console.log(`Dispatched ${data.job.id} (${data.job.status}) on ${data.job.repoName}: ${data.job.title}`);
    });
    return;
  }

  if (cmd === 'sweep') {
    const reposRaw = strFlag(flags, 'repos');
    const prompt = strFlag(flags, 'prompt');
    if (!reposRaw || !prompt) {
      throw new Error('Usage: t3-factory sweep --repos <repo1,repo2> --prompt <text> [--blueprint <id>]');
    }
    const repoIds = reposRaw.split(',').map((s) => s.trim()).filter(Boolean);
    const data = await apiRequest<{ count: number; jobs: Array<{ id: string; repoName: string; status: string }> }>(
      baseUrl,
      token,
      'POST',
      '/api/jobs/sweep',
      {
        repoIds,
        prompt,
        blueprintId: strFlag(flags, 'blueprint') || null,
        titlePrefix: strFlag(flags, 'title'),
        worktreeBase: strFlag(flags, 'worktree') ?? 'main',
        providerInstanceId: strFlag(flags, 'provider') || null,
        model: strFlag(flags, 'model') || null,
      },
    );
    printOutput(data, asJson, () => {
      console.log(`Dispatched sweep across ${data.count} repos:`);
      for (const j of data.jobs) {
        console.log(`  - ${j.id} [${j.status}] ${j.repoName}`);
      }
    });
    return;
  }

  if (cmd === 'jobs') {
    if (sub === 'list' || !sub) {
      const qs = new URLSearchParams();
      if (strFlag(flags, 'status')) qs.set('status', strFlag(flags, 'status')!);
      if (strFlag(flags, 'repo')) qs.set('repo', strFlag(flags, 'repo')!);
      if (strFlag(flags, 'limit')) qs.set('limit', strFlag(flags, 'limit')!);
      const data = await apiRequest<{ jobs: Array<{ id: string; status: string; repoName: string; title: string; threadId: string | null }> }>(
        baseUrl,
        token,
        'GET',
        `/api/jobs?${qs.toString()}`,
      );
      printOutput(data, asJson, () => {
        for (const j of data.jobs) {
          console.log(`${j.id} [${j.status}] ${j.repoName} - ${j.title}${j.threadId ? ` (${j.threadId})` : ''}`);
        }
      });
      return;
    }
    const jobId = positional[2];
    if (!jobId) throw new Error(`Missing jobId for "jobs ${sub}"`);
    if (sub === 'show') {
      const data = await apiRequest(baseUrl, token, 'GET', `/api/jobs/${encodeURIComponent(jobId)}`);
      printOutput(data, asJson);
      return;
    }
    if (sub === 'logs') {
      const limit = strFlag(flags, 'limit') || '30';
      const data = await apiRequest<{ messages: Array<{ role: string; text: string }> }>(
        baseUrl,
        token,
        'GET',
        `/api/jobs/${encodeURIComponent(jobId)}/logs?limit=${limit}`,
      );
      printOutput(data, asJson, () => {
        for (const m of data.messages) {
          console.log(`[${m.role}]\n${m.text}\n`);
        }
      });
      return;
    }
    if (sub === 'send') {
      const message = positional[3] || strFlag(flags, 'message');
      if (!message) throw new Error('Usage: t3-factory jobs send <jobId> <message>');
      const data = await apiRequest(baseUrl, token, 'POST', `/api/jobs/${encodeURIComponent(jobId)}/send`, {
        message,
        mode: strFlag(flags, 'mode') || 'auto',
      });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'wait') {
      const timeoutSec = Number.parseInt(strFlag(flags, 'timeout') || '600', 10);
      const finalJob = await waitForJob(baseUrl, token, jobId, timeoutSec);
      printOutput(finalJob, asJson);
      if (finalJob.status === 'failed' || finalJob.status === 'cancelled') process.exitCode = 1;
      if (finalJob.status === 'waiting_input') process.exitCode = 2;
      return;
    }
    if (sub === 'cancel') {
      const data = await apiRequest(baseUrl, token, 'POST', `/api/jobs/${encodeURIComponent(jobId)}/cancel`, {
        reason: strFlag(flags, 'reason'),
      });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'retry') {
      const data = await apiRequest(baseUrl, token, 'POST', `/api/jobs/${encodeURIComponent(jobId)}/retry`, {});
      printOutput(data, asJson);
      return;
    }
  }

  if (cmd === 'threads') {
    if (sub === 'list' || !sub) {
      const qs = new URLSearchParams();
      if (strFlag(flags, 'project')) qs.set('projectId', strFlag(flags, 'project')!);
      if (strFlag(flags, 'limit')) qs.set('limit', strFlag(flags, 'limit')!);
      const data = await apiRequest<{ threads: Array<{ threadId: string; status: string; title: string; model: string | null }> }>(
        baseUrl,
        token,
        'GET',
        `/api/threads?${qs.toString()}`,
      );
      printOutput(data, asJson, () => {
        for (const t of data.threads) {
          console.log(`${t.threadId} [${t.status}] ${t.title}${t.model ? ` (${t.model})` : ''}`);
        }
      });
      return;
    }
    const threadId = positional[2];
    if (!threadId) throw new Error(`Missing threadId for "threads ${sub}"`);
    if (sub === 'read') {
      const limit = strFlag(flags, 'limit') || '30';
      const data = await apiRequest(baseUrl, token, 'GET', `/api/threads/${encodeURIComponent(threadId)}?limit=${limit}`);
      printOutput(data, asJson);
      return;
    }
    if (sub === 'send') {
      const message = positional[3] || strFlag(flags, 'message');
      if (!message) throw new Error('Usage: t3-factory threads send <threadId> <message>');
      const data = await apiRequest(baseUrl, token, 'POST', `/api/threads/${encodeURIComponent(threadId)}/send`, {
        message,
        mode: strFlag(flags, 'mode') || 'auto',
      });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'interrupt') {
      const data = await apiRequest(baseUrl, token, 'POST', `/api/threads/${encodeURIComponent(threadId)}/interrupt`, {});
      printOutput(data, asJson);
      return;
    }
    if (sub === 'settle') {
      const data = await apiRequest(baseUrl, token, 'POST', `/api/threads/${encodeURIComponent(threadId)}/organize`, {
        action: 'settle',
      });
      printOutput(data, asJson);
      return;
    }
  }

  if (cmd === 'schedules') {
    if (sub === 'list' || !sub) {
      const data = await apiRequest<{ schedules: Array<{ id: string; backend: string; enabled: boolean; title: string; repoName: string; nextRunAt: string | null }> }>(
        baseUrl,
        token,
        'GET',
        '/api/schedules',
      );
      printOutput(data, asJson, () => {
        for (const s of data.schedules) {
          console.log(`${s.id} [${s.backend}] ${s.enabled ? 'ON' : 'PAUSED'} - ${s.title} (${s.repoName || 'any'}) next=${s.nextRunAt || 'n/a'}`);
        }
      });
      return;
    }
    if (sub === 'create') {
      const title = strFlag(flags, 'title');
      const repo = strFlag(flags, 'repo');
      const prompt = strFlag(flags, 'prompt');
      const type = strFlag(flags, 'type') || 'cron';
      const backend = (strFlag(flags, 'backend') === 't3' ? 't3' : 'factory') as 'factory' | 't3';
      if (!title || !repo || !prompt) {
        throw new Error('Usage: t3-factory schedules create --title <t> --repo <r> --prompt <p> --type cron|interval|fixed_time|once|webhook');
      }
      let trigger: Record<string, unknown>;
      if (type === 'cron') {
        const expr = strFlag(flags, 'cron');
        if (!expr) throw new Error('--cron "0 7 * * *" is required for --type cron');
        trigger = { type: 'cron', expression: expr };
      } else if (type === 'interval') {
        const mins = Number.parseFloat(strFlag(flags, 'every-min') || '60');
        trigger = { type: 'interval', everyMs: Math.round(mins * 60_000) };
      } else if (type === 'fixed_time') {
        const timeOfDay = strFlag(flags, 'time') || '07:00';
        const weekdaysRaw = strFlag(flags, 'weekdays');
        trigger = {
          type: 'fixed_time',
          timeOfDay,
          ...(weekdaysRaw ? { weekdays: weekdaysRaw.split(',').map((n) => Number.parseInt(n, 10)) } : {}),
        };
      } else if (type === 'once') {
        const runAt = strFlag(flags, 'run-at');
        if (!runAt) throw new Error('--run-at <ISO timestamp> is required for --type once');
        trigger = { type: 'once', runAt };
      } else {
        trigger = { type: 'webhook' };
      }

      const data = await apiRequest(baseUrl, token, 'POST', '/api/schedules', {
        backend,
        title,
        repoId: repo,
        repoPath: repo.startsWith('/') ? repo : null,
        repoName: repo,
        prompt,
        trigger,
        blueprintId: strFlag(flags, 'blueprint') || null,
        worktreeBase: strFlag(flags, 'worktree') ?? 'main',
        providerInstanceId: strFlag(flags, 'provider') || null,
        model: strFlag(flags, 'model') || null,
      });
      printOutput(data, asJson);
      return;
    }

    const schedId = positional[2];
    const backend = strFlag(flags, 'backend') === 't3' ? 't3' : 'factory';
    if (!schedId) throw new Error(`Missing scheduleId for "schedules ${sub}"`);
    if (sub === 'pause' || sub === 'resume') {
      const data = await apiRequest(baseUrl, token, 'PATCH', `/api/schedules/${encodeURIComponent(schedId)}`, {
        backend,
        enabled: sub === 'resume',
      });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'trigger') {
      const data = await apiRequest(baseUrl, token, 'POST', `/api/schedules/${encodeURIComponent(schedId)}/trigger`, {
        backend,
      });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'delete') {
      const data = await apiRequest(
        baseUrl,
        token,
        'DELETE',
        `/api/schedules/${encodeURIComponent(schedId)}?backend=${backend}`,
      );
      printOutput(data, asJson);
      return;
    }
  }

  if (cmd === 'workflows') {
    if (sub === 'list' || !sub) {
      const data = await apiRequest(baseUrl, token, 'GET', '/api/workflows');
      printOutput(data, asJson);
      return;
    }
    if (sub === 'start') {
      const workflow = positional[2];
      const key = strFlag(flags, 'key');
      if (!workflow || !key) throw new Error('Usage: t3-factory workflows start <name> --key <key> [--input "{}"]');
      const input = strFlag(flags, 'input') ? JSON.parse(strFlag(flags, 'input')!) : {};
      const data = await apiRequest(baseUrl, token, 'POST', '/api/workflows/start', { workflow, key, input });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'signal') {
      const runId = positional[2];
      const wait = strFlag(flags, 'wait');
      const valRaw = strFlag(flags, 'value');
      if (!runId || !wait || !valRaw) throw new Error('Usage: t3-factory workflows signal <runId> --wait <name> --value <json>');
      const data = await apiRequest(baseUrl, token, 'POST', '/api/workflows/signal', {
        runId,
        wait,
        value: JSON.parse(valRaw),
      });
      printOutput(data, asJson);
      return;
    }
  }

  if (cmd === 'auth' && sub === 'connect-t3') {
    const data = await apiRequest<{ authorizeUrl: string; mcpUrl: string }>(
      baseUrl,
      token,
      'POST',
      '/api/t3/oauth/start',
      { t3BaseUrl: strFlag(flags, 't3-url') },
    );
    printOutput(data, asJson, () => {
      console.log(`Open this URL in your browser to authorize T3 Software Factory against ${data.mcpUrl}:`);
      console.log(`\n  ${data.authorizeUrl}\n`);
    });
    return;
  }

  if (cmd === 'keys') {
    if (sub === 'list' || !sub) {
      const data = await apiRequest(baseUrl, token, 'GET', '/api/keys');
      printOutput(data, asJson);
      return;
    }
    if (sub === 'create') {
      const label = strFlag(flags, 'label') || positional[2] || 'Agent Key';
      const role = strFlag(flags, 'role') || 'operator';
      const data = await apiRequest(baseUrl, token, 'POST', '/api/keys', { label, role });
      printOutput(data, asJson);
      return;
    }
    if (sub === 'revoke') {
      const id = positional[2];
      if (!id) throw new Error('Usage: t3-factory keys revoke <keyId>');
      const data = await apiRequest(baseUrl, token, 'DELETE', `/api/keys/${encodeURIComponent(id)}`);
      printOutput(data, asJson);
      return;
    }
  }

  throw new Error(`Unknown command "${positional.join(' ')}". Run "t3-factory --help".`);
}

async function waitForJob(
  baseUrl: string,
  token: string | undefined,
  jobId: string,
  timeoutSec: number,
): Promise<{ id: string; status: string; [key: string]: unknown }> {
  const deadline = Date.now() + timeoutSec * 1000;
  while (Date.now() < deadline) {
    const res = await apiRequest<{ job: { id: string; status: string; [key: string]: unknown } }>(
      baseUrl,
      token,
      'GET',
      `/api/jobs/${encodeURIComponent(jobId)}`,
    );
    if (['succeeded', 'failed', 'cancelled', 'waiting_input'].includes(res.job.status)) {
      return res.job;
    }
    await new Promise((r) => setTimeout(r, 3000));
  }
  throw new Error(`Timed out after ${timeoutSec}s waiting for job ${jobId}`);
}

main().catch((err) => {
  console.error(err instanceof Error ? err.message : String(err));
  process.exit(1);
});
