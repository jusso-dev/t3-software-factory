import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Activity,
  CalendarClock,
  FolderGit2,
  GitMerge,
  ListChecks,
  Moon,
  Plug,
  RefreshCw,
  Sun,
} from 'lucide-react';
import type {
  Blueprint,
  FactoryOverview,
  LinkedEnvironmentSummary,
  ProviderCapabilitySummary,
} from '@shared/types';
import { InspectorDrawer, type InspectorTarget } from './components/InspectorDrawer';
import { StatusPill } from './components/StatusPill';
import { api, getStoredToken, onStoredTokenChange, subscribeEventStream } from './lib/api';
import { BlueprintsView } from './views/BlueprintsView';
import { ConnectView } from './views/ConnectView';
import { FloorView } from './views/FloorView';
import { JobsView } from './views/JobsView';
import { ReposFleetView } from './views/ReposFleetView';
import { SchedulesView } from './views/SchedulesView';

type ViewId = 'floor' | 'jobs' | 'schedules' | 'blueprints' | 'repos' | 'connect';

const NAV_ITEMS: Array<{ id: ViewId; label: string; icon: React.ComponentType<{ size?: number }> }> = [
  { id: 'floor', label: 'Shop Floor', icon: Activity },
  { id: 'jobs', label: 'Jobs & Threads', icon: ListChecks },
  { id: 'schedules', label: 'Schedules', icon: CalendarClock },
  { id: 'blueprints', label: 'Blueprints', icon: GitMerge },
  { id: 'repos', label: 'Repos & Fleet', icon: FolderGit2 },
  { id: 'connect', label: 'Connect & API', icon: Plug },
];

