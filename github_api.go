package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type cachedInstallationToken struct {
	Token     string
	ExpiresAt time.Time
}

type githubAPIError struct {
	Status  int
	Message string
}

func (e *githubAPIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("GitHub API returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("GitHub API returned HTTP %d: %s", e.Status, e.Message)
}

func githubStatus(err error) int {
	var apiErr *githubAPIError
	if errors.As(err, &apiErr) {
		return apiErr.Status
	}
	return 0
}

func b64url(raw []byte) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (s *githubAppService) appJWT() (string, error) {
	credentials := s.currentCredentials()
	if credentials == nil || credentials.PrivateKey == "" {
		return "", errors.New("GitHub App private key is not configured")
	}
	block, _ := pem.Decode([]byte(credentials.PrivateKey))
	if block == nil {
		return "", errors.New("GitHub App private key is not valid PEM")
	}
	var rsaKey *rsa.PrivateKey
	if parsed, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		rsaKey = parsed
	} else if parsedAny, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, ok := parsedAny.(*rsa.PrivateKey)
		if !ok {
			return "", errors.New("GitHub App private key is not RSA")
		}
		rsaKey = key
	} else {
		return "", fmt.Errorf("parse GitHub App private key: %w", err)
	}
	now := time.Now()
	header := b64url([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payload, err := json.Marshal(map[string]any{
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": credentials.AppID,
	})
	if err != nil {
		return "", err
	}
	unsigned := header + "." + b64url(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + b64url(signature), nil
}

func (s *githubAppService) doGitHub(ctx context.Context, token, method, apiPath string, payload any) ([]byte, int, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.apiBase+apiPath, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &apiErr)
		return raw, resp.StatusCode, &githubAPIError{Status: resp.StatusCode, Message: truncate(strings.TrimSpace(apiErr.Message), 300)}
	}
	return raw, resp.StatusCode, nil
}

func (s *githubAppService) installationIDForApp(ctx context.Context) (int64, error) {
	s.apiMu.Lock()
	if s.installationID != 0 {
		id := s.installationID
		s.apiMu.Unlock()
		return id, nil
	}
	s.apiMu.Unlock()
	jwt, err := s.appJWT()
	if err != nil {
		return 0, err
	}
	raw, _, err := s.doGitHub(ctx, jwt, http.MethodGet, "/app/installations?per_page=100", nil)
	if err != nil {
		return 0, err
	}
	var installations []struct {
		ID      int64 `json:"id"`
		Account struct {
			Login string `json:"login"`
		} `json:"account"`
	}
	if err := json.Unmarshal(raw, &installations); err != nil {
		return 0, fmt.Errorf("decode GitHub App installations: %w", err)
	}
	if len(installations) == 0 {
		return 0, errors.New("GitHub App is not installed on any account")
	}
	var chosen int64
	for _, installation := range installations {
		if strings.EqualFold(installation.Account.Login, workspaceOrg) {
			chosen = installation.ID
			break
		}
	}
	if chosen == 0 {
		chosen = installations[0].ID
	}
	s.apiMu.Lock()
	s.installationID = chosen
	s.apiMu.Unlock()
	return chosen, nil
}

