import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  CalendarClock,
  ChevronRight,
  CornerDownLeft,
  FolderGit2,
  GitMerge,
  ListChecks,
  Menu,
  Moon,
  Plug,
  RefreshCw,
  Search,
  Sun,
  Terminal,
  X,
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

interface NavItemDef {
  id: ViewId;
  label: string;
  section: string;
  subtitle: string;
  icon: React.ComponentType<{ size?: number }>;
}

const NAV_GROUPS: Array<{ title: string; items: NavItemDef[] }> = [
  {
    title: 'Operations',
    items: [
      {
        id: 'floor',
        label: 'Shop Floor',
        section: 'Operations',
        subtitle: 'Live fleet telemetry, dispatch workbench, and attention gates',
        icon: Activity,
      },
      {
        id: 'jobs',
        label: 'Jobs & Threads',
        section: 'Operations',
        subtitle: 'Factory pipelines, multi-repo sweeps, and live T3 threads',
        icon: ListChecks,
      },
    ],
  },
  {
    title: 'Automation',
    items: [
      {
        id: 'schedules',
        label: 'Schedules',
        section: 'Automation',
        subtitle: 'Recurring cron triggers, intervals, and signed webhooks',
        icon: CalendarClock,
      },
      {
        id: 'blueprints',
        label: 'Blueprints',
        section: 'Automation',
        subtitle: 'Multi-stage agent workflows with structured handoffs',
        icon: GitMerge,
      },
    ],
  },
  {
    title: 'Infrastructure',
    items: [
      {
        id: 'repos',
        label: 'Repos & Fleet',
        section: 'Infrastructure',
        subtitle: 'Registered repositories, linked hosts, and provider matrix',
        icon: FolderGit2,
      },
      {
        id: 'connect',
        label: 'Connect & API',
        section: 'Infrastructure',
        subtitle: 'T3 Code OAuth bridge, MCP snippets, and scoped agent keys',
        icon: Plug,
      },
    ],
  },
];

const ALL_NAV_ITEMS: NavItemDef[] = NAV_GROUPS.flatMap((g) => g.items);

