package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type DeployManager struct {
	store *Store
	cfg   config

	// deployMu serializes container create/replace operations so port
	// allocation and blue/green swaps cannot race with each other.
	deployMu sync.Mutex

	// Test seams; nil means the real Docker CLI and HTTP health probe.
	runDocker   func(ctx context.Context, args ...string) (string, error)
	healthCheck func(ctx context.Context, port int) error
	notify      func(ctx context.Context, title, body, tag string)
	oidc        *oidcVerifier
}

var errDeployTokenNotConfigured = errors.New("deploy token is not configured")

var (
	ghcrImagePattern = regexp.MustCompile(`^ghcr\.io/[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._-]*(?::[A-Za-z0-9._-]+|@sha256:[a-f0-9]{64})$`)
	repoPattern      = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	labelPattern     = regexp.MustCompile(`[^a-z0-9-]+`)
)

func newDeployManager(store *Store, cfg config) *DeployManager {
	return &DeployManager{store: store, cfg: cfg}
}

func (d *DeployManager) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /internal/caddy/ask", d.handleCaddyAsk)
	mux.HandleFunc("GET /api/apps", auth.RequireAuth(d.handleListApps))
	mux.HandleFunc("GET /api/deployments", auth.RequireAuth(d.handleListDeployments))
	mux.HandleFunc("DELETE /api/deployments/{id}", auth.RequireAuth(d.handleDeleteDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/rollback", auth.RequireAuth(d.handleRollbackDeployment))
}

// Run periodically removes expired preview deployments and prunes unused
// Docker images. It is safe to run alongside the deploy API; persistence is
// serialized by the Store.
func (d *DeployManager) Run(ctx context.Context) {
	interval := time.Duration(d.cfg.cleanupIntervalSeconds) * time.Second
	if interval < time.Second {
		interval = 10 * time.Minute
	}
	d.cleanup(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.cleanup(ctx)
		}
	}
}

func (d *DeployManager) cleanup(parent context.Context) {
	ttl := time.Duration(d.cfg.previewTTLHours) * time.Hour
	if ttl < 0 {
		ttl = 72 * time.Hour
	}
	now := time.Now().UTC()
	removed := 0
	for _, deployment := range d.store.ListDeployments() {
		if deployment.Kind != "preview" || now.Sub(deployment.CreatedAt) < ttl {
			continue
		}
		cleanupCtx, cancel := context.WithTimeout(parent, 30*time.Second)
		if deployment.Container != "" {
			_, _ = d.docker(cleanupCtx, "rm", "-f", deployment.Container)
		}
		cancel()
		if err := d.store.DeleteDeployment(deployment.ID); err == nil {
			removed++
			log.Printf("deploy: removed expired preview %s (%s, age %s)", deployment.ID, deployment.Host, now.Sub(deployment.CreatedAt).Round(time.Minute))
		}
	}
	pruneCtx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	if output, err := d.docker(pruneCtx, "image", "prune", "-af", "--filter", "until=24h"); err != nil {
		log.Printf("deploy: image prune: %v", err)
	} else if removed > 0 && output != "" {
		log.Printf("deploy: cleanup finished (removed %d previews)", removed)
	}
}

