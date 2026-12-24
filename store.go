package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/go-webauthn/webauthn/webauthn"
)

type CredentialRecord struct {
	Credential webauthn.Credential `json:"credential"`
	Name       string              `json:"name"`
	CreatedAt  time.Time           `json:"created_at"`
	LastUsedAt time.Time           `json:"last_used_at"`
}

type SessionRecord struct {
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	AuthAt     time.Time `json:"auth_at"`
	ElevatedAt time.Time `json:"elevated_at"`
	UserAgent  string    `json:"user_agent,omitempty"`
}

type PushSubscriptionRecord struct {
	Subscription webpush.Subscription `json:"subscription"`
	UserAgent    string               `json:"user_agent,omitempty"`
	CreatedAt    time.Time            `json:"created_at"`
}

type TaskAttachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mime"`
	Size int64  `json:"size"`
	Kind string `json:"kind"`
}

type TaskMessage struct {
	Role        string           `json:"role"`
	Text        string           `json:"text"`
	Time        time.Time        `json:"time"`
	Attachments []TaskAttachment `json:"attachments,omitempty"`
}

type PendingPermission struct {
	ID        string   `json:"id"`
	Action    string   `json:"action"`
	Resources []string `json:"resources"`
}

type RepoRecord struct {
	FullName      string    `json:"full_name"`
	Slug          string    `json:"slug"`
	Kind          string    `json:"kind"`
	DefaultBranch string    `json:"default_branch,omitempty"`
	Private       bool      `json:"private,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type ProposedApp struct {
	Slug        string `json:"slug"`
	Private     bool   `json:"private"`
	Description string `json:"description,omitempty"`
}

type PendingForm struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Fields     json.RawMessage `json:"fields"`
	AskedAt    time.Time       `json:"asked_at"`
	NotifiedAt *time.Time      `json:"notified_at,omitempty"`
}

type TaskFormRecord struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Fields     json.RawMessage `json:"fields"`
	Status     string          `json:"status"`
	Answer     json.RawMessage `json:"answer,omitempty"`
	Message    string          `json:"message,omitempty"`
	AskedAt    time.Time       `json:"asked_at"`
	AnsweredAt time.Time       `json:"answered_at"`
}

type TaskRecord struct {
	ID                 string              `json:"id"`
	Title              string              `json:"title"`
	Prompt             string              `json:"prompt"`
	Directory          string              `json:"directory"`
	Repo               string              `json:"repo,omitempty"`
	Branch             string              `json:"branch,omitempty"`
	Model              string              `json:"model"`
	Agent              string              `json:"agent"`
	WorkerClass        string              `json:"worker_class,omitempty"`
	WorkerID           string              `json:"worker_id,omitempty"`
	Status             string              `json:"status"`
	Stage              string              `json:"stage,omitempty"`
	SessionID          string              `json:"session_id,omitempty"`
	ReviewSessionID    string              `json:"review_session_id,omitempty"`
	KBSessionID        string              `json:"kb_session_id,omitempty"`
	PRNumber           int                 `json:"pr_number,omitempty"`
	PRURL              string              `json:"pr_url,omitempty"`
	PreviewURL         string              `json:"preview_url,omitempty"`
	ProductionURL      string              `json:"production_url,omitempty"`
	HeadSHA            string              `json:"head_sha,omitempty"`
	MergeSHA           string              `json:"merge_sha,omitempty"`
	ReviewVerdict      string              `json:"review_verdict,omitempty"`
	ReviewSummary      string              `json:"review_summary,omitempty"`
	AutomationAttempts int                 `json:"automation_attempts,omitempty"`
	KBStatus           string              `json:"kb_status,omitempty"`
	KBBaseSHA          string              `json:"kb_base_sha,omitempty"`
	ProposedApp        *ProposedApp        `json:"proposed_app,omitempty"`
	PlanAmbiguous      bool                `json:"plan_ambiguous,omitempty"`
	SourcePlanID       string              `json:"source_plan_id,omitempty"`
	Error              string              `json:"error,omitempty"`
	Summary            string              `json:"summary,omitempty"`
	PromptAttachments  []TaskAttachment    `json:"prompt_attachments,omitempty"`
	Messages           []TaskMessage       `json:"messages,omitempty"`
	Permissions        []PendingPermission `json:"permissions,omitempty"`
	PendingForm        *PendingForm        `json:"pending_form,omitempty"`
	FormHistory        []TaskFormRecord    `json:"form_history,omitempty"`
	CreatedAt          time.Time           `json:"created_at"`
	UpdatedAt          time.Time           `json:"updated_at"`
	StartedAt          *time.Time          `json:"started_at,omitempty"`
	StageStartedAt     *time.Time          `json:"stage_started_at,omitempty"`
	LastTokenAt        *time.Time          `json:"last_token_at,omitempty"`
	FinishedAt         *time.Time          `json:"finished_at,omitempty"`
	QueuedNotifiedAt   *time.Time          `json:"queued_notified_at,omitempty"`
	PanelURL           string              `json:"panel_url,omitempty"`
	FollowUp           bool                `json:"follow_up,omitempty"`
}

type DeploymentRevision struct {
	Image      string    `json:"image"`
	Ref        string    `json:"ref,omitempty"`
	SHA        string    `json:"sha,omitempty"`
	DeployedAt time.Time `json:"deployed_at"`
}

type DeploymentRecord struct {
	ID              string               `json:"id"`
	Repo            string               `json:"repo"`
	Ref             string               `json:"ref,omitempty"`
	SHA             string               `json:"sha,omitempty"`
	Image           string               `json:"image"`
	Container       string               `json:"container"`
	Host            string               `json:"host"`
	Port            int                  `json:"port"`
	Kind            string               `json:"kind"`
	PreviewUser     string               `json:"preview_user,omitempty"`
	PreviewPassword string               `json:"preview_password,omitempty"`
	Status          string               `json:"status"`
	Error           string               `json:"error,omitempty"`
	Health          string               `json:"health,omitempty"`
	HealthError     string               `json:"health_error,omitempty"`
	Revisions       []DeploymentRevision `json:"revisions,omitempty"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
}

