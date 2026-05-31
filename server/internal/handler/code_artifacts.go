package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
	"github.com/multica-ai/multica/server/pkg/unifieddiff"
)

// maxDiffBytes is the soft cap on the diff_content stored per file_change.
// Diffs that exceed this size are truncated and flagged with is_truncated=true.
const maxDiffBytes = 512 * 1024 // 512 KB

// maxSnapshotBytes is the soft cap on the content stored per file_snapshot.
const maxSnapshotBytes = 1 * 1024 * 1024 // 1 MB

// ---------------------------------------------------------------------------
// Daemon upload endpoint
// ---------------------------------------------------------------------------

// ReportChangeSetRequest is the payload posted by the daemon after a task
// finishes to upload the full set of file changes it observed.
type ReportChangeSetRequest struct {
	ChatSessionID string                    `json:"chat_session_id"`
	TaskID        string                    `json:"task_id"`
	RepoURL       string                    `json:"repo_url"`
	WorktreePath  string                    `json:"worktree_path"`
	BaseSha       string                    `json:"base_sha"`
	HeadSha       string                    `json:"head_sha"`
	Files         []ReportFileChangeRequest `json:"files"`
}

type ReportFileChangeRequest struct {
	FilePath    string  `json:"file_path"`
	OldPath     *string `json:"old_path"`
	ChangeType  string  `json:"change_type"`
	DiffContent string  `json:"diff_content"`
	LinesAdded  int32   `json:"lines_added"`
	LinesRemoved int32  `json:"lines_removed"`
	OldContent  *string `json:"old_content"`
	NewContent  *string `json:"new_content"`
	IsBinary    bool    `json:"is_binary"`
	IsTruncated bool    `json:"is_truncated"`
}

// ReportChangeSet is called by the daemon (POST /api/daemon/tasks/{taskId}/change-set)
// after an agent task finishes. It persists the file diff and snapshot records.
func (h *Handler) ReportChangeSet(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskId")
	task, ok := h.requireDaemonTaskAccess(w, r, taskID)
	if !ok {
		return
	}

	var req ReportChangeSetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Validate session ID.
	if req.ChatSessionID == "" {
		writeError(w, http.StatusBadRequest, "chat_session_id is required")
		return
	}
	sessionUUID, ok := parseUUIDOrBadRequest(w, req.ChatSessionID, "chat_session_id")
	if !ok {
		return
	}

	// Validate the session belongs to the task.
	if task.ChatSessionID.Valid && uuidToString(task.ChatSessionID) != req.ChatSessionID {
		writeError(w, http.StatusBadRequest, "chat_session_id does not match task")
		return
	}

	taskUUID, ok := parseUUIDOrBadRequest(w, taskID, "task_id")
	if !ok {
		return
	}

	// Validate file paths (no absolute or traversal paths).
	for _, f := range req.Files {
		if !validateFilePath(f.FilePath) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid file_path %q", f.FilePath))
			return
		}
		if f.OldPath != nil {
			if !validateFilePath(*f.OldPath) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid old_path %q", *f.OldPath))
				return
			}
		}
	}

	// Create the change_set record.
	cs, err := h.Queries.CreateChangeSet(r.Context(), db.CreateChangeSetParams{
		ChatSessionID: sessionUUID,
		TaskID:        taskUUID,
		RepoUrl:       strToText(req.RepoURL),
		WorktreePath:  strToText(req.WorktreePath),
		BaseSha:       strToText(req.BaseSha),
		HeadSha:       strToText(req.HeadSha),
		Status:        "collecting",
	})
	if err != nil {
		slog.Error("create change_set failed", "task_id", taskID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create change set")
		return
	}

	var totalLinesAdded, totalLinesRemoved int32

	for _, f := range req.Files {
		fc, createErr := h.createFileChangeRecord(r, sessionUUID, taskUUID, cs.ID, f)
		if createErr != nil {
			slog.Warn("create file_change failed", "file_path", f.FilePath, "error", createErr)
			continue
		}
		totalLinesAdded += fc.LinesAdded
		totalLinesRemoved += fc.LinesRemoved

		// Resolve workspace ID for event publishing.
		wsID := h.TaskService.ResolveTaskWorkspaceID(r.Context(), task)
		h.publishChat(
			protocol.EventFileChangeCreated,
			wsID,
			"agent",
			uuidToString(task.AgentID),
			req.ChatSessionID,
			protocol.FileChangeCreatedPayload{
				ChatSessionID: req.ChatSessionID,
				TaskID:        taskID,
				ChangeSetID:   uuidToString(cs.ID),
				FileChangeID:  uuidToString(fc.ID),
				FilePath:      fc.FilePath,
				ChangeType:    fc.ChangeType,
				LinesAdded:    int(fc.LinesAdded),
				LinesRemoved:  int(fc.LinesRemoved),
			},
		)
	}

	// Update totals and mark ready.
	cs, err = h.Queries.UpdateChangeSetTotals(r.Context(), db.UpdateChangeSetTotalsParams{
		ID:                cs.ID,
		TotalFilesChanged: int32(len(req.Files)),
		TotalLinesAdded:   totalLinesAdded,
		TotalLinesRemoved: totalLinesRemoved,
		HeadSha:           strToText(req.HeadSha),
		Status:            "ready",
	})
	if err != nil {
		slog.Error("update change_set totals failed", "change_set_id", uuidToString(cs.ID), "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update change set")
		return
	}

	wsID := h.TaskService.ResolveTaskWorkspaceID(r.Context(), task)
	h.publishChat(
		protocol.EventChangeSetCreated,
		wsID,
		"agent",
		uuidToString(task.AgentID),
		req.ChatSessionID,
		protocol.ChangeSetCreatedPayload{
			ChatSessionID:     req.ChatSessionID,
			TaskID:            taskID,
			ChangeSetID:       uuidToString(cs.ID),
			TotalFilesChanged: int(cs.TotalFilesChanged),
			TotalLinesAdded:   int(cs.TotalLinesAdded),
			TotalLinesRemoved: int(cs.TotalLinesRemoved),
		},
	)

	writeJSON(w, http.StatusCreated, map[string]string{
		"change_set_id": uuidToString(cs.ID),
	})
}

