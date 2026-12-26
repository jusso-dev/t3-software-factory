import React, { useState } from 'react';
import { ArrowRight, Play, Plus, Trash2, X } from 'lucide-react';
import type { Blueprint, BlueprintStage, FactoryOverview } from '@shared/types';
import type { InspectorTarget } from '../components/InspectorDrawer';
import { api } from '../lib/api';

interface BlueprintsViewProps {
  blueprints: Blueprint[];
  overview: FactoryOverview;
  onInspect: (target: InspectorTarget) => void;
  onRefresh: () => void;
}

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

  const [showBuilder, setShowBuilder] = useState(false);
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');
  const [newCategory, setNewCategory] = useState<Blueprint['category']>('custom');
  const [newStages, setNewStages] = useState<BlueprintStage[]>([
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
  ]);

  const activeBlueprint = blueprints.find((b) => b.id === selectedId) || blueprints[0];

  const handleRunBlueprint = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeBlueprint || !runTask.trim()) return;
    setRunning(true);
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
    } finally {
      setRunning(false);
    }
  };

  const handleSaveBlueprint = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newName.trim() || newStages.length === 0) return;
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
    setShowBuilder(false);
    onRefresh();
  };

  const handleDelete = async (id: string) => {
    await api.deleteBlueprint(id);
    onRefresh();
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold">Factory Pipeline Blueprints</h2>
          <p className="mt-0.5 text-xs" style={{ color: 'var(--ink-secondary)' }}>
            Multi-stage agent workflows orchestrated over T3 Code threads with automatic handoff via{' '}
            <code className="font-mono-tabular">{'{{prev_output}}'}</code>.
          </p>
        </div>
        <button type="button" className="btn-primary" onClick={() => setShowBuilder((v) => !v)}>
          {showBuilder ? <X size={14} /> : <Plus size={14} />}
          {showBuilder ? 'Close Editor' : 'New Blueprint'}
        </button>
      </div>

      {showBuilder && (
        <form onSubmit={handleSaveBlueprint} className="surface rounded-lg p-4 space-y-3">
          <div className="grid gap-3 sm:grid-cols-3">
            <input
              className="input-field"
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              placeholder="Blueprint name (e.g. Migration + E2E)"
              required
            />
            <input
              className="input-field"
              value={newDesc}
              onChange={(e) => setNewDesc(e.target.value)}
              placeholder="Short description"
            />
            <select
              className="input-field"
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

          <div className="space-y-2">
            {newStages.map((st, idx) => (
              <div
                key={st.id}
                className="rounded-md p-3 space-y-2"
                style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono-tabular text-xs font-semibold">Stage {idx + 1}</span>
                  <div className="flex items-center gap-2">
                    <label className="inline-flex items-center gap-1 text-xs">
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
                      >
                        <Trash2 size={11} />
                      </button>
                    )}
                  </div>
                </div>
                <input
                  className="input-field w-full"
                  value={st.name}
                  onChange={(e) => {
                    const next = [...newStages];
                    next[idx] = { ...st, name: e.target.value };
                    setNewStages(next);
                  }}
                  placeholder="Stage name"
                />
                <textarea
                  rows={3}
                  className="input-field w-full font-mono-tabular text-xs"
                  value={st.promptTemplate}
                  onChange={(e) => {
                    const next = [...newStages];
                    next[idx] = { ...st, promptTemplate: e.target.value };
                    setNewStages(next);
                  }}
                  placeholder="Prompt template using {{task}}, {{repo}}, {{prev_output}}"
                />
              </div>
            ))}
          </div>

          <div className="flex items-center justify-between">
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
                    freshThread: false,
                    promptTemplate: 'Continue from previous stage:\n{{prev_output}}',
                  },
                ])
              }
            >
              <Plus size={12} /> Add Stage
            </button>
            <button type="submit" className="btn-primary">
              Save Blueprint
            </button>
          </div>
        </form>
      )}

      {/* Split Master-Detail Layout */}
      <div className="grid gap-5 lg:grid-cols-[290px_minmax(0,1fr)]">
        <div className="surface divide-y overflow-hidden rounded-lg" style={{ borderColor: 'var(--border-hairline)' }}>
          {blueprints.map((bp) => {
            const selected = bp.id === activeBlueprint?.id;
            return (
              <button
                key={bp.id}
                type="button"
                onClick={() => setSelectedId(bp.id)}
                className="flex w-full flex-col items-start px-4 py-3 text-left transition-colors"
                style={{
                  backgroundColor: selected ? 'var(--accent-tint)' : 'transparent',
                  borderColor: 'var(--border-hairline)',
                  cursor: 'pointer',
                }}
              >
                <div className="flex w-full items-center justify-between gap-2">
                  <span
                    className="text-sm font-semibold"
                    style={{ color: selected ? 'var(--accent)' : 'var(--ink-primary)' }}
                  >
                    {bp.name}
                  </span>
                  <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                    {bp.stages.length}st
                  </span>
                </div>
                <span className="mt-0.5 font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                  {bp.id} · {bp.category}
                </span>
              </button>
            );
          })}
        </div>

        {activeBlueprint && (
          <div className="surface rounded-lg p-5 space-y-5">
            <div className="flex items-start justify-between gap-3">
              <div>
                <div className="flex items-center gap-2">
                  <h3 className="text-base font-semibold">{activeBlueprint.name}</h3>
                  <span
                    className="rounded px-2 py-0.5 font-mono-tabular text-[11px]"
                    style={{ backgroundColor: 'var(--bg-subtle)', color: 'var(--ink-secondary)' }}
                  >
                    {activeBlueprint.id}
                  </span>
                </div>
                <p className="mt-1 text-sm" style={{ color: 'var(--ink-secondary)' }}>
                  {activeBlueprint.description}
                </p>
              </div>
              {!activeBlueprint.builtIn && (
                <button
                  type="button"
                  className="btn-danger"
                  onClick={() => void handleDelete(activeBlueprint.id)}
                >
                  <Trash2 size={12} /> Delete
                </button>
              )}
            </div>

            {/* Stage Flow Diagram */}
            <div>
              <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider" style={{ color: 'var(--ink-muted)' }}>
                Execution Stages
              </div>
              <div className="space-y-2.5">
                {activeBlueprint.stages.map((stage, idx) => (
                  <div
                    key={stage.id}
                    className="rounded-md p-3.5"
                    style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <span
                          className="inline-flex h-5 w-5 items-center justify-center rounded-full font-mono-tabular text-[11px] font-semibold"
                          style={{ backgroundColor: 'var(--accent)', color: 'var(--accent-ink)' }}
                        >
                          {idx + 1}
                        </span>
                        <span className="text-sm font-semibold">{stage.name}</span>
                        {idx < activeBlueprint.stages.length - 1 && (
                          <ArrowRight size={13} style={{ color: 'var(--ink-muted)' }} />
                        )}
                      </div>
                      <div className="flex items-center gap-2 font-mono-tabular text-[11px]" style={{ color: 'var(--ink-muted)' }}>
                        {stage.useWorktree && <span>worktree</span>}
                        {stage.freshThread ? <span>fresh thread</span> : idx > 0 ? <span>same thread</span> : null}
                      </div>
                    </div>
                    {stage.description && (
                      <div className="mt-1 text-xs" style={{ color: 'var(--ink-secondary)' }}>
                        {stage.description}
                      </div>
                    )}
                    <pre
                      className="mt-2 max-h-36 overflow-y-auto whitespace-pre-wrap rounded p-2.5 font-mono-tabular text-[11.5px]"
                      style={{
                        backgroundColor: 'var(--bg-surface)',
                        border: '1px solid var(--border-hairline)',
                        color: 'var(--ink-secondary)',
                      }}
                    >
                      {stage.promptTemplate}
                    </pre>
                  </div>
                ))}
              </div>
            </div>

            {/* Inline Run Blueprint form */}
            <form
              onSubmit={handleRunBlueprint}
              className="rounded-md p-3.5 space-y-2.5"
              style={{ backgroundColor: 'var(--bg-subtle)', border: '1px solid var(--border-hairline)' }}
            >
              <div className="text-xs font-semibold">Run "{activeBlueprint.name}" now</div>
              <div className="grid gap-2 sm:grid-cols-[220px_1fr_auto]">
                <select
                  className="input-field"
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
                  className="input-field"
                  value={runTask}
                  onChange={(e) => setRunTask(e.target.value)}
                  placeholder="Describe the task passed into {{task}}..."
                  required
                />
                <button type="submit" className="btn-primary" disabled={running || !runTask.trim()}>
                  <Play size={13} /> {running ? 'Starting...' : 'Run Pipeline'}
                </button>
              </div>
            </form>
          </div>
        )}
      </div>
    </div>
  );
};
