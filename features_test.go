package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newFeatureTestManager(t *testing.T) (*TaskManager, *Store) {
	t.Helper()
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	if err := store.EnsureRepos(defaultManagedRepos("")); err != nil {
		t.Fatalf("EnsureRepos: %v", err)
	}
	manager := &TaskManager{
		store:     store,
		workers:   routingWorkerManager(),
		cfg:       config{secretsDir: t.TempDir()},
		resources: func() hostResources { return hostResources{AvailableMB: 1500, Load1: 0.1} },
	}
	manager.queuedAlert = manager.notifyQueued
	return manager, store
}

func TestModelRefAlwaysFlashMax(t *testing.T) {
	for _, profile := range []string{"flash", "pro", ""} {
		ref := modelRef(profile)
		if ref["id"] != "deepseek-v4.1-flash" || ref["providerID"] != "opencode-go" || ref["variant"] != "max" {
			t.Fatalf("modelRef(%q) = %#v", profile, ref)
		}
	}
}

func TestResolveRepoSelection(t *testing.T) {
	repos := defaultManagedRepos("")
	cases := []struct {
		name      string
		requested string
		prompt    string
		wantSlug  string
		ambiguous bool
		matches   int
		expectErr bool
	}{
		{"auto unique", "auto", "Fix the hub dashboard", "hub", false, 1, false},
		{"auto knowledge", "", "Repair the knowledge lint workflow", "knowledge", false, 1, false},
		{"auto generic", "auto", "Answer a general question", "", false, 0, false},
		{"auto ambiguous", "auto", "sync knowledge and hub docs", "", true, 2, false},
		{"explicit slug", "nixos", "anything", "nixos", false, 1, false},
		{"explicit full name", "ele-a-be/hub", "anything", "hub", false, 1, false},
		{"generic keyword", "generic", "anything", "", false, 0, false},
		{"unknown", "does-not-exist", "anything", "", false, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, matches, ambiguous, err := resolveRepoSelection(repos, tc.requested, tc.prompt)
			if tc.expectErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ambiguous != tc.ambiguous || len(matches) != tc.matches {
				t.Fatalf("ambiguous=%v matches=%d, want %v/%d", ambiguous, len(matches), tc.ambiguous, tc.matches)
			}
			got := ""
			if repo != nil {
				got = repo.Slug
			}
			if got != tc.wantSlug {
				t.Fatalf("slug = %q, want %q", got, tc.wantSlug)
			}
		})
	}
}

