package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	systemGamingRepo = "ele-a-be/gaming"
	systemTowerdRepo = "ele-a-be/towerd"
	systemHubRepo    = "ele-a-be/hub"
	systemNixosRepo  = "ele-a-be/nixos"
)

var (
	errHostBusy        = errors.New("host busy")
	shaPattern         = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	hostDeployTokenHdr = "Authorization"
)

func systemTarget(repo string) (string, bool) {
	switch strings.ToLower(repoSlug(repo)) {
	case "gaming":
		return "r4tchet", true
	case "towerd":
		return "r4tchet", true
	case "hub":
		return "vps1", true
	case "nixos":
		return "cl4nk", true
	}
	return "", false
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

type SystemDeployManager struct {
	store   *Store
	workers *WorkerManager
	github  *githubAppService
	cfg     config
	notify  func(ctx context.Context, title, body, tag string)
	client  *http.Client

	ensureMu sync.Mutex
	busyMu   sync.Mutex
	busy     map[string]bool
}

func newSystemDeployManager(store *Store, workers *WorkerManager, github *githubAppService, cfg config) *SystemDeployManager {
	return &SystemDeployManager{
		store:   store,
		workers: workers,
		github:  github,
		cfg:     cfg,
		client:  &http.Client{Timeout: 2 * time.Minute},
		busy:    map[string]bool{},
	}
}

func (m *SystemDeployManager) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/system/deployments", auth.RequireAuth(m.handleList))
	mux.HandleFunc("POST /api/system/deployments/{id}/rollback", auth.RequireAuth(m.handleRollback))
}

func (m *SystemDeployManager) handleList(w http.ResponseWriter, _ *http.Request) {
	records := m.store.ListSystemDeployments()
	sort.SliceStable(records, func(i, j int) bool { return records[i].CreatedAt.After(records[j].CreatedAt) })
	if len(records) > 50 {
		records = records[:50]
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": records})
}

func (m *SystemDeployManager) handleRollback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	record, err := m.Rollback(id)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"deployment": record})
}

func (m *SystemDeployManager) hostDeployToken() (string, error) {
	raw, err := os.ReadFile(m.cfg.hostDeployTokenFile)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", errors.New("host deploy token is empty")
	}
	return token, nil
}

func (m *SystemDeployManager) authorizeHostAgent(w http.ResponseWriter, r *http.Request) bool {
	expected, err := m.hostDeployToken()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "host deploy token is not configured")
		return false
	}
	header := strings.TrimSpace(r.Header.Get(hostDeployTokenHdr))
	const prefix = "Bearer "
	provided := ""
	if strings.HasPrefix(header, prefix) {
		provided = strings.TrimSpace(strings.TrimPrefix(header, prefix))
	}
	if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid host deploy token")
		return false
	}
	return true
}

func (m *SystemDeployManager) registerInternalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/internal/host-deploy/next", m.handleHostNext)
	mux.HandleFunc("GET /api/internal/host-deploy/artifact/{sha}", m.handleHostArtifact)
	mux.HandleFunc("POST /api/internal/host-deploy/result", m.handleHostResult)
}

func (m *SystemDeployManager) handleHostNext(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeHostAgent(w, r) {
		return
	}
	records := m.store.ListSystemDeployments()
	var target *SystemDeploymentRecord
	for i := len(records) - 1; i >= 0; i-- {
		rec := records[i]
		if strings.EqualFold(rec.Repo, systemNixosRepo) && rec.Status == "deploying" && rec.AgentResult == nil {
			copy := rec
			target = &copy
			break
		}
	}
	if target == nil {
		writeJSON(w, http.StatusOK, map[string]any{"action": "none"})
		return
	}
	base := strings.TrimRight(m.cfg.deployPublicURL, "/")
	writeJSON(w, http.StatusOK, map[string]any{
		"action":        "deploy",
		"deployment_id": target.ID,
		"sha":           target.SHA,
		"sha256":        target.ArtifactSHA256,
		"url":           base + "/api/internal/host-deploy/artifact/" + target.SHA,
	})
}

