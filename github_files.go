package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type githubTreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

// repoTree returns the recursive file list for a repository ref.
func (s *githubAppService) repoTree(ctx context.Context, token, repo, ref string) ([]githubTreeEntry, error) {
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, fmt.Sprintf("/repos/%s/git/trees/%s?recursive=1", repo, url.PathEscape(ref)), nil)
	if err != nil {
		return nil, err
	}
	var tree struct {
		Tree      []githubTreeEntry `json:"tree"`
		Truncated bool              `json:"truncated"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	if tree.Truncated {
		return nil, errors.New("repository tree is truncated")
	}
	return tree.Tree, nil
}

// repoFile downloads a single file's raw bytes from the contents API.
func (s *githubAppService) repoFile(ctx context.Context, token, repo, path, ref string) ([]byte, error) {
	apiPath := fmt.Sprintf("/repos/%s/contents/%s?ref=%s", repo, escapePath(path), url.QueryEscape(ref))
	raw, _, err := s.doGitHub(ctx, token, http.MethodGet, apiPath, nil)
	if err != nil {
		return nil, err
	}
	var file struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
		Size     int64  `json:"size"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	if file.Type != "file" {
		return nil, fmt.Errorf("%s is not a file", path)
	}
	if file.Encoding != "base64" {
		return nil, fmt.Errorf("%s has unsupported encoding %q", path, file.Encoding)
	}
	clean := strings.ReplaceAll(file.Content, "\n", "")
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func escapePath(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// downloadRepoTarball saves the repository tarball at ref into destDir and
// returns the file path and SHA-256 digest.
func (s *githubAppService) downloadRepoTarball(ctx context.Context, token, repo, ref, destDir string) (string, string, error) {
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return "", "", err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/tarball/%s", s.apiBase, repo, url.PathEscape(ref))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("tarball download returned HTTP %d", resp.StatusCode)
	}
	short := ref
	if len(short) > 12 {
		short = short[:12]
	}
	target := filepath.Join(destDir, fmt.Sprintf("%s-%s.tar.gz", repoSlug(repo), short))
	tmp := target + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(resp.Body, 64<<20))
	closeErr := file.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return "", "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return "", "", closeErr
	}
	if written == 0 {
		_ = os.Remove(tmp)
		return "", "", errors.New("tarball is empty")
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	return target, hex.EncodeToString(hash.Sum(nil)), nil
}

// publicReleaseAsset downloads a release asset from a public GitHub repository.
func publicReleaseAsset(ctx context.Context, repo, tag, name string) ([]byte, error) {
	endpoint := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, url.PathEscape(tag), url.PathEscape(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ele-a-be-hub/"+version)
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release asset %s/%s returned HTTP %d", tag, name, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func releaseSHA256(ctx context.Context, repo, sha, assetBase string) (string, error) {
	raw, err := publicReleaseAsset(ctx, repo, "deploy-"+sha, assetBase+".sha256")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(strings.TrimSpace(string(raw)))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", errors.New("release checksum file is malformed")
	}
	digest := strings.ToLower(fields[0])
	for _, r := range digest {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return "", errors.New("release checksum is not hex")
		}
	}
	return digest, nil
}
