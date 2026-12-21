package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

type workspaceInfo struct {
	Directory string
	Branch    string
}

const gitCredentialHelper = `#!/bin/sh
if [ "$1" = "get" ]; then
  token_file="$HOME/.config/ele-a-be/github-token"
  if [ -s "$token_file" ]; then
    echo "username=x-access-token"
    echo "password=$(cat "$token_file")"
  fi
fi
`

func (m *TaskManager) prepareWorkerGit(ctx context.Context, workerID string) error {
	// Credentials are configured per repository clone, never in the user's
	// global git config (the laptop worker shares the desktop user account).
	script := `set -eu
mkdir -p "$HOME/.config/ele-a-be" "$HOME/.local/bin"
chmod 700 "$HOME/.config/ele-a-be"
cat > "$HOME/.local/bin/ele-a-be-git-credential" <<'HELPER'
` + gitCredentialHelper + `HELPER
chmod 700 "$HOME/.local/bin/ele-a-be-git-credential"
`
	_, err := m.workers.runShell(ctx, workerID, "/home/lucas", script, 30*time.Second)
	return err
}

func (m *TaskManager) writeWorkerToken(ctx context.Context, workerID, token string) error {
	script := `set -eu
umask 077
mkdir -p "$HOME/.config/ele-a-be"
printf '%s' ` + shellSingleQuote(token) + ` > "$HOME/.config/ele-a-be/github-token"
chmod 600 "$HOME/.config/ele-a-be/github-token"
`
	_, err := m.workers.runShell(ctx, workerID, "/home/lucas", script, 30*time.Second)
	return err
}

func (m *TaskManager) ensureGenericWorkspace(ctx context.Context, workerID string) error {
	script := `set -eu
mkdir -p ` + shellSingleQuote(workspaceRoot) + `
chmod 755 ` + shellSingleQuote(workspaceRoot) + `
`
	_, err := m.workers.runShell(ctx, workerID, "/home/lucas", script, 30*time.Second)
	return err
}

func parseWorkspaceOutput(output string) workspaceInfo {
	info := workspaceInfo{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "ELEABE_DIR="):
			info.Directory = strings.TrimPrefix(line, "ELEABE_DIR=")
		case strings.HasPrefix(line, "ELEABE_BRANCH="):
			info.Branch = strings.TrimPrefix(line, "ELEABE_BRANCH=")
		}
	}
	return info
}

// ensureWorkspace materializes the repository checkout on the worker before
// an OpenCode session is created. Generic tasks use the shared
// /home/lucas/ele-a-be workspace; repository tasks clone/fetch
// /home/lucas/ele-a-be/<slug>. Build tasks get a fresh agent branch (or a git
// worktree when the main checkout has local changes); Plan tasks stay
// read-only on the main branch.
func (m *TaskManager) ensureWorkspace(ctx context.Context, task TaskRecord, workerID string) (workspaceInfo, error) {
	if err := m.ensureGenericWorkspace(ctx, workerID); err != nil {
		return workspaceInfo{}, fmt.Errorf("create workspace root: %w", err)
	}
	if task.Repo == "" {
		return workspaceInfo{Directory: workspaceRoot}, nil
	}
	if m.github == nil {
		return workspaceInfo{}, fmt.Errorf("GitHub App service is not configured")
	}
	if err := m.prepareWorkerGit(ctx, workerID); err != nil {
		return workspaceInfo{}, fmt.Errorf("prepare git credentials: %w", err)
	}
	agent := task.Agent
	if agent == "" {
		agent = "build"
	}
	var token string
	var err error
	if agent == "plan" {
		token, err = m.github.readOnlyToken(ctx, []string{task.Repo, knowledgeSlug})
	} else {
		token, err = m.github.taskToken(ctx, task.Repo)
	}
	if err != nil {
		return workspaceInfo{}, fmt.Errorf("GitHub App token: %w", err)
	}
	if err := m.writeWorkerToken(ctx, workerID, token); err != nil {
		return workspaceInfo{}, fmt.Errorf("write worker token: %w", err)
	}
	branch := ""
	if agent != "plan" {
		branch = task.Branch
		if branch == "" {
			branch = workspaceBranch + task.ID
		}
	}
	slug := repoSlug(task.Repo)
	if slug == "" {
		return workspaceInfo{}, fmt.Errorf("invalid repository: %s", task.Repo)
	}
	worktreeName := task.ID
	script := fmt.Sprintf(`set -eu
ROOT=%s
REPO_SLUG=%s
TARGET="$ROOT/$REPO_SLUG"
BRANCH=%s
WORKTREE="$ROOT/.worktrees/%s"
mkdir -p "$ROOT"
if [ ! -d "$TARGET/.git" ]; then
  if [ -e "$TARGET" ]; then
    echo "workspace path exists but is not a git repository: $TARGET" >&2
    exit 3
  fi
  git -c credential.helper='!/home/lucas/.local/bin/ele-a-be-git-credential' clone -q "https://github.com/%s.git" "$TARGET"
fi
git -C "$TARGET" config user.name "ele-a-be agent"
git -C "$TARGET" config user.email "agent@ele-a-be.com"
git -C "$TARGET" config credential.helper '!/home/lucas/.local/bin/ele-a-be-git-credential'
git -C "$TARGET" fetch -q --prune origin
DIRTY="$(git -C "$TARGET" status --porcelain)"
if [ -n "$DIRTY" ]; then
  if [ -e "$WORKTREE" ]; then
    echo "task worktree already exists: $WORKTREE" >&2
    exit 4
  fi
  mkdir -p "$ROOT/.worktrees"
  if [ -n "$BRANCH" ]; then
    git -C "$TARGET" worktree add -q -b "$BRANCH" "$WORKTREE" origin/main
  else
    git -C "$TARGET" worktree add -q --detach "$WORKTREE" origin/main
  fi
  ACTIVE="$WORKTREE"
else
  if [ -n "$BRANCH" ]; then
    git -C "$TARGET" reset -q --hard origin/main
    git -C "$TARGET" checkout -q -B "$BRANCH" origin/main
  else
    git -C "$TARGET" checkout -q main >/dev/null 2>&1 || true
    git -C "$TARGET" merge -q --ff-only origin/main >/dev/null 2>&1 || git -C "$TARGET" reset -q --hard origin/main
  fi
  ACTIVE="$TARGET"
fi
printf 'ELEABE_DIR=%%s\nELEABE_BRANCH=%%s\n' "$ACTIVE" "$BRANCH"
`, shellSingleQuote(workspaceRoot), shellSingleQuote(slug), shellSingleQuote(branch), shellSingleQuote(worktreeName), task.Repo)
	result, err := m.workers.runShell(ctx, workerID, "/home/lucas", script, 2*time.Minute)
	if err != nil {
		return workspaceInfo{}, fmt.Errorf("prepare workspace: %w", err)
	}
	info := parseWorkspaceOutput(result.Output)
	if info.Directory == "" {
		return workspaceInfo{}, fmt.Errorf("prepare workspace: worker did not report a directory")
	}
	info.Branch = branch
	return info, nil
}

