package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestResolveGitResourceFromPartialCloneCache(t *testing.T) {
	ctx := context.Background()
	upstream := t.TempDir()
	initGitRepoForTest(t, upstream)
	skillDir := filepath.Join(upstream, "skills", "reviewer")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"SKILL.md": "# Reviewer\n",
		"guide.md": "Supporting instructions\n",
	} {
		if err := os.WriteFile(filepath.Join(skillDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(upstream, "README.md"), []byte("Unrelated root file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(upstream, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upstream, "rules", "reviewer.md"), []byte("Review changes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upstream, ".gitattributes"), []byte("skills/reviewer/guide.md export-ignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-C", upstream, "add", "."}, {"-C", upstream, "commit", "-m", "add skill"}} {
		if _, err := runGit(ctx, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := runGit(ctx, "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	archive, err := runGit(ctx, "-C", upstream, "archive", "--format=tar", strings.TrimSpace(commit), "--", "skills/reviewer")
	if err != nil || strings.Contains(archive, "guide.md") {
		t.Fatalf("export-ignore did not omit guide.md from archive: %v", err)
	}
	bare := filepath.Join(t.TempDir(), "upstream.git")
	if _, err := runGit(ctx, "clone", "--bare", "--quiet", upstream, bare); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, "-C", bare, "config", "uploadpack.allowFilter", "true"); err != nil {
		t.Fatal(err)
	}
	resource := manifest.Resource{
		Name: "reviewer", Type: "skill", Layout: manifest.LayoutDir,
		Path: ".ctxpm/dependencies/skills/reviewer", Entry: "SKILL.md",
		Source: &manifest.Source{Type: "git", URL: "file://" + bare, Path: "skills/reviewer", Entry: "SKILL.md"},
	}
	app := New(t.TempDir())
	resolved, err := app.resolveGitResource(ctx, resource, resolveOptions{VersionOverride: strings.TrimSpace(commit)})
	if err != nil {
		t.Fatal(err)
	}
	defer resolved.Close()
	for name, want := range map[string]string{
		"SKILL.md": "# Reviewer\n",
		"guide.md": "Supporting instructions\n",
	} {
		got, err := os.ReadFile(filepath.Join(resolved.LocalPath, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	rule := manifest.Resource{
		Name: "reviewer-rule", Type: "rule", Layout: manifest.LayoutFile,
		Path: ".ctxpm/dependencies/rules/reviewer.md", Entry: "reviewer.md",
		Source: &manifest.Source{Type: "git", URL: "file://" + bare, Path: "rules/reviewer.md", Entry: "reviewer.md"},
	}
	resolvedRule, err := app.resolveGitResource(ctx, rule, resolveOptions{VersionOverride: strings.TrimSpace(commit)})
	if err != nil {
		t.Fatal(err)
	}
	defer resolvedRule.Close()
	got, err := os.ReadFile(resolvedRule.LocalPath)
	if err != nil || string(got) != "Review changes\n" {
		t.Fatalf("rule = %q, %v", got, err)
	}
}

func TestHydrateGitSourcePathsBatchesAllMissingBlobs(t *testing.T) {
	ctx := context.Background()
	upstream := t.TempDir()
	initGitRepoForTest(t, upstream)

	var skillPaths []string
	for s := 0; s < 5; s++ {
		skillRel := fmt.Sprintf("skills/skill-%02d", s)
		skillPaths = append(skillPaths, skillRel)
		dir := filepath.Join(upstream, filepath.FromSlash(skillRel))
		if err := os.MkdirAll(filepath.Join(dir, "refs"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(fmt.Sprintf("# Skill %d\n", s)), 0o644); err != nil {
			t.Fatal(err)
		}
		for f := 0; f < 4; f++ {
			name := fmt.Sprintf("doc-%02d.md", f)
			if err := os.WriteFile(filepath.Join(dir, "refs", name), []byte(fmt.Sprintf("skill=%d file=%d\n", s, f)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(upstream, "UNRELATED.md"), []byte("do not hydrate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-C", upstream, "add", "."}, {"-C", upstream, "commit", "-m", "add 5 skills"}} {
		if _, err := runGit(ctx, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := runGit(ctx, "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commit = strings.TrimSpace(commit)

	bare := filepath.Join(t.TempDir(), "upstream.git")
	if _, err := runGit(ctx, "clone", "--bare", "--quiet", upstream, bare); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, "-C", bare, "config", "uploadpack.allowFilter", "true"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, "-C", bare, "config", "uploadpack.allowAnySHA1InWant", "true"); err != nil {
		t.Fatal(err)
	}

	app := New(t.TempDir())
	cacheRepo, release, err := app.gitCacheRepository(ctx, "file://"+bare, commit)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	// Before hydration, all 25 skill blobs should be missing in the blobless clone.
	args := append([]string{"-C", cacheRepo, "ls-tree", "-r", "-z", commit, "--"}, skillPaths...)
	listing, err := runGit(ctx, args...)
	if err != nil {
		t.Fatal(err)
	}
	var blobs []string
	for _, rec := range strings.Split(listing, "\x00") {
		if rec == "" {
			continue
		}
		meta, _, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(meta)
		if ok && len(fields) == 3 && fields[1] == "blob" {
			blobs = append(blobs, fields[2])
		}
	}
	if len(blobs) != 25 {
		t.Fatalf("expected 25 blobs across 5 skills, got %d", len(blobs))
	}

	if err := hydrateGitSourcePaths(ctx, cacheRepo, commit, skillPaths); err != nil {
		t.Fatalf("hydrateGitSourcePaths failed: %v", err)
	}

	// Verify 0 missing blobs via git cat-file --batch-check.
	check := exec.CommandContext(ctx, "git", "-C", cacheRepo, "cat-file", "--batch-check")
	check.Stdin = strings.NewReader(strings.Join(blobs, "\n") + "\n")
	out, err := check.Output()
	if err != nil {
		t.Fatalf("cat-file --batch-check failed: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] != "blob" {
			t.Fatalf("expected hydrated blob, got %q", line)
		}
	}
}

func TestGitCacheRepositorySkipsFetchWhenPinnedCommitCached(t *testing.T) {
	ctx := context.Background()
	upstream := t.TempDir()
	initGitRepoForTest(t, upstream)
	if err := os.WriteFile(filepath.Join(upstream, "rule.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-C", upstream, "add", "."}, {"-C", upstream, "commit", "-m", "initial"}} {
		if _, err := runGit(ctx, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := runGit(ctx, "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commit = strings.TrimSpace(commit)

	bare := filepath.Join(t.TempDir(), "upstream.git")
	if _, err := runGit(ctx, "clone", "--bare", "--quiet", upstream, bare); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, "-C", bare, "config", "uploadpack.allowFilter", "true"); err != nil {
		t.Fatal(err)
	}

	app := New(t.TempDir())
	sourceURL := "file://" + bare
	cacheRepo, release, err := app.gitCacheRepository(ctx, sourceURL, commit)
	if err != nil {
		t.Fatal(err)
	}
	// Point origin to an unreachable path so any git fetch would fail.
	if _, err := runGit(ctx, "-C", cacheRepo, "remote", "set-url", "origin", "file:///nonexistent/unreachable-repo.git"); err != nil {
		release()
		t.Fatal(err)
	}
	release()

	// A fresh operation (new gitFetchScope) requesting the already-cached pinned
	// commit must succeed without invoking git fetch.
	freshCtx := withGitFetchScope(ctx)
	gotRepo, release2, err := app.gitCacheRepository(freshCtx, sourceURL, commit)
	if err != nil {
		t.Fatalf("expected cached pinned commit to skip git fetch, got error: %v", err)
	}
	release2()
	if gotRepo != cacheRepo {
		t.Fatalf("cacheRepo = %q, want %q", gotRepo, cacheRepo)
	}

	// Requesting an unpinned version ("") must attempt git fetch and fail against
	// the unreachable origin.
	if _, release3, err := app.gitCacheRepository(withGitFetchScope(ctx), sourceURL, ""); err == nil {
		release3()
		t.Fatal("expected unpinned version to invoke git fetch and fail against unreachable origin")
	}
}
