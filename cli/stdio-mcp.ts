import readline from 'node:readline';

/**
 * Lightweight stdio JSON-RPC 2.0 MCP bridge.
 * Forwards incoming stdio MCP JSON-RPC requests from local agents
 * (Claude Code, Codex, Cursor, Antigravity, OpenCode) to a hosted
 * T3 Software Factory's Streamable HTTP /mcp endpoint with Bearer auth.
 */
export async function runStdioMcpBridge(opts: {
  factoryUrl: string;
  token?: string | null;
}): Promise<void> {
  const endpoint = `${opts.factoryUrl.replace(/\/+$/, '')}/mcp`;
  const rl = readline.createInterface({
    input: process.stdin,
    crlfDelay: Infinity,
  });

  const writeOut = (obj: unknown) => {
    process.stdout.write(`${JSON.stringify(obj)}\n`);
  };

  for await (const line of rl) {
    const trimmed = line.trim();
    if (!trimmed) continue;

    let parsed: { jsonrpc?: string; id?: unknown; method?: string };
    try {
      parsed = JSON.parse(trimmed) as { jsonrpc?: string; id?: unknown; method?: string };
    } catch {
      writeOut({
        jsonrpc: '2.0',
        id: null,
        error: { code: -32700, message: 'Parse error' },
      });
      continue;
    }

    // Notifications (no id) can be forwarded fire-and-forget
    const isNotification = parsed.id === undefined;
    try {
      const headers: Record<string, string> = {
        'Content-Type': 'application/json',
        Accept: 'application/json, text/event-stream',
      };
      if (opts.token) {
        headers.Authorization = `Bearer ${opts.token}`;
      }

      const resp = await fetch(endpoint, {
        method: 'POST',
        headers,
        body: trimmed,
        signal: AbortSignal.timeout(120_000),
      });

      if (isNotification) continue;

      if (!resp.ok) {
        const text = await resp.text().catch(() => '');
        writeOut({
          jsonrpc: '2.0',
          id: parsed.id,
          error: {
            code: -32001,
            message: `Factory HTTP ${resp.status}: ${text.slice(0, 300)}`,
          },
        });
        continue;
      }

      const bodyText = await resp.text();
      if (!bodyText.trim()) continue;
      const contentType = resp.headers.get('content-type') || '';

      if (contentType.includes('text/event-stream')) {
        for (const sseLine of bodyText.split(/\r?\n/)) {
          if (sseLine.startsWith('data:')) {
            const payload = sseLine.slice(5).trim();
            if (payload && payload !== '[DONE]') {
              process.stdout.write(`${payload}\n`);
            }
          }
        }
      } else {
        process.stdout.write(`${bodyText.trim()}\n`);
      }
    } catch (err) {
      if (!isNotification) {
        writeOut({
          jsonrpc: '2.0',
          id: parsed.id,
          error: {
            code: -32002,
            message: `Failed to reach Factory at ${endpoint}: ${
              err instanceof Error ? err.message : String(err)
            }`,
          },
        });
      }
    }
  }
}
