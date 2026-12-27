import React, { useState } from 'react';
import { GitBranch, GitMerge, Play, Plus, Trash2, X } from 'lucide-react';
import type { Blueprint, BlueprintStage, FactoryOverview } from '@shared/types';
import type { InspectorTarget } from '../components/InspectorDrawer';
import { api } from '../lib/api';

interface BlueprintsViewProps {
  blueprints: Blueprint[];
  overview: FactoryOverview;
  onInspect: (target: InspectorTarget) => void;
  onRefresh: () => void;
}

const DEFAULT_NEW_STAGES: BlueprintStage[] = [
  {
    id: 'stage-1',
    name: 'Implement',
    description: 'Execute primary work in worktree',
    useWorktree: true,
    freshThread: false,
    promptTemplate: 'Repository: {{repo}}\n\nTask:\n{{task}}',
  },
  {
    id: 'stage-2',
    name: 'Verify & Review',
    description: 'Audit and test changes',
    useWorktree: false,
    freshThread: false,
    promptTemplate: 'Review and verify Stage 1 output:\n{{prev_output}}',
  },
];

export const BlueprintsView: React.FC<BlueprintsViewProps> = ({
  blueprints,
  overview,
  onInspect,
  onRefresh,
}) => {
  const [selectedId, setSelectedId] = useState<string>(blueprints[0]?.id || '');
  const [runRepoId, setRunRepoId] = useState<string>(overview.repos[0]?.id || '');
  const [runTask, setRunTask] = useState('');
  const [running, setRunning] = useState(false);
  const [runError, setRunError] = useState<string | null>(null);

  const [showBuilder, setShowBuilder] = useState(false);
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');
  const [newCategory, setNewCategory] = useState<Blueprint['category']>('custom');
  const [newStages, setNewStages] = useState<BlueprintStage[]>(DEFAULT_NEW_STAGES);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);

  const activeBlueprint = blueprints.find((b) => b.id === selectedId) || blueprints[0];

  const handleRunBlueprint = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeBlueprint || !runTask.trim()) return;
    setRunning(true);
    setRunError(null);
    try {
      const repoObj = overview.repos.find((r) => r.id === (runRepoId || overview.repos[0]?.id));
      const res = await api.dispatchJob({
        repoId: repoObj?.id || null,
        repoPath: repoObj?.workspaceRoot || null,
        repoName: repoObj?.title || 'Scratch',
        blueprintId: activeBlueprint.id,
        prompt: runTask.trim(),
        worktreeBase: activeBlueprint.defaultWorktree ? 'main' : null,
      });
      setRunTask('');
      onRefresh();
      onInspect({ kind: 'job', job: res.job });
    } catch (err) {
      setRunError(err instanceof Error ? err.message : String(err));
    } finally {
      setRunning(false);
    }
  };

  const handleSaveBlueprint = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newName.trim() || newStages.length === 0) return;
    setSaving(true);
    setSaveError(null);
    try {
      const saved = await api.saveBlueprint({
        name: newName.trim(),
        description: newDesc.trim() || 'Custom multi-stage pipeline',
        category: newCategory,
        defaultWorktree: true,
        stages: newStages,
      });
      setSelectedId(saved.blueprint.id);
      setNewName('');
      setNewDesc('');
      setNewCategory('custom');
      setNewStages(DEFAULT_NEW_STAGES);
      setShowBuilder(false);
      onRefresh();
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (id: string) => {
    setDeletingId(id);
    try {
      await api.deleteBlueprint(id);
      if (selectedId === id) {
        const next = blueprints.find((b) => b.id !== id);
        setSelectedId(next?.id || '');
      }
      onRefresh();
    } finally {
      setDeletingId(null);
    }
  };

  return (
    <div className="space-y-5">
      {/* Section Header */}
      <div className="section-header">
        <div className="min-w-0">
          <h2 className="section-header__title">Factory Pipeline Blueprints</h2>
          <p className="section-header__desc">
            Multi-stage agent workflows orchestrated over T3 Code threads with automatic handoff via{' '}
            <code className="badge-mono">{'{{prev_output}}'}</code>.
          </p>
        </div>
        <div className="section-header__actions">
          <button
            type="button"
            className={showBuilder ? 'btn-secondary' : 'btn-primary'}
            onClick={() => {
              setSaveError(null);
              setShowBuilder((v) => !v);
            }}
          >
            {showBuilder ? <X size={14} /> : <Plus size={14} />}
            {showBuilder ? 'Close Editor' : 'New Blueprint'}
          </button>
        </div>
      </div>

      {/* Create Blueprint Panel */}
      {showBuilder && (
        <form
          onSubmit={handleSaveBlueprint}
          className="surface-elevated space-y-4 p-5"
          aria-label="Create pipeline blueprint"
        >
          <div
            className="flex flex-wrap items-center justify-between gap-2 pb-3"
            style={{ borderBottom: '1px solid var(--border-hairline)' }}
          >
            <div>
              <h3 className="font-display m-0 text-sm font-semibold" style={{ color: 'var(--ink-primary)' }}>
                New Pipeline Blueprint
              </h3>
              <p className="mt-0.5 text-xs" style={{ color: 'var(--ink-secondary)' }}>
                Define sequential stages using template variables{' '}
                <code className="badge-mono">{'{{task}}'}</code>,{' '}
                <code className="badge-mono">{'{{repo}}'}</code>, and{' '}
                <code className="badge-mono">{'{{prev_output}}'}</code>.
              </p>
            </div>
            <span className="badge-mono">{newStages.length} stages</span>
          </div>

          <div className="grid gap-3 md:grid-cols-3">
            <div className="min-w-0">
              <label
                htmlFor="bp-new-name"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Blueprint Name
              </label>
              <input
                id="bp-new-name"
                className="input-field w-full"
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder="e.g. Migration + E2E"
                required
              />
            </div>

            <div className="min-w-0">
              <label
                htmlFor="bp-new-desc"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Description
              </label>
              <input
                id="bp-new-desc"
                className="input-field w-full"
                value={newDesc}
                onChange={(e) => setNewDesc(e.target.value)}
                placeholder="Short summary of pipeline purpose"
              />
            </div>

            <div className="min-w-0">
              <label
                htmlFor="bp-new-category"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--ink-secondary)' }}
              >
                Category
              </label>
              <select
                id="bp-new-category"
                className="select-field w-full"
                value={newCategory}
                onChange={(e) => setNewCategory(e.target.value as Blueprint['category'])}
              >
                <option value="custom">Custom</option>
                <option value="delivery">Delivery</option>
                <option value="maintenance">Maintenance</option>
                <option value="security">Security</option>
                <option value="review">Review</option>
              </select>
            </div>
          </div>

          <div className="space-y-2.5">
            <div className="flex items-center justify-between gap-2">
              <span
                className="text-[11px] font-semibold uppercase tracking-wider"
                style={{ color: 'var(--ink-muted)' }}
              >
                Pipeline Stages
              </span>
            </div>

            {newStages.map((st, idx) => (
              <div key={st.id} className="surface-subtle space-y-2.5 p-3.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span
                      className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full font-mono-tabular text-[11px] font-semibold"
                      style={{ backgroundColor: 'var(--accent)', color: 'var(--accent-ink)' }}
                    >
                      {idx + 1}
                    </span>
                    <span className="font-mono-tabular text-xs font-semibold" style={{ color: 'var(--ink-primary)' }}>
                      Stage {idx + 1}
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-3">
                    <label
                      className="inline-flex cursor-pointer items-center gap-1.5 text-xs"
                      style={{ color: 'var(--ink-secondary)' }}
                    >
                      <input
                        type="checkbox"
                        checked={Boolean(st.useWorktree)}
                        onChange={(e) => {
                          const next = [...newStages];
                          next[idx] = { ...st, useWorktree: e.target.checked };
                          setNewStages(next);
                        }}
                      />
                      Worktree
                    </label>
                    <label
                      className="inline-flex cursor-pointer items-center gap-1.5 text-xs"
                      style={{ color: 'var(--ink-secondary)' }}
                    >
                      <input
                        type="checkbox"
                        checked={Boolean(st.freshThread)}
                        onChange={(e) => {
                          const next = [...newStages];
                          next[idx] = { ...st, freshThread: e.target.checked };
                          setNewStages(next);
                        }}
                      />
                      Fresh thread
                    </label>
                    {newStages.length > 1 && (
                      <button
                        type="button"
                        className="btn-danger"
                        onClick={() => setNewStages(newStages.filter((_, i) => i !== idx))}
                        aria-label={`Remove stage ${idx + 1}`}
                      >
                        <Trash2 size={12} /> Remove
                      </button>
                    )}
                  </div>
                </div>

                <div className="grid gap-2.5 sm:grid-cols-2">
                  <input
                    className="input-field w-full"
                    value={st.name}
                    onChange={(e) => {
                      const next = [...newStages];
                      next[idx] = { ...st, name: e.target.value };
                      setNewStages(next);
                    }}
                    placeholder="Stage name"
                    required
                  />
                  <input
                    className="input-field w-full"
                    value={st.description}
                    onChange={(e) => {
                      const next = [...newStages];
                      next[idx] = { ...st, description: e.target.value };
                      setNewStages(next);
                    }}
                    placeholder="Stage summary (optional)"
                  />
                </div>

                <textarea
                  rows={3}
                  className="input-field font-mono-tabular w-full text-xs"
                  value={st.promptTemplate}
                  onChange={(e) => {
                    const next = [...newStages];
                    next[idx] = { ...st, promptTemplate: e.target.value };
                    setNewStages(next);
                  }}
                  placeholder="Prompt template using {{task}}, {{repo}}, {{prev_output}}"
                  required
                />
              </div>
            ))}
          </div>

          {saveError && (
            <div className="alert-banner alert-banner--error text-xs" role="alert">
              <span>{saveError}</span>
            </div>
          )}

          <div
            className="flex flex-wrap items-center justify-between gap-2 pt-2"
            style={{ borderTop: '1px solid var(--border-hairline)' }}
          >
            <button
              type="button"
              className="btn-secondary"
              onClick={() =>
                setNewStages([
                  ...newStages,
                  {
                    id: `stage-${newStages.length + 1}`,
                    name: `Stage ${newStages.length + 1}`,
                    description: '',
                    useWorktree: false,
                    freshThread: false,
                    promptTemplate: 'Continue from previous stage:\n{{prev_output}}',
                  },
                ])
              }
            >
              <Plus size={12} /> Add Stage
            </button>
            <div className="flex items-center gap-2">
              <button
                type="button"
                className="btn-ghost"
                onClick={() => setShowBuilder(false)}
              >
                Cancel
              </button>
              <button
                type="submit"
                className="btn-primary"
                disabled={saving || !newName.trim()}
                data-loading={saving ? 'true' : undefined}
              >
                {saving ? 'Saving…' : 'Save Blueprint'}
              </button>
            </div>
          </div>
        </form>
      )}

      {/* Master-Detail Split */}
      <div className="grid gap-5 md:grid-cols-[290px_minmax(0,1fr)] md:items-start">
        {/* Left: Pipeline Selector List */}
        <aside className="surface-elevated min-w-0 overflow-hidden" aria-label="Blueprint list">
          <div
            className="flex items-center justify-between gap-2 px-4 py-2.5"
            style={{
              backgroundColor: 'var(--bg-subtle)',
              borderBottom: '1px solid var(--border-hairline)',
            }}
          >
            <span
              className="text-[11px] font-semibold uppercase tracking-wider"
              style={{ color: 'var(--ink-muted)' }}
            >
              Pipelines
            </span>
            <span className="badge-mono">{blueprints.length}</span>
          </div>

          {blueprints.length === 0 ? (
            <div className="empty-state">
              <GitMerge size={18} style={{ color: 'var(--ink-muted)' }} />
              <span>No blueprints available yet. Create one to get started.</span>
            </div>
          ) : (
            <div className="divide-y" style={{ borderColor: 'var(--border-hairline)' }}>
              {blueprints.map((bp) => {
                const selected = bp.id === activeBlueprint?.id;
                return (
                  <button
                    key={bp.id}
                    type="button"
                    onClick={() => {
                      setSelectedId(bp.id);
                      setRunError(null);
                    }}
                    aria-current={selected ? 'true' : undefined}
                    className="flex w-full min-w-0 flex-col items-start gap-2 px-4 py-3 text-left"
                    style={{
                      backgroundColor: selected ? 'var(--accent-tint)' : 'transparent',
                      borderColor: 'var(--border-hairline)',
                      boxShadow: selected ? 'inset 3px 0 0 var(--accent)' : 'none',
                      cursor: 'pointer',
                      transition: 'background-color var(--dur-micro) var(--ease-out)',
                    }}
                  >
                    <div className="flex w-full min-w-0 items-center justify-between gap-2">
                      <span
                        className="font-display truncate text-[13.5px] font-semibold"
                        style={{ color: selected ? 'var(--accent)' : 'var(--ink-primary)' }}
                      >
                        {bp.name}
                      </span>
                      <span className={selected ? 'badge-mono badge-mono--accent shrink-0' : 'badge-mono shrink-0'}>
                        {bp.stages.length}st
                      </span>
                    </div>

                    <div className="flex w-full flex-wrap items-center gap-1.5">
                      <span className="badge-mono">{bp.category}</span>
                      <span
                        className="badge-mono"
                        style={
                          bp.builtIn
                            ? undefined
                            : {
                                backgroundColor: 'var(--signal-info-bg)',
                                borderColor: 'var(--signal-info-border)',
                                color: 'var(--signal-info)',
                              }
                        }
                      >
                        {bp.builtIn ? 'built-in' : 'custom'}
                      </span>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </aside>

        {/* Right: Elevated Blueprint Inspector */}
        {activeBlueprint ? (
          <section className="surface-elevated min-w-0 overflow-hidden">
            {/* Inspector Header */}
            <div
              className="flex flex-wrap items-start justify-between gap-3 px-5 py-4"
              style={{ borderBottom: '1px solid var(--border-hairline)' }}
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="font-display m-0 text-base font-semibold" style={{ color: 'var(--ink-primary)' }}>
                    {activeBlueprint.name}
                  </h3>
                  <span className="badge-mono">{activeBlueprint.id}</span>
                  <span className="badge-mono">{activeBlueprint.category}</span>
                  <span
                    className={
                      activeBlueprint.builtIn ? 'badge-mono' : 'badge-mono badge-mono--accent'
                    }
                  >
                    {activeBlueprint.builtIn ? 'built-in' : 'custom'}
                  </span>
                  {activeBlueprint.defaultWorktree && (
                    <span className="badge-mono">
                      <GitBranch size={10} /> worktree default
                    </span>
                  )}
                </div>
                <p className="mt-1.5 text-sm leading-relaxed" style={{ color: 'var(--ink-secondary)' }}>
                  {activeBlueprint.description}
                </p>
              </div>

              {!activeBlueprint.builtIn && (
                <button
                  type="button"
                  className="btn-danger shrink-0"
                  disabled={deletingId === activeBlueprint.id}
                  onClick={() => void handleDelete(activeBlueprint.id)}
                >
                  <Trash2 size={12} />
                  {deletingId === activeBlueprint.id ? 'Deleting…' : 'Delete'}
                </button>
              )}
            </div>

            {/* Execution Stages with Vertical Connector Rhythm */}
            <div className="space-y-3 p-5">
              <div className="flex items-center justify-between gap-2">
                <span
                  className="text-[11px] font-semibold uppercase tracking-wider"
                  style={{ color: 'var(--ink-muted)' }}
                >
                  Execution Stages
                </span>
                <span className="font-mono-tabular text-xs" style={{ color: 'var(--ink-muted)' }}>
                  {activeBlueprint.stages.length}{' '}
                  {activeBlueprint.stages.length === 1 ? 'stage' : 'stages'}
                </span>
              </div>

              <div className="space-y-0">
                {activeBlueprint.stages.map((stage, idx) => {
                  const isLast = idx === activeBlueprint.stages.length - 1;
                  return (
                    <div key={stage.id} className="relative flex gap-3.5">
                      {/* Step Indicator & Vertical Connector Rail */}
                      <div className="flex shrink-0 flex-col items-center">
                        <span
                          className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full font-mono-tabular text-xs font-semibold"
                          style={{
                            backgroundColor: 'var(--accent)',
                            color: 'var(--accent-ink)',
                          }}
                        >
                          {idx + 1}
                        </span>
                        {!isLast && (
                          <div
                            className="my-1.5 w-px flex-1"
                            style={{ backgroundColor: 'var(--border-strong)', minHeight: '20px' }}
                            aria-hidden="true"
                          />
                        )}
                      </div>

                      {/* Stage Card */}
                      <div className={`surface-subtle min-w-0 flex-1 space-y-2.5 p-3.5${isLast ? '' : ' mb-3'}`}>
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex min-w-0 items-center gap-2">
                            <span
                              className="font-display text-sm font-semibold"
                              style={{ color: 'var(--ink-primary)' }}
                            >
                              {stage.name}
                            </span>
                            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                              {stage.id}
                            </span>
                          </div>

                          <div className="flex flex-wrap items-center gap-1.5">
                            {stage.useWorktree && (
                              <span className="badge-mono badge-mono--accent">worktree</span>
                            )}
                            {stage.freshThread ? (
                              <span className="badge-mono">fresh thread</span>
                            ) : idx > 0 ? (
                              <span className="badge-mono">same thread</span>
                            ) : null}
                            {stage.model && <span className="badge-mono">{stage.model}</span>}
                            {stage.runtimeMode && (
                              <span className="badge-mono">{stage.runtimeMode}</span>
                            )}
                          </div>
                        </div>

                        {stage.description && (
                          <p className="m-0 text-xs leading-relaxed" style={{ color: 'var(--ink-secondary)' }}>
                            {stage.description}
                          </p>
                        )}

                        <pre className="code-block max-h-40 overflow-y-auto whitespace-pre-wrap break-words">
                          {stage.promptTemplate}
                        </pre>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            {/* Integrated Run Pipeline Workbench Bar */}
            <form
              onSubmit={handleRunBlueprint}
              className="space-y-3 px-5 py-4"
              style={{
                backgroundColor: 'var(--bg-subtle)',
                borderTop: '1px solid var(--border-hairline)',
              }}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span className="font-display text-xs font-semibold" style={{ color: 'var(--ink-primary)' }}>
                    Run Pipeline
                  </span>
                  <span className="badge-mono">{activeBlueprint.name}</span>
                </div>
                {activeBlueprint.defaultWorktree && (
                  <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                    worktree base: main
                  </span>
                )}
              </div>

              <div className="grid gap-2.5 sm:grid-cols-[minmax(0,220px)_minmax(0,1fr)_auto]">
                <select
                  aria-label="Target repository"
                  className="select-field w-full min-w-0"
                  value={runRepoId || overview.repos[0]?.id || ''}
                  onChange={(e) => setRunRepoId(e.target.value)}
                >
                  {overview.repos.length === 0 ? (
                    <option value="">Scratch workspace</option>
                  ) : (
                    overview.repos.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.title}
                      </option>
                    ))
                  )}
                </select>
                <input
                  aria-label="Task prompt"
                  className="input-field w-full min-w-0"
                  value={runTask}
                  onChange={(e) => setRunTask(e.target.value)}
                  placeholder="Describe the task passed into {{task}}…"
                  required
                />
                <button
                  type="submit"
                  className="btn-primary"
                  disabled={running || !runTask.trim()}
                  data-loading={running ? 'true' : undefined}
                >
                  <Play size={13} />
                  {running ? 'Starting…' : 'Run Pipeline'}
                </button>
              </div>

              {runError && (
                <div className="alert-banner alert-banner--error text-xs" role="alert">
                  <span>{runError}</span>
                </div>
              )}
            </form>
          </section>
        ) : (
          <div className="empty-state surface-elevated min-w-0">
            <GitMerge size={20} style={{ color: 'var(--ink-muted)' }} />
            <span>Select a pipeline blueprint to inspect stages and dispatch runs.</span>
          </div>
        )}
      </div>
    </div>
  );
};
