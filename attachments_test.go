package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type uploadFile struct {
	name        string
	contentType string
	data        []byte
}

func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 1, color.RGBA{G: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func multipartUploadRequest(t *testing.T, files []uploadFile) (*http.Request, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, file := range files {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", `form-data; name="files"; filename="`+strings.ReplaceAll(file.name, `"`, `\"`)+`"`)
		if file.contentType != "" {
			header.Set("Content-Type", file.contentType)
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatalf("create part: %v", err)
		}
		if _, err := part.Write(file.data); err != nil {
			t.Fatalf("write part: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/uploads", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req, writer.FormDataContentType()
}

func uploadViaHandler(t *testing.T, manager *TaskManager, files []uploadFile) (*httptest.ResponseRecorder, []TaskAttachment) {
	t.Helper()
	req, _ := multipartUploadRequest(t, files)
	rec := httptest.NewRecorder()
	manager.handleUploadAttachments(rec, req)
	if rec.Code != http.StatusCreated {
		return rec, nil
	}
	var parsed struct {
		Attachments []TaskAttachment `json:"attachments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	return rec, parsed.Attachments
}

func newAttachmentTestManager(t *testing.T, workers *WorkerManager) (*TaskManager, *Store) {
	t.Helper()
	dataDir := t.TempDir()
	store, err := newStore(dataDir)
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	if err := store.EnsureRepos(defaultManagedRepos("")); err != nil {
		t.Fatalf("EnsureRepos: %v", err)
	}
	attachments, err := newAttachmentStore(dataDir)
	if err != nil {
		t.Fatalf("newAttachmentStore: %v", err)
	}
	if workers == nil {
		workers = routingWorkerManager()
	}
	manager := &TaskManager{
		store:       store,
		workers:     workers,
		cfg:         config{dataDir: dataDir, secretsDir: t.TempDir()},
		attachments: attachments,
		resources:   func() hostResources { return hostResources{AvailableMB: 1500, Load1: 0.1} },
	}
	manager.queuedAlert = manager.notifyQueued
	return manager, store
}

func createTestTask(t *testing.T, manager *TaskManager, store *Store, task TaskRecord) TaskRecord {
	t.Helper()
	now := time.Now().UTC()
	if task.ID == "" {
		task.ID = "tsk_attach"
	}
	if task.Title == "" {
		task.Title = "Attachment task"
	}
	if task.Prompt == "" {
		task.Prompt = "Inspect the attached files"
	}
	if task.Directory == "" {
		task.Directory = workspaceRoot
	}
	if task.Model == "" {
		task.Model = "flash"
	}
	if task.Agent == "" {
		task.Agent = "build"
	}
	if task.Status == "" {
		task.Status = "running"
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	if task.UpdatedAt.IsZero() {
		task.UpdatedAt = now
	}
	if err := store.CreateTask(task); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	return task
}

func TestUploadAttachmentsValidationAndStorage(t *testing.T) {
	manager, _ := newAttachmentTestManager(t, nil)

	rec, attachments := uploadViaHandler(t, manager, []uploadFile{
		{name: "../../evil.txt", contentType: "text/plain", data: []byte("hello world")},
		{name: "pixel.png", contentType: "image/png", data: testPNGBytes(t)},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(attachments) != 2 {
		t.Fatalf("attachments=%+v", attachments)
	}
	text, imageAttachment := attachments[0], attachments[1]
	if text.Name != "evil.txt" || text.Kind != "file" || text.Mime != "text/plain" || text.Size != int64(len("hello world")) {
		t.Fatalf("unexpected text attachment: %+v", text)
	}
	if imageAttachment.Kind != "image" || imageAttachment.Mime != "image/png" {
		t.Fatalf("unexpected image attachment: %+v", imageAttachment)
	}
	for _, attachment := range attachments {
		if !attachmentIDExists(attachment.ID) {
			t.Fatalf("invalid attachment id %q", attachment.ID)
		}
		if _, err := os.Stat(manager.attachments.pendingDataPath(attachment.ID)); err != nil {
			t.Fatalf("pending file missing: %v", err)
		}
	}

	// Invalid image content is rejected and staged files from the same batch are cleaned.
	rec, _ = uploadViaHandler(t, manager, []uploadFile{{name: "bad.png", contentType: "image/png", data: []byte("\x89PNG\r\n\x1a\nnot-a-real-png")}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid image status=%d body=%s", rec.Code, rec.Body.String())
	}

	// File size limit.
	tooLarge := bytes.Repeat([]byte("a"), maxAttachmentBytes+1)
	rec, _ = uploadViaHandler(t, manager, []uploadFile{{name: "large.txt", data: tooLarge}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized file status=%d body=%s", rec.Code, rec.Body.String())
	}

	// File count limit.
	tooMany := make([]uploadFile, 0, maxAttachmentsPerMessage+1)
	for i := 0; i < maxAttachmentsPerMessage+1; i++ {
		tooMany = append(tooMany, uploadFile{name: "note.txt", data: []byte("note")})
	}
	rec, _ = uploadViaHandler(t, manager, tooMany)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("too many files status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Wrong content type is rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/uploads", strings.NewReader("nope"))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	manager.handleUploadAttachments(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("non-multipart status=%d", rec.Code)
	}
}

func TestResolveUploadsEnforcesTotalLimit(t *testing.T) {
	manager, _ := newAttachmentTestManager(t, nil)
	ids := []string{"att_total0000001", "att_total0000002", "att_total0000003"}
	for _, id := range ids {
		file, err := os.OpenFile(manager.attachments.pendingDataPath(id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatalf("create sparse upload: %v", err)
		}
		if err := file.Truncate(9 << 20); err != nil {
			_ = file.Close()
			t.Fatalf("truncate sparse upload: %v", err)
		}
		_ = file.Close()
		if err := manager.attachments.writePendingRecord(pendingUploadRecord{
			TaskAttachment: TaskAttachment{ID: id, Name: "chunk.bin", Mime: "application/octet-stream", Size: 9 << 20, Kind: "file"},
			CreatedAt:      time.Now().UTC(),
		}); err != nil {
			t.Fatalf("write pending record: %v", err)
		}
	}
	if _, err := manager.attachments.resolveUploads(ids); err == nil || !strings.Contains(err.Error(), "total") {
		t.Fatalf("expected total size error, got %v", err)
	}
}

func TestClaimAttachmentsAndCreateTask(t *testing.T) {
	manager, store := newAttachmentTestManager(t, nil)
	_, uploaded := uploadViaHandler(t, manager, []uploadFile{{name: "note.txt", data: []byte("attached note")}})
	if len(uploaded) != 1 {
		t.Fatalf("uploaded=%+v", uploaded)
	}
	body := `{"title":"With file","prompt":"Inspect this","repo":"generic","agent":"plan","attachments":["` + uploaded[0].ID + `"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
	rec := httptest.NewRecorder()
	manager.handleCreateTask(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", rec.Code, rec.Body.String())
	}
	var parsed struct {
		Task TaskRecord `json:"task"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	task := parsed.Task
	if len(task.PromptAttachments) != 1 || task.PromptAttachments[0].ID != uploaded[0].ID {
		t.Fatalf("prompt attachments=%+v", task.PromptAttachments)
	}
	stored, ok := store.GetTask(task.ID)
	if !ok || len(stored.PromptAttachments) != 1 {
		t.Fatalf("stored task=%+v", stored)
	}
	if _, err := os.Stat(manager.attachments.taskDataPath(task.ID, uploaded[0].ID)); err != nil {
		t.Fatalf("claimed attachment missing: %v", err)
	}
	if _, err := os.Stat(manager.attachments.pendingDataPath(uploaded[0].ID)); !os.IsNotExist(err) {
		t.Fatalf("pending file still exists: %v", err)
	}
	// The same upload cannot be claimed twice.
	req = httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(`{"prompt":"Again","repo":"generic","agent":"plan","attachments":["`+uploaded[0].ID+`"]}`))
	rec = httptest.NewRecorder()
	manager.handleCreateTask(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reused upload status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSendMessageWithAttachmentsForwardsFilesAndPersistsMetadata(t *testing.T) {
	var promptPayload map[string]any
	var promptCalls int
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/session/sess1/prompt" {
			promptCalls++
			_ = json.NewDecoder(r.Body).Decode(&promptPayload)
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": "msg_user1", "time": map[string]any{"created": int64(1700000000000)},
			}})
			return
		}
		http.NotFound(w, r)
	})
	manager, store := newAttachmentTestManager(t, workers)
	createTestTask(t, manager, store, TaskRecord{ID: "tsk_send", WorkerID: "test-worker", SessionID: "sess1", Status: "running"})
	_, uploaded := uploadViaHandler(t, manager, []uploadFile{{name: "note.txt", data: []byte("hello attachment")}})
	if len(uploaded) != 1 {
		t.Fatalf("uploaded=%+v", uploaded)
	}

	// Text is required even with attachments.
	req := httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_send/messages", strings.NewReader(`{"text":"  ","attachments":["`+uploaded[0].ID+`"]}`))
	req.SetPathValue("id", "tsk_send")
	rec := httptest.NewRecorder()
	manager.handleSendMessage(rec, req)
	if rec.Code != http.StatusBadRequest || promptCalls != 0 {
		t.Fatalf("empty text status=%d calls=%d", rec.Code, promptCalls)
	}
	if _, err := os.Stat(manager.attachments.pendingDataPath(uploaded[0].ID)); err != nil {
		t.Fatalf("upload should remain pending after validation error: %v", err)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_send/messages", strings.NewReader(`{"text":"Check attached","attachments":["`+uploaded[0].ID+`"]}`))
	req.SetPathValue("id", "tsk_send")
	rec = httptest.NewRecorder()
	manager.handleSendMessage(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("send status=%d body=%s", rec.Code, rec.Body.String())
	}
	if promptCalls != 1 {
		t.Fatalf("prompt calls=%d", promptCalls)
	}
	if promptPayload["text"] != "Check attached" {
		t.Fatalf("prompt text=%v", promptPayload["text"])
	}
	files, ok := promptPayload["files"].([]any)
	if !ok || len(files) != 1 {
		t.Fatalf("prompt files=%#v", promptPayload["files"])
	}
	file := files[0].(map[string]any)
	if file["name"] != "note.txt" || file["uri"] != "data:text/plain;base64,aGVsbG8gYXR0YWNobWVudA==" {
		t.Fatalf("unexpected prompt file=%#v", file)
	}
	task, _ := store.GetTask("tsk_send")
	if len(task.Messages) != 1 {
		t.Fatalf("messages=%+v", task.Messages)
	}
	message := task.Messages[0]
	if message.Role != "user" || message.Text != "Check attached" || len(message.Attachments) != 1 || message.Attachments[0].ID != uploaded[0].ID {
		t.Fatalf("stored message=%+v", message)
	}
	if !message.Time.Equal(time.UnixMilli(1700000000000).UTC()) {
		t.Fatalf("message time=%v", message.Time)
	}
	if _, err := os.Stat(manager.attachments.taskDataPath("tsk_send", uploaded[0].ID)); err != nil {
		t.Fatalf("claimed attachment missing: %v", err)
	}

	// The attachment endpoint serves the stored bytes with safe headers.
	getReq := httptest.NewRequest(http.MethodGet, "/api/tasks/tsk_send/attachments/"+uploaded[0].ID, nil)
	getReq.SetPathValue("id", "tsk_send")
	getReq.SetPathValue("attachmentID", uploaded[0].ID)
	getRec := httptest.NewRecorder()
	manager.handleGetTaskAttachment(getRec, getReq)
	if getRec.Code != http.StatusOK || getRec.Body.String() != "hello attachment" {
		t.Fatalf("attachment get status=%d body=%q", getRec.Code, getRec.Body.String())
	}
	if got := getRec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Fatalf("content-disposition=%q", got)
	}
	if getRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff header missing")
	}

	// Raster images are served inline unless an explicit download is requested.
	_, imageUpload := uploadViaHandler(t, manager, []uploadFile{{name: "shot.png", contentType: "image/png", data: testPNGBytes(t)}})
	imageReq := httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_send/messages", strings.NewReader(`{"text":"See image","attachments":["`+imageUpload[0].ID+`"]}`))
	imageReq.SetPathValue("id", "tsk_send")
	imageRec := httptest.NewRecorder()
	manager.handleSendMessage(imageRec, imageReq)
	if imageRec.Code != http.StatusOK {
		t.Fatalf("image message status=%d body=%s", imageRec.Code, imageRec.Body.String())
	}
	inlineReq := httptest.NewRequest(http.MethodGet, "/api/tasks/tsk_send/attachments/"+imageUpload[0].ID, nil)
	inlineReq.SetPathValue("id", "tsk_send")
	inlineReq.SetPathValue("attachmentID", imageUpload[0].ID)
	inlineRec := httptest.NewRecorder()
	manager.handleGetTaskAttachment(inlineRec, inlineReq)
	if inlineRec.Code != http.StatusOK || inlineRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("inline image status=%d content-type=%q", inlineRec.Code, inlineRec.Header().Get("Content-Type"))
	}
	if got := inlineRec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline;") {
		t.Fatalf("inline content-disposition=%q", got)
	}
	downloadReq := httptest.NewRequest(http.MethodGet, "/api/tasks/tsk_send/attachments/"+imageUpload[0].ID+"?download=1", nil)
	downloadReq.SetPathValue("id", "tsk_send")
	downloadReq.SetPathValue("attachmentID", imageUpload[0].ID)
	downloadRec := httptest.NewRecorder()
	manager.handleGetTaskAttachment(downloadRec, downloadReq)
	if got := downloadRec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Fatalf("download content-disposition=%q", got)
	}

	// Attachments not linked to a task are not served.
	otherReq := httptest.NewRequest(http.MethodGet, "/api/tasks/tsk_send/attachments/att_doesnotexist", nil)
	otherReq.SetPathValue("id", "tsk_send")
	otherReq.SetPathValue("attachmentID", "att_doesnotexist")
	otherRec := httptest.NewRecorder()
	manager.handleGetTaskAttachment(otherRec, otherReq)
	if otherRec.Code != http.StatusNotFound {
		t.Fatalf("unknown attachment status=%d", otherRec.Code)
	}
}