type SystemRevision struct {
	SHA        string    `json:"sha"`
	URL        string    `json:"url,omitempty"`
	SHA256     string    `json:"sha256,omitempty"`
	Backups    []string  `json:"backups,omitempty"`
	DeployedAt time.Time `json:"deployed_at"`
}

type HostDeployResult struct {
	DeploymentID string            `json:"deployment_id"`
	SHA          string            `json:"sha"`
	OK           bool              `json:"ok"`
	Error        string            `json:"error,omitempty"`
	Hosts        map[string]string `json:"hosts,omitempty"`
	FinishedAt   time.Time         `json:"finished_at,omitempty"`
}

type SystemDeploymentRecord struct {
	ID              string             `json:"id"`
	Repo            string             `json:"repo"`
	Target          string             `json:"target,omitempty"`
	SHA             string             `json:"sha"`
	Status          string             `json:"status"`
	Phase           string             `json:"phase,omitempty"`
	Error           string             `json:"error,omitempty"`
	Summary         string             `json:"summary,omitempty"`
	RequestID       string             `json:"request_id,omitempty"`
	ReleaseURL      string             `json:"release_url,omitempty"`
	ArtifactSHA256  string             `json:"artifact_sha256,omitempty"`
	AgentResult     *HostDeployResult  `json:"agent_result,omitempty"`
	RollbackBackups []string           `json:"rollback_backups,omitempty"`
	Benchmark       map[string]float64 `json:"benchmark,omitempty"`
	Revisions       []SystemRevision   `json:"revisions,omitempty"`
	RollbackOf      string             `json:"rollback_of,omitempty"`
	Attempts        int                `json:"attempts,omitempty"`
	NextAttemptAt   *time.Time         `json:"next_attempt_at,omitempty"`
	CreatedAt       time.Time          `json:"created_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
	FinishedAt      *time.Time         `json:"finished_at,omitempty"`
}

type persistentState struct {
	UserHandle        string                   `json:"user_handle"`
	Credentials       []CredentialRecord       `json:"credentials"`
	Sessions          map[string]SessionRecord `json:"sessions"`
	PushSubscriptions []PushSubscriptionRecord `json:"push_subscriptions"`
	Tasks             []TaskRecord             `json:"tasks"`
	Repos             []RepoRecord             `json:"repos,omitempty"`
	Deployments       []DeploymentRecord       `json:"deployments"`
	SystemDeployments []SystemDeploymentRecord `json:"system_deployments,omitempty"`
	GitHubEvents      []GitHubEventRecord      `json:"github_events,omitempty"`
	VAPIDPublicKey    string                   `json:"vapid_public_key"`
	VAPIDPrivateKey   string                   `json:"vapid_private_key"`
}

type Store struct {
	mu       sync.Mutex
	path     string
	dataDir  string
	data     persistentState
	taskHook func(TaskRecord)
}

func (s *Store) DataDir() string {
	return s.dataDir
}

func (s *Store) SetTaskHook(hook func(TaskRecord)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taskHook = hook
}

func (s *Store) emitTask(task TaskRecord) {
	if s.taskHook != nil {
		snapshot := cloneTask(task)
		go s.taskHook(snapshot)
	}
}

func newStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := &Store{path: filepath.Join(dataDir, "state.json"), dataDir: dataDir}
	if raw, err := os.ReadFile(s.path); err == nil {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("parse state: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read state: %w", err)
	}
	if s.data.Sessions == nil {
		s.data.Sessions = map[string]SessionRecord{}
	}
	if s.data.Credentials == nil {
		s.data.Credentials = []CredentialRecord{}
	}
	if s.data.PushSubscriptions == nil {
		s.data.PushSubscriptions = []PushSubscriptionRecord{}
	}
	if s.data.Tasks == nil {
		s.data.Tasks = []TaskRecord{}
	}
	if s.data.Deployments == nil {
		s.data.Deployments = []DeploymentRecord{}
	}
	if s.data.SystemDeployments == nil {
		s.data.SystemDeployments = []SystemDeploymentRecord{}
	}
	if s.data.Repos == nil {
		s.data.Repos = []RepoRecord{}
	}
	changed := false
	if s.data.UserHandle == "" {
		handle := make([]byte, 32)
		if _, err := rand.Read(handle); err != nil {
			return nil, err
		}
		s.data.UserHandle = base64.RawURLEncoding.EncodeToString(handle)
		changed = true
	}
	if s.data.VAPIDPublicKey == "" || s.data.VAPIDPrivateKey == "" {
		privateKey, publicKey, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return nil, fmt.Errorf("generate VAPID keys: %w", err)
		}
		s.data.VAPIDPrivateKey = privateKey
		s.data.VAPIDPublicKey = publicKey
		changed = true
	}
	if s.cleanupSessionsLocked(time.Now().UTC()) {
		changed = true
	}
	if changed {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	return os.Chmod(s.path, 0o600)
}

func (s *Store) cleanupSessionsLocked(now time.Time) bool {
	changed := false
	for hash, session := range s.data.Sessions {
		if !session.ExpiresAt.After(now) {
			delete(s.data.Sessions, hash)
			changed = true
		}
	}
	return changed
}

func (s *Store) UserHandle() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	handle, _ := base64.RawURLEncoding.DecodeString(s.data.UserHandle)
	return handle
}

func (s *Store) Credentials() []CredentialRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CredentialRecord, len(s.data.Credentials))
	copy(out, s.data.Credentials)
	return out
}

func (s *Store) AddCredential(record CredentialRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.Credentials {
		if bytesEqual(existing.Credential.ID, record.Credential.ID) {
			return errors.New("credential already registered")
		}
	}
	s.data.Credentials = append(s.data.Credentials, record)
	return s.saveLocked()
}

func (s *Store) TouchCredential(cred webauthn.Credential, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Credentials {
		if bytesEqual(s.data.Credentials[i].Credential.ID, cred.ID) {
			s.data.Credentials[i].Credential = cred
			s.data.Credentials[i].LastUsedAt = now
			return true, s.saveLocked()
		}
	}
	return false, nil
}

func (s *Store) AddSession(hash string, record SessionRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupSessionsLocked(time.Now().UTC())
	s.data.Sessions[hash] = record
	return s.saveLocked()
}

func (s *Store) GetSession(hash string) (SessionRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.data.Sessions[hash]
	if !ok {
		return SessionRecord{}, false
	}
	if !record.ExpiresAt.After(time.Now().UTC()) {
		delete(s.data.Sessions, hash)
		_ = s.saveLocked()
		return SessionRecord{}, false
	}
	return record, true
}

func (s *Store) ElevateSession(hash string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.data.Sessions[hash]
	if !ok {
		return errors.New("session not found")
	}
	record.ElevatedAt = now
	s.data.Sessions[hash] = record
	return s.saveLocked()
}

func (s *Store) DeleteSession(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data.Sessions, hash)
	return s.saveLocked()
}

func (s *Store) PushPublicKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.VAPIDPublicKey
}

func (s *Store) PushPrivateKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.VAPIDPrivateKey
}

func (s *Store) PushCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data.PushSubscriptions)
}

func (s *Store) AddPushSubscription(sub webpush.Subscription, userAgent string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.PushSubscriptions {
		if s.data.PushSubscriptions[i].Subscription.Endpoint == sub.Endpoint {
			s.data.PushSubscriptions[i].Subscription = sub
			s.data.PushSubscriptions[i].UserAgent = userAgent
			return len(s.data.PushSubscriptions), s.saveLocked()
		}
	}
	s.data.PushSubscriptions = append(s.data.PushSubscriptions, PushSubscriptionRecord{
		Subscription: sub,
		UserAgent:    userAgent,
		CreatedAt:    time.Now().UTC(),
	})
	return len(s.data.PushSubscriptions), s.saveLocked()
}

func (s *Store) RemovePushSubscription(endpoint string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := s.data.PushSubscriptions[:0]
	for _, record := range s.data.PushSubscriptions {
		if record.Subscription.Endpoint != endpoint {
			filtered = append(filtered, record)
		}
	}
	s.data.PushSubscriptions = filtered
	return len(s.data.PushSubscriptions), s.saveLocked()
}

func (s *Store) PushSubscriptions() []PushSubscriptionRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PushSubscriptionRecord, len(s.data.PushSubscriptions))
	copy(out, s.data.PushSubscriptions)
	return out
}

func (s *Store) CreateTask(record TaskRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.Tasks {
		if existing.ID == record.ID {
			return errors.New("task already exists")
		}
	}
	s.data.Tasks = append(s.data.Tasks, record)
	if err := s.saveLocked(); err != nil {
		return err
	}
	s.emitTask(record)
	return nil
}

func (s *Store) ListTasks() []TaskRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TaskRecord, len(s.data.Tasks))
	for i, task := range s.data.Tasks {
		out[i] = cloneTask(task)
	}
	return out
}

func (s *Store) GetTask(id string) (TaskRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range s.data.Tasks {
		if task.ID == id {
			return cloneTask(task), true
		}
	}
	return TaskRecord{}, false
}

func (s *Store) UpdateTask(id string, mutate func(*TaskRecord) error) (TaskRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID != id {
			continue
		}
		if err := mutate(&s.data.Tasks[i]); err != nil {
			return TaskRecord{}, err
		}
		s.data.Tasks[i].UpdatedAt = time.Now().UTC()
		if err := s.saveLocked(); err != nil {
			return TaskRecord{}, err
		}
		updated := cloneTask(s.data.Tasks[i])
		s.emitTask(updated)
		return updated, nil
	}
	return TaskRecord{}, errors.New("task not found")
}

func (s *Store) ListRepos() []RepoRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RepoRecord, len(s.data.Repos))
	copy(out, s.data.Repos)
	return out
}

func (s *Store) AddRepo(record RepoRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Repos {
		if s.data.Repos[i].FullName == record.FullName {
			if record.Kind != "" {
				s.data.Repos[i].Kind = record.Kind
			}
			if record.DefaultBranch != "" {
				s.data.Repos[i].DefaultBranch = record.DefaultBranch
			}
			s.data.Repos[i].Private = record.Private
			return s.saveLocked()
		}
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	s.data.Repos = append(s.data.Repos, record)
	return s.saveLocked()
}

// EnsureRepos seeds the managed repository registry from defaults without
// overriding entries that were added or updated at runtime.
func (s *Store) EnsureRepos(defaults []RepoRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := map[string]bool{}
	for _, repo := range s.data.Repos {
		existing[repo.FullName] = true
	}
	defaultKinds := map[string]string{}
	for _, repo := range defaults {
		defaultKinds[strings.ToLower(repo.Slug)] = repo.Kind
	}
	changed := false
	// Repair managed repositories that were seeded with the generic "app"
	// kind before their non-app kind was known (for example towerd).
	for i := range s.data.Repos {
		repo := &s.data.Repos[i]
		if kind, ok := defaultKinds[strings.ToLower(repo.Slug)]; ok && repo.Kind == "app" && kind != "app" {
			repo.Kind = kind
			changed = true
		}
	}
	for _, repo := range defaults {
		if existing[repo.FullName] {
			continue
		}
		if repo.CreatedAt.IsZero() {
			repo.CreatedAt = time.Now().UTC()
		}
		s.data.Repos = append(s.data.Repos, repo)
		changed = true
	}
	if changed {
		return s.saveLocked()
	}
	return nil
}

func (s *Store) DeleteTask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, task := range s.data.Tasks {
		if task.ID == id {
			s.data.Tasks = append(s.data.Tasks[:i], s.data.Tasks[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("task not found")
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneAttachments(items []TaskAttachment) []TaskAttachment {
	if items == nil {
		return nil
	}
	return append([]TaskAttachment{}, items...)
}

func cloneTask(task TaskRecord) TaskRecord {
	out := task
	if task.PromptAttachments != nil {
		out.PromptAttachments = cloneAttachments(task.PromptAttachments)
	}
	if task.Messages != nil {
		out.Messages = make([]TaskMessage, len(task.Messages))
		for i, message := range task.Messages {
			out.Messages[i] = message
			out.Messages[i].Attachments = cloneAttachments(message.Attachments)
		}
	}
	if task.Permissions != nil {
		out.Permissions = make([]PendingPermission, len(task.Permissions))
		for i, permission := range task.Permissions {
			out.Permissions[i] = permission
			out.Permissions[i].Resources = append([]string(nil), permission.Resources...)
		}
	}
	if task.PendingForm != nil {
		form := *task.PendingForm
		form.Fields = append(json.RawMessage(nil), task.PendingForm.Fields...)
		form.NotifiedAt = cloneTimePtr(task.PendingForm.NotifiedAt)
		out.PendingForm = &form
	}
	if task.ProposedApp != nil {
		app := *task.ProposedApp
		out.ProposedApp = &app
	}
	if task.FormHistory != nil {
		out.FormHistory = make([]TaskFormRecord, len(task.FormHistory))
		for i, record := range task.FormHistory {
			out.FormHistory[i] = record
			out.FormHistory[i].Fields = append(json.RawMessage(nil), record.Fields...)
			out.FormHistory[i].Answer = append(json.RawMessage(nil), record.Answer...)
		}
	}
	out.StartedAt = cloneTimePtr(task.StartedAt)
	out.FinishedAt = cloneTimePtr(task.FinishedAt)
	out.StageStartedAt = cloneTimePtr(task.StageStartedAt)
	out.LastTokenAt = cloneTimePtr(task.LastTokenAt)
	out.QueuedNotifiedAt = cloneTimePtr(task.QueuedNotifiedAt)
	return out
}

func (s *Store) CreateDeployment(record DeploymentRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.Deployments {
		if existing.ID == record.ID {
			return errors.New("deployment already exists")
		}
	}
	s.data.Deployments = append(s.data.Deployments, record)
	return s.saveLocked()
}

func (s *Store) ListDeployments() []DeploymentRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DeploymentRecord, len(s.data.Deployments))
	copy(out, s.data.Deployments)
	return out
}

func (s *Store) UpdateDeployment(id string, mutate func(*DeploymentRecord) error) (DeploymentRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Deployments {
		if s.data.Deployments[i].ID != id {
			continue
		}
		if err := mutate(&s.data.Deployments[i]); err != nil {
			return DeploymentRecord{}, err
		}
		s.data.Deployments[i].UpdatedAt = time.Now().UTC()
		if err := s.saveLocked(); err != nil {
			return DeploymentRecord{}, err
		}
		return s.data.Deployments[i], nil
	}
	return DeploymentRecord{}, errors.New("deployment not found")
}

func (s *Store) DeleteDeployment(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, record := range s.data.Deployments {
		if record.ID == id {
			s.data.Deployments = append(s.data.Deployments[:i], s.data.Deployments[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("deployment not found")
}

func (s *Store) CreateSystemDeployment(record SystemDeploymentRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.SystemDeployments {
		if existing.ID == record.ID {
			return errors.New("system deployment already exists")
		}
	}
	s.data.SystemDeployments = append(s.data.SystemDeployments, record)
	if len(s.data.SystemDeployments) > 200 {
		s.data.SystemDeployments = s.data.SystemDeployments[len(s.data.SystemDeployments)-200:]
	}
	return s.saveLocked()
}

func (s *Store) ListSystemDeployments() []SystemDeploymentRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SystemDeploymentRecord, len(s.data.SystemDeployments))
	copy(out, s.data.SystemDeployments)
	return out
}

func (s *Store) GetSystemDeployment(id string) (SystemDeploymentRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.data.SystemDeployments {
		if record.ID == id {
			return record, true
		}
	}
	return SystemDeploymentRecord{}, false
}

func (s *Store) UpdateSystemDeployment(id string, mutate func(*SystemDeploymentRecord) error) (SystemDeploymentRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.SystemDeployments {
		if s.data.SystemDeployments[i].ID != id {
			continue
		}
		if err := mutate(&s.data.SystemDeployments[i]); err != nil {
			return SystemDeploymentRecord{}, err
		}
		s.data.SystemDeployments[i].UpdatedAt = time.Now().UTC()
		if err := s.saveLocked(); err != nil {
			return SystemDeploymentRecord{}, err
		}
		return s.data.SystemDeployments[i], nil
	}
	return SystemDeploymentRecord{}, errors.New("system deployment not found")
}

func (s *Store) AddGitHubEvent(record GitHubEventRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.GitHubEvents = append([]GitHubEventRecord{record}, s.data.GitHubEvents...)
	if len(s.data.GitHubEvents) > 100 {
		s.data.GitHubEvents = s.data.GitHubEvents[:100]
	}
	return s.saveLocked()
}

func (s *Store) ListGitHubEvents() []GitHubEventRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]GitHubEventRecord, len(s.data.GitHubEvents))
	copy(out, s.data.GitHubEvents)
	return out
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
