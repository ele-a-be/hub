package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	maxAttachmentBytes        = 10 << 20
	maxAttachmentsPerMessage  = 5
	maxAttachmentsTotalBytes  = 25 << 20
	pendingUploadTTL          = 24 * time.Hour
	attachmentUploadLimit     = maxAttachmentsTotalBytes + (2 << 20)
	attachmentUploadReadLimit = 2 * time.Minute
	attachmentPromptTimeout   = 2 * time.Minute
)

var (
	attachmentIDPattern = regexp.MustCompile(`^att_[A-Za-z0-9_-]{6,64}$`)
	attachmentTaskID    = regexp.MustCompile(`^tsk_[A-Za-z0-9_-]{2,80}$`)
)

type pendingUploadRecord struct {
	TaskAttachment
	CreatedAt time.Time `json:"created_at"`
}

type pendingAttachment struct {
	TaskAttachment
	Path string
}

type attachmentStore struct {
	uploadsDir string
	tasksDir   string
}

func newAttachmentStore(dataDir string) (*attachmentStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("attachment storage directory is not configured")
	}
	store := &attachmentStore{
		uploadsDir: filepath.Join(dataDir, "uploads"),
		tasksDir:   filepath.Join(dataDir, "attachments"),
	}
	if err := os.MkdirAll(store.uploadsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create uploads dir: %w", err)
	}
	if err := os.MkdirAll(store.tasksDir, 0o700); err != nil {
		return nil, fmt.Errorf("create attachments dir: %w", err)
	}
	return store, nil
}

func (s *attachmentStore) pendingDataPath(id string) string {
	return filepath.Join(s.uploadsDir, id)
}

func (s *attachmentStore) pendingRecordPath(id string) string {
	return filepath.Join(s.uploadsDir, id+".json")
}

func (s *attachmentStore) taskDir(taskID string) string {
	return filepath.Join(s.tasksDir, taskID)
}

func (s *attachmentStore) taskDataPath(taskID, id string) string {
	return filepath.Join(s.taskDir(taskID), id)
}

func (s *attachmentStore) writePendingRecord(record pendingUploadRecord) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	path := s.pendingRecordPath(record.ID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(path, 0o600)
}

func (s *attachmentStore) readPendingRecord(id string) (pendingUploadRecord, error) {
	var record pendingUploadRecord
	raw, err := os.ReadFile(s.pendingRecordPath(id))
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return record, err
	}
	if record.ID != id || record.Name == "" || record.Mime == "" || record.Size < 0 {
		return pendingUploadRecord{}, errors.New("invalid attachment metadata")
	}
	return record, nil
}

func (s *attachmentStore) removePendingRecord(id string) {
	_ = os.Remove(s.pendingRecordPath(id))
}

func (s *attachmentStore) removePending(id string) {
	_ = os.Remove(s.pendingDataPath(id))
	s.removePendingRecord(id)
}

func (s *attachmentStore) deleteTaskAttachments(taskID string, ids []string) {
	for _, id := range ids {
		if !attachmentIDPattern.MatchString(id) {
			continue
		}
		_ = os.Remove(s.taskDataPath(taskID, id))
	}
	_ = os.Remove(s.taskDir(taskID))
}

func (s *attachmentStore) deleteTask(taskID string) {
	if !attachmentTaskID.MatchString(taskID) {
		return
	}
	_ = os.RemoveAll(s.taskDir(taskID))
}

func attachmentIDExists(id string) bool {
	return attachmentIDPattern.MatchString(id)
}

func (s *attachmentStore) resolveUploads(ids []string) ([]pendingAttachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > maxAttachmentsPerMessage {
		return nil, fmt.Errorf("too many attachments (max %d)", maxAttachmentsPerMessage)
	}
	seen := make(map[string]bool, len(ids))
	out := make([]pendingAttachment, 0, len(ids))
	var total int64
	now := time.Now().UTC()
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if !attachmentIDExists(id) {
			return nil, errors.New("invalid attachment id")
		}
		if seen[id] {
			return nil, errors.New("duplicate attachment id")
		}
		seen[id] = true
		record, err := s.readPendingRecord(id)
		if err != nil {
			return nil, errors.New("attachment upload not found or expired")
		}
		if now.Sub(record.CreatedAt) > pendingUploadTTL {
			return nil, errors.New("attachment upload has expired")
		}
		path := s.pendingDataPath(id)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return nil, errors.New("attachment upload not found or expired")
		}
		if info.Size() > maxAttachmentBytes {
			return nil, fmt.Errorf("attachment %s exceeds %d MB", record.Name, maxAttachmentBytes>>20)
		}
		if record.Size != info.Size() {
			record.Size = info.Size()
		}
		total += info.Size()
		if total > maxAttachmentsTotalBytes {
			return nil, fmt.Errorf("attachments exceed %d MB in total", maxAttachmentsTotalBytes>>20)
		}
		out = append(out, pendingAttachment{TaskAttachment: record.TaskAttachment, Path: path})
	}
	return out, nil
}

