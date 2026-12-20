package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func seedProduction(t *testing.T, store *Store) DeploymentRecord {
	t.Helper()
	now := time.Now().UTC().Add(-time.Hour)
	record := DeploymentRecord{
		ID:        "dep_old",
		Repo:      "ele-a-be/hello",
		Ref:       "main",
		SHA:       "oldsha",
		Image:     "ghcr.io/ele-a-be/hello:old",
		Container: "old-container",
		Host:      "hello.apps.test",
		Port:      10000,
		Kind:      "production",
		Status:    "running",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateDeployment(record); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	return record
}

func dockerCall(args ...string) []string {
	return append([]string(nil), args...)
}

func hasCall(calls [][]string, wanted ...string) bool {
	for _, call := range calls {
		if slices.Equal(call, wanted) {
			return true
		}
	}
	return false
}

func runCallArgs(t *testing.T, calls [][]string) []string {
	t.Helper()
	for _, call := range calls {
		if len(call) > 0 && call[0] == "run" {
			return call
		}
	}
	t.Fatalf("no docker run call recorded: %v", calls)
	return nil
}

func TestDeployProductionSwitchesAfterHealthy(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	old := seedProduction(t, store)
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	var calls [][]string
	dm.runDocker = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, dockerCall(args...))
		return "", nil
	}
	healthPort := 0
	dm.healthCheck = func(_ context.Context, port int) error {
		healthPort = port
		if port != 10001 {
			t.Errorf("health check port = %d, want 10001", port)
		}
		// The old record must still be active while the new container is
		// being verified; otherwise the proxy would drop traffic mid-deploy.
		current := store.ListDeployments()
		if len(current) != 1 || current[0].Container != old.Container || current[0].Image != old.Image || current[0].Port != old.Port || current[0].Status != "running" {
			t.Errorf("record changed before healthcheck passed: %+v", current)
		}
		return nil
	}
	updated, err := dm.deployProduction(context.Background(), "ele-a-be/hello", "main", "newsha", "ghcr.io/ele-a-be/hello:new")
	if err != nil {
		t.Fatalf("deployProduction: %v", err)
	}
	if healthPort != 10001 {
		t.Fatalf("health check not called on expected port, got %d", healthPort)
	}
	if updated.ID != old.ID || updated.Status != "running" || updated.Image != "ghcr.io/ele-a-be/hello:new" || updated.SHA != "newsha" || updated.Port != 10001 || updated.Container == old.Container || updated.Health != "healthy" || updated.HealthError != "" {
		t.Fatalf("unexpected updated record: %+v", updated)
	}
	stored := store.ListDeployments()
	if len(stored) != 1 || stored[0].Container != updated.Container || stored[0].Port != updated.Port || stored[0].Image != updated.Image {
		t.Fatalf("stored record was not switched: %+v", stored)
	}
	runArgs := runCallArgs(t, calls)
	if !slices.Contains(runArgs, updated.Container) || !slices.Contains(runArgs, "127.0.0.1:10001:8080") || !slices.Contains(runArgs, "ghcr.io/ele-a-be/hello:new") {
		t.Fatalf("docker run missing new container/port/image: %v", runArgs)
	}
	if !hasCall(calls, "rm", "-f", old.Container) {
		t.Fatalf("old container was not removed after success: %v", calls)
	}
	if hasCall(calls, "rm", "-f", updated.Container) {
		t.Fatalf("new container was removed after success: %v", calls)
	}
}

