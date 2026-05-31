package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestRevertFileChangeCreate(t *testing.T) {
	workdir := t.TempDir()
	path := filepath.Join(workdir, "new.txt")
	if err := os.WriteFile(path, []byte("agent"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := revertFileChange(protocol.FileChangeRevertPayload{
		WorktreePath: workdir,
		ChangeType:   "create",
		FilePath:     "new.txt",
	})
	if err != nil {
		t.Fatalf("revertFileChange: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, stat err=%v", err)
	}
}

func TestRevertFileChangeModify(t *testing.T) {
	workdir := t.TempDir()
	path := filepath.Join(workdir, "README.md")
	if err := os.WriteFile(path, []byte("agent edit"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := revertFileChange(protocol.FileChangeRevertPayload{
		WorktreePath:  workdir,
		ChangeType:    "modify",
		FilePath:      "README.md",
		HasOldContent: true,
		OldContent:    "original",
	})
	if err != nil {
		t.Fatalf("revertFileChange: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("content = %q, want original", string(data))
	}
}

func TestRevertFileChangeRename(t *testing.T) {
	workdir := t.TempDir()
	newPath := filepath.Join(workdir, "new-name.txt")
	if err := os.WriteFile(newPath, []byte("moved"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := revertFileChange(protocol.FileChangeRevertPayload{
		WorktreePath:  workdir,
		ChangeType:    "rename",
		FilePath:      "new-name.txt",
		OldPath:       "old-name.txt",
		HasOldContent: true,
		OldContent:    "before rename",
	})
	if err != nil {
		t.Fatalf("revertFileChange: %v", err)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("expected renamed file removed, stat err=%v", err)
	}
	oldPath := filepath.Join(workdir, "old-name.txt")
	data, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "before rename" {
		t.Fatalf("old content = %q, want before rename", string(data))
	}
}

func TestResolvePathUnderWorkdirRejectsTraversal(t *testing.T) {
	workdir := t.TempDir()
	if _, err := resolvePathUnderWorkdir(workdir, "../escape.txt"); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}
