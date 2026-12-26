import type { BlueprintStage } from '../../shared/types.js';

export interface BlueprintSeed {
  id: string;
  name: string;
  description: string;
  category: 'delivery' | 'maintenance' | 'security' | 'review' | 'custom';
  defaultWorktree: boolean;
  stages: BlueprintStage[];
}

export const BUILTIN_BLUEPRINTS: BlueprintSeed[] = [
  {
    id: 'feature-to-pr',
    name: 'Feature to PR',
    description:
      'Three-stage delivery pipeline: implement in an isolated git worktree, run an independent code review pass, then apply fixes and prepare PR summary.',
    category: 'delivery',
    defaultWorktree: true,
    stages: [
      {
        id: 'implement',
        name: 'Implement & Test',
        description: 'Build the requested feature cleanly in the worktree and run tests.',
        useWorktree: true,
        freshThread: false,
        promptTemplate: [
          'Factory Stage 1/3: Implement & Test in repository {{repo}}.',
          '',
          'Task:',
          '{{task}}',
          '',
          'Requirements:',
          '- Inspect existing conventions and architecture before editing.',
          '- Implement the complete change with clean error handling and tests.',
          '- Run typecheck, lint, and tests; fix all failures.',
          '- Commit your changes on the worktree branch with a concise commit message.',
          '- End with a concise summary: changed files, test results, and any caveats.',
        ].join('\n'),
      },
      {
        id: 'review',
        name: 'Independent Review',
        description: 'Audit the diff for regressions, security flaws, and missing edge cases.',
        useWorktree: false,
        freshThread: false,
        promptTemplate: [
          'Factory Stage 2/3: Independent Review of Stage 1 work.',
          '',
          'Original task:',
          '{{task}}',
          '',
          'Stage 1 summary:',
          '{{prev_output}}',
          '',
          'Review instructions:',
          '- Inspect `git diff` against the base ref carefully.',
          '- Check correctness, edge cases, security boundaries, test coverage, and code clarity.',
          '- List concrete blocking defects (if any) with exact file paths and fixes.',
          '- If the change is ready to ship with zero blocking issues, state APPROVED clearly.',
        ].join('\n'),
      },
      {
        id: 'finalize',
        name: 'Address Review & PR Ready',
        description: 'Fix any review findings, re-verify tests, and output final PR brief.',
        useWorktree: false,
        freshThread: false,
        promptTemplate: [
          'Factory Stage 3/3: Finalize & PR Preparation.',
          '',
          'Review findings from Stage 2:',
          '{{prev_output}}',
          '',
          'Instructions:',
          '- Address every blocking finding from Stage 2 and re-run the test suite.',
          '- Ensure `git status` is clean and all commits are on the branch.',
          '- Provide the final PR title, summary bullet points, verification commands run, and current branch name.',
        ].join('\n'),
      },
    ],
  },
  {
    id: 'bugfix-worktree',
    name: 'Bugfix (Reproduce & Verify)',
    description:
      'Two-stage bugfix pipeline: reproduce with a failing test in a fresh worktree, then fix and verify full suite.',
    category: 'delivery',
    defaultWorktree: true,
    stages: [
      {
        id: 'reproduce-and-fix',
        name: 'Reproduce & Fix',
        description: 'Write a regression test reproducing the bug, implement root-cause fix.',
        useWorktree: true,
        freshThread: false,
        promptTemplate: [
          'Factory Stage 1/2: Reproduce & Fix bug in {{repo}}.',
          '',
          'Bug report:',
          '{{task}}',
          '',
          'Instructions:',
          '1. Locate the root cause and write a minimal failing test reproducing the issue.',
          '2. Implement the smallest clean fix addressing the root cause.',
          '3. Run the regression test and full relevant test suite.',
          '4. Commit cleanly and report root cause, fix summary, and test results.',
        ].join('\n'),
      },
      {
        id: 'verify',
        name: 'Regression & Edge-Case Check',
        description: 'Verify no regressions were introduced and diff is minimal.',
        useWorktree: false,
        freshThread: false,
        promptTemplate: [
          'Factory Stage 2/2: Verify bugfix in {{repo}}.',
          '',
          'Previous stage report:',
          '{{prev_output}}',
          '',
          'Instructions:',
          '- Audit `git diff` for unintended side effects or missing edge cases.',
          '- Run build/typecheck/lint and confirm everything is green.',
          '- Produce a short final report suitable for a PR description.',
        ].join('\n'),
      },
    ],
  },
  {
    id: 'nightly-repo-sweep',
    name: 'Nightly Repo Health Sweep',
    description:
      'Pull latest changes, run tests/lint/typecheck, check outdated or vulnerable deps, and report status.',
    category: 'maintenance',
    defaultWorktree: true,
    stages: [
      {
        id: 'health-sweep',
        name: 'Run Health & Test Sweep',
        description: 'Execute repository checks and summarize failures or drift.',
        useWorktree: true,
        freshThread: false,
        promptTemplate: [
          'Factory Health Sweep for repository {{repo}}.',
          '',
          'Additional instructions:',
          '{{task}}',
          '',
          'Checklist:',
          '1. Check git status and recent commits.',
          '2. Run the project typecheck, linter, and unit test suite.',
          '3. Check for obvious dependency security advisories or broken build config.',
          '4. Do not push directly to main; if low-risk fixes are requested, commit them on this worktree branch.',
          '5. Summarize overall health as HEALTHY, DEGRADED, or BROKEN with exact command outputs.',
        ].join('\n'),
      },
    ],
  },
  {
    id: 'security-audit',
    name: 'Security & Secret Hygiene Audit',
    description:
      'Inspect authentication, input validation, dependency vulnerabilities, and secret handling.',
    category: 'security',
    defaultWorktree: true,
    stages: [
      {
        id: 'audit',
        name: 'Security Audit',
        description: 'Scan code paths and configs for security vulnerabilities.',
        useWorktree: true,
        freshThread: false,
        promptTemplate: [
          'Factory Security Audit for {{repo}}.',
          '',
          'Focus:',
          '{{task}}',
          '',
          'Audit scope:',
          '- Auth, authorization, session/token handling, and SSRF/injection vectors.',
          '- Hardcoded credentials, misconfigured CORS/CSP, or unsafe file/shell operations.',
          '- High/critical dependency advisories.',
          '- Rank findings by severity (Critical / High / Medium / Low) with exact file paths, line numbers, and concrete remediation steps.',
        ].join('\n'),
      },
    ],
  },
  {
    id: 'dependabot-triage',
    name: 'Dependency & PR Triage',
    description:
      'Review open dependency/CI PRs, resolve lockfile or breaking-change issues, and report merge readiness.',
    category: 'maintenance',
    defaultWorktree: true,
    stages: [
      {
        id: 'triage',
        name: 'Triage & Verify PRs',
        description: 'Inspect open dependency PRs and verify builds/tests.',
        useWorktree: true,
        freshThread: false,
        promptTemplate: [
          'Factory Dependency & PR Triage for {{repo}}.',
          '',
          'Instructions:',
          '{{task}}',
          '',
          'Process:',
          '- List open dependency or maintenance PRs and inspect failing checks.',
          '- For failing PRs, identify the breaking API or lockfile conflict and report or fix in a dedicated branch.',
          '- Summarize which PRs are green and safe to merge vs blocked with reasons.',
        ].join('\n'),
      },
    ],
  },
];

export function renderStagePrompt(
  template: string,
  vars: {
    task: string;
    repo: string;
    repoPath: string;
    branch: string;
    prevOutput: string;
    stageOutputs: Record<string, string>;
  },
): string {
  return template.replace(/\{\{\s*([a-zA-Z0-9_]+)\s*\}\}/g, (_match, key: string) => {
    switch (key) {
      case 'task':
        return vars.task;
      case 'repo':
        return vars.repo;
      case 'repo_path':
        return vars.repoPath;
      case 'branch':
        return vars.branch;
      case 'prev_output':
        return vars.prevOutput || '(No output from previous stage)';
      default:
        return vars.stageOutputs[key] ?? '';
    }
  });
}
