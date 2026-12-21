package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var appSlugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)

func validAppSlug(slug string) bool {
	return appSlugPattern.MatchString(slug) && !strings.HasSuffix(slug, "-")
}

func extractAppSpec(text string) *ProposedApp {
	marker := "```app-spec"
	index := strings.Index(text, marker)
	if index < 0 {
		return nil
	}
	rest := text[index+len(marker):]
	if newline := strings.Index(rest, "\n"); newline >= 0 {
		rest = rest[newline+1:]
	}
	end := strings.Index(rest, "```")
	if end < 0 {
		return nil
	}
	raw := strings.TrimSpace(rest[:end])
	var spec ProposedApp
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return nil
	}
	spec.Slug = strings.ToLower(strings.TrimSpace(spec.Slug))
	spec.Description = strings.TrimSpace(spec.Description)
	if !validAppSlug(spec.Slug) {
		return nil
	}
	if len(spec.Description) > 200 {
		spec.Description = spec.Description[:200]
	}
	return &spec
}

type createRepoRequest struct {
	Slug        string `json:"slug"`
	Private     bool   `json:"private"`
	Description string `json:"description"`
	FromPlanID  string `json:"from_plan_id"`
}

func (m *TaskManager) createRepoAndTask(ctx context.Context, req createRepoRequest) (RepoRecord, *TaskRecord, error) {
	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if !validAppSlug(slug) {
		return RepoRecord{}, nil, &githubAPIError{Status: http.StatusBadRequest, Message: "slug must match ^[a-z][a-z0-9-]{1,30}$ and not end with '-'"}
	}
	if _, exists := findRepo(m.store.ListRepos(), slug); exists {
		return RepoRecord{}, nil, &githubAPIError{Status: http.StatusConflict, Message: "repository is already registered: " + slug}
	}
	if m.github == nil {
		return RepoRecord{}, nil, &githubAPIError{Status: http.StatusServiceUnavailable, Message: "GitHub App service is not configured"}
	}
	token, err := m.github.adminToken(ctx)
	if err != nil {
		return RepoRecord{}, nil, &githubAPIError{Status: http.StatusBadGateway, Message: "GitHub App token: " + err.Error()}
	}
	description := strings.TrimSpace(req.Description)
	if description == "" {
		description = "ele-a-be app: " + slug
	}
	info, err := m.github.createRepoFromTemplate(ctx, token, slug, req.Private, description)
	if err != nil {
		return RepoRecord{}, nil, err
	}
	fullName := info.FullName
	if fullName == "" {
		fullName = workspaceOrg + "/" + slug
	}
	branch := info.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	repo := RepoRecord{
		FullName:      fullName,
		Slug:          slug,
		Kind:          "app",
		DefaultBranch: branch,
		Private:       req.Private,
		CreatedAt:     time.Now().UTC(),
	}
	if err := m.store.AddRepo(repo); err != nil {
		return RepoRecord{}, nil, err
	}
	planID := strings.TrimSpace(req.FromPlanID)
	if planID == "" {
		return repo, nil, nil
	}
	source, ok := m.store.GetTask(planID)
	if !ok {
		return repo, nil, &githubAPIError{Status: http.StatusNotFound, Message: "source plan task not found"}
	}
	if source.Agent != "plan" || source.Status != "completed" || strings.TrimSpace(source.Summary) == "" {
		return repo, nil, &githubAPIError{Status: http.StatusConflict, Message: "source task is not a completed plan with a summary"}
	}
	now := time.Now().UTC()
	taskID := "tsk_" + randomToken(9)
	task := TaskRecord{
		ID:           taskID,
		Title:        truncate("Build: "+source.Title, 120),
		Prompt:       "Implement the approved plan below. Original request:\n" + source.Prompt + "\n\nApproved plan:\n" + source.Summary,
		Directory:    repoDirectory(fullName),
		Repo:         fullName,
		Branch:       workspaceBranch + taskID,
		Model:        "flash",
		Agent:        "build",
		WorkerClass:  "auto",
		Status:       "queued",
		SourcePlanID: source.ID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := m.store.CreateTask(task); err != nil {
		return repo, nil, err
	}
	return repo, &task, nil
}

func (m *TaskManager) handleCreateRepo(w http.ResponseWriter, r *http.Request) {
	var req createRepoRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid repository payload")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	repo, task, err := m.createRepoAndTask(ctx, req)
	if err != nil {
		status := githubStatus(err)
		if status == 0 {
			status = http.StatusBadGateway
		}
		writeError(w, status, err.Error())
		return
	}
	response := map[string]any{"repo": repo}
	if task != nil {
		response["task"] = task
	}
	writeJSON(w, http.StatusCreated, response)
}
