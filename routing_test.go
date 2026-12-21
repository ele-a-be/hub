package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func routingWorkerManager() *WorkerManager {
	return newWorkerManager([]workerConfig{
		{ID: "vps-local", Name: "VPS light worker", Kind: "light", MinAvailableMB: 700, MaxLoad: 1.5},
		{ID: "tower-worker", Name: "Tower worker", Kind: "heavy"},
		{ID: "laptop", Name: "Laptop worker", Kind: "laptop"},
	})
}

func TestTaskIsLight(t *testing.T) {
	cases := []struct {
		name string
		task TaskRecord
		want bool
	}{
		{"auto generic", TaskRecord{Directory: workspaceRoot}, true},
		{"auto legacy empty class", TaskRecord{Directory: workspaceRoot, WorkerClass: ""}, true},
		{"auto repo", TaskRecord{Directory: "/home/lucas/ele-a-be/hello"}, false},
		{"explicit light", TaskRecord{Directory: "/home/lucas/ele-a-be/hello", WorkerClass: "light"}, true},
		{"explicit heavy", TaskRecord{Directory: workspaceRoot, WorkerClass: "heavy"}, false},
		{"case insensitive", TaskRecord{Directory: "/home/lucas/ele-a-be/hello", WorkerClass: "LIGHT"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskIsLight(tc.task); got != tc.want {
				t.Fatalf("taskIsLight(%+v) = %v, want %v", tc.task, got, tc.want)
			}
		})
	}
}

func TestPickWorkerRoutingPreferenceAndGates(t *testing.T) {
	manager := &TaskManager{workers: routingWorkerManager()}
	good := hostResources{AvailableMB: 1200, Load1: 0.2}
	allOnline := map[string]bool{"vps-local": true, "tower-worker": true, "laptop": true}
	noneBusy := map[string]bool{}

	cases := []struct {
		name      string
		task      TaskRecord
		online    map[string]bool
		busy      map[string]bool
		resources hostResources
		want      string
	}{
		{
			"light prefers vps",
			TaskRecord{Directory: workspaceRoot},
			allOnline, noneBusy, good, "vps-local",
		},
		{
			"explicit light generic prefers vps",
			TaskRecord{Directory: workspaceRoot, WorkerClass: "light"},
			allOnline, noneBusy, good, "vps-local",
		},
		{
			"light low memory falls back to tower",
			TaskRecord{Directory: workspaceRoot},
			allOnline, noneBusy, hostResources{AvailableMB: 600, Load1: 0.1}, "tower-worker",
		},
		{
			"light high load falls back to tower",
			TaskRecord{Directory: workspaceRoot},
			allOnline, noneBusy, hostResources{AvailableMB: 1200, Load1: 1.6}, "tower-worker",
		},
		{
			"light vps offline goes to tower",
			TaskRecord{Directory: workspaceRoot},
			map[string]bool{"vps-local": false, "tower-worker": true, "laptop": true}, noneBusy, good, "tower-worker",
		},
		{
			"light vps and tower offline goes to laptop",
			TaskRecord{Directory: workspaceRoot},
			map[string]bool{"vps-local": false, "tower-worker": false, "laptop": true}, noneBusy,
			hostResources{AvailableMB: 600, Load1: 0.1}, "laptop",
		},
		{
			"light repo path skips vps even when resources allow",
			TaskRecord{Directory: "/home/lucas/ele-a-be/knowledge", WorkerClass: "light"},
			allOnline, noneBusy, good, "tower-worker",
		},
		{
			"heavy repo prefers tower over vps",
			TaskRecord{Directory: "/home/lucas/ele-a-be/hello"},
			allOnline, noneBusy, good, "tower-worker",
		},
		{
			"explicit heavy generic skips vps",
			TaskRecord{Directory: workspaceRoot, WorkerClass: "heavy"},
			allOnline, noneBusy, good, "tower-worker",
		},
		{
			"heavy tower offline falls back to laptop",
			TaskRecord{Directory: "/home/lucas/ele-a-be/hello"},
			map[string]bool{"vps-local": true, "tower-worker": false, "laptop": true}, noneBusy, good, "laptop",
		},
		{
			"busy vps moves to tower",
			TaskRecord{Directory: workspaceRoot},
			allOnline, map[string]bool{"vps-local": true}, good, "tower-worker",
		},
		{
			"busy vps and tower moves to laptop",
			TaskRecord{Directory: workspaceRoot},
			allOnline, map[string]bool{"vps-local": true, "tower-worker": true}, good, "laptop",
		},
		{
			"all busy queues",
			TaskRecord{Directory: workspaceRoot},
			allOnline, map[string]bool{"vps-local": true, "tower-worker": true, "laptop": true}, good, "",
		},
		{
			"all offline queues",
			TaskRecord{Directory: "/home/lucas/ele-a-be/hello"},
			map[string]bool{}, noneBusy, good, "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := manager.pickWorker(tc.task, tc.online, tc.busy, tc.resources); got != tc.want {
				t.Fatalf("pickWorker = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWorkerAvailableForQueuedNotification(t *testing.T) {
	manager := &TaskManager{workers: routingWorkerManager()}
	lightTask := TaskRecord{Directory: workspaceRoot}
	heavyTask := TaskRecord{Directory: "/home/lucas/ele-a-be/hello"}
	lowResources := hostResources{AvailableMB: 500, Load1: 0.1}
	good := hostResources{AvailableMB: 1000, Load1: 0.1}

	if manager.workerAvailableFor(lightTask, map[string]bool{}, good) {
		t.Fatalf("all offline should have no available worker")
	}
	if manager.workerAvailableFor(lightTask, map[string]bool{"vps-local": true}, lowResources) {
		t.Fatalf("resource-gated vps should not count as available")
	}
	if manager.workerAvailableFor(heavyTask, map[string]bool{"vps-local": true}, good) {
		t.Fatalf("light-only vps should not count as available for heavy task")
	}
	if !manager.workerAvailableFor(lightTask, map[string]bool{"tower-worker": true}, lowResources) {
		t.Fatalf("online tower should be available for light fallback")
	}
	if !manager.workerAvailableFor(heavyTask, map[string]bool{"laptop": true}, good) {
		t.Fatalf("online laptop should be available for heavy task")
	}
}

func TestHandleCreateTaskParsesWorkerClass(t *testing.T) {
	store, err := newStore(t.TempDir())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	manager := &TaskManager{store: store, workers: routingWorkerManager(), cfg: config{secretsDir: t.TempDir()}}
	cases := []struct {
		input string
		want  string
	}{
		{"light", "light"},
		{"HEAVY", "heavy"},
		{"", "auto"},
		{"anything", "auto"},
	}
	for _, tc := range cases {
		body := `{"title":"routing test","prompt":"reply ok","directory":"/home/lucas/ele-a-be","worker_class":"` + tc.input + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
		rec := httptest.NewRecorder()
		manager.handleCreateTask(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("input %q: status = %d body=%s", tc.input, rec.Code, rec.Body.String())
		}
		var response struct {
			Task TaskRecord `json:"task"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if response.Task.WorkerClass != tc.want {
			t.Fatalf("input %q: worker_class = %q, want %q", tc.input, response.Task.WorkerClass, tc.want)
		}
	}
}
