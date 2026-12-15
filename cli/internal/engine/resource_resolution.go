package engine

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

type preResolvedKey struct{}

type preResolvedEntry struct {
	resource *resolvedResource
	err      error
}

type preResolvedStore struct {
	mu     sync.Mutex
	items  map[string]preResolvedEntry
	cached map[string]string
}

func newPreResolvedStore() *preResolvedStore {
	return &preResolvedStore{
		items:  make(map[string]preResolvedEntry),
		cached: make(map[string]string),
	}
}

func (s *preResolvedStore) PutCached(name, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cached[name] = strings.TrimSpace(version)
}

func (s *preResolvedStore) TakeCached(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.cached[name]
	if !ok {
		return "", false
	}
	delete(s.cached, name)
	return v, true
}

func withPreResolvedStore(ctx context.Context, store *preResolvedStore) context.Context {
	return context.WithValue(ctx, preResolvedKey{}, store)
}

func preResolvedCacheKey(name, expectedVersion string) string {
	return name + "\x00" + strings.TrimSpace(expectedVersion)
}

func (s *preResolvedStore) Put(name, expectedVersion string, res *resolvedResource, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := preResolvedCacheKey(name, expectedVersion)
	if prev, ok := s.items[key]; ok && prev.resource != nil {
		prev.resource.Close()
	}
	s.items[key] = preResolvedEntry{resource: res, err: err}
}

func (s *preResolvedStore) Take(name, expectedVersion string) (*resolvedResource, error, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := preResolvedCacheKey(name, expectedVersion)
	entry, ok := s.items[key]
	if !ok {
		return nil, nil, false
	}
	delete(s.items, key)
	return entry.resource, entry.err, true
}

func (s *preResolvedStore) CloseAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, entry := range s.items {
		if entry.resource != nil {
			entry.resource.Close()
		}
		delete(s.items, k)
	}
}

type resolveOptions struct {
	VersionOverride    string
	UseRecordedVersion bool
}

type resolvedResource struct {
	LocalPath string
	Version   string
	cleanup   func()
}

func (r *resolvedResource) Close() {
	if r.cleanup != nil {
		r.cleanup()
	}
}

func normalizeTargetVersion(version string) string {
	if manifest.IsLatestVersion(version) {
		return ""
	}
	return strings.TrimSpace(version)
}

func (a *App) resolveResource(ctx context.Context, resource manifest.Resource, opts resolveOptions) (*resolvedResource, error) {
	if resource.Source == nil {
		return nil, fmt.Errorf("resource %q has no source", resource.Name)
	}
	if store, _ := ctx.Value(preResolvedKey{}).(*preResolvedStore); store != nil {
		expected := normalizeTargetVersion(opts.VersionOverride)
		if expected == "" && opts.UseRecordedVersion {
			expected = normalizeTargetVersion(resource.Version)
		}
		if res, err, ok := store.Take(resource.Name, expected); ok {
			return res, err
		}
	}
	switch resource.Source.NormalizedType() {
	case "git":
		return a.resolveGitResource(ctx, resource, opts)
	case "url":
		return a.resolveURLResource(ctx, resource, opts)
	case "archive":
		return a.resolveArchiveResource(ctx, resource, opts)
	default:
		return nil, fmt.Errorf("resource %q has unsupported source type %q", resource.Name, resource.Source.Type)
	}
}

