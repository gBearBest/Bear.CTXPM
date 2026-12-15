package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestManifestMigrateEnrollsAllUnpinsRelocatesAndSyncsDisk(t *testing.T) {
	root := t.TempDir()
	pinSHA := strings.Repeat("a", 40)

	// Create locally installed dependency and package at non-standard paths.
	oldDepPath := filepath.Join(root, ".ctxpm/dependencies/skills/legacy-reviewer")
	if err := os.MkdirAll(oldDepPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDepPath, "SKILL.md"), []byte("# reviewer\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldPkgPath := filepath.Join(root, ".ctxpm/packages/skills/custom-pkg-dir")
	if err := os.MkdirAll(oldPkgPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldPkgPath, "SKILL.md"), []byte("# local pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create an old compatibility symlink pointing to the old path to verify pruning.
	oldLink := filepath.Join(root, ".agents/skills/legacy-reviewer")
	if err := os.MkdirAll(filepath.Dir(oldLink), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.ctxpm/dependencies/skills/legacy-reviewer", oldLink); err != nil {
		t.Fatal(err)
	}

	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "migrate-full"},
		Agents:  []string{"codex"},
		Dependencies: []manifest.Resource{{
			Name:    "reviewer",
			Type:    "skill",
			Layout:  manifest.LayoutDir,
			Path:    ".ctxpm/dependencies/skills/legacy-reviewer",
			Entry:   "SKILL.md",
			Version: pinSHA,
			Source: &manifest.Source{
				Type:  "git",
				URL:   "https://unreachable.invalid/repo.git",
				Path:  "skills/reviewer",
				Ref:   "main",
				Entry: "SKILL.md",
			},
		}},
		Packages: []manifest.Resource{{
			Name:    "local-skill",
			Type:    "skill",
			Layout:  manifest.LayoutDir,
			Path:    ".ctxpm/packages/skills/custom-pkg-dir",
			Entry:   "SKILL.md",
			Version: "legacy-version",
		}},
	})

	app := New(root)
	before := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))

	// Dry-run must preview everything without writing any files.
	preview, err := app.MigrateManifest(context.Background(), ManifestMigrationOptions{To: "2.0", DryRun: true})
	if err != nil {
		t.Fatalf("MigrateManifest(dry-run) error = %v", err)
	}
	if preview.Status != "dry_run" || !preview.AgentsMigrated || len(preview.Unpinned) != 1 || len(preview.Relocations) != 2 {
		t.Fatalf("dry-run result = %+v", preview)
	}
	if readFileForTest(t, filepath.Join(root, "ctxpm.yaml")) != before {
		t.Fatal("dry-run modified ctxpm.yaml")
	}
	if _, err := os.Stat(oldDepPath); err != nil {
		t.Fatal("dry-run moved dependency")
	}
	if _, err := os.Stat(oldPkgPath); err != nil {
		t.Fatal("dry-run moved package")
	}

	// Apply migration.
	result, err := app.MigrateManifest(context.Background(), ManifestMigrationOptions{To: "2.0"})
	if err != nil {
		t.Fatalf("MigrateManifest() error = %v", err)
	}
	if result.Status != "migrated" || !result.DiskSynced || !result.AgentsMigrated || len(result.Unpinned) != 1 || len(result.Relocations) != 2 {
		t.Fatalf("MigrateManifest() result = %+v", result)
	}

	// Verify manifest: schema 2.0, omitted agents, omitted version, derived paths.
	raw := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))
	if strings.Contains(raw, "\nagents:") || strings.Contains(raw, pinSHA) {
		t.Fatalf("migrated ctxpm.yaml should omit agents and pinned version:\n%s", raw)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Version != manifest.GroupedManifestVersion || len(loaded.Agents) != 0 {
		t.Fatalf("loaded manifest = version=%q agents=%v", loaded.Version, loaded.Agents)
	}
	if loaded.Dependencies[0].Path != ".ctxpm/dependencies/skills/reviewer" || loaded.Dependencies[0].Version != "" {
		t.Fatalf("migrated dep = %+v", loaded.Dependencies[0])
	}
	if loaded.Packages[0].Path != ".ctxpm/packages/skills/local-skill" || loaded.Packages[0].Version != "" {
		t.Fatalf("migrated pkg = %+v", loaded.Packages[0])
	}

	// Verify files relocated and old paths gone.
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/skills/reviewer/SKILL.md")); got != "# reviewer\n" {
		t.Fatalf("relocated dep content = %q", got)
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/packages/skills/local-skill/SKILL.md")); got != "# local pkg\n" {
		t.Fatalf("relocated pkg content = %q", got)
	}
	if _, err := os.Lstat(oldDepPath); !os.IsNotExist(err) {
		t.Fatalf("old dep path still exists")
	}
	if _, err := os.Lstat(oldPkgPath); !os.IsNotExist(err) {
		t.Fatalf("old pkg path still exists")
	}
	if _, err := os.Lstat(oldLink); !os.IsNotExist(err) {
		t.Fatalf("stale old compatibility link was not pruned")
	}

	// Verify installed.json was seeded with the previously pinned concrete version.
	state := loadInstallState(root)
	if state.Dependencies["reviewer"].Version != pinSHA {
		t.Fatalf("seeded installed.json version = %q, want %q", state.Dependencies["reviewer"].Version, pinSHA)
	}

	// Verify disk sync: all root entrypoints and compatibility links across all agents.
	for _, ep := range []string{"AGENTS.md", "CLAUDE.md", "ANTIGRAVITY.md", "GEMINI.md"} {
		if target, err := os.Readlink(filepath.Join(root, ep)); err != nil || target != ".ctxpm/AGENTS.md" {
			t.Fatalf("entrypoint %s -> %q (err=%v)", ep, target, err)
		}
	}
	for _, prefix := range []string{".agents", ".claude", ".antigravity", ".gemini", ".cursor", ".windsurf", ".kiro", ".opencode", ".grok"} {
		if _, err := os.Readlink(filepath.Join(root, prefix, "skills", "reviewer")); err != nil {
			t.Fatalf("missing compat link for %s/skills/reviewer: %v", prefix, err)
		}
		if _, err := os.Readlink(filepath.Join(root, prefix, "skills", "local-skill")); err != nil {
			t.Fatalf("missing compat link for %s/skills/local-skill: %v", prefix, err)
		}
	}

	validation, err := app.Validate()
	if err != nil || !validation.OK {
		t.Fatalf("Validate() after migration = %+v (err=%v)", validation, err)
	}

	// Re-running migration should report up_to_date.
	again, err := app.MigrateManifest(context.Background(), ManifestMigrationOptions{To: "2.0"})
	if err != nil || again.Status != "up_to_date" {
		t.Fatalf("second MigrateManifest() = %+v (err=%v)", again, err)
	}
}

