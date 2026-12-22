package main

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed all:web/dist
var webAssets embed.FS

var version = "dev"

type config struct {
	addr            string
	dataDir         string
	secretsDir      string
	alertEmail      string
	fromEmail       string
	environment     string
	origin          string
	rpID            string
	userName        string
	userDisplayName string

	workerTowerURL            string
	workerTowerPasswordFile   string
	workerLocalURL            string
	workerLocalPasswordFile   string
	workerLocalMinAvailableMB int
	workerLocalMaxLoad        float64
	workerLaptopURL           string
	workerLaptopPasswordFile  string
	knowledgeDir              string
	proxyAddr                 string
	deployAddr                string
	deployTokenFile           string
	previewDomain             string
	appsDomain                string
	previewTTLHours           int
	cleanupIntervalSeconds    int
	kbMcpTokenFile            string
	healthIntervalSeconds     int
	healthFailureThreshold    int
	rateLimitRPS              float64
	rateLimitBurst            int
	deployOIDCAudience        string
	deployOIDCIssuer          string
	deployOIDCJWKSURL         string
	githubAppFile             string
	githubAPIBase             string
	githubWebhookURL          string
	managedReposRaw           string
	automationEnabled         bool
	automationMaxFixAttempts  int
	kbCaptureEnabled          bool
	githubMcpTokenFile        string
	githubMcpURL              string
	towerdOpsURL              string
	towerdOpsTokenFile        string
	hostDeployTokenFile       string
	deployStateDir            string
	deployPublicURL           string
	gamingBenchmarkGate       bool
	gamingWorkerID            string
	gamingRepoDir             string
	gamingCLIPath             string
}

type hostInfo struct {
	Hostname       string  `json:"hostname"`
	UptimeSeconds  float64 `json:"uptime_seconds"`
	Loadavg        string  `json:"loadavg"`
	MemTotalKB     int64   `json:"mem_total_kb"`
	MemAvailableKB int64   `json:"mem_available_kb"`
	MemUsedKB      int64   `json:"mem_used_kb"`
}

type serviceInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type metaInfo struct {
	Version     string `json:"version"`
	AlertEmail  string `json:"alert_email"`
	FromEmail   string `json:"from_email"`
	Environment string `json:"environment"`
}

type overviewResponse struct {
	Host        hostInfo      `json:"host"`
	Services    []serviceInfo `json:"services"`
	Meta        metaInfo      `json:"meta"`
	GeneratedAt string        `json:"generated_at"`
}

type meter struct {
	Status   string `json:"status,omitempty"`
	Percent  int    `json:"percent"`
	ResetsAt string `json:"resetsAt,omitempty"`
}

type usageResponse struct {
	Rolling meter `json:"rolling"`
	Weekly  meter `json:"weekly"`
	Monthly meter `json:"monthly"`
}

type openCodeUsage struct {
	Usage struct {
		Rolling meter `json:"rolling"`
		Weekly  meter `json:"weekly"`
		Monthly meter `json:"monthly"`
	} `json:"usage"`
}

