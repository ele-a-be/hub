package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	knowledgeFullName        = "ele-a-be/knowledge"
	defaultCIFailureAttempts = 2
)

func (m *TaskManager) isAppRepo(fullName string) bool {
	for _, repo := range m.store.ListRepos() {
		if strings.EqualFold(repo.FullName, fullName) {
			return repo.Kind == "app"
		}
	}
	return defaultRepoKind(repoSlug(fullName)) == "app"
}

func (m *TaskManager) updateStage(taskID, stage string, mutate func(*TaskRecord) error) (TaskRecord, error) {
	now := time.Now().UTC()
	return m.store.UpdateTask(taskID, func(t *TaskRecord) error {
		t.Stage = stage
		if stage != "" {
			t.StageStartedAt = &now
		}
		if mutate != nil {
			return mutate(t)
		}
		return nil
	})
}

func stageExpired(task TaskRecord, limit time.Duration) bool {
	if task.StageStartedAt == nil {
		return false
	}
	return time.Since(*task.StageStartedAt) > limit
}

func (m *TaskManager) maxFixAttempts() int {
	if m.cfg.automationMaxFixAttempts > 0 {
		return m.cfg.automationMaxFixAttempts
	}
	return defaultCIFailureAttempts
}

func (m *TaskManager) completeTaskSuccess(task TaskRecord) {
	now := time.Now().UTC()
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		if t.Status == "cancelled" || t.Status == "failed" || t.Status == "completed" {
			return fmt.Errorf("task already finished")
		}
		t.Status = "completed"
		t.Stage = "done"
		t.Error = ""
		t.Permissions = nil
		t.FinishedAt = &now
		if t.PendingForm != nil {
			t.PendingForm = nil
		}
		return nil
	})
	if err != nil {
		log.Printf("tasks: complete %s: %v", task.ID, err)
		return
	}
	m.notify(updated, "Task completed")
}

func shellMarker(output, key string) string {
	prefix := key + "="
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

// onImplementationFinished runs after the implementation session becomes idle
// successfully (or after an automated fix pass). It commits any remaining
// changes, pushes the branch, ensures a PR exists and hands over to CI.
func (m *TaskManager) onImplementationFinished(parent context.Context, task TaskRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	_ = parent
	if task.Branch == "" {
		m.failTask(task.ID, "automation: task branch is missing")
		return
	}
	if err := m.refreshTaskToken(ctx, task); err != nil {
		m.failTask(task.ID, "automation: git token: "+err.Error())
		return
	}
	taskTitle := strings.TrimSpace(task.Title)
	if taskTitle == "" {
		taskTitle = "Hub task " + task.ID
	}
	commitMessage := "agent: " + truncate(taskTitle, 100)
	script := fmt.Sprintf(`set -eu
cd %s
if [ -n "$(git status --porcelain)" ]; then
  git add -A
  git commit -q -m %s
fi
CURRENT="$(git rev-parse --abbrev-ref HEAD)"
echo ELEABE_BRANCH="$CURRENT"
git push -q -u origin HEAD
echo ELEABE_SHA="$(git rev-parse HEAD)"
echo ELEABE_AHEAD="$(git rev-list --count origin/main..HEAD)"
`, shellSingleQuote(task.Directory), shellSingleQuote(commitMessage))
	result, err := m.workers.runShell(ctx, task.WorkerID, task.Directory, script, 2*time.Minute)
	if err != nil {
		m.failTask(task.ID, "automation: git commit/push failed: "+err.Error())
		return
	}
	currentBranch := shellMarker(result.Output, "ELEABE_BRANCH")
	if currentBranch != task.Branch {
		m.failTask(task.ID, fmt.Sprintf("automation: unexpected branch %q (expected %q)", currentBranch, task.Branch))
		return
	}
	headSHA := shellMarker(result.Output, "ELEABE_SHA")
	ahead, _ := strconv.Atoi(shellMarker(result.Output, "ELEABE_AHEAD"))
	if headSHA == "" {
		m.failTask(task.ID, "automation: could not read pushed commit SHA")
		return
	}
	if ahead == 0 {
		now := time.Now().UTC()
		updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
			t.Stage = "done"
			t.HeadSHA = headSHA
			t.FinishedAt = &now
			t.Status = "completed"
			t.Error = ""
			t.Summary = strings.TrimSpace(t.Summary + "\n\n(No repository changes were produced; CI/review pipeline skipped.)")
			return nil
		})
		if err == nil {
			m.notify(updated, "Task completed")
		}
		return
	}
	token, err := m.github.prToken(ctx)
	if err != nil {
		m.failTask(task.ID, "automation: GitHub App token: "+err.Error())
		return
	}
	pull, found, err := m.github.findOpenPullRequest(ctx, token, task.Repo, task.Branch)
	if err != nil {
		m.failTask(task.ID, "automation: find PR: "+err.Error())
		return
	}
	if !found {
		body := "Automated change from Hub task `" + task.ID + "`.\n\n"
		if strings.TrimSpace(task.Summary) != "" {
			body += "Summary:\n\n" + truncate(task.Summary, 3000)
		}
		pull, err = m.github.createPullRequest(ctx, token, task.Repo, taskTitle, task.Branch, "main", body)
		if err != nil {
			m.failTask(task.ID, "automation: create PR: "+err.Error())
			return
		}
	}
	updated, err := m.updateStage(task.ID, "ci", func(t *TaskRecord) error {
		t.HeadSHA = headSHA
		t.PRNumber = pull.Number
		t.PRURL = pull.HTMLURL
		t.Error = ""
		return nil
	})
	if err != nil {
		log.Printf("tasks: update PR %s: %v", task.ID, err)
		return
	}
	log.Printf("tasks: %s PR #%d opened (%s), waiting for CI", task.ID, updated.PRNumber, updated.PRURL)
}