// createFileChangeRecord creates the file_snapshot records and the file_change record.
func (h *Handler) createFileChangeRecord(
	r *http.Request,
	sessionUUID, taskUUID, changeSetUUID pgtype.UUID,
	f ReportFileChangeRequest,
) (db.FileChange, error) {
	var oldSnapshotUUID, newSnapshotUUID pgtype.UUID

	// Create old snapshot if applicable.
	if f.OldContent != nil && !f.IsBinary {
		snap, err := h.upsertFileSnapshot(r, sessionUUID, taskUUID, changeSetUUID, f.FilePath, *f.OldContent, false, false)
		if err != nil {
			return db.FileChange{}, fmt.Errorf("create old snapshot: %w", err)
		}
		oldSnapshotUUID = snap.ID
	}

	// Create new snapshot if applicable.
	if f.NewContent != nil && !f.IsBinary {
		var filePath = f.FilePath
		snap, err := h.upsertFileSnapshot(r, sessionUUID, taskUUID, changeSetUUID, filePath, *f.NewContent, false, false)
		if err != nil {
			return db.FileChange{}, fmt.Errorf("create new snapshot: %w", err)
		}
		newSnapshotUUID = snap.ID
	}

	// Truncate diff if oversized.
	diffContent := f.DiffContent
	isTruncated := f.IsTruncated
	if len(diffContent) > maxDiffBytes {
		diffContent = diffContent[:maxDiffBytes]
		isTruncated = true
	}

	var oldPath pgtype.Text
	if f.OldPath != nil {
		oldPath = strToText(*f.OldPath)
	}

	return h.Queries.CreateFileChange(r.Context(), db.CreateFileChangeParams{
		ChangeSetID:   changeSetUUID,
		ChatSessionID: sessionUUID,
		TaskID:        taskUUID,
		FilePath:      f.FilePath,
		OldPath:       oldPath,
		ChangeType:    f.ChangeType,
		DiffContent:   diffContent,
		LinesAdded:    f.LinesAdded,
		LinesRemoved:  f.LinesRemoved,
		OldSnapshotID: oldSnapshotUUID,
		NewSnapshotID: newSnapshotUUID,
		IsBinary:      f.IsBinary,
		IsTruncated:   isTruncated,
	})
}

