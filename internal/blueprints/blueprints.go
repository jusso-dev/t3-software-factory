package blueprints

import (
	"regexp"
	"strings"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// BlueprintSeed matches BlueprintSeed in server/factory/blueprints.ts.
type BlueprintSeed struct {
	ID              string
	Name            string
	Description     string
	Category        types.BlueprintCategory
	DefaultWorktree bool
	Stages          []types.BlueprintStage
}

// RenderVars holds template variables passed to RenderStagePrompt.
type RenderVars struct {
	Task         string
	Repo         string
	RepoPath     string
	Branch       string
	PrevOutput   string
	StageOutputs map[string]string
}

var templateVarRE = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// BuiltinBlueprints returns a fresh copy of all built-in Software Factory blueprints,
// matching BUILTIN_BLUEPRINTS in server/factory/blueprints.ts 100%.
func BuiltinBlueprints() []BlueprintSeed {
	return []BlueprintSeed{
		{
			ID:          "feature-to-pr",
			Name:        "Feature to PR",
			Description: "Three-stage delivery pipeline: implement in an isolated git worktree, run an independent code review pass, then apply fixes and prepare PR summary.",
			Category:    types.BlueprintCategoryDelivery,
			DefaultWorktree: true,
			Stages: []types.BlueprintStage{
				{
					ID:          "implement",
					Name:        "Implement & Test",
					Description: "Build the requested feature cleanly in the worktree and run tests.",
					UseWorktree: types.BoolPtr(true),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Stage 1/3: Implement & Test in repository {{repo}}.",
						"",
						"Task:",
						"{{task}}",
						"",
						"Requirements:",
						"- Inspect existing conventions and architecture before editing.",
						"- Implement the complete change with clean error handling and tests.",
						"- Run typecheck, lint, and tests; fix all failures.",
						"- Commit your changes on the worktree branch with a concise commit message.",
						"- End with a concise summary: changed files, test results, and any caveats.",
					}, "\n"),
				},
				{
					ID:          "review",
					Name:        "Independent Review",
					Description: "Audit the diff for regressions, security flaws, and missing edge cases.",
					UseWorktree: types.BoolPtr(false),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Stage 2/3: Independent Review of Stage 1 work.",
						"",
						"Original task:",
						"{{task}}",
						"",
						"Stage 1 summary:",
						"{{prev_output}}",
						"",
						"Review instructions:",
						"- Inspect `git diff` against the base ref carefully.",
						"- Check correctness, edge cases, security boundaries, test coverage, and code clarity.",
						"- List concrete blocking defects (if any) with exact file paths and fixes.",
						"- If the change is ready to ship with zero blocking issues, state APPROVED clearly.",
					}, "\n"),
				},
				{
					ID:          "finalize",
					Name:        "Address Review & PR Ready",
					Description: "Fix any review findings, re-verify tests, and output final PR brief.",
					UseWorktree: types.BoolPtr(false),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Stage 3/3: Finalize & PR Preparation.",
						"",
						"Review findings from Stage 2:",
						"{{prev_output}}",
						"",
						"Instructions:",
						"- Address every blocking finding from Stage 2 and re-run the test suite.",
						"- Ensure `git status` is clean and all commits are on the branch.",
						"- Provide the final PR title, summary bullet points, verification commands run, and current branch name.",
					}, "\n"),
				},
			},
		},
		{
			ID:              "bugfix-worktree",
			Name:            "Bugfix (Reproduce & Verify)",
			Description:     "Two-stage bugfix pipeline: reproduce with a failing test in a fresh worktree, then fix and verify full suite.",
			Category:        types.BlueprintCategoryDelivery,
			DefaultWorktree: true,
			Stages: []types.BlueprintStage{
				{
					ID:          "reproduce-and-fix",
					Name:        "Reproduce & Fix",
					Description: "Write a regression test reproducing the bug, implement root-cause fix.",
					UseWorktree: types.BoolPtr(true),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Stage 1/2: Reproduce & Fix bug in {{repo}}.",
						"",
						"Bug report:",
						"{{task}}",
						"",
						"Instructions:",
						"1. Locate the root cause and write a minimal failing test reproducing the issue.",
						"2. Implement the smallest clean fix addressing the root cause.",
						"3. Run the regression test and full relevant test suite.",
						"4. Commit cleanly and report root cause, fix summary, and test results.",
					}, "\n"),
				},
				{
					ID:          "verify",
					Name:        "Regression & Edge-Case Check",
					Description: "Verify no regressions were introduced and diff is minimal.",
					UseWorktree: types.BoolPtr(false),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Stage 2/2: Verify bugfix in {{repo}}.",
						"",
						"Previous stage report:",
						"{{prev_output}}",
						"",
						"Instructions:",
						"- Audit `git diff` for unintended side effects or missing edge cases.",
						"- Run build/typecheck/lint and confirm everything is green.",
						"- Produce a short final report suitable for a PR description.",
					}, "\n"),
				},
			},
		},
		{
			ID:              "nightly-repo-sweep",
			Name:            "Nightly Repo Health Sweep",
			Description:     "Pull latest changes, run tests/lint/typecheck, check outdated or vulnerable deps, and report status.",
			Category:        types.BlueprintCategoryMaintenance,
			DefaultWorktree: true,
			Stages: []types.BlueprintStage{
				{
					ID:          "health-sweep",
					Name:        "Run Health & Test Sweep",
					Description: "Execute repository checks and summarize failures or drift.",
					UseWorktree: types.BoolPtr(true),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Health Sweep for repository {{repo}}.",
						"",
						"Additional instructions:",
						"{{task}}",
						"",
						"Checklist:",
						"1. Check git status and recent commits.",
						"2. Run the project typecheck, linter, and unit test suite.",
						"3. Check for obvious dependency security advisories or broken build config.",
						"4. Do not push directly to main; if low-risk fixes are requested, commit them on this worktree branch.",
						"5. Summarize overall health as HEALTHY, DEGRADED, or BROKEN with exact command outputs.",
					}, "\n"),
				},
			},
		},
		{
			ID:              "security-audit",
			Name:            "Security & Secret Hygiene Audit",
			Description:     "Inspect authentication, input validation, dependency vulnerabilities, and secret handling.",
			Category:        types.BlueprintCategorySecurity,
			DefaultWorktree: true,
			Stages: []types.BlueprintStage{
				{
					ID:          "audit",
					Name:        "Security Audit",
					Description: "Scan code paths and configs for security vulnerabilities.",
					UseWorktree: types.BoolPtr(true),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Security Audit for {{repo}}.",
						"",
						"Focus:",
						"{{task}}",
						"",
						"Audit scope:",
						"- Auth, authorization, session/token handling, and SSRF/injection vectors.",
						"- Hardcoded credentials, misconfigured CORS/CSP, or unsafe file/shell operations.",
						"- High/critical dependency advisories.",
						"- Rank findings by severity (Critical / High / Medium / Low) with exact file paths, line numbers, and concrete remediation steps.",
					}, "\n"),
				},
			},
		},
		{
			ID:              "dependabot-triage",
			Name:            "Dependency & PR Triage",
			Description:     "Review open dependency/CI PRs, resolve lockfile or breaking-change issues, and report merge readiness.",
			Category:        types.BlueprintCategoryMaintenance,
			DefaultWorktree: true,
			Stages: []types.BlueprintStage{
				{
					ID:          "triage",
					Name:        "Triage & Verify PRs",
					Description: "Inspect open dependency PRs and verify builds/tests.",
					UseWorktree: types.BoolPtr(true),
					FreshThread: types.BoolPtr(false),
					PromptTemplate: strings.Join([]string{
						"Factory Dependency & PR Triage for {{repo}}.",
						"",
						"Instructions:",
						"{{task}}",
						"",
						"Process:",
						"- List open dependency or maintenance PRs and inspect failing checks.",
						"- For failing PRs, identify the breaking API or lockfile conflict and report or fix in a dedicated branch.",
						"- Summarize which PRs are green and safe to merge vs blocked with reasons.",
					}, "\n"),
				},
			},
		},
	}
}

// LookupBuiltin returns a copy of the built-in blueprint seed with the given ID, if present.
func LookupBuiltin(id string) (*BlueprintSeed, bool) {
	for _, bp := range BuiltinBlueprints() {
		if bp.ID == id {
			copyBP := bp
			return &copyBP, true
		}
	}
	return nil, false
}

// RenderStagePrompt replaces {{key}} placeholders in template with values from vars,
// matching renderStagePrompt in server/factory/blueprints.ts identically.
func RenderStagePrompt(template string, vars RenderVars) string {
	return templateVarRE.ReplaceAllStringFunc(template, func(match string) string {
		sub := templateVarRE.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		key := sub[1]
		switch key {
		case "task":
			return vars.Task
		case "repo":
			return vars.Repo
		case "repo_path":
			return vars.RepoPath
		case "branch":
			return vars.Branch
		case "prev_output":
			if vars.PrevOutput != "" {
				return vars.PrevOutput
			}
			return "(No output from previous stage)"
		default:
			if vars.StageOutputs != nil {
				return vars.StageOutputs[key]
			}
			return ""
		}
	})
}