func (m *TaskManager) requestFixes(ctx context.Context, task TaskRecord, feedback string) {
	if task.SessionID == "" {
		m.failTask(task.ID, "automation: no implementation session available for fixes")
		return
	}
	if task.AutomationAttempts >= m.maxFixAttempts() {
		m.failTask(task.ID, "automation: fixes exhausted after "+strconv.Itoa(m.maxFixAttempts())+" attempts: "+feedback)
		return
	}
	updated, err := m.updateStage(task.ID, "fixing", func(t *TaskRecord) error {
		t.AutomationAttempts++
		t.Error = ""
		t.PendingForm = nil
		return nil
	})
	if err != nil {
		log.Printf("tasks: mark fixing %s: %v", task.ID, err)
		return
	}
	text := "The Hub's automated gates requested changes before this work can be merged.\n\n" + feedback + "\n\nAddress every issue above, rerun the repository tests/checks, commit your changes and push the branch (the Hub will also commit/push any remaining changes if needed). Do not merge, do not deploy and do not use the question tool; the Hub will rerun CI and review automatically."
	if _, err := m.workers.request(ctx, updated.WorkerID, http.MethodPost, "/api/session/"+updated.SessionID+"/prompt", map[string]any{"text": text}); err != nil {
		m.failTask(task.ID, "automation: send fix request: "+err.Error())
		return
	}
	log.Printf("tasks: %s requested fixes (attempt %d/%d)", task.ID, updated.AutomationAttempts, m.maxFixAttempts())
}

func (m *TaskManager) previewFor(task TaskRecord) (url string, status string, detail string) {
	for _, deployment := range m.store.ListDeployments() {
		if !strings.EqualFold(deployment.Repo, task.Repo) || deployment.Kind != "preview" {
			continue
		}
		if task.HeadSHA == "" || (deployment.SHA != task.HeadSHA && !strings.HasPrefix(task.HeadSHA, deployment.SHA) && !strings.HasPrefix(deployment.SHA, task.HeadSHA)) {
			continue
		}
		if deployment.Status == "running" {
			return "https://" + deployment.Host, "running", ""
		}
		if deployment.Status == "failed" {
			return "", "failed", deployment.Error
		}
		return "", deployment.Status, ""
	}
	return "", "", ""
}

func (m *TaskManager) pollAutomation(ctx context.Context, task TaskRecord) {
	switch task.Stage {
	case "ci":
		m.pollCI(ctx, task)
	case "review":
		m.pollReview(ctx, task)
	case "merge":
		m.pollMerge(ctx, task)
	case "deploy":
		m.pollDeploy(ctx, task)
	case "kb":
		m.pollKB(ctx, task)
	}
}