func resolveGitCommit(ctx context.Context, cacheRepo string, resource manifest.Resource, targetVersion string) (string, error) {
	commit := normalizeTargetVersion(targetVersion)
	if commit != "" {
		return commit, nil
	}
	branch := strings.TrimSpace(resource.Source.Ref)
	ref := "refs/remotes/origin/HEAD^{commit}"
	if branch != "" {
		ref = "refs/remotes/origin/" + branch + "^{commit}"
	}
	commit, err := runGit(ctx, "-C", cacheRepo, "rev-parse", "--verify", ref)
	if err != nil && branch != "" {
		commit, err = runGit(ctx, "-C", cacheRepo, "rev-parse", "--verify", branch+"^{commit}")
	}
	if err != nil && branch != "" && isShallowGitRepo(cacheRepo) {
		// Shallow single-branch clones only fetch the default branch initially;
		// fetch the requested branch or tag on demand.
		if _, fetchErr := runGit(ctx, "-C", cacheRepo, "fetch", "--quiet", "--filter=blob:none", "--depth=1", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); fetchErr == nil {
			commit, err = runGit(ctx, "-C", cacheRepo, "rev-parse", "--verify", "refs/remotes/origin/"+branch+"^{commit}")
		} else if _, fetchErr := runGit(ctx, "-C", cacheRepo, "fetch", "--quiet", "--filter=blob:none", "--depth=1", "origin", branch); fetchErr == nil {
			commit, err = runGit(ctx, "-C", cacheRepo, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
		}
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(commit), nil
}

func extractResolvedGitResource(ctx context.Context, cacheRepo, commit string, resource manifest.Resource, githubVersion string, isGitHub bool) (*resolvedResource, error) {
	tmpDir, err := os.MkdirTemp("", "ctxpm-git-*")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }

	repoDir := filepath.Join(tmpDir, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		cleanup()
		return nil, err
	}
	if err := extractGitTreePath(ctx, cacheRepo, commit, resource.Source.Path, repoDir); err != nil {
		cleanup()
		return nil, err
	}

	localPath := filepath.Join(repoDir, filepath.FromSlash(resource.Source.Path))
	if err := validateResolvedResource(localPath, resource); err != nil {
		cleanup()
		return nil, err
	}
	version := githubVersion
	if !isGitHub {
		logPath := strings.TrimSpace(resource.Source.Path)
		if logPath == "" {
			logPath = "."
		}
		version, err = runGit(ctx, "-C", cacheRepo, "log", "-1", "--format=%H", commit, "--", logPath)
		if err != nil {
			cleanup()
			return nil, err
		}
		version = strings.TrimSpace(version)
	}
	if version == "" {
		cleanup()
		return nil, fmt.Errorf("could not resolve latest git revision for %s", resource.Source.Path)
	}
	return &resolvedResource{
		LocalPath: localPath,
		Version:   version,
		cleanup:   cleanup,
	}, nil
}

func (a *App) resolveGitResource(ctx context.Context, resource manifest.Resource, opts resolveOptions) (*resolvedResource, error) {
	targetVersion := normalizeTargetVersion(opts.VersionOverride)
	if targetVersion == "" && opts.UseRecordedVersion {
		targetVersion = normalizeTargetVersion(resource.Version)
	}
	githubVersion := ""
	isGitHub := false
	if targetVersion == "" {
		var err error
		githubVersion, isGitHub, err = a.resolveGitHubVersion(ctx, resource)
		if err != nil {
			return nil, err
		}
	}

	cacheRepo, releaseCache, err := a.gitCacheRepository(ctx, resource.Source.URL, targetVersion)
	if err != nil {
		return nil, err
	}
	defer releaseCache()

	commit, err := resolveGitCommit(ctx, cacheRepo, resource, targetVersion)
	if err != nil {
		return nil, err
	}
	if err := hydrateGitSourcePath(ctx, cacheRepo, commit, resource.Source.Path); err != nil {
		return nil, err
	}
	return extractResolvedGitResource(ctx, cacheRepo, commit, resource, githubVersion, isGitHub)
}

type gitTreeEntry struct {
	mode string
	oid  string
	path string
}

// extractGitTreePath extracts all blobs under sourcePath at commit directly from
// cacheRepo using git ls-tree + git cat-file --batch. Unlike git archive, this
// ignores .gitattributes export-ignore/export-subst rules and avoids mutating
// the cache repository or creating temporary shared clones.
func extractGitTreePath(ctx context.Context, cacheRepo, commit, sourcePath, destDir string) error {
	slashPath := filepath.ToSlash(strings.TrimSpace(sourcePath))
	if slashPath == "" {
		slashPath = "."
	}
	listing, err := runGit(ctx, "-C", cacheRepo, "ls-tree", "-r", "-z", commit, "--", slashPath)
	if err != nil {
		return fmt.Errorf("list git tree %q: %w", slashPath, err)
	}
	var entries []gitTreeEntry
	for _, record := range strings.Split(listing, "\x00") {
		if record == "" {
			continue
		}
		metadata, entryPath, ok := strings.Cut(record, "\t")
		fields := strings.Fields(metadata)
		if !ok || len(fields) != 3 {
			return fmt.Errorf("invalid git tree entry in %q", slashPath)
		}
		if fields[1] != "blob" {
			continue
		}
		entries = append(entries, gitTreeEntry{
			mode: fields[0],
			oid:  fields[2],
			path: entryPath,
		})
	}
	if len(entries) == 0 {
		return fmt.Errorf("git source path %q was not found at commit %s", slashPath, commit)
	}

	var stdinBuf strings.Builder
	for _, entry := range entries {
		stdinBuf.WriteString(entry.oid)
		stdinBuf.WriteByte('\n')
	}

	cmd := exec.CommandContext(ctx, "git", "-C", cacheRepo, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(stdinBuf.String())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	extractErr := extractGitBatchBlobs(stdout, entries, destDir)
	if extractErr != nil {
		_, _ = io.Copy(io.Discard, stdout)
		_ = cmd.Wait()
		return extractErr
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git cat-file --batch for %q failed: %w: %s", slashPath, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func extractGitBatchBlobs(r io.Reader, entries []gitTreeEntry, destDir string) error {
	reader := bufio.NewReaderSize(r, 64*1024)
	for _, entry := range entries {
		headerLine, err := reader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("read git blob header for %q: %w", entry.path, err)
		}
		fields := strings.Fields(headerLine)
		if len(fields) != 3 || fields[0] != entry.oid || fields[1] != "blob" {
			return fmt.Errorf("unexpected git cat-file header %q for %q", strings.TrimSpace(headerLine), entry.path)
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 {
			return fmt.Errorf("invalid git blob size %q for %q", fields[2], entry.path)
		}

		target, err := secureArchivePath(destDir, entry.path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}

		switch entry.mode {
		case "120000":
			linkBytes := make([]byte, size)
			if _, err := io.ReadFull(reader, linkBytes); err != nil {
				return fmt.Errorf("read git symlink %q: %w", entry.path, err)
			}
			linkTarget := string(linkBytes)
			if filepath.IsAbs(linkTarget) {
				return fmt.Errorf("git symlink %q has absolute target %q", entry.path, linkTarget)
			}
			resolvedLink := filepath.Join(filepath.Dir(entry.path), linkTarget)
			if _, err := secureArchivePath(destDir, resolvedLink); err != nil {
				return fmt.Errorf("git symlink %q escapes extraction root: %w", entry.path, err)
			}
			_ = os.Remove(target)
			if err := os.Symlink(linkTarget, target); err != nil {
				return err
			}
		default:
			perm := os.FileMode(0o644)
			if entry.mode == "100755" {
				perm = 0o755
			}
			output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
			if err != nil {
				return err
			}
			if _, err := io.CopyN(output, reader, size); err != nil {
				_ = output.Close()
				return fmt.Errorf("write git blob %q: %w", entry.path, err)
			}
			if err := output.Close(); err != nil {
				return err
			}
		}

		trail, err := reader.ReadByte()
		if err != nil {
			return fmt.Errorf("read trailing newline after %q: %w", entry.path, err)
		}
		if trail != '\n' {
			return fmt.Errorf("expected trailing newline after %q, got %q", entry.path, trail)
		}
	}
	return nil
}

func (a *App) resolveURLResource(ctx context.Context, resource manifest.Resource, opts resolveOptions) (*resolvedResource, error) {
	files := resource.Source.Files
	if len(files) == 0 {
		content, err := fetchURL(ctx, resource.Source.URL)
		if err != nil {
			return nil, err
		}
		tmpDir, err := os.MkdirTemp("", "ctxpm-url-*")
		if err != nil {
			return nil, err
		}
		cleanup := func() { _ = os.RemoveAll(tmpDir) }
		entry := resource.Source.Entry
		if entry == "" {
			entry = resource.EffectiveEntry()
		}
		localPath := filepath.Join(tmpDir, filepath.FromSlash(entry))
		if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
			cleanup()
			return nil, err
		}
		if err := os.WriteFile(localPath, content, 0o644); err != nil {
			cleanup()
			return nil, err
		}
		if err := validateResolvedResource(localPath, resource); err != nil {
			cleanup()
			return nil, err
		}
		version, err := hashFileVersion(localPath)
		if err != nil {
			cleanup()
			return nil, err
		}
		if err := ensureVersionMatches(version, resource, opts); err != nil {
			cleanup()
			return nil, err
		}
		return &resolvedResource{
			LocalPath: localPath,
			Version:   version,
			cleanup:   cleanup,
		}, nil
	}

	tmpDir, err := os.MkdirTemp("", "ctxpm-url-tree-*")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	baseURL, err := url.Parse(resource.Source.URL)
	if err != nil {
		cleanup()
		return nil, err
	}
	const maxURLFileConcurrency = 8
	fetchCtx, cancelFetch := context.WithCancel(ctx)
	defer cancelFetch()

	type fileFetchResult struct {
		file    string
		content []byte
		err     error
	}
	results := make([]fileFetchResult, len(files))
	sem := make(chan struct{}, maxURLFileConcurrency)
	var wg sync.WaitGroup
	for i, file := range files {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, rel string) {
			defer wg.Done()
			defer func() { <-sem }()
			if fetchCtx.Err() != nil {
				results[idx] = fileFetchResult{file: rel, err: fetchCtx.Err()}
				return
			}
			ref, err := url.Parse(rel)
			if err != nil {
				results[idx] = fileFetchResult{file: rel, err: err}
				cancelFetch()
				return
			}
			content, err := fetchURL(fetchCtx, baseURL.ResolveReference(ref).String())
			if err != nil {
				results[idx] = fileFetchResult{file: rel, err: err}
				cancelFetch()
				return
			}
			results[idx] = fileFetchResult{file: rel, content: content}
		}(i, file)
	}
	wg.Wait()

	for _, res := range results {
		if res.err != nil {
			cleanup()
			return nil, res.err
		}
		target, err := secureArchivePath(tmpDir, res.file)
		if err != nil {
			cleanup()
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			cleanup()
			return nil, err
		}
		if err := os.WriteFile(target, res.content, 0o644); err != nil {
			cleanup()
			return nil, err
		}
	}
	if err := validateResolvedResource(tmpDir, resource); err != nil {
		cleanup()
		return nil, err
	}
	version, err := hashTreeVersion(tmpDir)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := ensureVersionMatches(version, resource, opts); err != nil {
		cleanup()
		return nil, err
	}
	return &resolvedResource{
		LocalPath: tmpDir,
		Version:   version,
		cleanup:   cleanup,
	}, nil
}

func (a *App) resolveArchiveResource(ctx context.Context, resource manifest.Resource, opts resolveOptions) (*resolvedResource, error) {
	content, err := fetchURL(ctx, resource.Source.URL)
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "ctxpm-archive-*")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	extractedRoot, err := extractArchive(content, resource.Source.URL, tmpDir)
	if err != nil {
		cleanup()
		return nil, err
	}
	baseRoot, err := stripSingleTopLevelDir(extractedRoot)
	if err != nil {
		cleanup()
		return nil, err
	}
	localPath := filepath.Join(baseRoot, filepath.FromSlash(resource.Source.Path))
	if err := validateResolvedResource(localPath, resource); err != nil {
		cleanup()
		return nil, err
	}
	version, err := computeNonGitVersion(localPath, resource.EffectiveLayout())
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := ensureVersionMatches(version, resource, opts); err != nil {
		cleanup()
		return nil, err
	}
	return &resolvedResource{
		LocalPath: localPath,
		Version:   version,
		cleanup:   cleanup,
	}, nil
}

