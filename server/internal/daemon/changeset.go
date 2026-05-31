package daemon

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/multica-ai/multica/server/pkg/unifieddiff"
)

// ---------------------------------------------------------------------------
// Constants
// ---------------------------------------------------------------------------

const (
	// changeSetMaxDiffBytes is the per-file diff soft cap (matches server).
	changeSetMaxDiffBytes = 512 * 1024 // 512 KB

	// changeSetMaxContentBytes is the per-file content soft cap (matches server).
	changeSetMaxContentBytes = 1 * 1024 * 1024 // 1 MB

	// changeSetMaxRepoDepth is the maximum directory depth below workDir
	// that we walk looking for git repos. When MULTICA_REPOSITORY_PATH is set,
	// the workdir itself is a git repo (depth 0), so 0 is enough; we keep 3
	// as headroom for the legacy "agent checks out repo into sub-dir" flow.
	changeSetMaxRepoDepth = 3
)

// skipExactFilenames are Multica-injected runtime config files at the workdir
// root. They are overwritten on every task prepare/reuse and must never
// appear in user-facing file change lists.
var skipExactFilenames = map[string]struct{}{
	"CLAUDE.md": {},
	"AGENTS.md": {},
}

// skipPathPrefixes are directory prefixes that the diff collector ignores to
// avoid processing thousands of generated/vendored files.
var skipPathPrefixes = []string{
	"node_modules/",
	".next/",
	".turbo/",
	"dist/",
	"build/",
	".cache/",
	".venv/",
	"__pycache__/",
	"vendor/",
	// Multica runtime context — excluded from git info/exclude and here too.
	".agent_context/",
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

// shouldSkipPath returns true for paths the diff collector should silently ignore.
func shouldSkipPath(p string) bool {
	p = filepath.ToSlash(filepath.Clean(p))
	if _, ok := skipExactFilenames[p]; ok {
		return true
	}
	for _, prefix := range skipPathPrefixes {
		if strings.HasPrefix(p, prefix) || strings.Contains(p, "/"+prefix) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------

// collectAndReportChangeSet discovers all git repos that the agent checked out
// under workDir, computes the diff relative to the upstream base, and uploads
// the result to the server. It is always non-fatal: errors are logged, never
// returned, so a collection failure never disrupts task completion.
//
// explicitBaseSHA is the HEAD commit of the source repository recorded before
// the agent ran (set when MULTICA_REPOSITORY_PATH is configured and the
// worktree was initialised by PrepareRepositoryWorkdir). When non-empty it is
// used directly, bypassing the merge-base heuristic in resolveBaseSha.
//
// Only called for chat tasks (task.ChatSessionID must be non-empty, which the
// server API requires).
func collectAndReportChangeSet(ctx context.Context, client *Client, task Task, workDir string, explicitBaseSHA string, taskStartBaseline map[string]string, log *slog.Logger) {
	if task.ChatSessionID == "" {
		return
	}
	if workDir == "" {
		return
	}

	log.Info("changeset: starting collection",
		"task", task.ID,
		"workdir", workDir,
		"explicit_base_sha", explicitBaseSHA,
	)

	// When the workdir itself is a git repo (MULTICA_REPOSITORY_PATH flow),
	// treat it as the sole repo. Otherwise fall back to the legacy repo-
	// discovery walk that finds repos checked out by `multica repo checkout`.
	var repos []string
	if isGitRepo(workDir) {
		repos = []string{workDir}
		log.Debug("changeset: workdir is git repo", "workdir", workDir)
	} else {
		repos = findGitRepos(workDir, changeSetMaxRepoDepth)
	}
	if len(repos) == 0 {
		// IM chat tasks often use a plain workdir without git. Diff against the
		// task-start baseline snapshot instead of giving up.
		log.Debug("changeset: no git repo, falling back to baseline diff", "workdir", workDir)
		files, bErr := collectChangesFromBaseline(workDir, taskStartBaseline, log)
		if bErr != nil {
			log.Warn("changeset: baseline diff failed", "workdir", workDir, "error", bErr)
			return
		}
		if len(files) == 0 {
			log.Info("changeset: no file changes in non-git workdir", "workdir", workDir)
			return
		}
		var totalAdded, totalRemoved int32
		for _, f := range files {
			totalAdded += f.LinesAdded
			totalRemoved += f.LinesRemoved
		}
		log.Info("changeset: ready to upload",
			"task", task.ID,
			"files", len(files),
			"lines_added", totalAdded,
			"lines_removed", totalRemoved,
		)
		req := ChangeSetRequest{
			ChatSessionID: task.ChatSessionID,
			TaskID:        task.ID,
			WorktreePath:  workDir,
			Files:         files,
		}
		if err := client.ReportChangeSet(ctx, task.ID, req); err != nil {
			log.Warn("changeset: upload failed", "task", task.ID, "error", err)
			return
		}
		log.Info("changeset: reported successfully",
			"task", task.ID,
			"session", task.ChatSessionID,
			"files", len(files),
		)
		return
	}

	var (
		allFiles     []ChangeSetFileRequest
		firstRepoURL string
		firstPath    string
		firstBase    string
		firstHead    string
	)

	for _, repoPath := range repos {
		files, base, head, repoURL, err := collectRepoChanges(repoPath, explicitBaseSHA, taskStartBaseline, log)
		if err != nil {
			log.Warn("changeset: collect failed for repo", "repo", repoPath, "error", err)
			continue
		}
		if len(files) == 0 {
			log.Debug("changeset: no changes in repo", "repo", repoPath)
			continue
		}
		log.Info("changeset: repo changes collected",
			"repo", repoPath,
			"files", len(files),
		)
		allFiles = append(allFiles, files...)
		if firstRepoURL == "" {
			firstRepoURL = repoURL
			firstPath = repoPath
			firstBase = base
			firstHead = head
		}
	}

	if len(allFiles) == 0 {
		log.Info("changeset: no file changes across all repos", "workdir", workDir)
		return
	}

	// Count totals for the log line.
	var totalAdded, totalRemoved int32
	for _, f := range allFiles {
		totalAdded += f.LinesAdded
		totalRemoved += f.LinesRemoved
	}
	log.Info("changeset: ready to upload",
		"task", task.ID,
		"files", len(allFiles),
		"lines_added", totalAdded,
		"lines_removed", totalRemoved,
	)

	req := ChangeSetRequest{
		ChatSessionID: task.ChatSessionID,
		TaskID:        task.ID,
		RepoURL:       firstRepoURL,
		WorktreePath:  firstPath,
		BaseSha:       firstBase,
		HeadSha:       firstHead,
		Files:         allFiles,
	}
	if err := client.ReportChangeSet(ctx, task.ID, req); err != nil {
		log.Warn("changeset: upload failed", "task", task.ID, "error", err)
		return
	}
	log.Info("changeset: reported successfully",
		"task", task.ID,
		"session", task.ChatSessionID,
		"files", len(allFiles),
	)
}

// isGitRepo checks whether dir itself is the root of a git working tree.
func isGitRepo(dir string) bool {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// ---------------------------------------------------------------------------
// Git repo discovery
// ---------------------------------------------------------------------------

// findGitRepos walks dir up to maxDepth levels deep and returns paths of
// directories that are the root of a git repo or worktree (i.e. contain a
// `.git` file or directory). The result is deduplicated.
func findGitRepos(dir string, maxDepth int) []string {
	var repos []string
	seen := map[string]bool{}

	var walk func(string, int)
	walk = func(current string, depth int) {
		if depth > maxDepth {
			return
		}
		entries, err := os.ReadDir(current)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.Name() == ".git" {
				abs, err := filepath.Abs(current)
				if err == nil && !seen[abs] {
					seen[abs] = true
					repos = append(repos, abs)
				}
				// Don't recurse inside .git.
				return
			}
		}
		// No .git here — recurse into subdirectories.
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				walk(filepath.Join(current, e.Name()), depth+1)
			}
		}
	}

	walk(dir, 0)
	return repos
}

// ---------------------------------------------------------------------------
// Per-repo change collection
// ---------------------------------------------------------------------------

// collectRepoChanges returns the list of changed files for one git repo,
// along with base SHA, HEAD SHA, and the remote origin URL.
//
// explicitBaseSHA, when non-empty, is used directly as the comparison base
// (it was recorded before the agent ran). When empty, resolveBaseSha is used
// as a heuristic fallback.
func collectRepoChanges(repoPath string, explicitBaseSHA string, taskStartBaseline map[string]string, log *slog.Logger) (
	files []ChangeSetFileRequest,
	baseSha, headSha, repoURL string,
	err error,
) {
	// HEAD SHA.
	headSha, err = gitRevParse(repoPath, "HEAD")
	if err != nil {
		return nil, "", "", "", fmt.Errorf("git rev-parse HEAD: %w", err)
	}

	// Base SHA: prefer the explicit value recorded before the agent ran.
	if explicitBaseSHA != "" {
		baseSha = explicitBaseSHA
		log.Debug("changeset: using explicit base sha", "sha", baseSha)
	} else {
		baseSha = resolveBaseSha(repoPath, headSha, log)
	}

	// Remote URL (best-effort).
	repoURL, _ = gitRemoteURL(repoPath)

	log.Debug("changeset: diff range",
		"repo", repoPath,
		"base", baseSha,
		"head", headSha,
		"baseline_files", len(taskStartBaseline),
	)

	// When a task-start baseline was captured, diff against that snapshot
	// instead of the original git HEAD. This makes each task's +/- counts
	// relative to the post-review workdir state.
	if len(taskStartBaseline) > 0 {
		files, bErr := collectChangesFromBaseline(repoPath, taskStartBaseline, log)
		if bErr != nil {
			log.Warn("changeset: baseline diff failed", "repo", repoPath, "error", bErr)
		} else if len(files) > 0 {
			return files, baseSha, headSha, repoURL, nil
		}
	}

	// Committed changes (base → HEAD).
	if headSha != baseSha {
		committed, cErr := collectCommittedChanges(repoPath, baseSha, headSha, log)
		if cErr != nil {
			log.Warn("changeset: committed diff failed", "repo", repoPath, "error", cErr)
		} else {
			files = append(files, committed...)
		}
	}

	// Uncommitted changes (working-tree vs HEAD), including untracked new files.
	uncommitted, uErr := collectUncommittedChanges(repoPath, headSha, log)
	if uErr != nil {
		log.Warn("changeset: uncommitted diff failed", "repo", repoPath, "error", uErr)
	} else {
		files = mergeFileChanges(files, uncommitted)
	}

	return files, baseSha, headSha, repoURL, nil
}

// resolveBaseSha returns the SHA of the merge-base between HEAD and the remote
// default branch. Falls back to the very first commit in the repo (root
// commit) if no remote ref is available, and to HEAD itself as last resort
// (no diff will be reported).
func resolveBaseSha(repoPath, headSha string, log *slog.Logger) string {
	// Try origin/HEAD, then common branch names.
	for _, remote := range []string{"origin/HEAD", "origin/main", "origin/master"} {
		out, err := runGitRepo(repoPath, "merge-base", headSha, remote)
		if err == nil && out != "" {
			return strings.TrimSpace(out)
		}
	}

	// Fallback: root commit (first ever commit on this branch).
	out, err := runGitRepo(repoPath, "rev-list", "--max-parents=0", headSha)
	if err == nil && out != "" {
		root := strings.Fields(strings.TrimSpace(out))
		if len(root) > 0 {
			return root[0]
		}
	}

	log.Debug("changeset: cannot resolve base sha, defaulting to HEAD", "repo", repoPath)
	return headSha
}

// ---------------------------------------------------------------------------
// Committed changes (base..HEAD)
// ---------------------------------------------------------------------------

func collectCommittedChanges(repoPath, baseSha, headSha string, log *slog.Logger) ([]ChangeSetFileRequest, error) {
	// git diff --name-status <base> <head>
	out, err := runGitRepo(repoPath, "diff", "--name-status", baseSha, headSha)
	if err != nil {
		return nil, fmt.Errorf("git diff --name-status: %w", err)
	}
	entries := parseNameStatus(out)
	return buildFileRequests(repoPath, entries, baseSha, headSha, log), nil
}

// ---------------------------------------------------------------------------
// Uncommitted changes (index + working tree vs HEAD)
// ---------------------------------------------------------------------------

func collectUncommittedChanges(repoPath, headSha string, log *slog.Logger) ([]ChangeSetFileRequest, error) {
	// Stage untracked files with intent-to-add so they appear in `git diff HEAD`.
	// This is the recommended way to include new files in the diff without
	// actually staging their content — git respects info/exclude and .gitignore,
	// so context files and node_modules/ are never picked up.
	if _, addErr := runGitRepo(repoPath, "add", "-N", "."); addErr != nil {
		// Non-fatal: may fail on an empty repo or if there are no untracked files.
		log.Debug("changeset: git add -N . failed (non-fatal)", "repo", repoPath, "error", addErr)
	}

	// git diff --name-status HEAD now covers:
	//   - modified tracked files (staged and unstaged)
	//   - deleted tracked files
	//   - intent-to-add new files
	out, err := runGitRepo(repoPath, "diff", "--name-status", "HEAD")
	if err != nil {
		// Non-fatal (e.g. empty repo with no commits yet).
		log.Debug("changeset: git diff HEAD failed (non-fatal)", "repo", repoPath, "error", err)
		return nil, nil
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}

	entries := parseNameStatus(out)
	return buildFileRequests(repoPath, entries, headSha, "", log), nil
}

// ---------------------------------------------------------------------------
// Name-status parsing
// ---------------------------------------------------------------------------

type nameStatusEntry struct {
	status  string // A, M, D, R<score>, C<score>
	path    string // new path (or only path for A/M/D)
	oldPath string // non-empty for R/C
}

// parseNameStatus parses the output of `git diff --name-status`.
// Lines look like:
//
//	M	src/foo.go
//	A	src/bar.go
//	D	src/baz.go
//	R100	src/old.go	src/new.go
func parseNameStatus(out string) []nameStatusEntry {
	var entries []nameStatusEntry
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		status := parts[0]
		switch {
		case strings.HasPrefix(status, "R"), strings.HasPrefix(status, "C"):
			if len(parts) >= 3 {
				entries = append(entries, nameStatusEntry{
					status:  status[:1],
					oldPath: parts[1],
					path:    parts[2],
				})
			}
		default:
			entries = append(entries, nameStatusEntry{
				status: status[:1],
				path:   parts[1],
			})
		}
	}
	return entries
}

