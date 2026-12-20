package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
	if len(updated.Revisions) != 2 || updated.Revisions[0].Image != old.Image || updated.Revisions[1].Image != "ghcr.io/ele-a-be/hello:new" || updated.Revisions[1].SHA != "newsha" {
		t.Fatalf("revision history not seeded/appended: %+v", updated.Revisions)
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
	if updated.Status != "running" || updated.Kind != "production" || updated.Host != "newapp.apps.test" || updated.Port != 10000 || updated.Container == "" || len(updated.Revisions) != 1 || updated.Revisions[0].Image != "ghcr.io/ele-a-be/newapp:sha1" {
		t.Fatalf("unexpected first deploy record: %+v", updated)
	}
}

func TestDeployProductionHistoryDedupesAndBounds(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	dm.runDocker = func(_ context.Context, _ ...string) (string, error) { return "", nil }
	dm.healthCheck = func(_ context.Context, _ int) error { return nil }
	ctx := context.Background()
	// Fresh deploy records one revision.
	record, err := dm.deployProduction(ctx, "ele-a-be/hist", "main", "sha1", "ghcr.io/ele-a-be/hist:sha1")
	if err != nil {
		t.Fatalf("deploy 1: %v", err)
	}
	if len(record.Revisions) != 1 || record.Revisions[0].SHA != "sha1" {
		t.Fatalf("deploy 1 revisions = %+v", record.Revisions)
	}
	// Different revision appends and becomes active last.
	record, err = dm.deployProduction(ctx, "ele-a-be/hist", "main", "sha2", "ghcr.io/ele-a-be/hist:sha2")
	if err != nil {
		t.Fatalf("deploy 2: %v", err)
	}
	if len(record.Revisions) != 2 || record.Revisions[0].SHA != "sha1" || record.Revisions[1].SHA != "sha2" {
		t.Fatalf("deploy 2 revisions = %+v", record.Revisions)
	}
	// Redeploying the same image/SHA does not duplicate history.
	record, err = dm.deployProduction(ctx, "ele-a-be/hist", "main", "sha2", "ghcr.io/ele-a-be/hist:sha2")
	if err != nil {
		t.Fatalf("deploy 2 repeat: %v", err)
	}
	if len(record.Revisions) != 2 || record.Revisions[1].Image != "ghcr.io/ele-a-be/hist:sha2" {
		t.Fatalf("dedupe failed: %+v", record.Revisions)
	}
	// History is capped and never grows unbounded.
	for i := 3; i <= maxProductionRevisions+5; i++ {
		sha := "sha" + strings.Repeat("x", i)
		record, err = dm.deployProduction(ctx, "ele-a-be/hist", "main", sha, "ghcr.io/ele-a-be/hist:"+sha)
		if err != nil {
			t.Fatalf("deploy cap %d: %v", i, err)
		}
	}
	if len(record.Revisions) != maxProductionRevisions || record.Revisions[len(record.Revisions)-1].SHA != record.SHA {
		t.Fatalf("history cap/active ordering wrong: %d revisions, current=%s", len(record.Revisions), record.SHA)
	}
	if record.Revisions[0].SHA == record.SHA {
		t.Fatalf("oldest revision should not be current: %+v", record.Revisions)
	}
}

func TestRollbackTargetAndHandler(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	now := time.Now().UTC().Add(-2 * time.Hour)
	revisions := []DeploymentRevision{
		{Image: "ghcr.io/ele-a-be/hello:v1", Ref: "main", SHA: "sha1", DeployedAt: now},
		{Image: "ghcr.io/ele-a-be/hello:v2", Ref: "main", SHA: "sha2", DeployedAt: now.Add(time.Hour)},
	}
	record := DeploymentRecord{
		ID:        "dep_hello",
		Repo:      "ele-a-be/hello",
		Ref:       "main",
		SHA:       "sha2",
		Image:     "ghcr.io/ele-a-be/hello:v2",
		Container: "old-container",
		Host:      "hello.apps.test",
		Port:      10000,
		Kind:      "production",
		Status:    "running",
		Health:    "healthy",
		Revisions: revisions,
		CreatedAt: now,
		UpdatedAt: now.Add(time.Hour),
	}
	if err := store.CreateDeployment(record); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	target, ok := rollbackTarget(record)
	if !ok || target.Image != "ghcr.io/ele-a-be/hello:v1" || target.SHA != "sha1" || target.Ref != "main" {
		t.Fatalf("rollbackTarget = %+v ok=%v", target, ok)
	}

	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	var calls [][]string
	dm.runDocker = func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, dockerCall(args...))
		return "", nil
	}
	dm.healthCheck = func(_ context.Context, _ int) error { return nil }
	req := httptest.NewRequest(http.MethodPost, "/api/deployments/dep_hello/rollback", nil)
	req.SetPathValue("id", "dep_hello")
	rec := httptest.NewRecorder()
	dm.handleRollbackDeployment(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Deployment struct {
			ID        string               `json:"id"`
			Status    string               `json:"status"`
			SHA       string               `json:"sha"`
			Image     string               `json:"image"`
			Revisions []DeploymentRevision `json:"revisions"`
		} `json:"deployment"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Deployment.Status != "running" || body.Deployment.SHA != "sha1" || body.Deployment.Image != "ghcr.io/ele-a-be/hello:v1" {
		t.Fatalf("unexpected rollback response: %+v", body.Deployment)
	}
	if len(body.Deployment.Revisions) != 2 || body.Deployment.Revisions[0].SHA != "sha2" || body.Deployment.Revisions[1].SHA != "sha1" {
		t.Fatalf("history after rollback should move v1 to active end: %+v", body.Deployment.Revisions)
	}
	if !hasCall(calls, "rm", "-f", "old-container") {
		t.Fatalf("old container not removed after successful rollback: %v", calls)
	}
	stored := deploymentByID(t, store, "dep_hello")
	if stored.SHA != "sha1" || stored.Image != "ghcr.io/ele-a-be/hello:v1" || stored.Health != "healthy" || len(stored.Revisions) != 2 {
		t.Fatalf("stored rollback state wrong: %+v", stored)
	}
}

func TestRollbackHandlerRejectsNoPreviousRevision(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	now := time.Now().UTC()
	record := DeploymentRecord{
		ID: "dep_one", Repo: "ele-a-be/one", SHA: "sha1", Image: "ghcr.io/ele-a-be/one:v1",
		Container: "one-container", Host: "one.apps.test", Port: 10000, Kind: "production",
		Status: "running", CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateDeployment(record); err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	target, ok := rollbackTarget(record)
	if ok || target.Image != "" {
		t.Fatalf("legacy single-version record should have no rollback target: %+v ok=%v", target, ok)
	}
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	req := httptest.NewRequest(http.MethodPost, "/api/deployments/dep_one/rollback", nil)
	req.SetPathValue("id", "dep_one")
	rec := httptest.NewRecorder()
	dm.handleRollbackDeployment(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}

	preview := DeploymentRecord{
		ID: "dep_prev", Repo: "ele-a-be/one", Image: "ghcr.io/ele-a-be/one:v1", Container: "prev-container",
		Host: "one-abc.preview.test", Port: 10001, Kind: "preview", Status: "running", CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateDeployment(preview); err != nil {
		t.Fatalf("CreateDeployment preview: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/deployments/dep_prev/rollback", nil)
	req.SetPathValue("id", "dep_prev")
	rec = httptest.NewRecorder()
	dm.handleRollbackDeployment(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("preview rollback status = %d, want 400", rec.Code)
	}
}
