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
	"strconv"
	"strings"
	"sync"
	"time"
)

var modulePlaceholderPattern = regexp.MustCompile(`\{\{([a-zA-Z0-9_]+)\}\}`)

type ModuleManifest struct {
	Version     int            `json:"version"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Status      *ModuleCommand `json:"status,omitempty"`
	Widgets     []ModuleWidget `json:"widgets,omitempty"`
	Actions     []ModuleAction `json:"actions,omitempty"`
	Links       []ModuleLink   `json:"links,omitempty"`
}

type ModuleCommand struct {
	Command        []string `json:"command"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

type ModuleWidget struct {
	Type        string         `json:"type"`
	Title       string         `json:"title,omitempty"`
	Items       []ModuleItem   `json:"items,omitempty"`
	Path        string         `json:"path,omitempty"`
	DataPath    string         `json:"data_path,omitempty"`
	Columns     []ModuleColumn `json:"columns,omitempty"`
	Limit       int            `json:"limit,omitempty"`
	Collapsible bool           `json:"collapsible,omitempty"`
	Text        string         `json:"text,omitempty"`
}

type ModuleItem struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Format string `json:"format,omitempty"`
}

type ModuleColumn struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Format string `json:"format,omitempty"`
}

type ModuleAction struct {
	ID             string        `json:"id"`
	Label          string        `json:"label"`
	Description    string        `json:"description,omitempty"`
	Command        []string      `json:"command"`
	TimeoutSeconds int           `json:"timeout_seconds,omitempty"`
	Dangerous      bool          `json:"dangerous,omitempty"`
	Params         []ModuleParam `json:"params,omitempty"`
	Confirm        string        `json:"confirm,omitempty"`
}

type ModuleParam struct {
	Name        string         `json:"name"`
	Label       string         `json:"label,omitempty"`
	Type        string         `json:"type"`
	Default     any            `json:"default,omitempty"`
	Options     []ModuleOption `json:"options,omitempty"`
	Min         *float64       `json:"min,omitempty"`
	Max         *float64       `json:"max,omitempty"`
	Flag        string         `json:"flag,omitempty"`
	Placeholder string         `json:"placeholder,omitempty"`
}

type ModuleOption struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

type ModuleLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type ModuleJobRecord struct {
	ID         string         `json:"id"`
	TaskID     string         `json:"task_id"`
	ActionID   string         `json:"action_id"`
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

type moduleJobsFile struct {
	Jobs []*ModuleJobRecord `json:"jobs"`
}

type cachedManifest struct {
	Manifest  ModuleManifest
	Dir       string
	WorkerID  string
	FetchedAt time.Time
}

type cachedModuleStatus struct {
	Data      json.RawMessage
	Err       string
	FetchedAt time.Time
}

type ModuleManager struct {
	store   *Store
	workers *WorkerManager
	cfg     config
	ws      *WSHub

	mu        sync.Mutex
	manifests map[string]cachedManifest
	status    map[string]cachedModuleStatus
	jobs      []*ModuleJobRecord
}

func newModuleManager(store *Store, workers *WorkerManager, cfg config, ws *WSHub) *ModuleManager {
	m := &ModuleManager{
		store:     store,
		workers:   workers,
		cfg:       cfg,
		ws:        ws,
		manifests: map[string]cachedManifest{},
		status:    map[string]cachedModuleStatus{},
	}
	m.loadJobs()
	return m
}

func (m *ModuleManager) jobsFile() string {
	return filepath.Join(m.cfg.dataDir, "module-jobs.json")
}

func (m *ModuleManager) loadJobs() {
	raw, err := os.ReadFile(m.jobsFile())
	if err != nil {
		return
	}
	var file moduleJobsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		log.Printf("modules: load jobs: %v", err)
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
			job.Error = "Hub restarted while this action was running"
			job.FinishedAt = &now
			changed = true
		}
	}
	m.jobs = file.Jobs
	if changed {
		m.saveJobsLocked()
	}
}

func (m *ModuleManager) saveJobsLocked() {
	if len(m.jobs) > 100 {
		m.jobs = append([]*ModuleJobRecord(nil), m.jobs[len(m.jobs)-100:]...)
	}
	raw, err := json.MarshalIndent(moduleJobsFile{Jobs: m.jobs}, "", "  ")
	if err != nil {
		return
	}
	path := m.jobsFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		log.Printf("modules: jobs dir: %v", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		log.Printf("modules: write jobs: %v", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Printf("modules: replace jobs: %v", err)
	}
}

func (m *ModuleManager) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/tasks/{id}/module", auth.RequireAuth(m.handleModule))
	mux.HandleFunc("POST /api/tasks/{id}/module/actions/{action}", auth.RequireAuth(m.handleAction))
	mux.HandleFunc("GET /api/tasks/{id}/module/jobs/{jobID}", auth.RequireAuth(m.handleJob))
}