// upsertFileSnapshot creates a new file_snapshot when content changed, or
// reuses the latest snapshot for this path when the content hash is identical.
func (h *Handler) upsertFileSnapshot(
	r *http.Request,
	sessionUUID, taskUUID, changeSetUUID pgtype.UUID,
	filePath, content string,
	isBinary, isTruncated bool,
) (db.FileSnapshot, error) {
	// Truncate if oversized.
	if len(content) > maxSnapshotBytes {
		content = content[:maxSnapshotBytes]
		isTruncated = true
	}

	hash := sha256hex(content)

	latest, err := h.Queries.GetLatestFileSnapshot(r.Context(), db.GetLatestFileSnapshotParams{
		ChatSessionID: sessionUUID,
		FilePath:      filePath,
	})
	if err == nil && latest.ContentSha256 == hash {
		return latest, nil
	}
	if err != nil && !isNotFound(err) {
		return db.FileSnapshot{}, fmt.Errorf("get latest snapshot: %w", err)
	}

	// Get next version number.
	nextVersion, err := h.Queries.GetNextFileSnapshotVersion(r.Context(), db.GetNextFileSnapshotVersionParams{
		ChatSessionID: sessionUUID,
		FilePath:      filePath,
	})
	if err != nil {
		return db.FileSnapshot{}, fmt.Errorf("get next version: %w", err)
	}

	return h.Queries.CreateFileSnapshot(r.Context(), db.CreateFileSnapshotParams{
		ChatSessionID:     sessionUUID,
		FilePath:          filePath,
		Content:           strToText(content),
		ContentSha256:     hash,
		SizeBytes:         int64(len(content)),
		VersionNumber:     nextVersion,
		SourceTaskID:      taskUUID,
		SourceChangeSetID: changeSetUUID,
		IsBinary:          isBinary,
		IsTruncated:       isTruncated,
	})
}

// ---------------------------------------------------------------------------
// Frontend read endpoints
// ---------------------------------------------------------------------------

// ListChangeSets handles GET /api/chat/sessions/{sessionId}/change-sets
// Optional ?task_id= filter.
func (h *Handler) ListChangeSets(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}

	taskIDStr := r.URL.Query().Get("task_id")
	if taskIDStr != "" {
		taskUUID, ok := parseUUIDOrBadRequest(w, taskIDStr, "task_id")
		if !ok {
			return
		}
		changeSets, err := h.Queries.ListChangeSetsBySessionAndTask(r.Context(), db.ListChangeSetsBySessionAndTaskParams{
			ChatSessionID: sessionUUID,
			TaskID:        taskUUID,
		})
		if err != nil {
			slog.Error("list change sets by task failed", "session_id", sessionID, "task_id", taskIDStr, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to list change sets")
			return
		}
		writeJSON(w, http.StatusOK, changeSets)
		return
	}

	changeSets, err := h.Queries.ListChangeSetsBySession(r.Context(), sessionUUID)
	if err != nil {
		slog.Error("list change sets failed", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list change sets")
		return
	}
	writeJSON(w, http.StatusOK, changeSets)
}

// ListFileChanges handles GET /api/chat/sessions/{sessionId}/change-sets/{changeSetId}/file-changes
func (h *Handler) ListFileChanges(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	changeSetID := chi.URLParam(r, "changeSetId")
	changeSetUUID, ok := parseUUIDOrBadRequest(w, changeSetID, "change_set_id")
	if !ok {
		return
	}

	fileChanges, err := h.Queries.ListFileChangesByChangeSet(r.Context(), changeSetUUID)
	if err != nil {
		slog.Error("list file changes failed", "change_set_id", changeSetID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list file changes")
		return
	}
	writeJSON(w, http.StatusOK, fileChanges)
}

// GetFileChangeDiff handles
// GET /api/chat/sessions/{sessionId}/file-changes/{fileChangeId}/diff?compare=original
//
// Default (no compare param) returns the stored incremental diff for this task.
// compare=original returns the diff from the session's first snapshot of the
// file to the new snapshot produced by this change.
func (h *Handler) GetFileChangeDiff(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}
	fileChangeID := chi.URLParam(r, "fileChangeId")
	fileChangeUUID, ok := parseUUIDOrBadRequest(w, fileChangeID, "file_change_id")
	if !ok {
		return
	}

	fc, err := h.Queries.GetFileChangeByID(r.Context(), fileChangeUUID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "file change not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load file change")
		return
	}
	if uuidToString(fc.ChatSessionID) != uuidToString(sessionUUID) {
		writeError(w, http.StatusNotFound, "file change not found")
		return
	}

	compare := r.URL.Query().Get("compare")
	if compare == "" || compare == "incremental" {
		writeJSON(w, http.StatusOK, map[string]any{
			"compare_mode":  "incremental",
			"diff_content":  fc.DiffContent,
			"is_binary":     fc.IsBinary,
			"is_truncated":  fc.IsTruncated,
			"lines_added":   fc.LinesAdded,
			"lines_removed": fc.LinesRemoved,
		})
		return
	}
	if compare != "original" {
		writeError(w, http.StatusBadRequest, "compare must be incremental or original")
		return
	}

	if fc.IsBinary {
		writeJSON(w, http.StatusOK, map[string]any{
			"compare_mode": "original",
			"diff_content": "",
			"is_binary":    true,
		})
		return
	}
	if !fc.NewSnapshotID.Valid {
		writeError(w, http.StatusBadRequest, "file change has no new snapshot")
		return
	}

	first, err := h.Queries.GetFirstFileSnapshotForPath(r.Context(), db.GetFirstFileSnapshotForPathParams{
		ChatSessionID: sessionUUID,
		FilePath:      fc.FilePath,
	})
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "original snapshot not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load original snapshot")
		return
	}
	toSnap, err := h.Queries.GetFileSnapshotByID(r.Context(), fc.NewSnapshotID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "new snapshot not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load new snapshot")
		return
	}

	fromContent := ""
	if fc.ChangeType != "create" && fc.OldSnapshotID.Valid {
		if first.Content.Valid {
			fromContent = first.Content.String
		}
	}
	toContent := ""
	if toSnap.Content.Valid {
		toContent = toSnap.Content.String
	}
	diffContent := generateUnifiedDiff(first.FilePath, toSnap.FilePath, fromContent, toContent)
	added, removed := countUnifiedDiffLines(diffContent)

	writeJSON(w, http.StatusOK, map[string]any{
		"compare_mode":  "original",
		"diff_content":  diffContent,
		"is_binary":     false,
		"is_truncated":  first.IsTruncated || toSnap.IsTruncated,
		"lines_added":   added,
		"lines_removed": removed,
		"from_snapshot_id": uuidToString(first.ID),
		"to_snapshot_id":   uuidToString(toSnap.ID),
	})
}