func (m *SystemDeployManager) handleHostArtifact(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeHostAgent(w, r) {
		return
	}
	sha := strings.TrimSpace(r.PathValue("sha"))
	if !shaPattern.MatchString(sha) {
		writeError(w, http.StatusBadRequest, "invalid sha")
		return
	}
	path := m.nixosArtifactPath(sha)
	if _, err := os.Stat(path); err != nil {
		writeError(w, http.StatusNotFound, "artifact not found")
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	http.ServeFile(w, r, path)
}

func (m *SystemDeployManager) handleHostResult(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeHostAgent(w, r) {
		return
	}
	var result HostDeployResult
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&result); err != nil {
		writeError(w, http.StatusBadRequest, "invalid host deploy result")
		return
	}
	result.DeploymentID = strings.TrimSpace(result.DeploymentID)
	if result.DeploymentID == "" {
		writeError(w, http.StatusBadRequest, "deployment_id is required")
		return
	}
	if result.FinishedAt.IsZero() {
		result.FinishedAt = time.Now().UTC()
	}
	updated, err := m.store.UpdateSystemDeployment(result.DeploymentID, func(rec *SystemDeploymentRecord) error {
		if !strings.EqualFold(rec.Repo, systemNixosRepo) {
			return errors.New("deployment is not a nixos deployment")
		}
		if result.SHA != "" && rec.SHA != result.SHA {
			return errors.New("result sha does not match deployment")
		}
		if rec.AgentResult == nil {
			copy := result
			rec.AgentResult = &copy
			if result.OK {
				rec.Phase = "host deploy agent finished; verifying health"
			} else {
				rec.Phase = "host deploy agent failed"
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	log.Printf("system-deploy: agent result %s ok=%v error=%s", updated.ID, result.OK, truncate(result.Error, 200))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (m *SystemDeployManager) nixosArtifactPath(sha string) string {
	return filepath.Join(m.cfg.deployStateDir, fmt.Sprintf("nixos-%s.tar.gz", shortSHA(sha)))
}

func (m *SystemDeployManager) notifyDeploy(title, body, tag string) {
	if m.notify == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m.notify(ctx, title, body, tag)
}

// Ensure returns the current deployment record for repo at sha, creating a
// queued deployment when none exists.
func (m *SystemDeployManager) Ensure(repo, sha string) (SystemDeploymentRecord, error) {
	target, ok := systemTarget(repo)
	if !ok {
		return SystemDeploymentRecord{}, fmt.Errorf("repository %s is not system-deployed", repo)
	}
	sha = strings.TrimSpace(sha)
	if !shaPattern.MatchString(sha) {
		return SystemDeploymentRecord{}, fmt.Errorf("invalid commit sha %q", sha)
	}
	full := repoFullName(repoSlug(repo))
	m.ensureMu.Lock()
	defer m.ensureMu.Unlock()
	records := m.store.ListSystemDeployments()
	for i := len(records) - 1; i >= 0; i-- {
		rec := records[i]
		if !strings.EqualFold(rec.Repo, full) || rec.SHA != sha {
			continue
		}
		if rec.Status == "pending" || rec.Status == "deploying" || rec.Status == "running" {
			return rec, nil
		}
		if time.Since(rec.CreatedAt) < 24*time.Hour {
			return rec, nil
		}
	}
	now := time.Now().UTC()
	rec := SystemDeploymentRecord{
		ID:        "sd_" + randomToken(9),
		Repo:      full,
		Target:    target,
		SHA:       sha,
		Status:    "pending",
		Phase:     "queued",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := m.store.CreateSystemDeployment(rec); err != nil {
		return SystemDeploymentRecord{}, err
	}
	log.Printf("system-deploy: queued %s %s (%s) for %s", rec.ID, full, shortSHA(sha), target)
	return rec, nil
}

func (m *SystemDeployManager) Enqueue(repo, sha string) {
	if _, ok := systemTarget(repo); !ok {
		return
	}
	if _, err := m.Ensure(repo, sha); err != nil {
		log.Printf("system-deploy: enqueue %s %s: %v", repo, shortSHA(sha), err)
	}
}

// Rollback queues a deployment of the previous successful revision.
func (m *SystemDeployManager) Rollback(id string) (SystemDeploymentRecord, error) {
	rec, ok := m.store.GetSystemDeployment(id)
	if !ok {
		return SystemDeploymentRecord{}, errors.New("system deployment not found")
	}
	if rec.Status != "running" && rec.Status != "failed" {
		return SystemDeploymentRecord{}, fmt.Errorf("cannot roll back a deployment in status %s", rec.Status)
	}
	var previous *SystemRevision
	for i := len(rec.Revisions) - 1; i >= 0; i-- {
		rev := rec.Revisions[i]
		if rev.SHA != "" && rev.SHA != rec.SHA {
			copy := rev
			previous = &copy
			break
		}
	}
	if previous == nil {
		return SystemDeploymentRecord{}, errors.New("no previous revision available")
	}
	var backups []string
	if strings.EqualFold(rec.Repo, systemGamingRepo) {
		if rec.Status == "running" {
			for i := len(rec.Revisions) - 1; i >= 0; i-- {
				if rec.Revisions[i].SHA == rec.SHA {
					backups = append([]string(nil), rec.Revisions[i].Backups...)
					break
				}
			}
		} else {
			backups = append([]string(nil), rec.RollbackBackups...)
		}
	}
	now := time.Now().UTC()
	rollback := SystemDeploymentRecord{
		ID:              "sd_" + randomToken(9),
		Repo:            rec.Repo,
		Target:          rec.Target,
		SHA:             previous.SHA,
		Status:          "pending",
		Phase:           "rollback queued",
		RollbackOf:      rec.ID,
		Revisions:       append([]SystemRevision(nil), rec.Revisions...),
		RollbackBackups: backups,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := m.store.CreateSystemDeployment(rollback); err != nil {
		return SystemDeploymentRecord{}, err
	}
	log.Printf("system-deploy: rollback %s queued as %s -> %s", rec.ID, rollback.ID, shortSHA(previous.SHA))
	return rollback, nil
}

func (m *SystemDeployManager) Run(ctx context.Context) {
	if err := os.MkdirAll(m.cfg.deployStateDir, 0o750); err != nil {
		log.Printf("system-deploy: create state dir: %v", err)
	}
	m.tick(ctx)
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.tick(ctx)
		}
	}
}

func (m *SystemDeployManager) launch(id string, fn func(context.Context, string)) {
	m.busyMu.Lock()
	if m.busy[id] {
		m.busyMu.Unlock()
		return
	}
	m.busy[id] = true
	m.busyMu.Unlock()
	go func() {
		defer func() {
			m.busyMu.Lock()
			delete(m.busy, id)
			m.busyMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		fn(ctx, id)
	}()
}

func (m *SystemDeployManager) tick(ctx context.Context) {
	records := m.store.ListSystemDeployments()
	now := time.Now().UTC()
	for _, rec := range records {
		switch rec.Status {
		case "pending":
			if rec.NextAttemptAt != nil && now.Before(*rec.NextAttemptAt) {
				continue
			}
			if m.otherRepoActive(records, rec) {
				continue
			}
			id := rec.ID
			m.launch(id, m.attempt)
		case "deploying":
			slug := repoSlug(rec.Repo)
			switch slug {
			case "hub":
				m.pollHubDeploy(ctx, rec)
			case "nixos":
				m.pollNixosDeploy(ctx, rec)
			case "gaming", "towerd":
				if time.Since(rec.UpdatedAt) > 3*time.Minute {
					m.retry(rec.ID, "retrying after interrupted deployment", 5*time.Second, 0)
				}
			}
		}
	}
}

func (m *SystemDeployManager) otherRepoActive(records []SystemDeploymentRecord, rec SystemDeploymentRecord) bool {
	for _, other := range records {
		if other.ID == rec.ID || !strings.EqualFold(other.Repo, rec.Repo) {
			continue
		}
		if other.Status == "deploying" {
			return true
		}
		if other.Status == "pending" && other.CreatedAt.Before(rec.CreatedAt) {
			return true
		}
	}
	return false
}

func (m *SystemDeployManager) update(id string, mutate func(*SystemDeploymentRecord) error) (SystemDeploymentRecord, error) {
	return m.store.UpdateSystemDeployment(id, mutate)
}

func (m *SystemDeployManager) retry(id, message string, delay time.Duration, maxAttempts int) {
	now := time.Now().UTC()
	_, err := m.update(id, func(rec *SystemDeploymentRecord) error {
		if maxAttempts > 0 && rec.Attempts+1 > maxAttempts {
			return fmt.Errorf("attempts exhausted: %s", message)
		}
		rec.Status = "pending"
		rec.Phase = "retrying"
		rec.Error = truncate(message, 800)
		rec.Attempts++
		next := now.Add(delay)
		rec.NextAttemptAt = &next
		return nil
	})
	if err != nil {
		// Attempts exhausted: mark the deployment failed.
		if strings.Contains(err.Error(), "attempts exhausted") {
			m.fail(id, err.Error(), false)
			return
		}
		log.Printf("system-deploy: retry %s: %v", id, err)
		return
	}
	log.Printf("system-deploy: %s retry in %s: %s", id, delay, truncate(message, 200))
}

func (m *SystemDeployManager) fail(id, message string, autoRollback bool) {
	now := time.Now().UTC()
	updated, err := m.update(id, func(rec *SystemDeploymentRecord) error {
		if rec.Status == "failed" || rec.Status == "rolled_back" {
			return nil
		}
		rec.Status = "failed"
		rec.Phase = "failed"
		rec.Error = truncate(message, 1000)
		rec.FinishedAt = &now
		rec.NextAttemptAt = nil
		return nil
	})
	if err != nil {
		log.Printf("system-deploy: fail %s: %v", id, err)
		return
	}
	log.Printf("system-deploy: %s failed: %s", id, truncate(message, 300))
	m.notifyDeploy("System deploy failed: "+updated.Repo,
		fmt.Sprintf("%s at %s failed: %s", updated.Repo, shortSHA(updated.SHA), truncate(message, 500)),
		"sysdeploy-"+updated.ID)
	if autoRollback && updated.RollbackOf == "" {
		rollback, err := m.Rollback(updated.ID)
		if err != nil {
			log.Printf("system-deploy: auto rollback %s unavailable: %v", updated.ID, err)
			return
		}
		log.Printf("system-deploy: auto rollback queued %s for %s", rollback.ID, updated.ID)
		m.notifyDeploy("Rolling back: "+updated.Repo,
			fmt.Sprintf("%s %s failed; rolling back to %s.", updated.Repo, shortSHA(updated.SHA), shortSHA(rollback.SHA)),
			"sysdeploy-"+rollback.ID)
	}
}

func (m *SystemDeployManager) complete(id, summary string, revision SystemRevision) {
	now := time.Now().UTC()
	updated, err := m.update(id, func(rec *SystemDeploymentRecord) error {
		rec.Status = "running"
		rec.Phase = "deployed"
		rec.Error = ""
		rec.Summary = truncate(summary, 1000)
		rec.FinishedAt = &now
		rec.NextAttemptAt = nil
		if revision.SHA != "" {
			if revision.DeployedAt.IsZero() {
				revision.DeployedAt = now
			}
			if len(rec.Revisions) == 0 || rec.Revisions[len(rec.Revisions)-1].SHA != revision.SHA {
				rec.Revisions = append(rec.Revisions, revision)
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("system-deploy: complete %s: %v", id, err)
		return
	}
	if updated.RollbackOf != "" {
		_, _ = m.update(updated.RollbackOf, func(rec *SystemDeploymentRecord) error {
			if rec.Status == "failed" || rec.Status == "running" {
				rec.Status = "rolled_back"
				rec.Phase = "rolled back to " + shortSHA(updated.SHA)
			}
			return nil
		})
	}
	log.Printf("system-deploy: %s deployed %s %s (%s)", updated.ID, updated.Repo, shortSHA(updated.SHA), updated.Target)
	m.notifyDeploy("Deployed: "+updated.Repo,
		fmt.Sprintf("%s %s deployed to %s: %s", updated.Repo, shortSHA(updated.SHA), updated.Target, truncate(summary, 300)),
		"sysdeploy-"+updated.ID)
}

func (m *SystemDeployManager) attempt(ctx context.Context, id string) {
	rec, ok := m.store.GetSystemDeployment(id)
	if !ok || rec.Status != "pending" {
		return
	}
	slug := repoSlug(rec.Repo)
	if rec.RollbackOf != "" && slug == "gaming" && len(rec.RollbackBackups) > 0 {
		if err := m.deployGamingRestore(ctx, rec); err != nil {
			m.handleDeployError(rec, err)
		}
		return
	}
	if err := m.waitForChecks(ctx, rec); err != nil {
		m.handleDeployError(rec, err)
		return
	}
	switch slug {
	case "gaming":
		if err := m.deployGaming(ctx, rec); err != nil {
			m.handleDeployError(rec, err)
		}
	case "towerd":
		if err := m.deployTowerd(ctx, rec); err != nil {
			m.handleDeployError(rec, err)
		}
	case "hub":
		if err := m.prepareHubDeploy(ctx, rec); err != nil {
			m.handleDeployError(rec, err)
		}
	case "nixos":
		if err := m.prepareNixosDeploy(ctx, rec); err != nil {
			m.handleDeployError(rec, err)
		}
	default:
		m.fail(rec.ID, "unsupported system deploy repository", false)
	}
}

func (m *SystemDeployManager) handleDeployError(rec SystemDeploymentRecord, err error) {
	if errors.Is(err, errHostBusy) {
		m.retry(rec.ID, err.Error(), 30*time.Second, 0)
		return
	}
	var retryErr *retryableDeployError
	if errors.As(err, &retryErr) {
		m.retry(rec.ID, retryErr.Error(), retryErr.delay, retryErr.maxAttempts)
		return
	}
	m.fail(rec.ID, err.Error(), false)
}

type retryableDeployError struct {
	msg         string
	delay       time.Duration
	maxAttempts int
}

func (e *retryableDeployError) Error() string { return e.msg }

func retryable(msg string, delay time.Duration, maxAttempts int) error {
	if delay <= 0 {
		delay = 15 * time.Second
	}
	return &retryableDeployError{msg: msg, delay: delay, maxAttempts: maxAttempts}
}

func (m *SystemDeployManager) waitForChecks(ctx context.Context, rec SystemDeploymentRecord) error {
	if m.github == nil {
		return nil
	}
	token, err := m.github.prToken(ctx)
	if err != nil {
		return retryable("GitHub App token: "+err.Error(), 20*time.Second, 10)
	}
	checks, err := m.github.commitChecks(ctx, token, rec.Repo, rec.SHA)
	if err != nil {
		return retryable("read CI checks: "+err.Error(), 20*time.Second, 10)
	}
	if checks.Failed > 0 {
		return fmt.Errorf("CI checks failed: %s", strings.Join(checks.Details, "; "))
	}
	if checks.Pending > 0 {
		return retryable("waiting for CI checks: "+strings.Join(checks.Details, "; "), 15*time.Second, 0)
	}
	if checks.Total == 0 {
		if time.Since(rec.CreatedAt) < 5*time.Minute {
			return retryable("waiting for CI checks to appear", 15*time.Second, 0)
		}
		return errors.New("no CI checks were reported")
	}
	return nil
}

type towerdStatusResponse struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Status  struct {
		Busy      bool   `json:"busy"`
		Reason    string `json:"reason"`
		VMState   string `json:"vm_state"`
		ForceMode string `json:"force_mode"`
	} `json:"status"`
}

type towerdMetricsResponse struct {
	Version       string `json:"version"`
	ApolloStream  bool   `json:"apollo_stream"`
	ApolloReason  string `json:"apollo_reason"`
	ApolloService string `json:"apollo_service"`
}

func (m *SystemDeployManager) towerdToken() (string, error) {
	raw, err := os.ReadFile(m.cfg.towerdOpsTokenFile)
	if err != nil {
		return "", fmt.Errorf("read towerd ops token: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", errors.New("towerd ops token is empty")
	}
	return token, nil
}

func (m *SystemDeployManager) towerdRequest(ctx context.Context, method, path string, payload any) ([]byte, int, error) {
	token, err := m.towerdToken()
	if err != nil {
		return nil, 0, err
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(raw)
	}
	endpoint := strings.TrimRight(m.cfg.towerdOpsURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func (m *SystemDeployManager) towerdHealth(ctx context.Context) (towerdStatusResponse, error) {
	var out towerdStatusResponse
	raw, status, err := m.towerdRequest(ctx, http.MethodGet, "/api/status", nil)
	if err != nil {
		return out, err
	}
	if status != http.StatusOK {
		return out, fmt.Errorf("towerd /api/status returned HTTP %d", status)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

func (m *SystemDeployManager) towerdMetrics(ctx context.Context) (towerdMetricsResponse, error) {
	var out towerdMetricsResponse
	raw, status, err := m.towerdRequest(ctx, http.MethodGet, "/api/metrics", nil)
	if err != nil {
		return out, err
	}
	if status != http.StatusOK {
		return out, fmt.Errorf("towerd /api/metrics returned HTTP %d", status)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

func (m *SystemDeployManager) towerdHealthy(ctx context.Context) error {
	raw, status, err := m.towerdRequest(ctx, http.MethodGet, "/healthz", nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("towerd /healthz returned HTTP %d", status)
	}
	var health struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &health); err != nil || !health.OK {
		return errors.New("towerd health response is invalid")
	}
	if _, err := m.towerdHealth(ctx); err != nil {
		return err
	}
	return nil
}

func (m *SystemDeployManager) requireTowerdIdle(ctx context.Context) error {
	status, err := m.towerdHealth(ctx)
	if err != nil {
		return retryable("towerd status unavailable: "+err.Error(), 20*time.Second, 10)
	}
	if status.Status.Busy {
		return fmt.Errorf("%w: %s", errHostBusy, status.Status.Reason)
	}
	metrics, err := m.towerdMetrics(ctx)
	if err != nil {
		return retryable("towerd metrics unavailable: "+err.Error(), 20*time.Second, 10)
	}
	if metrics.ApolloStream {
		return fmt.Errorf("%w: Apollo stream active (%s)", errHostBusy, metrics.ApolloReason)
	}
	return nil
}

type gamingBundle struct {
	apollo       map[string]string
	ops          map[string]string
	data         map[string]string
	towerdConfig string
}

func (m *SystemDeployManager) fetchGamingBundle(ctx context.Context, token, sha string) (gamingBundle, error) {
	bundle := gamingBundle{
		apollo: map[string]string{},
		ops:    map[string]string{},
		data:   map[string]string{},
	}
	tree, err := m.github.repoTree(ctx, token, systemGamingRepo, sha)
	if err != nil {
		return bundle, retryable("read gaming tree: "+err.Error(), 20*time.Second, 5)
	}
	fetch := func(path string) ([]byte, error) {
		data, err := m.github.repoFile(ctx, token, systemGamingRepo, path, sha)
		if err != nil {
			return nil, retryable("read "+path+": "+err.Error(), 20*time.Second, 5)
		}
		if len(data) > 1<<20 {
			return nil, fmt.Errorf("%s is too large", path)
		}
		return data, nil
	}
	for _, entry := range tree {
		if entry.Type != "blob" {
			continue
		}
		path := entry.Path
		switch {
		case strings.HasPrefix(path, "r4tchet/apollo/"):
			name := strings.TrimPrefix(path, "r4tchet/apollo/")
			if name != "sunshine.conf" && name != "apps.json" {
				continue
			}
			data, err := fetch(path)
			if err != nil {
				return bundle, err
			}
			bundle.apollo[name] = base64.StdEncoding.EncodeToString(data)
		case strings.HasPrefix(path, "r4tchet/ops/"):
			name := strings.TrimPrefix(path, "r4tchet/ops/")
			if strings.Contains(name, "/") || !strings.HasSuffix(name, ".ps1") {
				continue
			}
			data, err := fetch(path)
			if err != nil {
				return bundle, err
			}
			if len(bytes.TrimSpace(data)) == 0 {
				return bundle, fmt.Errorf("ops script %s is empty", name)
			}
			bundle.ops[name] = base64.StdEncoding.EncodeToString(data)
		case strings.HasPrefix(path, "r4tchet/data/"):
			name := strings.TrimPrefix(path, "r4tchet/data/")
			if strings.Contains(name, "/") {
				continue
			}
			data, err := fetch(path)
			if err != nil {
				return bundle, err
			}
			bundle.data[name] = base64.StdEncoding.EncodeToString(data)
		case path == "r4tchet/towerd/config.json":
			data, err := fetch(path)
			if err != nil {
				return bundle, err
			}
			bundle.towerdConfig = base64.StdEncoding.EncodeToString(data)
		}
	}
	if bundle.apollo["sunshine.conf"] == "" || bundle.apollo["apps.json"] == "" {
		return bundle, errors.New("gaming repo is missing r4tchet/apollo/sunshine.conf or apps.json")
	}
	if bundle.towerdConfig == "" {
		return bundle, errors.New("gaming repo is missing r4tchet/towerd/config.json")
	}
	for name, encoded := range bundle.apollo {
		raw, _ := base64.StdEncoding.DecodeString(encoded)
		if name == "apps.json" {
			var check any
			if err := json.Unmarshal(raw, &check); err != nil {
				return bundle, fmt.Errorf("apps.json is invalid JSON: %w", err)
			}
		}
	}
	cfgRaw, _ := base64.StdEncoding.DecodeString(bundle.towerdConfig)
	var cfgCheck map[string]any
	if err := json.Unmarshal(cfgRaw, &cfgCheck); err != nil {
		return bundle, fmt.Errorf("towerd config.json is invalid JSON: %w", err)
	}
	return bundle, nil
}

func (m *SystemDeployManager) waitTowerdStable(ctx context.Context) error {
	deadline := time.Now().Add(60 * time.Second)
	consecutive := 0
	for time.Now().Before(deadline) {
		if err := m.towerdHealthy(ctx); err == nil {
			consecutive++
			if consecutive >= 2 {
				return nil
			}
		} else {
			consecutive = 0
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}
	}
	return errors.New("towerd did not become healthy")
}

func (m *SystemDeployManager) ensureApolloRunning(ctx context.Context) error {
	metrics, err := m.towerdMetrics(ctx)
	if err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(metrics.ApolloService), "Running") {
		return nil
	}
	if _, status, err := m.towerdRequest(ctx, http.MethodPost, "/api/apollo/restart", map[string]any{}); err != nil || status >= 300 {
		return fmt.Errorf("restart Apollo: %v (HTTP %d)", err, status)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		metrics, err := m.towerdMetrics(ctx)
		if err == nil && strings.EqualFold(strings.TrimSpace(metrics.ApolloService), "Running") {
			return nil
		}
	}
	return errors.New("Apollo service is not running after restart")
}

func (m *SystemDeployManager) applyG1RConfig(ctx context.Context) error {
	raw, status, err := m.towerdRequest(ctx, http.MethodPost, "/api/ops/run", map[string]any{
		"name":            "apply-g1r-config",
		"args":            []string{},
		"interactive":     false,
		"timeout_seconds": 60,
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("apply-g1r-config returned HTTP %d", status)
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if !result.OK {
		return fmt.Errorf("apply-g1r-config failed: %s", truncate(result.Error, 300))
	}
	return nil
}

func (m *SystemDeployManager) restoreGaming(ctx context.Context, backups []string) error {
	if len(backups) == 0 {
		return errors.New("no backups available to restore")
	}
	_, status, err := m.towerdRequest(ctx, http.MethodPost, "/api/config/restore", map[string]any{
		"backups":        backups,
		"restart_apollo": true,
		"restart_towerd": true,
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("towerd restore returned HTTP %d", status)
	}
	if err := m.waitTowerdStable(ctx); err != nil {
		return err
	}
	if err := m.ensureApolloRunning(ctx); err != nil {
		return err
	}
	return m.applyG1RConfig(ctx)
}

func parseOpsJSONOutput(output string) (map[string]any, bool) {
	trimmed := strings.TrimSpace(output)
	candidates := []string{trimmed}
	lines := strings.Split(trimmed, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			candidates = append(candidates, line)
			break
		}
	}
	if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			candidates = append(candidates, trimmed[start:end+1])
		}
	}
	for _, candidate := range candidates {
		var parsed map[string]any
		if json.Unmarshal([]byte(candidate), &parsed) == nil {
			return parsed, true
		}
	}
	return nil, false
}

func (m *SystemDeployManager) opsRun(ctx context.Context, name string, args []string, interactive bool, timeoutSeconds int) (string, error) {
	raw, status, err := m.towerdRequest(ctx, http.MethodPost, "/api/ops/run", map[string]any{
		"name":            name,
		"args":            args,
		"interactive":     interactive,
		"timeout_seconds": timeoutSeconds,
	})
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("ops %s returned HTTP %d: %s", name, status, truncate(string(raw), 300))
	}
	var outer struct {
		OK       bool   `json:"ok"`
		ExitCode int    `json:"exit_code"`
		Output   string `json:"output"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal(raw, &outer); err != nil {
		return "", err
	}
	if !outer.OK || outer.ExitCode != 0 {
		detail := strings.TrimSpace(outer.Error + " " + outer.Output)
		return outer.Output, fmt.Errorf("ops %s failed (exit %d): %s", name, outer.ExitCode, truncate(detail, 500))
	}
	return outer.Output, nil
}

func (m *SystemDeployManager) opsJSON(ctx context.Context, name string, args []string, interactive bool, timeoutSeconds int) (map[string]any, error) {
	output, err := m.opsRun(ctx, name, args, interactive, timeoutSeconds)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(output) == "" {
		return map[string]any{}, nil
	}
	parsed, ok := parseOpsJSONOutput(output)
	if !ok {
		return nil, fmt.Errorf("ops %s returned non-JSON output: %s", name, truncate(strings.TrimSpace(output), 300))
	}
	if value, exists := parsed["ok"]; exists {
		if okValue, isBool := value.(bool); isBool && !okValue {
			return nil, fmt.Errorf("ops %s reported failure: %s", name, truncate(strings.TrimSpace(output), 400))
		}
	}
	return parsed, nil
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// runGamingBenchmark executes the save-safe Gothic 1 Remake benchmark through
// towerd ops, restoring and verifying saves even when any step fails.
func (m *SystemDeployManager) runGamingBenchmark(ctx context.Context, rec SystemDeploymentRecord) (capture map[string]float64, runErr error) {
	if err := m.requireTowerdIdle(ctx); err != nil {
		return nil, err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		_, _ = m.opsRun(cleanupCtx, "gothic-stop", nil, true, 60)
		_, _ = m.opsRun(cleanupCtx, "steam2-stop", nil, true, 60)
		if _, err := m.opsJSON(cleanupCtx, "save-guard", []string{"restore", "all"}, false, 120); err != nil && runErr == nil {
			runErr = fmt.Errorf("save-guard restore: %w", err)
		}
		verify, err := m.opsJSON(cleanupCtx, "save-guard", []string{"verify", "all"}, false, 120)
		if err != nil {
			if runErr == nil {
				runErr = fmt.Errorf("save-guard verify: %w", err)
			}
		} else if okValue, _ := verify["ok"].(bool); !okValue {
			if runErr == nil {
				runErr = errors.New("save-guard verify is not clean")
			}
		}
	}()
	if _, err := m.opsRun(ctx, "steam2-stop", nil, true, 60); err != nil {
		return nil, fmt.Errorf("steam2-stop: %w", err)
	}
	if _, err := m.opsJSON(ctx, "save-guard", []string{"snapshot", "all"}, false, 120); err != nil {
		return nil, fmt.Errorf("save-guard snapshot: %w", err)
	}
	if _, err := m.opsJSON(ctx, "gothic-launch", nil, true, 180); err != nil {
		return nil, fmt.Errorf("gothic-launch: %w", err)
	}
	if err := sleepContext(ctx, 40*time.Second); err != nil {
		return nil, err
	}
	if _, err := m.opsRun(ctx, "send-input", []string{"move:300,365", "sleep:200", "click:300,365", "sleep:500", "click:300,365"}, true, 30); err != nil {
		return nil, fmt.Errorf("menu input: %w", err)
	}
	if err := sleepContext(ctx, 15*time.Second); err != nil {
		return nil, err
	}
	if _, err := m.opsRun(ctx, "send-input", []string{"key:SPACE"}, true, 30); err != nil {
		return nil, fmt.Errorf("load input: %w", err)
	}
	if err := sleepContext(ctx, 25*time.Second); err != nil {
		return nil, err
	}
	label := "hub-" + shortSHA(rec.SHA)
	capMap, err := m.opsJSON(ctx, "presentmon-capture", []string{"20", label}, false, 90)
	if err != nil {
		return nil, fmt.Errorf("presentmon-capture: %w", err)
	}
	capture = map[string]float64{}
	for _, key := range []string{
		"fps_avg", "fps_1pct_low", "frame_time_ms_p50", "frame_time_ms_p95",
		"frame_time_ms_p99", "display_latency_ms_avg", "cpu_busy_ms_avg",
		"gpu_busy_ms_avg", "gpu_wait_ms_avg", "gpu_time_ms_avg",
	} {
		if value, ok := capMap[key].(float64); ok {
			capture[key] = value
		}
	}
	if len(capture) == 0 {
		return nil, errors.New("presentmon capture has no metrics")
	}
	return capture, nil
}

func (m *SystemDeployManager) gamingBaseline(ctx context.Context, sha string) (map[string]float64, error) {
	token, err := m.github.readOnlyToken(ctx, []string{"gaming"})
	if err != nil {
		return nil, err
	}
	raw, err := m.github.repoFile(ctx, token, systemGamingRepo, "bench/baseline.json", sha)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Metrics map[string]float64 `json:"metrics"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Metrics) == 0 {
		return nil, errors.New("baseline.json has no metrics")
	}
	return doc.Metrics, nil
}

func (m *SystemDeployManager) deployGamingRestore(ctx context.Context, rec SystemDeploymentRecord) error {
	if err := m.requireTowerdIdle(ctx); err != nil {
		return err
	}
	if err := m.restoreGaming(ctx, rec.RollbackBackups); err != nil {
		return fmt.Errorf("rollback restore failed: %w", err)
	}
	m.complete(rec.ID, "restored previous r4tchet configuration from backups", SystemRevision{SHA: rec.SHA})
	return nil
}

func (m *SystemDeployManager) deployGaming(ctx context.Context, rec SystemDeploymentRecord) error {
	token, err := m.github.readOnlyToken(ctx, []string{"gaming"})
	if err != nil {
		return retryable("GitHub App token: "+err.Error(), 20*time.Second, 10)
	}
	bundle, err := m.fetchGamingBundle(ctx, token, rec.SHA)
	if err != nil {
		return err
	}
	if err := m.requireTowerdIdle(ctx); err != nil {
		return err
	}
	payload := map[string]any{
		"apollo":         bundle.apollo,
		"ops":            bundle.ops,
		"data":           bundle.data,
		"towerd_config":  bundle.towerdConfig,
		"restart_apollo": true,
		"restart_towerd": true,
	}
	raw, status, err := m.towerdRequest(ctx, http.MethodPost, "/api/config/apply", payload)
	if err != nil {
		return retryable("apply config: "+err.Error(), 20*time.Second, 5)
	}
	if status != http.StatusOK {
		return fmt.Errorf("towerd config apply returned HTTP %d: %s", status, truncate(string(raw), 300))
	}
	var applied struct {
		OK      bool     `json:"ok"`
		Backups []string `json:"backups"`
		Error   string   `json:"error"`
	}
	if err := json.Unmarshal(raw, &applied); err != nil || !applied.OK {
		return fmt.Errorf("towerd config apply failed: %s", truncate(applied.Error, 300))
	}
	_, _ = m.update(rec.ID, func(r *SystemDeploymentRecord) error {
		r.Phase = "applied; restarting towerd and verifying health"
		r.RollbackBackups = append([]string(nil), applied.Backups...)
		return nil
	})
	// Give the delayed towerd restart time to happen before checking health.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(4 * time.Second):
	}
	if err := m.waitTowerdStable(ctx); err != nil {
		_ = m.restoreGaming(ctx, applied.Backups)
		return fmt.Errorf("towerd health check failed after apply (%v); restored previous configuration", err)
	}
	if err := m.ensureApolloRunning(ctx); err != nil {
		_ = m.restoreGaming(ctx, applied.Backups)
		return fmt.Errorf("Apollo health check failed after apply (%v); restored previous configuration", err)
	}
	if err := m.applyG1RConfig(ctx); err != nil {
		_ = m.restoreGaming(ctx, applied.Backups)
		return fmt.Errorf("game config apply failed (%v); restored previous configuration", err)
	}
	summary := fmt.Sprintf("applied %d apollo, %d ops and %d data files plus towerd and game config", len(bundle.apollo), len(bundle.ops), len(bundle.data))
	if m.cfg.gamingBenchmarkGate {
		baseline, baseErr := m.gamingBaseline(ctx, rec.SHA)
		if baseErr != nil {
			log.Printf("system-deploy: %s benchmark baseline unavailable, gate skipped: %v", rec.ID, baseErr)
		} else {
			_, _ = m.update(rec.ID, func(r *SystemDeploymentRecord) error {
				r.Phase = "running benchmark gate"
				return nil
			})
			capture, benchErr := m.runGamingBenchmark(ctx, rec)
			if benchErr != nil {
				restoreCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
				_ = m.restoreGaming(restoreCtx, applied.Backups)
				cancel()
				return fmt.Errorf("benchmark gate failed (%v); restored previous configuration", benchErr)
			}
			_, _ = m.update(rec.ID, func(r *SystemDeploymentRecord) error {
				r.Benchmark = capture
				return nil
			})
			regression := ""
			for _, limit := range []struct {
				key      string
				ratio    float64
				regresse func(cand, baseVal float64) bool
			}{
				{"fps_avg", 0.97, func(cand, baseVal float64) bool { return cand < baseVal*0.97 }},
				{"fps_1pct_low", 0.85, func(cand, baseVal float64) bool { return cand < baseVal*0.85 }},
				{"frame_time_ms_p95", 1.05, func(cand, baseVal float64) bool { return cand > baseVal*1.05 }},
			} {
				baseVal := baseline[limit.key]
				cand := capture[limit.key]
				if baseVal > 0 && cand > 0 && limit.regresse(cand, baseVal) {
					regression += fmt.Sprintf("%s %.2f -> %.2f (%.1f%%); ", limit.key, baseVal, cand, (cand-baseVal)/baseVal*100)
				}
			}
			if regression != "" {
				restoreCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
				_ = m.restoreGaming(restoreCtx, applied.Backups)
				cancel()
				return fmt.Errorf("benchmark regression (%s); restored previous configuration", regression)
			}
			summary += fmt.Sprintf("; benchmark fps_avg=%.2f 1pct_low=%.2f (baseline %.2f/%.2f)",
				capture["fps_avg"], capture["fps_1pct_low"], baseline["fps_avg"], baseline["fps_1pct_low"])
		}
	}
	m.complete(rec.ID, summary, SystemRevision{SHA: rec.SHA, Backups: applied.Backups})
	return nil
}

func (m *SystemDeployManager) deployTowerd(ctx context.Context, rec SystemDeploymentRecord) error {
	asset := "towerd-windows-amd64.exe"
	digest, err := releaseSHA256(ctx, "ele-a-be/towerd", rec.SHA, asset)
	if err != nil {
		return retryable("towerd release asset not ready: "+err.Error(), 15*time.Second, 24)
	}
	url := fmt.Sprintf("https://github.com/ele-a-be/towerd/releases/download/deploy-%s/%s", rec.SHA, asset)
	if err := m.requireTowerdIdle(ctx); err != nil {
		return err
	}
	_, status, err := m.towerdRequest(ctx, http.MethodPost, "/api/admin/update", map[string]any{
		"url":    url,
		"sha256": digest,
	})
	if err != nil {
		return retryable("towerd update request: "+err.Error(), 20*time.Second, 5)
	}
	if status != http.StatusAccepted && status != http.StatusOK {
		return fmt.Errorf("towerd update returned HTTP %d", status)
	}
	deadline := time.Now().Add(90 * time.Second)
	var lastVersion string
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		raw, status, err := m.towerdRequest(ctx, http.MethodGet, "/healthz", nil)
		if err != nil || status != http.StatusOK {
			continue
		}
		var health struct {
			OK      bool   `json:"ok"`
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &health) != nil || !health.OK {
			continue
		}
		lastVersion = health.Version
		if health.Version == rec.SHA {
			m.complete(rec.ID, "towerd updated to "+shortSHA(rec.SHA), SystemRevision{SHA: rec.SHA, URL: url, SHA256: digest})
			return nil
		}
	}
	if lastVersion != "" {
		return fmt.Errorf("towerd version is %s after update, expected %s (previous binary appears restored)", truncate(lastVersion, 40), shortSHA(rec.SHA))
	}
	return errors.New("towerd is not healthy after update")
}

func (m *SystemDeployManager) hubResultPath() string {
	return filepath.Join(m.cfg.deployStateDir, "hub.result.json")
}

func (m *SystemDeployManager) hubRequestPath() string {
	return filepath.Join(m.cfg.deployStateDir, "hub.request.json")
}

func (m *SystemDeployManager) writeHubRequest(rec SystemDeploymentRecord) error {
	if err := os.MkdirAll(m.cfg.deployStateDir, 0o750); err != nil {
		return err
	}
	payload := map[string]any{
		"id":      rec.RequestID,
		"version": rec.SHA,
		"url":     rec.ReleaseURL,
		"sha256":  rec.ArtifactSHA256,
	}
	raw, _ := json.Marshal(payload)
	target := m.hubRequestPath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

type hubDeployResult struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Error   string `json:"error"`
	Version string `json:"version"`
}

func (m *SystemDeployManager) readHubResult() (hubDeployResult, bool) {
	raw, err := os.ReadFile(m.hubResultPath())
	if err != nil {
		return hubDeployResult{}, false
	}
	var result hubDeployResult
	if json.Unmarshal(raw, &result) != nil || result.ID == "" {
		return hubDeployResult{}, false
	}
	return result, true
}

func (m *SystemDeployManager) prepareHubDeploy(ctx context.Context, rec SystemDeploymentRecord) error {
	asset := "hub-linux-amd64"
	digest, err := releaseSHA256(ctx, "ele-a-be/hub", rec.SHA, asset)
	if err != nil {
		return retryable("hub release asset not ready: "+err.Error(), 15*time.Second, 24)
	}
	url := fmt.Sprintf("https://github.com/ele-a-be/hub/releases/download/deploy-%s/%s", rec.SHA, asset)
	requestID := "req-" + randomToken(8)
	updated, err := m.update(rec.ID, func(r *SystemDeploymentRecord) error {
		r.Status = "deploying"
		r.Phase = "restarting hub with new binary"
		r.RequestID = requestID
		r.ReleaseURL = url
		r.ArtifactSHA256 = digest
		r.Error = ""
		r.NextAttemptAt = nil
		return nil
	})
	if err != nil {
		return err
	}
	if err := m.writeHubRequest(updated); err != nil {
		return retryable("write hub deploy request: "+err.Error(), 10*time.Second, 5)
	}
	log.Printf("system-deploy: %s wrote hub self-update request %s (%s)", rec.ID, requestID, shortSHA(rec.SHA))
	return nil
}

func (m *SystemDeployManager) pollHubDeploy(ctx context.Context, rec SystemDeploymentRecord) {
	if result, ok := m.readHubResult(); ok && result.ID == rec.RequestID {
		if result.Status == "ok" {
			m.complete(rec.ID, "hub binary updated and restarted", SystemRevision{SHA: rec.SHA, URL: rec.ReleaseURL, SHA256: rec.ArtifactSHA256})
			return
		}
		m.fail(rec.ID, "hub deploy helper: "+result.Error, false)
		return
	}
	age := time.Since(rec.UpdatedAt)
	if age > 6*time.Minute {
		m.fail(rec.ID, "hub deploy helper timed out", false)
		return
	}
	if age > 90*time.Second {
		if _, err := os.Stat(m.hubRequestPath()); errors.Is(err, os.ErrNotExist) {
			if err := m.writeHubRequest(rec); err == nil {
				log.Printf("system-deploy: %s rewrote hub deploy request %s", rec.ID, rec.RequestID)
				_, _ = m.update(rec.ID, func(r *SystemDeploymentRecord) error {
					r.UpdatedAt = time.Now().UTC()
					return nil
				})
			}
		}
	}
}

func (m *SystemDeployManager) prepareNixosDeploy(ctx context.Context, rec SystemDeploymentRecord) error {
	token, err := m.github.readOnlyToken(ctx, []string{"nixos"})
	if err != nil {
		return retryable("GitHub App token: "+err.Error(), 20*time.Second, 10)
	}
	_, digest, err := m.github.downloadRepoTarball(ctx, token, systemNixosRepo, rec.SHA, m.cfg.deployStateDir)
	if err != nil {
		return retryable("download nixos tarball: "+err.Error(), 20*time.Second, 10)
	}
	_, err = m.update(rec.ID, func(r *SystemDeploymentRecord) error {
		r.Status = "deploying"
		r.Phase = "waiting for host deploy agent"
		r.ArtifactSHA256 = digest
		r.Error = ""
		r.NextAttemptAt = nil
		return nil
	})
	if err != nil {
		return err
	}
	log.Printf("system-deploy: %s prepared nixos artifact for %s (%s)", rec.ID, shortSHA(rec.SHA), digest[:12])
	return nil
}

func (m *SystemDeployManager) pollNixosDeploy(ctx context.Context, rec SystemDeploymentRecord) {
	if rec.AgentResult == nil {
		if time.Since(rec.UpdatedAt) > 30*time.Minute {
			m.fail(rec.ID, "host deploy agent timed out", true)
		}
		return
	}
	id := rec.ID
	m.launch(id+"-finish", func(runCtx context.Context, _ string) {
		latest, ok := m.store.GetSystemDeployment(id)
		if !ok || latest.AgentResult == nil {
			return
		}
		result := latest.AgentResult
		if !result.OK {
			m.fail(latest.ID, "host deploy agent failed: "+result.Error, true)
			return
		}
		deadline := time.Now().Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			statuses := m.workers.CheckAll(runCtx)
			online := map[string]bool{}
			for _, status := range statuses {
				online[status.ID] = status.Online
			}
			if online["tower-worker"] && online["laptop"] {
				summary := "nixos deployed to vps1, tower_worker and cl4nk"
				if len(result.Hosts) > 0 {
					parts := []string{}
					for host, status := range result.Hosts {
						parts = append(parts, host+"="+status)
					}
					sort.Strings(parts)
					summary += " (" + strings.Join(parts, ", ") + ")"
				}
				m.complete(latest.ID, summary, SystemRevision{SHA: latest.SHA})
				return
			}
			select {
			case <-runCtx.Done():
				m.fail(latest.ID, "health check cancelled: "+runCtx.Err().Error(), true)
				return
			case <-time.After(5 * time.Second):
			}
		}
		m.fail(latest.ID, "workers did not come back online after nixos deploy", true)
	})
}