func (m *TaskManager) pollCI(ctx context.Context, task TaskRecord) {
	if stageExpired(task, 45*time.Minute) {
		m.failTask(task.ID, "automation: CI timed out")
		return
	}
	token, err := m.github.prToken(ctx)
	if err != nil {
		m.failTask(task.ID, "automation: GitHub App token: "+err.Error())
		return
	}
	checks, err := m.github.commitChecks(ctx, token, task.Repo, task.HeadSHA)
	if err != nil {
		log.Printf("tasks: checks %s: %v", task.ID, err)
		return
	}
	app := m.isAppRepo(task.Repo)
	previewURL, previewStatus, previewDetail := "", "", ""
	if app {
		previewURL, previewStatus, previewDetail = m.previewFor(task)
	}
	failureParts := []string{}
	if checks.Failed > 0 {
		failureParts = append(failureParts, "Checks: "+strings.Join(checks.Details, "; "))
	}
	if previewStatus == "failed" {
		failureParts = append(failureParts, "Preview deployment failed: "+truncate(previewDetail, 500))
	}
	if len(failureParts) > 0 {
		feedback := "CI or preview checks failed.\n" + strings.Join(failureParts, "\n")
		if task.AutomationAttempts >= m.maxFixAttempts() {
			m.failTask(task.ID, "automation: CI/preview failed after "+strconv.Itoa(m.maxFixAttempts())+" fix attempts: "+feedback)
			return
		}
		m.requestFixes(ctx, task, feedback)
		return
	}
	if checks.Total == 0 {
		if task.StageStartedAt != nil && time.Since(*task.StageStartedAt) > 3*time.Minute {
			m.failTask(task.ID, "automation: no CI checks were reported for "+truncate(task.HeadSHA, 12))
		}
		return
	}
	if checks.Pending > 0 {
		return
	}
	if !checks.Success() {
		return
	}
	if app && previewURL == "" {
		if previewStatus == "" && task.StageStartedAt != nil && time.Since(*task.StageStartedAt) > 10*time.Minute {
			m.failTask(task.ID, "automation: preview deployment did not appear")
		}
		return
	}
	if err := m.startReview(ctx, task, previewURL); err != nil {
		m.failTask(task.ID, "automation: start review: "+err.Error())
	}
}

func (m *TaskManager) startReview(ctx context.Context, task TaskRecord, previewURL string) error {
	diff := ""
	diffCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	script := fmt.Sprintf(`set -eu
cd %s
git diff --stat origin/main...HEAD
echo
git diff origin/main...HEAD
`, shellSingleQuote(task.Directory))
	if result, err := m.workers.runShell(diffCtx, task.WorkerID, task.Directory, script, 40*time.Second); err == nil {
		diff = result.Output
	} else {
		diff = "(diff could not be read: " + truncate(err.Error(), 300) + ")"
	}
	cancel()
	if len(diff) > 60000 {
		diff = diff[:60000] + "\n\n(diff truncated; inspect the repository if needed)"
	}
	prompt := fmt.Sprintf(`You are an automated read-only code reviewer for the ele-a-be Hub before an automatic merge to main. Do not modify files, do not run git commands that change state, do not push and do not ask questions.

Task: %s
Repository: %s
Branch: %s
Pull request: %s
Preview: %s
CI: all reported checks passed.

Original task prompt:
%s

Implementation summary:
%s

Review the diff below for correctness, completeness, regressions, edge cases, tests, localization (visible UI must be localized in en, es, fr, de, pt, it), security and operational risk. Check specifically for hardcoded secrets/tokens, unsafe auth or permission changes, injection/XSS/command execution risks, supply-chain or dependency risks, workflow permission escalation, data exposure and destructive behavior. Reject if the change is incomplete, breaks checks, or misses required tests.

Return ONLY a JSON object with this exact shape (no markdown fences, no extra text):
{"approved": true|false, "summary": "short summary", "issues": ["..."], "security": ["..."]}

Diff:
%s
`, task.Title, task.Repo, task.Branch, task.PRURL, previewURL, truncate(task.Prompt, 4000), truncate(task.Summary, 4000), diff)
	sessionID, err := m.createAutomationSession(ctx, task.WorkerID, "Review "+task.Title, "reviewer", task.Directory)
	if err != nil {
		return err
	}
	if _, err := m.workers.request(ctx, task.WorkerID, http.MethodPost, "/api/session/"+sessionID+"/prompt", map[string]any{"text": prompt}); err != nil {
		return err
	}
	_, err = m.updateStage(task.ID, "review", func(t *TaskRecord) error {
		t.ReviewSessionID = sessionID
		t.ReviewVerdict = ""
		t.ReviewSummary = ""
		t.PreviewURL = previewURL
		return nil
	})
	return err
}