func TestSendMessageAttachmentFailureCleansClaimedFiles(t *testing.T) {
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/session/sess1/prompt" {
			http.Error(w, "nope", http.StatusBadRequest)
			return
		}
		http.NotFound(w, r)
	})
	manager, store := newAttachmentTestManager(t, workers)
	createTestTask(t, manager, store, TaskRecord{ID: "tsk_fail", WorkerID: "test-worker", SessionID: "sess1", Status: "running"})
	_, uploaded := uploadViaHandler(t, manager, []uploadFile{{name: "note.txt", data: []byte("hello")}})
	req := httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_fail/messages", strings.NewReader(`{"text":"Check","attachments":["`+uploaded[0].ID+`"]}`))
	req.SetPathValue("id", "tsk_fail")
	rec := httptest.NewRecorder()
	manager.handleSendMessage(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	task, _ := store.GetTask("tsk_fail")
	if len(task.Messages) != 0 || task.Status != "running" {
		t.Fatalf("task mutated after failure: %+v", task)
	}
	if _, err := os.Stat(manager.attachments.taskDataPath("tsk_fail", uploaded[0].ID)); !os.IsNotExist(err) {
		t.Fatalf("claimed file should be removed after failure: %v", err)
	}
}

func TestPollTaskFiltersUserFilesAndPreservesAttachments(t *testing.T) {
	var sawAssistantQuery, sawIdleQuery bool
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/session/sess1/message" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("limit") == "" {
			t.Errorf("message query missing limit: %s", r.URL.RawQuery)
		}
		switch r.URL.Query().Get("type") {
		case "assistant":
			sawAssistantQuery = true
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"id": "a1", "type": "assistant", "content": []map[string]any{{"type": "text", "text": "Working on it."}}, "time": map[string]any{"created": 1500}},
			}})
		case "idle":
			sawIdleQuery = true
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"id": "i1", "type": "idle", "outcome": "succeeded", "time": map[string]any{"created": 2000}},
			}})
		default:
			t.Errorf("unexpected message query: %s", r.URL.RawQuery)
			http.Error(w, "unexpected", http.StatusInternalServerError)
		}
	})
	manager, store := newAttachmentTestManager(t, workers)
	attachments := []TaskAttachment{{ID: "att_abcdef123456", Name: "shot.png", Mime: "image/png", Size: 42, Kind: "image"}}
	userTime := time.UnixMilli(1000).UTC()
	task := createTestTask(t, manager, store, TaskRecord{
		ID: "tsk_poll", WorkerID: "test-worker", SessionID: "sess1", Status: "running",
		Messages: []TaskMessage{{Role: "user", Text: "Look at this", Time: userTime, Attachments: attachments}},
	})
	manager.pollTask(context.Background(), task)
	updated, _ := store.GetTask("tsk_poll")
	if !sawAssistantQuery || !sawIdleQuery {
		t.Fatalf("queries assistant=%v idle=%v", sawAssistantQuery, sawIdleQuery)
	}
	if updated.Status != "completed" || updated.Summary != "Working on it." {
		t.Fatalf("status=%s summary=%q", updated.Status, updated.Summary)
	}
	if len(updated.Messages) != 2 {
		t.Fatalf("messages=%+v", updated.Messages)
	}
	if updated.Messages[0].Role != "user" || len(updated.Messages[0].Attachments) != 1 || updated.Messages[0].Attachments[0].ID != attachments[0].ID {
		t.Fatalf("user attachments lost: %+v", updated.Messages[0])
	}
	if updated.Messages[1].Role != "assistant" || updated.Messages[1].Text != "Working on it." {
		t.Fatalf("assistant message=%+v", updated.Messages[1])
	}
}

