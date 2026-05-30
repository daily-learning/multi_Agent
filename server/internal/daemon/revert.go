package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

func (d *Daemon) handleFileChangeRevert(ctx context.Context, payload protocol.FileChangeRevertPayload) {
	if ctx.Err() != nil {
		return
	}
	log := d.logger.With(
		"file_change_id", payload.FileChangeID,
		"worktree_path", payload.WorktreePath,
		"file_path", payload.FilePath,
		"change_type", payload.ChangeType,
	)
	if payload.WorktreePath == "" {
		log.Warn("file change revert skipped: empty worktree_path")
		return
	}
	if err := revertFileChange(payload); err != nil {
		log.Warn("file change revert failed", "error", err)
		return
	}
	log.Info("file change reverted")
}

func revertFileChange(payload protocol.FileChangeRevertPayload) error {
	workdir := payload.WorktreePath
	switch payload.ChangeType {
	case "create", "copy":
		path, err := resolvePathUnderWorkdir(workdir, payload.FilePath)
		if err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove created file: %w", err)
		}
		return nil
	case "delete":
		return restoreFileAtPath(workdir, payload.BaseSHA, payload.FilePath, payload)
	case "modify":
		return restoreFileAtPath(workdir, payload.BaseSHA, payload.FilePath, payload)
	case "rename":
		newPath, err := resolvePathUnderWorkdir(workdir, payload.FilePath)
		if err != nil {
			return err
		}
		if err := os.Remove(newPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove renamed file: %w", err)
		}
		oldRel := payload.OldPath
		if oldRel == "" {
			return fmt.Errorf("rename revert requires old_path")
		}
		return restoreFileAtPath(workdir, payload.BaseSHA, oldRel, payload)
	default:
		return fmt.Errorf("unsupported change_type %q", payload.ChangeType)
	}
}

func restoreFileAtPath(workdir, baseSHA, relPath string, payload protocol.FileChangeRevertPayload) error {
	path, err := resolvePathUnderWorkdir(workdir, relPath)
	if err != nil {
		return err
	}
	if payload.HasOldContent && !payload.IsBinary && !payload.IsTruncated {
		return writeFileContents(path, payload.OldContent)
	}
	return gitCheckoutFile(workdir, baseSHA, relPath)
}

func writeFileContents(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create parent dirs: %w", err)
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func gitCheckoutFile(workdir, baseSHA, relPath string) error {
	if !isSafeRelativePath(relPath) {
		return fmt.Errorf("unsafe path %q", relPath)
	}
	ref := strings.TrimSpace(baseSHA)
	args := []string{"checkout", ref, "--", relPath}
	if ref == "" {
		args = []string{"checkout", "HEAD", "--", relPath}
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = workdir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git checkout: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func isSafeRelativePath(p string) bool {
	if p == "" {
		return false
	}
	if filepath.IsAbs(p) {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	return true
}

func resolvePathUnderWorkdir(workdir, relPath string) (string, error) {
	if !isSafeRelativePath(relPath) {
		return "", fmt.Errorf("unsafe path %q", relPath)
	}
	workAbs, err := filepath.Abs(workdir)
	if err != nil {
		return "", fmt.Errorf("resolve workdir: %w", err)
	}
	target := filepath.Join(workAbs, filepath.FromSlash(relPath))
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve target: %w", err)
	}
	rel, err := filepath.Rel(workAbs, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", errors.New("path escapes workdir")
	}
	return targetAbs, nil
}

func decodeFileChangeRevertPayload(raw json.RawMessage) (protocol.FileChangeRevertPayload, error) {
	var payload protocol.FileChangeRevertPayload
	if len(raw) == 0 {
		return payload, errors.New("empty payload")
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, err
	}
	return payload, nil
}