func validateResolvedResource(localPath string, resource manifest.Resource) error {
	info, err := os.Stat(localPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("resolved resource %q does not exist", localPath)
		}
		return err
	}
	switch resource.EffectiveLayout() {
	case manifest.LayoutDir:
		if !info.IsDir() {
			return fmt.Errorf("resource %q expected directory root at %q", resource.Name, resource.Path)
		}
		entryPath := filepath.Join(localPath, filepath.FromSlash(resource.EffectiveEntry()))
		entryInfo, err := os.Stat(entryPath)
		if err != nil {
			return fmt.Errorf("resource %q is missing entry %q", resource.Name, resource.EffectiveEntry())
		}
		if entryInfo.IsDir() {
			return fmt.Errorf("resource %q entry %q must be a file", resource.Name, resource.EffectiveEntry())
		}
	case manifest.LayoutFile:
		if info.IsDir() {
			return fmt.Errorf("resource %q expected file root at %q", resource.Name, resource.Path)
		}
	default:
		return fmt.Errorf("resource %q has unsupported layout %q", resource.Name, resource.Layout)
	}
	return nil
}

func ensureVersionMatches(version string, resource manifest.Resource, opts resolveOptions) error {
	expected := normalizeTargetVersion(opts.VersionOverride)
	if expected == "" && opts.UseRecordedVersion {
		expected = normalizeTargetVersion(resource.Version)
	}
	if expected != "" && expected != version {
		return fmt.Errorf("resolved content for %s does not match expected version %s", resource.Name, expected)
	}
	return nil
}