func (d *DeployManager) deployHandler(kb *KnowledgeBase, githubApp *githubAppService, tasks *TaskManager, systemDeploys *SystemDeployManager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/deployments/preview", d.handleDeployPreview)
	mux.HandleFunc("POST /api/deployments/production", d.handleDeployProduction)
	if kb != nil {
		mux.HandleFunc("POST /api/kb/mcp", kb.mcpHandler(d.cfg))
	}
	if githubApp != nil {
		mux.HandleFunc("POST /api/github/webhook", githubApp.handleWebhook)
		mux.HandleFunc("POST /api/github/mcp", githubApp.mcpHandler(d.cfg))
	}
	if systemDeploys != nil {
		systemDeploys.registerInternalRoutes(mux)
	}
	if tasks != nil {
		mux.HandleFunc("POST /api/internal/repos", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := d.authenticateDeploy(w, r); !ok {
				return
			}
			tasks.handleCreateRepo(w, r)
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	limiter := newRateLimiter(d.cfg.rateLimitRPS, d.cfg.rateLimitBurst)
	root := http.NewServeMux()
	root.Handle("/api/", limiter.middleware(mux))
	root.Handle("/", mux)
	return auditRequests(root)
}

func (d *DeployManager) proxyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if parsed, _, err := net.SplitHostPort(host); err == nil {
			host = parsed
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		var target *DeploymentRecord
		for _, deployment := range d.store.ListDeployments() {
			if deployment.Host == host && deployment.Status == "running" {
				copy := deployment
				target = &copy
				break
			}
		}
		if target == nil {
			http.Error(w, "deployment not found", http.StatusNotFound)
			return
		}
		if target.Kind == "preview" && target.PreviewPassword != "" {
			user, pass, ok := r.BasicAuth()
			if !ok ||
				subtle.ConstantTimeCompare([]byte(user), []byte(target.PreviewUser)) != 1 ||
				subtle.ConstantTimeCompare([]byte(pass), []byte(target.PreviewPassword)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="preview", charset="UTF-8"`)
				http.Error(w, "authentication required", http.StatusUnauthorized)
				return
			}
			r.Header.Del("Authorization")
		}
		upstream := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", target.Port)}
		proxy := httputil.NewSingleHostReverseProxy(upstream)
		proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Printf("deploy: proxy %s -> port %d: %v", host, target.Port, err)
			http.Error(w, "application unavailable", http.StatusBadGateway)
		}
		r.Header.Set("X-Forwarded-Host", host)
		r.Header.Set("X-Forwarded-Proto", "https")
		proxy.ServeHTTP(w, r)
	})
}

func (d *DeployManager) handleCaddyAsk(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if domain == "" {
		http.Error(w, "missing domain", http.StatusBadRequest)
		return
	}
	for _, deployment := range d.store.ListDeployments() {
		if deployment.Host == domain && deployment.Status == "running" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
	}
	http.Error(w, "unknown host", http.StatusForbidden)
}

type appSummary struct {
	Repo          string               `json:"repo"`
	Name          string               `json:"name"`
	Host          string               `json:"host"`
	URL           string               `json:"url"`
	Status        string               `json:"status"`
	Health        string               `json:"health,omitempty"`
	HealthError   string               `json:"health_error,omitempty"`
	SHA           string               `json:"sha,omitempty"`
	Ref           string               `json:"ref,omitempty"`
	Image         string               `json:"image"`
	Port          int                  `json:"port"`
	RevisionCount int                  `json:"revision_count"`
	Revisions     []DeploymentRevision `json:"revisions,omitempty"`
	Previous      *DeploymentRevision  `json:"previous,omitempty"`
	PreviewCount  int                  `json:"preview_count"`
	DeployedAt    time.Time            `json:"deployed_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
}

func (d *DeployManager) handleListApps(w http.ResponseWriter, _ *http.Request) {
	deployments := d.store.ListDeployments()
	previews := map[string]int{}
	for _, deployment := range deployments {
		if deployment.Kind == "preview" && deployment.Status == "running" {
			previews[deployment.Repo]++
		}
	}
	apps := make([]appSummary, 0)
	for _, deployment := range deployments {
		if deployment.Kind != "production" {
			continue
		}
		history := productionHistory(deployment)
		var previous *DeploymentRevision
		if target, ok := rollbackTarget(deployment); ok {
			copy := target
			previous = &copy
		}
		deployedAt := deployment.UpdatedAt
		if len(history) > 0 {
			deployedAt = history[len(history)-1].DeployedAt
		}
		name := deployment.Repo
		if index := strings.LastIndex(name, "/"); index >= 0 {
			name = name[index+1:]
		}
		apps = append(apps, appSummary{
			Repo:          deployment.Repo,
			Name:          name,
			Host:          deployment.Host,
			URL:           "https://" + deployment.Host,
			Status:        deployment.Status,
			Health:        deployment.Health,
			HealthError:   deployment.HealthError,
			SHA:           deployment.SHA,
			Ref:           deployment.Ref,
			Image:         deployment.Image,
			Port:          deployment.Port,
			RevisionCount: len(history),
			Revisions:     history,
			Previous:      previous,
			PreviewCount:  previews[deployment.Repo],
			DeployedAt:    deployedAt,
			UpdatedAt:     deployment.UpdatedAt,
		})
	}
	sort.SliceStable(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"apps": apps})
}

func (d *DeployManager) handleListDeployments(w http.ResponseWriter, _ *http.Request) {
	deployments := d.store.ListDeployments()
	sort.SliceStable(deployments, func(i, j int) bool { return deployments[i].CreatedAt.After(deployments[j].CreatedAt) })
	type deploymentView struct {
		DeploymentRecord
		URL string `json:"url"`
	}
	out := make([]deploymentView, 0, len(deployments))
	for _, deployment := range deployments {
		out = append(out, deploymentView{DeploymentRecord: deployment, URL: "https://" + deployment.Host})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": out})
}

func (d *DeployManager) handleDeleteDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var container string
	found := false
	for _, deployment := range d.store.ListDeployments() {
		if deployment.ID == id {
			container = deployment.Container
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if container != "" {
		_, _ = d.docker(ctx, "rm", "-f", container)
	}
	if err := d.store.DeleteDeployment(id); err != nil {
		writeError(w, http.StatusInternalServerError, "unable to delete deployment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DeployManager) handleRollbackDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var record *DeploymentRecord
	for _, deployment := range d.store.ListDeployments() {
		if deployment.ID == id {
			copy := deployment
			record = &copy
			break
		}
	}
	if record == nil {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	if record.Kind != "production" || record.Status != "running" {
		writeError(w, http.StatusBadRequest, "only running production deployments can be rolled back")
		return
	}
	target, ok := rollbackTarget(*record)
	if !ok {
		writeError(w, http.StatusConflict, "no previous revision available")
		return
	}
	updated, err := d.deployProduction(context.Background(), record.Repo, target.Ref, target.SHA, target.Image)
	if err != nil {
		log.Printf("deploy: rollback %s failed: %v", record.Host, err)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error": "rollback failed",
			"deployment": map[string]any{
				"id":     record.ID,
				"host":   record.Host,
				"status": record.Status,
				"error":  record.Error,
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deployment": map[string]any{
			"id":        updated.ID,
			"repo":      updated.Repo,
			"host":      updated.Host,
			"url":       "https://" + updated.Host,
			"status":    updated.Status,
			"kind":      updated.Kind,
			"sha":       updated.SHA,
			"image":     updated.Image,
			"revisions": updated.Revisions,
		},
	})
}

func (d *DeployManager) deployToken() (string, error) {
	raw, err := os.ReadFile(d.cfg.deployTokenFile)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", fmt.Errorf("empty deploy token")
	}
	return token, nil
}

type deployRequest struct {
	Repo  string `json:"repo"`
	Ref   string `json:"ref"`
	SHA   string `json:"sha"`
	Image string `json:"image"`
}

func (d *DeployManager) verifyDeployToken(ctx context.Context, raw string) (*oidcClaims, error) {
	if strings.Count(raw, ".") == 2 && d.oidc != nil {
		claims, err := d.oidc.verify(ctx, raw)
		if err != nil {
			return nil, err
		}
		return &claims, nil
	}
	expected, err := d.deployToken()
	if err != nil {
		return nil, errDeployTokenNotConfigured
	}
	if subtle.ConstantTimeCompare([]byte(raw), []byte(expected)) != 1 {
		return nil, errors.New("invalid deploy token")
	}
	return nil, nil
}

func (d *DeployManager) authenticateDeploy(w http.ResponseWriter, r *http.Request) (*oidcClaims, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) || strings.TrimSpace(strings.TrimPrefix(header, prefix)) == "" {
		if d.oidc == nil {
			if _, err := d.deployToken(); err != nil {
				writeError(w, http.StatusServiceUnavailable, "deploy token is not configured")
				return nil, false
			}
		}
		writeError(w, http.StatusUnauthorized, "invalid deploy token")
		return nil, false
	}
	raw := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	claims, err := d.verifyDeployToken(r.Context(), raw)
	if err != nil {
		if errors.Is(err, errDeployTokenNotConfigured) {
			writeError(w, http.StatusServiceUnavailable, "deploy token is not configured")
			return nil, false
		}
		log.Printf("deploy: auth failed: %v", err)
		writeError(w, http.StatusUnauthorized, "invalid deploy token")
		return nil, false
	}
	return claims, true
}

func deployAuthMatchesRepo(claims *oidcClaims, repo string) bool {
	return claims == nil || strings.EqualFold(claims.Repository, repo)
}

func decodeDeployRequest(w http.ResponseWriter, r *http.Request) (deployRequest, bool) {
	var req deployRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid deployment payload")
		return req, false
	}
	req.Repo = strings.TrimSpace(req.Repo)
	req.Ref = strings.TrimSpace(req.Ref)
	req.SHA = strings.TrimSpace(req.SHA)
	req.Image = strings.TrimSpace(req.Image)
	if !repoPattern.MatchString(req.Repo) {
		writeError(w, http.StatusBadRequest, "repo must look like owner/name")
		return req, false
	}
	if !ghcrImagePattern.MatchString(req.Image) {
		writeError(w, http.StatusBadRequest, "image must be a pinned ghcr.io owner/name reference")
		return req, false
	}
	return req, true
}

func (d *DeployManager) handleDeployPreview(w http.ResponseWriter, r *http.Request) {
	claims, ok := d.authenticateDeploy(w, r)
	if !ok {
		return
	}
	req, ok := decodeDeployRequest(w, r)
	if !ok {
		return
	}
	if !deployAuthMatchesRepo(claims, req.Repo) {
		writeError(w, http.StatusForbidden, "OIDC token repository does not match target repo")
		return
	}
	if claims != nil {
		log.Printf("deploy: OIDC preview %s ref=%s event=%s actor=%s", claims.Repository, claims.Ref, claims.EventName, claims.Actor)
	}
	record, err := d.deployPreview(context.Background(), req.Repo, req.Ref, req.SHA, req.Image)
	if err != nil {
		log.Printf("deploy: preview %s failed: %v", req.Repo, err)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":      "deployment failed",
			"deployment": map[string]any{"id": record.ID, "host": record.Host, "status": record.Status, "error": record.Error},
		})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"deployment": map[string]any{
			"id":     record.ID,
			"repo":   record.Repo,
			"host":   record.Host,
			"url":    "https://" + record.Host,
			"status": record.Status,
			"kind":   record.Kind,
		},
	})
}

func (d *DeployManager) handleDeployProduction(w http.ResponseWriter, r *http.Request) {
	claims, ok := d.authenticateDeploy(w, r)
	if !ok {
		return
	}
	req, ok := decodeDeployRequest(w, r)
	if !ok {
		return
	}
	if !deployAuthMatchesRepo(claims, req.Repo) {
		writeError(w, http.StatusForbidden, "OIDC token repository does not match target repo")
		return
	}
	if claims != nil {
		log.Printf("deploy: OIDC production %s ref=%s event=%s actor=%s", claims.Repository, claims.Ref, claims.EventName, claims.Actor)
	}
	record, err := d.deployProduction(context.Background(), req.Repo, req.Ref, req.SHA, req.Image)
	if err != nil {
		log.Printf("deploy: production %s failed: %v", req.Repo, err)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":      "deployment failed",
			"deployment": map[string]any{"id": record.ID, "host": record.Host, "status": record.Status, "error": record.Error},
		})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"deployment": map[string]any{
			"id":     record.ID,
			"repo":   record.Repo,
			"host":   record.Host,
			"url":    "https://" + record.Host,
			"status": record.Status,
			"kind":   record.Kind,
		},
	})
}

