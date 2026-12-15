package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestInstallPreResolvesURLDependenciesAndMultiFileTreesConcurrently(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		inFlight.Add(-1)
		_, _ = fmt.Fprintf(w, "# Content for %s\n", r.URL.Path)
	}))
	defer server.Close()

	app, root := initTestProject(t, manifest.CurrentManifestVersion)
	deps := []manifest.Resource{
		{
			Name:   "multi-skill",
			Type:   "skill",
			Layout: manifest.LayoutDir,
			Path:   ".ctxpm/dependencies/skills/multi-skill",
			Entry:  "SKILL.md",
			Source: &manifest.Source{
				Type:  "url",
				URL:   server.URL + "/skills/multi-skill/",
				Entry: "SKILL.md",
				Files: []string{"SKILL.md", "a.md", "b.md", "c.md", "sub/d.md"},
			},
		},
		{
			Name:   "rule-one",
			Type:   "rule",
			Layout: manifest.LayoutFile,
			Path:   ".ctxpm/dependencies/rules/rule-one.md",
			Entry:  "rule-one.md",
			Source: &manifest.Source{
				Type:  "url",
				URL:   server.URL + "/rules/rule-one.md",
				Entry: "rule-one.md",
			},
		},
		{
			Name:   "rule-two",
			Type:   "rule",
			Layout: manifest.LayoutFile,
			Path:   ".ctxpm/dependencies/rules/rule-two.md",
			Entry:  "rule-two.md",
			Source: &manifest.Source{
				Type:  "url",
				URL:   server.URL + "/rules/rule-two.md",
				Entry: "rule-two.md",
			},
		},
	}
	if _, err := manifest.Save(root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "demo"},
		Agents:       []string{"generic"},
		Dependencies: deps,
	}); err != nil {
		t.Fatal(err)
	}

	result, err := app.Install(context.Background(), InstallOptions{SkipCtxpmRelease: true})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) < 3 {
		t.Fatalf("expected at least 3 install actions, got %+v", result.Actions)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent URL fetches (maxInFlight >= 2), got %d", maxInFlight.Load())
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm/dependencies/skills/multi-skill/sub/d.md")); err != nil {
		t.Fatalf("expected nested file sub/d.md: %v", err)
	}
}

func TestCanShallowCloneAndEnsureFullGitHistory(t *testing.T) {
	if !canShallowCloneGitRepo("https://github.com/vercel-labs/agent-skills.git", []string{"", "latest"}) {
		t.Fatal("expected github.com floating deps to allow shallow clone")
	}
	if canShallowCloneGitRepo("https://github.com/vercel-labs/agent-skills.git", []string{"0123456789abcdef0123456789abcdef01234567"}) {
		t.Fatal("expected pinned commit to disable shallow clone")
	}
	if canShallowCloneGitRepo("https://gitlab.company.com/team/skills.git", []string{"latest"}) {
		t.Fatal("expected non-github repo to disable shallow clone")
	}

	// Build a local multi-commit repo, shallow clone it, and verify ensureFullGitHistory unshallows it.
	upstream := createSkillGitRepo(t, map[string]string{"skills/a/SKILL.md": "# A v1\n"})
	firstCommit, err := runGit(context.Background(), "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	firstCommit = strings.TrimSpace(firstCommit)

	if err := os.WriteFile(filepath.Join(upstream, "skills", "a", "SKILL.md"), []byte("# A v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runSkillDiscoveryGit(t, upstream, "add", ".")
	runSkillDiscoveryGit(t, upstream, "commit", "-m", "second commit")

	shallowDir := filepath.Join(t.TempDir(), "shallow")
	if _, err := runGit(context.Background(), "clone", "--depth=1", "--no-checkout", "--quiet", "file://"+upstream, shallowDir); err != nil {
		t.Fatalf("shallow clone failed: %v", err)
	}
	if !isShallowGitRepo(shallowDir) {
		t.Fatal("expected cloned repo to be shallow")
	}
	if _, err := runGit(context.Background(), "-C", shallowDir, "cat-file", "-e", firstCommit+"^{commit}"); err == nil {
		t.Fatal("expected first commit to be absent in depth=1 shallow clone")
	}

	if err := ensureFullGitHistory(context.Background(), shallowDir, "file://"+upstream); err != nil {
		t.Fatalf("ensureFullGitHistory() error = %v", err)
	}
	if isShallowGitRepo(shallowDir) {
		t.Fatal("expected repo to no longer be shallow after ensureFullGitHistory")
	}
	if _, err := runGit(context.Background(), "-C", shallowDir, "cat-file", "-e", firstCommit+"^{commit}"); err != nil {
		t.Fatalf("expected first commit to be reachable after unshallow: %v", err)
	}
}

func TestCopyDirSymlinkSafety(t *testing.T) {
	t.Run("preserves valid relative symlink within root", func(t *testing.T) {
		src := t.TempDir()
		if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("# Skill\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../SKILL.md", filepath.Join(src, "sub", "link.md")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		dst := filepath.Join(t.TempDir(), "dst")
		if err := copyDir(src, dst); err != nil {
			t.Fatalf("copyDir() error = %v", err)
		}
		target, err := os.Readlink(filepath.Join(dst, "sub", "link.md"))
		if err != nil {
			t.Fatalf("expected preserved symlink: %v", err)
		}
		if target != "../SKILL.md" {
			t.Fatalf("symlink target = %q, want ../SKILL.md", target)
		}
	})

	t.Run("rejects escaping relative symlink", func(t *testing.T) {
		src := t.TempDir()
		if err := os.Symlink("../../outside.txt", filepath.Join(src, "escape.md")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		dst := filepath.Join(t.TempDir(), "dst")
		err := copyDir(src, dst)
		if err == nil || !strings.Contains(err.Error(), "escapes root directory") {
			t.Fatalf("copyDir() error = %v, want 'escapes root directory'", err)
		}
	})

	t.Run("rejects absolute symlink", func(t *testing.T) {
		src := t.TempDir()
		if err := os.Symlink("/etc/hosts", filepath.Join(src, "abs.md")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		dst := filepath.Join(t.TempDir(), "dst")
		err := copyDir(src, dst)
		if err == nil || !strings.Contains(err.Error(), "absolute target") {
			t.Fatalf("copyDir() error = %v, want 'absolute target'", err)
		}
	})
}

func TestDiscoverGitSkillsBatchReadsManyFrontmatters(t *testing.T) {
	files := map[string]string{}
	for i := 1; i <= 10; i++ {
		files[fmt.Sprintf("skills/dir-%02d/SKILL.md", i)] = fmt.Sprintf("---\nname: skill-%02d\n---\n# Skill %02d\n", i, i)
	}
	repoDir := createSkillGitRepo(t, files)
	commit, err := runGit(context.Background(), "-C", repoDir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	skills, err := discoverGitSkills(context.Background(), repoDir, strings.TrimSpace(commit), "catalog")
	if err != nil {
		t.Fatalf("discoverGitSkills() error = %v", err)
	}
	if len(skills) != 10 {
		t.Fatalf("len(skills) = %d, want 10", len(skills))
	}
	for i, s := range skills {
		wantName := fmt.Sprintf("skill-%02d", i+1)
		if s.Name != wantName || s.FrontmatterName != wantName {
			t.Fatalf("skills[%d] = %+v, want name %q", i, s, wantName)
		}
	}
}
