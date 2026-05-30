package execenv

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
)

// EnvVarRepositoryPath is the environment variable that points to the local
// repository path that the daemon should use to initialize each task's
// workdir as an isolated git worktree.
//
// When set, every fresh task env will have its workdir initialized with
// `git worktree add --detach $WORKDIR $HEAD_SHA` so the agent starts from a
// full project checkout and the daemon can collect a real git diff after the
// task completes.
//
// If unset, the workdir is left empty (legacy behaviour) and the diff
// collector will find no git repository — Diff cards will not appear.
const EnvVarRepositoryPath = "MULTICA_REPOSITORY_PATH"

// contextPatternsToExclude are multica-injected context files that the agent
// must not accidentally commit. They are added to the worktree's local
// info/exclude so they never appear in git status / diff output.
var contextPatternsToExclude = []string{
	".agent_context/",
	"CLAUDE.md",
	"AGENTS.md",
	".claude/",
	".codex/",
	".opencode/",
	".pi/",
	".cursor/",
	".kimi/",
	".kiro/",
	"skills/",
	".github/skills/",
	"codex-home/",
}

// largeDirPatternsToExclude are high-traffic generated directories.  Adding
// them to info/exclude prevents `git add -N .` from staging thousands of
// transient files inside node_modules etc.
var largeDirPatternsToExclude = []string{
	"node_modules/",
	".next/",
	".turbo/",
	"dist/",
	"build/",
	".cache/",
	".venv/",
	"__pycache__/",
	"vendor/",
}

// PrepareRepositoryWorkdir optionally initialises workDir as an isolated git
// worktree based on the repository at MULTICA_REPOSITORY_PATH.
//
// Returns (baseSHA, nil) on success.
// Returns ("", nil) when MULTICA_REPOSITORY_PATH is unset — no error, but
// diff collection will be unavailable.
// Returns ("", err) when the env var is set but initialisation fails.
//
// The function removes the (empty) workDir created by the caller before
// letting git recreate it as a proper worktree.  If worktree setup fails it
// falls back to a local clone.  In both cases the caller's empty workDir is
// recreated on failure so subsequent context-file writes do not break.
func PrepareRepositoryWorkdir(workDir string, log *slog.Logger) (baseSHA string, err error) {
	repoPath := os.Getenv(EnvVarRepositoryPath)
	if repoPath == "" {
		log.Warn("execenv: MULTICA_REPOSITORY_PATH not set; workdir will not be " +
			"initialized as git worktree; diff collection may be unavailable")
		return "", nil
	}

	log.Info("execenv: initialising repository workdir",
		"repo", repoPath,
		"workdir", workDir,
	)

	// ---- Validate the source repository ----
	if _, statErr := os.Stat(repoPath); statErr != nil {
		return "", fmt.Errorf("MULTICA_REPOSITORY_PATH %q: %w", repoPath, statErr)
	}
	if !IsGitRepository(repoPath) {
		return "", fmt.Errorf("MULTICA_REPOSITORY_PATH %q is not a git repository", repoPath)
	}

	// ---- Record HEAD before the agent touches anything ----
	baseSHA, err = repoRevParse(repoPath, "HEAD")
	if err != nil {
		return "", fmt.Errorf("get HEAD sha from %q: %w", repoPath, err)
	}
	log.Info("execenv: base sha recorded", "sha", baseSHA, "repo", repoPath)

	// ---- git worktree add --detach (preferred) ----
	// git worktree add must create the directory itself, so remove the empty
	// placeholder that MkdirAll created.
	if removeErr := os.Remove(workDir); removeErr != nil && !os.IsNotExist(removeErr) {
		return "", fmt.Errorf("remove placeholder workdir: %w", removeErr)
	}

	wtErr := createDetachedWorktree(repoPath, workDir, baseSHA)
	if wtErr != nil {
		log.Warn("execenv: git worktree add failed, attempting fallback clone",
			"error", wtErr,
			"repo", repoPath,
			"workdir", workDir,
		)
		if cloneErr := fallbackClone(repoPath, workDir, baseSHA); cloneErr != nil {
			// Both strategies failed.  Re-create the empty workDir so context
			// file writes in Prepare() don't fail with "no such directory".
			_ = os.MkdirAll(workDir, 0o755)
			return "", fmt.Errorf("worktree add (%v) and fallback clone (%w) both failed", wtErr, cloneErr)
		}
		log.Info("execenv: fallback clone succeeded", "workdir", workDir, "sha", baseSHA)
	} else {
		log.Info("execenv: git worktree add succeeded", "workdir", workDir, "sha", baseSHA)
	}

	// ---- Final sanity check ----
	if !IsGitRepository(workDir) {
		_ = os.MkdirAll(workDir, 0o755)
		return "", fmt.Errorf("workdir %q is still not a git repository after initialisation", workDir)
	}

	// ---- Exclude multica context files and large dirs from git tracking ----
	allExcludes := append(contextPatternsToExclude, largeDirPatternsToExclude...)
	for _, pattern := range allExcludes {
		if exErr := excludeFromGit(workDir, pattern); exErr != nil {
			log.Warn("execenv: add git exclude failed (non-fatal)",
				"pattern", pattern, "error", exErr)
		}
	}

	return baseSHA, nil
}

