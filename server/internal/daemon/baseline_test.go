package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectChangesFromBaselineModify(t *testing.T) {
	workdir := t.TempDir()
	baseline := map[string]string{
		"README.md": "version one",
	}
	if err := os.WriteFile(filepath.Join(workdir, "README.md"), []byte("version two"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := collectChangesFromBaseline(workdir, baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 file change, got %d", len(files))
	}
	if files[0].ChangeType != "modify" {
		t.Fatalf("change_type = %q, want modify", files[0].ChangeType)
	}
	if files[0].LinesAdded == 0 && files[0].LinesRemoved == 0 {
		t.Fatalf("expected non-zero diff stats, got +%d -%d", files[0].LinesAdded, files[0].LinesRemoved)
	}
}

func TestCollectChangesFromBaselineCreateAndDelete(t *testing.T) {
	workdir := t.TempDir()
	baseline := map[string]string{
		"old.txt": "keep baseline only",
	}
	if err := os.WriteFile(filepath.Join(workdir, "new.txt"), []byte("brand new"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := collectChangesFromBaseline(workdir, baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 file changes, got %d", len(files))
	}
}

func TestCaptureWorkdirBaselineSkipsAgentContext(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, ".agent_context"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, ".agent_context", "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "tracked.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	baseline, err := CaptureWorkdirBaseline(workdir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := baseline[".agent_context/secret.txt"]; ok {
		t.Fatal("expected agent context to be excluded")
	}
	if baseline["tracked.txt"] != "ok" {
		t.Fatalf("tracked.txt = %q", baseline["tracked.txt"])
	}
}