func postTask(t *testing.T, manager *TaskManager, body string) (*httptest.ResponseRecorder, TaskRecord, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
	rec := httptest.NewRecorder()
	manager.handleCreateTask(rec, req)
	var response struct {
		Task  TaskRecord `json:"task"`
		Error string     `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &response)
	return rec, response.Task, response.Error
}

func TestHandleCreateTaskRepoResolutionAndModel(t *testing.T) {
	manager, store := newFeatureTestManager(t)

	rec, task, _ := postTask(t, manager, `{"title":"Fix hub","prompt":"Fix the hub health check","repo":"auto","model":"pro","agent":"build","worker_class":"auto"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if task.Repo != "ele-a-be/hub" || task.Directory != workspaceRoot+"/hub" || !strings.HasPrefix(task.Branch, "agent/tsk_") {
		t.Fatalf("unexpected task repo/dir/branch: %+v", task)
	}
	if task.Model != "flash" {
		t.Fatalf("model = %q, want flash", task.Model)
	}

	rec, _, errText := postTask(t, manager, `{"prompt":"sync knowledge and hub docs","repo":"auto","agent":"build"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(errText, "knowledge") || !strings.Contains(errText, "hub") {
		t.Fatalf("ambiguous build: status=%d err=%q", rec.Code, errText)
	}

	rec, plan, _ := postTask(t, manager, `{"prompt":"sync knowledge and hub docs","repo":"auto","agent":"plan"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ambiguous plan status = %d body=%s", rec.Code, rec.Body.String())
	}
	if plan.Repo != "" || plan.Directory != workspaceRoot || !plan.PlanAmbiguous || plan.WorkerClass != "heavy" {
		t.Fatalf("unexpected ambiguous plan: %+v", plan)
	}

	rec, generic, _ := postTask(t, manager, `{"prompt":"General research","repo":"generic","agent":"build"}`)
	if rec.Code != http.StatusCreated || generic.Directory != workspaceRoot || generic.Repo != "" || generic.Branch != "" {
		t.Fatalf("unexpected generic task: status=%d %+v", rec.Code, generic)
	}

	// Legacy /home/lucas maps to generic while arbitrary paths are rejected.
	rec, legacy, _ := postTask(t, manager, `{"prompt":"Legacy generic","directory":"/home/lucas","agent":"build"}`)
	if rec.Code != http.StatusCreated || legacy.Directory != workspaceRoot {
		t.Fatalf("legacy generic: status=%d %+v", rec.Code, legacy)
	}
	rec, _, _ = postTask(t, manager, `{"prompt":"Bad path","directory":"/etc","agent":"build"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad directory status = %d", rec.Code)
	}

	now := time.Now().UTC()
	planSource := TaskRecord{
		ID: "tsk_plan1", Title: "New dashboard", Prompt: "Build a dashboard", Directory: workspaceRoot,
		Model: "flash", Agent: "plan", Status: "completed", Repo: "ele-a-be/hub",
		Summary: "Structured plan with steps.", CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateTask(planSource); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	rec, built, _ := postTask(t, manager, `{"from_plan_id":"tsk_plan1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("from plan status = %d body=%s", rec.Code, rec.Body.String())
	}
	if built.Agent != "build" || built.Repo != "ele-a-be/hub" || built.Directory != workspaceRoot+"/hub" ||
		!strings.Contains(built.Prompt, "Structured plan with steps.") || built.Branch == "" || built.Model != "flash" {
		t.Fatalf("unexpected plan build task: %+v", built)
	}
}

func TestFormValidationAndRepoDetection(t *testing.T) {
	fields := json.RawMessage(`[
		{"key":"goal","type":"string","title":"Goal","required":true,"options":[{"value":"a","label":"A"},{"value":"b","label":"B"}],"custom":true},
		{"key":"targets","type":"multiselect","title":"Targets","required":true,"options":[{"value":"x","label":"X"},{"value":"y","label":"Y"}],"custom":true,"minItems":1},
		{"key":"needle","type":"boolean","title":"Needle"}
	]`)
	if err := validateFormAnswer(fields, json.RawMessage(`{"goal":"a","targets":["x"],"needle":true}`)); err != nil {
		t.Fatalf("valid answer rejected: %v", err)
	}
	if err := validateFormAnswer(fields, json.RawMessage(`{"goal":"free text","targets":["y","extra"],"needle":false}`)); err != nil {
		t.Fatalf("custom answers rejected: %v", err)
	}
	mustFail := []string{
		`{"targets":["x"]}`,
		`{"goal":"a","targets":[]}`,
		`{"goal":"a","targets":["x"],"needle":"yes"}`,
		`{"goal":"a","targets":["x"],"extra":"boom"}`,
	}
	for _, body := range mustFail {
		if err := validateFormAnswer(fields, json.RawMessage(body)); err == nil {
			t.Fatalf("expected error for %s", body)
		}
	}
	strictFields := json.RawMessage(`[{"key":"choice","type":"string","required":true,"options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]}]`)
	if err := validateFormAnswer(strictFields, json.RawMessage(`{"choice":"c"}`)); err == nil {
		t.Fatalf("unknown option should be rejected without custom")
	}
	if err := validateFormAnswer(strictFields, json.RawMessage(`{"choice":"a"}`)); err != nil {
		t.Fatalf("valid option rejected: %v", err)
	}

	manager, _ := newFeatureTestManager(t)
	repo, ok := manager.detectRepoFromFormAnswer(json.RawMessage(`{"repo":"knowledge"}`))
	if !ok || repo.Slug != "knowledge" {
		t.Fatalf("detect knowledge: ok=%v repo=%+v", ok, repo)
	}
	repo, ok = manager.detectRepoFromFormAnswer(json.RawMessage(`{"repo":"Please fix the hub dashboard"}`))
	if !ok || repo.Slug != "hub" {
		t.Fatalf("detect hub from free text: ok=%v repo=%+v", ok, repo)
	}
	if _, ok := manager.detectRepoFromFormAnswer(json.RawMessage(`{"repo":"knowledge and hub"}`)); ok {
		t.Fatalf("ambiguous repo answer should not resolve")
	}
	if _, ok := manager.detectRepoFromFormAnswer(json.RawMessage(`{"repo":"generic"}`)); ok {
		t.Fatalf("generic answer should not resolve a repo")
	}
}

func mockWorkerServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *WorkerManager) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("testpw\n"), 0o600); err != nil {
		t.Fatalf("write pw: %v", err)
	}
	manager := newWorkerManager([]workerConfig{{ID: "test-worker", Name: "Test", Kind: "heavy", URL: server.URL, PasswordFile: pw}})
	return server, manager
}

func TestFormHandlersForwardToWorker(t *testing.T) {
	var replyPayload map[string]any
	var cancelQuery string
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/session/sess1/form/frm_1/reply":
			_ = json.NewDecoder(r.Body).Decode(&replyPayload)
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"id": "frm_1"}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/session/sess1/form/frm_2":
			cancelQuery = r.URL.Query().Get("message")
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"id": "frm_2"}})
		default:
			http.NotFound(w, r)
		}
	})
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	manager := &TaskManager{store: store, workers: workers, cfg: config{secretsDir: t.TempDir()}}
	fields := json.RawMessage(`[{"key":"q0","type":"string","title":"Pick","required":true,"options":[{"value":"a","label":"A"},{"value":"b","label":"B"}],"custom":true}]`)
	now := time.Now().UTC()
	task := TaskRecord{
		ID: "tsk_form", Title: "Plan", Prompt: "p", Directory: workspaceRoot, Model: "flash", Agent: "plan",
		WorkerID: "test-worker", SessionID: "sess1", Status: "waiting", Repo: "ele-a-be/hub",
		PendingForm: &PendingForm{ID: "frm_1", Title: "Questions", Fields: fields, AskedAt: now},
		CreatedAt:   now, UpdatedAt: now,
	}
	if err := store.CreateTask(task); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_form/form/reply", strings.NewReader(`{"answer":{"q0":"b"}}`))
	req.SetPathValue("id", "tsk_form")
	rec := httptest.NewRecorder()
	manager.handleFormReply(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reply status=%d body=%s", rec.Code, rec.Body.String())
	}
	updated, _ := store.GetTask("tsk_form")
	if updated.PendingForm != nil || updated.Status != "running" || len(updated.FormHistory) != 1 || updated.FormHistory[0].Status != "answered" {
		t.Fatalf("unexpected task after reply: %+v", updated)
	}
	if answer, _ := replyPayload["answer"].(map[string]any); answer["q0"] != "b" {
		t.Fatalf("worker received payload %#v", replyPayload)
	}

	// Invalid required answer is rejected before calling the worker.
	task.PendingForm = &PendingForm{ID: "frm_1", Title: "Questions", Fields: fields, AskedAt: now}
	task.Status = "waiting"
	_, _ = store.UpdateTask("tsk_form", func(r *TaskRecord) error {
		r.PendingForm = task.PendingForm
		r.Status = "waiting"
		return nil
	})
	badReq := httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_form/form/reply", strings.NewReader(`{"answer":{"q0":""}}`))
	badReq.SetPathValue("id", "tsk_form")
	badRec := httptest.NewRecorder()
	manager.handleFormReply(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid answer status=%d", badRec.Code)
	}

	// Cancel path.
	_, _ = store.UpdateTask("tsk_form", func(r *TaskRecord) error {
		r.PendingForm = &PendingForm{ID: "frm_2", Title: "More", Fields: fields, AskedAt: now}
		r.Status = "waiting"
		return nil
	})
	cancelReq := httptest.NewRequest(http.MethodPost, "/api/tasks/tsk_form/form/cancel", strings.NewReader(`{"message":"skip it"}`))
	cancelReq.SetPathValue("id", "tsk_form")
	cancelRec := httptest.NewRecorder()
	manager.handleFormCancel(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s", cancelRec.Code, cancelRec.Body.String())
	}
	if cancelQuery != "skip it" {
		t.Fatalf("worker cancel message = %q", cancelQuery)
	}
	updated, _ = store.GetTask("tsk_form")
	if updated.PendingForm != nil || updated.FormHistory[len(updated.FormHistory)-1].Status != "cancelled" {
		t.Fatalf("unexpected task after cancel: %+v", updated)
	}
}