// claimUploads moves previously uploaded files into task storage and returns
// their metadata. It is safe to call with an empty id list.
func (s *attachmentStore) claimUploads(taskID string, ids []string) ([]TaskAttachment, error) {
	if !attachmentTaskID.MatchString(taskID) {
		return nil, errors.New("invalid task id")
	}
	pending, err := s.resolveUploads(ids)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return nil, nil
	}
	dir := s.taskDir(taskID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	claimed := make([]TaskAttachment, 0, len(pending))
	for _, item := range pending {
		dest := s.taskDataPath(taskID, item.ID)
		if err := os.Rename(item.Path, dest); err != nil {
			for _, previous := range claimed {
				_ = os.Rename(s.taskDataPath(taskID, previous.ID), s.pendingDataPath(previous.ID))
			}
			_ = os.Remove(dir)
			return nil, errors.New("unable to claim attachment upload")
		}
		claimed = append(claimed, item.TaskAttachment)
	}
	for _, item := range pending {
		s.removePendingRecord(item.ID)
	}
	return claimed, nil
}

func (s *attachmentStore) promptFilesForTask(taskID string, attachments []TaskAttachment) ([]map[string]any, error) {
	if len(attachments) == 0 {
		return nil, nil
	}
	if len(attachments) > maxAttachmentsPerMessage {
		return nil, fmt.Errorf("too many attachments (max %d)", maxAttachmentsPerMessage)
	}
	var total int64
	for _, attachment := range attachments {
		if !attachmentIDExists(attachment.ID) {
			return nil, errors.New("invalid attachment id")
		}
		info, err := os.Stat(s.taskDataPath(taskID, attachment.ID))
		if err != nil || info.IsDir() {
			return nil, errors.New("attachment not found")
		}
		if info.Size() > maxAttachmentBytes {
			return nil, fmt.Errorf("attachment %s exceeds %d MB", attachment.Name, maxAttachmentBytes>>20)
		}
		total += info.Size()
		if total > maxAttachmentsTotalBytes {
			return nil, fmt.Errorf("attachments exceed %d MB in total", maxAttachmentsTotalBytes>>20)
		}
	}
	files := make([]map[string]any, 0, len(attachments))
	for _, attachment := range attachments {
		data, err := os.ReadFile(s.taskDataPath(taskID, attachment.ID))
		if err != nil {
			return nil, errors.New("attachment not found")
		}
		if len(data) > maxAttachmentBytes {
			return nil, fmt.Errorf("attachment %s exceeds %d MB", attachment.Name, maxAttachmentBytes>>20)
		}
		mimeType := attachment.Mime
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		files = append(files, map[string]any{
			"uri":  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
			"name": attachment.Name,
		})
	}
	return files, nil
}

func (s *attachmentStore) cleanupStale(now time.Time) error {
	entries, err := os.ReadDir(s.uploadsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".json") {
			id := strings.TrimSuffix(name, ".json")
			if !attachmentIDExists(id) {
				continue
			}
			seen[id] = true
			record, err := s.readPendingRecord(id)
			if err != nil || now.Sub(record.CreatedAt) > pendingUploadTTL {
				s.removePending(id)
			}
			continue
		}
		if attachmentIDExists(name) {
			seen[name] = true
			info, err := entry.Info()
			if err != nil || now.Sub(info.ModTime()) > pendingUploadTTL {
				s.removePending(name)
			}
		}
	}
	// Remove data files whose metadata file is gone and that are old enough.
	for id := range seen {
		if _, err := os.Stat(s.pendingRecordPath(id)); errors.Is(err, os.ErrNotExist) {
			if info, statErr := os.Stat(s.pendingDataPath(id)); statErr == nil && now.Sub(info.ModTime()) > pendingUploadTTL {
				s.removePending(id)
			}
		}
	}
	return nil
}