func productionLabel(repo string) string {
	name := repo
	if index := strings.LastIndex(repo, "/"); index >= 0 {
		name = repo[index+1:]
	}
	label := strings.ToLower(name)
	label = labelPattern.ReplaceAllString(label, "-")
	label = strings.Trim(label, "-")
	if len(label) > 60 {
		label = strings.Trim(label[:60], "-")
	}
	if label == "" {
		label = "app"
	}
	return label
}

const maxProductionRevisions = 10

func sameRevision(a, b DeploymentRevision) bool {
	return a.Image == b.Image && a.SHA == b.SHA
}

// productionHistory returns a copy of the record's revision history, seeding
// the active image for production records persisted before history existed.
func productionHistory(record DeploymentRecord) []DeploymentRevision {
	history := append([]DeploymentRevision(nil), record.Revisions...)
	if record.Kind == "production" && record.Status == "running" && record.Image != "" {
		current := DeploymentRevision{Image: record.Image, Ref: record.Ref, SHA: record.SHA, DeployedAt: record.UpdatedAt}
		for _, revision := range history {
			if sameRevision(revision, current) {
				return history
			}
		}
		history = append(history, current)
	}
	return history
}

// appendRevision moves the revision to the end of the history (the active
// version), avoids duplicates, and keeps at most maxProductionRevisions.
func appendRevision(history []DeploymentRevision, revision DeploymentRevision) []DeploymentRevision {
	filtered := make([]DeploymentRevision, 0, len(history)+1)
	for _, existing := range history {
		if sameRevision(existing, revision) {
			continue
		}
		filtered = append(filtered, existing)
	}
	filtered = append(filtered, revision)
	if len(filtered) > maxProductionRevisions {
		filtered = filtered[len(filtered)-maxProductionRevisions:]
	}
	return filtered
}