func computeNonGitVersion(localPath, layout string) (string, error) {
	switch layout {
	case manifest.LayoutFile:
		return hashFileVersion(localPath)
	case manifest.LayoutDir:
		return hashTreeVersion(localPath)
	default:
		return "", fmt.Errorf("unsupported layout %q", layout)
	}
}

func hashFileVersion(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return manifest.VersionPrefixSHA256 + hex.EncodeToString(sum[:]), nil
}

func hashTreeVersion(root string) (string, error) {
	entries := []string{}
	if err := filepath.Walk(root, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		entries = append(entries, filepath.ToSlash(relative))
		return nil
	}); err != nil {
		return "", err
	}
	sort.Strings(entries)
	manifestBuffer := bytes.Buffer{}
	for _, relative := range entries {
		fullPath := filepath.Join(root, filepath.FromSlash(relative))
		fileHash, err := hashFileVersion(fullPath)
		if err != nil {
			return "", err
		}
		manifestBuffer.WriteString(relative)
		manifestBuffer.WriteByte(0)
		manifestBuffer.WriteString(strings.TrimPrefix(fileHash, manifest.VersionPrefixSHA256))
		manifestBuffer.WriteByte('\n')
	}
	sum := sha256.Sum256(manifestBuffer.Bytes())
	return manifest.VersionPrefixSHA256Tree + hex.EncodeToString(sum[:]), nil
}