func main() {
	origin := env("HUB_ORIGIN", "https://vps1.tail0f9c2d.ts.net")
	cfg := config{
		addr:            env("HUB_ADDR", "127.0.0.1:8080"),
		dataDir:         env("HUB_DATA_DIR", "/var/lib/hub"),
		secretsDir:      env("HUB_SECRETS_DIR", "/run/secrets"),
		alertEmail:      env("HUB_ALERT_EMAIL", "lucasab2000@gmail.com"),
		fromEmail:       env("HUB_FROM_EMAIL", "Ele-a-be Alerts <alerts@ele-a-be.com>"),
		environment:     env("HUB_ENVIRONMENT", "production"),
		origin:          strings.TrimRight(origin, "/"),
		rpID:            env("HUB_RPID", rpIDFromOrigin(origin)),
		userName:        env("HUB_USER_NAME", "lucas"),
		userDisplayName: env("HUB_USER_DISPLAY_NAME", "Lucas"),

		workerTowerURL:            env("HUB_WORKER_TOWER_URL", "http://100.82.145.15:4096"),
		workerTowerPasswordFile:   env("HUB_WORKER_TOWER_PASSWORD_FILE", "/run/secrets/tower_worker_opencode_password"),
		workerLocalURL:            env("HUB_WORKER_LOCAL_URL", "http://127.0.0.1:4097"),
		workerLocalPasswordFile:   env("HUB_WORKER_LOCAL_PASSWORD_FILE", "/run/secrets/vps_worker_opencode_password"),
		workerLocalMinAvailableMB: envInt("HUB_LOCAL_WORKER_MIN_AVAILABLE_MB", 700),
		workerLocalMaxLoad:        envFloat("HUB_LOCAL_WORKER_MAX_LOAD", 1.5),
		workerLaptopURL:           env("HUB_WORKER_LAPTOP_URL", "http://100.121.197.118:4098"),
		workerLaptopPasswordFile:  env("HUB_WORKER_LAPTOP_PASSWORD_FILE", "/run/secrets/laptop_worker_opencode_password"),
		knowledgeDir:              env("HUB_KNOWLEDGE_DIR", "/var/lib/knowledge/repo"),
		proxyAddr:                 env("HUB_PROXY_ADDR", "127.0.0.1:8081"),
		deployAddr:                env("HUB_DEPLOY_ADDR", "127.0.0.1:8082"),
		deployTokenFile:           env("HUB_DEPLOY_TOKEN_FILE", "/run/secrets/hub_deploy_token"),
		previewDomain:             env("HUB_PREVIEW_DOMAIN", "preview.ele-a-be.com"),
		appsDomain:                env("HUB_APPS_DOMAIN", "apps.ele-a-be.com"),
		previewTTLHours:           envInt("HUB_PREVIEW_TTL_HOURS", 72),
		cleanupIntervalSeconds:    envInt("HUB_CLEANUP_INTERVAL_SECONDS", 600),
		kbMcpTokenFile:            env("HUB_KB_MCP_TOKEN_FILE", "/run/secrets/kb_mcp_token"),
		healthIntervalSeconds:     envInt("HUB_HEALTH_INTERVAL_SECONDS", 60),
		healthFailureThreshold:    envInt("HUB_HEALTH_FAILURE_THRESHOLD", 2),
		rateLimitRPS:              envFloat("HUB_RATE_LIMIT_RPS", 10),
		rateLimitBurst:            envInt("HUB_RATE_LIMIT_BURST", 40),
		deployOIDCAudience:        env("HUB_DEPLOY_OIDC_AUDIENCE", "ele-a-be-hub"),
		deployOIDCIssuer:          env("HUB_DEPLOY_OIDC_ISSUER", "https://token.actions.githubusercontent.com"),
		deployOIDCJWKSURL:         env("HUB_DEPLOY_OIDC_JWKS_URL", "https://token.actions.githubusercontent.com/.well-known/jwks"),
		githubAppFile:             env("HUB_GITHUB_APP_FILE", "/var/lib/hub/github-app.json"),
		githubAPIBase:             env("HUB_GITHUB_API_BASE", "https://api.github.com"),
		githubWebhookURL:          env("HUB_GITHUB_WEBHOOK_URL", "https://deploy.ele-a-be.com/api/github/webhook"),
		managedReposRaw:           env("HUB_MANAGED_REPOS", "app-template,hub,nixos,knowledge,gaming,towerd"),
		automationEnabled:         envBool("HUB_AUTOMATION_ENABLED", true),
		automationMaxFixAttempts:  envInt("HUB_AUTOMATION_MAX_FIX_ATTEMPTS", 2),
		kbCaptureEnabled:          envBool("HUB_KB_CAPTURE_ENABLED", true),
		githubMcpTokenFile:        env("HUB_GITHUB_MCP_TOKEN_FILE", "/run/secrets/github_mcp_token"),
		githubMcpURL:              env("HUB_GITHUB_MCP_URL", "https://api.githubcopilot.com/mcp/"),
		towerdOpsURL:              env("HUB_TOWERD_OPS_URL", "http://100.82.145.15:47991"),
		towerdOpsTokenFile:        env("HUB_TOWERD_OPS_TOKEN_FILE", "/run/secrets/towerd_ops_token"),
		hostDeployTokenFile:       env("HUB_HOST_DEPLOY_TOKEN_FILE", "/run/secrets/host_deploy_token"),
		deployStateDir:            env("HUB_DEPLOY_STATE_DIR", "/var/lib/hub/deploy"),
		deployPublicURL:           env("HUB_DEPLOY_PUBLIC_URL", "https://deploy.ele-a-be.com"),
		gamingBenchmarkGate:       envBool("HUB_GAMING_BENCHMARK_GATE", true),
		gamingWorkerID:            env("HUB_GAMING_WORKER_ID", "laptop"),
		gamingRepoDir:             env("HUB_GAMING_REPO_DIR", "/home/lucas/src/gaming"),
		gamingCLIPath:             env("HUB_GAMING_CLI", "/home/lucas/.local/share/ele-a-be/gaming-venv/bin/cli-anything-gaming"),
	}

	store, err := newStore(cfg.dataDir)
	if err != nil {
		log.Fatalf("hub: state store: %v", err)
	}
	if err := store.EnsureRepos(defaultManagedRepos(cfg.managedReposRaw)); err != nil {
		log.Fatalf("hub: seed managed repositories: %v", err)
	}
	wsHub := newWSHub()
	store.SetTaskHook(func(task TaskRecord) {
		wsHub.broadcast("task.updated", task.ID, decorateTask(task))
	})
	auth, err := newAuthService(store, cfg)
	if err != nil {
		log.Fatalf("hub: auth service: %v", err)
	}
	pushes := &pushService{store: store, cfg: cfg}
	workers := newWorkerManager([]workerConfig{
		{
			ID:             "vps-local",
			Name:           "VPS light worker",
			Kind:           "light",
			URL:            cfg.workerLocalURL,
			PasswordFile:   cfg.workerLocalPasswordFile,
			MinAvailableMB: cfg.workerLocalMinAvailableMB,
			MaxLoad:        cfg.workerLocalMaxLoad,
		},
		{ID: "tower-worker", Name: "Tower worker", Kind: "heavy", URL: cfg.workerTowerURL, PasswordFile: cfg.workerTowerPasswordFile},
		{ID: "laptop", Name: "Laptop worker", Kind: "laptop", URL: cfg.workerLaptopURL, PasswordFile: cfg.workerLaptopPasswordFile},
	})
	githubApp, err := newGitHubAppService(store, cfg)
	if err != nil {
		log.Fatalf("hub: github app: %v", err)
	}
	tasks := newTaskManager(store, workers, pushes, githubApp, cfg)
	kb := newKnowledgeBase(cfg.knowledgeDir)
	deploys := newDeployManager(store, cfg)
	if cfg.deployOIDCAudience != "" {
		deploys.oidc = newOIDCVerifier(cfg.deployOIDCIssuer, cfg.deployOIDCAudience, cfg.deployOIDCJWKSURL)
	}
	health := newHealthMonitor(store, pushes, cfg)
	deploys.notify = health.sendAlert
	systemDeploys := newSystemDeployManager(store, workers, githubApp, cfg)
	systemDeploys.notify = health.sendAlert
	tasks.systemDeploys = systemDeploys
	gaming := newGamingManager(cfg, workers, pushes)
	modules := newModuleManager(store, workers, cfg, wsHub)
	githubApp.onPush = func(repo, sha string) {
		systemDeploys.Enqueue(repo, sha)
	}

	staticFS, err := fs.Sub(webAssets, "web/dist")
	if err != nil {
		log.Fatalf("hub: embedded web assets: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  "ok",
			"version": version,
			"time":    time.Now().UTC().Format(time.RFC3339),
		})
	})
	auth.registerRoutes(mux)
	pushes.registerRoutes(mux, auth)
	tasks.registerRoutes(mux, auth)
	kb.registerRoutes(mux, auth)
	githubApp.registerRoutes(mux, auth)
	deploys.registerRoutes(mux, auth)
	systemDeploys.registerRoutes(mux, auth)
	gaming.registerRoutes(mux, auth)
	modules.registerRoutes(mux, auth)
	wsHub.registerRoutes(mux, auth)
	mux.HandleFunc("GET /api/overview", auth.RequireAuth(func(w http.ResponseWriter, _ *http.Request) {
		host, err := readHostInfo()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to read host metrics")
			return
		}
		writeJSON(w, http.StatusOK, overviewResponse{
			Host: host,
			Services: []serviceInfo{
				{ID: "tailscaled", Name: "Tailscale", Active: unitActive("tailscaled")},
				{ID: "sshd", Name: "OpenSSH", Active: unitActive("sshd")},
				{ID: "restic-backup.timer", Name: "Restic backups", Active: unitActive("restic-backup.timer")},
				{ID: "hub", Name: "Hub", Active: true},
			},
			Meta: metaInfo{
				Version:     version,
				AlertEmail:  cfg.alertEmail,
				FromEmail:   cfg.fromEmail,
				Environment: cfg.environment,
			},
			GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		})
	}))
	mux.HandleFunc("GET /api/usage", auth.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		handleUsage(w, r, cfg)
	}))
	mux.HandleFunc("POST /api/email/test", auth.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		handleEmailTest(w, r, cfg)
	}))

	fileServer := http.FileServer(http.FS(staticFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "." || clean == "" {
			clean = "index.html"
		}
		if _, err := staticFS.Open(clean); err != nil {
			// SPA fallback for client-side routes.
			fallback := r.Clone(r.Context())
			fallback.URL.Path = "/"
			fileServer.ServeHTTP(w, fallback)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(clean, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	})

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           logRequests(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	proxyServer := &http.Server{
		Addr:              cfg.proxyAddr,
		Handler:           deploys.proxyHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	deployServer := &http.Server{
		Addr:              cfg.deployAddr,
		Handler:           deploys.deployHandler(kb, githubApp, tasks, systemDeploys),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       90 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go tasks.Run(ctx)
	go tasks.RunMaintenance(ctx)
	go deploys.Run(ctx)
	go systemDeploys.Run(ctx)
	go health.Run(ctx)
	go func() {
		log.Printf("hub proxy listening on %s (preview=%s, apps=%s)", cfg.proxyAddr, cfg.previewDomain, cfg.appsDomain)
		if err := proxyServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("hub: proxy server: %v", err)
		}
	}()
	go func() {
		log.Printf("hub deploy API listening on %s", cfg.deployAddr)
		if err := deployServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("hub: deploy server: %v", err)
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		_ = proxyServer.Shutdown(shutdownCtx)
		_ = deployServer.Shutdown(shutdownCtx)
	}()

	log.Printf("hub %s listening on %s (env=%s, from=%s)", version, cfg.addr, cfg.environment, cfg.fromEmail)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("hub: %v", err)
	}
}

var usageCache struct {
	mu   sync.Mutex
	at   time.Time
	data *usageResponse
}

func fetchOpenCodeUsage(ctx context.Context, cfg config) (usageResponse, int, string) {
	key, err := readSecret(cfg.secretsDir, "opencode_go_service_key")
	if err != nil {
		return usageResponse{}, http.StatusServiceUnavailable, "OpenCode service key is not available"
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://opencode.ai/inference/go/v1/usage", nil)
	if err != nil {
		return usageResponse{}, http.StatusInternalServerError, "unable to build usage request"
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return usageResponse{}, http.StatusBadGateway, "OpenCode usage endpoint is unreachable"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return usageResponse{}, http.StatusBadGateway, fmt.Sprintf("OpenCode usage returned HTTP %d", resp.StatusCode)
	}
	var parsed openCodeUsage
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
		return usageResponse{}, http.StatusBadGateway, "OpenCode usage response was not valid JSON"
	}
	return usageResponse{
		Rolling: parsed.Usage.Rolling,
		Weekly:  parsed.Usage.Weekly,
		Monthly: parsed.Usage.Monthly,
	}, http.StatusOK, ""
}

func handleUsage(w http.ResponseWriter, r *http.Request, cfg config) {
	// Multiple open tabs poll this endpoint every 15 s; cache upstream replies
	// briefly so we do not trigger upstream rate limits (HTTP 502 storms).
	usageCache.mu.Lock()
	defer usageCache.mu.Unlock()
	if usageCache.data != nil && time.Since(usageCache.at) < 60*time.Second {
		writeJSON(w, http.StatusOK, *usageCache.data)
		return
	}
	data, status, message := fetchOpenCodeUsage(r.Context(), cfg)
	if message != "" {
		if usageCache.data != nil && time.Since(usageCache.at) < 15*time.Minute {
			log.Printf("hub: usage upstream failed (%s); serving cached value", message)
			writeJSON(w, http.StatusOK, *usageCache.data)
			return
		}
		writeError(w, status, message)
		return
	}
	cached := data
	usageCache.data = &cached
	usageCache.at = time.Now()
	writeJSON(w, http.StatusOK, data)
}

func handleEmailTest(w http.ResponseWriter, r *http.Request, cfg config) {
	var body struct {
		To string `json:"to"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	}
	to := strings.TrimSpace(body.To)
	if to == "" {
		to = cfg.alertEmail
	}
	if !strings.Contains(to, "@") {
		writeError(w, http.StatusBadRequest, "invalid recipient")
		return
	}
	key, err := readSecret(cfg.secretsDir, "resend_api_key")
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Resend key is not available")
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"from":     cfg.fromEmail,
		"to":       []string{to},
		"reply_to": cfg.alertEmail,
		"subject":  "ele-a-be Hub: test notification",
		"text":     "This is a test notification from the ele-a-be Hub control plane. Email delivery and Tailscale-only access are working.",
	})
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to build email request")
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Resend is unreachable")
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Resend returned HTTP %d", resp.StatusCode))
		return
	}
	var sent struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(respBody, &sent)
	writeJSON(w, http.StatusOK, map[string]any{"id": sent.ID, "to": to})
}

func readHostInfo() (hostInfo, error) {
	hostname, _ := os.Hostname()
	var info hostInfo
	info.Hostname = hostname
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			info.UptimeSeconds, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			info.Loadavg = strings.Join(fields[:3], " ")
		}
	}
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return info, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		value, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			info.MemTotalKB = value
		case "MemAvailable:":
			info.MemAvailableKB = value
		}
	}
	if err := scanner.Err(); err != nil {
		return info, err
	}
	info.MemUsedKB = info.MemTotalKB - info.MemAvailableKB
	if info.MemUsedKB < 0 {
		info.MemUsedKB = 0
	}
	return info, nil
}

func unitActive(unit string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", unit).Run() == nil
}

func readSecret(dir, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", errors.New("empty secret")
	}
	return value, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch value {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envFloat(key string, fallback float64) float64 {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

func rpIDFromOrigin(origin string) string {
	parsed, err := url.Parse(origin)
	if err == nil && parsed.Hostname() != "" {
		return parsed.Hostname()
	}
	return "localhost"
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}
