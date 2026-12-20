package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

type TaskMessage struct {
	Role string    `json:"role"`
	Text string    `json:"text"`
	Time time.Time `json:"time"`
}

type PendingPermission struct {
	ID        string   `json:"id"`
	Action    string   `json:"action"`
	Resources []string `json:"resources"`
}

type TaskRecord struct {
	ID               string              `json:"id"`
	Title            string              `json:"title"`
	Prompt           string              `json:"prompt"`
	Directory        string              `json:"directory"`
	Model            string              `json:"model"`
	Agent            string              `json:"agent"`
	WorkerClass      string              `json:"worker_class,omitempty"`
	WorkerID         string              `json:"worker_id,omitempty"`
	Status           string              `json:"status"`
	SessionID        string              `json:"session_id,omitempty"`
	Error            string              `json:"error,omitempty"`
	Summary          string              `json:"summary,omitempty"`
	Messages         []TaskMessage       `json:"messages,omitempty"`
	Permissions      []PendingPermission `json:"permissions,omitempty"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
	StartedAt        *time.Time          `json:"started_at,omitempty"`
	FinishedAt       *time.Time          `json:"finished_at,omitempty"`
	QueuedNotifiedAt *time.Time          `json:"queued_notified_at,omitempty"`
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

type persistentState struct {
	UserHandle        string                   `json:"user_handle"`
	Credentials       []CredentialRecord       `json:"credentials"`
	Sessions          map[string]SessionRecord `json:"sessions"`
	PushSubscriptions []PushSubscriptionRecord `json:"push_subscriptions"`
	Tasks             []TaskRecord             `json:"tasks"`
	Deployments       []DeploymentRecord       `json:"deployments"`
	GitHubEvents      []GitHubEventRecord      `json:"github_events,omitempty"`
	VAPIDPublicKey    string                   `json:"vapid_public_key"`
	VAPIDPrivateKey   string                   `json:"vapid_private_key"`
}

type Store struct {
	mu   sync.Mutex
	path string
	data persistentState
}

func newStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := &Store{path: filepath.Join(dataDir, "state.json")}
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
	return s.saveLocked()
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
		return cloneTask(s.data.Tasks[i]), nil
	}
	return TaskRecord{}, errors.New("task not found")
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

func cloneTask(task TaskRecord) TaskRecord {
	out := task
	if task.Messages != nil {
		out.Messages = append([]TaskMessage(nil), task.Messages...)
	}
	if task.Permissions != nil {
		out.Permissions = make([]PendingPermission, len(task.Permissions))
		for i, permission := range task.Permissions {
			out.Permissions[i] = permission
			out.Permissions[i].Resources = append([]string(nil), permission.Resources...)
		}
	}
	if task.StartedAt != nil {
		t := *task.StartedAt
		out.StartedAt = &t
	}
	if task.FinishedAt != nil {
		t := *task.FinishedAt
		out.FinishedAt = &t
	}
	if task.QueuedNotifiedAt != nil {
		t := *task.QueuedNotifiedAt
		out.QueuedNotifiedAt = &t
	}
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
