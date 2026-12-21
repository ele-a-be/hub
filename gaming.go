package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// GamingManager exposes the ele-a-be gaming lab (r4tchet hosts, Android TV
// clients, save-safe benchmarks and matrix runs) through the authenticated
// Hub API. Commands are validated against an allowlist and executed through
// the laptop worker on cl4nk, where ADB, the gaming repo and the harness venv
// live.
type GamingManager struct {
	cfg     config
	workers *WorkerManager
	pushes  *pushService

	mu   sync.Mutex
	jobs []*GamingJobRecord

	statusMu   sync.Mutex
	statusAt   time.Time
	statusData json.RawMessage
	statusErr  string
}

type GamingJobRecord struct {
	ID         string         `json:"id"`
	Action     string         `json:"action"`
	Label      string         `json:"label"`
	Params     map[string]any `json:"params,omitempty"`
	Status     string         `json:"status"`
	Output     string         `json:"output,omitempty"`
	Error      string         `json:"error,omitempty"`
	Result     any            `json:"result,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
}

type gamingJobsFile struct {
	Jobs []*GamingJobRecord `json:"jobs"`
}

var gamingLabelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,40}$`)

func newGamingManager(cfg config, workers *WorkerManager, pushes *pushService) *GamingManager {
	manager := &GamingManager{cfg: cfg, workers: workers, pushes: pushes}
	manager.loadJobs()
	return manager
}

func (m *GamingManager) jobsFile() string {
	return filepath.Join(m.cfg.dataDir, "gaming-jobs.json")
}

func (m *GamingManager) loadJobs() {
	raw, err := os.ReadFile(m.jobsFile())
	if err != nil {
		return
	}
	var file gamingJobsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		log.Printf("gaming: load jobs: %v", err)
		return
	}
	changed := false
	now := time.Now().UTC()
	for _, job := range file.Jobs {
		if job == nil {
			continue
		}
		if job.Status == "running" || job.Status == "queued" {
			job.Status = "interrupted"
			job.Error = "Hub restarted while this job was running"
			job.FinishedAt = &now
			changed = true
		}
	}
	m.jobs = file.Jobs
	if changed {
		m.saveJobsLocked()
	}
}

func (m *GamingManager) saveJobsLocked() {
	if len(m.jobs) > 60 {
		m.jobs = append([]*GamingJobRecord(nil), m.jobs[len(m.jobs)-60:]...)
	}
	file := gamingJobsFile{Jobs: m.jobs}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	path := m.jobsFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		log.Printf("gaming: create jobs dir: %v", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		log.Printf("gaming: write jobs: %v", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Printf("gaming: replace jobs file: %v", err)
	}
}

func (m *GamingManager) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/gaming/status", auth.RequireAuth(m.handleStatus))
	mux.HandleFunc("GET /api/gaming/jobs", auth.RequireAuth(m.handleListJobs))
	mux.HandleFunc("GET /api/gaming/jobs/{id}", auth.RequireAuth(m.handleGetJob))
	mux.HandleFunc("POST /api/gaming/jobs", auth.RequireAuth(m.handleCreateJob))
}

func (m *GamingManager) cliCommand(args string) string {
	return shellSingleQuote(m.cfg.gamingCLIPath) + " --json --repo " + shellSingleQuote(m.cfg.gamingRepoDir) + " " + args
}

func (m *GamingManager) runLaptopShell(ctx context.Context, script string, timeout time.Duration) (shellResult, error) {
	wrapped := "cd " + shellSingleQuote(m.cfg.gamingRepoDir) + " && " + script
	return m.workers.runShell(ctx, m.cfg.gamingWorkerID, "/home/lucas", wrapped, timeout)
}

func parseGamingJSON(output string) (any, bool) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, false
	}
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end < start {
		return nil, false
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &parsed); err != nil {
		return nil, false
	}
	return parsed, true
}

func (m *GamingManager) handleStatus(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1"
	status, cached, err := m.fetchStatus(r.Context(), refresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	m.mu.Lock()
	jobs := make([]map[string]any, 0, 12)
	var active *GamingJobRecord
	for i := len(m.jobs) - 1; i >= 0 && len(jobs) < 12; i-- {
		job := m.jobs[i]
		if job.Status == "running" && active == nil {
			copy := *job
			active = &copy
		}
		jobs = append(jobs, gamingJobSummary(job))
	}
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"status":       status,
		"cached":       cached,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"active_job":   active,
		"jobs":         jobs,
	})
}