func extractArchive(content []byte, rawURL, destination string) (string, error) {
	lower := strings.ToLower(strings.Split(strings.SplitN(rawURL, "?", 2)[0], "#")[0])
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return destination, extractZipArchive(content, destination)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return destination, extractTarGzArchive(content, destination)
	default:
		return "", fmt.Errorf("unsupported archive type for %s", rawURL)
	}
}

func extractZipArchive(content []byte, destination string) error {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return err
	}
	for _, file := range reader.File {
		target, err := secureArchivePath(destination, file.Name)
		if err != nil {
			return err
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, file.Mode()); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		input, err := file.Open()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, file.Mode())
		if err != nil {
			input.Close()
			return err
		}
		if _, err := io.Copy(output, input); err != nil {
			input.Close()
			output.Close()
			return err
		}
		input.Close()
		output.Close()
	}
	return nil
}

func extractTarGzArchive(content []byte, destination string) error {
	gzipReader, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return err
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := secureArchivePath(destination, header.Name)
		if err != nil {
			return err
		}
		info := header.FileInfo()
		if info.IsDir() {
			if err := os.MkdirAll(target, info.Mode()); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode())
		if err != nil {
			return err
		}
		if _, err := io.Copy(output, tarReader); err != nil {
			output.Close()
			return err
		}
		output.Close()
	}
}

func secureArchivePath(root, relative string) (string, error) {
	cleaned := filepath.Clean(relative)
	if cleaned == "." || cleaned == "" {
		return root, nil
	}
	if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("archive entry %q escapes extraction root", relative)
	}
	target := filepath.Join(root, cleaned)
	if !strings.HasPrefix(target, root+string(filepath.Separator)) && target != root {
		return "", fmt.Errorf("archive entry %q escapes extraction root", relative)
	}
	return target, nil
}

func stripSingleTopLevelDir(root string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		return filepath.Join(root, entries[0].Name()), nil
	}
	return root, nil
}
