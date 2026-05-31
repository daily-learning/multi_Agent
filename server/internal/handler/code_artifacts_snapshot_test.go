package handler

import (
	"testing"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestDedupeFileHistorySnapshots(t *testing.T) {
	snaps := []db.FileSnapshot{
		{ContentSha256: "aaa", VersionNumber: 1},
		{ContentSha256: "aaa", VersionNumber: 2},
		{ContentSha256: "bbb", VersionNumber: 3},
		{ContentSha256: "bbb", VersionNumber: 4},
		{ContentSha256: "ccc", VersionNumber: 5},
	}

	got := dedupeFileHistorySnapshots(snaps)
	if len(got) != 3 {
		t.Fatalf("expected 3 unique versions, got %d", len(got))
	}
	if got[0].VersionNumber != 1 || got[0].ContentSha256 != "aaa" {
		t.Fatalf("unexpected v1: %+v", got[0])
	}
	if got[1].VersionNumber != 2 || got[1].ContentSha256 != "bbb" {
		t.Fatalf("unexpected v2: %+v", got[1])
	}
	if got[2].VersionNumber != 3 || got[2].ContentSha256 != "ccc" {
		t.Fatalf("unexpected v3: %+v", got[2])
	}
}