func (m *TaskManager) createAutomationSession(ctx context.Context, workerID, title, agent, directory string) (string, error) {
	create := func(agentID string) (string, error) {
		payload := map[string]any{
			"title":    title,
			"model":    modelRef("flash"),
			"agent":    agentID,
			"location": map[string]string{"directory": directory},
		}
		raw, err := m.workers.request(ctx, workerID, http.MethodPost, "/api/session", payload)
		if err != nil {
			return "", err
		}
		var created struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &created); err != nil || created.Data.ID == "" {
			return "", fmt.Errorf("unexpected worker session response")
		}
		return created.Data.ID, nil
	}
	sessionID, err := create(agent)
	if err == nil {
		return sessionID, nil
	}
	if agent != "reviewer" {
		return "", err
	}
	fallback, fallbackErr := create("plan")
	if fallbackErr != nil {
		return "", err
	}
	return fallback, nil
}

type reviewVerdict struct {
	Approved bool     `json:"approved"`
	Summary  string   `json:"summary"`
	Issues   []string `json:"issues"`
	Security []string `json:"security"`
}

func extractReviewVerdict(text string) (reviewVerdict, error) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "```") {
		if index := strings.Index(trimmed, "\n"); index >= 0 {
			trimmed = trimmed[index+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end >= 0 {
			trimmed = trimmed[:end]
		}
		trimmed = strings.TrimSpace(trimmed)
	}
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end <= start {
		return reviewVerdict{}, fmt.Errorf("review output did not contain a JSON object")
	}
	var verdict reviewVerdict
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &verdict); err != nil {
		return reviewVerdict{}, fmt.Errorf("review output JSON is invalid: %w", err)
	}
	return verdict, nil
}

func formatReviewSummary(verdict reviewVerdict) string {
	parts := []string{}
	if strings.TrimSpace(verdict.Summary) != "" {
		parts = append(parts, strings.TrimSpace(verdict.Summary))
	}
	if len(verdict.Issues) > 0 {
		parts = append(parts, "Issues:\n- "+strings.Join(verdict.Issues, "\n- "))
	}
	if len(verdict.Security) > 0 {
		parts = append(parts, "Security:\n- "+strings.Join(verdict.Security, "\n- "))
	}
	return truncate(strings.Join(parts, "\n\n"), 4000)
}

func (m *TaskManager) pollReview(ctx context.Context, task TaskRecord) {
	if task.ReviewSessionID == "" {
		m.failTask(task.ID, "automation: review session is missing")
		return
	}
	if stageExpired(task, 20*time.Minute) {
		m.failTask(task.ID, "automation: automated review timed out")
		return
	}
	snapshot, err := m.fetchSessionSnapshot(ctx, task.WorkerID, task.ReviewSessionID, "", time.Time{})
	if err != nil {
		return
	}
	if !snapshot.Idle {
		return
	}
	if snapshot.Outcome != "succeeded" {
		m.failTask(task.ID, "automation: review session failed: "+snapshot.ErrorText)
		return
	}
	verdict, parseErr := extractReviewVerdict(snapshot.Summary)
	reviewText := ""
	if parseErr != nil {
		verdict = reviewVerdict{Approved: false, Summary: "Reviewer output could not be parsed.", Issues: []string{parseErr.Error(), truncate(snapshot.Summary, 1500)}}
	}
	reviewText = formatReviewSummary(verdict)
	approved := verdict.Approved && parseErr == nil
	verdictLabel := "changes_requested"
	if approved {
		verdictLabel = "approved"
	}
	updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
		t.ReviewVerdict = verdictLabel
		t.ReviewSummary = reviewText
		return nil
	})
	if err != nil {
		log.Printf("tasks: update review %s: %v", task.ID, err)
		return
	}
	if approved {
		token, tokenErr := m.github.prToken(ctx)
		if tokenErr == nil && updated.PRNumber > 0 {
			comment := "Automated review approved.\n\n" + reviewText
			if err := m.github.commentPullRequest(ctx, token, updated.Repo, updated.PRNumber, comment); err != nil {
				log.Printf("tasks: PR comment %s: %v", task.ID, err)
			}
		}
		if _, err := m.updateStage(task.ID, "merge", nil); err != nil {
			log.Printf("tasks: stage merge %s: %v", task.ID, err)
		}
		return
	}
	feedback := "The automated reviewer did not approve this change.\n" + reviewText
	if task.AutomationAttempts >= m.maxFixAttempts() {
		m.failTask(task.ID, "automation: reviewer requested changes after "+strconv.Itoa(m.maxFixAttempts())+" fix attempts: "+reviewText)
		return
	}
	m.requestFixes(ctx, updated, feedback)
}