func TestManifestMigrateNormalizesExistingV2Manifest(t *testing.T) {
	root := t.TempDir()
	pinSHA := strings.Repeat("b", 40)
	depDir := filepath.Join(root, ".ctxpm/dependencies/skills/reviewer")
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "SKILL.md"), []byte("# reviewer\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	raw := `version: "2.0"
project:
  name: v2-norm
agents:
  - codex
dependencies:
  - source:
      type: git
      url: https://unreachable.invalid/repo.git
      ref: main
    type: skill
    path: skills/{name}
    resources:
      - name: reviewer
        version: ` + pinSHA + `
packages: []
`
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	app := New(root)
	res, err := app.MigrateManifest(context.Background(), ManifestMigrationOptions{To: "2.0"})
	if err != nil {
		t.Fatalf("MigrateManifest() error = %v", err)
	}
	if res.Status != "migrated" || !res.AgentsMigrated || len(res.Unpinned) != 1 || !res.DiskSynced {
		t.Fatalf("MigrateManifest() = %+v", res)
	}
	if state := loadInstallState(root); state.Dependencies["reviewer"].Version != pinSHA {
		t.Fatalf("installed.json version = %q, want %q", state.Dependencies["reviewer"].Version, pinSHA)
	}
	if target, err := os.Readlink(filepath.Join(root, "ANTIGRAVITY.md")); err != nil || target != ".ctxpm/AGENTS.md" {
		t.Fatalf("ANTIGRAVITY.md -> %q (err=%v)", target, err)
	}
}

func TestManifestMigratePreflightRejectsRelocationDestinationCollision(t *testing.T) {
	root := t.TempDir()
	oldPkg := filepath.Join(root, ".ctxpm/packages/skills/old-dir")
	existingDst := filepath.Join(root, ".ctxpm/packages/skills/my-skill")
	for _, dir := range []string{oldPkg, existingDst} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# "+filepath.Base(dir)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "collision"},
		Agents:  []string{"generic"},
		Packages: []manifest.Resource{{
			Name:   "my-skill",
			Type:   "skill",
			Layout: manifest.LayoutDir,
			Path:   ".ctxpm/packages/skills/old-dir",
			Entry:  "SKILL.md",
		}},
	})

	before := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))
	_, err := New(root).MigrateManifest(context.Background(), ManifestMigrationOptions{To: "2.0"})
	if err == nil || !strings.Contains(err.Error(), "destination already exists") {
		t.Fatalf("expected destination collision error, got %v", err)
	}
	if readFileForTest(t, filepath.Join(root, "ctxpm.yaml")) != before {
		t.Fatal("failed migration modified ctxpm.yaml")
	}
	if got := readFileForTest(t, filepath.Join(oldPkg, "SKILL.md")); got != "# old-dir\n" {
		t.Fatalf("source was modified: %q", got)
	}
}
