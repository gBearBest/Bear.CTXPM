package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestExtractGitTreePathDirFileExecutableAndSymlink(t *testing.T) {
	ctx := context.Background()
	upstream := t.TempDir()
	initGitRepoForTest(t, upstream)

	skillDir := filepath.Join(upstream, "skills", "foo")
	if err := os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "guide.md"), []byte("Guide content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(skillDir, "scripts", "run.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("SKILL.md", filepath.Join(skillDir, "README.md")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(upstream, ".gitattributes"), []byte("skills/foo/guide.md export-ignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(upstream, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upstream, "rules", "style.md"), []byte("# Style\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-C", upstream, "add", "."}, {"-C", upstream, "commit", "-m", "add resources"}} {
		if _, err := runGit(ctx, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := runGit(ctx, "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commit = strings.TrimSpace(commit)

	// Directory resource extraction (including export-ignore file, executable script, and safe symlink).
	dirDest := t.TempDir()
	if err := extractGitTreePath(ctx, upstream, commit, "skills/foo", dirDest); err != nil {
		t.Fatalf("extract directory failed: %v", err)
	}
	for name, want := range map[string]string{
		"SKILL.md": "# Foo\n",
		"guide.md": "Guide content\n",
	} {
		got, err := os.ReadFile(filepath.Join(dirDest, "skills", "foo", name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	scriptInfo, err := os.Stat(filepath.Join(dirDest, "skills", "foo", "scripts", "run.sh"))
	if err != nil {
		t.Fatalf("stat run.sh: %v", err)
	}
	if runtime.GOOS != "windows" {
		if scriptInfo.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected executable bit preserved on run.sh, got mode %v", scriptInfo.Mode())
		}
		linkTarget, err := os.Readlink(filepath.Join(dirDest, "skills", "foo", "README.md"))
		if err != nil || linkTarget != "SKILL.md" {
			t.Fatalf("README.md symlink = %q, %v; want SKILL.md", linkTarget, err)
		}
	}

	// Single-file resource extraction.
	fileDest := t.TempDir()
	if err := extractGitTreePath(ctx, upstream, commit, "rules/style.md", fileDest); err != nil {
		t.Fatalf("extract single file failed: %v", err)
	}
	gotRule, err := os.ReadFile(filepath.Join(fileDest, "rules", "style.md"))
	if err != nil || string(gotRule) != "# Style\n" {
		t.Fatalf("style.md = %q, %v", gotRule, err)
	}
}

func TestExtractGitBatchBlobsRejectsPathTraversalAndEscapingSymlink(t *testing.T) {
	t.Run("dotdot path traversal", func(t *testing.T) {
		oid := "1111111111111111111111111111111111111111"
		stream := fmt.Sprintf("%s blob 4\nevil\n", oid)
		entries := []gitTreeEntry{{mode: "100644", oid: oid, path: "../escape.txt"}}
		if err := extractGitBatchBlobs(strings.NewReader(stream), entries, t.TempDir()); err == nil {
			t.Fatal("expected path traversal error, got nil")
		}
	})

	t.Run("escaping symlink", func(t *testing.T) {
		oid := "2222222222222222222222222222222222222222"
		target := "../../../../etc/passwd"
		stream := fmt.Sprintf("%s blob %d\n%s\n", oid, len(target), target)
		entries := []gitTreeEntry{{mode: "120000", oid: oid, path: "skills/foo/link"}}
		if err := extractGitBatchBlobs(strings.NewReader(stream), entries, t.TempDir()); err == nil {
			t.Fatal("expected escaping symlink error, got nil")
		}
	})
}

func TestInstallBatchesAndParallelizesMultipleGitRepos(t *testing.T) {
	ctx := context.Background()
	makeRepo := func(repoIdx, skillCount int) (string, string) {
		work := t.TempDir()
		initGitRepoForTest(t, work)
		for s := 0; s < skillCount; s++ {
			dir := filepath.Join(work, "skills", fmt.Sprintf("r%d-s%d", repoIdx, s))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(fmt.Sprintf("# Repo %d Skill %d\n", repoIdx, s)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, args := range [][]string{{"-C", work, "add", "."}, {"-C", work, "commit", "-m", "init"}} {
			if _, err := runGit(ctx, args...); err != nil {
				t.Fatal(err)
			}
		}
		commit, err := runGit(ctx, "-C", work, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		bare := filepath.Join(t.TempDir(), fmt.Sprintf("repo-%d.git", repoIdx))
		if _, err := runGit(ctx, "clone", "--bare", "--quiet", work, bare); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, "-C", bare, "config", "uploadpack.allowFilter", "true"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, "-C", bare, "config", "uploadpack.allowAnySHA1InWant", "true"); err != nil {
			t.Fatal(err)
		}
		return "file://" + bare, strings.TrimSpace(commit)
	}

	var deps []manifest.Resource
	for r := 0; r < 3; r++ {
		url, commit := makeRepo(r, 4)
		for s := 0; s < 4; s++ {
			name := fmt.Sprintf("r%d-s%d", r, s)
			deps = append(deps, manifest.Resource{
				Name:   name,
				Type:   "skill",
				Layout: manifest.LayoutDir,
				Path:   ".ctxpm/dependencies/skills/" + name,
				Entry:  "SKILL.md",
				Source: &manifest.Source{
					Type:  "git",
					URL:   url,
					Path:  "skills/" + name,
					Entry: "SKILL.md",
				},
				Version: commit,
			})
		}
	}

	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "multi-repo"},
		Agents:       []string{"generic"},
		Dependencies: deps,
	})

	result, err := New(root).Install(ctx, InstallOptions{Force: true})
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if len(result.Actions) != len(deps) {
		t.Fatalf("expected %d actions, got %d: %+v", len(deps), len(result.Actions), result.Actions)
	}
	for i, dep := range deps {
		if result.Actions[i].Name != dep.Name || result.Actions[i].Status != "installed" {
			t.Fatalf("action[%d] = %+v, want %s installed", i, result.Actions[i], dep.Name)
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dep.Path), "SKILL.md"))
		if err != nil || !strings.Contains(string(data), "# Repo") {
			t.Fatalf("missing installed file for %s: %q, %v", dep.Name, data, err)
		}
	}
}
