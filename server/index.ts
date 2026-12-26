import { serve } from '@hono/node-server';
import { createFactoryApp } from './app.js';
import { loadRuntimeConfig } from './config.js';
import { FactoryDatabase } from './db.js';
import { FactoryEngine } from './factory/engine.js';
import { FactoryEventBus } from './factory/event-bus.js';
import { T3CliAdapter } from './t3/cli-adapter.js';
import { HybridT3Bridge } from './t3/hybrid-bridge.js';
import { T3McpClient } from './t3/mcp-client.js';

export function startFactoryServer() {
  const config = loadRuntimeConfig();
  const db = new FactoryDatabase(config.dbPath);
  if (config.initialT3BaseUrl && !db.getSetting('t3BaseUrl')) {
    db.setSetting('t3BaseUrl', config.initialT3BaseUrl);
  }

  const mcpClient = new T3McpClient(config.oauthStatePath);
  const cliAdapter = new T3CliAdapter(config.t3Bin, config.t3BaseDir);
  const bridge = new HybridT3Bridge(mcpClient, cliAdapter, db);
  const bus = new FactoryEventBus();
  const engine = new FactoryEngine(db, bridge, bus, config);

  const app = createFactoryApp({ config, db, bridge, engine, bus });
  engine.start();

  const server = serve(
    {
      fetch: app.fetch,
      hostname: config.host,
      port: config.port,
    },
    (info) => {
      const displayHost = info.address === '::' || info.address === '0.0.0.0' ? '127.0.0.1' : info.address;
      console.log(`T3 Software Factory listening on http://${displayHost}:${info.port}`);
      console.log(`  Web UI & API: http://${displayHost}:${info.port}/`);
      console.log(`  Factory MCP:  http://${displayHost}:${info.port}/mcp`);
      console.log(`  State dir:    ${config.factoryHome}`);
    },
  );

  const shutdown = () => {
    engine.stop();
    server.close();
    db.close();
    process.exit(0);
  };

  process.on('SIGINT', shutdown);
  process.on('SIGTERM', shutdown);

  return { server, app, engine, bridge, db, config };
}

// Run when executed directly
const isDirect =
  process.argv[1]?.endsWith('server/index.ts') ||
  process.argv[1]?.endsWith('server/index.js');

if (isDirect) {
  startFactoryServer();
}
