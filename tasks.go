package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path"
	"reflect"
	"sort"
	"strings"
	"time"
)

type TaskManager struct {
	store   *Store
	workers *WorkerManager
	pushes  *pushService
	cfg     config

	resources   func() hostResources
	queuedAlert func(TaskRecord)
}

type taskRequest struct {
	Title       string `json:"title"`
	Prompt      string `json:"prompt"`
	Directory   string `json:"directory"`
	Model       string `json:"model"`
	Agent       string `json:"agent"`
	WorkerClass string `json:"worker_class"`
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

func newTaskManager(store *Store, workers *WorkerManager, pushes *pushService, cfg config) *TaskManager {
	manager := &TaskManager{
		store:     store,
		workers:   workers,
		pushes:    pushes,
		cfg:       cfg,
		resources: readHostResources,
	}
	manager.queuedAlert = manager.notifyQueued
	return manager
}

func (m *TaskManager) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/workers", auth.RequireAuth(m.handleWorkers))
	mux.HandleFunc("GET /api/tasks", auth.RequireAuth(m.handleListTasks))
	mux.HandleFunc("POST /api/tasks", auth.RequireAuth(m.handleCreateTask))
	mux.HandleFunc("GET /api/tasks/{id}", auth.RequireAuth(m.handleGetTask))
	mux.HandleFunc("POST /api/tasks/{id}/cancel", auth.RequireAuth(m.handleCancelTask))
	mux.HandleFunc("POST /api/tasks/{id}/permissions/{requestID}", auth.RequireAuth(m.handlePermissionReply))
}