func TestPollTaskPendingFormAndPlanAppSpec(t *testing.T) {
	var idle atomic.Bool
	var formPending atomic.Bool
	formPending.Store(true)
	_, workers := mockWorkerServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/sess1/message":
			if idle.Load() {
				writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
					{"id": "m1", "type": "assistant", "content": []map[string]any{{"type": "text", "text": "Plan ready.\n```app-spec\n{\"slug\":\"my-new-app\",\"private\":false,\"description\":\"New app\"}\n```"}}, "time": map[string]any{"created": 1}},
					{"id": "m2", "type": "idle", "outcome": "succeeded", "time": map[string]any{"created": 2}},
				}})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"id": "m1", "type": "assistant", "content": []map[string]any{{"type": "text", "text": "I need a few answers."}}, "time": map[string]any{"created": 1}},
			}})
		case "/api/session/sess1/form":
			if formPending.Load() {
				writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{{
					"id": "frm_1", "sessionID": "sess1", "title": "A few questions",
					"fields": []map[string]any{{"key": "q0", "type": "string", "title": "Goal", "required": true}},
				}}})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": []any{}})
		case "/api/session/sess1/permission":
			writeJSON(w, http.StatusOK, map[string]any{"data": []any{}})
		default:
			http.NotFound(w, r)
		}
	})
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	manager := &TaskManager{store: store, workers: workers, cfg: config{secretsDir: t.TempDir()}}
	now := time.Now().UTC()
	task := TaskRecord{
		ID: "tsk_plan", Title: "Plan something", Prompt: "Build an app", Directory: workspaceRoot,
		Model: "flash", Agent: "plan", WorkerID: "test-worker", SessionID: "sess1", Status: "running",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateTask(task); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	manager.pollTask(context.Background(), task)
	updated, _ := store.GetTask("tsk_plan")
	if updated.Status != "waiting" || updated.PendingForm == nil || updated.PendingForm.ID != "frm_1" || updated.PendingForm.NotifiedAt == nil {
		t.Fatalf("form polling: %+v", updated)
	}
	idle.Store(true)
	formPending.Store(false)
	manager.pollTask(context.Background(), updated)
	done, _ := store.GetTask("tsk_plan")
	if done.Status != "completed" || done.PendingForm != nil || len(done.FormHistory) != 1 || done.ProposedApp == nil || done.ProposedApp.Slug != "my-new-app" {
		t.Fatalf("plan completion: %+v", done)
	}
}

