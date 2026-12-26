import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

export interface RuntimeConfig {
  port: number;
  host: string;
  factoryHome: string;
  dbPath: string;
  oauthStatePath: string;
  factoryBaseUrl: string;
  initialT3BaseUrl: string | null;
  t3Bin: string;
  t3BaseDir: string | null;
  defaultMaxConcurrency: number;
  defaultSerializePerRepo: boolean;
  defaultPollIntervalMs: number;
  requireAuth: boolean;
  allowLocalhostUiWithoutAuth: boolean;
}

function parseBool(value: string | undefined, fallback: boolean): boolean {
  if (value === undefined) return fallback;
  const v = value.trim().toLowerCase();
  if (['1', 'true', 'yes', 'on'].includes(v)) return true;
  if (['0', 'false', 'no', 'off'].includes(v)) return false;
  return fallback;
}

function parseIntEnv(value: string | undefined, fallback: number, min: number, max: number): number {
  if (!value) return fallback;
  const n = Number.parseInt(value, 10);
  if (!Number.isFinite(n)) return fallback;
  return Math.max(min, Math.min(max, n));
}

export function isLoopbackHost(host: string): boolean {
  const h = host.trim().toLowerCase();
  return h === '127.0.0.1' || h === 'localhost' || h === '::1';
}

export function loadRuntimeConfig(): RuntimeConfig {
  const host = process.env.T3_FACTORY_HOST?.trim() || '127.0.0.1';
  const port = parseIntEnv(process.env.T3_FACTORY_PORT, 4377, 1, 65535);
  const factoryHome =
    process.env.T3_FACTORY_HOME?.trim() || path.join(os.homedir(), '.t3-factory');

  fs.mkdirSync(factoryHome, { recursive: true, mode: 0o700 });

  const defaultBaseHost = host === '0.0.0.0' || host === '::' ? '127.0.0.1' : host;
  const factoryBaseUrl = (
    process.env.T3_FACTORY_BASE_URL?.trim() || `http://${defaultBaseHost}:${port}`
  ).replace(/\/+$/, '');

  const initialT3BaseUrl = process.env.T3_CODE_URL?.trim()
    ? process.env.T3_CODE_URL.trim().replace(/\/+$/, '')
    : null;

  const loopback = isLoopbackHost(host);
  const requireAuth = parseBool(process.env.T3_FACTORY_REQUIRE_AUTH, !loopback);
  const allowLocalhostUiWithoutAuth = parseBool(
    process.env.T3_FACTORY_ALLOW_LOCALHOST_UI,
    true,
  );

  return {
    port,
    host,
    factoryHome,
    dbPath: path.join(factoryHome, 'factory.db'),
    oauthStatePath: path.join(factoryHome, 't3-oauth.json'),
    factoryBaseUrl,
    initialT3BaseUrl,
    t3Bin: process.env.T3_BIN?.trim() || 't3',
    t3BaseDir: process.env.T3_CODE_HOME?.trim() || null,
    defaultMaxConcurrency: parseIntEnv(process.env.T3_FACTORY_MAX_CONCURRENCY, 4, 1, 32),
    defaultSerializePerRepo: parseBool(process.env.T3_FACTORY_SERIALIZE_PER_REPO, true),
    defaultPollIntervalMs: parseIntEnv(process.env.T3_FACTORY_POLL_INTERVAL_MS, 5000, 1500, 60000),
    requireAuth,
    allowLocalhostUiWithoutAuth,
  };
}