// changeTypeFromStatus maps git status letters to our change type strings.
func changeTypeFromStatus(s string) string {
	switch s {
	case "A":
		return "create"
	case "D":
		return "delete"
	case "R":
		return "rename"
	case "C":
		return "copy"
	default:
		return "modify"
	}
}

// ---------------------------------------------------------------------------
// File request builder
// ---------------------------------------------------------------------------

// buildFileRequests converts a list of name-status entries into ChangeSetFileRequests
// by reading old/new content and computing unified diffs.
//
// When headSha is empty, the "new" content is read from the working tree.
func buildFileRequests(repoPath string, entries []nameStatusEntry, baseSha, headSha string, log *slog.Logger) []ChangeSetFileRequest {
	var result []ChangeSetFileRequest
	for _, e := range entries {
		if shouldSkipPath(e.path) {
			log.Debug("changeset: skip path (excluded prefix)", "path", e.path)
			continue
		}
		req, err := buildOneFileRequest(repoPath, e, baseSha, headSha)
		if err != nil {
			log.Debug("changeset: skip file (build failed)", "path", e.path, "error", err)
			continue
		}
		result = append(result, req)
	}
	return result
}

func buildOneFileRequest(repoPath string, e nameStatusEntry, baseSha, headSha string) (ChangeSetFileRequest, error) {
	changeType := changeTypeFromStatus(e.status)

	req := ChangeSetFileRequest{
		FilePath:   e.path,
		ChangeType: changeType,
	}
	if e.oldPath != "" {
		req.OldPath = &e.oldPath
	}

	// --- old content (base) ---
	var oldContent string
	var oldPath = e.path
	if e.oldPath != "" {
		oldPath = e.oldPath
	}
	if changeType != "create" && baseSha != "" {
		content, binary, err := gitShowFile(repoPath, baseSha, oldPath)
		if err == nil {
			req.IsBinary = binary
			if !binary {
				oldContent = content
				req.OldContent = strPtr(capContent(content, &req.IsTruncated))
			}
		}
	}

	// --- new content (head or working tree) ---
	var newContent string
	if changeType != "delete" {
		if headSha == "" {
			// Working tree.
			raw, err := os.ReadFile(filepath.Join(repoPath, e.path))
			if err == nil {
				if isBinaryBytes(raw) {
					req.IsBinary = true
				} else {
					newContent = string(raw)
					req.NewContent = strPtr(capContent(newContent, &req.IsTruncated))
				}
			}
		} else {
			content, binary, err := gitShowFile(repoPath, headSha, e.path)
			if err == nil {
				if binary {
					req.IsBinary = true
				} else {
					newContent = content
					req.NewContent = strPtr(capContent(newContent, &req.IsTruncated))
				}
			}
		}
	}

	// --- unified diff ---
	if !req.IsBinary {
		var diffOut string
		var diffErr error
		if headSha == "" {
			// Diff against working tree.
			diffOut, diffErr = runGitRepo(repoPath, "diff", "HEAD", "--", e.path)
		} else {
			diffOut, diffErr = runGitRepo(repoPath, "diff", baseSha, headSha, "--", oldPath)
		}
		if diffErr == nil {
			if len(diffOut) > changeSetMaxDiffBytes {
				diffOut = diffOut[:changeSetMaxDiffBytes]
				req.IsTruncated = true
			}
			req.DiffContent = diffOut
		} else {
			// Generate a simple diff from content as fallback.
			req.DiffContent = simpleDiff(oldPath, e.path, oldContent, newContent)
		}

		// Count lines.
		req.LinesAdded, req.LinesRemoved = countDiffLines(req.DiffContent)
	}

	return req, nil
}

