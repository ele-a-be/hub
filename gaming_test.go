package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildGamingCommandStream(t *testing.T) {
	plan, err := buildGamingCommand("stream_run", map[string]any{
		"host":               "rubylight",
		"client":             "artemis",
		"rep":                float64(2),
		"duration":           float64(20),
		"warmup":             float64(10),
		"presentmon_seconds": float64(15),
		"keep_busy":          true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "lab stream run rubylight artemis --rep 2 --duration 20 --warmup 10 --presentmon-seconds 15 --keep-busy"
	if plan.Args != want {
		t.Fatalf("args = %q, want %q", plan.Args, want)
	}
	if plan.Timeout < 10*time.Minute {
		t.Fatalf("timeout too short: %v", plan.Timeout)
	}
	if plan.Label == "" || plan.Action != "stream_run" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

func TestBuildGamingCommandMatrix(t *testing.T) {
	plan, err := buildGamingCommand("matrix_run", map[string]any{
		"hosts":              []any{"vibepollo", "rubylight", "vibepollo"},
		"clients":            []any{"moonlight", "nightjar"},
		"reps":               float64(2),
		"duration":           float64(30),
		"warmup":             float64(15),
		"presentmon_seconds": float64(20),
		"stop_on_error":      true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(plan.Args, "--hosts vibepollo,rubylight") {
		t.Fatalf("hosts not deduplicated/validated: %q", plan.Args)
	}
	if !strings.Contains(plan.Args, "--stop-on-error") {
		t.Fatalf("missing stop flag: %q", plan.Args)
	}
	if plan.Timeout <= 20*time.Minute || plan.Timeout > 2*time.Hour {
		t.Fatalf("unexpected matrix timeout: %v", plan.Timeout)
	}
}

func TestBuildGamingCommandValidation(t *testing.T) {
	cases := []struct {
		action string
		params map[string]any
	}{
		{"unknown", map[string]any{}},
		{"host_activate", map[string]any{"host": "apollo; rm -rf /"}},
		{"pair", map[string]any{"host": "vibepollo", "client": "sunshine"}},
		{"host_backup", map[string]any{"label": "bad label"}},
		{"stream_run", map[string]any{"host": "vibepollo", "client": "moonlight", "duration": float64(1)}},
		{"stream_run", map[string]any{"host": "vibepollo", "client": "moonlight", "rep": float64(1.5)}},
		{"matrix_run", map[string]any{"hosts": []any{}, "clients": []any{"moonlight"}}},
		{"matrix_run", map[string]any{"hosts": []any{"vibepollo"}, "clients": []any{"unknown"}}},
		{"cleanup", map[string]any{"keep_busy": "yes"}},
	}
	for _, tc := range cases {
		if _, err := buildGamingCommand(tc.action, tc.params); err == nil {
			t.Fatalf("expected error for %s %v", tc.action, tc.params)
		}
	}
}

func TestGamingJobRecovery(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	job := &GamingJobRecord{ID: "gj_test", Action: "preflight", Label: "Preflight", Status: "running", CreatedAt: now, StartedAt: now}
	raw, _ := json.Marshal(gamingJobsFile{Jobs: []*GamingJobRecord{job}})
	if err := os.WriteFile(filepath.Join(dir, "gaming-jobs.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	manager := newGamingManager(config{dataDir: dir}, nil, nil)
	if len(manager.jobs) != 1 || manager.jobs[0].Status != "interrupted" || manager.jobs[0].FinishedAt == nil {
		t.Fatalf("running job was not marked interrupted: %+v", manager.jobs)
	}
}

func TestParseGamingJSON(t *testing.T) {
	parsed, ok := parseGamingJSON("some log line\n{\"ok\": true, \"value\": 3}\n")
	if !ok {
		t.Fatal("expected JSON to parse")
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj["ok"] != true || obj["value"] != float64(3) {
		t.Fatalf("unexpected parsed JSON: %#v", parsed)
	}
	if _, ok := parseGamingJSON("not json"); ok {
		t.Fatal("expected non-JSON to fail")
	}
}
