package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type shellResult struct {
	Output string
	Exit   int
	Status string
}

func shellSingleQuote(script string) string {
	return "'" + strings.ReplaceAll(script, "'", "'\\''") + "'"
}

// runShell executes a bash login script on a worker through the OpenCode
// shell API and waits for completion. The worker's HOME is the opencode
// launcher directory; commands are explicitly anchored to /home/lucas when
// needed by callers.
func (m *WorkerManager) runShell(ctx context.Context, workerID, cwd, script string, timeout time.Duration) (shellResult, error) {
	var result shellResult
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	if cwd == "" {
		cwd = "/home/lucas"
	}
	locationDir := "/home/lucas"
	wrapped := "bash -l -c " + shellSingleQuote(script)
	payload := map[string]any{
		"command": wrapped,
		"cwd":     cwd,
		"timeout": timeout.Milliseconds(),
	}
	query := url.Values{}
	query.Set("location[directory]", locationDir)
	raw, err := m.request(ctx, workerID, http.MethodPost, "/api/shell?"+query.Encode(), payload)
	if err != nil {
		return result, err
	}
	var created struct {
		Data struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Exit   *int   `json:"exit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.Data.ID == "" {
		return result, errors.New("unexpected shell API response")
	}
	shellID := created.Data.ID
	deadline := time.Now().Add(timeout + 10*time.Second)
	status := created.Data.Status
	exit := 0
	for {
		if status != "running" {
			break
		}
		if time.Now().After(deadline) {
			return result, errors.New("shell command timed out")
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		rawStatus, err := m.request(ctx, workerID, http.MethodGet, "/api/shell/"+shellID+"?"+query.Encode(), nil)
		if err != nil {
			return result, err
		}
		var info struct {
			Data struct {
				Status string `json:"status"`
				Exit   *int   `json:"exit"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rawStatus, &info); err != nil {
			return result, err
		}
		status = info.Data.Status
		if info.Data.Exit != nil {
			exit = *info.Data.Exit
		}
	}
	outQuery := url.Values{}
	outQuery.Set("location[directory]", locationDir)
	outQuery.Set("limit", "200000")
	rawOut, err := m.request(ctx, workerID, http.MethodGet, "/api/shell/"+shellID+"/output?"+outQuery.Encode(), nil)
	if err != nil {
		return result, err
	}
	var output struct {
		Data struct {
			Output string `json:"output"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawOut, &output); err != nil {
		return result, err
	}
	result = shellResult{Output: output.Data.Output, Exit: exit, Status: status}
	if status == "exited" && exit == 0 {
		return result, nil
	}
	message := strings.TrimSpace(result.Output)
	if message == "" {
		message = fmt.Sprintf("shell status %s exit %d", status, exit)
	}
	return result, fmt.Errorf("shell command failed (%s): %s", status, truncate(message, 600))
}