func (m *GamingManager) fetchStatus(ctx context.Context, refresh bool) (json.RawMessage, bool, error) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	if !refresh && len(m.statusData) > 0 && time.Since(m.statusAt) < 6*time.Second {
		return m.statusData, true, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	script := m.cliCommand("lab status")
	result, err := m.runLaptopShell(runCtx, script, 35*time.Second)
	if err != nil {
		message := strings.TrimSpace(result.Output)
		if message == "" {
			message = err.Error()
		}
		m.statusErr = truncate(message, 500)
		return nil, false, fmt.Errorf("gaming status unavailable: %s", m.statusErr)
	}
	parsed, ok := parseGamingJSON(result.Output)
	if !ok {
		return nil, false, errors.New("gaming status command returned invalid JSON")
	}
	raw, err := json.Marshal(parsed)
	if err != nil {
		return nil, false, errors.New("unable to encode gaming status")
	}
	m.statusData = raw
	m.statusAt = time.Now()
	m.statusErr = ""
	return raw, false, nil
}

func gamingJobSummary(job *GamingJobRecord) map[string]any {
	output := job.Output
	if len(output) > 2500 {
		output = output[:2500] + "\n…[truncated]"
	}
	return map[string]any{
		"id":          job.ID,
		"action":      job.Action,
		"label":       job.Label,
		"params":      job.Params,
		"status":      job.Status,
		"error":       job.Error,
		"output":      output,
		"result":      job.Result,
		"created_at":  job.CreatedAt,
		"started_at":  job.StartedAt,
		"finished_at": job.FinishedAt,
	}
}

func (m *GamingManager) handleListJobs(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobs := make([]map[string]any, 0, len(m.jobs))
	for i := len(m.jobs) - 1; i >= 0; i-- {
		jobs = append(jobs, gamingJobSummary(m.jobs[i]))
	}
	if len(jobs) > 30 {
		jobs = jobs[:30]
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (m *GamingManager) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.jobs {
		if job.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"job": job})
			return
		}
	}
	writeError(w, http.StatusNotFound, "gaming job not found")
}

func gamingStringParam(params map[string]any, key string, fallback string, allowed ...string) (string, error) {
	value := fallback
	if raw, ok := params[key]; ok && raw != nil {
		text, ok := raw.(string)
		if !ok {
			return "", fmt.Errorf("%s must be a string", key)
		}
		value = strings.ToLower(strings.TrimSpace(text))
	}
	if len(allowed) == 0 {
		return value, nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return value, nil
		}
	}
	return "", fmt.Errorf("%s must be one of %s", key, strings.Join(allowed, ", "))
}

func gamingIntParam(params map[string]any, key string, fallback, minValue, maxValue int) (int, error) {
	value := fallback
	if raw, ok := params[key]; ok && raw != nil {
		number, ok := raw.(float64)
		if !ok {
			return 0, fmt.Errorf("%s must be a number", key)
		}
		if number != float64(int(number)) {
			return 0, fmt.Errorf("%s must be an integer", key)
		}
		value = int(number)
	}
	if value < minValue || value > maxValue {
		return 0, fmt.Errorf("%s must be between %d and %d", key, minValue, maxValue)
	}
	return value, nil
}

func gamingBoolParam(params map[string]any, key string, fallback bool) (bool, error) {
	value := fallback
	if raw, ok := params[key]; ok && raw != nil {
		flag, ok := raw.(bool)
		if !ok {
			return false, fmt.Errorf("%s must be a boolean", key)
		}
		value = flag
	}
	return value, nil
}

func gamingListParam(params map[string]any, key string, fallback []string, allowed []string) ([]string, error) {
	values := append([]string(nil), fallback...)
	if raw, ok := params[key]; ok && raw != nil {
		items, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a list", key)
		}
		values = make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%s entries must be strings", key)
			}
			text = strings.ToLower(strings.TrimSpace(text))
			valid := false
			for _, candidate := range allowed {
				if text == candidate {
					valid = true
					break
				}
			}
			if !valid {
				return nil, fmt.Errorf("%s entries must be one of %s", key, strings.Join(allowed, ", "))
			}
			values = append(values, text)
		}
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("%s must not be empty", key)
	}
	seen := map[string]bool{}
	unique := values[:0]
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			unique = append(unique, value)
		}
	}
	return unique, nil
}

type gamingCommandPlan struct {
	Action  string
	Label   string
	Args    string
	Params  map[string]any
	Timeout time.Duration
}