func countUnifiedDiffLines(diff string) (added, removed int32) {
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			removed++
		}
	}
	return
}

// ListChangedFiles handles GET /api/chat/sessions/{sessionId}/changed-files
func (h *Handler) ListChangedFiles(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}

	files, err := h.Queries.ListChangedFilesWithLatestSnapshot(r.Context(), sessionUUID)
	if err != nil {
		slog.Error("list changed files failed", "session_id", sessionID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list changed files")
		return
	}
	writeJSON(w, http.StatusOK, files)
}

// ListFileHistory handles GET /api/chat/sessions/{sessionId}/files/history?path=...
func (h *Handler) ListFileHistory(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}

	filePath := r.URL.Query().Get("path")
	if filePath == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if !validateFilePath(filePath) {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	snapshots, err := h.Queries.ListFileSnapshotsByPath(r.Context(), db.ListFileSnapshotsByPathParams{
		ChatSessionID: sessionUUID,
		FilePath:      filePath,
	})
	if err != nil {
		slog.Error("list file history failed", "session_id", sessionID, "file_path", filePath, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list file history")
		return
	}
	writeJSON(w, http.StatusOK, dedupeFileHistorySnapshots(snapshots))
}

// GetFileSnapshot handles GET /api/chat/sessions/{sessionId}/file-snapshots/{snapshotId}
func (h *Handler) GetFileSnapshot(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}
	snapshotID := chi.URLParam(r, "snapshotId")
	snapshotUUID, ok := parseUUIDOrBadRequest(w, snapshotID, "snapshot_id")
	if !ok {
		return
	}

	snap, err := h.Queries.GetFileSnapshotByID(r.Context(), snapshotUUID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "snapshot not found")
			return
		}
		slog.Error("get file snapshot failed", "snapshot_id", snapshotID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to get snapshot")
		return
	}

	// Tenant guard: snapshot must belong to the requested session.
	if uuidToString(snap.ChatSessionID) != uuidToString(sessionUUID) {
		writeError(w, http.StatusNotFound, "snapshot not found")
		return
	}

	writeJSON(w, http.StatusOK, snap)
}

