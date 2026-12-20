package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type recordedAlert struct {
	title string
	body  string
	tag   string
}

func seedRunningDeployment(t *testing.T, store *Store, id, repo, host, kind string, port int) DeploymentRecord {
	t.Helper()
	now := time.Now().UTC().Add(-time.Minute)
	record := DeploymentRecord{
		ID:        id,
		Repo:      repo,
		Ref:       "main",
		SHA:       "sha",
		Image:     "ghcr.io/ele-a-be/" + repo + ":" + id,
		Container: "ea-" + id,
		Host:      host,
		Port:      port,
		Kind:      kind,
		Status:    "running",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateDeployment(record); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	return record
}

func deploymentByID(t *testing.T, store *Store, id string) DeploymentRecord {
	t.Helper()
	for _, record := range store.ListDeployments() {
		if record.ID == id {
			return record
		}
	}
	t.Fatalf("deployment %s not found", id)
	return DeploymentRecord{}
}

func TestHealthMonitorTransitionsAndAlerts(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	prod := seedRunningDeployment(t, store, "dep_prod", "ele-a-be/hello", "hello.apps.test", "production", 10050)
	preview := seedRunningDeployment(t, store, "dep_prev", "ele-a-be/hello", "hello-abc.preview.test", "preview", 10051)

	monitor := newHealthMonitor(store, nil, config{healthIntervalSeconds: 3600, healthFailureThreshold: 2})
	healthy := true
	var probedPorts []int
	monitor.check = func(_ context.Context, port int) error {
		probedPorts = append(probedPorts, port)
		if healthy {
			return nil
		}
		return errors.New("connection refused")
	}
	var alerts []recordedAlert
	monitor.alert = func(_ context.Context, title, body, tag string) {
		alerts = append(alerts, recordedAlert{title: title, body: body, tag: tag})
	}

	// Initial healthy probe records healthy silently and ignores previews.
	monitor.checkOnce(context.Background())
	if len(probedPorts) != 1 || probedPorts[0] != prod.Port {
		t.Fatalf("probed ports = %v, want only production port %d", probedPorts, prod.Port)
	}
	updated := deploymentByID(t, store, prod.ID)
	if updated.Health != "healthy" || updated.HealthError != "" {
		t.Fatalf("initial health = %q error=%q, want healthy", updated.Health, updated.HealthError)
	}
	if previewRecord := deploymentByID(t, store, preview.ID); previewRecord.Health != "" {
		t.Fatalf("preview health was touched: %+v", previewRecord)
	}
	if len(alerts) != 0 {
		t.Fatalf("initial healthy check should not alert: %+v", alerts)
	}

	// First failure below threshold keeps healthy and does not alert.
	healthy = false
	monitor.checkOnce(context.Background())
	if current := deploymentByID(t, store, prod.ID); current.Health != "healthy" {
		t.Fatalf("health changed before failure threshold: %+v", current)
	}
	if len(alerts) != 0 {
		t.Fatalf("alert sent before threshold: %+v", alerts)
	}

	// Second failure crosses threshold: unhealthy + one alert.
	monitor.checkOnce(context.Background())
	current := deploymentByID(t, store, prod.ID)
	if current.Health != "unhealthy" || !strings.Contains(current.HealthError, "connection refused") {
		t.Fatalf("expected unhealthy record, got %+v", current)
	}
	if len(alerts) != 1 || !strings.Contains(alerts[0].title, "App unhealthy: "+prod.Host) || alerts[0].tag != "health-"+prod.ID {
		t.Fatalf("unexpected unhealthy alerts: %+v", alerts)
	}

	// Further failures do not spam duplicate alerts.
	monitor.checkOnce(context.Background())
	if len(alerts) != 1 {
		t.Fatalf("duplicate unhealthy alert: %+v", alerts)
	}

	// Recovery clears the error and sends one recovery alert.
	healthy = true
	monitor.checkOnce(context.Background())
	current = deploymentByID(t, store, prod.ID)
	if current.Health != "healthy" || current.HealthError != "" {
		t.Fatalf("expected recovered record, got %+v", current)
	}
	if len(alerts) != 2 || !strings.Contains(alerts[1].title, "App recovered: "+prod.Host) || alerts[1].tag != "health-"+prod.ID {
		t.Fatalf("unexpected recovery alerts: %+v", alerts)
	}
}

func TestHealthMonitorThresholdOneInitialFailureAlerts(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	prod := seedRunningDeployment(t, store, "dep_first", "ele-a-be/playground", "playground.apps.test", "production", 10060)
	monitor := newHealthMonitor(store, nil, config{healthIntervalSeconds: 3600, healthFailureThreshold: 1})
	monitor.check = func(_ context.Context, _ int) error { return errors.New("dial tcp: connection refused") }
	alerts := 0
	monitor.alert = func(_ context.Context, _, _, _ string) { alerts++ }
	monitor.checkOnce(context.Background())
	current := deploymentByID(t, store, prod.ID)
	if current.Health != "unhealthy" {
		t.Fatalf("health = %q, want unhealthy", current.Health)
	}
	if alerts != 1 {
		t.Fatalf("alerts = %d, want 1", alerts)
	}
}

func TestHealthMonitorIgnoresStoppedAndNonProductionDeployments(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	seedRunningDeployment(t, store, "dep_prev", "ele-a-be/hello", "hello-abc.preview.test", "preview", 10070)
	failed := seedRunningDeployment(t, store, "dep_fail", "ele-a-be/hello", "failed.apps.test", "production", 10071)
	if _, err := store.UpdateDeployment(failed.ID, func(r *DeploymentRecord) error {
		r.Status = "failed"
		return nil
	}); err != nil {
		t.Fatalf("UpdateDeployment: %v", err)
	}
	monitor := newHealthMonitor(store, nil, config{healthIntervalSeconds: 3600, healthFailureThreshold: 1})
	calls := 0
	monitor.check = func(_ context.Context, _ int) error {
		calls++
		return nil
	}
	monitor.alert = func(_ context.Context, _, _, _ string) { t.Fatalf("unexpected alert") }
	monitor.checkOnce(context.Background())
	if calls != 0 {
		t.Fatalf("check called %d times for non-running/non-production records", calls)
	}
}

func TestProbeHealth(t *testing.T) {
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer okServer.Close()
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badServer.Close()
	portOf := func(server *httptest.Server) int {
		return server.Listener.Addr().(*net.TCPAddr).Port
	}
	if err := probeHealth(context.Background(), portOf(okServer)); err != nil {
		t.Fatalf("healthy probe failed: %v", err)
	}
	if err := probeHealth(context.Background(), portOf(badServer)); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("expected HTTP 503 probe error, got %v", err)
	}
}