func (s *githubAppService) grantedAppPermissions(ctx context.Context) (map[string]string, error) {
	s.apiMu.Lock()
	if s.appPermissions != nil {
		copy := make(map[string]string, len(s.appPermissions))
		for key, value := range s.appPermissions {
			copy[key] = value
		}
		s.apiMu.Unlock()
		return copy, nil
	}
	s.apiMu.Unlock()
	jwt, err := s.appJWT()
	if err != nil {
		return nil, err
	}
	raw, _, err := s.doGitHub(ctx, jwt, http.MethodGet, "/app", nil)
	if err != nil {
		return nil, err
	}
	var app struct {
		Permissions map[string]string `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		return nil, fmt.Errorf("decode GitHub App permissions: %w", err)
	}
	s.apiMu.Lock()
	s.appPermissions = app.Permissions
	copy := make(map[string]string, len(app.Permissions))
	for key, value := range app.Permissions {
		copy[key] = value
	}
	s.apiMu.Unlock()
	return copy, nil
}

func permissionLevel(value string) int {
	switch value {
	case "write":
		return 2
	case "read":
		return 1
	default:
		return 0
	}
}

// missingPermissions reports the requested write permissions that the GitHub
// App has not been granted yet. Empty means the App can perform the action.
func (s *githubAppService) missingPermissions(ctx context.Context, required map[string]string) ([]string, error) {
	granted, err := s.grantedAppPermissions(ctx)
	if err != nil {
		return nil, err
	}
	missing := make([]string, 0)
	for permission, level := range required {
		if permissionLevel(granted[permission]) < permissionLevel(level) {
			missing = append(missing, permission+":"+level)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

func (s *githubAppService) installationToken(ctx context.Context, repositories []string, permissions map[string]string) (string, error) {
	installationID, err := s.installationIDForApp(ctx)
	if err != nil {
		return "", err
	}
	repoSet := map[string]bool{}
	for _, repo := range repositories {
		slug := repoSlug(repo)
		if slug != "" {
			repoSet[slug] = true
		}
	}
	repos := make([]string, 0, len(repoSet))
	for slug := range repoSet {
		repos = append(repos, slug)
	}
	sort.Strings(repos)
	permKeys := make([]string, 0, len(permissions))
	for permission := range permissions {
		permKeys = append(permKeys, permission)
	}
	sort.Strings(permKeys)
	var keyBuilder strings.Builder
	keyBuilder.WriteString(strings.Join(repos, ","))
	keyBuilder.WriteString("|")
	for _, permission := range permKeys {
		keyBuilder.WriteString(permission + "=" + permissions[permission] + ",")
	}
	cacheKey := keyBuilder.String()

	s.apiMu.Lock()
	if cached, ok := s.installationTok[cacheKey]; ok && time.Until(cached.ExpiresAt) > 5*time.Minute {
		s.apiMu.Unlock()
		return cached.Token, nil
	}
	s.apiMu.Unlock()

	desired := map[string]string{}
	for permission, level := range permissions {
		desired[permission] = level
	}
	missing, err := s.missingPermissions(ctx, permissions)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("GitHub App permissions missing: %s", strings.Join(missing, ", "))
	}

	payload := map[string]any{"permissions": desired}
	if len(repos) > 0 {
		payload["repositories"] = repos
	}
	jwt, err := s.appJWT()
	if err != nil {
		return "", err
	}
	raw, _, err := s.doGitHub(ctx, jwt, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installationID), payload)
	if err != nil {
		return "", err
	}
	var created struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.Token == "" {
		return "", errors.New("GitHub installation token response is incomplete")
	}
	if created.ExpiresAt.IsZero() {
		created.ExpiresAt = time.Now().Add(55 * time.Minute)
	}
	s.apiMu.Lock()
	s.installationTok[cacheKey] = cachedInstallationToken{Token: created.Token, ExpiresAt: created.ExpiresAt}
	s.apiMu.Unlock()
	return created.Token, nil
}

// prToken returns a token for Hub-side pull request, check and merge
// operations on managed repositories.
func (s *githubAppService) prToken(ctx context.Context) (string, error) {
	return s.installationToken(ctx, nil, map[string]string{
		"contents":      "write",
		"pull_requests": "write",
		"actions":       "read",
		"checks":        "read",
		"metadata":      "read",
	})
}

// adminToken returns a token for creating repositories from app-template and
// configuring their Actions permissions.
func (s *githubAppService) adminToken(ctx context.Context) (string, error) {
	return s.installationToken(ctx, nil, map[string]string{
		"administration": "write",
		"contents":       "write",
		"workflows":      "write",
		"actions":        "read",
		"metadata":       "read",
	})
}

// taskToken returns a short-lived token scoped to a single repository (plus
// the knowledge repository for post-task capture) with only what git clone,
// fetch and push need. workflow writes are requested only when the App has
// that permission, so ordinary code pushes are not blocked.
func (s *githubAppService) taskToken(ctx context.Context, repoFullName string) (string, error) {
	repos := []string{}
	if repoSlug(repoFullName) != "" {
		repos = append(repos, repoSlug(repoFullName))
	}
	if !strings.EqualFold(repoSlug(repoFullName), knowledgeSlug) {
		repos = append(repos, knowledgeSlug)
	}
	perms := map[string]string{
		"contents":  "write",
		"workflows": "write",
		"metadata":  "read",
	}
	token, err := s.installationToken(ctx, repos, perms)
	if err == nil {
		return token, nil
	}
	var apiErr *githubAPIError
	if errors.As(err, &apiErr) || strings.Contains(err.Error(), "permissions missing") {
		fallback := map[string]string{
			"contents": "write",
			"metadata": "read",
		}
		return s.installationToken(ctx, repos, fallback)
	}
	return "", err
}

func (s *githubAppService) readOnlyToken(ctx context.Context, repositories []string) (string, error) {
	perms := map[string]string{
		"contents":      "read",
		"pull_requests": "read",
		"actions":       "read",
		"checks":        "read",
		"metadata":      "read",
	}
	return s.installationToken(ctx, repositories, perms)
}

type githubRepoInfo struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	HTMLURL       string `json:"html_url"`
}

func (s *githubAppService) getRepo(ctx context.Context, token, fullName string) (githubRepoInfo, error) {
	var info githubRepoInfo
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, "/repos/"+fullName, nil)
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return info, err
	}
	return info, nil
}

func (s *githubAppService) createRepoFromTemplate(ctx context.Context, token, slug string, private bool, description string) (githubRepoInfo, error) {
	var info githubRepoInfo
	payload := map[string]any{
		"owner":                workspaceOrg,
		"name":                 slug,
		"description":          description,
		"private":              private,
		"include_all_branches": false,
	}
	raw, _, err := s.doGitHub(ctx, token, http.MethodPost, "/repos/"+workspaceOrg+"/app-template/generate", payload)
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return info, err
	}
	repo := workspaceOrg + "/" + slug
	_, _, _ = s.doGitHub(ctx, token, http.MethodPut, "/repos/"+repo+"/actions/permissions", map[string]any{
		"enabled":         true,
		"allowed_actions": "all",
	})
	_, _, _ = s.doGitHub(ctx, token, http.MethodPut, "/repos/"+repo+"/actions/permissions/workflow", map[string]any{
		"default_workflow_permissions":     "write",
		"can_approve_pull_request_reviews": true,
	})
	return info, nil
}

type githubPullRequestInfo struct {
	Number    int    `json:"number"`
	HTMLURL   string `json:"html_url"`
	State     string `json:"state"`
	Title     string `json:"title"`
	Merged    bool   `json:"merged"`
	Draft     bool   `json:"draft"`
	Mergeable *bool  `json:"mergeable"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
	Head struct {
		SHA string `json:"sha"`
		Ref string `json:"ref"`
	} `json:"head"`
	MergeCommitSHA string `json:"merge_commit_sha"`
}

func (s *githubAppService) listOpenPullRequests(ctx context.Context, token, repo string) ([]githubPullRequestInfo, error) {
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, "/repos/"+repo+"/pulls?state=open&per_page=50", nil)
	if err != nil {
		return nil, err
	}
	var out []githubPullRequestInfo
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *githubAppService) findOpenPullRequest(ctx context.Context, token, repo, branch string) (githubPullRequestInfo, bool, error) {
	var out githubPullRequestInfo
	query := "/repos/" + repo + "/pulls?state=open&per_page=20&head=" + url.QueryEscape(workspaceOrg+":"+branch)
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, query, nil)
	if err != nil {
		return out, false, err
	}
	var pulls []githubPullRequestInfo
	if err := json.Unmarshal(raw, &pulls); err != nil {
		return out, false, err
	}
	for _, pull := range pulls {
		if pull.Head.Ref == branch || branch == "" {
			return pull, true, nil
		}
	}
	if len(pulls) > 0 {
		return pulls[0], true, nil
	}
	return out, false, nil
}