func validateModuleManifest(manifest *ModuleManifest) error {
	if manifest.Version != 1 {
		return fmt.Errorf("unsupported panel manifest version %d", manifest.Version)
	}
	if strings.TrimSpace(manifest.Title) == "" {
		return errors.New("panel manifest title is required")
	}
	if manifest.Status != nil {
		if len(manifest.Status.Command) == 0 {
			return errors.New("status command must not be empty")
		}
		if manifest.Status.TimeoutSeconds == 0 {
			manifest.Status.TimeoutSeconds = 30
		}
		if manifest.Status.TimeoutSeconds < 3 || manifest.Status.TimeoutSeconds > 600 {
			return errors.New("status timeout_seconds must be between 3 and 600")
		}
	}
	for _, widget := range manifest.Widgets {
		switch widget.Type {
		case "cards", "metrics":
			if len(widget.Items) == 0 {
				return fmt.Errorf("%s widget %q needs items", widget.Type, widget.Title)
			}
			for _, item := range widget.Items {
				if item.Path == "" || item.Label == "" {
					return fmt.Errorf("%s widget %q has an item without label/path", widget.Type, widget.Title)
				}
			}
		case "table":
			if widget.DataPath == "" || len(widget.Columns) == 0 {
				return fmt.Errorf("table widget %q needs data_path and columns", widget.Title)
			}
		case "markdown":
			if widget.Path == "" && widget.Text == "" {
				return fmt.Errorf("markdown widget %q needs path or text", widget.Title)
			}
		default:
			return fmt.Errorf("unsupported widget type %q", widget.Type)
		}
	}
	seenActions := map[string]bool{}
	for _, action := range manifest.Actions {
		if !gamingLabelPattern.MatchString(action.ID) {
			return fmt.Errorf("invalid action id %q", action.ID)
		}
		if seenActions[action.ID] {
			return fmt.Errorf("duplicate action id %q", action.ID)
		}
		seenActions[action.ID] = true
		if strings.TrimSpace(action.Label) == "" {
			return fmt.Errorf("action %q needs a label", action.ID)
		}
		if len(action.Command) == 0 {
			return fmt.Errorf("action %q needs a command", action.ID)
		}
		if action.TimeoutSeconds == 0 {
			action.TimeoutSeconds = 120
		}
		if action.TimeoutSeconds < 5 || action.TimeoutSeconds > 7200 {
			return fmt.Errorf("action %q timeout_seconds must be between 5 and 7200", action.ID)
		}
		seenParams := map[string]bool{}
		for _, param := range action.Params {
			if !gamingLabelPattern.MatchString(param.Name) {
				return fmt.Errorf("action %q has invalid param name %q", action.ID, param.Name)
			}
			if seenParams[param.Name] {
				return fmt.Errorf("action %q has duplicate param %q", action.ID, param.Name)
			}
			seenParams[param.Name] = true
			switch param.Type {
			case "text", "number", "boolean":
			case "select":
				if len(param.Options) == 0 {
					return fmt.Errorf("action %q param %q select needs options", action.ID, param.Name)
				}
			default:
				return fmt.Errorf("action %q param %q has unsupported type %q", action.ID, param.Name, param.Type)
			}
		}
	}
	return nil
}

func (m *ModuleManager) taskWorkerID(task TaskRecord) string {
	if task.WorkerID != "" {
		return task.WorkerID
	}
	if m.cfg.gamingWorkerID != "" {
		return m.cfg.gamingWorkerID
	}
	return "laptop"
}

func (m *ModuleManager) candidateDirs(task TaskRecord) []string {
	seen := map[string]bool{}
	var dirs []string
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			return
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	add(task.Directory)
	if task.Repo != "" {
		slug := repoSlug(task.Repo)
		if slug != "" {
			add(workspaceRoot + "/" + slug)
			add("/home/lucas/src/" + slug)
		}
	} else {
		add(workspaceRoot)
	}
	return dirs
}