// ensurePlanRepo clones or updates a repository chosen while a Plan session
// was already running in the generic workspace. The Plan session keeps its
// location but can read the repository under /home/lucas/ele-a-be/<slug>.
func (m *TaskManager) ensurePlanRepo(ctx context.Context, task TaskRecord, workerID, repoFullName string) error {
	if m.github == nil {
		return fmt.Errorf("GitHub App service is not configured")
	}
	if err := m.prepareWorkerGit(ctx, workerID); err != nil {
		return err
	}
	token, err := m.github.readOnlyToken(ctx, []string{repoFullName})
	if err != nil {
		return err
	}
	if err := m.writeWorkerToken(ctx, workerID, token); err != nil {
		return err
	}
	slug := repoSlug(repoFullName)
	script := fmt.Sprintf(`set -eu
ROOT=%s
TARGET="$ROOT/%s"
mkdir -p "$ROOT"
if [ ! -d "$TARGET/.git" ]; then
  if [ -e "$TARGET" ]; then
    echo "workspace path exists but is not a git repository: $TARGET" >&2
    exit 3
  fi
  git -c credential.helper='!/home/lucas/.local/bin/ele-a-be-git-credential' clone -q "https://github.com/%s.git" "$TARGET"
fi
git -C "$TARGET" config user.name "ele-a-be agent"
git -C "$TARGET" config user.email "agent@ele-a-be.com"
git -C "$TARGET" config credential.helper '!/home/lucas/.local/bin/ele-a-be-git-credential'
git -C "$TARGET" fetch -q --prune origin
DIRTY="$(git -C "$TARGET" status --porcelain)"
if [ -z "$DIRTY" ]; then
  git -C "$TARGET" checkout -q main >/dev/null 2>&1 || true
  git -C "$TARGET" merge -q --ff-only origin/main >/dev/null 2>&1 || git -C "$TARGET" reset -q --hard origin/main
fi
echo ELEABE_DIR="$TARGET"
`, shellSingleQuote(workspaceRoot), shellSingleQuote(slug), repoFullName)
	_, err = m.workers.runShell(ctx, workerID, "/home/lucas", script, 2*time.Minute)
	return err
}

// refreshTaskToken renews the short-lived git credential used by a running
// task (used before Hub-driven git operations and periodically while a long
// session is active).
func (m *TaskManager) refreshTaskToken(ctx context.Context, task TaskRecord) error {
	if task.Repo == "" || task.WorkerID == "" || m.github == nil {
		return nil
	}
	token, err := m.github.taskToken(ctx, task.Repo)
	if err != nil {
		return err
	}
	if err := m.writeWorkerToken(ctx, task.WorkerID, token); err != nil {
		return err
	}
	now := time.Now().UTC()
	_, _ = m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.LastTokenAt = &now
		return nil
	})
	return nil
}

func workerEnvFileWrite(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func compactJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}