func (m *TaskManager) Run(ctx context.Context) {
	m.tick(ctx)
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
		}
	}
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
		if task.Status == "running" || task.Status == "waiting" {
			if task.WorkerID != "" {
				busyWorkers[task.WorkerID] = true
			}
			if task.SessionID != "" && online[task.WorkerID] {
				m.pollTask(ctx, task)
			}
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

func modelRef(profile string) map[string]string {
	switch profile {
	case "pro":
		return map[string]string{"id": "deepseek-v4-pro", "providerID": "opencode-go"}
	default:
		return map[string]string{"id": "deepseek-v4.1-flash", "providerID": "opencode-go"}
	}
}

func (m *TaskManager) startTask(ctx context.Context, task TaskRecord, workerID string) {
	log.Printf("tasks: starting %s on %s (model=%s agent=%s dir=%s)", task.ID, workerID, task.Model, task.Agent, task.Directory)
	agent := task.Agent
	if agent == "" {
		agent = "build"
	}
	payload := map[string]any{
		"title":    task.Title,
		"model":    modelRef(task.Model),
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
	now := time.Now().UTC()
	_, err = m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.WorkerID = workerID
		t.SessionID = created.Data.ID
		t.Status = "running"
		t.Error = ""
		t.StartedAt = &now
		return nil
	})
	if err != nil {
		log.Printf("tasks: update after create: %v", err)
		return
	}
	_, err = m.workers.request(ctx, workerID, http.MethodPost, "/api/session/"+created.Data.ID+"/prompt", map[string]any{
		"text": task.Prompt,
	})
	if err != nil {
		m.failTask(task.ID, "send prompt: "+err.Error())
		return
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

func (m *TaskManager) pollTask(ctx context.Context, task TaskRecord) {
	rawMessages, err := m.workers.request(ctx, task.WorkerID, http.MethodGet, "/api/session/"+task.SessionID+"/message?limit=100", nil)
	if err != nil {
		return
	}
	var messageResponse struct {
		Data []openCodeMessage `json:"data"`
	}
	if err := json.Unmarshal(rawMessages, &messageResponse); err != nil {
		return
	}
	messages := messageResponse.Data
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].Time.Created < messages[j].Time.Created })

	transcript := make([]TaskMessage, 0, len(messages))
	summary := ""
	for _, message := range messages {
		switch message.Type {
		case "user":
			text := strings.TrimSpace(message.Text)
			if text != "" {
				transcript = append(transcript, TaskMessage{Role: "user", Text: truncate(text, 4000), Time: time.UnixMilli(message.Time.Created).UTC()})
			}
		case "assistant":
			parts := make([]string, 0, len(message.Content))
			for _, part := range message.Content {
				if part.Type == "text" && strings.TrimSpace(part.Text) != "" {
					parts = append(parts, strings.TrimSpace(part.Text))
				}
			}
			text := strings.Join(parts, "\n")
			if text != "" {
				summary = truncate(text, 4000)
				transcript = append(transcript, TaskMessage{Role: "assistant", Text: truncate(text, 4000), Time: time.UnixMilli(message.Time.Created).UTC()})
			}
		}
	}
	if len(transcript) > 30 {
		transcript = transcript[len(transcript)-30:]
	}

	pending := []PendingPermission{}
	if len(messages) > 0 && messages[len(messages)-1].Type != "idle" {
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
	errorText := ""
	if len(messages) > 0 {
		last := messages[len(messages)-1]
		if last.Type == "idle" {
			if last.Outcome == "succeeded" {
				status = "completed"
			} else {
				status = "failed"
				errorText = "session ended with outcome: " + last.Outcome
				if message := errorString(last.Error); message != "" {
					errorText = message
				}
			}
		}
	}
	if status == "running" && len(pending) > 0 {
		status = "waiting"
	}
	if status == "completed" || status == "failed" {
		pending = []PendingPermission{}
	}

	changed := task.Status != status || task.Summary != summary || task.Error != errorText ||
		!reflect.DeepEqual(task.Messages, transcript) || !reflect.DeepEqual(task.Permissions, pending)
	if !changed {
		return
	}
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.Status = status
		t.Summary = summary
		t.Error = errorText
		t.Messages = transcript
		t.Permissions = pending
		if status == "completed" || status == "failed" {
			t.FinishedAt = &now
		}
		return nil
	})
	if err != nil {
		log.Printf("tasks: update %s: %v", task.ID, err)
		return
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
	if task.Status == "failed" && task.Error != "" {
		body = task.Title + " — " + truncate(task.Error, 180)
	}
	if m.pushes != nil {
		sent, failed, total := m.pushes.send(ctx, pushNotification{
			Title: title,
			Body:  body,
			URL:   "/",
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
			URL:   "/",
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

func (m *TaskManager) handleListTasks(w http.ResponseWriter, _ *http.Request) {
	tasks := m.store.ListTasks()
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	if len(tasks) > 50 {
		tasks = tasks[:50]
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (m *TaskManager) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req taskRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid task payload")
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if len(req.Prompt) > 20000 {
		writeError(w, http.StatusBadRequest, "prompt is too long")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = req.Prompt
		if index := strings.IndexAny(title, "\n."); index > 0 {
			title = title[:index]
		}
	}
	title = truncate(title, 120)
	directory := strings.TrimSpace(req.Directory)
	if directory == "" {
		directory = "/home/lucas"
	}
	directory = path.Clean(directory)
	if !strings.HasPrefix(directory, "/") || (directory != "/home/lucas" && !strings.HasPrefix(directory, "/home/lucas/")) {
		writeError(w, http.StatusBadRequest, "directory must be /home/lucas or a subdirectory")
		return
	}
	model := strings.ToLower(strings.TrimSpace(req.Model))
	if model != "pro" {
		model = "flash"
	}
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
	now := time.Now().UTC()
	task := TaskRecord{
		ID:          "tsk_" + randomToken(9),
		Title:       title,
		Prompt:      req.Prompt,
		Directory:   directory,
		Model:       model,
		Agent:       agent,
		WorkerClass: workerClass,
		Status:      "queued",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := m.store.CreateTask(task); err != nil {
		writeError(w, http.StatusInternalServerError, "unable to create task")
		return
	}
	log.Printf("tasks: queued %s %q", task.ID, task.Title)
	writeJSON(w, http.StatusCreated, map[string]any{"task": task})
}

func (m *TaskManager) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, ok := m.store.GetTask(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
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
		writeJSON(w, http.StatusOK, map[string]any{"task": updated})
		return
	}
	if task.Status == "running" || task.Status == "waiting" {
		if task.WorkerID != "" && task.SessionID != "" {
			if _, err := m.workers.request(r.Context(), task.WorkerID, http.MethodPost, "/api/session/"+task.SessionID+"/interrupt", nil); err != nil {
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
			}
		}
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
		writeJSON(w, http.StatusOK, map[string]any{"task": updated})
		return
	}
	writeError(w, http.StatusConflict, "task is already finished")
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