func TestPollTaskDoesNotCompleteStaleIdleAfterFollowUp(t *testing.T) {
	idleCreated := int64(2000)
	assistantCreated := int64(1500)
	var idleOutcome = "succeeded"
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/session/sess1/message" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("type") {
		case "assistant":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"id": "a1", "type": "assistant", "content": []map[string]any{{"type": "text", "text": "Old reply"}}, "time": map[string]any{"created": assistantCreated}},
			}})
		case "idle":
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"id": "i1", "type": "idle", "outcome": idleOutcome, "time": map[string]any{"created": idleCreated}},
			}})
		default:
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})
	manager, store := newAttachmentTestManager(t, workers)
	task := createTestTask(t, manager, store, TaskRecord{
		ID: "tsk_follow", WorkerID: "test-worker", SessionID: "sess1", Status: "running", FollowUp: true,
		Messages: []TaskMessage{{Role: "user", Text: "Do more", Time: time.UnixMilli(3000).UTC()}},
	})
	manager.pollTask(context.Background(), task)
	updated, _ := store.GetTask("tsk_follow")
	if updated.Status != "running" {
		t.Fatalf("stale idle should not complete follow-up, status=%s", updated.Status)
	}

	// Once the worker emits a new assistant reply and a new idle marker, the task completes.
	idleCreated = 4000
	assistantCreated = 3500
	manager.pollTask(context.Background(), updated)
	done, _ := store.GetTask("tsk_follow")
	if done.Status != "completed" {
		t.Fatalf("new idle should complete task, status=%s", done.Status)
	}
}

