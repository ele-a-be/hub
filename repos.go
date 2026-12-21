package main

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const (
	workspaceOrg    = "ele-a-be"
	workspaceRoot   = "/home/lucas/ele-a-be"
	workspaceBranch = "agent/"
	knowledgeSlug   = "knowledge"
)

func genericWorkspace() string {
	return workspaceRoot
}

func repoSlug(fullName string) string {
	fullName = strings.TrimSpace(fullName)
	if index := strings.LastIndex(fullName, "/"); index >= 0 {
		return fullName[index+1:]
	}
	return fullName
}

func repoFullName(slug string) string {
	slug = strings.TrimSpace(slug)
	if strings.Contains(slug, "/") {
		return slug
	}
	return workspaceOrg + "/" + slug
}

func repoDirectory(fullName string) string {
	return workspaceRoot + "/" + repoSlug(fullName)
}

func defaultRepoKind(slug string) string {
	switch slug {
	case "app-template":
		return "template"
	case "knowledge":
		return "knowledge"
	case "hub", "towerd":
		return "tool"
	case "nixos":
		return "infrastructure"
	case "gaming":
		return "gaming"
	default:
		return "app"
	}
}

func defaultManagedRepos(raw string) []RepoRecord {
	if strings.TrimSpace(raw) == "" {
		raw = "app-template,hub,nixos,knowledge,gaming,towerd"
	}
	seen := map[string]bool{}
	out := make([]RepoRecord, 0)
	for _, part := range strings.Split(raw, ",") {
		slug := strings.TrimSpace(part)
		slug = strings.TrimPrefix(slug, workspaceOrg+"/")
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, RepoRecord{
			FullName:      repoFullName(slug),
			Slug:          slug,
			Kind:          defaultRepoKind(slug),
			DefaultBranch: "main",
		})
	}
	return out
}

func findRepo(repos []RepoRecord, value string) (RepoRecord, bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, workspaceOrg+"/")
	for _, repo := range repos {
		if strings.ToLower(repo.Slug) == value || strings.ToLower(repo.FullName) == workspaceOrg+"/"+value {
			return repo, true
		}
	}
	return RepoRecord{}, false
}

func containsRepoMention(prompt string, repo RepoRecord) bool {
	prompt = strings.ToLower(prompt)
	candidates := []string{strings.ToLower(repo.Slug), strings.ToLower(repo.FullName)}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		searchFrom := 0
		for {
			index := strings.Index(prompt[searchFrom:], candidate)
			if index < 0 {
				break
			}
			start := searchFrom + index
			end := start + len(candidate)
			beforeOK := start == 0 || !isRepoWordRune(rune(prompt[start-1]))
			afterOK := end == len(prompt) || !isRepoWordRune(rune(prompt[end]))
			if beforeOK && afterOK {
				return true
			}
			searchFrom = start + 1
		}
	}
	return false
}

func isRepoWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_'
}

// resolveRepoSelection returns the selected repo (nil means the generic
// workspace), the list of matching repos for ambiguous auto selection, and
// whether auto selection was ambiguous.
func resolveRepoSelection(repos []RepoRecord, requested, prompt string) (*RepoRecord, []RepoRecord, bool, error) {
	requested = strings.TrimSpace(strings.ToLower(requested))
	if requested == "" || requested == "auto" {
		matches := make([]RepoRecord, 0, len(repos))
		for _, repo := range repos {
			if strings.EqualFold(repo.Slug, "app-template") {
				continue
			}
			if containsRepoMention(prompt, repo) {
				matches = append(matches, repo)
			}
		}
		if len(matches) == 0 {
			return nil, nil, false, nil
		}
		if len(matches) == 1 {
			selected := matches[0]
			return &selected, matches, false, nil
		}
		sort.SliceStable(matches, func(i, j int) bool { return matches[i].Slug < matches[j].Slug })
		return nil, matches, true, nil
	}
	if requested == "generic" || requested == "none" {
		return nil, nil, false, nil
	}
	repo, ok := findRepo(repos, requested)
	if !ok {
		return nil, nil, false, fmt.Errorf("unknown repository: %s", requested)
	}
	return &repo, []RepoRecord{repo}, false, nil
}