func (s *githubAppService) createPullRequest(ctx context.Context, token, repo, title, head, base, body string) (githubPullRequestInfo, error) {
	var out githubPullRequestInfo
	raw, _, err := s.doGitHub(ctx, token, http.MethodPost, "/repos/"+repo+"/pulls", map[string]any{
		"title": title,
		"head":  head,
		"base":  base,
		"body":  body,
	})
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

func (s *githubAppService) getPullRequest(ctx context.Context, token, repo string, number int) (githubPullRequestInfo, error) {
	var out githubPullRequestInfo
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", repo, number), nil)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

func (s *githubAppService) mergePullRequest(ctx context.Context, token, repo string, number int, headSHA string) (string, bool, error) {
	payload := map[string]any{"merge_method": "squash"}
	if headSHA != "" {
		payload["sha"] = headSHA
	}
	raw, _, err := s.doGitHub(ctx, token, http.MethodPut, fmt.Sprintf("/repos/%s/pulls/%d/merge", repo, number), payload)
	if err != nil {
		return "", false, err
	}
	var merged struct {
		Merged  bool   `json:"merged"`
		SHA     string `json:"sha"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &merged); err != nil {
		return "", false, err
	}
	return merged.SHA, merged.Merged, nil
}

func (s *githubAppService) commentPullRequest(ctx context.Context, token, repo string, number int, body string) error {
	_, _, err := s.doGitHub(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%d/comments", repo, number), map[string]any{"body": body})
	return err
}

type githubChecksSummary struct {
	Total   int
	Passed  int
	Failed  int
	Pending int
	Details []string
}

func (c githubChecksSummary) Complete() bool {
	return c.Total > 0 && c.Pending == 0
}

func (c githubChecksSummary) Success() bool {
	return c.Total > 0 && c.Pending == 0 && c.Failed == 0
}

func isFailureConclusion(conclusion string) bool {
	switch strings.ToLower(strings.TrimSpace(conclusion)) {
	case "failure", "cancelled", "timed_out", "action_required", "startup_failure", "stale":
		return true
	default:
		return false
	}
}

func (s *githubAppService) commitChecks(ctx context.Context, token, repo, ref string) (githubChecksSummary, error) {
	summary := githubChecksSummary{}
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/check-runs?per_page=100", repo, url.PathEscape(ref)), nil)
	if err != nil {
		return summary, err
	}
	var runs struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(raw, &runs); err != nil {
		return summary, err
	}
	for _, run := range runs.CheckRuns {
		summary.Total++
		label := run.Name
		if run.Conclusion != "" {
			label += ": " + run.Conclusion
		} else {
			label += ": " + run.Status
		}
		summary.Details = append(summary.Details, label)
		if strings.ToLower(run.Status) != "completed" {
			summary.Pending++
			continue
		}
		if isFailureConclusion(run.Conclusion) {
			summary.Failed++
			continue
		}
		summary.Passed++
	}
	rawStatus, _, err := s.doGitHub(ctx, token, http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/status", repo, url.PathEscape(ref)), nil)
	if err == nil {
		var status struct {
			Statuses []struct {
				Context string `json:"context"`
				State   string `json:"state"`
			} `json:"statuses"`
		}
		if json.Unmarshal(rawStatus, &status) == nil {
			for _, item := range status.Statuses {
				summary.Total++
				label := item.Context + ": " + item.State
				summary.Details = append(summary.Details, label)
				switch strings.ToLower(item.State) {
				case "success":
					summary.Passed++
				case "pending":
					summary.Pending++
				default:
					summary.Failed++
				}
			}
		}
	}
	if len(summary.Details) > 20 {
		summary.Details = summary.Details[:20]
	}
	return summary, nil
}