// GetFileDiff handles GET /api/chat/sessions/{sessionId}/files/diff?from=...&to=...
func (h *Handler) GetFileDiff(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}

	fromID := r.URL.Query().Get("from")
	toID := r.URL.Query().Get("to")
	if fromID == "" || toID == "" {
		writeError(w, http.StatusBadRequest, "from and to are required")
		return
	}

	fromUUID, ok := parseUUIDOrBadRequest(w, fromID, "from")
	if !ok {
		return
	}
	toUUID, ok := parseUUIDOrBadRequest(w, toID, "to")
	if !ok {
		return
	}

	from, err := h.Queries.GetFileSnapshotByID(r.Context(), fromUUID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "from snapshot not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load from snapshot")
		return
	}
	to, err := h.Queries.GetFileSnapshotByID(r.Context(), toUUID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "to snapshot not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load to snapshot")
		return
	}

	// Tenant guard.
	sessionStr := uuidToString(sessionUUID)
	if uuidToString(from.ChatSessionID) != sessionStr || uuidToString(to.ChatSessionID) != sessionStr {
		writeError(w, http.StatusNotFound, "snapshot not found")
		return
	}

	if from.IsBinary || to.IsBinary {
		writeJSON(w, http.StatusOK, map[string]any{
			"diff_content": "",
			"is_binary":    true,
		})
		return
	}

	fromContent := ""
	if from.Content.Valid {
		fromContent = from.Content.String
	}
	toContent := ""
	if to.Content.Valid {
		toContent = to.Content.String
	}

	diffContent := generateUnifiedDiff(from.FilePath, to.FilePath, fromContent, toContent)

	writeJSON(w, http.StatusOK, map[string]any{
		"diff_content": diffContent,
		"is_binary":    false,
		"from_path":    from.FilePath,
		"to_path":      to.FilePath,
	})
}

