package daemon

import (
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

const baselineMaxFileBytes = 1 * 1024 * 1024 // 1 MB, matches server snapshot cap

// CaptureWorkdirBaseline records text file contents from workDir immediately
// before the agent runs. Subsequent diffs compare against this snapshot so
// each task reports changes relative to the post-review disk state, not the
// original git HEAD.
func CaptureWorkdirBaseline(workDir string) (map[string]string, error) {
	if workDir == "" {
		return nil, fmt.Errorf("workdir is required")
	}
	out := make(map[string]string)
	err := walkWorkdirFiles(workDir, func(relPath string, data []byte) error {
		if isBinaryBytes(data) {
			return nil
		}
		if len(data) > baselineMaxFileBytes {
			return nil
		}
		out[normalizeWorkdirRelPath(relPath)] = string(data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// collectChangesFromBaseline diffs the current workdir against the snapshot
// captured at task start.
func collectChangesFromBaseline(workDir string, baseline map[string]string, log *slog.Logger) ([]ChangeSetFileRequest, error) {
	if workDir == "" {
		return nil, fmt.Errorf("workdir is required")
	}
	current := make(map[string]string)
	if err := walkWorkdirFiles(workDir, func(relPath string, data []byte) error {
		if isBinaryBytes(data) || len(data) > baselineMaxFileBytes {
			return nil
		}
		current[normalizeWorkdirRelPath(relPath)] = string(data)
		return nil
	}); err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(baseline)+len(current))
	var result []ChangeSetFileRequest

	addPath := func(p string) {
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}

		oldContent, oldExists := baseline[p]
		newContent, newExists := current[p]

		switch {
		case !oldExists && !newExists:
			return
		case !oldExists && newExists:
			result = append(result, buildBaselineFileRequest(p, "", newContent, "create"))
		case oldExists && !newExists:
			result = append(result, buildBaselineFileRequest(p, oldContent, "", "delete"))
		case oldContent != newContent:
			result = append(result, buildBaselineFileRequest(p, oldContent, newContent, "modify"))
		}
	}

	for p := range baseline {
		addPath(p)
	}
	for p := range current {
		addPath(p)
	}

	if log != nil {
		log.Debug("changeset: baseline diff collected", "files", len(result))
	}
	return result, nil
}

func buildBaselineFileRequest(filePath, oldContent, newContent, changeType string) ChangeSetFileRequest {
	req := ChangeSetFileRequest{
		FilePath:   filePath,
		ChangeType: changeType,
	}
	if oldContent != "" {
		req.OldContent = strPtr(capContent(oldContent, &req.IsTruncated))
	}
	if newContent != "" {
		req.NewContent = strPtr(capContent(newContent, &req.IsTruncated))
	}
	req.DiffContent = simpleDiff(filePath, filePath, oldContent, newContent)
	if len(req.DiffContent) > changeSetMaxDiffBytes {
		req.DiffContent = req.DiffContent[:changeSetMaxDiffBytes]
		req.IsTruncated = true
	}
	req.LinesAdded, req.LinesRemoved = countDiffLines(req.DiffContent)
	return req
}

func walkWorkdirFiles(workDir string, fn func(relPath string, data []byte) error) error {
	workAbs, err := filepath.Abs(workDir)
	if err != nil {
		return fmt.Errorf("resolve workdir: %w", err)
	}
	return filepath.WalkDir(workAbs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != workAbs {
				rel := relPathFromWorkdir(workAbs, path)
				if shouldSkipPath(rel) || shouldSkipPath(rel+"/") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel := relPathFromWorkdir(workAbs, path)
		if shouldSkipPath(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return fn(rel, data)
	})
}

func relPathFromWorkdir(workAbs, path string) string {
	rel, err := filepath.Rel(workAbs, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return normalizeWorkdirRelPath(rel)
}

func normalizeWorkdirRelPath(p string) string {
	return filepath.ToSlash(filepath.Clean(p))
}
