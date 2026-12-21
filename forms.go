package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type formInfo struct {
	ID        string          `json:"id"`
	SessionID string          `json:"sessionID"`
	Title     string          `json:"title"`
	Fields    json.RawMessage `json:"fields"`
}

type formOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type formField struct {
	Key         string       `json:"key"`
	Type        string       `json:"type"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Required    bool         `json:"required"`
	Hidden      bool         `json:"hidden"`
	Options     []formOption `json:"options"`
	Custom      bool         `json:"custom"`
	MinItems    *int         `json:"minItems"`
	MaxItems    *int         `json:"maxItems"`
}

func (m *TaskManager) fetchSessionForms(ctx context.Context, workerID, sessionID string) ([]formInfo, error) {
	raw, err := m.workers.request(ctx, workerID, http.MethodGet, "/api/session/"+sessionID+"/form", nil)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []formInfo `json:"data"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	return response.Data, nil
}

func (m *TaskManager) notifyPlanForm(task TaskRecord) {
	if task.PendingForm == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	title := "Plan task needs answers"
	body := task.Title + " — answer the agent's questions in the Hub."
	if m.pushes != nil {
		sent, failed, total := m.pushes.send(ctx, pushNotification{
			Title: title,
			Body:  body,
			URL:   "/",
			Tag:   "form-" + task.ID + "-" + task.PendingForm.ID,
		})
		if total > 0 {
			log.Printf("tasks: form notification %s sent=%d failed=%d total=%d", task.ID, sent, failed, total)
		}
	}
	if err := sendAlertEmail(ctx, m.cfg, title, body); err != nil {
		log.Printf("tasks: form email %s failed: %v", task.ID, err)
	}
}

func repoSlugsList(repos []RepoRecord) string {
	slugs := make([]string, 0, len(repos))
	for _, repo := range repos {
		slugs = append(slugs, repo.Slug)
	}
	return strings.Join(slugs, ", ")
}

func buildTaskPrompt(task TaskRecord, repos []RepoRecord, cfg config) string {
	agent := task.Agent
	if agent == "" {
		agent = "build"
	}
	if agent == "plan" {
		var instructions strings.Builder
		instructions.WriteString("You are running in Hub Plan mode. Do not modify repository files, do not create commits, and do not push.\n")
		instructions.WriteString("Repository workspaces live under /home/lucas/ele-a-be/<slug>. The managed repositories are: " + repoSlugsList(repos) + ".\n")
		if task.Repo != "" {
			instructions.WriteString("The task workspace is the repository " + task.Repo + ".\n")
		} else if task.PlanAmbiguous {
			instructions.WriteString("The request could match more than one repository. Before inspecting code, ask the user which repository to use with the question tool. Use the repository slug as the option value and include a short description for each option.\n")
		} else if task.Directory == workspaceRoot {
			instructions.WriteString("This task starts in the generic workspace /home/lucas/ele-a-be. If the request concerns an existing repository, ask the user which one with the question tool, using the repository slug as the option value. The Hub clones it under the workspace root when you receive the answer.\n")
		}
		instructions.WriteString(`Use the knowledge MCP tools (kb_search, kb_get, kb_list) and repository inspection to discover everything you can before asking.
Then use the question tool to ask every material question needed to match the user's real vision. Group questions in clear batches (4-8 per form is comfortable on mobile); there is no fixed round limit, and you may ask again after receiving answers until no material ambiguity remains. Do not ask about things you can discover yourself or that the user already answered.
Cover, where relevant: goal and success criteria; users and use cases; must-have scope vs out of scope; UX, visual design, accessibility, languages (visible UI must be localized in en, es, fr, de, pt, it) and devices; data, persistence, privacy, authentication and security; external integrations/APIs; performance, resource limits and deployment; edge cases, error handling, observability and backups; priorities and trade-offs.
For each question provide concrete options with descriptions and always leave room for a free-form answer. Put the recommended option first and append "(Recommended)" to its label. Never invent answers.
When the user skips or cancels a form, continue with reasonable assumptions and state them explicitly.
When no material questions remain, deliver a structured implementation plan (goals, decisions, assumptions, affected files/repositories, step-by-step changes, tests and acceptance criteria) as your final answer. If the task is to create a brand-new app or repository that does not exist yet, end the plan with a fenced JSON block tagged app-spec containing {"slug":"<lowercase-slug>","private":false,"description":"<short description>"} (slug matches ^[a-z][a-z0-9-]{1,30}$ and is not empty), and ask the user to confirm name, visibility and scope in the questions before proposing it. Remember: planning only, no code changes.

`)
		instructions.WriteString("User request:\n")
		instructions.WriteString(task.Prompt)
		return instructions.String()
	}
	if task.Repo != "" {
		var instructions strings.Builder
		instructions.WriteString("You are running in Hub Build mode. Do not use the question tool; make reasonable decisions and document assumptions.\n")
		instructions.WriteString("Repository: " + task.Repo + " (workspace " + task.Directory + ").\n")
		if task.Branch != "" {
			instructions.WriteString("Work on branch " + task.Branch + " (already checked out).\n")
		}
		instructions.WriteString(`Implement the user's request directly in this repository. Follow AGENTS.md, use the knowledge MCP to check architecture facts, run the repository tests/checks (for example nix flake check or go test ./... as applicable), and verify your changes. Commit your work with a clear English message and push the branch to origin (git push -u origin HEAD). Never push directly to main, never merge, never deploy, and never edit secrets or workflow files unless the user explicitly asked for it. The Hub automatically creates the pull request, waits for CI and preview, runs the automated reviewer and security checks, merges on success, and verifies production deployment. Keep all repository content in English and localize visible UI in en, es, fr, de, pt, it.

User request:
`)
		instructions.WriteString(task.Prompt)
		return instructions.String()
	}
	return task.Prompt
}

