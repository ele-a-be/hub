package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

type TaskManager struct {
	store   *Store
	workers *WorkerManager
	pushes  *pushService
	github  *githubAppService
	cfg     config

	attachments   *attachmentStore
	resources     func() hostResources
	queuedAlert   func(TaskRecord)
	systemDeploys *SystemDeployManager
}

type taskRequest struct {
	Title       string   `json:"title"`
	Prompt      string   `json:"prompt"`
	Repo        string   `json:"repo"`
	Directory   string   `json:"directory"`
	Model       string   `json:"model"`
	Agent       string   `json:"agent"`
	WorkerClass string   `json:"worker_class"`
	FromPlanID  string   `json:"from_plan_id"`
	Attachments []string `json:"attachments"`
}

type openCodeMessage struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Text    string `json:"text"`
	Outcome string `json:"outcome"`
	Error   any    `json:"error"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Time struct {
		Created int64 `json:"created"`
	} `json:"time"`
}

func newTaskManager(store *Store, workers *WorkerManager, pushes *pushService, github *githubAppService, cfg config) *TaskManager {
	manager := &TaskManager{
		store:     store,
		workers:   workers,
		pushes:    pushes,
		github:    github,
		cfg:       cfg,
		resources: readHostResources,
	}
	dataDir := cfg.dataDir
	if dataDir == "" && store != nil {
		dataDir = store.DataDir()
	}
	if store, err := newAttachmentStore(dataDir); err == nil {
		manager.attachments = store
	} else {
		log.Printf("tasks: attachment storage unavailable: %v", err)
	}
	manager.queuedAlert = manager.notifyQueued
	return manager
}

func (m *TaskManager) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/repos", auth.RequireAuth(m.handleListRepos))
	mux.HandleFunc("POST /api/repos", auth.RequireAuth(m.handleCreateRepo))
	mux.HandleFunc("GET /api/workers", auth.RequireAuth(m.handleWorkers))
	mux.HandleFunc("GET /api/tasks", auth.RequireAuth(m.handleListTasks))
	mux.HandleFunc("POST /api/tasks", auth.RequireAuth(m.handleCreateTask))
	mux.HandleFunc("POST /api/uploads", auth.RequireAuth(m.handleUploadAttachments))
	mux.HandleFunc("GET /api/tasks/{id}", auth.RequireAuth(m.handleGetTask))
	mux.HandleFunc("GET /api/tasks/{id}/attachments/{attachmentID}", auth.RequireAuth(m.handleGetTaskAttachment))
	mux.HandleFunc("POST /api/tasks/{id}/cancel", auth.RequireAuth(m.handleCancelTask))
	mux.HandleFunc("POST /api/tasks/{id}/messages", auth.RequireAuth(m.handleSendMessage))
	mux.HandleFunc("POST /api/tasks/{id}/retry", auth.RequireAuth(m.handleRetryTask))
	mux.HandleFunc("POST /api/tasks/{id}/permissions/{requestID}", auth.RequireAuth(m.handlePermissionReply))
	mux.HandleFunc("POST /api/tasks/{id}/form/reply", auth.RequireAuth(m.handleFormReply))
	mux.HandleFunc("POST /api/tasks/{id}/form/cancel", auth.RequireAuth(m.handleFormCancel))
}

func (m *TaskManager) Run(ctx context.Context) {
	m.tick(ctx)
	lastCleanup := time.Now()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			m.tick(runCtx)
			cancel()
			if time.Since(lastCleanup) >= time.Hour {
				lastCleanup = time.Now()
				m.cleanupAttachments()
			}
		}
	}
}

func (m *TaskManager) cleanupAttachments() {
	if m.attachments == nil {
		return
	}
	if err := m.attachments.cleanupStale(time.Now().UTC()); err != nil {
		log.Printf("tasks: cleanup stale uploads: %v", err)
	}
	active := map[string]bool{}
	for _, task := range m.store.ListTasks() {
		active[task.ID] = true
	}
	if err := m.attachments.cleanupOrphans(active); err != nil {
		log.Printf("tasks: cleanup orphan attachments: %v", err)
	}
}

func taskActive(status string) bool {
	return status == "running" || status == "waiting"
}

func (m *TaskManager) tick(ctx context.Context) {
	statuses := m.workers.CheckAll(ctx)
	online := map[string]bool{}
	for _, status := range statuses {
		online[status.ID] = status.Online
	}
	tasks := m.store.ListTasks()
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.Before(tasks[j].CreatedAt) })

	busyWorkers := map[string]bool{}
	for _, task := range tasks {
		if !taskActive(task.Status) {
			continue
		}
		if task.WorkerID != "" {
			busyWorkers[task.WorkerID] = true
		}
		if task.WorkerID == "" {
			continue
		}
		workerOnline := online[task.WorkerID]
		needsWorker := task.Stage == "" || task.Stage == "fixing" || task.Stage == "review" || task.Stage == "kb" || task.PendingForm != nil
		switch {
		case task.Stage == "" || task.Stage == "fixing":
			if workerOnline && task.SessionID != "" {
				m.pollTask(ctx, task)
			}
		case task.PendingForm != nil:
			if workerOnline {
				m.pollTask(ctx, task)
			}
		default:
			if needsWorker && !workerOnline {
				continue
			}
			m.pollAutomation(ctx, task)
		}
		if workerOnline && task.Repo != "" && task.StartedAt != nil && (task.LastTokenAt == nil || time.Since(*task.LastTokenAt) > 30*time.Minute) {
			refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			if err := m.refreshTaskToken(refreshCtx, task); err != nil {
				log.Printf("tasks: token refresh %s: %v", task.ID, err)
			}
			cancel()
		}
	}

	resources := m.resources()
	for _, task := range tasks {
		if task.Status != "queued" {
			continue
		}
		workerID := m.pickWorker(task, online, busyWorkers, resources)
		if workerID == "" {
			if task.QueuedNotifiedAt == nil && !m.workerAvailableFor(task, online, resources) {
				now := time.Now().UTC()
				updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
					t.QueuedNotifiedAt = &now
					return nil
				})
				if err != nil {
					log.Printf("tasks: mark queued notification %s: %v", task.ID, err)
					continue
				}
				log.Printf("tasks: %s queued, no eligible worker online", task.ID)
				if m.queuedAlert != nil {
					go m.queuedAlert(updated)
				}
			}
			continue
		}
		busyWorkers[workerID] = true
		m.startTask(ctx, task, workerID)
	}
}

func (m *TaskManager) pickWorker(task TaskRecord, online, busy map[string]bool, resources hostResources) string {
	for _, cfg := range m.workers.configs {
		if online[cfg.ID] && !busy[cfg.ID] && workerEligible(cfg, task, resources) {
			return cfg.ID
		}
	}
	return ""
}

func (m *TaskManager) workerAvailableFor(task TaskRecord, online map[string]bool, resources hostResources) bool {
	for _, cfg := range m.workers.configs {
		if online[cfg.ID] && workerEligible(cfg, task, resources) {
			return true
		}
	}
	return false
}

// modelRef always uses DeepSeek V4.1 Flash with the maximum reasoning variant.
// The OpenCode Go account does not have access to DeepSeek V4 Pro.
func modelRef(_ string) map[string]string {
	return map[string]string{
		"id":         "deepseek-v4.1-flash",
		"providerID": "opencode-go",
		"variant":    "max",
	}
}

type promptResult struct {
	ID      string
	Created time.Time
}

// sendSessionPrompt posts a user prompt to the worker session and includes
// file attachments as data URLs when present.
func (m *TaskManager) sendSessionPrompt(ctx context.Context, workerID, sessionID, text string, files []map[string]any) (promptResult, error) {
	payload := map[string]any{"text": text}
	if len(files) > 0 {
		payload["files"] = files
		// Attachments can be several megabytes of base64; do not let the
		// periodic 25s task tick deadline abort the upload to the worker.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), attachmentPromptTimeout)
		defer cancel()
	}
	raw, err := m.workers.requestLong(ctx, workerID, http.MethodPost, "/api/session/"+sessionID+"/prompt", payload)
	if err != nil {
		return promptResult{}, err
	}
	var response struct {
		Data struct {
			ID   string `json:"id"`
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &response)
	result := promptResult{ID: response.Data.ID}
	if response.Data.Time.Created > 0 {
		result.Created = time.UnixMilli(response.Data.Time.Created).UTC()
	}
	return result, nil
}

func (m *TaskManager) startTask(ctx context.Context, task TaskRecord, workerID string) {
	log.Printf("tasks: starting %s on %s (model=%s agent=%s dir=%s repo=%s)", task.ID, workerID, task.Model, task.Agent, task.Directory, task.Repo)
	agent := task.Agent
	if agent == "" {
		agent = "build"
	}
	prepCtx, prepCancel := context.WithTimeout(context.Background(), 3*time.Minute)
	info, err := m.ensureWorkspace(prepCtx, task, workerID)
	prepCancel()
	if err != nil {
		m.failTask(task.ID, "prepare workspace: "+err.Error())
		return
	}
	task.Directory = info.Directory
	if info.Branch != "" {
		task.Branch = info.Branch
	}
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.WorkerID = workerID
		t.Directory = task.Directory
		if task.Branch != "" {
			t.Branch = task.Branch
		}
		t.Status = "running"
		t.Stage = ""
		t.Error = ""
		t.StartedAt = &now
		t.StageStartedAt = &now
		t.LastTokenAt = &now
		return nil
	})
	if err != nil {
		log.Printf("tasks: update before start: %v", err)
		return
	}
	task = updated
	payload := map[string]any{
		"title":    task.Title,
		"model":    modelRef("flash"),
		"agent":    agent,
		"location": map[string]string{"directory": task.Directory},
	}
	raw, err := m.workers.request(ctx, workerID, http.MethodPost, "/api/session", payload)
	if err != nil {
		m.failTask(task.ID, "create session: "+err.Error())
		return
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.Data.ID == "" {
		m.failTask(task.ID, "create session: unexpected worker response")
		return
	}
	_, err = m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.SessionID = created.Data.ID
		return nil
	})
	if err != nil {
		log.Printf("tasks: update after create: %v", err)
		return
	}
	var files []map[string]any
	if len(task.PromptAttachments) > 0 {
		if m.attachments == nil {
			m.failTask(task.ID, "send prompt: attachment storage is not configured")
			return
		}
		files, err = m.attachments.promptFilesForTask(task.ID, task.PromptAttachments)
		if err != nil {
			m.failTask(task.ID, "send prompt: "+err.Error())
			return
		}
	}
	prompt := buildTaskPrompt(task, m.store.ListRepos(), m.cfg)
	result, err := m.sendSessionPrompt(ctx, workerID, created.Data.ID, prompt, files)
	if err != nil {
		m.failTask(task.ID, "send prompt: "+err.Error())
		return
	}
	messageTime := result.Created
	if messageTime.IsZero() {
		messageTime = time.Now().UTC()
	}
	if _, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.Messages = append(t.Messages, TaskMessage{
			Role:        "user",
			Text:        truncate(task.Prompt, 4000),
			Time:        messageTime,
			Attachments: cloneAttachments(task.PromptAttachments),
		})
		return nil
	}); err != nil {
		log.Printf("tasks: seed initial message %s: %v", task.ID, err)
	}
	log.Printf("tasks: %s prompted in session %s", task.ID, created.Data.ID)
}

func (m *TaskManager) failTask(id, message string) {
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(id, func(t *TaskRecord) error {
		t.Status = "failed"
		t.Error = truncate(message, 2000)
		t.Summary = ""
		t.FinishedAt = &now
		t.Permissions = nil
		return nil
	})
	if err != nil {
		log.Printf("tasks: fail %s: %v", id, err)
		return
	}
	m.notify(updated, "Task failed")
}

type sessionMessageSnapshot struct {
	Messages         []openCodeMessage
	Transcript       []TaskMessage
	Summary          string
	Last             *openCodeMessage
	Idle             bool
	Outcome          string
	ErrorText        string
	PendingFormInfos []formInfo
}

func (m *TaskManager) fetchTypedMessages(ctx context.Context, workerID, sessionID, messageType string, limit int) ([]openCodeMessage, error) {
	apiPath := "/api/session/" + sessionID + "/message?type=" + url.QueryEscape(messageType) + "&limit=" + strconv.Itoa(limit)
	rawMessages, err := m.workers.request(ctx, workerID, http.MethodGet, apiPath, nil)
	if err != nil {
		return nil, err
	}
	var messageResponse struct {
		Data []openCodeMessage `json:"data"`
	}
	if err := json.Unmarshal(rawMessages, &messageResponse); err != nil {
		return nil, err
	}
	messages := make([]openCodeMessage, 0, len(messageResponse.Data))
	for _, message := range messageResponse.Data {
		if message.Type == messageType {
			messages = append(messages, message)
		}
	}
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].Time.Created < messages[j].Time.Created })
	return messages, nil
}

func mergeTranscriptMessages(existing []TaskMessage, assistant []TaskMessage) []TaskMessage {
	merged := make([]TaskMessage, 0, len(existing)+len(assistant))
	for _, message := range existing {
		if message.Role == "user" {
			merged = append(merged, message)
		}
	}
	merged = append(merged, assistant...)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Time.Before(merged[j].Time) })
	if len(merged) > 30 {
		merged = merged[len(merged)-30:]
	}
	return merged
}

func (m *TaskManager) fetchSessionSnapshot(ctx context.Context, workerID, sessionID, agent string, since time.Time) (sessionMessageSnapshot, error) {
	snapshot := sessionMessageSnapshot{}
	assistantMessages, err := m.fetchTypedMessages(ctx, workerID, sessionID, "assistant", 30)
	if err != nil {
		return snapshot, err
	}
	idleMessages, err := m.fetchTypedMessages(ctx, workerID, sessionID, "idle", 30)
	if err != nil {
		return snapshot, err
	}
	snapshot.Messages = assistantMessages

	transcript := make([]TaskMessage, 0, len(assistantMessages))
	summary := ""
	for _, message := range assistantMessages {
		parts := make([]string, 0, len(message.Content))
		for _, part := range message.Content {
			if part.Type == "text" && strings.TrimSpace(part.Text) != "" {
				parts = append(parts, strings.TrimSpace(part.Text))
			}
		}
		text := strings.Join(parts, "\n")
		if text != "" {
			summary = truncate(text, 12000)
			transcript = append(transcript, TaskMessage{Role: "assistant", Text: truncate(text, 4000), Time: time.UnixMilli(message.Time.Created).UTC()})
		}
	}
	if len(transcript) > 30 {
		transcript = transcript[len(transcript)-30:]
	}
	snapshot.Transcript = transcript
	snapshot.Summary = summary

	var latestAssistantTime int64
	if len(assistantMessages) > 0 {
		latestAssistantTime = assistantMessages[len(assistantMessages)-1].Time.Created
	}
	if len(idleMessages) > 0 {
		lastIdle := idleMessages[len(idleMessages)-1]
		snapshot.Last = &lastIdle
		idleAfterAssistant := lastIdle.Time.Created >= latestAssistantTime
		idleAfterPrompt := since.IsZero() || lastIdle.Time.Created >= since.UnixMilli()
		if idleAfterAssistant && idleAfterPrompt {
			snapshot.Idle = true
			snapshot.Outcome = lastIdle.Outcome
			if lastIdle.Outcome != "succeeded" {
				snapshot.ErrorText = "session ended with outcome: " + lastIdle.Outcome
				if message := errorString(lastIdle.Error); message != "" {
					snapshot.ErrorText = message
				}
			}
		}
	} else if len(assistantMessages) > 0 {
		lastAssistant := assistantMessages[len(assistantMessages)-1]
		snapshot.Last = &lastAssistant
	}
	if agent == "plan" {
		if forms, err := m.fetchSessionForms(ctx, workerID, sessionID); err == nil {
			snapshot.PendingFormInfos = forms
		}
	}
	return snapshot, nil
}

func (m *TaskManager) pollTask(ctx context.Context, task TaskRecord) {
	var since time.Time
	for _, message := range task.Messages {
		if message.Role == "user" && message.Time.After(since) {
			since = message.Time
		}
	}
	snapshot, err := m.fetchSessionSnapshot(ctx, task.WorkerID, task.SessionID, task.Agent, since)
	if err != nil {
		return
	}
	transcript := mergeTranscriptMessages(task.Messages, snapshot.Transcript)
	summary := snapshot.Summary
	errorText := snapshot.ErrorText

	pending := []PendingPermission{}
	if !snapshot.Idle {
		rawPermissions, err := m.workers.request(ctx, task.WorkerID, http.MethodGet, "/api/session/"+task.SessionID+"/permission", nil)
		if err == nil {
			var permissionResponse struct {
				Data []PendingPermission `json:"data"`
			}
			if json.Unmarshal(rawPermissions, &permissionResponse) == nil {
				pending = permissionResponse.Data
			}
		}
	}

	status := "running"
	if snapshot.Idle {
		if snapshot.Outcome == "succeeded" {
			status = "completed"
		} else {
			status = "failed"
		}
	}

	var pendingForm *PendingForm
	if !snapshot.Idle && task.Agent == "plan" && len(snapshot.PendingFormInfos) > 0 {
		info := snapshot.PendingFormInfos[0]
		now := time.Now().UTC()
		pendingForm = &PendingForm{ID: info.ID, Title: info.Title, Fields: info.Fields, AskedAt: now}
		if task.PendingForm != nil && task.PendingForm.ID == info.ID {
			pendingForm.AskedAt = task.PendingForm.AskedAt
			pendingForm.NotifiedAt = cloneTimePtr(task.PendingForm.NotifiedAt)
		}
	}
	if status == "running" && pendingForm != nil {
		status = "waiting"
	}
	if status == "running" && len(pending) > 0 {
		status = "waiting"
	}
	if status == "completed" || status == "failed" {
		pending = []PendingPermission{}
		pendingForm = nil
	}

	newForm := pendingForm != nil && pendingForm.NotifiedAt == nil
	if newForm {
		now := time.Now().UTC()
		pendingForm.NotifiedAt = &now
	}

	storeStatus := status
	implementationDone := status == "completed" && task.Agent != "plan" && task.Repo != "" && m.cfg.automationEnabled && !task.FollowUp
	if implementationDone {
		storeStatus = "running"
	}
	changed := task.Status != storeStatus || task.Summary != summary || task.Error != errorText ||
		!reflect.DeepEqual(task.Messages, transcript) || !reflect.DeepEqual(task.Permissions, pending) ||
		!reflect.DeepEqual(task.PendingForm, pendingForm)
	if !changed {
		return
	}
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.Status = storeStatus
		t.Summary = summary
		t.Error = errorText
		t.Messages = mergeTranscriptMessages(t.Messages, snapshot.Transcript)
		t.Permissions = pending
		if t.PendingForm != nil && (pendingForm == nil || t.PendingForm.ID != pendingForm.ID) {
			record := TaskFormRecord{ID: t.PendingForm.ID, Title: t.PendingForm.Title, Fields: t.PendingForm.Fields, Status: "cancelled", Message: "closed before an answer was received", AskedAt: t.PendingForm.AskedAt, AnsweredAt: now}
			t.FormHistory = append(t.FormHistory, record)
		}
		t.PendingForm = pendingForm
		if status == "completed" && !implementationDone || status == "failed" {
			t.FinishedAt = &now
		}
		return nil
	})
	if err != nil {
		log.Printf("tasks: update %s: %v", task.ID, err)
		return
	}
	if newForm && pendingForm != nil {
		m.notifyPlanForm(updated)
	}
	if implementationDone {
		m.onImplementationFinished(ctx, updated)
		return
	}
	if status == "completed" && updated.Agent == "plan" {
		if spec := extractAppSpec(summary); spec != nil {
			if withSpec, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
				t.ProposedApp = spec
				return nil
			}); err == nil {
				updated = withSpec
			}
		}
	}
	if status == "completed" || status == "failed" {
		title := "Task completed"
		if status == "failed" {
			title = "Task failed"
		}
		m.notify(updated, title)
	}
}

func (m *TaskManager) notify(task TaskRecord, title string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	body := task.Title
	links := make([]string, 0, 3)
	if task.PRURL != "" {
		links = append(links, "PR "+task.PRURL)
	}
	if task.PreviewURL != "" {
		links = append(links, "Preview "+task.PreviewURL)
	}
	if task.ProductionURL != "" {
		links = append(links, "Production "+task.ProductionURL)
	}
	if len(links) > 0 {
		body += " — " + strings.Join(links, " · ")
	}
	if task.Status == "failed" && task.Error != "" {
		body = task.Title + " — " + truncate(task.Error, 180)
	}
	if m.pushes != nil {
		sent, failed, total := m.pushes.send(ctx, pushNotification{
			Title: title,
			Body:  body,
			URL:   "/tasks/" + task.ID,
			Tag:   "task-" + task.ID,
		})
		if total > 0 {
			log.Printf("tasks: notification %s sent=%d failed=%d total=%d", task.ID, sent, failed, total)
		}
	}
	if err := sendAlertEmail(ctx, m.cfg, title, body); err != nil {
		log.Printf("tasks: email notification %s failed: %v", task.ID, err)
	}
}

func (m *TaskManager) notifyQueued(task TaskRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	title := "Task queued"
	body := task.Title + " — no eligible worker is online; it will start automatically when one is available."
	if m.pushes != nil {
		sent, failed, total := m.pushes.send(ctx, pushNotification{
			Title: title,
			Body:  body,
			URL:   "/tasks/" + task.ID,
			Tag:   "task-queued-" + task.ID,
		})
		if total > 0 {
			log.Printf("tasks: queued notification %s sent=%d failed=%d total=%d", task.ID, sent, failed, total)
		}
	}
	if err := sendAlertEmail(ctx, m.cfg, title, body); err != nil {
		log.Printf("tasks: queued email %s failed: %v", task.ID, err)
	}
}

func (m *TaskManager) handleWorkers(w http.ResponseWriter, r *http.Request) {
	tasks := m.store.ListTasks()
	active := map[string]string{}
	for _, task := range tasks {
		if (task.Status == "running" || task.Status == "waiting") && task.WorkerID != "" {
			active[task.WorkerID] = task.ID
		}
	}
	statuses := m.workers.Snapshot()
	allStale := true
	for _, status := range statuses {
		if !status.LastChecked.IsZero() {
			allStale = false
		}
	}
	if allStale {
		statuses = m.workers.CheckAll(r.Context())
	}
	type workerView struct {
		WorkerStatus
		ActiveTaskID  string `json:"active_task_id,omitempty"`
		ResourceReady bool   `json:"resource_ready"`
	}
	resources := m.resources()
	out := make([]workerView, 0, len(statuses))
	for _, status := range statuses {
		resourceReady := true
		if cfg, ok := m.workers.get(status.ID); ok {
			resourceReady = workerResourceReady(cfg, resources)
		}
		out = append(out, workerView{WorkerStatus: status, ActiveTaskID: active[status.ID], ResourceReady: resourceReady})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workers": out})
}

func decorateTask(task TaskRecord) TaskRecord {
	task.PanelURL = "/tasks/" + task.ID
	return task
}

func (m *TaskManager) handleListTasks(w http.ResponseWriter, _ *http.Request) {
	tasks := m.store.ListTasks()
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	if len(tasks) > 50 {
		tasks = tasks[:50]
	}
	for i := range tasks {
		tasks[i] = decorateTask(tasks[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (m *TaskManager) handleListRepos(w http.ResponseWriter, _ *http.Request) {
	repos := m.store.ListRepos()
	sort.SliceStable(repos, func(i, j int) bool { return repos[i].Slug < repos[j].Slug })
	writeJSON(w, http.StatusOK, map[string]any{
		"repos":   repos,
		"root":    workspaceRoot,
		"generic": "generic",
	})
}

func normalizeRepoDirectoryInput(directory string) (string, bool) {
	directory = strings.TrimSpace(directory)
	if directory == "" {
		return "", false
	}
	clean := path.Clean(directory)
	if clean == "/home/lucas" || clean == workspaceRoot {
		return "generic", true
	}
	prefix := workspaceRoot + "/"
	if strings.HasPrefix(clean, prefix) {
		rest := strings.TrimPrefix(clean, prefix)
		if rest != "" && !strings.Contains(rest, "/") && rest != ".worktrees" {
			return rest, true
		}
	}
	return "", false
}

func (m *TaskManager) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req taskRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid task payload")
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	title := strings.TrimSpace(req.Title)
	agent := strings.ToLower(strings.TrimSpace(req.Agent))
	if agent != "plan" {
		agent = "build"
	}
	workerClass := strings.ToLower(strings.TrimSpace(req.WorkerClass))
	switch workerClass {
	case "light", "heavy":
	default:
		workerClass = "auto"
	}
	repos := m.store.ListRepos()
	var selectedRepo *RepoRecord
	planAmbiguous := false
	sourcePlanID := strings.TrimSpace(req.FromPlanID)

	if sourcePlanID != "" {
		source, ok := m.store.GetTask(sourcePlanID)
		if !ok {
			writeError(w, http.StatusNotFound, "source plan task not found")
			return
		}
		if source.Agent != "plan" || source.Status != "completed" {
			writeError(w, http.StatusConflict, "source task is not a completed plan")
			return
		}
		if strings.TrimSpace(source.Summary) == "" {
			writeError(w, http.StatusConflict, "source plan has no summary to build from")
			return
		}
		req.Prompt = "Implement the approved plan below. Original request:\n" + source.Prompt + "\n\nApproved plan:\n" + source.Summary
		if req.Title == "" {
			req.Title = "Build: " + strings.TrimSpace(source.Title)
		}
		title = req.Title
		if agent == "build" && source.Repo != "" {
			if repo, ok := findRepo(repos, source.Repo); ok {
				selectedRepo = &repo
			}
		}
		agent = "build"
		workerClass = "auto"
	} else {
		if req.Prompt == "" {
			writeError(w, http.StatusBadRequest, "prompt is required")
			return
		}
		if len(req.Prompt) > 20000 {
			writeError(w, http.StatusBadRequest, "prompt is too long")
			return
		}
		if title == "" {
			title = req.Prompt
			if index := strings.IndexAny(title, "\n."); index > 0 {
				title = title[:index]
			}
		}
		requestedRepo := strings.TrimSpace(req.Repo)
		if requestedRepo == "" {
			if mapped, ok := normalizeRepoDirectoryInput(req.Directory); ok {
				requestedRepo = mapped
			} else if strings.TrimSpace(req.Directory) != "" {
				writeError(w, http.StatusBadRequest, "directory must be under /home/lucas/ele-a-be; use the repo selector")
				return
			} else {
				requestedRepo = "auto"
			}
		}
		repo, matches, ambiguous, err := resolveRepoSelection(repos, requestedRepo, req.Prompt)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if ambiguous {
			if agent == "plan" {
				planAmbiguous = true
				workerClass = "heavy"
			} else {
				names := make([]string, 0, len(matches))
				for _, match := range matches {
					names = append(names, match.Slug)
				}
				writeError(w, http.StatusBadRequest, "multiple repositories mentioned; select one explicitly: "+strings.Join(names, ", "))
				return
			}
		} else {
			selectedRepo = repo
		}
	}
	title = truncate(strings.TrimSpace(title), 120)
	if title == "" {
		title = "Hub task"
	}
	directory := workspaceRoot
	repoFull := ""
	branch := ""
	if selectedRepo != nil {
		repoFull = selectedRepo.FullName
		directory = repoDirectory(repoFull)
		if agent == "build" {
			branch = workspaceBranch + "tsk_" + randomToken(9)
		}
	}
	now := time.Now().UTC()
	taskID := "tsk_" + randomToken(9)
	if branch != "" {
		branch = workspaceBranch + taskID
	}
	var promptAttachments []TaskAttachment
	if len(req.Attachments) > 0 {
		store, err := m.attachmentStore()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "attachment storage is not configured")
			return
		}
		claimed, err := store.claimUploads(taskID, req.Attachments)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		promptAttachments = claimed
	}
	task := TaskRecord{
		ID:                taskID,
		Title:             title,
		Prompt:            req.Prompt,
		Directory:         directory,
		Repo:              repoFull,
		Branch:            branch,
		Model:             "flash",
		Agent:             agent,
		WorkerClass:       workerClass,
		Status:            "queued",
		PlanAmbiguous:     planAmbiguous,
		SourcePlanID:      sourcePlanID,
		PromptAttachments: promptAttachments,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := m.store.CreateTask(task); err != nil {
		if len(promptAttachments) > 0 {
			if store, storeErr := m.attachmentStore(); storeErr == nil {
				store.deleteTask(taskID)
			}
		}
		writeError(w, http.StatusInternalServerError, "unable to create task")
		return
	}
	log.Printf("tasks: queued %s %q repo=%s agent=%s", task.ID, task.Title, task.Repo, task.Agent)
	writeJSON(w, http.StatusCreated, map[string]any{"task": decorateTask(task)})
}

func (m *TaskManager) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, ok := m.store.GetTask(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": decorateTask(task)})
}

func (m *TaskManager) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if task.Status == "queued" {
		updated, err := m.store.UpdateTask(id, func(t *TaskRecord) error {
			t.Status = "cancelled"
			t.Permissions = nil
			now := time.Now().UTC()
			t.FinishedAt = &now
			return nil
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to cancel task")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"task": decorateTask(updated)})
		return
	}
	if taskActive(task.Status) {
		if task.WorkerID != "" && task.PendingForm != nil && task.SessionID != "" {
			query := "?message=" + url.QueryEscape("Task cancelled by the user.")
			_, _ = m.workers.request(r.Context(), task.WorkerID, http.MethodDelete, "/api/session/"+task.SessionID+"/form/"+task.PendingForm.ID+query, nil)
		}
		for _, sessionID := range []string{task.SessionID, task.ReviewSessionID, task.KBSessionID} {
			if task.WorkerID == "" || sessionID == "" {
				continue
			}
			if _, err := m.workers.request(r.Context(), task.WorkerID, http.MethodPost, "/api/session/"+sessionID+"/interrupt", nil); err != nil {
				// If the worker is offline (for example the VM is saved for
				// gaming), cancel locally; the session is interrupted on the
				// next worker poll only if it is still active.
				status := WorkerStatus{}
				for _, s := range m.workers.Snapshot() {
					if s.ID == task.WorkerID {
						status = s
					}
				}
				if status.Online {
					writeError(w, http.StatusBadGateway, "worker could not interrupt the session")
					return
				}
				break
			}
		}
		updated, err := m.store.UpdateTask(id, func(t *TaskRecord) error {
			t.Status = "cancelled"
			t.Permissions = nil
			now := time.Now().UTC()
			if t.PendingForm != nil {
				t.FormHistory = append(t.FormHistory, TaskFormRecord{
					ID:         t.PendingForm.ID,
					Title:      t.PendingForm.Title,
					Fields:     t.PendingForm.Fields,
					Status:     "cancelled",
					Message:    "Task cancelled by the user.",
					AskedAt:    t.PendingForm.AskedAt,
					AnsweredAt: now,
				})
				t.PendingForm = nil
			}
			t.FinishedAt = &now
			return nil
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to cancel task")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"task": decorateTask(updated)})
		return
	}
	writeError(w, http.StatusConflict, "task is already finished")
}

func (m *TaskManager) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	var body struct {
		Text        string   `json:"text"`
		Attachments []string `json:"attachments"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid message payload")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeError(w, http.StatusBadRequest, "message text is required")
		return
	}
	if len(text) > 10000 {
		writeError(w, http.StatusBadRequest, "message is too long")
		return
	}
	if task.Status == "queued" {
		writeError(w, http.StatusConflict, "task has not started yet")
		return
	}
	if task.Status == "waiting" && (task.PendingForm != nil || len(task.Permissions) > 0) {
		writeError(w, http.StatusConflict, "answer the pending form or permission before sending another message")
		return
	}
	if task.SessionID == "" || task.WorkerID == "" {
		writeError(w, http.StatusConflict, "task has no active session yet")
		return
	}
	var attachments []TaskAttachment
	if len(body.Attachments) > 0 {
		controller := http.NewResponseController(w)
		_ = controller.SetWriteDeadline(time.Now().Add(attachmentPromptTimeout))
		store, err := m.attachmentStore()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "attachment storage is not configured")
			return
		}
		claimed, err := store.claimUploads(id, body.Attachments)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		attachments = claimed
	}
	var files []map[string]any
	if len(attachments) > 0 {
		store, _ := m.attachmentStore()
		var err error
		files, err = store.promptFilesForTask(id, attachments)
		if err != nil {
			store.deleteTaskAttachments(id, attachmentIDs(attachments))
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	result, err := m.sendSessionPrompt(r.Context(), task.WorkerID, task.SessionID, text, files)
	if err != nil {
		if len(attachments) > 0 {
			if store, storeErr := m.attachmentStore(); storeErr == nil {
				store.deleteTaskAttachments(id, attachmentIDs(attachments))
			}
		}
		writeError(w, http.StatusBadGateway, "worker could not accept the message")
		return
	}
	now := time.Now().UTC()
	messageTime := result.Created
	if messageTime.IsZero() {
		messageTime = now
	}
	message := TaskMessage{
		Role:        "user",
		Text:        truncate(text, 4000),
		Time:        messageTime,
		Attachments: cloneAttachments(attachments),
	}
	if task.Status == "running" {
		updated, err := m.store.UpdateTask(id, func(t *TaskRecord) error {
			t.Messages = append(t.Messages, message)
			return nil
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to update task")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"task": decorateTask(updated)})
		return
	}
	// Reopen the same OpenCode session for completed/failed/cancelled tasks.
	updated, err := m.store.UpdateTask(id, func(t *TaskRecord) error {
		t.Status = "running"
		t.Stage = ""
		t.Error = ""
		t.Summary = ""
		t.FollowUp = true
		t.Permissions = nil
		t.PendingForm = nil
		t.FinishedAt = nil
		t.StageStartedAt = &now
		t.LastTokenAt = &now
		t.Messages = append(t.Messages, message)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to reopen task")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"task": decorateTask(updated)})
}

func attachmentIDs(attachments []TaskAttachment) []string {
	ids := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		ids = append(ids, attachment.ID)
	}
	return ids
}

func (m *TaskManager) handleRetryTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if task.Status != "failed" && task.Status != "cancelled" {
		writeError(w, http.StatusConflict, "only failed or cancelled tasks can be retried")
		return
	}
	updated, err := m.store.UpdateTask(id, func(t *TaskRecord) error {
		t.Status = "queued"
		t.Stage = ""
		t.Error = ""
		t.Summary = ""
		t.SessionID = ""
		t.ReviewSessionID = ""
		t.KBSessionID = ""
		t.PRNumber = 0
		t.PRURL = ""
		t.PreviewURL = ""
		t.ProductionURL = ""
		t.HeadSHA = ""
		t.MergeSHA = ""
		t.ReviewVerdict = ""
		t.ReviewSummary = ""
		t.AutomationAttempts = 0
		t.KBStatus = ""
		t.KBBaseSHA = ""
		t.Messages = nil
		t.Permissions = nil
		t.PendingForm = nil
		t.StartedAt = nil
		t.StageStartedAt = nil
		t.LastTokenAt = nil
		t.FinishedAt = nil
		t.WorkerID = ""
		t.FollowUp = false
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to retry task")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"task": decorateTask(updated)})
}

func (m *TaskManager) handlePermissionReply(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if task.Status != "waiting" || task.SessionID == "" {
		writeError(w, http.StatusConflict, "task is not waiting for permission")
		return
	}
	var body struct {
		Decision string `json:"decision"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid reply")
		return
	}
	if body.Decision != "once" && body.Decision != "always" && body.Decision != "reject" {
		writeError(w, http.StatusBadRequest, "decision must be once, always or reject")
		return
	}
	requestID := r.PathValue("requestID")
	_, err := m.workers.request(r.Context(), task.WorkerID, http.MethodPost, "/api/session/"+task.SessionID+"/permission/"+requestID+"/reply", map[string]any{
		"decision": body.Decision,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker could not accept the permission reply")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func errorString(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return truncate(strings.TrimSpace(typed), 2000)
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return truncate(string(raw), 2000)
	}
}
