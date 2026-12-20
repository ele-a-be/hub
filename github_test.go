package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testWebhookSignature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func writeTestAppCredentials(t *testing.T, path string) githubAppCredentials {
	t.Helper()
	credentials := githubAppCredentials{
		AppID:         1234,
		Slug:          "ele-a-be-hub-test",
		Name:          "ele-a-be Hub",
		WebhookSecret: "whsec-test",
		HTMLURL:       "https://github.com/apps/ele-a-be-hub-test",
	}
	raw, _ := json.Marshal(credentials)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	return credentials
}

func TestGitHubManifestAndCallbackConversion(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	conversionServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/app-manifests/code123/conversions" {
			t.Errorf("unexpected conversion request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("missing Accept header")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":             4242,
			"slug":           "ele-a-be-hub-test",
			"name":           "ele-a-be Hub",
			"client_id":      "Iv1.test",
			"client_secret":  "client-secret",
			"webhook_secret": "whsec-test",
			"pem":            "-----BEGIN RSA PRIVATE KEY-----\ntest\n-----END RSA PRIVATE KEY-----",
			"html_url":       "https://github.com/apps/ele-a-be-hub-test",
		})
	}))
	defer conversionServer.Close()

	appFile := filepath.Join(t.TempDir(), "github-app.json")
	service, err := newGitHubAppService(store, config{
		origin:           "https://hub.tail.test",
		githubAppFile:    appFile,
		githubAPIBase:    conversionServer.URL,
		githubWebhookURL: "https://deploy.test/api/github/webhook",
	})
	if err != nil {
		t.Fatalf("newGitHubAppService: %v", err)
	}

	// Manifest endpoint returns a GitHub form POST target and manifest.
	recorder := httptest.NewRecorder()
	service.handleManifest(recorder, httptest.NewRequest(http.MethodPost, "/api/github/app/manifest", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("manifest status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var manifestResponse struct {
		ActionURL string         `json:"action_url"`
		Manifest  map[string]any `json:"manifest"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &manifestResponse); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if !strings.HasPrefix(manifestResponse.ActionURL, "https://github.com/settings/apps/new?state=") {
		t.Fatalf("unexpected action_url: %q", manifestResponse.ActionURL)
	}
	hookAttributes, _ := manifestResponse.Manifest["hook_attributes"].(map[string]any)
	if hookAttributes["url"] != "https://deploy.test/api/github/webhook" || hookAttributes["active"] != true {
		t.Fatalf("unexpected hook_attributes: %+v", hookAttributes)
	}
	if manifestResponse.Manifest["redirect_url"] != "https://hub.tail.test/github/app/callback" || manifestResponse.Manifest["public"] != false {
		t.Fatalf("unexpected manifest fields: %+v", manifestResponse.Manifest)
	}
	actionURL, err := url.Parse(manifestResponse.ActionURL)
	if err != nil {
		t.Fatalf("parse action_url: %v", err)
	}
	state := actionURL.Query().Get("state")
	if state == "" {
		t.Fatalf("missing manifest state")
	}

	// GitHub redirects the browser back with code + state; Hub exchanges it.
	callback := httptest.NewRequest(http.MethodGet, "/github/app/callback?code=code123&state="+url.QueryEscape(state), nil)
	callbackRecorder := httptest.NewRecorder()
	service.handleCallback(callbackRecorder, callback)
	if callbackRecorder.Code != http.StatusSeeOther || callbackRecorder.Header().Get("Location") != "/?github_app=configured" {
		t.Fatalf("callback = %d location=%q body=%s", callbackRecorder.Code, callbackRecorder.Header().Get("Location"), callbackRecorder.Body.String())
	}
	info, err := os.Stat(appFile)
	if err != nil {
		t.Fatalf("credentials file not written: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials mode = %o, want 600", info.Mode().Perm())
	}
	if service.status().Configured != true || service.status().AppID != 4242 || service.status().InstallURL != "https://github.com/apps/ele-a-be-hub-test/installations/new" {
		t.Fatalf("unexpected configured status: %+v", service.status())
	}

	// State is single-use and re-creating a configured app is refused.
	replay := httptest.NewRecorder()
	service.handleCallback(replay, httptest.NewRequest(http.MethodGet, "/github/app/callback?code=code123&state="+url.QueryEscape(state), nil))
	if replay.Code != http.StatusBadRequest {
		t.Fatalf("replayed state status = %d, want 400", replay.Code)
	}
	conflict := httptest.NewRecorder()
	service.handleManifest(conflict, httptest.NewRequest(http.MethodPost, "/api/github/app/manifest", nil))
	if conflict.Code != http.StatusConflict {
		t.Fatalf("manifest while configured status = %d, want 409", conflict.Code)
	}
}

func TestGitHubWebhookVerificationAndEventRecording(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	appFile := filepath.Join(t.TempDir(), "github-app.json")
	credentials := writeTestAppCredentials(t, appFile)
	service, err := newGitHubAppService(store, config{githubAppFile: appFile, githubWebhookURL: "https://deploy.test/api/github/webhook"})
	if err != nil {
		t.Fatalf("newGitHubAppService: %v", err)
	}

	pushBody := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"ele-a-be/hello"},"sender":{"login":"lucas"}}`)
	pushRequest := httptest.NewRequest(http.MethodPost, "/api/github/webhook", strings.NewReader(string(pushBody)))
	pushRequest.Header.Set("X-GitHub-Event", "push")
	pushRequest.Header.Set("X-GitHub-Delivery", "delivery-1")
	pushRequest.Header.Set("X-Hub-Signature-256", testWebhookSignature(pushBody, credentials.WebhookSecret))
	pushRecorder := httptest.NewRecorder()
	service.handleWebhook(pushRecorder, pushRequest)
	if pushRecorder.Code != http.StatusAccepted {
		t.Fatalf("push webhook status = %d body=%s", pushRecorder.Code, pushRecorder.Body.String())
	}
	events := store.ListGitHubEvents()
	if len(events) != 1 || events[0].Event != "push" || events[0].Repo != "ele-a-be/hello" || events[0].Ref != "refs/heads/main" || events[0].Actor != "lucas" || events[0].Summary != "push refs/heads/main" {
		t.Fatalf("unexpected stored events: %+v", events)
	}

	// Bad signature is rejected and does not add events.
	badRequest := httptest.NewRequest(http.MethodPost, "/api/github/webhook", strings.NewReader(string(pushBody)))
	badRequest.Header.Set("X-GitHub-Event", "push")
	badRequest.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	badRecorder := httptest.NewRecorder()
	service.handleWebhook(badRecorder, badRequest)
	if badRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature status = %d, want 401", badRecorder.Code)
	}
	if len(store.ListGitHubEvents()) != 1 {
		t.Fatalf("bad signature added an event")
	}

	// ping is acknowledged without recording an event.
	pingBody := []byte(`{"zen":"keep it logically awesome"}`)
	pingRequest := httptest.NewRequest(http.MethodPost, "/api/github/webhook", strings.NewReader(string(pingBody)))
	pingRequest.Header.Set("X-GitHub-Event", "ping")
	pingRequest.Header.Set("X-GitHub-Delivery", "delivery-ping")
	pingRequest.Header.Set("X-Hub-Signature-256", testWebhookSignature(pingBody, credentials.WebhookSecret))
	pingRecorder := httptest.NewRecorder()
	service.handleWebhook(pingRecorder, pingRequest)
	if pingRecorder.Code != http.StatusOK || !strings.Contains(pingRecorder.Body.String(), `"pong":true`) {
		t.Fatalf("ping response = %d %s", pingRecorder.Code, pingRecorder.Body.String())
	}
	if len(store.ListGitHubEvents()) != 1 {
		t.Fatalf("ping should not record an event")
	}

	// Pull request and workflow_run summaries are recorded too.
	prBody := []byte(`{"action":"closed","repository":{"full_name":"ele-a-be/playground"},"sender":{"login":"ele-a-be"},"pull_request":{"number":3,"title":"Add docs","merged":true}}`)
	prRequest := httptest.NewRequest(http.MethodPost, "/api/github/webhook", strings.NewReader(string(prBody)))
	prRequest.Header.Set("X-GitHub-Event", "pull_request")
	prRequest.Header.Set("X-GitHub-Delivery", "delivery-2")
	prRequest.Header.Set("X-Hub-Signature-256", testWebhookSignature(prBody, credentials.WebhookSecret))
	prRecorder := httptest.NewRecorder()
	service.handleWebhook(prRecorder, prRequest)
	if prRecorder.Code != http.StatusAccepted {
		t.Fatalf("pull_request webhook status = %d", prRecorder.Code)
	}
	events = store.ListGitHubEvents()
	if len(events) != 2 || !strings.Contains(events[0].Summary, "PR #3 closed (merged): Add docs") {
		t.Fatalf("unexpected PR event: %+v", events[0])
	}

	// Unconfigured service rejects webhooks with 503.
	unconfiguredStore, _ := newStore(t.TempDir())
	unconfigured, err := newGitHubAppService(unconfiguredStore, config{githubAppFile: filepath.Join(t.TempDir(), "missing.json")})
	if err != nil {
		t.Fatalf("newGitHubAppService unconfigured: %v", err)
	}
	unconfiguredRecorder := httptest.NewRecorder()
	unconfigured.handleWebhook(unconfiguredRecorder, httptest.NewRequest(http.MethodPost, "/api/github/webhook", strings.NewReader("{}")))
	if unconfiguredRecorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured webhook status = %d, want 503", unconfiguredRecorder.Code)
	}
}

func TestGitHubEventSummary(t *testing.T) {
	if got := githubEventSummary("workflow_run", "completed", "", "ele-a-be/hello", 0, "", false, "Preview", "success", "main", "completed"); got != "Preview: success on main" {
		t.Fatalf("workflow summary = %q", got)
	}
	if got := githubEventSummary("installation", "created", "", "", 0, "", false, "", "", "", ""); got != "installation created" {
		t.Fatalf("installation summary = %q", got)
	}
}
