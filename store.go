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

type persistentState struct {
	UserHandle        string                   `json:"user_handle"`
	Credentials       []CredentialRecord       `json:"credentials"`
	Sessions          map[string]SessionRecord `json:"sessions"`
	PushSubscriptions []PushSubscriptionRecord `json:"push_subscriptions"`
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
