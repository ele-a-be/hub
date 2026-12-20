package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type kbLintIssue struct {
	Severity string `json:"severity"`
	File     string `json:"file"`
	Message  string `json:"message"`
}

type kbLintReport struct {
	OK       bool          `json:"ok"`
	Concepts int           `json:"concepts"`
	Errors   int           `json:"errors"`
	Warnings int           `json:"warnings"`
	Issues   []kbLintIssue `json:"issues"`
}

var (
	kbAllowedStatus = map[string]bool{
		"draft":        true,
		"stable":       true,
		"experimental": true,
		"deprecated":   true,
		"stale":        true,
		"archived":     true,
	}
	kbSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
		regexp.MustCompile(`\bghp_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
		regexp.MustCompile(`\bAGE-SECRET-KEY-1[A-Z0-9]{20,}\b`),
	}
	kbLogDatePattern = regexp.MustCompile(`(?m)^##\s+\d{4}-\d{2}-\d{2}\b`)
)

type kbLintFile struct {
	rel   string
	raw   string
	body  string
	meta  map[string]string
	valid bool
	links []string
}

// lintKnowledgeBase validates the OKF bundle without modifying it. It checks
// frontmatter, required metadata, links, index coverage, log presence and
// obvious accidental secrets.
func lintKnowledgeBase(dir string) kbLintReport {
	report := kbLintReport{OK: true, Issues: []kbLintIssue{}}
	root, err := filepath.Abs(dir)
	if err != nil {
		report.add("error", ".", "cannot resolve knowledge directory")
		report.finalize()
		return report
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		report.add("error", ".", "knowledge directory is missing")
		report.finalize()
		return report
	}

	files := map[string]*kbLintFile{}

	readFile := func(rel string) (*kbLintFile, error) {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		entry := &kbLintFile{rel: rel, raw: string(raw)}
		meta, body, ok := parseFrontmatter(string(raw))
		entry.meta = meta
		entry.body = body
		entry.valid = ok
		return entry, nil
	}

	indexFile, err := readFile("index.md")
	if err != nil {
		report.add("error", "index.md", "root index.md is missing")
	} else {
		if !indexFile.valid {
			report.add("error", "index.md", "missing YAML frontmatter")
		} else {
			if strings.TrimSpace(indexFile.meta["okf_version"]) != "0.3" {
				report.add("error", "index.md", `okf_version must be "0.3"`)
			}
			if strings.TrimSpace(indexFile.meta["title"]) == "" {
				report.add("error", "index.md", "title is required")
			}
			if strings.TrimSpace(indexFile.meta["description"]) == "" {
				report.add("error", "index.md", "description is required")
			}
		}
		files["index.md"] = indexFile
	}

	logFile, err := readFile("log.md")
	if err != nil {
		report.add("error", "log.md", "log.md is missing")
	} else if !kbLogDatePattern.MatchString(logFile.raw) {
		report.add("error", "log.md", "log must contain a dated heading (## YYYY-MM-DD)")
	}

	projectsRoot := filepath.Join(root, "projects")
	if info, err := os.Stat(projectsRoot); err != nil || !info.IsDir() {
		report.add("error", "projects", "projects directory is missing")
		report.finalize()
		return report
	}

	err = filepath.WalkDir(projectsRoot, func(p string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if p != projectsRoot && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".md") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		file, err := readFile(rel)
		if err != nil {
			return nil
		}
		files[rel] = file

		base := path.Base(rel)
		isIndex := base == "index.md"
		if base == "README.md" || base == "AGENTS.md" {
			return nil
		}
		if isIndex {
			return nil
		}
		report.Concepts++
		if !file.valid {
			report.add("error", rel, "missing YAML frontmatter")
			return nil
		}
		for _, field := range []string{"type", "title", "description"} {
			if strings.TrimSpace(file.meta[field]) == "" {
				report.add("error", rel, "missing required frontmatter field: "+field)
			}
		}
		status, hasStatus := file.meta["status"]
		status = strings.TrimSpace(status)
		if !hasStatus || status == "" {
			report.add("warning", rel, "missing recommended frontmatter field: status")
		} else if !kbAllowedStatus[status] {
			report.add("error", rel, "unsupported status: "+status)
		}
		if _, ok := file.meta["generated"]; !ok {
			report.add("warning", rel, "missing recommended frontmatter field: generated")
		}
		if _, ok := file.meta["sources"]; !ok {
			report.add("warning", rel, "missing recommended frontmatter field: sources")
		}
		if strings.TrimSpace(file.body) == "" {
			report.add("error", rel, "concept body is empty")
		}
		for _, pattern := range kbSecretPatterns {
			if pattern.MatchString(file.raw) {
				report.add("error", rel, "possible secret material detected")
				break
			}
		}
		return nil
	})
	if err != nil {
		report.add("error", "projects", "unable to walk projects directory")
	}

	// Resolve links for every file and check index coverage for concepts.
	coverage := map[string]map[string]bool{}
	for rel, file := range files {
		targets := []string{}
		for _, match := range markdownLinkPattern.FindAllStringSubmatch(file.raw, -1) {
			target := match[1]
			if cut := strings.IndexByte(target, '#'); cut >= 0 {
				target = target[:cut]
			}
			if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if !strings.HasSuffix(target, ".md") && !strings.HasSuffix(target, ".markdown") {
				continue
			}
			var resolved string
			if strings.HasPrefix(target, "/") {
				resolved = path.Clean(strings.TrimPrefix(target, "/"))
			} else {
				resolved = path.Clean(path.Join(path.Dir("/"+rel), target))
				resolved = strings.TrimPrefix(resolved, "/")
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(resolved))); err != nil {
				report.add("error", rel, "broken link: "+match[1])
				continue
			}
			targets = append(targets, strings.TrimSuffix(resolved, ".md"))
		}
		file.links = targets
		if path.Base(rel) == "index.md" {
			coverage[path.Dir(rel)] = map[string]bool{}
			for _, target := range targets {
				coverage[path.Dir(rel)][target] = true
			}
		}
	}
	for rel, file := range files {
		if path.Base(rel) == "index.md" || path.Base(rel) == "log.md" || path.Base(rel) == "README.md" || path.Base(rel) == "AGENTS.md" {
			continue
		}
		if !file.valid || strings.TrimSpace(file.meta["type"]) == "" {
			continue
		}
		dir := path.Dir(rel)
		id := strings.TrimSuffix(rel, ".md")
		indexID := path.Join(dir, "index.md")
		if _, ok := files[indexID]; !ok {
			report.add("error", rel, "missing project index: "+indexID)
			continue
		}
		if !coverage[dir][id] {
			report.add("error", rel, "concept is not linked from "+indexID)
		}
	}

	report.finalize()
	return report
}

func (report *kbLintReport) add(severity, file, message string) {
	report.Issues = append(report.Issues, kbLintIssue{Severity: severity, File: file, Message: message})
}

func (report *kbLintReport) finalize() {
	sort.SliceStable(report.Issues, func(i, j int) bool {
		if report.Issues[i].Severity != report.Issues[j].Severity {
			return report.Issues[i].Severity < report.Issues[j].Severity
		}
		if report.Issues[i].File != report.Issues[j].File {
			return report.Issues[i].File < report.Issues[j].File
		}
		return report.Issues[i].Message < report.Issues[j].Message
	})
	for _, issue := range report.Issues {
		if issue.Severity == "error" {
			report.Errors++
		} else {
			report.Warnings++
		}
	}
	report.OK = report.Errors == 0
}
