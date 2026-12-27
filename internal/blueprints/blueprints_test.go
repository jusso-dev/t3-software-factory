package blueprints

import (
	"strings"
	"testing"
)

func TestBuiltinBlueprintsParity(t *testing.T) {
	all := BuiltinBlueprints()
	if len(all) != 5 {
		t.Fatalf("expected 5 built-in blueprints, got %d", len(all))
	}

	expected := map[string]int{
		"feature-to-pr":      3,
		"bugfix-worktree":    2,
		"nightly-repo-sweep": 1,
		"security-audit":     1,
		"dependabot-triage":  1,
	}

	for id, stages := range expected {
		bp, ok := LookupBuiltin(id)
		if !ok {
			t.Fatalf("missing builtin blueprint %q", id)
		}
		if len(bp.Stages) != stages {
			t.Errorf("blueprint %q: expected %d stages, got %d", id, stages, len(bp.Stages))
		}
		if !bp.DefaultWorktree {
			t.Errorf("blueprint %q: expected defaultWorktree=true", id)
		}
	}

	if _, ok := LookupBuiltin("nonexistent"); ok {
		t.Errorf("expected LookupBuiltin('nonexistent') to return false")
	}

	// Ensure mutations on returned slice don't affect subsequent calls
	all[0].Name = "mutated"
	fresh := BuiltinBlueprints()
	if fresh[0].Name != "Feature to PR" {
		t.Fatalf("BuiltinBlueprints returned shared mutable state")
	}
}

func TestRenderStagePrompt(t *testing.T) {
	tmpl := "Repo={{ repo }} Path={{repo_path}} Branch={{branch}} Task={{task}} Prev={{ prev_output }} Stage1={{stage_1_output}} Missing={{unknown}}"
	rendered := RenderStagePrompt(tmpl, RenderVars{
		Task:       "Fix auth bug",
		Repo:       "acme/web",
		RepoPath:   "/repos/web",
		Branch:     "factory/abc123",
		PrevOutput: "",
		StageOutputs: map[string]string{
			"stage_1_output": "Tests green",
		},
	})

	if !strings.Contains(rendered, "Repo=acme/web") ||
		!strings.Contains(rendered, "Path=/repos/web") ||
		!strings.Contains(rendered, "Branch=factory/abc123") ||
		!strings.Contains(rendered, "Task=Fix auth bug") ||
		!strings.Contains(rendered, "Prev=(No output from previous stage)") ||
		!strings.Contains(rendered, "Stage1=Tests green") ||
		!strings.Contains(rendered, "Missing=") {
		t.Fatalf("unexpected rendered prompt: %s", rendered)
	}

	withPrev := RenderStagePrompt("Prev={{prev_output}}", RenderVars{PrevOutput: "APPROVED"})
	if withPrev != "Prev=APPROVED" {
		t.Fatalf("expected 'Prev=APPROVED', got %q", withPrev)
	}
}
