package main

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func isDependabotLogin(login string) bool {
	login = strings.ToLower(strings.TrimSpace(login))
	return login == "dependabot[bot]" || login == "app/dependabot" || login == "dependabot"
}

// RunMaintenance runs periodic non-task automation: merging Dependabot pull
// requests whose CI checks are green and pruning old clean workspaces on idle
// heavy workers (never touching dirty or unpublished work).
func (m *TaskManager) RunMaintenance(ctx context.Context) {
	if !m.cfg.automationEnabled {
		return
	}
	startup := time.NewTimer(45 * time.Second)
	defer startup.Stop()
	select {
	case <-ctx.Done():
		return
	case <-startup.C:
	}
	lastPrune := time.Time{}
	m.maintenancePass(ctx)
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if time.Since(lastPrune) > 6*time.Hour {
				m.pruneIdleWorkspaces(runCtx)
				lastPrune = time.Now()
			}
			m.mergeDependabotPRs(runCtx)
			cancel()
		}
	}
}

func (m *TaskManager) maintenancePass(ctx context.Context) {
	m.pruneIdleWorkspaces(ctx)
	m.mergeDependabotPRs(ctx)
}

func (m *TaskManager) mergeDependabotPRs(ctx context.Context) {
	if m.github == nil {
		return
	}
	token, err := m.github.prToken(ctx)
	if err != nil {
		log.Printf("maintenance: dependency PR token: %v", err)
		return
	}
	for _, repo := range m.store.ListRepos() {
		if repo.Kind == "template" {
			continue
		}
		pulls, err := m.github.listOpenPullRequests(ctx, token, repo.FullName)
		if err != nil {
			log.Printf("maintenance: list PRs %s: %v", repo.FullName, err)
			continue
		}
		for _, pull := range pulls {
			if pull.Draft || !isDependabotLogin(pull.User.Login) {
				continue
			}
			if pull.Head.SHA == "" {
				continue
			}
			checks, err := m.github.commitChecks(ctx, token, repo.FullName, pull.Head.SHA)
			if err != nil {
				log.Printf("maintenance: checks %s#%d: %v", repo.FullName, pull.Number, err)
				continue
			}
			if !checks.Success() {
				continue
			}
			mergeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			sha, merged, err := m.github.mergePullRequest(mergeCtx, token, repo.FullName, pull.Number, pull.Head.SHA)
			cancel()
			if err != nil {
				status := githubStatus(err)
				if status == http.StatusMethodNotAllowed || status == http.StatusConflict || status >= 500 {
					continue
				}
				log.Printf("maintenance: merge dependabot %s#%d: %v", repo.FullName, pull.Number, err)
				continue
			}
			if !merged {
				continue
			}
			log.Printf("maintenance: merged dependabot PR %s#%d %q (%s)", repo.FullName, pull.Number, pull.Title, truncate(sha, 12))
			m.notifyMaintenance("Dependency update merged: "+repo.FullName,
				"PR #"+strconv.Itoa(pull.Number)+" — "+pull.Title+" (checks green, merged automatically).",
				"dep-"+repo.Slug+"-"+strconv.Itoa(pull.Number))
		}
	}
}

func (m *TaskManager) notifyMaintenance(title, body, tag string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if m.pushes != nil {
		sent, failed, total := m.pushes.send(ctx, pushNotification{Title: title, Body: body, URL: "/", Tag: tag})
		if total > 0 {
			log.Printf("maintenance: push %s sent=%d failed=%d total=%d", tag, sent, failed, total)
		}
	}
	if err := sendAlertEmail(ctx, m.cfg, title, body); err != nil {
		log.Printf("maintenance: email %s failed: %v", tag, err)
	}
}

const workspacePruneScript = `set -eu
ROOT=/home/lucas/ele-a-be
[ -d "$ROOT" ] || exit 0
# Remove clean, merged task worktrees older than two days.
if [ -d "$ROOT/.worktrees" ]; then
  for dir in "$ROOT"/.worktrees/*; do
    [ -d "$dir" ] || continue
    [ -n "$(find "$dir" -maxdepth 0 -mtime +2 2>/dev/null)" ] || continue
    git -C "$dir" rev-parse --is-inside-work-tree >/dev/null 2>&1 || continue
    [ -z "$(git -C "$dir" status --porcelain 2>/dev/null)" ] || continue
    common="$(git -C "$dir" rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
    [ -n "$common" ] || continue
    main="$(dirname "$common")"
    branch="$(git -C "$dir" rev-parse --abbrev-ref HEAD 2>/dev/null || true)"
    git -C "$main" worktree remove --force "$dir" >/dev/null 2>&1 || continue
    if [ -n "$branch" ] && [ "$branch" != "HEAD" ]; then
      git -C "$main" branch -D "$branch" >/dev/null 2>&1 || true
    fi
    echo "removed-worktree $dir"
  done
  for repo in "$ROOT"/*; do
    [ -d "$repo/.git" ] && git -C "$repo" worktree prune >/dev/null 2>&1 || true
  done
fi
# Remove clean repository clones unused for 14 days (auto-cloned again on demand).
for repo in "$ROOT"/*; do
  [ -d "$repo/.git" ] || continue
  if [ -n "$(find "$repo/.git" -type f -mtime -14 2>/dev/null | head -n 1)" ]; then
    continue
  fi
  [ -z "$(git -C "$repo" status --porcelain 2>/dev/null)" ] || continue
  [ "$(git -C "$repo" rev-list --count --branches --not --remotes 2>/dev/null || echo 1)" = "0" ] || continue
  rm -rf "$repo"
  echo "removed-clone $repo"
done
df -m / | awk 'NR==2 {print "disk-free-mb="$4}'
`

func (m *TaskManager) pruneIdleWorkspaces(ctx context.Context) {
	statuses := m.workers.Snapshot()
	online := map[string]bool{}
	for _, status := range statuses {
		online[status.ID] = status.Online
	}
	active := map[string]bool{}
	for _, task := range m.store.ListTasks() {
		if taskActive(task.Status) && task.WorkerID != "" {
			active[task.WorkerID] = true
		}
	}
	for _, cfg := range m.workers.configs {
		if cfg.Kind == "light" || !online[cfg.ID] || active[cfg.ID] {
			continue
		}
		pruneCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		result, err := m.workers.runShell(pruneCtx, cfg.ID, "/home/lucas", workspacePruneScript, 30*time.Second)
		cancel()
		if err != nil {
			log.Printf("maintenance: workspace prune %s: %v", cfg.ID, err)
			continue
		}
		summary := strings.TrimSpace(result.Output)
		if summary != "" {
			log.Printf("maintenance: workspace prune %s: %s", cfg.ID, truncate(strings.ReplaceAll(summary, "\n", "; "), 500))
		}
	}
}