func buildGamingCommand(action string, params map[string]any) (gamingCommandPlan, error) {
	if params == nil {
		params = map[string]any{}
	}
	action = strings.ToLower(strings.TrimSpace(action))
	plan := gamingCommandPlan{Action: action, Params: params}
	hostsAllowed := []string{"vibepollo", "rubylight"}
	clientsAllowed := []string{"moonlight", "artemis", "nightjar"}
	switch action {
	case "preflight":
		plan.Label = "Preflight checks"
		plan.Args = "lab preflight"
		plan.Timeout = 2 * time.Minute
	case "tv_ensure":
		plan.Label = "Ensure TV environment + WireGuard"
		plan.Args = "lab tv ensure"
		plan.Timeout = 2 * time.Minute
	case "tv_network":
		plan.Label = "TV network test"
		plan.Args = "lab tv network"
		plan.Timeout = 2 * time.Minute
	case "host_activate":
		host, err := gamingStringParam(params, "host", "", hostsAllowed...)
		if err != nil {
			return plan, err
		}
		plan.Label = "Activate " + host
		plan.Args = "lab host activate " + host
		plan.Timeout = 3 * time.Minute
	case "host_configure":
		host, err := gamingStringParam(params, "host", "", hostsAllowed...)
		if err != nil {
			return plan, err
		}
		plan.Label = "Configure " + host + " benchmark profile"
		plan.Args = "lab host configure " + host
		plan.Timeout = 4 * time.Minute
	case "host_backup":
		label, err := gamingStringParam(params, "label", "manual")
		if err != nil {
			return plan, err
		}
		if label == "" {
			label = "manual"
		}
		if !gamingLabelPattern.MatchString(label) {
			return plan, errors.New("label must match [A-Za-z0-9][A-Za-z0-9._-]{0,40}")
		}
		plan.Label = "Backup hosts (" + label + ")"
		plan.Args = "lab host backup --label " + shellSingleQuote(label)
		plan.Timeout = 5 * time.Minute
	case "restore_hosts":
		plan.Label = "Restore normal host apps"
		plan.Args = "lab restore-hosts"
		plan.Timeout = 6 * time.Minute
	case "pair":
		host, err := gamingStringParam(params, "host", "", hostsAllowed...)
		if err != nil {
			return plan, err
		}
		client, err := gamingStringParam(params, "client", "", clientsAllowed...)
		if err != nil {
			return plan, err
		}
		plan.Label = "Pair " + client + " with " + host
		plan.Args = "lab pair " + host + " " + client
		plan.Timeout = 4 * time.Minute
	case "cleanup":
		keepBusy, err := gamingBoolParam(params, "keep_busy", false)
		if err != nil {
			return plan, err
		}
		plan.Label = "Stop clients and clean up saves"
		plan.Args = "lab cleanup"
		if keepBusy {
			plan.Args += " --keep-busy"
			plan.Label = "Clean up saves (keep host busy)"
		}
		plan.Timeout = 5 * time.Minute
	case "stream_run":
		host, err := gamingStringParam(params, "host", "", hostsAllowed...)
		if err != nil {
			return plan, err
		}
		client, err := gamingStringParam(params, "client", "", clientsAllowed...)
		if err != nil {
			return plan, err
		}
		rep, err := gamingIntParam(params, "rep", 1, 0, 20)
		if err != nil {
			return plan, err
		}
		duration, err := gamingIntParam(params, "duration", 30, 5, 600)
		if err != nil {
			return plan, err
		}
		warmup, err := gamingIntParam(params, "warmup", 15, 0, 120)
		if err != nil {
			return plan, err
		}
		presentmon, err := gamingIntParam(params, "presentmon_seconds", 20, 3, 600)
		if err != nil {
			return plan, err
		}
		keepBusy, err := gamingBoolParam(params, "keep_busy", false)
		if err != nil {
			return plan, err
		}
		plan.Label = fmt.Sprintf("Stream %s × %s r%d", host, client, rep)
		plan.Args = fmt.Sprintf("lab stream run %s %s --rep %d --duration %d --warmup %d --presentmon-seconds %d", host, client, rep, duration, warmup, presentmon)
		if keepBusy {
			plan.Args += " --keep-busy"
		}
		seconds := duration + warmup + presentmon + 480
		if seconds < 600 {
			seconds = 600
		}
		plan.Timeout = time.Duration(seconds) * time.Second
	case "matrix_run":
		hosts, err := gamingListParam(params, "hosts", hostsAllowed, hostsAllowed)
		if err != nil {
			return plan, err
		}
		clients, err := gamingListParam(params, "clients", clientsAllowed, clientsAllowed)
		if err != nil {
			return plan, err
		}
		reps, err := gamingIntParam(params, "reps", 2, 1, 5)
		if err != nil {
			return plan, err
		}
		duration, err := gamingIntParam(params, "duration", 30, 5, 600)
		if err != nil {
			return plan, err
		}
		warmup, err := gamingIntParam(params, "warmup", 15, 0, 120)
		if err != nil {
			return plan, err
		}
		presentmon, err := gamingIntParam(params, "presentmon_seconds", 20, 3, 600)
		if err != nil {
			return plan, err
		}
		stopOnError, err := gamingBoolParam(params, "stop_on_error", false)
		if err != nil {
			return plan, err
		}
		cells := reps * len(hosts) * len(clients)
		plan.Label = fmt.Sprintf("Matrix %d×%d×%d (%d cells)", len(hosts), len(clients), reps, cells)
		plan.Args = fmt.Sprintf("lab matrix run --reps %d --hosts %s --clients %s --duration %d --warmup %d --presentmon-seconds %d",
			reps, strings.Join(hosts, ","), strings.Join(clients, ","), duration, warmup, presentmon)
		if stopOnError {
			plan.Args += " --stop-on-error"
		}
		seconds := cells*(duration+warmup+presentmon+300) + 900
		if seconds > 7200 {
			seconds = 7200
		}
		plan.Timeout = time.Duration(seconds) * time.Second
	default:
		return plan, fmt.Errorf("unknown gaming action %q", action)
	}
	plan.Args = strings.TrimSpace(plan.Args)
	return plan, nil
}