func (m *TaskManager) pollMerge(ctx context.Context, task TaskRecord) {
	if stageExpired(task, 10*time.Minute) {
		m.failTask(task.ID, "automation: merge timed out")
		return
	}
	token, err := m.github.prToken(ctx)
	if err != nil {
		m.failTask(task.ID, "automation: GitHub App token: "+err.Error())
		return
	}
	if task.PRNumber == 0 {
		m.failTask(task.ID, "automation: pull request number is missing")
		return
	}
	pull, err := m.github.getPullRequest(ctx, token, task.Repo, task.PRNumber)
	if err != nil {
		log.Printf("tasks: get PR %s: %v", task.ID, err)
		return
	}
	mergeSHA := task.MergeSHA
	if pull.Merged {
		mergeSHA = pull.MergeCommitSHA
	} else {
		sha, merged, err := m.github.mergePullRequest(ctx, token, task.Repo, task.PRNumber, task.HeadSHA)
		if err != nil {
			status := githubStatus(err)
			if status == http.StatusMethodNotAllowed || status == http.StatusConflict || status >= 500 {
				log.Printf("tasks: merge %s retry (HTTP %d)", task.ID, status)
				return
			}
			m.failTask(task.ID, "automation: merge failed: "+err.Error())
			return
		}
		if !merged {
			return
		}
		mergeSHA = sha
	}
	if mergeSHA == "" {
		mergeSHA = task.HeadSHA
	}
	_, err = m.updateStage(task.ID, "deploy", func(t *TaskRecord) error {
		t.MergeSHA = mergeSHA
		t.Error = ""
		return nil
	})
	if err != nil {
		log.Printf("tasks: stage deploy %s: %v", task.ID, err)
		return
	}
	log.Printf("tasks: %s merged (%s), waiting for production", task.ID, truncate(mergeSHA, 12))
}

func (m *TaskManager) pollDeploy(ctx context.Context, task TaskRecord) {
	if _, system := systemTarget(task.Repo); system && m.systemDeploys != nil {
		m.pollSystemDeploy(ctx, task)
		return
	}
	if !m.isAppRepo(task.Repo) {
		m.finishAfterDeploy(ctx, task)
		return
	}
	if stageExpired(task, 40*time.Minute) {
		m.failTask(task.ID, "automation: production deployment timed out")
		return
	}
	for _, deployment := range m.store.ListDeployments() {
		if !strings.EqualFold(deployment.Repo, task.Repo) || deployment.Kind != "production" {
			continue
		}
		shaMatches := task.MergeSHA != "" && (deployment.SHA == task.MergeSHA || strings.HasPrefix(deployment.SHA, task.MergeSHA) || strings.HasPrefix(task.MergeSHA, deployment.SHA))
		if shaMatches && deployment.Status == "running" && deployment.Health != "unhealthy" {
			updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
				t.ProductionURL = "https://" + deployment.Host
				return nil
			})
			if err == nil {
				m.finishAfterDeploy(ctx, updated)
			}
			return
		}
	}
	token, err := m.github.prToken(ctx)
	if err == nil && task.MergeSHA != "" {
		checks, checkErr := m.github.commitChecks(ctx, token, task.Repo, task.MergeSHA)
		if checkErr == nil && checks.Failed > 0 {
			m.failTask(task.ID, "automation: production workflow failed: "+strings.Join(checks.Details, "; "))
			return
		}
	}
}