func TestDeployProductionRollsBackOnHealthFailure(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	old := seedProduction(t, store)
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	var calls [][]string
	dm.runDocker = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, dockerCall(args...))
		return "", nil
	}
	dm.healthCheck = func(_ context.Context, _ int) error {
		return errors.New("unhealthy")
	}
	updated, err := dm.deployProduction(context.Background(), "ele-a-be/hello", "main", "badsha", "ghcr.io/ele-a-be/hello:bad")
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	if updated.ID != old.ID || updated.Status != "running" || updated.Image != old.Image || updated.Container != old.Container || updated.Port != old.Port {
		t.Fatalf("returned record should describe the still-active old deployment: %+v", updated)
	}
	if !strings.Contains(updated.Error, "rolled back") {
		t.Fatalf("returned record missing rollback error: %q", updated.Error)
	}
	stored := store.ListDeployments()
	if len(stored) != 1 || stored[0].Image != old.Image || stored[0].Container != old.Container || stored[0].Port != old.Port || stored[0].Status != "running" || stored[0].Error != "" {
		t.Fatalf("old record was modified during failed deploy: %+v", stored)
	}
	runArgs := runCallArgs(t, calls)
	nameIndex := slices.Index(runArgs, "--name")
	if nameIndex < 0 || nameIndex+1 >= len(runArgs) {
		t.Fatalf("run args missing --name: %v", runArgs)
	}
	newContainer := runArgs[nameIndex+1]
	if newContainer == old.Container {
		t.Fatalf("new container reused old name %q", newContainer)
	}
	if !hasCall(calls, "rm", "-f", newContainer) {
		t.Fatalf("failed new container was not removed: %v", calls)
	}
	if hasCall(calls, "rm", "-f", old.Container) {
		t.Fatalf("old container was removed during rollback: %v", calls)
	}
}

func TestDeployProductionRollsBackOnPullFailure(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	old := seedProduction(t, store)
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	dm.runDocker = func(_ context.Context, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "pull" {
			return "", errors.New("manifest unknown")
		}
		return "", nil
	}
	healthCalled := false
	dm.healthCheck = func(_ context.Context, _ int) error {
		healthCalled = true
		return nil
	}
	updated, err := dm.deployProduction(context.Background(), "ele-a-be/hello", "main", "badsha", "ghcr.io/ele-a-be/hello:missing")
	if err == nil || !strings.Contains(err.Error(), "pull image") {
		t.Fatalf("expected pull error, got %v", err)
	}
	if healthCalled {
		t.Fatalf("health check should not run after pull failure")
	}
	if updated.ID != old.ID || updated.Image != old.Image || updated.Container != old.Container || updated.Port != old.Port || !strings.Contains(updated.Error, "rolled back") {
		t.Fatalf("unexpected returned record: %+v", updated)
	}
	stored := store.ListDeployments()
	if len(stored) != 1 || stored[0].Image != old.Image || stored[0].Container != old.Container || stored[0].Port != old.Port || stored[0].Status != "running" || stored[0].Error != "" {
		t.Fatalf("old record was modified after pull failure: %+v", stored)
	}
}

func TestDeployProductionFirstDeployFailureMarksFailed(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	var calls [][]string
	dm.runDocker = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, dockerCall(args...))
		if len(args) > 0 && args[0] == "run" {
			return "", errors.New("container exited")
		}
		return "", nil
	}
	dm.healthCheck = func(_ context.Context, _ int) error {
		t.Fatalf("health check should not run after start failure")
		return nil
	}
	updated, err := dm.deployProduction(context.Background(), "ele-a-be/newapp", "main", "sha1", "ghcr.io/ele-a-be/newapp:sha1")
	if err == nil || !strings.Contains(err.Error(), "start container") {
		t.Fatalf("expected start error, got %v", err)
	}
	if updated.Status != "failed" || updated.Host != "newapp.apps.test" || !strings.Contains(updated.Error, "start container") {
		t.Fatalf("unexpected failed record: %+v", updated)
	}
	stored := store.ListDeployments()
	if len(stored) != 1 || stored[0].Status != "failed" || stored[0].Error == "" {
		t.Fatalf("failed first deploy was not persisted: %+v", stored)
	}
	runArgs := runCallArgs(t, calls)
	nameIndex := slices.Index(runArgs, "--name")
	if nameIndex < 0 || !hasCall(calls, "rm", "-f", runArgs[nameIndex+1]) {
		t.Fatalf("failed container was not cleaned up: %v", calls)
	}
}

func TestDeployProductionFirstDeploySuccess(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	dm.runDocker = func(_ context.Context, _ ...string) (string, error) { return "", nil }
	dm.healthCheck = func(_ context.Context, _ int) error { return nil }
	updated, err := dm.deployProduction(context.Background(), "ele-a-be/newapp", "main", "sha1", "ghcr.io/ele-a-be/newapp:sha1")
	if err != nil {
		t.Fatalf("deployProduction: %v", err)
	}
	if updated.Status != "running" || updated.Kind != "production" || updated.Host != "newapp.apps.test" || updated.Port != 10000 || updated.Container == "" {
		t.Fatalf("unexpected first deploy record: %+v", updated)
	}
}
