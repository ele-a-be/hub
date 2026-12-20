package main

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type kbConcept struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Tags        []string  `json:"tags"`
	Body        string    `json:"body,omitempty"`
	Links       []string  `json:"links,omitempty"`
	ModifiedAt  time.Time `json:"modified_at"`
}

type kbSearchResult struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Tags        []string `json:"tags"`
	Score       int      `json:"score"`
	Snippet     string   `json:"snippet"`
}

type kbTypeCount struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type KnowledgeBase struct {
	dir string
}

var markdownLinkPattern = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)\)`)

func newKnowledgeBase(dir string) *KnowledgeBase {
	return &KnowledgeBase{dir: dir}
}

type kbSearchResponse struct {
	Query   string           `json:"query"`
	Results []kbSearchResult `json:"results"`
	Total   int              `json:"total"`
	Types   []kbTypeCount    `json:"types"`
}

func (kb *KnowledgeBase) registerRoutes(mux *http.ServeMux, auth *AuthService) {
	mux.HandleFunc("GET /api/kb/search", auth.RequireAuth(kb.handleSearch))
	mux.HandleFunc("GET /api/kb/concepts/{id...}", auth.RequireAuth(kb.handleConcept))
	mux.HandleFunc("GET /api/kb/lint", auth.RequireAuth(kb.handleLint))
}

func (kb *KnowledgeBase) handleLint(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, lintKnowledgeBase(kb.dir))
}

func (kb *KnowledgeBase) load() (map[string]kbConcept, error) {
	root, err := filepath.Abs(kb.dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		if err == nil {
			err = os.ErrNotExist
		}
		return nil, err
	}
	concepts := map[string]kbConcept{}
	err = filepath.WalkDir(root, func(p string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if p != root && (strings.HasPrefix(name, ".") || name == "raw") {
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
		base := path.Base(rel)
		if base == "index.md" || base == "log.md" || base == "README.md" || base == "AGENTS.md" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		meta, body, ok := parseFrontmatter(string(raw))
		if !ok {
			return nil
		}
		conceptType := strings.TrimSpace(meta["type"])
		if conceptType == "" {
			return nil
		}
		id := strings.TrimSuffix(rel, ".md")
		title := strings.TrimSpace(meta["title"])
		if title == "" {
			title = path.Base(id)
		}
		status := strings.TrimSpace(meta["status"])
		if status == "" {
			status = "stable"
		}
		modified := time.Time{}
		if fileInfo, err := entry.Info(); err == nil {
			modified = fileInfo.ModTime().UTC()
		}
		concepts[id] = kbConcept{
			ID:          id,
			Type:        conceptType,
			Title:       title,
			Description: strings.TrimSpace(meta["description"]),
			Status:      status,
			Tags:        parseTags(meta["tags"]),
			Body:        body,
			ModifiedAt:  modified,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Resolve Markdown links between concepts.
	for id, concept := range concepts {
		dir := path.Dir("/" + id)
		seen := map[string]bool{}
		for _, match := range markdownLinkPattern.FindAllStringSubmatch(concept.Body, -1) {
			target := match[1]
			if index := strings.IndexByte(target, '#'); index >= 0 {
				target = target[:index]
			}
			if target == "" || strings.Contains(target, "://") || !strings.HasSuffix(target, ".md") {
				continue
			}
			var resolved string
			if strings.HasPrefix(target, "/") {
				resolved = path.Clean(strings.TrimPrefix(target, "/"))
			} else {
				resolved = path.Clean(path.Join(dir, target))
			}
			resolved = strings.TrimPrefix(resolved, "/")
			resolved = strings.TrimSuffix(resolved, ".md")
			if _, ok := concepts[resolved]; ok && resolved != id && !seen[resolved] {
				seen[resolved] = true
				concept.Links = append(concept.Links, resolved)
			}
		}
		sort.Strings(concept.Links)
		concepts[id] = concept
	}
	return concepts, nil
}

func parseFrontmatter(raw string) (map[string]string, string, bool) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, "", false
	}
	end := -1
	meta := map[string]string{}
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "---" {
			end = i
			break
		}
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "-") {
			continue
		}
		index := strings.IndexByte(line, ':')
		if index <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:index])
		value := strings.TrimSpace(line[index+1:])
		meta[key] = unquoteYAML(value)
	}
	if end < 0 {
		return nil, "", false
	}
	body := strings.Join(lines[end+1:], "\n")
	return meta, strings.TrimSpace(body), true
}

func unquoteYAML(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if decoded, err := strconv.Unquote(value); err == nil {
			return decoded
		}
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	}
	return value
}

func parseTags(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return []string{}
	}
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		value = strings.TrimSpace(value[1 : len(value)-1])
	}
	if value == "" {
		return []string{}
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		tag := strings.TrimSpace(unquoteYAML(strings.TrimSpace(part)))
		if tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

func (kb *KnowledgeBase) search(query, typeFilter string, limit int) (kbSearchResponse, error) {
	concepts, err := kb.load()
	if err != nil {
		return kbSearchResponse{Query: query, Results: []kbSearchResult{}, Types: []kbTypeCount{}}, err
	}
	query = strings.TrimSpace(query)
	typeFilter = strings.TrimSpace(typeFilter)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	terms := strings.Fields(strings.ToLower(query))
	typeCounts := map[string]int{}
	results := make([]kbSearchResult, 0, len(concepts))
	for _, concept := range concepts {
		typeCounts[concept.Type]++
		if typeFilter != "" && concept.Type != typeFilter {
			continue
		}
		score := 0
		title := strings.ToLower(concept.Title)
		description := strings.ToLower(concept.Description)
		body := strings.ToLower(concept.Body)
		for _, term := range terms {
			if strings.Contains(title, term) {
				score += 8
			}
			if strings.Contains(description, term) {
				score += 4
			}
			for _, tag := range concept.Tags {
				if strings.Contains(strings.ToLower(tag), term) {
					score += 5
					break
				}
			}
			if strings.Contains(strings.ToLower(concept.Type), term) {
				score += 2
			}
			count := strings.Count(body, term)
			if count > 5 {
				count = 5
			}
			score += count
		}
		if len(terms) > 0 && score == 0 {
			continue
		}
		results = append(results, kbSearchResult{
			ID:          concept.ID,
			Type:        concept.Type,
			Title:       concept.Title,
			Description: concept.Description,
			Status:      concept.Status,
			Tags:        concept.Tags,
			Score:       score,
			Snippet:     kbSnippet(concept.Body, terms),
		})
	}
	sort.SliceStable(results, func(i, j int) bool {
		if len(terms) > 0 && results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		if !concepts[results[i].ID].ModifiedAt.Equal(concepts[results[j].ID].ModifiedAt) {
			return concepts[results[i].ID].ModifiedAt.After(concepts[results[j].ID].ModifiedAt)
		}
		return results[i].ID < results[j].ID
	})
	total := len(results)
	if len(results) > limit {
		results = results[:limit]
	}
	types := make([]kbTypeCount, 0, len(typeCounts))
	for name, count := range typeCounts {
		types = append(types, kbTypeCount{Type: name, Count: count})
	}
	sort.Slice(types, func(i, j int) bool { return types[i].Type < types[j].Type })
	return kbSearchResponse{Query: query, Results: results, Total: total, Types: types}, nil
}

func (kb *KnowledgeBase) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	typeFilter := r.URL.Query().Get("type")
	limit := 20
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 && parsed < 100 {
			limit = parsed
		}
	}
	response, err := kb.search(query, typeFilter, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"query":   query,
			"results": []kbSearchResult{},
			"total":   0,
			"types":   []kbTypeCount{},
			"error":   "knowledge base is not available yet",
		})
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (kb *KnowledgeBase) handleConcept(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(r.PathValue("id"), "/")
	if id == "" || strings.Contains(id, "..") || strings.HasPrefix(id, "/") {
		writeError(w, http.StatusBadRequest, "invalid concept id")
		return
	}
	concepts, err := kb.load()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "knowledge base is not available yet")
		return
	}
	concept, ok := concepts[id]
	if !ok {
		writeError(w, http.StatusNotFound, "concept not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"concept": concept})
}

func kbSnippet(body string, terms []string) string {
	clean := strings.Join(strings.Fields(body), " ")
	if clean == "" {
		return ""
	}
	lower := strings.ToLower(clean)
	index := -1
	for _, term := range terms {
		if found := strings.Index(lower, term); found >= 0 && (index < 0 || found < index) {
			index = found
		}
	}
	runes := []rune(clean)
	if index < 0 {
		// index is in bytes; for ASCII-ish bodies fall back to byte-safe rune conversion.
		if len(runes) > 170 {
			return string(runes[:170]) + "…"
		}
		return clean
	}
	// Recompute around rune offsets to stay UTF-8 safe.
	byteToRune := func(byteIndex int) int {
		if byteIndex > len(clean) {
			byteIndex = len(clean)
		}
		return len([]rune(clean[:byteIndex]))
	}
	center := byteToRune(index)
	start := center - 60
	if start < 0 {
		start = 0
	}
	end := start + 180
	if end > len(runes) {
		end = len(runes)
		start = end - 180
		if start < 0 {
			start = 0
		}
	}
	snippet := string(runes[start:end])
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}