func TestStartTaskSendsInitialAttachmentsAndSeedsUserMessage(t *testing.T) {
	var promptPayload map[string]any
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/shell":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"id": "sh1", "status": "exited", "exit": 0}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/shell/sh1/output":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"output": ""}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/session":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"id": "sess1"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/session/sess1/prompt":
			_ = json.NewDecoder(r.Body).Decode(&promptPayload)
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"id": "msg_initial", "time": map[string]any{"created": int64(123456)},
			}})
		default:
			http.NotFound(w, r)
		}
	})
	manager, store := newAttachmentTestManager(t, workers)
	_, uploaded := uploadViaHandler(t, manager, []uploadFile{{name: "spec.txt", data: []byte("initial file")}})
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(`{"title":"Initial attachment","prompt":"Use the file","repo":"generic","agent":"plan","attachments":["`+uploaded[0].ID+`"]}`))
	rec := httptest.NewRecorder()
	manager.handleCreateTask(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var parsed struct {
		Task TaskRecord `json:"task"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	task, _ := store.GetTask(parsed.Task.ID)
	manager.startTask(context.Background(), task, "test-worker")
	files, ok := promptPayload["files"].([]any)
	if !ok || len(files) != 1 {
		t.Fatalf("start prompt files=%#v", promptPayload["files"])
	}
	file := files[0].(map[string]any)
	if file["name"] != "spec.txt" || !strings.HasPrefix(file["uri"].(string), "data:text/plain;base64,") {
		t.Fatalf("unexpected start prompt file=%#v", file)
	}
	updated, _ := store.GetTask(task.ID)
	if len(updated.Messages) != 1 || updated.Messages[0].Role != "user" || updated.Messages[0].Text != "Use the file" || len(updated.Messages[0].Attachments) != 1 {
		t.Fatalf("seeded messages=%+v", updated.Messages)
	}
	if !updated.Messages[0].Time.Equal(time.UnixMilli(123456).UTC()) {
		t.Fatalf("seeded message time=%v", updated.Messages[0].Time)
	}
}

func TestAttachmentCleanupRemovesStaleUploadsAndOrphans(t *testing.T) {
	manager, store := newAttachmentTestManager(t, nil)
	_, uploaded := uploadViaHandler(t, manager, []uploadFile{{name: "old.txt", data: []byte("old")}})
	if len(uploaded) != 1 {
		t.Fatalf("uploaded=%+v", uploaded)
	}
	record, err := manager.attachments.readPendingRecord(uploaded[0].ID)
	if err != nil {
		t.Fatalf("read pending: %v", err)
	}
	record.CreatedAt = time.Now().UTC().Add(-25 * time.Hour)
	if err := manager.attachments.writePendingRecord(record); err != nil {
		t.Fatalf("write pending: %v", err)
	}
	if err := manager.attachments.cleanupStale(time.Now().UTC()); err != nil {
		t.Fatalf("cleanupStale: %v", err)
	}
	if _, err := os.Stat(manager.attachments.pendingDataPath(uploaded[0].ID)); !os.IsNotExist(err) {
		t.Fatalf("stale pending file should be removed: %v", err)
	}

	// Orphan task directory is removed while a known task directory is kept.
	orphanDir := manager.attachments.taskDir("tsk_orphan")
	if err := os.MkdirAll(orphanDir, 0o700); err != nil {
		t.Fatalf("mkdir orphan: %v", err)
	}
	if err := os.WriteFile(filepath.Join(orphanDir, "att_orphan123"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write orphan: %v", err)
	}
	createTestTask(t, manager, store, TaskRecord{ID: "tsk_keep", Status: "completed"})
	keepDir := manager.attachments.taskDir("tsk_keep")
	if err := os.MkdirAll(keepDir, 0o700); err != nil {
		t.Fatalf("mkdir keep: %v", err)
	}
	manager.cleanupAttachments()
	if _, err := os.Stat(orphanDir); !os.IsNotExist(err) {
		t.Fatalf("orphan dir should be removed: %v", err)
	}
	if _, err := os.Stat(keepDir); err != nil {
		t.Fatalf("known task dir should stay: %v", err)
	}
}

var _ io.Reader = (*bytes.Buffer)(nil)