func (m *GamingManager) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var payload map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	action, _ := payload["action"].(string)
	plan, err := buildGamingCommand(action, payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	m.mu.Lock()
	for _, job := range m.jobs {
		if job.Status == "running" {
			m.mu.Unlock()
			writeError(w, http.StatusConflict, "another gaming job is already running: "+job.Label)
			return
		}
	}
	now := time.Now().UTC()
	job := &GamingJobRecord{
		ID:        "gj_" + randomToken(6),
		Action:    plan.Action,
		Label:     plan.Label,
		Params:    plan.Params,
		Status:    "running",
		CreatedAt: now,
		StartedAt: now,
	}
	m.jobs = append(m.jobs, job)
	m.saveJobsLocked()
	m.mu.Unlock()
	go m.runJob(job, plan)
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (m *GamingManager) runJob(job *GamingJobRecord, plan gamingCommandPlan) {
	ctx, cancel := context.WithTimeout(context.Background(), plan.Timeout+2*time.Minute)
	defer cancel()
	script := m.cliCommand(plan.Args)
	result, runErr := m.runLaptopShell(ctx, script, plan.Timeout)
	output := strings.TrimSpace(result.Output)
	parsed, hasJSON := parseGamingJSON(output)
	failed := runErr != nil
	if hasJSON {
		if obj, ok := parsed.(map[string]any); ok {
			if okValue, exists := obj["ok"]; exists {
				if flag, ok := okValue.(bool); ok && !flag {
					failed = true
				}
			}
		}
	}
	now := time.Now().UTC()
	m.mu.Lock()
	job.Output = output
	job.Result = parsed
	job.FinishedAt = &now
	if failed {
		job.Status = "failed"
		if runErr != nil {
			job.Error = runErr.Error()
		} else {
			job.Error = "command reported failure"
		}
		if obj, ok := parsed.(map[string]any); ok {
			if message, ok := obj["error"].(string); ok && message != "" {
				job.Error = message
			}
		}
		if len(job.Error) > 800 {
			job.Error = job.Error[:800] + "…"
		}
	} else {
		job.Status = "succeeded"
	}
	m.saveJobsLocked()
	m.mu.Unlock()
	log.Printf("gaming: job %s %s %s", job.ID, job.Action, job.Status)
	if m.pushes != nil && (job.Action == "stream_run" || job.Action == "matrix_run") {
		title := "Gaming job finished"
		if job.Status != "succeeded" {
			title = "Gaming job failed"
		}
		body := job.Label
		if job.Error != "" {
			body += " — " + truncate(job.Error, 180)
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, _, _ = m.pushes.send(ctx, pushNotification{
				Title: title,
				Body:  body,
				URL:   "/#gaming",
				Tag:   "gaming-" + job.ID,
			})
		}()
	}
}