// UpdateFileChangeReview handles PATCH /api/chat/sessions/{sessionId}/file-changes/{fileChangeId}/review
func (h *Handler) UpdateFileChangeReview(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "sessionId")
	sessionUUID, ok := parseUUIDOrBadRequest(w, sessionID, "session_id")
	if !ok {
		return
	}
	fileChangeID := chi.URLParam(r, "fileChangeId")
	fileChangeUUID, ok := parseUUIDOrBadRequest(w, fileChangeID, "file_change_id")
	if !ok {
		return
	}

	var body struct {
		ReviewStatus string `json:"review_status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.ReviewStatus == "" {
		writeError(w, http.StatusBadRequest, "review_status is required")
		return
	}
	switch body.ReviewStatus {
	case "pending", "accepted", "rejected":
	default:
		writeError(w, http.StatusBadRequest, "review_status must be pending, accepted, or rejected")
		return
	}

	// Load and tenant-guard the file change.
	fc, err := h.Queries.GetFileChangeByID(r.Context(), fileChangeUUID)
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "file change not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load file change")
		return
	}
	if uuidToString(fc.ChatSessionID) != uuidToString(sessionUUID) {
		writeError(w, http.StatusNotFound, "file change not found")
		return
	}

	updated, err := h.Queries.UpdateFileChangeReviewStatus(r.Context(), db.UpdateFileChangeReviewStatusParams{
		ID:           fileChangeUUID,
		ReviewStatus: body.ReviewStatus,
	})
	if err != nil {
		slog.Error("update file change review status failed", "file_change_id", fileChangeID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update review status")
		return
	}

	workspaceID := ctxWorkspaceID(r.Context())
	h.publishChat(
		protocol.EventFileChangeReviewUpdated,
		workspaceID,
		"member",
		userID,
		sessionID,
		protocol.FileChangeReviewUpdatedPayload{
			ChatSessionID: sessionID,
			FileChangeID:  fileChangeID,
			ReviewStatus:  body.ReviewStatus,
		},
	)

	if body.ReviewStatus == "rejected" {
		var revert *protocol.FileChangeRevertPayload
		if payload, ok := h.buildFileChangeRevertPayload(r.Context(), fc); ok {
			revert = &payload
			h.notifyFileChangeRevert(r.Context(), fc, payload)
		}
		writeJSON(w, http.StatusOK, fileChangeReviewResponse{
			FileChange: updated,
			Revert:     revert,
		})
		return
	}

	writeJSON(w, http.StatusOK, updated)
}

type fileChangeReviewResponse struct {
	db.FileChange
	Revert *protocol.FileChangeRevertPayload `json:"revert,omitempty"`
}

func (h *Handler) buildFileChangeRevertPayload(ctx context.Context, fc db.FileChange) (protocol.FileChangeRevertPayload, bool) {
	task, err := h.Queries.GetAgentTask(ctx, fc.TaskID)
	if err != nil {
		slog.Warn("file change revert skipped: task lookup failed",
			"task_id", uuidToString(fc.TaskID),
			"file_change_id", uuidToString(fc.ID),
			"error", err,
		)
		return protocol.FileChangeRevertPayload{}, false
	}

	cs, err := h.Queries.GetChangeSetByID(ctx, fc.ChangeSetID)
	if err != nil {
		slog.Warn("file change revert skipped: change_set lookup failed",
			"change_set_id", uuidToString(fc.ChangeSetID),
			"file_change_id", uuidToString(fc.ID),
			"error", err,
		)
		return protocol.FileChangeRevertPayload{}, false
	}

	worktreePath := ""
	if cs.WorktreePath.Valid {
		worktreePath = cs.WorktreePath.String
	}
	if worktreePath == "" && task.WorkDir.Valid {
		worktreePath = task.WorkDir.String
	}
	if worktreePath == "" {
		slog.Warn("file change revert skipped: no worktree path",
			"file_change_id", uuidToString(fc.ID),
		)
		return protocol.FileChangeRevertPayload{}, false
	}

	baseSHA := ""
	if cs.BaseSha.Valid {
		baseSHA = cs.BaseSha.String
	}

	oldPath := ""
	if fc.OldPath.Valid {
		oldPath = fc.OldPath.String
	}

	payload := protocol.FileChangeRevertPayload{
		FileChangeID: uuidToString(fc.ID),
		WorktreePath: worktreePath,
		BaseSHA:      baseSHA,
		ChangeType:   fc.ChangeType,
		FilePath:     fc.FilePath,
		OldPath:      oldPath,
		IsBinary:     fc.IsBinary,
		IsTruncated:  fc.IsTruncated,
	}

	if fc.OldSnapshotID.Valid {
		snap, err := h.Queries.GetFileSnapshotByID(ctx, fc.OldSnapshotID)
		if err != nil {
			slog.Warn("file change revert: old snapshot lookup failed",
				"file_change_id", uuidToString(fc.ID),
				"snapshot_id", uuidToString(fc.OldSnapshotID),
				"error", err,
			)
		} else if snap.Content.Valid {
			payload.OldContent = snap.Content.String
			payload.HasOldContent = true
		}
	}

	return payload, true
}

func (h *Handler) notifyFileChangeRevert(ctx context.Context, fc db.FileChange, payload protocol.FileChangeRevertPayload) {
	if h.DaemonHub == nil {
		return
	}

	task, err := h.Queries.GetAgentTask(ctx, fc.TaskID)
	if err != nil {
		return
	}
	runtimeID := uuidToString(task.RuntimeID)
	if runtimeID == "" {
		slog.Warn("file change revert skipped: task has no runtime_id",
			"task_id", uuidToString(fc.TaskID),
			"file_change_id", uuidToString(fc.ID),
		)
		return
	}

	h.DaemonHub.NotifyFileChangeRevert(runtimeID, payload)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func sha256hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

// generateUnifiedDiff produces a unified diff between oldContent and newContent.
func generateUnifiedDiff(oldPath, newPath, oldContent, newContent string) string {
	return unifieddiff.Generate(oldPath, newPath, oldContent, newContent)
}

// dedupeFileHistorySnapshots removes consecutive snapshots with identical
// content (legacy rows stored both pre- and post-change snapshots per task)
// and renumbers versions 1..n for the history timeline UI.
func dedupeFileHistorySnapshots(snaps []db.FileSnapshot) []db.FileSnapshot {
	if len(snaps) == 0 {
		return snaps
	}
	out := make([]db.FileSnapshot, 0, len(snaps))
	var lastHash string
	for _, s := range snaps {
		if len(out) > 0 && s.ContentSha256 == lastHash {
			continue
		}
		out = append(out, s)
		lastHash = s.ContentSha256
	}
	for i := range out {
		out[i].VersionNumber = int32(i + 1)
	}
	return out
}
