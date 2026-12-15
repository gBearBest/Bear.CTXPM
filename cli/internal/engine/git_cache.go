package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/source"
)

const gitCacheLockWait = 30 * time.Second

type gitFetchScopeKey struct{}

type gitFetchScope struct {
	mu      sync.Mutex
	fetched map[string]bool
}

func withGitFetchScope(ctx context.Context) context.Context {
	if ctx.Value(gitFetchScopeKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, gitFetchScopeKey{}, &gitFetchScope{fetched: make(map[string]bool)})
}

func (a *App) gitCacheRepository(ctx context.Context, sourceURL, targetVersion string) (string, func(), error) {
	return a.gitCacheRepositoryForVersions(ctx, sourceURL, []string{targetVersion})
}

func (a *App) gitCacheRepositoryForVersions(ctx context.Context, sourceURL string, targetVersions []string) (string, func(), error) {
	sum := sha256.Sum256([]byte(sourceURL))
	cacheKey := hex.EncodeToString(sum[:])
	// Isolate the cache from older ctxpm versions, which use a lock-file
	// protocol that can delete a live lock after 30 seconds.
	cacheRoot := filepath.Join(a.Root, ".ctxpm", "cache", "git", "v2", cacheKey)
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		return "", nil, err
	}
	release, err := acquireCacheLock(ctx, filepath.Join(a.Root, ".ctxpm", "cache", "locks", "v2", cacheKey+".lock"))
	if err != nil {
		return "", nil, err
	}
	cacheRepo := filepath.Join(cacheRoot, "repository")
	scope, _ := ctx.Value(gitFetchScopeKey{}).(*gitFetchScope)
	alreadyFetched := false
	if scope != nil {
		scope.mu.Lock()
		alreadyFetched = scope.fetched[cacheKey]
		scope.mu.Unlock()
	}

	if _, err := os.Stat(filepath.Join(cacheRepo, ".git")); errors.Is(err, os.ErrNotExist) {
		cloneArgs := []string{"clone", "--filter=blob:none", "--no-checkout", "--quiet"}
		if canShallowCloneGitRepo(sourceURL, targetVersions) {
			cloneArgs = append(cloneArgs, "--depth=1", "--no-single-branch")
		}
		cloneArgs = append(cloneArgs, sourceURL, cacheRepo)
		if _, err := runGit(ctx, cloneArgs...); err != nil {
			release()
			return "", nil, decorateGitSSHError(sourceURL, err)
		}
		if scope != nil {
			scope.mu.Lock()
			scope.fetched[cacheKey] = true
			scope.mu.Unlock()
		}
	} else if err != nil {
		release()
		return "", nil, err
	} else {
		// If every requested version is a pinned commit already present locally,
		// skip hitting the remote entirely.
		allPinnedAndPresent := len(targetVersions) > 0
		missingPinned := false
		for _, version := range targetVersions {
			version = strings.TrimSpace(version)
			if manifest.IsLatestVersion(version) {
				allPinnedAndPresent = false
				continue
			}
			if _, err := runGit(ctx, "-C", cacheRepo, "cat-file", "-e", version+"^{commit}"); err != nil {
				allPinnedAndPresent = false
				missingPinned = true
				break
			}
		}
		if !allPinnedAndPresent && (!alreadyFetched || missingPinned) {
			fetchArgs := []string{"-C", cacheRepo, "fetch", "--quiet", "--filter=blob:none"}
			if missingPinned && isShallowGitRepo(cacheRepo) {
				fetchArgs = append(fetchArgs, "--unshallow")
			} else if !missingPinned && isShallowGitRepo(cacheRepo) && canShallowCloneGitRepo(sourceURL, targetVersions) {
				fetchArgs = append(fetchArgs, "--depth=1")
			}
			fetchArgs = append(fetchArgs, "origin")
			if _, err := runGit(ctx, fetchArgs...); err != nil {
				release()
				return "", nil, decorateGitSSHError(sourceURL, err)
			}
			if scope != nil {
				scope.mu.Lock()
				scope.fetched[cacheKey] = true
				scope.mu.Unlock()
			}
		}
	}
	return cacheRepo, release, nil
}

func canShallowCloneGitRepo(sourceURL string, targetVersions []string) bool {
	if _, _, ok := githubRepository(sourceURL); !ok {
		return false
	}
	for _, version := range targetVersions {
		if !manifest.IsLatestVersion(version) {
			return false
		}
	}
	return true
}

func isShallowGitRepo(cacheRepo string) bool {
	_, err := os.Stat(filepath.Join(cacheRepo, ".git", "shallow"))
	return err == nil
}

func ensureFullGitHistory(ctx context.Context, cacheRepo, sourceURL string) error {
	if !isShallowGitRepo(cacheRepo) {
		return nil
	}
	if _, err := runGit(ctx, "-C", cacheRepo, "fetch", "--unshallow", "--quiet", "--filter=blob:none", "origin"); err != nil {
		return decorateGitSSHError(sourceURL, err)
	}
	return nil
}

// Materialize the selected path's missing blobs in the promisor cache before
// extracting them from the cache repository.
func hydrateGitSourcePath(ctx context.Context, cacheRepo, commit, sourcePath string) error {
	return hydrateGitSourcePaths(ctx, cacheRepo, commit, []string{sourcePath})
}