export const App: React.FC = () => {
  const [view, setView] = useState<ViewId>(() => {
    const param = new URLSearchParams(window.location.search).get('view') as ViewId | null;
    return param && NAV_ITEMS.some((n) => n.id === param) ? param : 'floor';
  });
  const [theme, setTheme] = useState<'light' | 'dark'>(() => {
    try {
      return localStorage.getItem('t3_factory_theme') === 'dark' ? 'dark' : 'light';
    } catch {
      return 'light';
    }
  });
  const [overview, setOverview] = useState<FactoryOverview | null>(null);
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [providers, setProviders] = useState<ProviderCapabilitySummary[]>([]);
  const [environments, setEnvironments] = useState<LinkedEnvironmentSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingCaps, setLoadingCaps] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [sseLive, setSseLive] = useState(false);
  const [tokenRevision, setTokenRevision] = useState(0);
  const lastTokenRef = useRef<string>(getStoredToken());
  const [inspector, setInspector] = useState<InspectorTarget | null>(null);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem('t3_factory_theme', theme);
    } catch {
      // Ignore
    }
  }, [theme]);

  const loadAll = useCallback(async () => {
    const currentToken = getStoredToken();
    if (currentToken !== lastTokenRef.current) {
      lastTokenRef.current = currentToken;
      setTokenRevision((rev) => rev + 1);
    }
    try {
      const [ov, bp] = await Promise.all([api.getOverview(), api.listBlueprints()]);
      setOverview(ov);
      setBlueprints(bp.blueprints);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  const loadCapabilities = useCallback(async (force = false) => {
    setLoadingCaps(true);
    try {
      const caps = await api.getCapabilities(force);
      setProviders(caps.providers);
      setEnvironments(caps.environments);
    } catch {
      // Ignore capability probe failures
    } finally {
      setLoadingCaps(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
    void loadCapabilities(false);
    const poll = setInterval(() => {
      void loadAll();
    }, 10_000);
    return () => clearInterval(poll);
  }, [loadAll, loadCapabilities]);

  // Track Factory API token changes (ConnectView Apply Token or cross-tab localStorage updates)
  useEffect(() => {
    return onStoredTokenChange(() => {
      lastTokenRef.current = getStoredToken();
      setTokenRevision((rev) => rev + 1);
    });
  }, []);

  // Live authenticated SSE updates
  useEffect(() => {
    setSseLive(false);
    const stream = subscribeEventStream({
      onFrame: (frame) => {
        switch (frame.event) {
          case 'connected':
            setSseLive(true);
            break;
          case 'job':
          case 'schedule':
          case 'event':
            void loadAll();
            break;
          case 'heartbeat':
            break;
          default:
            break;
        }
      },
      onDisconnected: () => setSseLive(false),
    });

    return () => {
      stream.close();
    };
  }, [loadAll, tokenRevision]);

  const navigate = (next: string) => {
    if (NAV_ITEMS.some((n) => n.id === next)) {
      setView(next as ViewId);
      const url = new URL(window.location.href);
      url.searchParams.set('view', next);
      window.history.replaceState({}, '', url.toString());
    }
  };

  return (
    <div className="flex min-h-screen flex-col md:flex-row">
      {/* Left Navigation Rail */}
      <aside
        className="flex shrink-0 flex-col justify-between md:w-56"
        style={{
          backgroundColor: 'var(--bg-surface)',
          borderRight: '1px solid var(--border-hairline)',
          borderBottom: '1px solid var(--border-hairline)',
        }}
      >
        <div>
          <div
            className="flex items-center justify-between px-4 py-3.5"
            style={{ borderBottom: '1px solid var(--border-hairline)' }}
          >
            <div>
              <div className="flex items-center gap-2">
                <span
                  className="inline-flex h-5 w-5 items-center justify-center rounded font-mono-tabular text-[11px] font-bold"
                  style={{ backgroundColor: 'var(--accent)', color: 'var(--accent-ink)' }}
                >
                  T3
                </span>
                <span className="text-sm font-bold tracking-tight">Software Factory</span>
              </div>
              <div className="mt-0.5 font-mono-tabular text-[10.5px]" style={{ color: 'var(--ink-muted)' }}>
                control plane v0.1
              </div>
            </div>
            <button
              type="button"
              onClick={() => setTheme((t) => (t === 'light' ? 'dark' : 'light'))}
              className="btn-secondary p-1.5"
              title="Toggle light/dark workshop theme"
              aria-label="Toggle theme"
            >
              {theme === 'light' ? <Moon size={13} /> : <Sun size={13} />}
            </button>
          </div>

          <nav className="flex gap-1 overflow-x-auto p-2 md:flex-col">
            {NAV_ITEMS.map((item) => {
              const Icon = item.icon;
              const active = view === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => navigate(item.id)}
                  className="flex items-center gap-2.5 rounded-md px-3 py-2 text-left text-[13px] font-medium whitespace-nowrap transition-colors"
                  style={{
                    backgroundColor: active ? 'var(--accent-tint)' : 'transparent',
                    color: active ? 'var(--accent)' : 'var(--ink-secondary)',
                    border: active
                      ? '1px solid color-mix(in oklch, var(--accent) 28%, transparent)'
                      : '1px solid transparent',
                    cursor: 'pointer',
                  }}
                >
                  <Icon size={15} />
                  <span>{item.label}</span>
                </button>
              );
            })}
          </nav>
        </div>

        {/* Bottom Connection Telemetry */}
        <div
          className="hidden space-y-2 p-3.5 text-xs md:block"
          style={{ borderTop: '1px solid var(--border-hairline)' }}
        >
          <div className="flex items-center justify-between">
            <span style={{ color: 'var(--ink-muted)' }}>T3 Bridge</span>
            <StatusPill status={overview?.connection.mode === 'disconnected' ? 'disconnected' : overview?.connection.mcpConnected ? 'connected' : 'queued'} compact />
          </div>
          <div className="font-mono-tabular text-[11px] truncate" style={{ color: 'var(--ink-secondary)' }}>
            {overview?.connection.mode || 'connecting'} · {overview?.connection.t3BaseUrl || '...'}
          </div>
          <div className="flex items-center justify-between pt-1 text-[11px]" style={{ color: 'var(--ink-muted)' }}>
            <span className="inline-flex items-center gap-1.5">
              <span
                className={sseLive ? 'animate-pulse-dot' : ''}
                style={{
                  width: 6,
                  height: 6,
                  borderRadius: '50%',
                  backgroundColor: sseLive ? 'var(--signal-ok)' : 'var(--ink-muted)',
                }}
              />
              {sseLive ? 'SSE live' : 'polling'}
            </span>
            <button
              type="button"
              onClick={() => void loadAll()}
              style={{
                background: 'none',
                border: 0,
                color: 'var(--ink-secondary)',
                cursor: 'pointer',
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                fontSize: 11,
              }}
            >
              <RefreshCw size={11} /> Sync
            </button>
          </div>
        </div>
      </aside>

      {/* Main Content Workspace */}
      <main className="min-w-0 flex-1 overflow-y-auto px-5 py-6 lg:px-8">
        <div className="mx-auto max-w-6xl">
          {error && (
            <div
              className="mb-4 rounded-lg px-4 py-3 text-xs"
              style={{
                backgroundColor: 'var(--signal-err-bg)',
                color: 'var(--signal-err)',
                border: '1px solid color-mix(in oklch, var(--signal-err) 35%, transparent)',
              }}
            >
              {error}
            </div>
          )}

          {loading || !overview ? (
            <div className="py-20 text-center text-sm" style={{ color: 'var(--ink-muted)' }}>
              Connecting to T3 Software Factory...
            </div>
          ) : (
            <>
              {view === 'floor' && (
                <FloorView
                  overview={overview}
                  blueprints={blueprints}
                  providers={providers}
                  onInspect={setInspector}
                  onRefresh={() => void loadAll()}
                  onNavigate={navigate}
                />
              )}
              {view === 'jobs' && (
                <JobsView
                  overview={overview}
                  blueprints={blueprints}
                  onInspect={setInspector}
                  onRefresh={() => void loadAll()}
                />
              )}
              {view === 'schedules' && (
                <SchedulesView
                  overview={overview}
                  blueprints={blueprints}
                  onRefresh={() => void loadAll()}
                />
              )}
              {view === 'blueprints' && (
                <BlueprintsView
                  blueprints={blueprints}
                  overview={overview}
                  onInspect={setInspector}
                  onRefresh={() => void loadAll()}
                />
              )}
              {view === 'repos' && (
                <ReposFleetView
                  overview={overview}
                  providers={providers}
                  environments={environments}
                  onRefresh={() => void loadAll()}
                  onRefreshCapabilities={() => void loadCapabilities(true)}
                  loadingCaps={loadingCaps}
                />
              )}
              {view === 'connect' && (
                <ConnectView overview={overview} onRefresh={() => void loadAll()} />
              )}
            </>
          )}
        </div>
      </main>

      <InspectorDrawer
        target={inspector}
        onClose={() => setInspector(null)}
        onRefresh={() => void loadAll()}
      />
    </div>
  );
};
