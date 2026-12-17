package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func runSkillDiscoveryGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func createSkillGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repoDir := t.TempDir()
	runSkillDiscoveryGit(t, repoDir, "init")
	runSkillDiscoveryGit(t, repoDir, "config", "user.email", "test@example.com")
	runSkillDiscoveryGit(t, repoDir, "config", "user.name", "Test User")
	for rel, content := range files {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runSkillDiscoveryGit(t, repoDir, "add", ".")
	runSkillDiscoveryGit(t, repoDir, "commit", "-m", "initial skills")
	return repoDir
}

func initTestProject(t *testing.T, schemaVersion string) (*App, string) {
	t.Helper()
	root := t.TempDir()
	if schemaVersion == manifest.GroupedManifestVersion {
		content := "version: \"2.0\"\nproject:\n  name: demo\nagents:\n  - generic\ndependencies: []\npackages: []\n"
		if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		if _, err := manifest.Save(root, &manifest.Manifest{
			Version: manifest.CurrentManifestVersion,
			Project: manifest.Project{Name: "demo"},
			Agents:  []string{"generic"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	return New(root), root
}

func TestAddAutoDiscoversSingleSkillInGitRepo(t *testing.T) {
	repoDir := createSkillGitRepo(t, map[string]string{
		"skills/reviewer/SKILL.md":  "---\nname: code-reviewer\ndescription: Reviews code\n---\n# Reviewer\n",
		"skills/reviewer/helper.md": "# Helper\n",
	})
	app, root := initTestProject(t, manifest.CurrentManifestVersion)

	result, err := app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Type:      "skill",
	})
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if result.Resource.Name != "code-reviewer" {
		t.Fatalf("Name = %q, want code-reviewer", result.Resource.Name)
	}
	if result.Resource.Source.Path != "skills/reviewer" {
		t.Fatalf("Source.Path = %q, want skills/reviewer", result.Resource.Source.Path)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm", "dependencies", "skills", "code-reviewer", "SKILL.md")); err != nil {
		t.Fatalf("expected installed SKILL.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm", "dependencies", "skills", "code-reviewer", "helper.md")); err != nil {
		t.Fatalf("expected installed helper.md: %v", err)
	}
}

func TestAddAutoDiscoversRootLevelSkill(t *testing.T) {
	repoDir := createSkillGitRepo(t, map[string]string{
		"SKILL.md":        "---\nname: root-wizard\n---\n# Root Wizard\n",
		"notes/guide.md":  "# Guide\n",
	})
	app, root := initTestProject(t, manifest.CurrentManifestVersion)

	result, err := app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Type:      "skill",
	})
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if result.Resource.Name != "root-wizard" {
		t.Fatalf("Name = %q, want root-wizard", result.Resource.Name)
	}
	if result.Resource.Source.Path != "." {
		t.Fatalf("Source.Path = %q, want .", result.Resource.Source.Path)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm", "dependencies", "skills", "root-wizard", "SKILL.md")); err != nil {
		t.Fatalf("expected installed root SKILL.md: %v", err)
	}
	m, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("manifest.Validate() error = %v", err)
	}
}

func TestAddMultiSkillRepoSelectionAndListing(t *testing.T) {
	repoDir := createSkillGitRepo(t, map[string]string{
		"skills/alpha/SKILL.md":          "# Alpha\n",
		"skills/.curated/beta/SKILL.md":  "# Beta\n",
		"skills/gamma/SKILL.md":          "---\nname: gamma-pro\n---\n# Gamma\n",
		"node_modules/ignored/SKILL.md":  "# Ignored\n",
	})
	app, root := initTestProject(t, manifest.GroupedManifestVersion)

	// Without --skill, returns an error listing all discovered skills (excluding node_modules).
	_, err := app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Type:      "skill",
	})
	if err == nil {
		t.Fatal("expected error when multiple skills exist and --skill is omitted")
	}
	for _, want := range []string{"multiple skills found", "alpha (skills/alpha)", "beta (skills/.curated/beta)", "gamma-pro (skills/gamma)"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want substring %q", err.Error(), want)
		}
	}
	if strings.Contains(err.Error(), "node_modules") {
		t.Fatalf("error should not include node_modules: %q", err.Error())
	}

	// Select curated skill by name without explicitly passing Type (defaults to skill).
	resBeta, err := app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Skill:     "beta",
	})
	if err != nil {
		t.Fatalf("Add(--skill beta) error = %v", err)
	}
	if resBeta.Resource.Source.Path != "skills/.curated/beta" {
		t.Fatalf("Source.Path = %q, want skills/.curated/beta", resBeta.Resource.Source.Path)
	}

	// Select skill by frontmatter name.
	resGamma, err := app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Skill:     "gamma-pro",
	})
	if err != nil {
		t.Fatalf("Add(--skill gamma-pro) error = %v", err)
	}
	if resGamma.Resource.Name != "gamma-pro" || resGamma.Resource.Source.Path != "skills/gamma" {
		t.Fatalf("resGamma = %+v", resGamma.Resource)
	}

	// Unknown skill returns helpful listing.
	_, err = app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Skill:     "nonexistent",
	})
	if err == nil || !strings.Contains(err.Error(), `skill "nonexistent" not found`) || !strings.Contains(err.Error(), "alpha (skills/alpha)") {
		t.Fatalf("unexpected error for unknown skill: %v", err)
	}

	// Verify Schema 2.0 manifest remains valid after adding discovered skills.
	m, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if len(m.Dependencies) != 2 {
		t.Fatalf("len(Dependencies) = %d, want 2", len(m.Dependencies))
	}
}

func TestAddGitRepoWithNoSkillsReturnsClearError(t *testing.T) {
	repoDir := createSkillGitRepo(t, map[string]string{
		"README.md": "# No skills here\n",
	})
	app, _ := initTestProject(t, manifest.CurrentManifestVersion)

	_, err := app.Add(context.Background(), AddOptions{
		SourceURL: repoDir,
		Type:      "skill",
	})
	if err == nil || !strings.Contains(err.Error(), "no SKILL.md found") {
		t.Fatalf("Add() error = %v, want 'no SKILL.md found'", err)
	}
}