// hydrateGitSourcePaths collects all blobs across the given source paths at
// commit, checks which ones are missing in one cat-file --batch-check call,
// and fetches missing blobs in batched promisor fetches.
func hydrateGitSourcePaths(ctx context.Context, cacheRepo, commit string, sourcePaths []string) error {
	if len(sourcePaths) == 0 {
		return nil
	}
	cleaned := make([]string, 0, len(sourcePaths))
	seenPath := make(map[string]bool, len(sourcePaths))
	for _, p := range sourcePaths {
		p = filepath.ToSlash(strings.TrimSpace(p))
		if p == "" {
			p = "."
		}
		if seenPath[p] {
			continue
		}
		seenPath[p] = true
		cleaned = append(cleaned, p)
	}
	args := make([]string, 0, 6+len(cleaned))
	args = append(args, "-C", cacheRepo, "ls-tree", "-r", "-z", commit, "--")
	args = append(args, cleaned...)
	listing, err := runGit(ctx, args...)
	if err != nil {
		return fmt.Errorf("list git source paths %v: %w", cleaned, err)
	}
	var blobs []string
	seenBlob := make(map[string]bool)
	for _, record := range strings.Split(listing, "\x00") {
		if record == "" {
			continue
		}
		metadata, _, ok := strings.Cut(record, "\t")
		fields := strings.Fields(metadata)
		if !ok || len(fields) != 3 {
			return fmt.Errorf("invalid git tree entry in source paths %v", cleaned)
		}
		if fields[1] == "blob" && !seenBlob[fields[2]] {
			seenBlob[fields[2]] = true
			blobs = append(blobs, fields[2])
		}
	}
	if len(blobs) == 0 {
		return nil
	}
	check := exec.CommandContext(ctx, "git", "-C", cacheRepo, "cat-file", "--batch-check")
	check.Stdin = strings.NewReader(strings.Join(blobs, "\n") + "\n")
	output, err := check.Output()
	if err != nil {
		return fmt.Errorf("check git source blobs for %v: %w", cleaned, err)
	}
	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(lines) != len(blobs) {
		return fmt.Errorf("git source paths %v returned %d blob checks, expected %d", cleaned, len(lines), len(blobs))
	}
	var missing []string
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != blobs[i] {
			return fmt.Errorf("invalid blob check for git source paths %v", cleaned)
		}
		if fields[1] == "blob" {
			continue
		}
		if fields[1] != "missing" {
			return fmt.Errorf("unexpected git object type %q in source paths %v", fields[1], cleaned)
		}
		missing = append(missing, blobs[i])
	}
	return hydrateGitBlobs(ctx, cacheRepo, missing)
}

func hydrateGitBlobs(ctx context.Context, cacheRepo string, missing []string) error {
	if len(missing) == 0 {
		return nil
	}
	const batchSize = 256
	for start := 0; start < len(missing); start += batchSize {
		end := start + batchSize
		if end > len(missing) {
			end = len(missing)
		}
		chunk := missing[start:end]

		cmd := exec.CommandContext(ctx, "git", "-C", cacheRepo,
			"fetch", "--no-tags", "--no-write-fetch-head", "--quiet", "--stdin", "origin")
		cmd.Stdin = strings.NewReader(strings.Join(chunk, "\n") + "\n")
		if _, err := cmd.CombinedOutput(); err == nil {
			continue
		}
		// Fallback for remotes that disallow direct blob-OID wants.
		for _, oid := range chunk {
			fetch := exec.CommandContext(ctx, "git", "-C", cacheRepo, "cat-file", "blob", oid)
			fetch.Stdout = io.Discard
			var stderr bytes.Buffer
			fetch.Stderr = &stderr
			if err := fetch.Run(); err != nil {
				return fmt.Errorf("fetch git blob %s: %w: %s", oid, err, strings.TrimSpace(stderr.String()))
			}
		}
	}
	return nil
}

func acquireCacheLock(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// Keep the lock file in place after unlocking. Removing an advisory lock's
	// inode allows another process to lock a different inode at the same path.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(gitCacheLockWait)
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return nil, err
		}
		locked, err := tryLockCacheFile(file)
		if err != nil {
			_ = file.Close()
			return nil, err
		}
		if locked {
			var once sync.Once
			return func() { once.Do(func() { _ = unlockCacheFile(file); _ = file.Close() }) }, nil
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return nil, errCacheLockTimeout
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var errCacheLockTimeout = errors.New("timed out waiting for ctxpm git cache lock")

func decorateGitSSHError(sourceURL string, err error) error {
	if err == nil {
		return nil
	}
	parsed, ok := source.ParseSSHGitURL(sourceURL)
	if ok && strings.Contains(strings.ToLower(err.Error()), "could not resolve hostname") {
		return fmt.Errorf("%w\nhint: %q looks like a machine-local ~/.ssh/config alias (hostname could not be resolved); update source.url in ctxpm.yaml to a portable HTTPS or canonical SSH URL, or configure \"Host %s\" in ~/.ssh/config locally", err, parsed.Host, parsed.Host)
	}
	return err
}