func writeTestGitHubAppFile(t *testing.T) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	creds := map[string]any{
		"app_id": 123, "slug": "test-app", "name": "Test App", "webhook_secret": "secret", "private_key": string(block),
	}
	raw, _ := json.Marshal(creds)
	path := filepath.Join(t.TempDir(), "github-app.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write creds: %v", err)
	}
	return path, key
}

func TestGitHubAppJWTAndScopedInstallationTokens(t *testing.T) {
	appFile, _ := writeTestGitHubAppFile(t)
	var tokenCalls atomic.Int32
	var lastPayload map[string]any
	var lastAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/app":
			writeJSON(w, http.StatusOK, map[string]any{"permissions": map[string]string{
				"contents": "read", "pull_requests": "read", "actions": "read", "checks": "read", "metadata": "read",
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/app/installations":
			lastAuth = r.Header.Get("Authorization")
			writeJSON(w, http.StatusOK, []map[string]any{{"id": 77, "account": map[string]any{"login": "ele-a-be"}}})
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/77/access_tokens":
			tokenCalls.Add(1)
			_ = json.NewDecoder(r.Body).Decode(&lastPayload)
			writeJSON(w, http.StatusCreated, map[string]any{
				"token": "ghs_test", "expires_at": time.Now().UTC().Add(55 * time.Minute).Format(time.RFC3339),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	store, _ := newStore(t.TempDir())
	_ = store.AddRepo(RepoRecord{FullName: "ele-a-be/knowledge", Slug: "knowledge", Kind: "knowledge"})
	app, err := newGitHubAppService(store, config{githubAPIBase: api.URL, githubAppFile: appFile, githubWebhookURL: "https://example.test/webhook"})
	if err != nil {
		t.Fatalf("newGitHubAppService: %v", err)
	}
	token, err := app.readOnlyToken(context.Background(), []string{"ele-a-be/knowledge"})
	if err != nil {
		t.Fatalf("readOnlyToken: %v", err)
	}
	if token != "ghs_test" || tokenCalls.Load() != 1 {
		t.Fatalf("token=%q calls=%d", token, tokenCalls.Load())
	}
	if !strings.HasPrefix(lastAuth, "Bearer ") {
		t.Fatalf("installation request auth header missing: %q", lastAuth)
	}
	jwtParts := strings.Split(strings.TrimPrefix(lastAuth, "Bearer "), ".")
	if len(jwtParts) != 3 {
		t.Fatalf("expected JWT, got %q", lastAuth)
	}
	payloadRaw, _ := base64.RawURLEncoding.DecodeString(jwtParts[1])
	var claims struct {
		Iss int64 `json:"iss"`
	}
	_ = json.Unmarshal(payloadRaw, &claims)
	if claims.Iss != 123 {
		t.Fatalf("jwt iss = %d", claims.Iss)
	}
	repos, _ := lastPayload["repositories"].([]any)
	if len(repos) != 1 || repos[0] != "knowledge" {
		t.Fatalf("repositories payload = %#v", lastPayload["repositories"])
	}
	// Second call uses the cache.
	if _, err := app.readOnlyToken(context.Background(), []string{"knowledge"}); err != nil {
		t.Fatalf("cached token: %v", err)
	}
	if tokenCalls.Load() != 1 {
		t.Fatalf("token cache miss, calls=%d", tokenCalls.Load())
	}
	// Write permission is rejected with an actionable error.
	_, err = app.taskToken(context.Background(), "ele-a-be/hub")
	if err == nil || !strings.Contains(err.Error(), "contents:write") && !strings.Contains(err.Error(), "permissions missing") {
		t.Fatalf("expected missing write permission error, got %v", err)
	}
}

func TestGitHubMcpProxyReadOnlyAndAuth(t *testing.T) {
	appFile, _ := writeTestGitHubAppFile(t)
	var tokenCalls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/app":
			writeJSON(w, http.StatusOK, map[string]any{"permissions": map[string]string{
				"contents": "read", "pull_requests": "read", "actions": "read", "checks": "read", "metadata": "read",
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/app/installations":
			writeJSON(w, http.StatusOK, []map[string]any{{"id": 77, "account": map[string]any{"login": "ele-a-be"}}})
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/77/access_tokens":
			tokenCalls.Add(1)
			writeJSON(w, http.StatusCreated, map[string]any{"token": "ghs_mcp", "expires_at": time.Now().UTC().Add(time.Hour).Format(time.RFC3339)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	var upstreamCalls atomic.Int32
	var upstreamAuth, upstreamReadonly, upstreamToolsets string
	var upstreamBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		upstreamAuth = r.Header.Get("Authorization")
		upstreamReadonly = r.Header.Get("X-MCP-Readonly")
		upstreamToolsets = r.Header.Get("X-MCP-Toolsets")
		raw, _ := io.ReadAll(r.Body)
		upstreamBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"ok": true}})
	}))
	defer upstream.Close()
	store, _ := newStore(t.TempDir())
	_ = store.EnsureRepos(defaultManagedRepos(""))
	app, err := newGitHubAppService(store, config{githubAPIBase: api.URL, githubAppFile: appFile, githubWebhookURL: "https://example.test/webhook"})
	if err != nil {
		t.Fatalf("newGitHubAppService: %v", err)
	}
	tokenFile := filepath.Join(t.TempDir(), "github_mcp_token")
	_ = os.WriteFile(tokenFile, []byte("mcp-worker-secret\n"), 0o600)
	cfg := config{githubMcpTokenFile: tokenFile, githubMcpURL: upstream.URL}
	handler := app.mcpHandler(cfg)

	call := func(token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/github/mcp", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}
	if rec := call("wrong", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token status=%d", rec.Code)
	}
	rec := call("mcp-worker-secret", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delete_repository","arguments":{}}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "read-only") || upstreamCalls.Load() != 0 {
		t.Fatalf("mutating tool not blocked: code=%d body=%s upstream=%d", rec.Code, rec.Body.String(), upstreamCalls.Load())
	}
	rec = call("mcp-worker-secret", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_file_contents","arguments":{"path":"README.md"}}}`)
	if rec.Code != http.StatusOK || upstreamCalls.Load() != 1 {
		t.Fatalf("read tool not proxied: code=%d upstream=%d body=%s", rec.Code, upstreamCalls.Load(), rec.Body.String())
	}
	if upstreamAuth != "Bearer ghs_mcp" || upstreamReadonly != "true" || !strings.Contains(upstreamToolsets, "repos") || !strings.Contains(upstreamBody, "get_file_contents") {
		t.Fatalf("upstream headers/body: auth=%q readonly=%q toolsets=%q body=%s", upstreamAuth, upstreamReadonly, upstreamToolsets, upstreamBody)
	}
	if tokenCalls.Load() != 1 {
		t.Fatalf("token cache calls=%d", tokenCalls.Load())
	}
}

func TestCommitChecksSummary(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/ele-a-be/hub/commits/abc/check-runs":
			writeJSON(w, http.StatusOK, map[string]any{"check_runs": []map[string]any{
				{"name": "build", "status": "completed", "conclusion": "success"},
				{"name": "lint", "status": "completed", "conclusion": "skipped"},
				{"name": "preview", "status": "in_progress", "conclusion": ""},
			}})
		case "/repos/ele-a-be/hub/commits/abc/status":
			writeJSON(w, http.StatusOK, map[string]any{"statuses": []map[string]any{{"context": "ci", "state": "success"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	app := &githubAppService{apiBase: api.URL, client: api.Client()}
	summary, err := app.commitChecks(context.Background(), "tok", "ele-a-be/hub", "abc")
	if err != nil {
		t.Fatalf("commitChecks: %v", err)
	}
	if summary.Total != 4 || summary.Failed != 0 || summary.Pending != 1 || summary.Passed != 3 || summary.Complete() {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestGithubMcpToolReadOnlyAndDependabotLogin(t *testing.T) {
	for _, name := range []string{"get_file_contents", "list_issues", "pull_request_read", "issue_read", "actions_list", "actions_get", "search_code"} {
		if !githubMcpToolIsReadOnly(name) {
			t.Fatalf("read-only tool rejected: %s", name)
		}
	}
	for _, name := range []string{"create_issue", "update_pull_request", "delete_file", "merge_pull_request", "push_files", "fork_repository", "add_label", "rerun_workflow", "set_secret"} {
		if githubMcpToolIsReadOnly(name) {
			t.Fatalf("mutating tool allowed: %s", name)
		}
	}
	for _, login := range []string{"dependabot[bot]", "app/dependabot", "Dependabot"} {
		if !isDependabotLogin(login) {
			t.Fatalf("dependabot login rejected: %s", login)
		}
	}
	if isDependabotLogin("lucas") {
		t.Fatalf("human login treated as dependabot")
	}
}

func TestExtractAppSpecAndReviewVerdict(t *testing.T) {
	text := "Here is the plan.\n```app-spec\n{\"slug\":\"my-app\",\"private\":true,\"description\":\"Demo\"}\n```\nDone."
	spec := extractAppSpec(text)
	if spec == nil || spec.Slug != "my-app" || !spec.Private || spec.Description != "Demo" {
		t.Fatalf("spec = %+v", spec)
	}
	if extractAppSpec("```app-spec\n{\"slug\":\"Bad Slug\"}\n```") != nil {
		t.Fatalf("invalid slug accepted")
	}
	verdict, err := extractReviewVerdict("```json\n{\"approved\":true,\"summary\":\"ok\",\"issues\":[],\"security\":[\"none\"]}\n```")
	if err != nil || !verdict.Approved || verdict.Summary != "ok" {
		t.Fatalf("verdict=%+v err=%v", verdict, err)
	}
	verdict, err = extractReviewVerdict("noise {\"approved\":false,\"summary\":\"needs tests\",\"issues\":[\"add test\"]} trailing")
	if err != nil || verdict.Approved || len(verdict.Issues) != 1 {
		t.Fatalf("verdict=%+v err=%v", verdict, err)
	}
	if _, err := extractReviewVerdict("no json here"); err == nil {
		t.Fatalf("expected parse error")
	}
}