// rollbackTarget returns the most recent revision that differs from the
// currently active record image/SHA.
func rollbackTarget(record DeploymentRecord) (DeploymentRevision, bool) {
	current := DeploymentRevision{Image: record.Image, SHA: record.SHA}
	history := productionHistory(record)
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Image != "" && !sameRevision(history[i], current) {
			return history[i], true
		}
	}
	return DeploymentRevision{}, false
}

func allocatePort(deployments []DeploymentRecord) int {
	used := map[int]bool{}
	for _, deployment := range deployments {
		used[deployment.Port] = true
	}
	for candidate := 10000; candidate < 19999; candidate++ {
		if !used[candidate] {
			return candidate
		}
	}
	return 0
}

// deployProduction replaces the current production container for a repo using
// a blue/green flow: a new container starts on a fresh local port while the
// old one keeps serving; only after the new one passes /healthz are traffic
// and the persisted record switched, then the old container is removed. If
// anything fails, the old container and record remain serving.
func (d *DeployManager) deployProduction(parent context.Context, repo, ref, sha, image string) (DeploymentRecord, error) {
	d.deployMu.Lock()
	defer d.deployMu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	host := productionLabel(repo) + "." + d.cfg.appsDomain
	deployments := d.store.ListDeployments()
	var existing *DeploymentRecord
	for i := range deployments {
		if deployments[i].Host == host {
			copy := deployments[i]
			existing = &copy
			break
		}
	}
	port := allocatePort(deployments)
	if port == 0 {
		return DeploymentRecord{}, fmt.Errorf("no free production ports")
	}
	now := time.Now().UTC()
	var id string
	var record DeploymentRecord
	if existing != nil {
		id = existing.ID
		record = *existing
	} else {
		id = "dep_" + randomToken(9)
		record = DeploymentRecord{
			ID:        id,
			Repo:      repo,
			Ref:       truncate(ref, 120),
			SHA:       truncate(sha, 64),
			Image:     image,
			Container: "ea-" + id + "-" + randomToken(4),
			Host:      host,
			Port:      port,
			Kind:      "production",
			Status:    "deploying",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := d.store.CreateDeployment(record); err != nil {
			return record, err
		}
	}
	newContainer := "ea-" + id + "-" + randomToken(4)

	fail := func(cause error) (DeploymentRecord, error) {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = d.docker(cleanupCtx, "rm", "-f", newContainer)
		if existing != nil {
			// The previous record and container were never touched; return a
			// transient copy carrying the rollback error for the API caller.
			failed := *existing
			failed.Error = truncate(fmt.Sprintf("%v (rolled back; previous version remains active)", cause), 1000)
			d.notifyProduction("Deploy failed: "+host,
				fmt.Sprintf("%s could not be updated to %s: %v. Previous version remains active.", host, revisionLabel(truncate(sha, 64), image), cause),
				"deploy-"+id)
			return failed, fmt.Errorf("%w (rolled back to %s)", cause, truncate(existing.Image, 120))
		}
		updated, err := d.store.UpdateDeployment(id, func(r *DeploymentRecord) error {
			r.Status = "failed"
			r.Error = truncate(cause.Error(), 1000)
			return nil
		})
		if err == nil {
			record = updated
		}
		d.notifyProduction("Deploy failed: "+host,
			fmt.Sprintf("%s failed to deploy %s: %v.", host, revisionLabel(truncate(sha, 64), image), cause),
			"deploy-"+id)
		return record, cause
	}

	if _, err := d.docker(ctx, "pull", image); err != nil {
		return fail(fmt.Errorf("pull image: %w", err))
	}
	if _, err := d.docker(ctx,
		"run", "-d",
		"--name", newContainer,
		"--restart", "unless-stopped",
		"--memory", "192m",
		"--memory-swap", "256m",
		"--cpus", "0.5",
		"-p", fmt.Sprintf("127.0.0.1:%d:8080", port),
		"-e", "PORT=8080",
		"-e", "APP_ENV=production",
		image,
	); err != nil {
		return fail(fmt.Errorf("start container: %w", err))
	}
	if err := d.checkHealth(ctx, port); err != nil {
		return fail(fmt.Errorf("health check: %w", err))
	}

	revision := DeploymentRevision{
		Image:      image,
		Ref:        truncate(ref, 120),
		SHA:        truncate(sha, 64),
		DeployedAt: time.Now().UTC(),
	}
	var updated DeploymentRecord
	var err error
	if existing != nil {
		history := appendRevision(productionHistory(*existing), revision)
		updated, err = d.store.UpdateDeployment(id, func(r *DeploymentRecord) error {
			r.Image = image
			r.Ref = truncate(ref, 120)
			r.SHA = truncate(sha, 64)
			r.Kind = "production"
			r.Container = newContainer
			r.Port = port
			r.PreviewUser = ""
			r.PreviewPassword = ""
			r.Status = "running"
			r.Error = ""
			r.Health = "healthy"
			r.HealthError = ""
			r.Revisions = history
			return nil
		})
	} else {
		updated, err = d.store.UpdateDeployment(id, func(r *DeploymentRecord) error {
			r.Container = newContainer
			r.Status = "running"
			r.Error = ""
			r.Health = "healthy"
			r.HealthError = ""
			r.Revisions = []DeploymentRevision{revision}
			return nil
		})
	}
	if err != nil {
		return fail(err)
	}
	if existing != nil && existing.Container != "" && existing.Container != newContainer {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = d.docker(cleanupCtx, "rm", "-f", existing.Container)
	}
	log.Printf("deploy: production %s running at https://%s (port %d, image %s)", updated.ID, updated.Host, updated.Port, updated.Image)
	d.notifyProduction("Deployed: "+updated.Host,
		fmt.Sprintf("%s is live on port %d (%s).", updated.Host, updated.Port, revisionLabel(updated.SHA, updated.Image)),
		"deploy-"+updated.ID)
	return updated, nil
}

func revisionLabel(sha, image string) string {
	if sha = strings.TrimSpace(sha); sha != "" {
		if len(sha) > 7 {
			return sha[:7]
		}
		return sha
	}
	if index := strings.LastIndex(image, ":"); index >= 0 && index+1 < len(image) {
		return image[index+1:]
	}
	return image
}

func (d *DeployManager) notifyProduction(title, body, tag string) {
	if d.notify == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d.notify(ctx, title, body, tag)
}

func previewLabel(repo, sha, ref string) string {
	name := repo
	if index := strings.LastIndex(repo, "/"); index >= 0 {
		name = repo[index+1:]
	}
	suffix := sha
	if len(suffix) > 7 {
		suffix = suffix[:7]
	}
	if suffix == "" {
		suffix = ref
	}
	if suffix == "" {
		suffix = randomToken(4)
	}
	label := strings.ToLower(name + "-" + suffix)
	label = labelPattern.ReplaceAllString(label, "-")
	label = strings.Trim(label, "-")
	if len(label) > 60 {
		label = strings.Trim(label[:60], "-")
	}
	if label == "" {
		label = "app-" + strings.ToLower(randomToken(4))
	}
	return label
}

func (d *DeployManager) deployPreview(parent context.Context, repo, ref, sha, image string) (DeploymentRecord, error) {
	d.deployMu.Lock()
	defer d.deployMu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	label := previewLabel(repo, sha, ref)
	deployments := d.store.ListDeployments()
	host := label + "." + d.cfg.previewDomain
	var existing *DeploymentRecord
	for i := range deployments {
		if deployments[i].Host == host {
			copy := deployments[i]
			existing = &copy
			break
		}
	}
	usedPorts := map[int]bool{}
	for _, deployment := range deployments {
		usedPorts[deployment.Port] = true
	}
	now := time.Now().UTC()
	var record DeploymentRecord
	if existing != nil {
		record = *existing
		record.Image = image
		record.Ref = truncate(ref, 120)
		record.SHA = truncate(sha, 64)
		record.Status = "deploying"
		record.Error = ""
		updated, err := d.store.UpdateDeployment(record.ID, func(r *DeploymentRecord) error {
			r.Image = image
			r.Ref = record.Ref
			r.SHA = record.SHA
			r.Status = "deploying"
			r.Error = ""
			return nil
		})
		if err != nil {
			return record, err
		}
		record = updated
	} else {
		port := 0
		for candidate := 10000; candidate < 19999; candidate++ {
			if !usedPorts[candidate] {
				port = candidate
				break
			}
		}
		if port == 0 {
			return record, fmt.Errorf("no free preview ports")
		}
		id := "dep_" + randomToken(9)
		record = DeploymentRecord{
			ID:              id,
			Repo:            repo,
			Ref:             truncate(ref, 120),
			SHA:             truncate(sha, 64),
			Image:           image,
			Container:       "ea-" + id,
			Host:            host,
			Port:            port,
			Kind:            "preview",
			PreviewUser:     "preview",
			PreviewPassword: randomToken(12),
			Status:          "deploying",
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := d.store.CreateDeployment(record); err != nil {
			return record, err
		}
	}

	fail := func(err error) (DeploymentRecord, error) {
		updated, updateErr := d.store.UpdateDeployment(record.ID, func(r *DeploymentRecord) error {
			r.Status = "failed"
			r.Error = truncate(err.Error(), 1000)
			return nil
		})
		if updateErr == nil {
			record = updated
		}
		return record, err
	}

	if _, err := d.docker(ctx, "rm", "-f", record.Container); err != nil {
		// A missing old container is fine.
		_ = err
	}
	if _, err := d.docker(ctx, "pull", image); err != nil {
		return fail(fmt.Errorf("pull image: %w", err))
	}
	if _, err := d.docker(ctx,
		"run", "-d",
		"--name", record.Container,
		"--restart", "unless-stopped",
		"--memory", "192m",
		"--memory-swap", "256m",
		"--cpus", "0.5",
		"-p", fmt.Sprintf("127.0.0.1:%d:8080", record.Port),
		"-e", "PORT=8080",
		"-e", "APP_ENV=preview",
		image,
	); err != nil {
		return fail(fmt.Errorf("start container: %w", err))
	}
	if err := d.checkHealth(ctx, record.Port); err != nil {
		return fail(fmt.Errorf("health check: %w", err))
	}
	updated, err := d.store.UpdateDeployment(record.ID, func(r *DeploymentRecord) error {
		r.Status = "running"
		r.Error = ""
		return nil
	})
	if err != nil {
		return record, err
	}
	log.Printf("deploy: preview %s running at https://%s (port %d, image %s)", updated.ID, updated.Host, updated.Port, updated.Image)
	return updated, nil
}

func waitHealthy(ctx context.Context, port int) error {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	var lastErr error
	for attempt := 0; attempt < 30; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
			lastErr = fmt.Errorf("health endpoint returned HTTP %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("application did not become healthy")
	}
	return lastErr
}

func (d *DeployManager) docker(ctx context.Context, args ...string) (string, error) {
	if d.runDocker != nil {
		return d.runDocker(ctx, args...)
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker %s: %s", args[0], truncate(strings.TrimSpace(string(output)), 500))
	}
	return strings.TrimSpace(string(output)), nil
}

func (d *DeployManager) checkHealth(ctx context.Context, port int) error {
	if d.healthCheck != nil {
		return d.healthCheck(ctx, port)
	}
	return waitHealthy(ctx, port)
}