func validateFormAnswer(fieldsRaw, answerRaw json.RawMessage) error {
	var fields []formField
	if err := json.Unmarshal(fieldsRaw, &fields); err != nil {
		return fmt.Errorf("invalid form fields")
	}
	var answer map[string]any
	if err := json.Unmarshal(answerRaw, &answer); err != nil {
		return fmt.Errorf("answer must be a JSON object")
	}
	byKey := map[string]formField{}
	for _, field := range fields {
		byKey[field.Key] = field
	}
	for key := range answer {
		if _, ok := byKey[key]; !ok {
			return fmt.Errorf("unknown answer field: %s", key)
		}
	}
	for _, field := range fields {
		if field.Type == "external" || field.Hidden {
			continue
		}
		value, present := answer[field.Key]
		empty := !present || value == nil
		if !empty {
			switch typed := value.(type) {
			case string:
				empty = strings.TrimSpace(typed) == ""
			case []any:
				empty = len(typed) == 0
			}
		}
		if empty {
			if field.Required {
				title := field.Title
				if title == "" {
					title = field.Key
				}
				return fmt.Errorf("missing required answer: %s", title)
			}
			continue
		}
		validateSingleFieldValue := func(v any) error {
			switch field.Type {
			case "string":
				text, ok := v.(string)
				if !ok {
					return fmt.Errorf("%s must be a string", field.Key)
				}
				if len(field.Options) > 0 && !field.Custom {
					found := false
					for _, option := range field.Options {
						if option.Value == text || option.Label == text {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("%s must be one of the offered options", field.Key)
					}
				}
			case "number", "integer":
				if _, ok := v.(float64); !ok {
					return fmt.Errorf("%s must be a number", field.Key)
				}
			case "boolean":
				if _, ok := v.(bool); !ok {
					return fmt.Errorf("%s must be true or false", field.Key)
				}
			case "multiselect":
				return fmt.Errorf("%s must be a list of strings", field.Key)
			}
			return nil
		}
		if field.Type == "multiselect" {
			list, ok := value.([]any)
			if !ok {
				return fmt.Errorf("%s must be a list", field.Key)
			}
			if field.MinItems != nil && len(list) < *field.MinItems {
				return fmt.Errorf("%s requires at least %d selection(s)", field.Key, *field.MinItems)
			}
			if field.MaxItems != nil && len(list) > *field.MaxItems {
				return fmt.Errorf("%s allows at most %d selection(s)", field.Key, *field.MaxItems)
			}
			for _, item := range list {
				text, ok := item.(string)
				if !ok {
					return fmt.Errorf("%s selections must be strings", field.Key)
				}
				if len(field.Options) > 0 && !field.Custom {
					found := false
					for _, option := range field.Options {
						if option.Value == text || option.Label == text {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("%s contains an unknown option", field.Key)
					}
				}
			}
			continue
		}
		if err := validateSingleFieldValue(value); err != nil {
			return err
		}
	}
	return nil
}

func (m *TaskManager) detectRepoFromFormAnswer(answerRaw json.RawMessage) (RepoRecord, bool) {
	var answer map[string]any
	if err := json.Unmarshal(answerRaw, &answer); err != nil {
		return RepoRecord{}, false
	}
	texts := make([]string, 0)
	var collect func(value any)
	collect = func(value any) {
		switch typed := value.(type) {
		case string:
			texts = append(texts, typed)
		case []any:
			for _, item := range typed {
				collect(item)
			}
		}
	}
	for _, value := range answer {
		collect(value)
	}
	matches := []RepoRecord{}
	for _, repo := range m.store.ListRepos() {
		if strings.EqualFold(repo.Slug, "app-template") {
			continue
		}
		for _, text := range texts {
			normalized := strings.TrimSpace(strings.ToLower(text))
			if normalized == strings.ToLower(repo.Slug) || normalized == strings.ToLower(repo.FullName) || containsRepoMention(" "+normalized+" ", repo) {
				matches = append(matches, repo)
				break
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return RepoRecord{}, false
}

func (m *TaskManager) handleFormReply(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if task.PendingForm == nil || task.SessionID == "" || task.Status != "waiting" {
		writeError(w, http.StatusConflict, "task has no pending form")
		return
	}
	var body struct {
		Answer json.RawMessage `json:"answer"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid answer payload")
		return
	}
	if len(body.Answer) == 0 || strings.TrimSpace(string(body.Answer)) == "null" {
		writeError(w, http.StatusBadRequest, "answer is required")
		return
	}
	if err := validateFormAnswer(task.PendingForm.Fields, body.Answer); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	selectedRepo := ""
	if task.Repo == "" {
		if repo, ok := m.detectRepoFromFormAnswer(body.Answer); ok {
			prepCtx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
			err := m.ensurePlanRepo(prepCtx, task, task.WorkerID, repo.FullName)
			cancel()
			if err != nil {
				writeError(w, http.StatusBadGateway, "unable to prepare repository workspace: "+err.Error())
				return
			}
			selectedRepo = repo.FullName
			now := time.Now().UTC()
			_, _ = m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
				t.Repo = selectedRepo
				t.PlanAmbiguous = false
				t.LastTokenAt = &now
				return nil
			})
		}
	}
	if _, err := m.workers.request(r.Context(), task.WorkerID, http.MethodPost, "/api/session/"+task.SessionID+"/form/"+task.PendingForm.ID+"/reply", map[string]any{"answer": body.Answer}); err != nil {
		writeError(w, http.StatusBadGateway, "worker could not accept the answer")
		return
	}
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		if t.PendingForm != nil {
			t.FormHistory = append(t.FormHistory, TaskFormRecord{
				ID:         t.PendingForm.ID,
				Title:      t.PendingForm.Title,
				Fields:     t.PendingForm.Fields,
				Status:     "answered",
				Answer:     append(json.RawMessage(nil), body.Answer...),
				AskedAt:    t.PendingForm.AskedAt,
				AnsweredAt: now,
			})
		}
		t.PendingForm = nil
		t.Status = "running"
		t.Error = ""
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to record answer")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": updated})
}

func (m *TaskManager) handleFormCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if task.PendingForm == nil || task.SessionID == "" || task.Status != "waiting" {
		writeError(w, http.StatusConflict, "task has no pending form")
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body)
	message := strings.TrimSpace(body.Message)
	if message == "" {
		message = "The user skipped this form. Proceed with reasonable assumptions and state them explicitly in your plan."
	}
	query := "?message=" + url.QueryEscape(message)
	if _, err := m.workers.request(r.Context(), task.WorkerID, http.MethodDelete, "/api/session/"+task.SessionID+"/form/"+task.PendingForm.ID+query, nil); err != nil {
		writeError(w, http.StatusBadGateway, "worker could not cancel the form")
		return
	}
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		if t.PendingForm != nil {
			t.FormHistory = append(t.FormHistory, TaskFormRecord{
				ID:         t.PendingForm.ID,
				Title:      t.PendingForm.Title,
				Fields:     t.PendingForm.Fields,
				Status:     "cancelled",
				Message:    message,
				AskedAt:    t.PendingForm.AskedAt,
				AnsweredAt: now,
			})
		}
		t.PendingForm = nil
		t.Status = "running"
		t.Error = ""
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to record cancellation")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": updated})
}