// IsGitRepository reports whether path is inside a git working tree.
func IsGitRepository(path string) bool {
	cmd := exec.Command("git", "-C", path, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// RemoveWorktree unregisters a git worktree from the source repository before
// the worktree directory is deleted.  Must be called while workDir still
// exists (or has just been deleted) so git can update .git/worktrees/.
//
// Best-effort: errors are logged, never returned.
func RemoveWorktree(repoPath, workDir string, log *slog.Logger) {
	if repoPath == "" || workDir == "" {
		return
	}
	cmd := exec.Command("git", "-C", repoPath, "worktree", "remove", "--force", workDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Warn("execenv: git worktree remove failed (non-fatal)",
			"repo", repoPath,
			"workdir", workDir,
			"error", err,
			"output", strings.TrimSpace(string(out)),
		)
		// Prune stale entries so future worktree add commands work cleanly.
		PruneWorktrees(repoPath, log)
	}
}

// PruneWorktrees runs `git worktree prune` on repoPath to remove stale
// worktree registrations whose directories no longer exist.
//
// Best-effort: errors are only logged.
func PruneWorktrees(repoPath string, log *slog.Logger) {
	if repoPath == "" {
		return
	}
	cmd := exec.Command("git", "-C", repoPath, "worktree", "prune")
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Warn("execenv: git worktree prune failed",
			"repo", repoPath, "error", err,
			"output", strings.TrimSpace(string(out)))
	}
}

// ---------------------------------------------------------------------------
// internal helpers
// ---------------------------------------------------------------------------

func repoRevParse(repoPath, ref string) (string, error) {
	cmd := exec.Command("git", "-C", repoPath, "rev-parse", ref)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse %s: %w", ref, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// createDetachedWorktree runs `git worktree add --detach workDir baseSHA`.
func createDetachedWorktree(repoPath, workDir, baseSHA string) error {
	cmd := exec.Command("git", "-C", repoPath,
		"worktree", "add", "--detach", workDir, baseSHA)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git worktree add --detach %s: %s: %w",
			baseSHA, strings.TrimSpace(string(out)), err)
	}
	return nil
}

// fallbackClone creates a local clone of repoPath at workDir and checks out
// baseSHA as a detached HEAD.
func fallbackClone(repoPath, workDir, baseSHA string) error {
	// Remove any partial directory left by the failed worktree add.
	_ = os.RemoveAll(workDir)

	cloneCmd := exec.Command("git", "clone", "--local", repoPath, workDir)
	if out, err := cloneCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git clone --local %q → %q: %s: %w",
			repoPath, workDir, strings.TrimSpace(string(out)), err)
	}

	checkoutCmd := exec.Command("git", "-C", workDir, "checkout", "--detach", baseSHA)
	if out, err := checkoutCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git checkout --detach %s: %s: %w",
			baseSHA, strings.TrimSpace(string(out)), err)
	}
	return nil
}