func (s *attachmentStore) cleanupOrphans(activeTaskIDs map[string]bool) error {
	entries, err := os.ReadDir(s.tasksDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if !activeTaskIDs[entry.Name()] {
			_ = os.RemoveAll(filepath.Join(s.tasksDir, entry.Name()))
		}
	}
	return nil
}

func sanitizeAttachmentName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.TrimSpace(name)
	var builder strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			continue
		}
		builder.WriteRune(r)
	}
	name = strings.TrimSpace(builder.String())
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	runes := []rune(name)
	if len(runes) > 180 {
		ext := filepath.Ext(name)
		extRunes := []rune(ext)
		if len(extRunes) > 20 {
			ext = ""
			extRunes = nil
		}
		limit := 180 - len(extRunes)
		name = string(runes[:limit]) + ext
	}
	return name
}

func normalizeMediaType(value string) string {
	value = strings.TrimSpace(value)
	if parsed, _, err := mime.ParseMediaType(value); err == nil {
		return strings.ToLower(parsed)
	}
	if index := strings.Index(value, ";"); index >= 0 {
		value = value[:index]
	}
	return strings.ToLower(strings.TrimSpace(value))
}

func detectAttachmentMime(head []byte, clientType string) string {
	detected := normalizeMediaType(http.DetectContentType(head))
	if detected == "" || detected == "application/octet-stream" {
		if candidate := normalizeMediaType(clientType); candidate != "" && candidate != "application/octet-stream" {
			return candidate
		}
	}
	if detected == "" {
		return "application/octet-stream"
	}
	return detected
}

