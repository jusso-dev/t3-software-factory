import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

interface OAuthProtectedResourceMeta {
  resource?: string;
  authorization_servers?: string[];
  scopes_supported?: string[];
  resource_name?: string;
}

interface OAuthAuthServerMeta {
  issuer: string;
  authorization_endpoint: string;
  token_endpoint: string;
  registration_endpoint?: string;
  revocation_endpoint?: string;
  scopes_supported?: string[];
}

export interface StoredT3OAuth {
  t3BaseUrl: string;
  mcpUrl: string;
  accessToken: string;
  refreshToken?: string | null;
  tokenType: string;
  scope?: string | null;
  expiresAt?: string | null;
  clientId: string;
  tokenEndpoint: string;
  revocationEndpoint?: string | null;
  connectedAt: string;
}

interface PendingOAuthFlow {
  state: string;
  codeVerifier: string;
  t3BaseUrl: string;
  mcpUrl: string;
  redirectUri: string;
  clientId: string;
  tokenEndpoint: string;
  revocationEndpoint: string | null;
  createdAt: number;
}

interface JsonRpcResponse {
  jsonrpc: '2.0';
  id?: number | string | null;
  result?: unknown;
  error?: { code: number; message: string; data?: unknown };
}

function base64Url(buf: Buffer): string {
  return buf.toString('base64').replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

function normalizeOrigin(url: string): string {
  return url.trim().replace(/\/+$/, '').replace(/\/mcp$/, '');
}

export class T3McpClient {
  private readonly oauthStatePath: string;
  private stored: StoredT3OAuth | null = null;
  private pendingFlows = new Map<string, PendingOAuthFlow>();
  private mcpSessionId: string | null = null;
  private serverName: string | null = null;
  private toolNames: string[] = [];
  private rpcCounter = 1;
  private lastError: string | null = null;

  constructor(oauthStatePath: string) {
    this.oauthStatePath = oauthStatePath;
    this.loadStored();
  }

  private loadStored(): void {
    try {
      if (!fs.existsSync(this.oauthStatePath)) return;
      const raw = fs.readFileSync(this.oauthStatePath, 'utf8');
      const parsed = JSON.parse(raw) as StoredT3OAuth;
      if (parsed && typeof parsed.accessToken === 'string' && typeof parsed.t3BaseUrl === 'string') {
        this.stored = parsed;
      }
    } catch {
      this.stored = null;
    }
  }

  private saveStored(data: StoredT3OAuth): void {
    fs.mkdirSync(path.dirname(this.oauthStatePath), { recursive: true, mode: 0o700 });
    fs.writeFileSync(this.oauthStatePath, JSON.stringify(data, null, 2), { mode: 0o600 });
    fs.chmodSync(this.oauthStatePath, 0o600);
    this.stored = data;
  }

  public isConnected(): boolean {
    if (!this.stored?.accessToken) return false;
    if (this.stored.expiresAt) {
      const exp = Date.parse(this.stored.expiresAt);
      if (Number.isFinite(exp) && exp <= Date.now()) {
        return false;
      }
    }
    return true;
  }

  public getStatus() {
    return {
      connected: this.isConnected(),
      t3BaseUrl: this.stored?.t3BaseUrl ?? null,
      mcpUrl: this.stored?.mcpUrl ?? null,
      serverName: this.serverName,
      expiresAt: this.stored?.expiresAt ?? null,
      toolCount: this.toolNames.length,
      tools: this.toolNames,
      lastError: this.lastError,
    };
  }

  public async discoverOAuth(t3BaseUrl: string): Promise<{
    origin: string;
    mcpUrl: string;
    resourceMeta: OAuthProtectedResourceMeta;
    authServerMeta: OAuthAuthServerMeta;
  }> {
    const origin = normalizeOrigin(t3BaseUrl);
    const prResp = await fetch(`${origin}/.well-known/oauth-protected-resource/mcp`, {
      signal: AbortSignal.timeout(8000),
    });
    if (!prResp.ok) {
      throw new Error(
        `T3 Code MCP OAuth metadata not reachable at ${origin} (HTTP ${prResp.status})`,
      );
    }
    const resourceMeta = (await prResp.json()) as OAuthProtectedResourceMeta;
    const mcpUrl = resourceMeta.resource || `${origin}/mcp`;
    const authOrigin = normalizeOrigin(resourceMeta.authorization_servers?.[0] || origin);

    const asResp = await fetch(`${authOrigin}/.well-known/oauth-authorization-server`, {
      signal: AbortSignal.timeout(8000),
    });
    if (!asResp.ok) {
      throw new Error(
        `T3 Code OAuth authorization server metadata unavailable at ${authOrigin} (HTTP ${asResp.status})`,
      );
    }
    const authServerMeta = (await asResp.json()) as OAuthAuthServerMeta;
    return { origin, mcpUrl, resourceMeta, authServerMeta };
  }

  public async startOAuthFlow(
    t3BaseUrl: string,
    redirectUri: string,
  ): Promise<{ authorizeUrl: string; state: string; mcpUrl: string }> {
    const { origin, mcpUrl, resourceMeta, authServerMeta } = await this.discoverOAuth(t3BaseUrl);

    if (!authServerMeta.registration_endpoint) {
      throw new Error('T3 Code OAuth server does not advertise dynamic client registration.');
    }

    const regResp = await fetch(authServerMeta.registration_endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        client_name: 'T3 Software Factory',
        redirect_uris: [redirectUri],
        grant_types: ['authorization_code'],
        response_types: ['code'],
        token_endpoint_auth_method: 'none',
      }),
      signal: AbortSignal.timeout(10000),
    });

    if (!regResp.ok) {
      const text = await regResp.text().catch(() => '');
      throw new Error(`Dynamic client registration failed (${regResp.status}): ${text.slice(0, 200)}`);
    }
    const regData = (await regResp.json()) as { client_id?: string };
    if (!regData.client_id) {
      throw new Error('OAuth registration response missing client_id.');
    }

    const codeVerifier = base64Url(crypto.randomBytes(32));
    const codeChallenge = base64Url(crypto.createHash('sha256').update(codeVerifier).digest());
    const state = base64Url(crypto.randomBytes(24));

    const scopes = (
      resourceMeta.scopes_supported?.length
        ? resourceMeta.scopes_supported
        : ['orchestration:read', 'orchestration:operate']
    ).join(' ');

    const authUrl = new URL(authServerMeta.authorization_endpoint);
    authUrl.searchParams.set('response_type', 'code');
    authUrl.searchParams.set('client_id', regData.client_id);
    authUrl.searchParams.set('redirect_uri', redirectUri);
    authUrl.searchParams.set('scope', scopes);
    authUrl.searchParams.set('state', state);
    authUrl.searchParams.set('code_challenge', codeChallenge);
    authUrl.searchParams.set('code_challenge_method', 'S256');
    authUrl.searchParams.set('resource', mcpUrl);

    // Prune stale pending flows (> 15 min)
    const now = Date.now();
    for (const [key, flow] of this.pendingFlows.entries()) {
      if (now - flow.createdAt > 15 * 60_000) this.pendingFlows.delete(key);
    }

    this.pendingFlows.set(state, {
      state,
      codeVerifier,
      t3BaseUrl: origin,
      mcpUrl,
      redirectUri,
      clientId: regData.client_id,
      tokenEndpoint: authServerMeta.token_endpoint,
      revocationEndpoint: authServerMeta.revocation_endpoint ?? null,
      createdAt: now,
    });

    return {
      authorizeUrl: authUrl.toString(),
      state,
      mcpUrl,
    };
  }

  public async completeOAuthFlow(code: string, state: string): Promise<{
    t3BaseUrl: string;
    mcpUrl: string;
    toolCount: number;
  }> {
    const flow = this.pendingFlows.get(state);
    if (!flow) {
      throw new Error('Invalid or expired OAuth state parameter. Restart Connect T3 Code.');
    }
    this.pendingFlows.delete(state);

    const form = new URLSearchParams();
    form.set('grant_type', 'authorization_code');
    form.set('code', code);
    form.set('redirect_uri', flow.redirectUri);
    form.set('client_id', flow.clientId);
    form.set('code_verifier', flow.codeVerifier);
    form.set('resource', flow.mcpUrl);

    const tokResp = await fetch(flow.tokenEndpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: form.toString(),
      signal: AbortSignal.timeout(10000),
    });

    if (!tokResp.ok) {
      const errBody = await tokResp.text().catch(() => '');
      throw new Error(`OAuth token exchange failed (${tokResp.status}): ${errBody.slice(0, 200)}`);
    }

    const tok = (await tokResp.json()) as {
      access_token?: string;
      refresh_token?: string;
      token_type?: string;
      expires_in?: number;
      scope?: string;
    };

    if (!tok.access_token) {
      throw new Error('OAuth token response did not include access_token.');
    }

    const expiresAt =
      typeof tok.expires_in === 'number' && Number.isFinite(tok.expires_in)
        ? new Date(Date.now() + tok.expires_in * 1000).toISOString()
        : null;

    this.mcpSessionId = null;
    this.saveStored({
      t3BaseUrl: flow.t3BaseUrl,
      mcpUrl: flow.mcpUrl,
      accessToken: tok.access_token,
      refreshToken: tok.refresh_token ?? null,
      tokenType: tok.token_type || 'Bearer',
      scope: tok.scope ?? null,
      expiresAt,
      clientId: flow.clientId,
      tokenEndpoint: flow.tokenEndpoint,
      revocationEndpoint: flow.revocationEndpoint,
      connectedAt: new Date().toISOString(),
    });

    await this.initializeSession();
    return {
      t3BaseUrl: flow.t3BaseUrl,
      mcpUrl: flow.mcpUrl,
      toolCount: this.toolNames.length,
    };
  }

  public async disconnect(): Promise<void> {
    if (this.stored?.revocationEndpoint && this.stored.accessToken) {
      try {
        const form = new URLSearchParams();
        form.set('token', this.stored.accessToken);
        form.set('client_id', this.stored.clientId);
        await fetch(this.stored.revocationEndpoint, {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body: form.toString(),
          signal: AbortSignal.timeout(5000),
        });
      } catch {
        // Best-effort remote revocation
      }
    }
    this.stored = null;
    this.mcpSessionId = null;
    this.serverName = null;
    this.toolNames = [];
    this.lastError = null;
    try {
      if (fs.existsSync(this.oauthStatePath)) {
        fs.unlinkSync(this.oauthStatePath);
      }
    } catch {
      // Ignore cleanup errors
    }
  }

  private async postJsonRpc(
    payload: Record<string, unknown>,
    opts?: { timeoutMs?: number; includeSession?: boolean },
  ): Promise<{ sessionId: string | null; response: JsonRpcResponse | null; status: number }> {
    if (!this.stored?.accessToken) {
      throw new Error('T3 Code MCP is not authenticated.');
    }

    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      Accept: 'application/json, text/event-stream',
      Authorization: `Bearer ${this.stored.accessToken}`,
    };
    if (opts?.includeSession !== false && this.mcpSessionId) {
      headers['Mcp-Session-Id'] = this.mcpSessionId;
    }

    const resp = await fetch(this.stored.mcpUrl, {
      method: 'POST',
      headers,
      body: JSON.stringify(payload),
      signal: AbortSignal.timeout(opts?.timeoutMs ?? 60_000),
    });

    const sessionId = resp.headers.get('mcp-session-id') ?? this.mcpSessionId;
    if (resp.status === 202 || resp.status === 204) {
      return { sessionId, response: null, status: resp.status };
    }

    if (!resp.ok) {
      const errText = await resp.text().catch(() => '');
      const err = new Error(`T3 MCP HTTP ${resp.status}: ${errText.slice(0, 300)}`) as Error & {
        statusCode?: number;
      };
      err.statusCode = resp.status;
      throw err;
    }

    const contentType = resp.headers.get('content-type') || '';
    const raw = await resp.text();
    if (!raw.trim()) {
      return { sessionId, response: null, status: resp.status };
    }

    if (contentType.includes('text/event-stream')) {
      const messages: JsonRpcResponse[] = [];
      for (const line of raw.split(/\r?\n/)) {
        if (line.startsWith('data:')) {
          const data = line.slice(5).trim();
          if (data && data !== '[DONE]') {
            try {
              messages.push(JSON.parse(data) as JsonRpcResponse);
            } catch {
              // Ignore non-JSON SSE heartbeat lines
            }
          }
        }
      }
      const matched =
        payload.id !== undefined
          ? messages.find((m) => m.id === payload.id) ?? messages[messages.length - 1] ?? null
          : messages[messages.length - 1] ?? null;
      return { sessionId, response: matched, status: resp.status };
    }

    return {
      sessionId,
      response: JSON.parse(raw) as JsonRpcResponse,
      status: resp.status,
    };
  }

  public async initializeSession(): Promise<void> {
    if (!this.isConnected()) {
      throw new Error('T3 Code MCP OAuth token missing or expired.');
    }

    try {
      const initRes = await this.postJsonRpc(
        {
          jsonrpc: '2.0',
          id: this.rpcCounter++,
          method: 'initialize',
          params: {
            protocolVersion: '2025-03-26',
            capabilities: {},
            clientInfo: { name: 't3-software-factory', version: '0.1.0' },
          },
        },
        { timeoutMs: 15_000, includeSession: false },
      );

      this.mcpSessionId = initRes.sessionId;
      const result = initRes.response?.result as
        | { serverInfo?: { name?: string; version?: string } }
        | undefined;
      this.serverName = result?.serverInfo?.name
        ? `${result.serverInfo.name}${result.serverInfo.version ? ` ${result.serverInfo.version}` : ''}`
        : 'T3 Code MCP';

      // Send initialized notification (best effort)
      try {
        await this.postJsonRpc(
          { jsonrpc: '2.0', method: 'notifications/initialized', params: {} },
          { timeoutMs: 5_000 },
        );
      } catch {
        // Some stateless MCP handlers ignore notifications
      }

      const listRes = await this.postJsonRpc(
        { jsonrpc: '2.0', id: this.rpcCounter++, method: 'tools/list', params: {} },
        { timeoutMs: 15_000 },
      );
      const tools = (
        (listRes.response?.result as { tools?: Array<{ name: string }> } | undefined)?.tools ?? []
      ).map((t) => t.name);
      this.toolNames = tools;
      this.lastError = null;
    } catch (err) {
      this.lastError = err instanceof Error ? err.message : String(err);
      throw err;
    }
  }

  public hasTool(name: string): boolean {
    return this.toolNames.includes(name);
  }

  public async callTool<T = Record<string, unknown>>(
    name: string,
    args: Record<string, unknown> = {},
    timeoutMs = 60_000,
  ): Promise<T> {
    if (!this.isConnected()) {
      throw new Error('T3 Code MCP is not connected. Complete OAuth in Connect & API.');
    }

    if (!this.mcpSessionId && this.toolNames.length === 0) {
      await this.initializeSession();
    }

    const execute = async (): Promise<T> => {
      const { response } = await this.postJsonRpc(
        {
          jsonrpc: '2.0',
          id: this.rpcCounter++,
          method: 'tools/call',
          params: { name, arguments: args },
        },
        { timeoutMs },
      );

      if (!response) {
        throw new Error(`Empty MCP response from tool "${name}"`);
      }
      if (response.error) {
        throw new Error(`MCP error (${response.error.code}): ${response.error.message}`);
      }

      const result = response.result as {
        content?: Array<{ type: string; text?: string }>;
        structuredContent?: unknown;
        isError?: boolean;
      };

      const textParts = (result?.content ?? [])
        .filter((c) => c.type === 'text' && typeof c.text === 'string')
        .map((c) => c.text as string);
      const combinedText = textParts.join('\n').trim();

      if (result?.isError) {
        throw new Error(combinedText || `Tool "${name}" reported an error.`);
      }

      if (result?.structuredContent !== undefined) {
        return result.structuredContent as T;
      }

      if (!combinedText) {
        return {} as T;
      }
      try {
        return JSON.parse(combinedText) as T;
      } catch {
        return { text: combinedText } as unknown as T;
      }
    };

    try {
      const res = await execute();
      this.lastError = null;
      return res;
    } catch (err) {
      const statusCode = (err as { statusCode?: number }).statusCode;
      if (statusCode === 400 || statusCode === 404) {
        // Stale session id: reinitialize once and retry
        this.mcpSessionId = null;
        await this.initializeSession();
        return execute();
      }
      this.lastError = err instanceof Error ? err.message : String(err);
      throw err;
    }
  }
}
