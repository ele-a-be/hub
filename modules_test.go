package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestValidateModuleManifest(t *testing.T) {
	raw := `{
		"version": 1,
		"title": "Demo",
		"status": {"command": ["echo", "{}"], "timeout_seconds": 10},
		"widgets": [
			{"type": "cards", "title": "Cards", "items": [{"label": "Host", "path": "host.active"}]},
			{"type": "table", "title": "Rows", "data_path": "rows", "columns": [{"label": "Name", "path": "name"}]},
			{"type": "markdown", "title": "Report", "path": "report"}
		],
		"actions": [
			{"id": "run", "label": "Run", "command": ["echo", "{{name}}", "{{flag}}"], "timeout_seconds": 30, "params": [
				{"name": "name", "type": "text", "default": "demo"},
				{"name": "flag", "type": "boolean", "default": false, "flag": "--flag"}
			]}
		]
	}`
	var manifest ModuleManifest
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
		t.Fatal(err)
	}
	if err := validateModuleManifest(&manifest); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	manifest.Version = 2
	if err := validateModuleManifest(&manifest); err == nil {
		t.Fatal("expected unsupported version error")
	}
	manifest.Version = 1
	manifest.Actions[0].ID = "bad id"
	if err := validateModuleManifest(&manifest); err == nil {
		t.Fatal("expected invalid action id error")
	}
}

func TestBuildActionArgv(t *testing.T) {
	action := ModuleAction{
		ID: "stream", Label: "Stream", Command: []string{"tool", "run", "{{host}}", "--rep", "{{rep}}", "{{keep_busy}}"},
		Params: []ModuleParam{
			{Name: "host", Type: "select", Options: []ModuleOption{{Value: "vibepollo"}, {Value: "rubylight"}}},
			{Name: "rep", Type: "number", Default: float64(1)},
			{Name: "keep_busy", Type: "boolean", Default: false, Flag: "--keep-busy"},
		},
	}
	params, err := validateActionParams(action, map[string]any{"host": "rubylight", "rep": float64(3), "keep_busy": true})
	if err != nil {
		t.Fatal(err)
	}
	argv, err := buildActionArgv(action, params, "/home/lucas/ele-a-be/gaming", "ele-a-be/gaming")
	if err != nil {
		t.Fatal(err)
	}
	want := "tool run rubylight --rep 3 --keep-busy"
	if strings.Join(argv, " ") != want {
		t.Fatalf("argv = %q, want %q", strings.Join(argv, " "), want)
	}
	params["keep_busy"] = false
	argv, err = buildActionArgv(action, params, "/home/lucas/ele-a-be/gaming", "ele-a-be/gaming")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(argv, " ") != "tool run rubylight --rep 3" {
		t.Fatalf("argv with flag off = %q", strings.Join(argv, " "))
	}
	if _, err := validateActionParams(action, map[string]any{"host": "invalid"}); err == nil {
		t.Fatal("expected select validation error")
	}
	if _, err := validateActionParams(action, map[string]any{"host": "rubylight", "rep": float64(1.5)}); err != nil {
		// no min/max set in this test
		t.Fatal(err)
	}
}

func TestDecorateTask(t *testing.T) {
	task := TaskRecord{ID: "tsk_abc"}
	decorated := decorateTask(task)
	if decorated.PanelURL != "/tasks/tsk_abc" {
		t.Fatalf("panel url = %q", decorated.PanelURL)
	}
	if task.PanelURL != "" {
		t.Fatal("decorateTask should not mutate the input copy")
	}
}

func TestGamingManifestIfPresent(t *testing.T) {
	raw, err := os.ReadFile("/home/lucas/src/gaming/.ele-a-be/panel.json")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("gaming manifest not present in this environment")
		}
		t.Fatal(err)
	}
	var manifest ModuleManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if err := validateModuleManifest(&manifest); err != nil {
		t.Fatalf("gaming manifest invalid: %v", err)
	}
	if len(manifest.Actions) == 0 || len(manifest.Widgets) == 0 {
		t.Fatal("gaming manifest is missing actions or widgets")
	}
}