func safeImageMime(mimeType string) bool {
	switch strings.ToLower(mimeType) {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func attachmentKind(mimeType string) string {
	if safeImageMime(mimeType) {
		return "image"
	}
	return "file"
}

func validateAttachmentImage(mimeType, path string) error {
	switch strings.ToLower(mimeType) {
	case "image/png", "image/jpeg", "image/gif":
		file, err := os.Open(path)
		if err != nil {
			return errors.New("invalid image file")
		}
		defer file.Close()
		if _, _, err := image.DecodeConfig(file); err != nil {
			return errors.New("invalid image file")
		}
	case "image/webp":
		file, err := os.Open(path)
		if err != nil {
			return errors.New("invalid image file")
		}
		defer file.Close()
		header := make([]byte, 12)
		if _, err := io.ReadFull(file, header); err != nil {
			return errors.New("invalid image file")
		}
		if string(header[:4]) != "RIFF" || string(header[8:12]) != "WEBP" {
			return errors.New("invalid image file")
		}
	}
	return nil
}

func (m *TaskManager) attachmentStore() (*attachmentStore, error) {
	if m.attachments == nil {
		return nil, errors.New("attachment storage is not configured")
	}
	return m.attachments, nil
}

func (m *TaskManager) handleUploadAttachments(w http.ResponseWriter, r *http.Request) {
	store, err := m.attachmentStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "attachment storage is not configured")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "multipart/form-data" {
		writeError(w, http.StatusBadRequest, "multipart/form-data upload is required")
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(attachmentUploadReadLimit))
	_ = controller.SetWriteDeadline(time.Now().Add(attachmentUploadReadLimit))
	r.Body = http.MaxBytesReader(w, r.Body, attachmentUploadLimit)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid upload payload")
		return
	}
	createdIDs := []string{}
	created := []TaskAttachment{}
	cleanup := func() {
		for _, id := range createdIDs {
			store.removePending(id)
		}
	}
	var total int64
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanup()
			writeError(w, http.StatusBadRequest, "invalid upload payload")
			return
		}
		if part.FormName() != "files" {
			_ = part.Close()
			continue
		}
		if part.FileName() == "" {
			_ = part.Close()
			cleanup()
			writeError(w, http.StatusBadRequest, "invalid upload file field")
			return
		}
		if len(created) >= maxAttachmentsPerMessage {
			_ = part.Close()
			cleanup()
			writeError(w, http.StatusBadRequest, fmt.Sprintf("too many attachments (max %d)", maxAttachmentsPerMessage))
			return
		}
		id := "att_" + randomToken(12)
		for {
			if _, err := os.Stat(store.pendingDataPath(id)); errors.Is(err, os.ErrNotExist) {
				break
			}
			id = "att_" + randomToken(12)
		}
		name := sanitizeAttachmentName(part.FileName())
		clientType := part.Header.Get("Content-Type")
		dest := store.pendingDataPath(id)
		file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = part.Close()
			cleanup()
			writeError(w, http.StatusInternalServerError, "unable to store attachment")
			return
		}
		limited := &io.LimitedReader{R: part, N: maxAttachmentBytes + 1}
		written, copyErr := io.Copy(file, limited)
		closeErr := file.Close()
		_ = part.Close()
		if copyErr != nil {
			_ = os.Remove(dest)
			cleanup()
			var maxErr *http.MaxBytesError
			if errors.As(copyErr, &maxErr) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("attachments exceed %d MB in total", maxAttachmentsTotalBytes>>20))
				return
			}
			writeError(w, http.StatusBadRequest, "unable to read attachment upload")
			return
		}
		if closeErr != nil {
			_ = os.Remove(dest)
			cleanup()
			writeError(w, http.StatusInternalServerError, "unable to store attachment")
			return
		}
		if written > maxAttachmentBytes {
			_ = os.Remove(dest)
			cleanup()
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%s exceeds %d MB", name, maxAttachmentBytes>>20))
			return
		}
		total += written
		if total > maxAttachmentsTotalBytes {
			_ = os.Remove(dest)
			cleanup()
			writeError(w, http.StatusBadRequest, fmt.Sprintf("attachments exceed %d MB in total", maxAttachmentsTotalBytes>>20))
			return
		}
		head := make([]byte, 512)
		headFile, err := os.Open(dest)
		if err != nil {
			_ = os.Remove(dest)
			cleanup()
			writeError(w, http.StatusInternalServerError, "unable to store attachment")
			return
		}
		headN, _ := io.ReadFull(headFile, head)
		_ = headFile.Close()
		mimeType := detectAttachmentMime(head[:headN], clientType)
		if safeImageMime(mimeType) {
			if err := validateAttachmentImage(mimeType, dest); err != nil {
				_ = os.Remove(dest)
				cleanup()
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		attachment := TaskAttachment{
			ID:   id,
			Name: name,
			Mime: mimeType,
			Size: written,
			Kind: attachmentKind(mimeType),
		}
		record := pendingUploadRecord{TaskAttachment: attachment, CreatedAt: time.Now().UTC()}
		if err := store.writePendingRecord(record); err != nil {
			_ = os.Remove(dest)
			cleanup()
			writeError(w, http.StatusInternalServerError, "unable to store attachment")
			return
		}
		createdIDs = append(createdIDs, id)
		created = append(created, attachment)
	}
	if len(created) == 0 {
		writeError(w, http.StatusBadRequest, "no files uploaded")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"attachments": created})
}

func taskAttachmentByID(task TaskRecord, id string) (TaskAttachment, bool) {
	for _, attachment := range task.PromptAttachments {
		if attachment.ID == id {
			return attachment, true
		}
	}
	for _, message := range task.Messages {
		for _, attachment := range message.Attachments {
			if attachment.ID == id {
				return attachment, true
			}
		}
	}
	return TaskAttachment{}, false
}

func (m *TaskManager) handleGetTaskAttachment(w http.ResponseWriter, r *http.Request) {
	store, err := m.attachmentStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "attachment storage is not configured")
		return
	}
	taskID := r.PathValue("id")
	task, ok := m.store.GetTask(taskID)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	attachmentID := r.PathValue("attachmentID")
	if !attachmentIDExists(attachmentID) {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}
	attachment, ok := taskAttachmentByID(task, attachmentID)
	if !ok {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}
	path := store.taskDataPath(taskID, attachment.ID)
	file, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}
	disposition := "attachment"
	if attachment.Kind == "image" && safeImageMime(attachment.Mime) && r.URL.Query().Get("download") != "1" {
		disposition = "inline"
	}
	dispositionHeader := mime.FormatMediaType(disposition, map[string]string{"filename": attachment.Name})
	if dispositionHeader == "" {
		dispositionHeader = disposition + "; filename=\"file\""
	}
	w.Header().Set("Content-Type", attachment.Mime)
	w.Header().Set("Content-Disposition", dispositionHeader)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	http.ServeContent(w, r, attachment.Name, info.ModTime(), file)
}
