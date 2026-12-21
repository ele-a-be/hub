package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type githubAppCredentials struct {
	AppID         int64     `json:"app_id"`
	Slug          string    `json:"slug"`
	Name          string    `json:"name"`
	ClientID      string    `json:"client_id,omitempty"`
	ClientSecret  string    `json:"client_secret,omitempty"`
	WebhookSecret string    `json:"webhook_secret"`
	PrivateKey    string    `json:"private_key,omitempty"`
	HTMLURL       string    `json:"html_url,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type GitHubEventRecord struct {
	ID         string    `json:"id"`
	Event      string    `json:"event"`
	Repo       string    `json:"repo,omitempty"`
	Action     string    `json:"action,omitempty"`
	Ref        string    `json:"ref,omitempty"`
	Actor      string    `json:"actor,omitempty"`
	Summary    string    `json:"summary"`
	ReceivedAt time.Time `json:"received_at"`
}

type githubAppService struct {
	store *Store
	cfg   config

	apiBase    string
	githubBase string
	filePath   string
	client     *http.Client

	mu          sync.RWMutex
	credentials *githubAppCredentials
	states      map[string]time.Time

	apiMu           sync.Mutex
	installationID  int64
	appPermissions  map[string]string
	installationTok map[string]cachedInstallationToken

	onPush func(repo, sha string)
}

func newGitHubAppService(store *Store, cfg config) (*githubAppService, error) {
	service := &githubAppService{
		store:           store,
		cfg:             cfg,
		apiBase:         strings.TrimRight(cfg.githubAPIBase, "/"),
		githubBase:      "https://github.com",
		filePath:        cfg.githubAppFile,
		client:          &http.Client{Timeout: 15 * time.Second},
		states:          map[string]time.Time{},
		installationTok: map[string]cachedInstallationToken{},
	}
	raw, err := os.ReadFile(service.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return service, nil
		}
		return nil, fmt.Errorf("read GitHub App credentials: %w", err)
	}
	var credentials githubAppCredentials
	if err := json.Unmarshal(raw, &credentials); err != nil {
		return nil, fmt.Errorf("parse GitHub App credentials: %w", err)
	}
	if credentials.AppID == 0 || credentials.WebhookSecret == "" {
		return nil, errors.New("GitHub App credentials are incomplete")
	}
	service.credentials = &credentials
	return service, nil
}

func (s *githubAppService) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/github/status", auth.RequireAuth(s.handleStatus))
	mux.HandleFunc("POST /api/github/app/manifest", auth.RequireAuth(s.handleManifest))
	mux.HandleFunc("GET /api/github/events", auth.RequireAuth(s.handleEvents))
	mux.HandleFunc("GET /github/app/callback", s.handleCallback)
}

func (s *githubAppService) currentCredentials() *githubAppCredentials {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.credentials == nil {
		return nil
	}
	copy := *s.credentials
	return &copy
}

type githubAppStatus struct {
	Configured  bool   `json:"configured"`
	Name        string `json:"name,omitempty"`
	Slug        string `json:"slug,omitempty"`
	AppID       int64  `json:"app_id,omitempty"`
	HTMLURL     string `json:"html_url,omitempty"`
	InstallURL  string `json:"install_url,omitempty"`
	WebhookURL  string `json:"webhook_url"`
	ManifestURL string `json:"manifest_url,omitempty"`
}

func (s *githubAppService) status() githubAppStatus {
	status := githubAppStatus{
		WebhookURL:  s.cfg.githubWebhookURL,
		ManifestURL: s.githubBase + "/settings/apps/new",
	}
	credentials := s.currentCredentials()
	if credentials == nil {
		return status
	}
	status.Configured = true
	status.Name = credentials.Name
	status.Slug = credentials.Slug
	status.AppID = credentials.AppID
	status.HTMLURL = credentials.HTMLURL
	if credentials.Slug != "" {
		status.InstallURL = s.githubBase + "/apps/" + url.PathEscape(credentials.Slug) + "/installations/new"
	}
	return status
}

func (s *githubAppService) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": s.status(),
		"events": s.store.ListGitHubEvents(),
	})
}

func (s *githubAppService) handleEvents(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"events": s.store.ListGitHubEvents()})
}

func (s *githubAppService) buildManifest() (map[string]any, string) {
	manifest := map[string]any{
		"name": "ele-a-be Hub",
		"url":  strings.TrimRight(s.cfg.origin, "/") + "/",
		"hook_attributes": map[string]any{
			"url":    s.cfg.githubWebhookURL,
			"active": true,
		},
		"redirect_url": strings.TrimRight(s.cfg.origin, "/") + "/github/app/callback",
		"public":       false,
		"default_permissions": map[string]string{
			"contents":       "write",
			"metadata":       "read",
			"pull_requests":  "write",
			"actions":        "read",
			"checks":         "read",
			"workflows":      "write",
			"administration": "write",
		},
		// installation/installation_repositories are not accepted here by
		// GitHub's manifest validator; GitHub delivers them without being
		// listed as default_events and the webhook handler still handles them.
		"default_events": []string{
			"push",
			"pull_request",
			"workflow_run",
		},
	}
	state := randomToken(16)
	now := time.Now()
	s.mu.Lock()
	for existing, expiry := range s.states {
		if now.After(expiry) {
			delete(s.states, existing)
		}
	}
	s.states[state] = now.Add(15 * time.Minute)
	s.mu.Unlock()
	return manifest, state
}

func (s *githubAppService) handleManifest(w http.ResponseWriter, _ *http.Request) {
	if s.currentCredentials() != nil {
		writeError(w, http.StatusConflict, "GitHub App is already configured")
		return
	}
	manifest, state := s.buildManifest()
	actionURL := s.githubBase + "/settings/apps/new?state=" + url.QueryEscape(state)
	writeJSON(w, http.StatusOK, map[string]any{
		"action_url": actionURL,
		"manifest":   manifest,
	})
}

func (s *githubAppService) consumeState(state string) bool {
	if state == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expiry, ok := s.states[state]
	delete(s.states, state)
	return ok && time.Now().Before(expiry)
}

func (s *githubAppService) handleCallback(w http.ResponseWriter, r *http.Request) {
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if !s.consumeState(state) {
		http.Error(w, "invalid or expired GitHub App manifest state", http.StatusBadRequest)
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		http.Redirect(w, r, "/?github_app=cancelled", http.StatusSeeOther)
		return
	}
	credentials, err := s.exchangeManifestCode(r.Context(), code)
	if err != nil {
		log.Printf("github: manifest conversion failed: %v", err)
		http.Redirect(w, r, "/?github_app=error", http.StatusSeeOther)
		return
	}
	if err := s.saveCredentials(credentials); err != nil {
		log.Printf("github: save credentials: %v", err)
		http.Redirect(w, r, "/?github_app=error", http.StatusSeeOther)
		return
	}
	log.Printf("github: GitHub App %q configured (id=%d slug=%s)", credentials.Name, credentials.AppID, credentials.Slug)
	http.Redirect(w, r, "/?github_app=configured", http.StatusSeeOther)
}

func (s *githubAppService) exchangeManifestCode(ctx context.Context, code string) (githubAppCredentials, error) {
	var credentials githubAppCredentials
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.apiBase+"/app-manifests/"+url.PathEscape(code)+"/conversions", nil)
	if err != nil {
		return credentials, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	response, err := s.client.Do(request)
	if err != nil {
		return credentials, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return credentials, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return credentials, fmt.Errorf("GitHub manifest conversion returned HTTP %d: %s", response.StatusCode, truncate(strings.TrimSpace(string(raw)), 200))
	}
	var converted struct {
		ID            int64  `json:"id"`
		Slug          string `json:"slug"`
		Name          string `json:"name"`
		ClientID      string `json:"client_id"`
		ClientSecret  string `json:"client_secret"`
		WebhookSecret string `json:"webhook_secret"`
		PEM           string `json:"pem"`
		HTMLURL       string `json:"html_url"`
	}
	if err := json.Unmarshal(raw, &converted); err != nil {
		return credentials, fmt.Errorf("decode manifest conversion: %w", err)
	}
	if converted.ID == 0 || converted.Slug == "" || converted.WebhookSecret == "" {
		return credentials, errors.New("manifest conversion response is incomplete")
	}
	return githubAppCredentials{
		AppID:         converted.ID,
		Slug:          converted.Slug,
		Name:          converted.Name,
		ClientID:      converted.ClientID,
		ClientSecret:  converted.ClientSecret,
		WebhookSecret: converted.WebhookSecret,
		PrivateKey:    converted.PEM,
		HTMLURL:       converted.HTMLURL,
		CreatedAt:     time.Now().UTC(),
	}, nil
}

func (s *githubAppService) saveCredentials(credentials githubAppCredentials) error {
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o750); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(credentials, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.mu.Lock()
	s.credentials = &credentials
	s.mu.Unlock()
	return nil
}

func (s *githubAppService) handleWebhook(w http.ResponseWriter, r *http.Request) {
	credentials := s.currentCredentials()
	if credentials == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub App is not configured")
		return
	}
	signature := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256"))
	if !strings.HasPrefix(signature, "sha256=") {
		writeError(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "unable to read webhook payload")
		return
	}
	mac := hmac.New(sha256.New, []byte(credentials.WebhookSecret))
	_, _ = mac.Write(body)
	expected := mac.Sum(nil)
	provided, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil || !hmac.Equal(expected, provided) {
		writeError(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}
	eventName := strings.TrimSpace(r.Header.Get("X-GitHub-Event"))
	if eventName == "" {
		writeError(w, http.StatusBadRequest, "missing X-GitHub-Event header")
		return
	}
	if eventName == "ping" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pong": true})
		return
	}
	delivery := strings.TrimSpace(r.Header.Get("X-GitHub-Delivery"))
	if delivery == "" {
		delivery = randomToken(8)
	}
	var payload struct {
		Action     string `json:"action"`
		Ref        string `json:"ref"`
		After      string `json:"after"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Sender struct {
			Login string `json:"login"`
		} `json:"sender"`
		PullRequest struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
			Merged bool   `json:"merged"`
		} `json:"pull_request"`
		WorkflowRun struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
			HeadBranch string `json:"head_branch"`
			Status     string `json:"status"`
		} `json:"workflow_run"`
	}
	_ = json.Unmarshal(body, &payload)
	record := GitHubEventRecord{
		ID:         delivery,
		Event:      eventName,
		Repo:       payload.Repository.FullName,
		Action:     payload.Action,
		Ref:        payload.Ref,
		Actor:      payload.Sender.Login,
		Summary:    githubEventSummary(eventName, payload.Action, payload.Ref, payload.Repository.FullName, payload.PullRequest.Number, payload.PullRequest.Title, payload.PullRequest.Merged, payload.WorkflowRun.Name, payload.WorkflowRun.Conclusion, payload.WorkflowRun.HeadBranch, payload.WorkflowRun.Status),
		ReceivedAt: time.Now().UTC(),
	}
	if err := s.store.AddGitHubEvent(record); err != nil {
		log.Printf("github: store event %s: %v", eventName, err)
		writeError(w, http.StatusInternalServerError, "unable to store webhook event")
		return
	}
	log.Printf("github: event %s repo=%s action=%s delivery=%s", eventName, record.Repo, record.Action, delivery)
	if eventName == "push" && payload.Ref == "refs/heads/main" && payload.After != "" && s.onPush != nil {
		go s.onPush(payload.Repository.FullName, payload.After)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func githubEventSummary(eventName, action, ref, repo string, prNumber int, prTitle string, prMerged bool, runName, conclusion, headBranch, status string) string {
	switch eventName {
	case "push":
		if ref != "" {
			return "push " + ref
		}
		return "push"
	case "pull_request":
		merged := ""
		if prMerged {
			merged = " (merged)"
		}
		if prNumber > 0 {
			return fmt.Sprintf("PR #%d %s%s: %s", prNumber, action, merged, truncate(prTitle, 80))
		}
		return "pull_request " + action
	case "workflow_run":
		result := conclusion
		if result == "" {
			result = status
		}
		branch := ""
		if headBranch != "" {
			branch = " on " + headBranch
		}
		return fmt.Sprintf("%s: %s%s", truncate(runName, 60), result, branch)
	case "installation", "installation_repositories":
		return eventName + " " + action
	default:
		if action != "" {
			return eventName + " " + action
		}
		return eventName
	}
}
