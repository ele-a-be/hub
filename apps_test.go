package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestListAppsSummarizesProductionPreviewsAndPreviousRevision(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	now := time.Now().UTC().Add(-time.Hour)
	prod := DeploymentRecord{
		ID: "dep_play", Repo: "ele-a-be/playground", Ref: "main", SHA: "2222222",
		Image: "ghcr.io/ele-a-be/playground:two", Container: "play-prod", Host: "playground.apps.test",
		Port: 10010, Kind: "production", Status: "running", Health: "healthy",
		Revisions: []DeploymentRevision{
			{Image: "ghcr.io/ele-a-be/playground:one", Ref: "main", SHA: "1111111", DeployedAt: now},
			{Image: "ghcr.io/ele-a-be/playground:two", Ref: "main", SHA: "2222222", DeployedAt: now.Add(30 * time.Minute)},
		},
		CreatedAt: now, UpdatedAt: now.Add(30 * time.Minute),
	}
	if err := store.CreateDeployment(prod); err != nil {
		t.Fatalf("CreateDeployment prod: %v", err)
	}
	for i, host := range []string{"playground-abc.preview.test", "playground-def.preview.test"} {
		if err := store.CreateDeployment(DeploymentRecord{
			ID: "dep_prev_" + host, Repo: "ele-a-be/playground", Image: "ghcr.io/ele-a-be/playground:prev", Container: "prev-" + string(rune('a'+i)),
			Host: host, Port: 10011 + i, Kind: "preview", Status: "running", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("CreateDeployment preview: %v", err)
		}
	}
	// A failed first production deploy should still be listed.
	if err := store.CreateDeployment(DeploymentRecord{
		ID: "dep_fail", Repo: "ele-a-be/broken", Image: "ghcr.io/ele-a-be/broken:bad", Container: "broken-fail",
		Host: "broken.apps.test", Port: 10020, Kind: "production", Status: "failed", Error: "pull failed",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateDeployment failed prod: %v", err)
	}

	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	rec := httptest.NewRecorder()
	dm.handleListApps(rec, httptest.NewRequest(http.MethodGet, "/api/apps", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Apps []appSummary `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Apps) != 2 {
		t.Fatalf("apps = %+v, want 2", body.Apps)
	}
	apps := map[string]appSummary{}
	for _, app := range body.Apps {
		apps[app.Name] = app
	}
	play := apps["playground"]
	if play.URL != "https://playground.apps.test" || play.Status != "running" || play.Health != "healthy" || play.SHA != "2222222" || play.RevisionCount != 2 || play.PreviewCount != 2 {
		t.Fatalf("unexpected playground summary: %+v", play)
	}
	if play.Previous == nil || play.Previous.SHA != "1111111" || play.Previous.Image != "ghcr.io/ele-a-be/playground:one" {
		t.Fatalf("previous revision = %+v, want 1111111", play.Previous)
	}
	if !play.DeployedAt.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("deployed_at = %v, want latest revision time", play.DeployedAt)
	}
	broken := apps["broken"]
	if broken.Status != "failed" || broken.Health != "" || broken.RevisionCount != 0 || broken.Previous != nil || broken.PreviewCount != 0 {
		t.Fatalf("unexpected broken summary: %+v", broken)
	}
}

func TestDeployProductionSendsNotificationsSuccessAndFailure(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	seedProduction(t, store)
	dm := newDeployManager(store, config{appsDomain: "apps.test", previewDomain: "preview.test"})
	dm.runDocker = func(_ context.Context, _ ...string) (string, error) { return "", nil }
	healthy := true
	dm.healthCheck = func(_ context.Context, _ int) error {
		if healthy {
			return nil
		}
		return errors.New("connection refused")
	}
	type alert struct{ title, body, tag string }
	var alerts []alert
	dm.notify = func(_ context.Context, title, body, tag string) {
		alerts = append(alerts, alert{title: title, body: body, tag: tag})
	}

	if _, err := dm.deployProduction(context.Background(), "ele-a-be/hello", "main", "abcdef123456", "ghcr.io/ele-a-be/hello:abcdef123456"); err != nil {
		t.Fatalf("successful deploy: %v", err)
	}
	if len(alerts) != 1 || alerts[0].title != "Deployed: hello.apps.test" || !strings.Contains(alerts[0].body, "abcdef1") || alerts[0].tag != "deploy-dep_old" {
		t.Fatalf("unexpected success alerts: %+v", alerts)
	}

	healthy = false
	if _, err := dm.deployProduction(context.Background(), "ele-a-be/hello", "main", "badsha123", "ghcr.io/ele-a-be/hello:badsha123"); err == nil {
		t.Fatalf("expected failing deploy error")
	}
	if len(alerts) != 2 {
		t.Fatalf("expected failure alert, got %+v", alerts)
	}
	failure := alerts[1]
	if failure.title != "Deploy failed: hello.apps.test" || !strings.Contains(failure.body, "Previous version remains active") || !strings.Contains(failure.body, "connection refused") {
		t.Fatalf("unexpected failure alert: %+v", failure)
	}
}