function formatHostDisplay(rawUrl: string | null | undefined): string {
  if (!rawUrl) return 'connecting…';
  try {
    const parsed = new URL(rawUrl);
    return parsed.host || rawUrl;
  } catch {
    return rawUrl.replace(/^https?:\/\//, '');
  }
}

interface CommandItem {
  id: string;
  group: string;
  label: string;
  meta?: string;
  icon: React.ComponentType<{ size?: number }>;
  onSelect: () => void;
}

export const App: React.FC = () => {
  const [view, setView] = useState<ViewId>(() => {
    const param = new URLSearchParams(window.location.search).get('view') as ViewId | null;
    return param && ALL_NAV_ITEMS.some((n) => n.id === param) ? param : 'floor';
  });
  const [theme, setTheme] = useState<'light' | 'dark'>(() => {
    try {
      const stored = localStorage.getItem('t3_factory_theme');
      if (stored === 'dark' || stored === 'light') return stored;
      if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
        return 'dark';
      }
      return 'light';
    } catch {
      return 'light';
    }
  });
  const [overview, setOverview] = useState<FactoryOverview | null>(null);
  const [blueprints, setBlueprints] = useState<Blueprint[]>([]);
  const [providers, setProviders] = useState<ProviderCapabilitySummary[]>([]);
  const [environments, setEnvironments] = useState<LinkedEnvironmentSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [loadingCaps, setLoadingCaps] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [sseLive, setSseLive] = useState(false);
  const [tokenRevision, setTokenRevision] = useState(0);
  const lastTokenRef = useRef<string>(getStoredToken());
  const [inspector, setInspector] = useState<InspectorTarget | null>(null);

  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [cmdQuery, setCmdQuery] = useState('');
  const [cmdIndex, setCmdIndex] = useState(0);
  const cmdInputRef = useRef<HTMLInputElement | null>(null);
  const cmdPrevFocusRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem('t3_factory_theme', theme);
    } catch {
      // Ignore storage errors
    }
  }, [theme]);

  const loadAll = useCallback(async (manual = false) => {
    const started = Date.now();
    if (manual) setSyncing(true);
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
      if (manual) {
        const elapsed = Date.now() - started;
        const remaining = Math.max(0, 350 - elapsed);
        window.setTimeout(() => setSyncing(false), remaining);
      }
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
    void loadAll(false);
    void loadCapabilities(false);
    const poll = setInterval(() => {
      void loadAll(false);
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
            void loadAll(false);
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

  const navigate = useCallback((next: string) => {
    if (ALL_NAV_ITEMS.some((n) => n.id === next)) {
      setView(next as ViewId);
      setMobileNavOpen(false);
      const url = new URL(window.location.href);
      url.searchParams.set('view', next);
      window.history.replaceState({}, '', url.toString());
    }
  }, []);

  // Global keyboard shortcuts: ⌘K / Ctrl+K for command palette, Escape for modal/drawer
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((prev) => {
          const next = !prev;
          if (next) {
            cmdPrevFocusRef.current = document.activeElement as HTMLElement | null;
            setCmdQuery('');
            setCmdIndex(0);
          }
          return next;
        });
      } else if (e.key === 'Escape') {
        if (cmdOpen) {
          e.preventDefault();
          e.stopImmediatePropagation();
          setCmdOpen(false);
        } else if (mobileNavOpen) {
          e.preventDefault();
          setMobileNavOpen(false);
        }
      }
    };
    window.addEventListener('keydown', onKeyDown, { capture: true });
    return () => window.removeEventListener('keydown', onKeyDown, { capture: true });
  }, [cmdOpen, mobileNavOpen]);

  useEffect(() => {
    if (cmdOpen) {
      cmdInputRef.current?.focus({ preventScroll: true });
    } else if (cmdPrevFocusRef.current) {
      cmdPrevFocusRef.current.focus?.({ preventScroll: true });
      cmdPrevFocusRef.current = null;
    }
  }, [cmdOpen]);

  const activeNav = ALL_NAV_ITEMS.find((n) => n.id === view) || ALL_NAV_ITEMS[0];

  const activeWorkCount = overview
    ? overview.counts.activeJobs + overview.counts.activeT3Threads
    : 0;
  const waitingCount = overview
    ? overview.counts.waitingJobs + overview.counts.waitingT3Threads
    : 0;

  const commandItems = useMemo<CommandItem[]>(() => {
    const items: CommandItem[] = [];

    for (const nav of ALL_NAV_ITEMS) {
      items.push({
        id: `nav:${nav.id}`,
        group: 'Navigate',
        label: nav.label,
        meta: nav.section,
        icon: nav.icon,
        onSelect: () => {
          navigate(nav.id);
          setCmdOpen(false);
        },
      });
    }

    items.push(
      {
        id: 'act:sync',
        group: 'Actions',
        label: 'Sync control plane now',
        meta: sseLive ? 'SSE live' : 'polling',
        icon: RefreshCw,
        onSelect: () => {
          setCmdOpen(false);
          void loadAll(true);
        },
      },
      {
        id: 'act:theme',
        group: 'Actions',
        label: theme === 'light' ? 'Switch to dark theme' : 'Switch to light theme',
        meta: theme,
        icon: theme === 'light' ? Moon : Sun,
        onSelect: () => {
          setTheme((t) => (t === 'light' ? 'dark' : 'light'));
          setCmdOpen(false);
        },
      },
    );

    if (overview) {
      for (const job of overview.jobs.slice(0, 6)) {
        items.push({
          id: `job:${job.id}`,
          group: 'Recent Jobs',
          label: job.title,
          meta: `${job.repoName} · ${job.status}`,
          icon: Terminal,
          onSelect: () => {
            setInspector({ kind: 'job', job });
            setCmdOpen(false);
          },
        });
      }

      for (const thread of overview.threads.slice(0, 4)) {
        items.push({
          id: `thread:${thread.threadId}`,
          group: 'Live Threads',
          label: thread.title,
          meta: `${thread.projectName || 'T3'} · ${thread.status}`,
          icon: Activity,
          onSelect: () => {
            setInspector({ kind: 'thread', thread });
            setCmdOpen(false);
          },
        });
      }

      for (const repo of overview.repos.slice(0, 6)) {
        items.push({
          id: `repo:${repo.id}`,
          group: 'Repositories',
          label: repo.title,
          meta: repo.workspaceRoot,
          icon: FolderGit2,
          onSelect: () => {
            navigate('repos');
            setCmdOpen(false);
          },
        });
      }
    }

    const q = cmdQuery.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (item) =>
        item.label.toLowerCase().includes(q) ||
        item.group.toLowerCase().includes(q) ||
        (item.meta || '').toLowerCase().includes(q),
    );
  }, [cmdQuery, loadAll, navigate, overview, sseLive, theme]);

  useEffect(() => {
    setCmdIndex(0);
  }, [cmdQuery]);

  const handleCmdKeyDown = (e: React.KeyboardEvent) => {
    if (commandItems.length === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setCmdIndex((idx) => (idx + 1) % commandItems.length);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setCmdIndex((idx) => (idx - 1 + commandItems.length) % commandItems.length);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      commandItems[cmdIndex]?.onSelect();
    }
  };

  const renderRailBadge = (id: ViewId) => {
    if (!overview) return null;
    if (id === 'jobs') {
      return (
        <span className="inline-flex items-center gap-1">
          {waitingCount > 0 && (
            <span className="nav-badge nav-badge--warn" title="Waiting for human input">
              {waitingCount}
            </span>
          )}
          {activeWorkCount > 0 && (
            <span className="nav-badge" title="Active workers">
              {activeWorkCount}
            </span>
          )}
        </span>
      );
    }
    if (id === 'schedules' && overview.counts.enabledSchedulesCount > 0) {
      return <span className="nav-badge">{overview.counts.enabledSchedulesCount}</span>;
    }
    if (id === 'blueprints' && blueprints.length > 0) {
      return <span className="nav-badge">{blueprints.length}</span>;
    }
    if (id === 'repos' && overview.counts.reposCount > 0) {
      return <span className="nav-badge">{overview.counts.reposCount}</span>;
    }
    if (id === 'connect' && overview.connection.mode === 'disconnected') {
      return <span className="nav-badge nav-badge--warn">!</span>;
    }
    return null;
  };

  const bridgeStatus =
    overview?.connection.mode === 'disconnected'
      ? 'disconnected'
      : overview?.connection.mcpConnected
        ? 'connected'
        : 'queued';

  const renderRailContent = (showClose: boolean) => (
    <div className="flex h-full flex-col justify-between">
      <div>
        {/* Brand Header */}
        <div
          className="flex h-14 items-center justify-between px-4"
          style={{ borderBottom: '1px solid var(--border-hairline)' }}
        >
          <div className="flex min-w-0 items-center gap-2.5">
            <span
              className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md"
              style={{
                backgroundColor: 'var(--accent)',
                color: 'var(--accent-ink)',
              }}
              aria-hidden="true"
            >
              <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                <rect x="2" y="2.5" width="12" height="2.2" rx="0.6" fill="currentColor" />
                <rect x="4.5" y="6.9" width="7" height="2.2" rx="0.6" fill="currentColor" />
                <rect x="6.9" y="11.3" width="2.2" height="2.4" rx="0.6" fill="currentColor" />
              </svg>
            </span>
            <div className="min-w-0">
              <div
                className="font-display truncate text-sm font-semibold leading-tight"
                style={{ color: 'var(--ink-primary)' }}
              >
                T3 Factory
              </div>
              <div
                className="font-mono-tabular text-[10px] uppercase tracking-wider"
                style={{ color: 'var(--ink-muted)' }}
              >
                Control Plane
              </div>
            </div>
          </div>

          {showClose && (
            <button
              type="button"
              className="btn-ghost btn-icon md:hidden"
              onClick={() => setMobileNavOpen(false)}
              aria-label="Close navigation menu"
            >
              <X size={15} />
            </button>
          )}
        </div>

        {/* Grouped Navigation */}
        <nav className="space-y-5 p-3" aria-label="Primary navigation">
          {NAV_GROUPS.map((group) => (
            <div key={group.title}>
              <div className="nav-group-label">{group.title}</div>
              <div className="space-y-0.5">
                {group.items.map((item) => {
                  const Icon = item.icon;
                  const active = view === item.id;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => navigate(item.id)}
                      aria-current={active ? 'page' : undefined}
                      className="nav-item"
                    >
                      <span className="flex min-w-0 items-center gap-2.5">
                        <Icon size={15} />
                        <span className="truncate">{item.label}</span>
                      </span>
                      {renderRailBadge(item.id)}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </nav>
      </div>

      {/* System Telemetry Card */}
      <div className="p-3" style={{ borderTop: '1px solid var(--border-hairline)' }}>
        <div className="surface-subtle space-y-2.5 p-3">
          <div className="flex items-center justify-between gap-2">
            <span
              className="text-[10.5px] font-semibold uppercase tracking-wider"
              style={{ color: 'var(--ink-muted)' }}
            >
              System Telemetry
            </span>
            <StatusPill status={bridgeStatus} compact />
          </div>

          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="badge-mono">
              {overview?.connection.mode || 'connecting'}
            </span>
            <span
              className="font-mono-tabular truncate text-[11px]"
              style={{ color: 'var(--ink-secondary)' }}
              title={overview?.connection.t3BaseUrl || undefined}
            >
              {formatHostDisplay(overview?.connection.t3BaseUrl)}
            </span>
          </div>

          <div
            className="flex items-center justify-between pt-2 text-[11px]"
            style={{
              borderTop: '1px solid var(--border-hairline)',
              color: 'var(--ink-muted)',
            }}
          >
            <span className="inline-flex items-center gap-1.5 font-mono-tabular">
              <span
                className={sseLive ? 'animate-pulse-dot' : ''}
                style={{
                  width: 6,
                  height: 6,
                  borderRadius: 'var(--radius-pill)',
                  backgroundColor: sseLive ? 'var(--signal-ok)' : 'var(--ink-muted)',
                }}
                aria-hidden="true"
              />
              <span>{sseLive ? 'SSE live' : 'polling'}</span>
            </span>
            {overview && (
              <span className="font-mono-tabular">
                {overview.config.maxConcurrency}w cap
              </span>
            )}
          </div>
        </div>
      </div>
    </div>
  );

  return (
    <div className="flex min-h-dvh">
      {/* Desktop Left Rail (248px) */}
      <aside className="app-rail sticky top-0 hidden h-dvh w-[248px] shrink-0 flex-col overflow-y-auto md:flex">
        {renderRailContent(false)}
      </aside>

      {/* Mobile Slide-over Navigation Drawer (< 768px) */}
      {mobileNavOpen && (
        <div
          className="drawer-backdrop flex md:hidden"
          onClick={() => setMobileNavOpen(false)}
          role="presentation"
        >
          <aside
            className="drawer-panel--left h-full w-[264px] max-w-[85%] overflow-y-auto"
            role="dialog"
            aria-modal="true"
            aria-label="Navigation menu"
            onClick={(e) => e.stopPropagation()}
          >
            {renderRailContent(true)}
          </aside>
        </div>
      )}

      {/* Workspace Column */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Sticky Top Utility Header (56px) */}
        <header className="app-header flex items-center justify-between gap-3 px-4 lg:px-7">
          <div className="flex min-w-0 items-center gap-2.5">
            <button
              type="button"
              className="btn-secondary btn-icon md:hidden"
              onClick={() => setMobileNavOpen(true)}
              aria-label="Open navigation menu"
            >
              <Menu size={15} />
            </button>

            <div className="flex min-w-0 items-center gap-1.5 text-sm">
              <span
                className="hidden text-xs font-medium sm:inline"
                style={{ color: 'var(--ink-muted)' }}
              >
                {activeNav.section}
              </span>
              <ChevronRight
                size={13}
                className="hidden shrink-0 sm:inline"
                style={{ color: 'var(--ink-muted)' }}
                aria-hidden="true"
              />
              <h1
                className="font-display m-0 truncate text-[15px] font-semibold"
                style={{ color: 'var(--ink-primary)' }}
              >
                {activeNav.label}
              </h1>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <button
              type="button"
              className="btn-secondary"
              onClick={() => {
                cmdPrevFocusRef.current = document.activeElement as HTMLElement | null;
                setCmdQuery('');
                setCmdIndex(0);
                setCmdOpen(true);
              }}
              aria-label="Open command palette"
            >
              <Search size={13} style={{ color: 'var(--ink-muted)' }} />
              <span className="hidden text-xs sm:inline" style={{ color: 'var(--ink-secondary)' }}>
                Jump to…
              </span>
              <kbd className="kbd-chip">⌘K</kbd>
            </button>

            <button
              type="button"
              className="btn-secondary"
              onClick={() => void loadAll(true)}
              aria-label="Sync control plane"
              title="Sync now"
            >
              <RefreshCw size={13} className={syncing ? 'animate-spin' : ''} />
              <span className="hidden sm:inline">Sync</span>
            </button>

            <button
              type="button"
              className="btn-secondary btn-icon"
              onClick={() => setTheme((t) => (t === 'light' ? 'dark' : 'light'))}
              title={theme === 'light' ? 'Switch to dark theme' : 'Switch to light theme'}
              aria-label="Toggle color theme"
            >
              {theme === 'light' ? <Moon size={14} /> : <Sun size={14} />}
            </button>
          </div>
        </header>

        {/* Main View Canvas */}
        <main className="min-w-0 flex-1 px-4 py-6 lg:px-7">
          <div className="mx-auto max-w-6xl">
            {error && (
              <div className="alert-banner alert-banner--error mb-5 text-xs" role="alert">
                <span>{error}</span>
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => void loadAll(true)}
                >
                  Retry
                </button>
              </div>
            )}

            {loading || !overview ? (
              <div className="empty-state surface my-8">
                <RefreshCw size={16} className="animate-spin" style={{ color: 'var(--accent)' }} />
                <span>Connecting to T3 Software Factory…</span>
              </div>
            ) : (
              <>
                {view === 'floor' && (
                  <FloorView
                    overview={overview}
                    blueprints={blueprints}
                    providers={providers}
                    onInspect={setInspector}
                    onRefresh={() => void loadAll(false)}
                    onNavigate={navigate}
                  />
                )}
                {view === 'jobs' && (
                  <JobsView
                    overview={overview}
                    blueprints={blueprints}
                    onInspect={setInspector}
                    onRefresh={() => void loadAll(false)}
                  />
                )}
                {view === 'schedules' && (
                  <SchedulesView
                    overview={overview}
                    blueprints={blueprints}
                    onRefresh={() => void loadAll(false)}
                  />
                )}
                {view === 'blueprints' && (
                  <BlueprintsView
                    blueprints={blueprints}
                    overview={overview}
                    onInspect={setInspector}
                    onRefresh={() => void loadAll(false)}
                  />
                )}
                {view === 'repos' && (
                  <ReposFleetView
                    overview={overview}
                    providers={providers}
                    environments={environments}
                    onRefresh={() => void loadAll(false)}
                    onRefreshCapabilities={() => void loadCapabilities(true)}
                    loadingCaps={loadingCaps}
                  />
                )}
                {view === 'connect' && (
                  <ConnectView overview={overview} onRefresh={() => void loadAll(false)} />
                )}
              </>
            )}
          </div>
        </main>
      </div>

      {/* Slide-over Inspector Drawer */}
      <InspectorDrawer
        target={inspector}
        onClose={() => setInspector(null)}
        onRefresh={() => void loadAll(false)}
      />

      {/* Keyboard-Accessible ⌘K Command Palette */}
      {cmdOpen && (
        <div
          className="cmd-backdrop"
          onClick={() => setCmdOpen(false)}
          role="presentation"
        >
          <div
            className="cmd-dialog"
            role="dialog"
            aria-modal="true"
            aria-label="Command palette"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="cmd-search-bar">
              <Search size={15} style={{ color: 'var(--ink-muted)', flexShrink: 0 }} />
              <input
                ref={cmdInputRef}
                type="text"
                value={cmdQuery}
                onChange={(e) => setCmdQuery(e.target.value)}
                onKeyDown={handleCmdKeyDown}
                placeholder="Jump to view, job, thread, repo, or action…"
                className="cmd-search-input"
                aria-label="Search commands"
              />
              <kbd className="kbd-chip">Esc</kbd>
            </div>

            <div className="flex-1 overflow-y-auto p-2" role="listbox" aria-label="Results">
              {commandItems.length === 0 ? (
                <div className="empty-state py-8 text-xs">
                  No matching views, jobs, or repositories for “{cmdQuery}”.
                </div>
              ) : (
                commandItems.map((item, idx) => {
                  const Icon = item.icon;
                  const prevGroup = idx > 0 ? commandItems[idx - 1].group : null;
                  const showHeader = item.group !== prevGroup;
                  const selected = idx === cmdIndex;

                  return (
                    <React.Fragment key={item.id}>
                      {showHeader && (
                        <div
                          className="nav-group-label"
                          style={{ marginTop: idx === 0 ? 4 : 10 }}
                        >
                          {item.group}
                        </div>
                      )}
                      <button
                        type="button"
                        role="option"
                        aria-selected={selected}
                        data-selected={selected ? 'true' : undefined}
                        className="cmd-item"
                        onMouseEnter={() => setCmdIndex(idx)}
                        onClick={item.onSelect}
                      >
                        <span className="flex min-w-0 items-center gap-2.5">
                          <Icon size={14} />
                          <span className="truncate font-medium">{item.label}</span>
                        </span>
                        <span className="flex shrink-0 items-center gap-2">
                          {item.meta && (
                            <span
                              className="font-mono-tabular max-w-[180px] truncate text-[11px]"
                              style={{ color: 'var(--ink-muted)' }}
                            >
                              {item.meta}
                            </span>
                          )}
                          {selected && <CornerDownLeft size={12} aria-hidden="true" />}
                        </span>
                      </button>
                    </React.Fragment>
                  );
                })
              )}
            </div>

            <div
              className="flex items-center justify-between px-3.5 py-2 text-[11px]"
              style={{
                borderTop: '1px solid var(--border-hairline)',
                backgroundColor: 'var(--bg-subtle)',
                color: 'var(--ink-muted)',
              }}
            >
              <span className="inline-flex items-center gap-2">
                <kbd className="kbd-chip">↑↓</kbd> navigate
                <kbd className="kbd-chip">↵</kbd> select
              </span>
              <span className="font-mono-tabular">{commandItems.length} items</span>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
