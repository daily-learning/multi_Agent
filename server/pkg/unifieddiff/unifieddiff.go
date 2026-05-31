// Package unifieddiff produces unified diffs between two text blobs.
package unifieddiff

import (
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

// Generate returns a unified diff from oldContent to newContent.
// When contents are identical, returns an empty string.
func Generate(oldPath, newPath, oldContent, newContent string) string {
	if oldContent == newContent {
		return ""
	}
	diff := difflib.UnifiedDiff{
		A:        difflib.SplitLines(oldContent),
		B:        difflib.SplitLines(newContent),
		FromFile: "a/" + oldPath,
		ToFile:   "b/" + newPath,
		Context:  3,
		Eol:      "\n",
	}
	out, err := difflib.GetUnifiedDiffString(diff)
	if err != nil {
		return ""
	}
	return strings.TrimRight(out, "\n")
}
