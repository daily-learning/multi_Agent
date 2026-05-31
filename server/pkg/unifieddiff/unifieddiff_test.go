package unifieddiff

import (
	"strings"
	"testing"
)

func TestGenerate_appendLine(t *testing.T) {
	old := "1111111\nhello"
	newContent := "1111111\nhello\n你好"

	diff := Generate("222.txt", "222.txt", old, newContent)
	if diff == "" {
		t.Fatal("expected non-empty diff")
	}
	if strings.Contains(diff, "-1111111") {
		t.Errorf("unchanged line should not be removed:\n%s", diff)
	}
	if strings.Contains(diff, "-hello") {
		t.Errorf("unchanged line should not be removed:\n%s", diff)
	}
	if !strings.Contains(diff, "+你好") {
		t.Errorf("expected +你好 in diff:\n%s", diff)
	}
}

func TestGenerate_createFile(t *testing.T) {
	diff := Generate("new.txt", "new.txt", "", "1111111\nhello")
	if !strings.Contains(diff, "+1111111") || !strings.Contains(diff, "+hello") {
		t.Fatalf("new file should be all additions:\n%s", diff)
	}
	if strings.Contains(diff, "-") && !strings.HasPrefix(strings.TrimSpace(diff), "---") {
		// allow --- header only
		for _, line := range strings.Split(diff, "\n") {
			if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
				t.Fatalf("new file diff should not remove lines: %q", line)
			}
		}
	}
}

func TestGenerate_identical(t *testing.T) {
	if got := Generate("a.txt", "a.txt", "same", "same"); got != "" {
		t.Fatalf("expected empty diff, got %q", got)
	}
}