func (m *TaskManager) pollSystemDeploy(ctx context.Context, task TaskRecord) {
	if stageExpired(task, 2*time.Hour) {
		m.failTask(task.ID, "automation: system deployment timed out")
		return
	}
	if task.MergeSHA == "" {
		m.failTask(task.ID, "automation: merged commit SHA is missing")
		return
	}
	record, err := m.systemDeploys.Ensure(task.Repo, task.MergeSHA)
	if err != nil {
		m.failTask(task.ID, "automation: system deploy: "+err.Error())
		return
	}
	switch record.Status {
	case "running":
		if record.SHA != task.MergeSHA {
			return
		}
		updated, err := m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
			t.ProductionURL = record.Target
			return nil
		})
		if err == nil {
			m.finishAfterDeploy(ctx, updated)
		}
	case "failed":
		m.failTask(task.ID, "automation: system deploy failed: "+record.Error)
	case "rolled_back":
		m.failTask(task.ID, "automation: system deploy failed and was rolled back: "+record.Error)
	}
}

func (m *TaskManager) finishAfterDeploy(ctx context.Context, task TaskRecord) {
	if m.cfg.kbCaptureEnabled && !strings.EqualFold(task.Repo, knowledgeFullName) && task.WorkerID != "" {
		if err := m.startKBCapture(ctx, task); err == nil {
			return
		} else {
			log.Printf("tasks: KB capture start %s: %v", task.ID, err)
			_, _ = m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
				t.KBStatus = "failed: " + truncate(err.Error(), 300)
				return nil
			})
		}
	}
	m.completeTaskSuccess(task)
}

func (m *TaskManager) ensureKnowledgeWorkspace(ctx context.Context, taskID, workerID string) (string, error) {
	if m.github == nil {
		return "", fmt.Errorf("GitHub App service is not configured")
	}
	if err := m.ensureGenericWorkspace(ctx, workerID); err != nil {
		return "", err
	}
	if err := m.prepareWorkerGit(ctx, workerID); err != nil {
		return "", err
	}
	token, err := m.github.taskToken(ctx, knowledgeFullName)
	if err != nil {
		return "", err
	}
	if err := m.writeWorkerToken(ctx, workerID, token); err != nil {
		return "", err
	}
	target := repoDirectory(knowledgeFullName)
	script := fmt.Sprintf(`set -eu
TARGET=%s
mkdir -p %s
if [ ! -d "$TARGET/.git" ]; then
  if [ -e "$TARGET" ]; then
    echo "knowledge path exists but is not a git repository: $TARGET" >&2
    exit 3
  fi
  git -c credential.helper='!/home/lucas/.local/bin/ele-a-be-git-credential' clone -q https://github.com/%s.git "$TARGET"
fi
git -C "$TARGET" config user.name "ele-a-be agent"
git -C "$TARGET" config user.email "agent@ele-a-be.com"
git -C "$TARGET" config credential.helper '!/home/lucas/.local/bin/ele-a-be-git-credential'
git -C "$TARGET" fetch -q --prune origin
if [ -n "$(git -C "$TARGET" status --porcelain)" ]; then
  echo "knowledge workspace has uncommitted changes" >&2
  exit 4
fi
git -C "$TARGET" checkout -q main
git -C "$TARGET" merge -q --ff-only origin/main
echo ELEABE_KB_SHA="$(git -C "$TARGET" rev-parse HEAD)"
`, shellSingleQuote(target), shellSingleQuote(workspaceRoot), knowledgeFullName)
	result, err := m.workers.runShell(ctx, workerID, "/home/lucas", script, 2*time.Minute)
	if err != nil {
		return "", fmt.Errorf("prepare knowledge workspace: %w", err)
	}
	_ = taskID
	return shellMarker(result.Output, "ELEABE_KB_SHA"), nil
}