// ---------------------------------------------------------------------------
// git helpers
// ---------------------------------------------------------------------------

func gitRevParse(repoPath, ref string) (string, error) {
	out, err := runGitRepo(repoPath, "rev-parse", ref)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func gitRemoteURL(repoPath string) (string, error) {
	out, err := runGitRepo(repoPath, "remote", "get-url", "origin")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// gitShowFile reads the content of a file at a given commit.
// Returns content, isBinary, error.
func gitShowFile(repoPath, ref, filePath string) (string, bool, error) {
	cmd := exec.Command("git", "-C", repoPath, "show", ref+":"+filePath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", false, fmt.Errorf("git show %s:%s: %s", ref, filePath, strings.TrimSpace(stderr.String()))
	}
	raw := stdout.Bytes()
	if isBinaryBytes(raw) {
		return "", true, nil
	}
	return string(raw), false, nil
}

// runGitRepo runs a git command inside repoPath and returns stdout as string.
func runGitRepo(repoPath string, args ...string) (string, error) {
	allArgs := append([]string{"-C", repoPath}, args...)
	cmd := exec.Command("git", allArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// ---------------------------------------------------------------------------
// Binary detection
// ---------------------------------------------------------------------------

// isBinaryBytes returns true if the byte slice looks like binary content.
// We use the same heuristic as git: if there is a NUL byte in the first
// 8000 bytes, it is binary.
func isBinaryBytes(data []byte) bool {
	check := data
	if len(check) > 8000 {
		check = check[:8000]
	}
	return bytes.IndexByte(check, 0) >= 0
}

// ---------------------------------------------------------------------------
// Diff helpers
// ---------------------------------------------------------------------------

// countDiffLines counts added and removed lines in a unified diff.
func countDiffLines(diff string) (added, removed int32) {
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			removed++
		}
	}
	return
}

// simpleDiff produces a unified diff from old/new content when git diff fails.
func simpleDiff(oldPath, newPath, oldContent, newContent string) string {
	return unifieddiff.Generate(oldPath, newPath, oldContent, newContent)
}

// ---------------------------------------------------------------------------
// Content cap
// ---------------------------------------------------------------------------

// capContent truncates content to changeSetMaxContentBytes and sets truncated.
func capContent(content string, truncated *bool) string {
	if len(content) > changeSetMaxContentBytes {
		*truncated = true
		return content[:changeSetMaxContentBytes]
	}
	return content
}

// ---------------------------------------------------------------------------
// Merge helpers
// ---------------------------------------------------------------------------

// mergeFileChanges adds uncommitted entries that are not already present
// in the committed list (by file path). Committed entries always win.
func mergeFileChanges(committed, uncommitted []ChangeSetFileRequest) []ChangeSetFileRequest {
	seen := map[string]bool{}
	for _, f := range committed {
		seen[f.FilePath] = true
	}
	result := append([]ChangeSetFileRequest(nil), committed...)
	for _, f := range uncommitted {
		if !seen[f.FilePath] {
			result = append(result, f)
		}
	}
	return result
}

// ---------------------------------------------------------------------------
// Tiny utils
// ---------------------------------------------------------------------------

func strPtr(s string) *string {
	return &s
}
