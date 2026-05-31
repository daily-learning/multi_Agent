package daemon

import "testing"

func TestShouldSkipPathRuntimeConfig(t *testing.T) {
	t.Parallel()
	for _, p := range []string{
		"CLAUDE.md",
		"AGENTS.md",
		".agent_context/brief.md",
		".claude/skills/foo/SKILL.md",
		"skills/my-skill/SKILL.md",
	} {
		if !shouldSkipPath(p) {
			t.Errorf("shouldSkipPath(%q) = false, want true", p)
		}
	}
	if shouldSkipPath("README.md") {
		t.Error("README.md should not be skipped")
	}
}