func (m *ModuleManager) loadManifest(ctx context.Context, task TaskRecord) (*ModuleManifest, string, string, error) {
	workerID := m.taskWorkerID(task)
	cacheKey := task.ID + "|" + workerID
	m.mu.Lock()
	if cached, ok := m.manifests[cacheKey]; ok && time.Since(cached.FetchedAt) < 30*time.Second {
		manifest := cached.Manifest
		m.mu.Unlock()
		return &manifest, cached.Dir, cached.WorkerID, nil
	}
	m.mu.Unlock()
	dirs := m.candidateDirs(task)
	if len(dirs) == 0 {
		return nil, "", workerID, nil
	}
	var script strings.Builder
	script.WriteString("set -u\n")
	for _, dir := range dirs {
		quoted := shellSingleQuote(dir)
		script.WriteString("if [ -f " + quoted + "/.ele-a-be/panel.json ]; then printf 'ELEABE_MANIFEST_DIR=%s\\n' " + quoted + "; cat " + quoted + "/.ele-a-be/panel.json; exit 0; fi\n")
	}
	script.WriteString("exit 3\n")
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result, err := m.workers.runShell(runCtx, workerID, "/home/lucas", script.String(), 20*time.Second)
	output := result.Output
	if !strings.Contains(output, "ELEABE_MANIFEST_DIR=") {
		if err != nil {
			// No manifest is the normal fallback case.
			return nil, "", workerID, nil
		}
		return nil, "", workerID, nil
	}
	lines := strings.SplitN(strings.TrimSpace(output), "\n", 2)
	if len(lines) < 2 {
		return nil, "", workerID, errors.New("panel manifest file is empty")
	}
	dir := strings.TrimSpace(strings.TrimPrefix(lines[0], "ELEABE_MANIFEST_DIR="))
	var manifest ModuleManifest
	if err := json.Unmarshal([]byte(lines[1]), &manifest); err != nil {
		return nil, dir, workerID, fmt.Errorf("panel manifest is not valid JSON: %v", err)
	}
	if err := validateModuleManifest(&manifest); err != nil {
		return nil, dir, workerID, err
	}
	m.mu.Lock()
	m.manifests[cacheKey] = cachedManifest{Manifest: manifest, Dir: dir, WorkerID: workerID, FetchedAt: time.Now()}
	m.mu.Unlock()
	copy := manifest
	return &copy, dir, workerID, nil
}

func moduleResolvePath(value, dir, repo string) string {
	value = strings.ReplaceAll(value, "${HOME}", "/home/lucas")
	value = strings.ReplaceAll(value, "${WORKSPACE}", dir)
	value = strings.ReplaceAll(value, "${REPO}", repo)
	return value
}

func (m *ModuleManager) runArgv(ctx context.Context, workerID, dir string, argv []string, timeout time.Duration) (shellResult, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	if dir == "" {
		dir = "/home/lucas"
	}
	parts := make([]string, 0, len(argv))
	for _, token := range argv {
		parts = append(parts, shellSingleQuote(token))
	}
	script := "cd " + shellSingleQuote(dir) + " && " + strings.Join(parts, " ")
	return m.workers.runShell(ctx, workerID, "/home/lucas", script, timeout)
}

func parseModuleJSON(output string) (any, bool) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, false
	}
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end < start {
		// Also allow a top-level JSON array.
		start = strings.Index(trimmed, "[")
		end = strings.LastIndex(trimmed, "]")
		if start < 0 || end < start {
			return nil, false
		}
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &parsed); err != nil {
		return nil, false
	}
	return parsed, true
}

func (m *ModuleManager) getStatus(ctx context.Context, task TaskRecord, manifest *ModuleManifest, dir, workerID string, refresh bool) (json.RawMessage, string, string) {
	if manifest.Status == nil {
		return nil, "", ""
	}
	key := task.ID + "|" + workerID
	m.mu.Lock()
	if !refresh {
		if cached, ok := m.status[key]; ok && time.Since(cached.FetchedAt) < 5*time.Second {
			data, errText, at := cached.Data, cached.Err, cached.FetchedAt.Format(time.RFC3339)
			m.mu.Unlock()
			return data, errText, at
		}
	}
	m.mu.Unlock()
	argv := make([]string, len(manifest.Status.Command))
	for i, token := range manifest.Status.Command {
		argv[i] = moduleResolvePath(token, dir, task.Repo)
	}
	timeout := time.Duration(manifest.Status.TimeoutSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout+10*time.Second)
	defer cancel()
	result, err := m.runArgv(runCtx, workerID, dir, argv, timeout)
	var data json.RawMessage
	errText := ""
	if err != nil {
		errText = strings.TrimSpace(result.Output)
		if errText == "" {
			errText = err.Error()
		}
		errText = truncate(errText, 800)
	} else {
		parsed, ok := parseModuleJSON(result.Output)
		if !ok {
			errText = "status command did not return valid JSON"
		} else {
			raw, marshalErr := json.Marshal(parsed)
			if marshalErr != nil {
				errText = "unable to encode module status"
			} else {
				data = raw
			}
		}
	}
	now := time.Now()
	m.mu.Lock()
	m.status[key] = cachedModuleStatus{Data: data, Err: errText, FetchedAt: now}
	m.mu.Unlock()
	return data, errText, now.UTC().Format(time.RFC3339)
}