func (m *TaskManager) startKBCapture(ctx context.Context, task TaskRecord) error {
	baseSHA, err := m.ensureKnowledgeWorkspace(ctx, task.ID, task.WorkerID)
	if err != nil {
		return err
	}
	knowledgeDir := repoDirectory(knowledgeFullName)
	prompt := fmt.Sprintf(`You are the automatic knowledge capture step after a completed engineering task.

Repository: %s
Task: %s
Original prompt:
%s

Result summary:
%s

Pull request: %s
Production URL: %s
Commit: %s

Decide whether this work produced durable engineering knowledge another agent or human would need later (architecture fact, verified workflow, non-obvious gotcha, decision and rationale, runbook step). Read AGENTS.md and index files in this knowledge repository first and use the knowledge MCP tools to check existing concepts. Prefer updating an existing concept over duplicating it. If there is durable knowledge: write or update the relevant concepts under projects/<project>/ (English only, OKF v0.3 frontmatter, generated.by "agent:auto-kb-capture", cite sources such as the repository, PR URL and commit SHA), link new concepts from the project index, append a dated entry to log.md, run 'python3 scripts/kb_lint.py .', fix every error, then commit with a concise English message and push to main. Never edit raw/ snapshots and never record secrets, tokens, passwords or private keys. If there is nothing durable to capture, leave the repository untouched and reply exactly NO_DURABLE_KNOWLEDGE.
`, task.Repo, task.Title, truncate(task.Prompt, 3000), truncate(task.Summary, 4000), task.PRURL, task.ProductionURL, task.MergeSHA)
	sessionID, err := m.createAutomationSession(ctx, task.WorkerID, "KB capture "+task.ID, "build", knowledgeDir)
	if err != nil {
		return err
	}
	if _, err := m.workers.request(ctx, task.WorkerID, http.MethodPost, "/api/session/"+sessionID+"/prompt", map[string]any{"text": prompt}); err != nil {
		return err
	}
	_, err = m.updateStage(task.ID, "kb", func(t *TaskRecord) error {
		t.KBSessionID = sessionID
		t.KBBaseSHA = baseSHA
		t.KBStatus = "running"
		t.Error = ""
		return nil
	})
	return err
}

func (m *TaskManager) pollKB(ctx context.Context, task TaskRecord) {
	finish := func(status string) {
		_, _ = m.store.UpdateTask(task.ID, func(t *TaskRecord) error {
			t.KBStatus = status
			return nil
		})
		latest, _ := m.store.GetTask(task.ID)
		m.completeTaskSuccess(latest)
	}
	if task.KBSessionID == "" {
		finish("failed: missing session")
		return
	}
	if stageExpired(task, 20*time.Minute) {
		finish("failed: timeout")
		return
	}
	snapshot, err := m.fetchSessionSnapshot(ctx, task.WorkerID, task.KBSessionID, "", time.Time{})
	if err != nil {
		return
	}
	if !snapshot.Idle {
		return
	}
	if snapshot.Outcome != "succeeded" {
		finish("failed: " + truncate(snapshot.ErrorText, 300))
		return
	}
	noKnowledge := strings.Contains(strings.ToUpper(snapshot.Summary), "NO_DURABLE_KNOWLEDGE")
	knowledgeDir := repoDirectory(knowledgeFullName)
	commitMessage := "kb: capture knowledge from " + task.ID
	script := fmt.Sprintf(`set -eu
cd %s
git fetch -q --prune origin
DIRTY="$(git status --porcelain)"
if [ -z "$DIRTY" ]; then
  echo ELEABE_KB_STATE=clean
  echo ELEABE_KB_SHA="$(git rev-parse HEAD)"
  exit 0
fi
echo ELEABE_KB_STATE=dirty
if ! python3 scripts/kb_lint.py . >/tmp/eleabe-kb-lint.log 2>&1; then
  cat /tmp/eleabe-kb-lint.log >&2
  git reset -q --hard origin/main
  git clean -qfd
  exit 5
fi
git add -A
git commit -q -m %s
if ! git push -q origin main; then
  git pull -q --rebase origin main
  git push -q origin main
fi
echo ELEABE_KB_SHA="$(git rev-parse HEAD)"
`, shellSingleQuote(knowledgeDir), shellSingleQuote(commitMessage))
	result, err := m.workers.runShell(ctx, task.WorkerID, knowledgeDir, script, 2*time.Minute)
	if err != nil {
		finish("failed: " + truncate(err.Error(), 300))
		return
	}
	state := shellMarker(result.Output, "ELEABE_KB_STATE")
	if state == "dirty" {
		finish("captured")
		return
	}
	finalSHA := shellMarker(result.Output, "ELEABE_KB_SHA")
	if noKnowledge || finalSHA == task.KBBaseSHA {
		finish("nothing to capture")
		return
	}
	finish("captured")
}
