package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type workerConfig struct {
	ID           string
	Name         string
	Kind         string
	URL          string
	PasswordFile string

	// Optional resource gate for workers running on the Hub host itself.
	MinAvailableMB int
	MaxLoad        float64
}

type WorkerStatus struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	Online      bool      `json:"online"`
	Version     string    `json:"version,omitempty"`
	Hostname    string    `json:"hostname,omitempty"`
	Error       string    `json:"error,omitempty"`
	LastChecked time.Time `json:"last_checked"`
}

type WorkerManager struct {
	configs    []workerConfig
	client     *http.Client
	longClient *http.Client

	mu       sync.Mutex
	statuses map[string]WorkerStatus
}

func newWorkerManager(configs []workerConfig) *WorkerManager {
	manager := &WorkerManager{
		configs:    configs,
		client:     &http.Client{Timeout: 6 * time.Second},
		longClient: &http.Client{Timeout: 90 * time.Second},
		statuses:   map[string]WorkerStatus{},
	}
	for _, cfg := range configs {
		manager.statuses[cfg.ID] = WorkerStatus{
			ID:   cfg.ID,
			Name: cfg.Name,
			Kind: cfg.Kind,
		}
	}
	return manager
}

func (m *WorkerManager) get(id string) (workerConfig, bool) {
	for _, cfg := range m.configs {
		if cfg.ID == id {
			return cfg, true
		}
	}
	return workerConfig{}, false
}

func (m *WorkerManager) password(cfg workerConfig) (string, error) {
	raw, err := os.ReadFile(cfg.PasswordFile)
	if err != nil {
		return "", fmt.Errorf("read worker password: %w", err)
	}
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", errors.New("empty worker password")
	}
	return value, nil
}

func (m *WorkerManager) request(ctx context.Context, workerID, method, apiPath string, payload any) ([]byte, error) {
	return m.requestWithClient(ctx, m.client, workerID, method, apiPath, payload)
}

// requestLong is used for prompts that may carry base64 file attachments.
func (m *WorkerManager) requestLong(ctx context.Context, workerID, method, apiPath string, payload any) ([]byte, error) {
	client := m.longClient
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return m.requestWithClient(ctx, client, workerID, method, apiPath, payload)
}

func (m *WorkerManager) requestWithClient(ctx context.Context, client *http.Client, workerID, method, apiPath string, payload any) ([]byte, error) {
	cfg, ok := m.get(workerID)
	if !ok {
		return nil, errors.New("unknown worker")
	}
	password, err := m.password(cfg)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.URL, "/")+apiPath, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("opencode", password)
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("worker %s returned HTTP %d", workerID, resp.StatusCode)
	}
	return raw, nil
}

func (m *WorkerManager) checkOne(ctx context.Context, cfg workerConfig) WorkerStatus {
	status := WorkerStatus{
		ID:          cfg.ID,
		Name:        cfg.Name,
		Kind:        cfg.Kind,
		LastChecked: time.Now().UTC(),
	}
	if cfg.URL == "" {
		status.Error = "worker URL is not configured"
		return status
	}
	checkCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	raw, err := m.request(checkCtx, cfg.ID, http.MethodGet, "/api/info", nil)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	var info struct {
		Version  string `json:"version"`
		Hostname string `json:"hostname"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		status.Error = "invalid worker info response"
		return status
	}
	status.Online = true
	status.Version = info.Version
	status.Hostname = info.Hostname
	return status
}

func (m *WorkerManager) CheckAll(ctx context.Context) []WorkerStatus {
	out := make([]WorkerStatus, len(m.configs))
	var wg sync.WaitGroup
	for i, cfg := range m.configs {
		wg.Add(1)
		go func(index int, config workerConfig) {
			defer wg.Done()
			out[index] = m.checkOne(ctx, config)
		}(i, cfg)
	}
	wg.Wait()
	m.mu.Lock()
	for _, status := range out {
		m.statuses[status.ID] = status
	}
	m.mu.Unlock()
	return out
}

func (m *WorkerManager) Snapshot() []WorkerStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]WorkerStatus, 0, len(m.configs))
	for _, cfg := range m.configs {
		out = append(out, m.statuses[cfg.ID])
	}
	return out
}
