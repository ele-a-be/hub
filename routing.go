package main

import (
	"os"
	"strconv"
	"strings"
)

type hostResources struct {
	AvailableMB int
	Load1       float64
}

func readHostResources() hostResources {
	var resources hostResources
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "MemAvailable:") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					resources.AvailableMB = int(kb / 1024)
				}
			}
			break
		}
	}
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if load, err := strconv.ParseFloat(fields[0], 64); err == nil {
				resources.Load1 = load
			}
		}
	}
	return resources
}

// taskIsLight decides whether the VPS light worker is allowed to take a task.
// Explicit worker_class wins; auto sends generic /home/lucas/ele-a-be tasks to
// the light tier and repository-specific subdirectories to the heavy tier.
func taskIsLight(task TaskRecord) bool {
	switch strings.ToLower(strings.TrimSpace(task.WorkerClass)) {
	case "light":
		return true
	case "heavy":
		return false
	default:
		return task.Directory == workspaceRoot
	}
}

func workerResourceReady(cfg workerConfig, resources hostResources) bool {
	if cfg.MinAvailableMB > 0 && resources.AvailableMB < cfg.MinAvailableMB {
		return false
	}
	if cfg.MaxLoad > 0 && resources.Load1 > cfg.MaxLoad {
		return false
	}
	return true
}

func workerEligible(cfg workerConfig, task TaskRecord, resources hostResources) bool {
	if cfg.Kind == "light" {
		if !taskIsLight(task) {
			return false
		}
		// The VPS light worker only has the generic /home/lucas/ele-a-be
		// workspace; repo-specific paths exist on the heavy/laptop workers.
		if task.Directory != workspaceRoot {
			return false
		}
	}
	return workerResourceReady(cfg, resources)
}