func moduleJobSummary(job *ModuleJobRecord) map[string]any {
	output := job.Output
	if len(output) > 1800 {
		output = output[:1800] + "\n…[truncated]"
	}
	return map[string]any{
		"id":          job.ID,
		"task_id":     job.TaskID,
		"action_id":   job.ActionID,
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

func (m *ModuleManager) jobsForTaskLocked(taskID string, limit int) []map[string]any {
	out := make([]map[string]any, 0, limit)
	for i := len(m.jobs) - 1; i >= 0 && len(out) < limit; i-- {
		if m.jobs[i].TaskID == taskID {
			out = append(out, moduleJobSummary(m.jobs[i]))
		}
	}
	return out
}

func (m *ModuleManager) handleModule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	manifest, dir, workerID, manifestErr := m.loadManifest(r.Context(), task)
	resp := map[string]any{
		"ok":             true,
		"task_id":        task.ID,
		"worker_id":      workerID,
		"module":         manifest,
		"manifest_dir":   dir,
		"manifest_error": "",
	}
	if manifestErr != nil {
		resp["manifest_error"] = manifestErr.Error()
	}
	if manifest != nil && manifest.Status != nil {
		data, statusErr, generatedAt := m.getStatus(r.Context(), task, manifest, dir, workerID, refresh)
		if len(data) > 0 {
			resp["status"] = json.RawMessage(data)
		} else {
			resp["status"] = nil
		}
		resp["status_error"] = statusErr
		resp["status_generated_at"] = generatedAt
	}
	m.mu.Lock()
	resp["jobs"] = m.jobsForTaskLocked(task.ID, 12)
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func validateActionParams(action ModuleAction, input map[string]any) (map[string]any, error) {
	values := map[string]any{}
	for _, param := range action.Params {
		raw, present := input[param.Name]
		if !present || raw == nil {
			raw = param.Default
		}
		switch param.Type {
		case "text":
			text, ok := raw.(string)
			if !ok && raw != nil {
				return nil, fmt.Errorf("param %s must be text", param.Name)
			}
			text = strings.TrimSpace(text)
			if len(text) > 200 {
				return nil, fmt.Errorf("param %s is too long", param.Name)
			}
			values[param.Name] = text
		case "number":
			number := 0.0
			switch typed := raw.(type) {
			case float64:
				number = typed
			case int:
				number = float64(typed)
			case nil:
				number = 0
			default:
				return nil, fmt.Errorf("param %s must be a number", param.Name)
			}
			if param.Min != nil && number < *param.Min {
				return nil, fmt.Errorf("param %s must be >= %v", param.Name, *param.Min)
			}
			if param.Max != nil && number > *param.Max {
				return nil, fmt.Errorf("param %s must be <= %v", param.Name, *param.Max)
			}
			values[param.Name] = number
		case "boolean":
			flag, ok := raw.(bool)
			if !ok && raw != nil {
				return nil, fmt.Errorf("param %s must be a boolean", param.Name)
			}
			values[param.Name] = flag
		case "select":
			text, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("param %s must be a select value", param.Name)
			}
			valid := false
			for _, option := range param.Options {
				if text == option.Value {
					valid = true
					break
				}
			}
			if !valid {
				return nil, fmt.Errorf("param %s has an invalid value", param.Name)
			}
			values[param.Name] = text
		}
	}
	return values, nil
}

func buildActionArgv(action ModuleAction, params map[string]any, dir, repo string) ([]string, error) {
	byName := map[string]ModuleParam{}
	for _, param := range action.Params {
		byName[param.Name] = param
	}
	argv := make([]string, 0, len(action.Command))
	for _, token := range action.Command {
		match := modulePlaceholderPattern.FindStringSubmatch(token)
		if match != nil && match[0] == token {
			name := match[1]
			param, ok := byName[name]
			if !ok {
				return nil, fmt.Errorf("unknown placeholder %q", name)
			}
			value, _ := params[name]
			if param.Type == "boolean" {
				flag, _ := value.(bool)
				if !flag {
					continue
				}
				if param.Flag != "" {
					argv = append(argv, param.Flag)
				}
				continue
			}
			argv = append(argv, formatModuleParam(param, value))
			continue
		}
		unknown := ""
		replaced := modulePlaceholderPattern.ReplaceAllStringFunc(token, func(placeholder string) string {
			m := modulePlaceholderPattern.FindStringSubmatch(placeholder)
			name := m[1]
			param, ok := byName[name]
			if !ok {
				if unknown == "" {
					unknown = name
				}
				return placeholder
			}
			value, _ := params[name]
			return formatModuleParam(param, value)
		})
		if unknown != "" {
			return nil, fmt.Errorf("unknown placeholder %q", unknown)
		}
		argv = append(argv, moduleResolvePath(replaced, dir, repo))
	}
	return argv, nil
}

func formatModuleParam(param ModuleParam, value any) string {
	switch param.Type {
	case "number":
		if number, ok := value.(float64); ok {
			return strconv.FormatFloat(number, 'f', -1, 64)
		}
	case "boolean":
		if flag, ok := value.(bool); ok && flag {
			if param.Flag != "" {
				return param.Flag
			}
			return "true"
		}
		return "false"
	case "select", "text":
		if text, ok := value.(string); ok {
			return text
		}
	}
	return fmt.Sprintf("%v", value)
}

func (m *ModuleManager) handleAction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actionID := r.PathValue("action")
	task, ok := m.store.GetTask(id)
	if !ok {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	manifest, dir, workerID, manifestErr := m.loadManifest(r.Context(), task)
	if manifestErr != nil {
		writeError(w, http.StatusUnprocessableEntity, manifestErr.Error())
		return
	}
	if manifest == nil {
		writeError(w, http.StatusNotFound, "task has no panel module")
		return
	}
	var action *ModuleAction
	for i := range manifest.Actions {
		if manifest.Actions[i].ID == actionID {
			copy := manifest.Actions[i]
			action = &copy
			break
		}
	}
	if action == nil {
		writeError(w, http.StatusNotFound, "module action not found")
		return
	}
	var payload struct {
		Params map[string]any `json:"params"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid action payload")
			return
		}
	}
	values, err := validateActionParams(*action, payload.Params)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := buildActionArgv(*action, values, dir, task.Repo); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	m.mu.Lock()
	for _, job := range m.jobs {
		if job.TaskID == task.ID && job.Status == "running" {
			m.mu.Unlock()
			writeError(w, http.StatusConflict, "another module action is already running for this task")
			return
		}
	}
	now := time.Now().UTC()
	job := &ModuleJobRecord{
		ID:        "mj_" + randomToken(6),
		TaskID:    task.ID,
		ActionID:  action.ID,
		Label:     action.Label,
		Params:    values,
		Status:    "running",
		CreatedAt: now,
		StartedAt: now,
	}
	m.jobs = append(m.jobs, job)
	m.saveJobsLocked()
	m.mu.Unlock()
	if m.ws != nil {
		m.ws.broadcast("module.job", task.ID, moduleJobSummary(job))
	}
	go m.runJob(job, *action, values, dir, workerID, task)
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (m *ModuleManager) runJob(job *ModuleJobRecord, action ModuleAction, params map[string]any, dir, workerID string, task TaskRecord) {
	timeout := time.Duration(action.TimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Minute)
	defer cancel()
	argv, err := buildActionArgv(action, params, dir, task.Repo)
	var result shellResult
	var runErr error
	if err == nil {
		result, runErr = m.runArgv(ctx, workerID, dir, argv, timeout)
	} else {
		runErr = err
	}
	output := strings.TrimSpace(result.Output)
	parsed, hasJSON := parseModuleJSON(output)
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
			job.Error = "action reported failure"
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
	summary := moduleJobSummary(job)
	m.mu.Unlock()
	log.Printf("modules: job %s task=%s action=%s %s", job.ID, task.ID, action.ID, job.Status)
	if m.ws != nil {
		m.ws.broadcast("module.job", task.ID, summary)
	}
}

func (m *ModuleManager) handleJob(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	jobID := r.PathValue("jobID")
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.jobs {
		if job.ID == jobID && job.TaskID == taskID {
			writeJSON(w, http.StatusOK, map[string]any{"job": job})
			return
		}
	}
	writeError(w, http.StatusNotFound, "module job not found")
}
