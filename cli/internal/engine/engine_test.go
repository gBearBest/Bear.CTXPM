package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"gopkg.in/yaml.v3"
)

func TestInstallRepairsPackageCompatibility(t *testing.T) {
	root := t.TempDir()
	packagePath := ".ctxpm/packages/skills/ctxpm-release"
	compatPath := ".agents/skills/ctxpm-release"
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(packagePath)), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(packagePath), "SKILL.md"), []byte("# release\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Packages: []manifest.Resource{
			{
				Name:          "ctxpm-release",
				Type:          "skill",
				Path:          packagePath,
				Compatibility: []string{compatPath},
			},
		},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "ctxpm-release"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 1 {
		t.Fatalf("Install() actions = %d, want 1", len(result.Actions))
	}
	if result.Actions[0].Kind != "package" || result.Actions[0].Status != "linked" {
		t.Fatalf("Install() action = %+v", result.Actions[0])
	}

	linkPath := filepath.Join(root, filepath.FromSlash(compatPath))
	target, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../../.ctxpm/packages/skills/ctxpm-release" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestInstallRepairsDependencyCompatibilityWithoutSource(t *testing.T) {
	root := t.TempDir()
	dependencyPath := ".ctxpm/dependencies/rules/shared-rule.md"
	compatPath := ".agents/rules/shared-rule.md"
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm/dependencies/rules"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(dependencyPath)), []byte("shared\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(`version: 1.0
project:
  name: sample
agents:
  - generic
dependencies:
  - name: shared-rule
    type: rule
    layout: file
    path: .ctxpm/dependencies/rules/shared-rule.md
    entry: shared-rule.md
    compatibility:
      - .agents/rules/shared-rule.md
packages: []
`), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "shared-rule"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 1 {
		t.Fatalf("Install() actions = %d, want 1", len(result.Actions))
	}
	if result.Actions[0].Kind != "dependency" || result.Actions[0].Status != "linked" {
		t.Fatalf("Install() action = %+v", result.Actions[0])
	}

	linkPath := filepath.Join(root, filepath.FromSlash(compatPath))
	target, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../../.ctxpm/dependencies/rules/shared-rule.md" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestInstallUpdatesGitignoreForCompatibilityDirectories(t *testing.T) {
	root := t.TempDir()
	packagePath := ".ctxpm/packages/rules/project-review.md"
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm/packages/rules"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(packagePath)), []byte("project review\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Packages: []manifest.Resource{
			{
				Name:          "project-review",
				Type:          "rule",
				Layout:        manifest.LayoutFile,
				Path:          packagePath,
				Entry:         "project-review.md",
				Compatibility: []string{".agents/rules/project-review.md"},
			},
		},
	})

	app := New(root)
	if _, err := app.Install(context.Background(), InstallOptions{Only: "project-review"}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	gitignore := readFileForTest(t, filepath.Join(root, ".gitignore"))
	for _, rule := range []string{".ctxpm/dependencies/", ".ctxpm/state/", ".agents/rules/"} {
		if !strings.Contains(gitignore, rule+"\n") {
			t.Fatalf(".gitignore missing %q:\n%s", rule, gitignore)
		}
	}
}

func TestInstallIndexesCanonicalPackageFromCtxpmDirectory(t *testing.T) {
	root := t.TempDir()
	packageRoot := filepath.Join(root, ".ctxpm", "packages", "skills", "ctxpm-release")
	if err := os.MkdirAll(packageRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(packageRoot, "SKILL.md"), []byte("# release\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "ctxpm-release"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 1 {
		t.Fatalf("Install() actions = %d, want 1", len(result.Actions))
	}
	if result.Actions[0].Kind != "package" || result.Actions[0].Status != "linked" {
		t.Fatalf("Install() action = %+v", result.Actions[0])
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	found := false
	for _, pkg := range loaded.Packages {
		if pkg.Name != "ctxpm-release" {
			continue
		}
		found = true
		if pkg.Path != ".ctxpm/packages/skills/ctxpm-release" {
			t.Fatalf("package path = %q", pkg.Path)
		}
		break
	}
	if !found {
		t.Fatalf("packages = %+v", loaded.Packages)
	}
	target, err := os.Readlink(filepath.Join(root, ".agents", "skills", "ctxpm-release"))
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../../.ctxpm/packages/skills/ctxpm-release" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestInstallIgnoresUnmanagedDependencyInCtxpmDirectory(t *testing.T) {
	root := t.TempDir()
	dependencyRoot := filepath.Join(root, ".ctxpm", "dependencies", "rules")
	if err := os.MkdirAll(dependencyRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dependencyRoot, "shared-rule.md"), []byte("shared rule\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "shared-rule"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 0 {
		t.Fatalf("Install() actions = %+v, want 0 for unmanaged dependency", result.Actions)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if len(loaded.Dependencies) != 0 {
		t.Fatalf("dependencies = %+v, want empty", loaded.Dependencies)
	}
}

func TestInitCreatesV2Manifest(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	result, err := app.Init(InitOptions{Agent: "generic", CurrentVersion: "v1.2.3+abcdef"})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if result.Agent != "generic" || result.EntrypointFile != "AGENTS.md" {
		t.Fatalf("Init() result = %+v", result)
	}
	if result.LocalCLIStatus == "" {
		t.Fatalf("LocalCLIStatus = empty")
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Version != manifest.CurrentManifestVersion {
		t.Fatalf("manifest version = %s, want %s", loaded.Version, manifest.CurrentManifestVersion)
	}
	raw := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))
	if !strings.HasPrefix(raw, "version: 2.0\n") {
		t.Fatalf("ctxpm.yaml should start with version: 2.0:\n%s", raw)
	}
	if !strings.Contains(raw, "resources:\n") || !strings.Contains(raw, "name: ctxpm") {
		t.Fatalf("ctxpm.yaml should use grouped resources structure for ctxpm:\n%s", raw)
	}
	if len(loaded.Dependencies) != 1 {
		t.Fatalf("dependencies = %d, want 1", len(loaded.Dependencies))
	}
	ctxpm := loaded.Dependencies[0]
	if ctxpm.Name != "ctxpm" || ctxpm.Layout != manifest.LayoutDir || ctxpm.Entry != "SKILL.md" {
		t.Fatalf("ctxpm dependency = %+v", ctxpm)
	}
	if ctxpm.Version != "" || ctxpm.EffectiveVersion() != manifest.DefaultDependencyVersion {
		t.Fatalf("ctxpm release version = %q (effective %q), want omitted/latest", ctxpm.Version, ctxpm.EffectiveVersion())
	}
	if ctxpm.Source == nil || ctxpm.Source.Path != "resources/skills/ctxpm" || ctxpm.Source.Ref != "latest" || ctxpm.Source.Entry != "SKILL.md" {
		t.Fatalf("ctxpm source = %+v", ctxpm.Source)
	}
	if got := readFileForTest(t, filepath.Join(root, "AGENTS.md")); got != manifest.ManagedEntrypoint() {
		t.Fatalf("AGENTS.md mismatch\n--- got ---\n%s\n--- want ---\n%s", got, manifest.ManagedEntrypoint())
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/skills/ctxpm/SKILL.md")); got != readRepoFileForTest(t, "../../../resources/skills/ctxpm/SKILL.md") {
		t.Fatalf("installed ctxpm skill mismatch with resources/skills/ctxpm/SKILL.md")
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md")); got != readRepoFileForTest(t, "../../../resources/skills/ctxpm/ctxpm-yaml.md") {
		t.Fatalf("installed ctxpm-yaml mismatch with resources/skills/ctxpm/ctxpm-yaml.md")
	}
	for _, relative := range []string{
		".ctxpm/dependencies/skills/ctxpm/SKILL.md",
		".ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md",
		".ctxpm/dependencies/skills/ctxpm/cli/ctxpm",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("expected %s to exist: %v", relative, err)
		}
	}
	target, err := os.Readlink(filepath.Join(root, ".agents/skills/ctxpm"))
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../../.ctxpm/dependencies/skills/ctxpm" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestInitEnablesGitHooksByDefault(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	result, err := New(root).Init(InitOptions{Agent: "generic", CurrentVersion: "v1.2.3"})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if result.GitHooksStatus != "enabled" {
		t.Fatalf("GitHooksStatus = %q, want enabled", result.GitHooksStatus)
	}
	status, err := New(root).HooksStatus(context.Background())
	if err != nil {
		t.Fatalf("HooksStatus() error = %v", err)
	}
	if !status.Enabled {
		t.Fatalf("hooks status = %+v, want enabled", status)
	}
}

func TestInitUpdatesGitignoreForExistingCompatibilityPaths(t *testing.T) {
	root := t.TempDir()
	packagePath := ".ctxpm/packages/rules/project-review.md"
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm/packages/rules"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(packagePath)), []byte("project review\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Packages: []manifest.Resource{
			{
				Name:          "project-review",
				Type:          "rule",
				Layout:        manifest.LayoutFile,
				Path:          packagePath,
				Entry:         "project-review.md",
				Compatibility: []string{".agents/rules/project-review.md"},
			},
		},
	})

	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	gitignore := readFileForTest(t, filepath.Join(root, ".gitignore"))
	for _, rule := range []string{".ctxpm/dependencies/", ".ctxpm/state/", ".agents/rules/"} {
		if !strings.Contains(gitignore, rule+"\n") {
			t.Fatalf(".gitignore missing %q:\n%s", rule, gitignore)
		}
	}
}

func TestInitDefaultsToAllAgentsWhenAgentOmitted(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	result, err := app.Init(InitOptions{})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if result.Agent != manifest.AllAgentsProfile || result.EntrypointFile != "AGENTS.md" {
		t.Fatalf("Init() result = %+v", result)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if len(loaded.Agents) != 0 || !manifest.IsAllAgents(loaded.Agents) {
		t.Fatalf("loaded.Agents = %v, want omitted (all)", loaded.Agents)
	}
}

func TestInitMigratesExistingClaudeEntrypointWhenAgentOmitted(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	app := New(root)
	result, err := app.Init(InitOptions{})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if result.Agent != manifest.AllAgentsProfile || result.EntrypointFile != "AGENTS.md" {
		t.Fatalf("Init() result = %+v", result)
	}
	if got := readFileForTest(t, filepath.Join(root, "AGENTS.md")); got != "hello\n\n"+manifest.ManagedEntrypoint()+"\n" {
		t.Fatalf("AGENTS.md mismatch\n--- got ---\n%s", got)
	}
	if target, err := os.Readlink(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("Readlink() error = %v", err)
	} else if target != ".ctxpm/AGENTS.md" {
		t.Fatalf("CLAUDE.md symlink target = %q", target)
	}
}

func TestInitGuidesMergeWhenMultipleLegacyEntrypointsExist(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"CLAUDE.md", "ANTIGRAVITY.md"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
	}

	app := New(root)
	_, err := app.Init(InitOptions{})
	if err == nil || !strings.Contains(err.Error(), "merge any unique instructions into .ctxpm/AGENTS.md") {
		t.Fatalf("Init() error = %v, want merge guidance", err)
	}
}

func TestBundledCtxpmAssetsStayInSyncWithResources(t *testing.T) {
	root := filepath.Clean("../../../resources/skills/ctxpm")
	seen := map[string]bool{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if relative == "cli/ctxpm" || relative == "cli/ctxpm.exe" {
			return nil
		}
		file, ok := bundledCtxpmSkillFiles[relative]
		if !ok {
			t.Errorf("resource file %s is not embedded", relative)
			return nil
		}
		if file.Content != readRepoFileForTest(t, filepath.Join(root, relative)) {
			t.Errorf("embedded resource %s does not match its source", relative)
		}
		if file.Mode.Perm() != info.Mode().Perm() {
			t.Errorf("embedded resource %s mode = %v, want %v", relative, file.Mode.Perm(), info.Mode().Perm())
		}
		seen[relative] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != len(bundledCtxpmSkillFiles) {
		t.Fatalf("embedded files = %d, resource files = %d", len(bundledCtxpmSkillFiles), len(seen))
	}
}

func TestBundledCtxpmSkillHasValidFrontmatter(t *testing.T) {
	file, ok := bundledCtxpmSkillFiles["SKILL.md"]
	if !ok {
		t.Fatal("bundled SKILL.md is missing")
	}
	content := strings.ReplaceAll(file.Content, "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		t.Fatalf("bundled SKILL.md must start with YAML frontmatter delimiter '---'")
	}
	rest := content[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		t.Fatalf("bundled SKILL.md is missing closing YAML frontmatter delimiter '---'")
	}
	var fm struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(rest[:end]), &fm); err != nil {
		t.Fatalf("yaml.Unmarshal(SKILL.md frontmatter) error = %v", err)
	}
	if strings.TrimSpace(fm.Name) != "ctxpm" {
		t.Fatalf("SKILL.md frontmatter name = %q, want %q", fm.Name, "ctxpm")
	}
	if strings.TrimSpace(fm.Description) == "" {
		t.Fatal("SKILL.md frontmatter description must not be empty")
	}
}

func TestInitReplacesManagedBlockOnly(t *testing.T) {
	root := t.TempDir()
	entrypoint := filepath.Join(root, "AGENTS.md")
	original := "Intro\n\n<!-- ctxpm:begin agent=generic -->\noutdated\n<!-- ctxpm:end -->\n\nFooter\n"
	if err := os.WriteFile(entrypoint, []byte(original), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	got := readFileForTest(t, entrypoint)
	want := "Intro\n\n" + manifest.ManagedEntrypoint() + "\n\nFooter\n"
	if got != want {
		t.Fatalf("entrypoint mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestInitReportsDamagedManagedBlockWithoutForce(t *testing.T) {
	root := t.TempDir()
	// Write damaged block at root; seedCanonicalEntrypoint will move it to .ctxpm/AGENTS.md.
	setupPath := filepath.Join(root, "AGENTS.md")
	original := "Intro\n\n<!-- ctxpm:begin agent=generic -->\noutdated\n"
	if err := os.WriteFile(setupPath, []byte(original), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	_, err := app.Init(InitOptions{Agent: "generic"})
	if err == nil {
		t.Fatal("Init() error = nil, want damaged block error")
	}
	if !strings.Contains(err.Error(), "managed ctxpm block is damaged") {
		t.Fatalf("Init() error = %v", err)
	}
	// File was moved to .ctxpm/AGENTS.md by seedCanonicalEntrypoint; content must be unchanged.
	movedPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
	if got := readFileForTest(t, movedPath); got != original {
		t.Fatalf("damaged entrypoint should remain unchanged\n--- got ---\n%s\n--- want ---\n%s", got, original)
	}
}

func TestInitForceRepairsDamagedManagedBlock(t *testing.T) {
	root := t.TempDir()
	entrypoint := filepath.Join(root, "AGENTS.md")
	if err := os.WriteFile(entrypoint, []byte("Intro\n\n<!-- ctxpm:begin agent=generic -->\noutdated\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic", Force: true}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	got := readFileForTest(t, entrypoint)
	want := "Intro\n\n" + manifest.ManagedEntrypoint() + "\n"
	if got != want {
		t.Fatalf("entrypoint mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestInitRepairsExistingManifestWithoutForce(t *testing.T) {
	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"generic": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Version != manifest.CurrentManifestVersion {
		t.Fatalf("manifest version = %s", loaded.Version)
	}
	if loaded.Project.Name != "sample" {
		t.Fatalf("project.name = %q", loaded.Project.Name)
	}
	if len(loaded.Dependencies) != 1 || loaded.Dependencies[0].Name != "ctxpm" {
		t.Fatalf("dependencies = %+v", loaded.Dependencies)
	}
	for _, relative := range []string{
		"AGENTS.md",
		".ctxpm/dependencies/skills/ctxpm/SKILL.md",
		".ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md",
		".ctxpm/dependencies/skills/ctxpm/cli/ctxpm",
		".agents/skills/ctxpm",
	} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("expected %s to exist: %v", relative, err)
		}
	}
}

func TestInitForceSyncsAgentsAndCompatibility(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if _, err := app.Init(InitOptions{Agent: "claude-code", Force: true}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if !hasString(loaded.Agents, "generic") || !hasString(loaded.Agents, "claude-code") {
		t.Fatalf("agents = %v", loaded.Agents)
	}
	for _, relative := range []string{".agents/skills/ctxpm", ".claude/skills/ctxpm", "AGENTS.md", "CLAUDE.md"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("expected %s to exist: %v", relative, err)
		}
	}
	if target, err := os.Readlink(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("Readlink() error = %v", err)
	} else if target != ".ctxpm/AGENTS.md" {
		t.Fatalf("CLAUDE.md symlink target = %q", target)
	}
}

func TestDetectAgentEnrollmentResolvesAlias(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "claude-code"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	canonicalResult, err := app.Detect(DetectOptions{Agent: "claude-code"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	canonical := canonicalResult.AgentEnrollment
	if canonical == nil {
		t.Fatalf("expected AgentEnrollment to be set")
	}
	if canonical.Warning != "" {
		t.Fatalf("canonical enrollment Warning = %q, want empty", canonical.Warning)
	}

	variants := []string{"claude", "Claude", "CLAUDE-CODE", "Claude-Code"}
	for _, variant := range variants {
		t.Run(variant, func(t *testing.T) {
			result, err := app.Detect(DetectOptions{Agent: variant})
			if err != nil {
				t.Fatalf("Detect() error = %v", err)
			}
			got := result.AgentEnrollment
			if got == nil {
				t.Fatalf("expected AgentEnrollment to be set")
			}
			if !got.Enrolled || !got.EntrypointOK || !got.CompatibilityOK {
				t.Fatalf("enrollment for %q = %+v, want fully enrolled like canonical %+v", variant, got, canonical)
			}
			if got.Enrolled != canonical.Enrolled || got.EntrypointOK != canonical.EntrypointOK || got.CompatibilityOK != canonical.CompatibilityOK {
				t.Fatalf("enrollment for %q = %+v, does not match canonical enrollment %+v", variant, got, canonical)
			}
			if !got.Recognized {
				t.Fatalf("Recognized = false for %q, want true", variant)
			}
			if got.Warning == "" {
				t.Fatalf("expected enrollment for %q to carry a resolution warning", variant)
			}
		})
	}
}

func TestDetectAgentEnrollmentWarnsOnUnknownAgent(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	result, err := app.Detect(DetectOptions{Agent: "bogus"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	enrollment := result.AgentEnrollment
	if enrollment == nil {
		t.Fatalf("expected AgentEnrollment to be set")
	}
	if enrollment.Recognized {
		t.Fatalf("Recognized = true, want false for unknown agent")
	}
	if enrollment.Warning == "" {
		t.Fatalf("expected a warning for unrecognized agent")
	}
	if !strings.Contains(enrollment.Warning, "claude-code") {
		t.Fatalf("Warning = %q, want it to list known profiles", enrollment.Warning)
	}
}

func TestInitMigratesGeminiEntrypointWhenAgentOmitted(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "GEMINI.md"), []byte("gemini config\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	app := New(root)
	result, err := app.Init(InitOptions{})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if result.Agent != manifest.AllAgentsProfile || result.EntrypointFile != "AGENTS.md" {
		t.Fatalf("Init() result agent=%q entrypoint=%q", result.Agent, result.EntrypointFile)
	}
	if target, err := os.Readlink(filepath.Join(root, "GEMINI.md")); err != nil {
		t.Fatalf("Readlink(GEMINI.md) error = %v", err)
	} else if target != ".ctxpm/AGENTS.md" {
		t.Fatalf("GEMINI.md symlink target = %q, want .ctxpm/AGENTS.md", target)
	}
}

func TestInitCreatesCompatibilitySymlinksForNewAgents(t *testing.T) {
	tests := []struct {
		agent      string
		entrypoint string
		compatDir  string
	}{
		{agent: "gemini-cli", entrypoint: "GEMINI.md", compatDir: ".gemini"},
		{agent: "cursor", entrypoint: "AGENTS.md", compatDir: ".cursor"},
		{agent: "windsurf", entrypoint: "AGENTS.md", compatDir: ".windsurf"},
		{agent: "kiro", entrypoint: "AGENTS.md", compatDir: ".kiro"},
		{agent: "opencode", entrypoint: "AGENTS.md", compatDir: ".opencode"},
		{agent: "grok", entrypoint: "AGENTS.md", compatDir: ".grok"},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			root := t.TempDir()
			app := New(root)
			if _, err := app.Init(InitOptions{Agent: tt.agent}); err != nil {
				t.Fatalf("Init() error = %v", err)
			}
			loaded, _, err := manifest.Load(root)
			if err != nil {
				t.Fatalf("manifest.Load() error = %v", err)
			}
			if !hasString(loaded.Agents, tt.agent) {
				t.Fatalf("agents = %v, want to contain %q", loaded.Agents, tt.agent)
			}
			compatPath := filepath.Join(root, tt.compatDir, "skills", "ctxpm")
			if _, err := os.Lstat(compatPath); err != nil {
				t.Fatalf("expected %s/skills/ctxpm to exist: %v", tt.compatDir, err)
			}
			target, err := os.Readlink(compatPath)
			if err != nil {
				t.Fatalf("Readlink(%s/skills/ctxpm) error = %v", tt.compatDir, err)
			}
			if target != "../../.ctxpm/dependencies/skills/ctxpm" {
				t.Fatalf("compat symlink target = %q, want ../../.ctxpm/dependencies/skills/ctxpm", target)
			}
			if _, err := os.Lstat(filepath.Join(root, tt.entrypoint)); err != nil {
				t.Fatalf("expected %s to exist: %v", tt.entrypoint, err)
			}
		})
	}
}

func TestInitForceSyncsWithGeminiAndCursor(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic"}); err != nil {
		t.Fatalf("Init(generic) error = %v", err)
	}
	if _, err := app.Init(InitOptions{Agent: "gemini-cli", Force: true}); err != nil {
		t.Fatalf("Init(gemini-cli) error = %v", err)
	}
	if _, err := app.Init(InitOptions{Agent: "cursor", Force: true}); err != nil {
		t.Fatalf("Init(cursor) error = %v", err)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	for _, agent := range []string{"generic", "gemini-cli", "cursor"} {
		if !hasString(loaded.Agents, agent) {
			t.Fatalf("agents = %v, want to contain %q", loaded.Agents, agent)
		}
	}
	for _, relative := range []string{
		".agents/skills/ctxpm",
		".gemini/skills/ctxpm",
		".cursor/skills/ctxpm",
		"AGENTS.md",
		"GEMINI.md",
	} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("expected %s to exist: %v", relative, err)
		}
	}
	if target, err := os.Readlink(filepath.Join(root, "GEMINI.md")); err != nil {
		t.Fatalf("Readlink(GEMINI.md) error = %v", err)
	} else if target != ".ctxpm/AGENTS.md" {
		t.Fatalf("GEMINI.md symlink target = %q, want .ctxpm/AGENTS.md", target)
	}
}

func TestInitMigratesExistingSkillDirectoryIntoPackages(t *testing.T) {
	root := t.TempDir()
	skillRoot := filepath.Join(root, "skills", "reviewer")
	if err := os.MkdirAll(skillRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillRoot, "SKILL.md"), []byte("Use README.md in this project.\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	result, err := app.Init(InitOptions{Agent: "generic"})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if !hasString(result.PackagesCreated, "reviewer") {
		t.Fatalf("PackagesCreated = %v", result.PackagesCreated)
	}
	if !hasString(result.MigratedResources, "skills/reviewer") {
		t.Fatalf("MigratedResources = %v", result.MigratedResources)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	var pkg manifest.Resource
	found := false
	for _, candidate := range loaded.Packages {
		if candidate.Name == "reviewer" {
			pkg = candidate
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("packages = %+v", loaded.Packages)
	}
	if pkg.Path != ".ctxpm/packages/skills/reviewer" {
		t.Fatalf("package path = %q", pkg.Path)
	}
	// Verify compatibility symlinks exist on disk (derived: .agents/skills/reviewer,
	// and the original migration path: skills/reviewer).
	for _, compatPath := range []string{".agents/skills/reviewer", "skills/reviewer"} {
		if _, err := os.Lstat(filepath.Join(root, compatPath)); err != nil {
			t.Fatalf("compatibility symlink %q missing: %v", compatPath, err)
		}
	}
	target, err := os.Readlink(filepath.Join(root, "skills", "reviewer"))
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../.ctxpm/packages/skills/reviewer" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestInitRegistersExistingCanonicalPackageFromCtxpmDirectory(t *testing.T) {
	root := t.TempDir()
	packagePath := filepath.Join(root, ".ctxpm", "packages", "skills", "ctxpm-release")
	if err := os.MkdirAll(packagePath, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(packagePath, "SKILL.md"), []byte("# release\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	result, err := app.Init(InitOptions{Agent: "generic"})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if !hasString(result.PackagesCreated, "ctxpm-release") {
		t.Fatalf("PackagesCreated = %v", result.PackagesCreated)
	}
	if hasString(result.MigratedResources, ".ctxpm/packages/skills/ctxpm-release") {
		t.Fatalf("MigratedResources should not include canonical ctxpm path: %v", result.MigratedResources)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	found := false
	for _, pkg := range loaded.Packages {
		if pkg.Name != "ctxpm-release" {
			continue
		}
		found = true
		if pkg.Path != ".ctxpm/packages/skills/ctxpm-release" {
			t.Fatalf("package path = %q", pkg.Path)
		}
		break
	}
	if !found {
		t.Fatalf("packages = %+v", loaded.Packages)
	}
	target, err := os.Readlink(filepath.Join(root, ".agents", "skills", "ctxpm-release"))
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../../.ctxpm/packages/skills/ctxpm-release" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestInitIgnoresUnmanagedCanonicalDependencyFromCtxpmDirectory(t *testing.T) {
	root := t.TempDir()
	dependencyPath := filepath.Join(root, ".ctxpm", "dependencies", "rules")
	if err := os.MkdirAll(dependencyPath, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dependencyPath, "shared-rule.md"), []byte("follow shared rule\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	result, err := app.Init(InitOptions{Agent: "generic"})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if hasString(result.DependenciesCreated, "shared-rule") {
		t.Fatalf("DependenciesCreated should not include unmanaged dependency: %v", result.DependenciesCreated)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Version != manifest.CurrentManifestVersion {
		t.Fatalf("manifest version = %s, want %s", loaded.Version, manifest.CurrentManifestVersion)
	}
	for _, dep := range loaded.Dependencies {
		if dep.Name == "shared-rule" {
			t.Fatalf("unmanaged sourceless dependency should not be registered: %+v", loaded.Dependencies)
		}
	}
}

func TestLegacyV1ManifestRejectsMutatingCommands(t *testing.T) {
	root := t.TempDir()
	raw := `version: 1.0
project:
  name: legacy
agents:
  - generic
dependencies: []
packages: []
`
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	app := New(root)
	checks := []struct {
		name string
		fn   func() error
	}{
		{"init", func() error { _, err := app.Init(InitOptions{Agent: "generic"}); return err }},
		{"add", func() error { _, err := app.Add(context.Background(), AddOptions{SourceURL: "https://example.com/rule.md", Type: "rule"}); return err }},
		{"remove", func() error { _, err := app.Remove(RemoveOptions{Name: "missing"}); return err }},
		{"migrate", func() error { _, err := app.Migrate(MigrateOptions{All: true}); return err }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			err := check.fn()
			if err == nil || !strings.Contains(err.Error(), "ctxpm manifest migrate --to 2.0") {
				t.Fatalf("%s error = %v, want migration guidance", check.name, err)
			}
		})
	}
	if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != raw {
		t.Fatalf("rejected commands modified 1.0 manifest:\n%s", got)
	}
}

func TestInitCreatesV2ManifestWhenPreinstalledLocalCLIExists(t *testing.T) {
	root := t.TempDir()
	localCLI := filepath.Join(root, ".ctxpm", "dependencies", "skills", "ctxpm", "cli", "ctxpm")
	if err := os.MkdirAll(filepath.Dir(localCLI), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(localCLI, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	if _, err := app.Init(InitOptions{}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Version != manifest.CurrentManifestVersion {
		t.Fatalf("manifest version = %s, want %s", loaded.Version, manifest.CurrentManifestVersion)
	}
	if len(loaded.Dependencies) != 1 || loaded.Dependencies[0].Name != "ctxpm" || loaded.Dependencies[0].Source == nil || loaded.Dependencies[0].Source.Type != "git" {
		t.Fatalf("dependencies = %+v, want ctxpm with git source", loaded.Dependencies)
	}
	validation, err := app.Validate()
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if !validation.OK {
		t.Fatalf("Validate() failed: %v", validation.Issues)
	}
}

func TestValidateReportsMissingPackageCompatibility(t *testing.T) {
	root := t.TempDir()
	packagePath := ".ctxpm/packages/skills/ctxpm-release"
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(packagePath)), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Packages: []manifest.Resource{
			{
				Name:          "ctxpm-release",
				Type:          "skill",
				Path:          packagePath,
				Compatibility: []string{".agents/skills/ctxpm-release"},
			},
		},
	})

	app := New(root)
	result, err := app.Validate()
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if result.OK {
		t.Fatalf("Validate() OK = true, want false")
	}
	if !containsIssue(result.Issues, `compatibility path ".agents/skills/ctxpm-release" is missing`) {
		t.Fatalf("Validate() issues = %v", result.Issues)
	}
}

func TestValidateReportsMissingEntrypointAlias(t *testing.T) {
	root := t.TempDir()
	// Source lives in .ctxpm/; root AGENTS.md is a symlink. CLAUDE.md is absent.
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ctxpm", "AGENTS.md"), []byte(manifest.ManagedEntrypoint()), 0o644); err != nil {
		t.Fatalf("WriteFile(.ctxpm/AGENTS.md) error = %v", err)
	}
	if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatalf("Symlink(AGENTS.md) error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"claude-code"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"claude-code": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	app := New(root)
	result, err := app.Validate()
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if result.OK {
		t.Fatalf("Validate() OK = true, want false")
	}
	if !containsIssue(result.Issues, `entrypoint alias "CLAUDE.md" is missing`) {
		t.Fatalf("Validate() issues = %v", result.Issues)
	}
}

func TestInstallCreatesSharedEntrypointAliases(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"claude-code"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"claude-code": {File: "CLAUDE.md", Mode: "managed"},
		},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if result.Status != "applied" {
		t.Fatalf("Install() status = %q", result.Status)
	}
	if got := readFileForTest(t, filepath.Join(root, "AGENTS.md")); got != "hello\n\n"+manifest.ManagedEntrypoint()+"\n" {
		t.Fatalf("AGENTS.md mismatch\n--- got ---\n%s", got)
	}
	if target, err := os.Readlink(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("Readlink() error = %v", err)
	} else if target != ".ctxpm/AGENTS.md" {
		t.Fatalf("CLAUDE.md symlink target = %q", target)
	}
}

func TestEntrypointDoctorGuidesMergeForRealAliasFile(t *testing.T) {
	root := t.TempDir()
	// Source in .ctxpm/, root AGENTS.md is a symlink. CLAUDE.md exists as a real file (needs migration).
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ctxpm", "AGENTS.md"), []byte(manifest.ManagedEntrypoint()), 0o644); err != nil {
		t.Fatalf("WriteFile(.ctxpm/AGENTS.md) error = %v", err)
	}
	if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatalf("Symlink(AGENTS.md) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("custom\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(CLAUDE.md) error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"claude-code"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"claude-code": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	app := New(root)
	result, err := app.EntrypointDoctor()
	if err != nil {
		t.Fatalf("EntrypointDoctor() error = %v", err)
	}
	if result.OK {
		t.Fatalf("EntrypointDoctor() OK = true, want false")
	}
	if !containsIssue(result.Issues, "merge any unique instructions into .ctxpm/AGENTS.md") {
		t.Fatalf("EntrypointDoctor() issues = %v", result.Issues)
	}
}

func TestDetectFindsUnmanagedCompatibilityResource(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents", "skills", "reviewer"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".agents", "skills", "reviewer", "SKILL.md"), []byte("review carefully\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Detect(DetectOptions{})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Status != "migration_candidates_found" {
		t.Fatalf("Detect() status = %q", result.Status)
	}
	if len(result.Candidates) != 1 {
		t.Fatalf("Detect() candidates = %+v", result.Candidates)
	}
	candidate := result.Candidates[0]
	if candidate.OriginalPath != ".agents/skills/reviewer" {
		t.Fatalf("candidate original = %q", candidate.OriginalPath)
	}
	if candidate.CanonicalPath != ".ctxpm/packages/skills/reviewer" {
		t.Fatalf("candidate canonical = %q", candidate.CanonicalPath)
	}
}

func TestMigrateMovesCompatibilityResourceAndValidates(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm"), 0o755); err != nil {
		t.Fatalf("MkdirAll(.ctxpm) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ctxpm", "AGENTS.md"), []byte(manifest.ManagedEntrypoint()), 0o644); err != nil {
		t.Fatalf("WriteFile(.ctxpm/AGENTS.md) error = %v", err)
	}
	if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatalf("Symlink(AGENTS.md) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".agents", "skills", "reviewer"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".agents", "skills", "reviewer", "SKILL.md"), []byte("review carefully\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Migrate(MigrateOptions{Paths: []string{".agents/skills/reviewer"}})
	if err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	if result.Status != "applied" {
		t.Fatalf("Migrate() status = %q", result.Status)
	}
	if !result.Validation.OK {
		t.Fatalf("Migrate() validation = %+v", result.Validation)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	found := false
	for _, pkg := range loaded.Packages {
		if pkg.Name != "reviewer" {
			continue
		}
		found = true
		if pkg.Path != ".ctxpm/packages/skills/reviewer" {
			t.Fatalf("package path = %q", pkg.Path)
		}
		// Verify the derived compatibility symlink exists on disk.
		if _, err := os.Lstat(filepath.Join(root, ".agents", "skills", "reviewer")); err != nil {
			t.Fatalf("derived compatibility symlink missing: %v", err)
		}
		break
	}
	if !found {
		t.Fatalf("packages = %+v", loaded.Packages)
	}
	target, err := os.Readlink(filepath.Join(root, ".agents", "skills", "reviewer"))
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if target != "../../.ctxpm/packages/skills/reviewer" {
		t.Fatalf("compat symlink = %q", target)
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/packages/skills/reviewer", "SKILL.md")); got != "review carefully\n" {
		t.Fatalf("migrated content mismatch: %q", got)
	}
}

func hasString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestResolveLatestVersionForMultiFileURLUsesTreeHash(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/reviewer/SKILL.md":
			_, _ = w.Write([]byte("# reviewer\n"))
		case "/reviewer/rules/review.md":
			_, _ = w.Write([]byte("be strict\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	app := New(t.TempDir())
	version, err := app.resolveLatestVersion(context.Background(), manifest.Resource{
		Name:   "reviewer",
		Type:   "skill",
		Layout: manifest.LayoutDir,
		Path:   ".ctxpm/dependencies/skills/reviewer",
		Entry:  "SKILL.md",
		Source: &manifest.Source{
			Type:  "url",
			URL:   server.URL + "/reviewer/",
			Entry: "SKILL.md",
			Files: []string{"SKILL.md", "rules/review.md"},
		},
	})
	if err != nil {
		t.Fatalf("resolveLatestVersion() error = %v", err)
	}
	if !strings.HasPrefix(version, manifest.VersionPrefixSHA256Tree) {
		t.Fatalf("version = %q", version)
	}
}

func TestInstallCopiesMultiFileURLDependencyAndUpdatesVersion(t *testing.T) {
	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/reviewer/SKILL.md":
			_, _ = w.Write([]byte("# reviewer\n"))
		case "/reviewer/rules/review.md":
			_, _ = w.Write([]byte("be strict\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "reviewer",
				Type:   "skill",
				Layout: manifest.LayoutDir,
				Path:   ".ctxpm/dependencies/skills/reviewer",
				Entry:  "SKILL.md",
				Source: &manifest.Source{
					Type:  "url",
					URL:   server.URL + "/reviewer/",
					Entry: "SKILL.md",
					Files: []string{"SKILL.md", "rules/review.md"},
				},
				Compatibility: []string{".agents/skills/reviewer"},
			},
		},
		Packages: []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "reviewer"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 1 {
		t.Fatalf("Install() actions = %d, want 1", len(result.Actions))
	}
	if !strings.HasPrefix(result.Actions[0].Version, manifest.VersionPrefixSHA256Tree) {
		t.Fatalf("installed version = %q", result.Actions[0].Version)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm/dependencies/skills/reviewer/SKILL.md")); err != nil {
		t.Fatalf("missing installed entry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm/dependencies/skills/reviewer/rules/review.md")); err != nil {
		t.Fatalf("missing installed companion file: %v", err)
	}
	linkTarget, err := os.Readlink(filepath.Join(root, ".agents/skills/reviewer"))
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if linkTarget != "../../.ctxpm/dependencies/skills/reviewer" {
		t.Fatalf("compat symlink = %q", linkTarget)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Dependencies[0].Version != "" {
		t.Fatalf("manifest version = %q, want omitted (default latest)", loaded.Dependencies[0].Version)
	}
	installedRecord := loadInstallState(root).Dependencies["reviewer"]
	if !strings.HasPrefix(installedRecord.Version, manifest.VersionPrefixSHA256Tree) {
		t.Fatalf("installed state version = %q", installedRecord.Version)
	}
}

func TestInstallSkipsCurrentDependencyAndRepairsModifiedContent(t *testing.T) {
	root := t.TempDir()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte("# reviewer\n"))
	}))
	defer server.Close()

	contentHash := manifest.VersionPrefixSHA256 + hexSHA256([]byte("# reviewer\n"))
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{{
			Name: "reviewer", Type: "rule", Layout: manifest.LayoutFile,
			Path: ".ctxpm/dependencies/rules/reviewer.md", Entry: "reviewer.md",
			Source:  &manifest.Source{Type: "url", URL: server.URL + "/reviewer.md", Entry: "reviewer.md"},
			Version: contentHash,
		}},
	})

	app := New(root)
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("first Install() error = %v", err)
	}
	if requests != 1 {
		t.Fatalf("requests after first install = %d, want 1", requests)
	}
	second, err := app.Install(context.Background(), InstallOptions{})
	if err != nil {
		t.Fatalf("second Install() error = %v", err)
	}
	if requests != 1 {
		t.Fatalf("current dependency fetched again: requests = %d", requests)
	}
	if len(second.Actions) != 1 || second.Actions[0].Status != "cached" {
		t.Fatalf("second actions = %+v, want cached dependency", second.Actions)
	}

	installed := filepath.Join(root, ".ctxpm", "dependencies", "rules", "reviewer.md")
	if err := os.WriteFile(installed, []byte("changed locally\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("repair Install() error = %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests after local modification = %d, want 2", requests)
	}
	if got := readFileForTest(t, installed); got != "# reviewer\n" {
		t.Fatalf("repaired content = %q", got)
	}
}

func TestUpdateDoesNotReinstallTheDependencyItJustUpdated(t *testing.T) {
	root := t.TempDir()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte("# current\n"))
	}))
	defer server.Close()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Dependencies: []manifest.Resource{{
			Name: "reviewer", Type: "rule", Layout: manifest.LayoutFile,
			Path: ".ctxpm/dependencies/rules/reviewer.md", Entry: "reviewer.md",
			Source:  &manifest.Source{Type: "url", URL: server.URL + "/reviewer.md", Entry: "reviewer.md"},
			Version: "sha256:stale",
		}},
	})
	if _, err := New(root).Update(context.Background(), UpdateOptions{Names: []string{"reviewer"}}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want one update check and one dependency restore", requests)
	}
}

func TestInstallUsesPersistentGitCacheForUpdatedDependency(t *testing.T) {
	upstream := t.TempDir()
	initGitRepoForTest(t, upstream)
	resourcePath := filepath.Join(upstream, "skills", "reviewer", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(resourcePath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(resourcePath, []byte("# v1\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", upstream, "add", "."); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", upstream, "commit", "-m", "v1"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	v1, err := runGit(context.Background(), "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}

	root := t.TempDir()
	dep := manifest.Resource{
		Name: "reviewer", Type: "skill", Layout: manifest.LayoutDir,
		Path: ".ctxpm/dependencies/skills/reviewer", Entry: "SKILL.md",
		Source:  &manifest.Source{Type: "git", URL: upstream, Path: "skills/reviewer", Entry: "SKILL.md"},
		Version: strings.TrimSpace(v1),
	}
	writeManifestForTest(t, root, &manifest.Manifest{Version: manifest.CurrentManifestVersion, Project: manifest.Project{Name: "sample"}, Dependencies: []manifest.Resource{dep}})
	app := New(root)
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("first Install() error = %v", err)
	}
	if err := os.WriteFile(resourcePath, []byte("# v2\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", upstream, "add", "."); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", upstream, "commit", "-m", "v2"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	v2, err := runGit(context.Background(), "-C", upstream, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}
	dep.Version = strings.TrimSpace(v2)
	writeManifestForTest(t, root, &manifest.Manifest{Version: manifest.CurrentManifestVersion, Project: manifest.Project{Name: "sample"}, Dependencies: []manifest.Resource{dep}})
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("updated Install() error = %v", err)
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm", "dependencies", "skills", "reviewer", "SKILL.md")); got != "# v2\n" {
		t.Fatalf("installed content = %q", got)
	}
	if entries, err := os.ReadDir(filepath.Join(root, ".ctxpm", "cache", "git")); err != nil || len(entries) != 1 {
		t.Fatalf("git cache entries = %d, err = %v; want one", len(entries), err)
	}
}

func TestHooksEnableAndStatus(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	// Existing custom hook in .git/hooks should be preserved.
	customHook := filepath.Join(root, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(customHook, []byte("#!/bin/sh\necho custom\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(pre-commit) error = %v", err)
	}
	app := New(root)
	enabled, err := app.EnableHooks(context.Background())
	if err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if !enabled.Enabled || enabled.Path != ".git/hooks" || len(enabled.Hooks) != len(managedHookFiles()) {
		t.Fatalf("enabled hooks = %+v", enabled)
	}
	if configured, err := configuredHooksPath(context.Background(), root); err != nil || configured != "" {
		t.Fatalf("core.hooksPath = %q (err=%v), want unset", configured, err)
	}
	for name := range managedHookFiles() {
		info, err := os.Stat(filepath.Join(root, ".git", "hooks", name))
		if err != nil || info.Mode()&0o111 == 0 {
			t.Fatalf("hook %s is not executable: %v", name, err)
		}
	}
	if got := readFileForTest(t, customHook); got != "#!/bin/sh\necho custom\n" {
		t.Fatalf("custom pre-commit hook was modified: %q", got)
	}
}

func TestHooksMigrateLegacyGithooksDir(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	legacyDir := filepath.Join(root, legacyHooksPath)
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	legacyHook := "#!/bin/sh\n" + hookMarker + "\n# legacy hook\n"
	for name := range managedHookFiles() {
		if err := os.WriteFile(filepath.Join(legacyDir, name), []byte(legacyHook), 0o755); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
	}
	if _, err := runGit(context.Background(), "-C", root, "config", "--local", "core.hooksPath", legacyHooksPath); err != nil {
		t.Fatalf("git config core.hooksPath: %v", err)
	}

	enabled, err := New(root).EnableHooks(context.Background())
	if err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if !enabled.Enabled || enabled.Path != ".git/hooks" {
		t.Fatalf("enabled hooks = %+v, want enabled at .git/hooks", enabled)
	}
	if configured, err := configuredHooksPath(context.Background(), root); err != nil || configured != "" {
		t.Fatalf("core.hooksPath = %q (err=%v), want unset after migration", configured, err)
	}
	if _, err := os.Stat(legacyDir); !os.IsNotExist(err) {
		t.Fatalf("legacy .githooks dir should be removed when empty, stat err = %v", err)
	}
}

func TestHooksDoNotMigrateLegacyGithooksDirWithCustomHook(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	legacyDir := filepath.Join(root, legacyHooksPath)
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	customHook := filepath.Join(legacyDir, "pre-commit")
	if err := os.WriteFile(customHook, []byte("#!/bin/sh\necho custom\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(pre-commit) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "config", "--local", "core.hooksPath", legacyHooksPath); err != nil {
		t.Fatalf("git config core.hooksPath: %v", err)
	}

	enabled, err := New(root).EnableHooks(context.Background())
	if err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if !enabled.Enabled || enabled.Path != legacyHooksPath || len(enabled.Hooks) != len(managedHookFiles()) {
		t.Fatalf("enabled hooks = %+v, want enabled at %q", enabled, legacyHooksPath)
	}
	if configured, err := configuredHooksPath(context.Background(), root); err != nil || configured != legacyHooksPath {
		t.Fatalf("core.hooksPath = %q (err=%v), want %q preserved", configured, err, legacyHooksPath)
	}
	if got := readFileForTest(t, customHook); got != "#!/bin/sh\necho custom\n" {
		t.Fatalf("custom pre-commit hook was modified: %q", got)
	}
	for name := range managedHookFiles() {
		info, err := os.Stat(filepath.Join(legacyDir, name))
		if err != nil || info.Mode()&0o111 == 0 {
			t.Fatalf("hook %s is not executable in %s: %v", name, legacyHooksPath, err)
		}
	}
	exclude := readFileForTest(t, filepath.Join(root, ".git", "info", "exclude"))
	for name := range managedHookFiles() {
		wantRule := "/" + legacyHooksPath + "/" + name
		if !strings.Contains(exclude, wantRule) {
			t.Fatalf(".git/info/exclude missing rule %q:\n%s", wantRule, exclude)
		}
	}
	status, err := New(root).enableHooksByDefault(context.Background())
	if err != nil || status != "enabled" {
		t.Fatalf("enableHooksByDefault() = %q, %v; want enabled, nil", status, err)
	}
}

func TestInstallEnablesGitHooksByDefault(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	result, err := New(root).Install(context.Background(), InstallOptions{})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	status, err := New(root).HooksStatus(context.Background())
	if err != nil {
		t.Fatalf("HooksStatus() error = %v", err)
	}
	if !status.Enabled {
		t.Fatalf("hooks status = %+v, want enabled", status)
	}
	found := false
	for _, action := range result.Actions {
		if action.Kind == "hook" && action.Status == "enabled" {
			found = true
		}
	}
	if !found {
		t.Fatalf("install actions = %+v, want enabled hook action", result.Actions)
	}
	doctor, err := New(root).Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() error = %v", err)
	}
	if !doctor.OK || doctor.GitHooks == nil || !doctor.GitHooks.Enabled {
		t.Fatalf("doctor result = %+v, want healthy hooks", doctor)
	}
}

func TestHooksEnableDoesNotReplaceCustomHooksPath(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	if _, err := runGit(context.Background(), "-C", root, "config", "--local", "core.hooksPath", ".custom-hooks"); err != nil {
		t.Fatalf("git config: %v", err)
	}
	enabled, err := New(root).EnableHooks(context.Background())
	if err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if !enabled.Enabled || enabled.Path != ".custom-hooks" || len(enabled.Hooks) != len(managedHookFiles()) {
		t.Fatalf("enabled hooks = %+v, want enabled at .custom-hooks", enabled)
	}
	configured, err := configuredHooksPath(context.Background(), root)
	if err != nil {
		t.Fatalf("configuredHooksPath() error = %v", err)
	}
	if configured != ".custom-hooks" {
		t.Fatalf("core.hooksPath = %q, want .custom-hooks", configured)
	}
	exclude := readFileForTest(t, filepath.Join(root, ".git", "info", "exclude"))
	for name := range managedHookFiles() {
		wantRule := "/.custom-hooks/" + name
		if !strings.Contains(exclude, wantRule) {
			t.Fatalf(".git/info/exclude missing rule %q:\n%s", wantRule, exclude)
		}
	}
}

func TestHooksEnablePreservesConflictingCustomManagedHook(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	customDir := filepath.Join(root, ".custom-hooks")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	customPostCheckout := filepath.Join(customDir, "post-checkout")
	if err := os.WriteFile(customPostCheckout, []byte("#!/bin/sh\necho custom post-checkout\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(post-checkout) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "config", "--local", "core.hooksPath", ".custom-hooks"); err != nil {
		t.Fatalf("git config: %v", err)
	}
	if _, err := New(root).EnableHooks(context.Background()); err == nil {
		t.Fatal("EnableHooks() error = nil, want conflict for non-ctxpm post-checkout hook")
	}
	if got := readFileForTest(t, customPostCheckout); got != "#!/bin/sh\necho custom post-checkout\n" {
		t.Fatalf("custom post-checkout hook was modified: %q", got)
	}
	if _, err := os.Stat(filepath.Join(customDir, "ctxpm-auto-install")); !os.IsNotExist(err) {
		t.Fatalf("ctxpm-auto-install should not be partially written on conflict, stat err = %v", err)
	}
}

func waitForHookInstallDone(t *testing.T, root string) *HookInstallStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		status := readHookInstallStatus(root)
		if status != nil && status.Status != "running" {
			return status
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for background hook install to finish; last status = %+v", readHookInstallStatus(root))
	return nil
}

func waitForHookInstallRunning(t *testing.T, root string) *HookInstallStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		status := readHookInstallStatus(root)
		if status != nil && status.Status == "running" {
			return status
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for background hook install to start; last status = %+v", readHookInstallStatus(root))
	return nil
}

func writeMockHookCLI(t *testing.T, root, installBody, noticeBody string) {
	t.Helper()
	cliPath := filepath.Join(root, ".ctxpm", "dependencies", "skills", "ctxpm", "cli", "ctxpm")
	if err := os.MkdirAll(filepath.Dir(cliPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if noticeBody == "" {
		noticeBody = "exit 0"
	}
	script := "#!/bin/sh\n" +
		"cmd=$1\n" +
		"shift\n" +
		"case \"$cmd\" in\n" +
		"  __hook-notice)\n" +
		noticeBody + "\n" +
		"    exit 0\n" +
		"    ;;\n" +
		"  __hook-install)\n" +
		"    hook_name=hook\n" +
		"    if [ \"$1\" = \"--hook\" ]; then hook_name=$2; fi\n" +
		"    mkdir -p .ctxpm/state\n" +
		"    printf '{\"status\":\"running\",\"hook\":\"%s\",\"pid\":%s,\"log_path\":\".ctxpm/state/hook-install.log\"}\\n' \"$hook_name\" \"$$\" > .ctxpm/state/hook-install-status.json\n" +
		"    (\n" +
		installBody + "\n" +
		"    ) > .ctxpm/state/hook-install.log 2>&1\n" +
		"    rc=$?\n" +
		"    st=succeeded\n" +
		"    if [ \"$rc\" -ne 0 ]; then st=failed; fi\n" +
		"    printf '{\"status\":\"%s\",\"hook\":\"%s\",\"pid\":%s,\"exit_code\":%s,\"log_path\":\".ctxpm/state/hook-install.log\"}\\n' \"$st\" \"$hook_name\" \"$$\" \"$rc\" > .ctxpm/state/hook-install-status.json\n" +
		"    exit $rc\n" +
		"    ;;\n" +
		"esac\n"
	if err := os.WriteFile(cliPath, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func TestEnabledPostCheckoutRunsProjectCLI(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	writeMockHookCLI(t, root, "printf '%s' \"$hook_name\" > hook-ran", "")
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "ctxpm"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	app := New(root)
	if _, err := app.EnableHooks(context.Background()); err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-b", "other"); err != nil {
		t.Fatalf("git checkout -b: %v", err)
	}
	waitForHookInstallDone(t, root)
	if err := os.Remove(filepath.Join(root, "hook-ran")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Remove() error = %v", err)
	}
	if err := os.Remove(hookInstallStatusPath(root)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Remove(status) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-"); err != nil {
		t.Fatalf("git checkout -: %v", err)
	}
	status := waitForHookInstallDone(t, root)
	if status.Status != "succeeded" || status.Hook != "post-checkout" || status.ExitCode == nil || *status.ExitCode != 0 {
		t.Fatalf("hook install status = %+v, want succeeded post-checkout exit 0", status)
	}
	if got := readFileForTest(t, filepath.Join(root, "hook-ran")); got != "post-checkout" {
		t.Fatalf("hook name = %q, want post-checkout", got)
	}
}

func TestPostCheckoutSkipsFileCheckout(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeMockHookCLI(t, root, "printf '%s\\n' \"$hook_name\" >> hook-ran", "")
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", "note.txt"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if _, err := New(root).EnableHooks(context.Background()); err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "--", "note.txt"); err != nil {
		t.Fatalf("git checkout -- note.txt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "hook-ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file checkout should not run ctxpm hook, stat err = %v", err)
	}
}

func TestRebaseHookRunsOnceAndStreamsProgress(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	if err := os.WriteFile(filepath.Join(root, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", "base.txt"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "base"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-b", "feature"); err != nil {
		t.Fatalf("git checkout -b feature: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "feat.txt"), []byte("feat\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "feat.txt"); err != nil {
		t.Fatalf("git add feat.txt: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "feat"); err != nil {
		t.Fatalf("git commit feat: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-"); err != nil {
		t.Fatalf("git checkout -: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.txt"), []byte("main\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "main.txt"); err != nil {
		t.Fatalf("git add main.txt: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "main"); err != nil {
		t.Fatalf("git commit main: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "feature"); err != nil {
		t.Fatalf("git checkout feature: %v", err)
	}

	writeMockHookCLI(t, root,
		"printf 'installing sample...\\n' >&2\nprintf '%s|%s|%s\\n' \"$hook_name\" \"$GIT_TERMINAL_PROMPT\" \"$GIT_DIR\" >> hook-runs",
		"if [ -f .prev-notice ]; then printf 'ctxpm: previous notice\\n' >&2; fi",
	)
	if _, err := New(root).EnableHooks(context.Background()); err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}

	// Non-fast-forward rebase: post-checkout must skip while rebase is in progress,
	// and post-rewrite must launch ctxpm install once in the background and write log/status.
	if err := os.WriteFile(filepath.Join(root, ".prev-notice"), []byte("1\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.prev-notice) error = %v", err)
	}
	out, err := runGit(context.Background(), "-C", root, "rebase", "-")
	if err != nil {
		t.Fatalf("git rebase: %v", err)
	}
	if !strings.Contains(out, "ctxpm: previous notice") || !strings.Contains(out, "ctxpm: syncing dependencies in background (log: .ctxpm/state/hook-install.log)") {
		t.Fatalf("rebase output missing previous notice or background notice: %q", out)
	}
	status := waitForHookInstallDone(t, root)
	if status.Status != "succeeded" || status.Hook != "post-rewrite" || status.ExitCode == nil || *status.ExitCode != 0 {
		t.Fatalf("non-ff rebase hook status = %+v, want succeeded post-rewrite exit 0", status)
	}
	logOut := readFileForTest(t, filepath.Join(root, filepath.FromSlash(hookInstallLogRelPath)))
	if !strings.Contains(logOut, "installing sample...") {
		t.Fatalf("hook install log missing streamed progress: %q", logOut)
	}
	runs := strings.Split(strings.TrimSpace(readFileForTest(t, filepath.Join(root, "hook-runs"))), "\n")
	if len(runs) != 1 || runs[0] != "post-rewrite|0|" {
		t.Fatalf("non-ff rebase hook runs = %v, want [post-rewrite|0|]", runs)
	}

	// Fast-forward rebase: post-rewrite does not fire, so post-checkout must run once.
	if err := os.Remove(filepath.Join(root, "hook-runs")); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if err := os.Remove(hookInstallStatusPath(root)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Remove(status) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-"); err != nil {
		t.Fatalf("git checkout -: %v", err)
	}
	waitForHookInstallDone(t, root)
	if err := os.Remove(filepath.Join(root, "hook-runs")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Remove() error = %v", err)
	}
	if err := os.Remove(hookInstallStatusPath(root)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Remove(status) error = %v", err)
	}
	out, err = runGit(context.Background(), "-C", root, "rebase", "feature")
	if err != nil {
		t.Fatalf("git fast-forward rebase: %v", err)
	}
	if !strings.Contains(out, "ctxpm: syncing dependencies in background (log: .ctxpm/state/hook-install.log)") {
		t.Fatalf("ff rebase output missing background notice: %q", out)
	}
	status = waitForHookInstallDone(t, root)
	if status.Status != "succeeded" || status.Hook != "post-checkout" || status.ExitCode == nil || *status.ExitCode != 0 {
		t.Fatalf("ff rebase hook status = %+v, want succeeded post-checkout exit 0", status)
	}
	runs = strings.Split(strings.TrimSpace(readFileForTest(t, filepath.Join(root, "hook-runs"))), "\n")
	if len(runs) != 1 || runs[0] != "post-checkout|0|" {
		t.Fatalf("ff rebase hook runs = %v, want [post-checkout|0|]", runs)
	}
}

func TestDetachedRebaseHookFinishesRebaseBeforeInstallCompletes(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	if err := os.WriteFile(filepath.Join(root, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", "base.txt"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "base"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-b", "feature"); err != nil {
		t.Fatalf("git checkout -b feature: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "feat.txt"), []byte("feat\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "feat.txt"); err != nil {
		t.Fatalf("git add feat.txt: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "feat"); err != nil {
		t.Fatalf("git commit feat: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-"); err != nil {
		t.Fatalf("git checkout -: %v", err)
	}

	releaseFile := filepath.Join(root, ".release-hook")
	writeMockHookCLI(t, root,
		"i=0\nwhile [ ! -f .release-hook ] && [ \"$i\" -lt 200 ]; do sleep 0.02; i=$((i + 1)); done\nprintf 'done\\n' >&2",
		"",
	)
	if _, err := New(root).EnableHooks(context.Background()); err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	defer func() {
		_ = os.WriteFile(releaseFile, []byte("go\n"), 0o644)
	}()

	// Fast-forward rebase must return immediately while the mock ctxpm install is still blocked.
	if _, err := runGit(context.Background(), "-C", root, "rebase", "feature"); err != nil {
		t.Fatalf("git fast-forward rebase: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".git", "rebase-merge")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git/rebase-merge still exists after git rebase returned: err=%v", err)
	}
	running := waitForHookInstallRunning(t, root)
	if running.Hook != "post-checkout" || running.PID <= 0 {
		t.Fatalf("running status = %+v, want post-checkout with valid pid", running)
	}
	detectRunning, err := New(root).Detect(DetectOptions{})
	if err != nil {
		t.Fatalf("Detect() while running error = %v", err)
	}
	if detectRunning.HookInstall == nil || detectRunning.HookInstall.Status != "running" {
		t.Fatalf("Detect().HookInstall = %+v, want running", detectRunning.HookInstall)
	}

	// Release the background worker and confirm it completes cleanly.
	if err := os.WriteFile(releaseFile, []byte("go\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(release) error = %v", err)
	}
	done := waitForHookInstallDone(t, root)
	if done.Status != "succeeded" {
		t.Fatalf("final status = %+v, want succeeded", done)
	}
	detectDone, err := New(root).Detect(DetectOptions{})
	if err != nil {
		t.Fatalf("Detect() after done error = %v", err)
	}
	if detectDone.HookInstall != nil || len(detectDone.Warnings) != 0 {
		t.Fatalf("Detect() after succeeded hook should be silent, got hook=%+v warnings=%v", detectDone.HookInstall, detectDone.Warnings)
	}
}

func TestDetachedHookFailureSurfacedAndClearedByInstall(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	app := New(root)
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("initial Install() error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", "AGENTS.md", ".ctxpm/AGENTS.md", ".gitignore"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	writeMockHookCLI(t, root, "printf 'install resource tree \"ui-ux-pro-max\": exit status 128\\n' >&2\nexit 1", "")
	if _, err := runGit(context.Background(), "-C", root, "checkout", "-b", "other"); err != nil {
		t.Fatalf("git checkout -b other: %v", err)
	}
	status := waitForHookInstallDone(t, root)
	if status.Status != "failed" || status.ExitCode == nil || *status.ExitCode != 1 {
		t.Fatalf("failed hook status = %+v, want failed exit 1", status)
	}
	if !strings.Contains(status.Summary, "ui-ux-pro-max") {
		t.Fatalf("failed hook summary = %q, want ui-ux-pro-max detail", status.Summary)
	}

	detectRes, err := app.Detect(DetectOptions{})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if detectRes.HookInstall == nil || detectRes.HookInstall.Status != "failed" {
		t.Fatalf("Detect().HookInstall = %+v, want failed", detectRes.HookInstall)
	}
	if !strings.Contains(detectRes.Text(), ".ctxpm/state/hook-install.log") || !strings.Contains(detectRes.Text(), "ui-ux-pro-max") {
		t.Fatalf("Detect().Text() = %q, want log path and error summary", detectRes.Text())
	}

	doctorRes, err := app.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() error = %v", err)
	}
	if doctorRes.OK {
		t.Fatalf("Doctor().OK = true, want false after failed hook install")
	}
	if !strings.Contains(doctorRes.Text(), ".ctxpm/state/hook-install.log") {
		t.Fatalf("Doctor().Text() = %q, want hook log reference", doctorRes.Text())
	}

	// Running a full manual ctxpm install clears the stale hook failure.
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if got := readHookInstallStatus(root); got != nil {
		t.Fatalf("hook install status after manual install = %+v, want nil", got)
	}
	doctorRes, err = app.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() after install error = %v", err)
	}
	if !doctorRes.OK {
		t.Fatalf("Doctor() after install = %+v, want OK", doctorRes)
	}
}

func TestRunHookInstallRestoresNonGitignoredWorkspaceFilesAndPreservesUserEdits(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	pkgDir := filepath.Join(root, ".ctxpm", "packages", "skills", "demo")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(pkg) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "SKILL.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(SKILL.md) error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic", "claude-code"},
		Dependencies: []manifest.Resource{},
		Packages: []manifest.Resource{
			{
				Name:   "demo",
				Type:   "skill",
				Layout: "dir",
				Path:   ".ctxpm/packages/skills/demo",
				Entry:  "SKILL.md",
			},
		},
	})
	// Outdated .gitignore (only ignores .ctxpm/dependencies/, .ctxpm/state/, .ctxpm/cache/, .githooks/
	// and does NOT ignore .agents/skills/demo or .claude/skills/demo yet), plus outdated .ctxpm/AGENTS.md.
	origGitignore := ".ctxpm/dependencies/\n.ctxpm/state/\n.ctxpm/cache/\n.githooks/\n"
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(origGitignore), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ctxpm", "AGENTS.md"), []byte("# custom header\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.ctxpm/AGENTS.md) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatalf("MkdirAll(src) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "app.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(src/app.go) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", ".gitignore", ".ctxpm/AGENTS.md", ".ctxpm/packages/skills/demo/SKILL.md", "src/app.go"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	// Simulate user's own uncommitted edit and untracked file before the hook runs.
	if err := os.WriteFile(filepath.Join(root, "src", "app.go"), []byte("package app\n// user wip\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(src/app.go wip) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("my notes\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(notes.txt) error = %v", err)
	}

	app := New(root)
	var logBuf bytes.Buffer
	if err := app.RunHookInstall(context.Background(), HookInstallOptions{
		Hook: "post-checkout",
		Log:  &logBuf,
	}); err != nil {
		t.Fatalf("RunHookInstall() error = %v", err)
	}

	// Git workspace must only contain the user's pre-existing dirty/untracked files.
	entries, err := gitPorcelainStatus(context.Background(), root)
	if err != nil {
		t.Fatalf("gitPorcelainStatus() error = %v", err)
	}
	if len(entries) != 2 || entries["src/app.go"] == "" || entries["notes.txt"] == "" {
		t.Fatalf("git status after RunHookInstall = %v, want only src/app.go and notes.txt", entries)
	}
	if got := readFileForTest(t, filepath.Join(root, "src", "app.go")); got != "package app\n// user wip\n" {
		t.Fatalf("user edit to src/app.go was not preserved: %q", got)
	}
	if got := readFileForTest(t, filepath.Join(root, ".gitignore")); got != origGitignore {
		t.Fatalf(".gitignore was not restored:\ngot:\n%s\nwant:\n%s", got, origGitignore)
	}
	if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("newly-created non-gitignored AGENTS.md should be removed, err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".agents", "skills", "demo")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("newly-created non-gitignored .agents/skills/demo should be removed, err=%v", err)
	}

	// Log and status file must record the restored files.
	if !strings.Contains(logBuf.String(), "restored non-gitignored workspace files") || !strings.Contains(logBuf.String(), ".gitignore") {
		t.Fatalf("hook log missing restored files notice:\n%s", logBuf.String())
	}
	status := readHookInstallStatus(root)
	if status == nil || status.Status != "succeeded" || len(status.RestoredFiles) == 0 {
		t.Fatalf("hook status = %+v, want succeeded with restored_files", status)
	}
	restoredJoined := strings.Join(status.RestoredFiles, ",")
	for _, want := range []string{".gitignore", ".ctxpm/AGENTS.md", "AGENTS.md", "CLAUDE.md", ".agents/skills/demo", ".claude/skills/demo"} {
		if !strings.Contains(restoredJoined, want) {
			t.Fatalf("RestoredFiles = %v, want %q included", status.RestoredFiles, want)
		}
	}

	// Next agent conversation (Detect) and pre-hook notice (HookNotice) must both inform the user.
	detectRes, err := app.Detect(DetectOptions{})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if detectRes.HookInstall == nil || len(detectRes.Warnings) == 0 || !strings.Contains(detectRes.Text(), "restored non-gitignored workspace files") {
		t.Fatalf("Detect() should warn about restored files, got %+v\n%s", detectRes, detectRes.Text())
	}
	if len(detectRes.HookInstall.PendingChanges) == 0 || detectRes.HookInstall.ApplyCommand != "ctxpm hooks apply" || detectRes.HookInstall.DiscardCommand != "ctxpm hooks discard" {
		t.Fatalf("Detect().HookInstall missing pending change metadata: %+v", detectRes.HookInstall)
	}
	notice := app.HookNotice()
	if !strings.Contains(notice, "restored non-gitignored files") || !strings.Contains(notice, "ctxpm hooks apply") {
		t.Fatalf("HookNotice() = %q, want restored files notice with apply hint", notice)
	}

	// Partial apply places only the selected file back into the workspace and leaves the rest pending.
	partialRes, err := app.ApplyHookPendingChanges(context.Background(), HookApplyOptions{Files: []string{"AGENTS.md"}})
	if err != nil {
		t.Fatalf("ApplyHookPendingChanges(AGENTS.md) error = %v", err)
	}
	if partialRes.Status != "applied" || len(partialRes.Applied) != 1 || partialRes.Applied[0].Path != "AGENTS.md" || len(partialRes.Remaining) == 0 {
		t.Fatalf("partial apply result = %+v", partialRes)
	}
	if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatalf("AGENTS.md should exist after partial apply, err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("CLAUDE.md should still be absent after partial apply, err=%v", err)
	}

	// Full apply places all remaining files back into the workspace and clears pending state.
	fullRes, err := app.ApplyHookPendingChanges(context.Background(), HookApplyOptions{})
	if err != nil {
		t.Fatalf("ApplyHookPendingChanges(all) error = %v", err)
	}
	if fullRes.Status != "applied" || len(fullRes.Remaining) != 0 {
		t.Fatalf("full apply result = %+v", fullRes)
	}
	if _, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("CLAUDE.md should exist after full apply, err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".agents", "skills", "demo")); err != nil {
		t.Fatalf(".agents/skills/demo should exist after full apply, err=%v", err)
	}
	if got := readHookInstallStatus(root); got != nil {
		t.Fatalf("hook status after full apply = %+v, want nil", got)
	}
	if notice := app.HookNotice(); notice != "" {
		t.Fatalf("HookNotice() after full apply = %q, want empty", notice)
	}
}

func TestDiscardHookPendingChangesClearsNoticeWithoutTouchingWorkspace(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	app := New(root)
	if err := app.RunHookInstall(context.Background(), HookInstallOptions{Hook: "post-checkout"}); err != nil {
		t.Fatalf("RunHookInstall() error = %v", err)
	}
	pending, err := app.HookPendingChanges()
	if err != nil || len(pending) == 0 {
		t.Fatalf("HookPendingChanges() = %+v, err=%v, want non-empty", pending, err)
	}

	discardRes, err := app.DiscardHookPendingChanges(context.Background())
	if err != nil {
		t.Fatalf("DiscardHookPendingChanges() error = %v", err)
	}
	if discardRes.Status != "discarded" || len(discardRes.Discarded) != len(pending) {
		t.Fatalf("discard result = %+v, want %d discarded", discardRes, len(pending))
	}
	if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("AGENTS.md should remain absent after discard, err=%v", err)
	}
	if got := readHookInstallStatus(root); got != nil {
		t.Fatalf("hook status after discard = %+v, want nil", got)
	}
}

func TestApplyHookPendingRejectsLocalEditsAndHeadMismatchUnlessForced(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	origGitignore := ".ctxpm/dependencies/\n.ctxpm/state/\n.ctxpm/cache/\n.githooks/\n"
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(origGitignore), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", ".gitignore"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	app := New(root)
	if err := app.RunHookInstall(context.Background(), HookInstallOptions{Hook: "post-checkout"}); err != nil {
		t.Fatalf("RunHookInstall() error = %v", err)
	}

	// 1. User manually edits AGENTS.md after hook restored it -> conflict must block apply.
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# user manual file\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(AGENTS.md) error = %v", err)
	}
	if _, err := app.ApplyHookPendingChanges(context.Background(), HookApplyOptions{Files: []string{"AGENTS.md"}}); err == nil || !strings.Contains(err.Error(), "conflict with local workspace edits") {
		t.Fatalf("ApplyHookPendingChanges() err = %v, want local conflict error", err)
	}
	if got := readFileForTest(t, filepath.Join(root, "AGENTS.md")); got != "# user manual file\n" {
		t.Fatalf("conflicting AGENTS.md should not have been overwritten, got %q", got)
	}

	// 2. User commits a new commit (changing HEAD) -> HEAD mismatch must block apply.
	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(other.txt) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "other.txt"); err != nil {
		t.Fatalf("git add other.txt: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "advance head"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if _, err := app.ApplyHookPendingChanges(context.Background(), HookApplyOptions{Files: []string{".ctxpm/AGENTS.md"}}); err == nil || !strings.Contains(err.Error(), "HEAD is now") {
		t.Fatalf("ApplyHookPendingChanges() after HEAD change err = %v, want HEAD mismatch error", err)
	}

	// 3. Explicit --force overrides both guards.
	res, err := app.ApplyHookPendingChanges(context.Background(), HookApplyOptions{Files: []string{"AGENTS.md"}, Force: true})
	if err != nil {
		t.Fatalf("ApplyHookPendingChanges(Force: true) error = %v", err)
	}
	if res.Status != "applied" || len(res.Applied) != 1 {
		t.Fatalf("forced apply result = %+v", res)
	}
}

func TestRunHookInstallCoalescesConcurrentTriggers(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	// Hold the hook-install lock to simulate an already-running background hook.
	lockFile, acquired, err := tryAcquireHookInstallLock(root)
	if err != nil || !acquired {
		t.Fatalf("tryAcquireHookInstallLock() acquired=%v err=%v", acquired, err)
	}
	logPath := hookInstallLogPath(root)
	if err := os.WriteFile(logPath, []byte("active-worker-log\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(log) error = %v", err)
	}

	app := New(root)
	if err := app.RunHookInstall(context.Background(), HookInstallOptions{Hook: "post-rewrite", LogToFile: true}); err != nil {
		t.Fatalf("RunHookInstall() while locked error = %v", err)
	}
	// Active log must not be truncated, and rerun marker must be recorded.
	if got := readFileForTest(t, logPath); got != "active-worker-log\n" {
		t.Fatalf("active log was clobbered: %q", got)
	}
	nextHook, rerun := consumeHookInstallRerun(root)
	if !rerun || nextHook != "post-rewrite" {
		t.Fatalf("consumeHookInstallRerun() = (%q, %v), want (post-rewrite, true)", nextHook, rerun)
	}
	_ = unlockCacheFile(lockFile)
	_ = lockFile.Close()
}

func TestHookPendingDiffShowsFileAndSymlinkChanges(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".ctxpm/dependencies/\n.ctxpm/state/\n.ctxpm/cache/\n.githooks/\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore) error = %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "add", "ctxpm.yaml", ".gitignore"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	app := New(root)
	if err := app.RunHookInstall(context.Background(), HookInstallOptions{Hook: "post-checkout"}); err != nil {
		t.Fatalf("RunHookInstall() error = %v", err)
	}

	diffText, err := app.HookPendingDiff(context.Background(), nil)
	if err != nil {
		t.Fatalf("HookPendingDiff() error = %v", err)
	}
	if !strings.Contains(diffText, "+++ b/.ctxpm/AGENTS.md") {
		t.Fatalf("HookPendingDiff() missing regular file diff:\n%s", diffText)
	}
	if !strings.Contains(diffText, "+symlink -> .ctxpm/AGENTS.md") {
		t.Fatalf("HookPendingDiff() missing symlink diff:\n%s", diffText)
	}
}

func TestReadHookInstallStatusDetectsInterruptedProcess(t *testing.T) {
	root := t.TempDir()
	statusPath := hookInstallStatusPath(root)
	if err := os.MkdirAll(filepath.Dir(statusPath), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	raw := `{"status":"running","hook":"post-checkout","pid":999999,"log_path":".ctxpm/state/hook-install.log"}`
	if err := os.WriteFile(statusPath, []byte(raw), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	status := readHookInstallStatus(root)
	if status == nil || status.Status != "interrupted" {
		t.Fatalf("readHookInstallStatus() = %+v, want interrupted", status)
	}
}

func TestSanitizedGitEnv(t *testing.T) {
	env := sanitizedGitEnv([]string{
		"PATH=/usr/bin",
		"GIT_DIR=/tmp/repo/.git",
		"GIT_WORK_TREE=/tmp/repo",
		"GIT_INDEX_FILE=/tmp/repo/.git/index",
		"GIT_COMMON_DIR=/tmp/repo/.git",
		"GIT_OBJECT_DIRECTORY=/tmp/repo/.git/objects",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=/tmp/other",
	})
	joined := strings.Join(env, "\n")
	for _, forbidden := range []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_COMMON_DIR=", "GIT_OBJECT_DIRECTORY=", "GIT_ALTERNATE_OBJECT_DIRECTORIES="} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("sanitizedGitEnv kept %s in %v", forbidden, env)
		}
	}
	if !strings.Contains(joined, "GIT_TERMINAL_PROMPT=0") {
		t.Fatalf("sanitizedGitEnv missing GIT_TERMINAL_PROMPT=0 in %v", env)
	}
}

func TestInstallBundledCtxpmUpdatesManagedHooks(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:    "ctxpm",
				Type:    "skill",
				Layout:  "dir",
				Path:    ".ctxpm/dependencies/skills/ctxpm",
				Entry:   "SKILL.md",
				Version: "v0.1.22",
				Source: &manifest.Source{
					Type:  "git",
					URL:   "https://github.com/gBearBest/Bear.CTXPM",
					Path:  "resources/skills/ctxpm",
					Ref:   "latest",
					Entry: "SKILL.md",
				},
			},
		},
		Packages: []manifest.Resource{},
	})

	// Seed legacy managed hooks as written by an older ctxpm version.
	dir := filepath.Join(root, legacyHooksPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	legacyHook := "#!/bin/sh\n" + hookMarker + "\n# legacy hook\n"
	for name := range managedHookFiles() {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(legacyHook), 0o755); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
	}
	if _, err := runGit(context.Background(), "-C", root, "config", "--local", "core.hooksPath", legacyHooksPath); err != nil {
		t.Fatalf("git config core.hooksPath: %v", err)
	}

	// Simulate what synchronizeBundleWithUpdatedCLI runs after upgrading the CLI binary.
	if _, err := New(root).Install(context.Background(), InstallOptions{
		Only:                "ctxpm",
		CurrentVersion:      "v0.1.23",
		BundledCtxpmRelease: true,
	}); err != nil {
		t.Fatalf("Install(BundledCtxpmRelease) error = %v", err)
	}

	status, err := New(root).HooksStatus(context.Background())
	if err != nil {
		t.Fatalf("HooksStatus() error = %v", err)
	}
	if !status.Enabled {
		t.Fatalf("hooks were not updated to current managed templates: %+v", status)
	}
}

func TestInstallDoesNotOverwriteHooksWrittenByTargetRelease(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:    "ctxpm",
				Type:    "skill",
				Layout:  "dir",
				Path:    ".ctxpm/dependencies/skills/ctxpm",
				Entry:   "SKILL.md",
				Version: "v0.1.99",
				Source: &manifest.Source{
					Type:  "git",
					URL:   "https://github.com/gBearBest/Bear.CTXPM",
					Path:  "resources/skills/ctxpm",
					Ref:   "latest",
					Entry: "SKILL.md",
				},
			},
		},
		Packages: []manifest.Resource{},
	})

	futureHook := "#!/bin/sh\n" + hookMarker + "\n# written by future release v0.1.99\n"
	orig := ctxpmReleaseInstallHook
	ctxpmReleaseInstallHook = func(a *App, ctx context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		dir, _, err := resolveDefaultGitHooksDir(ctx, a.Root)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "ctxpm-auto-install"), []byte(futureHook), 0o755); err != nil {
			return nil, err
		}
		return &CtxpmReleaseUpdateResult{
			Status:         "installed",
			CurrentVersion: opts.CurrentVersion,
			LatestVersion:  opts.Version,
			BundleSynced:   true,
		}, nil
	}
	defer func() { ctxpmReleaseInstallHook = orig }()

	if _, err := New(root).Install(context.Background(), InstallOptions{
		CurrentVersion: "v0.1.22",
	}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	got := readFileForTest(t, filepath.Join(root, ".git", "hooks", "ctxpm-auto-install"))
	if got != futureHook {
		t.Fatalf("older active CLI overwrote hook written by target release:\ngot:\n%s\nwant:\n%s", got, futureHook)
	}
}

func TestInstallArchiveDependency(t *testing.T) {
	root := t.TempDir()
	archive := bytes.Buffer{}
	zipWriter := zip.NewWriter(&archive)
	writeZipFile := func(name, content string) {
		t.Helper()
		writer, err := zipWriter.Create(name)
		if err != nil {
			t.Fatalf("zipWriter.Create(%q) error = %v", name, err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatalf("writer.Write(%q) error = %v", name, err)
		}
	}
	writeZipFile("bundle/skills/analyzer/SKILL.md", "# analyzer\n")
	writeZipFile("bundle/skills/analyzer/rules/check.md", "check carefully\n")
	if err := zipWriter.Close(); err != nil {
		t.Fatalf("zipWriter.Close() error = %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(archive.Bytes())
	}))
	defer server.Close()

	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "analyzer",
				Type:   "skill",
				Layout: manifest.LayoutDir,
				Path:   ".ctxpm/dependencies/skills/analyzer",
				Entry:  "SKILL.md",
				Source: &manifest.Source{
					Type:  "archive",
					URL:   server.URL + "/analyzer.zip",
					Path:  "skills/analyzer",
					Entry: "SKILL.md",
				},
				Compatibility: []string{".agents/skills/analyzer"},
			},
		},
		Packages: []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "analyzer"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 1 {
		t.Fatalf("Install() actions = %d, want 1", len(result.Actions))
	}
	if !strings.HasPrefix(result.Actions[0].Version, manifest.VersionPrefixSHA256Tree) {
		t.Fatalf("installed version = %q", result.Actions[0].Version)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm/dependencies/skills/analyzer/SKILL.md")); err != nil {
		t.Fatalf("missing installed archive entry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctxpm/dependencies/skills/analyzer/rules/check.md")); err != nil {
		t.Fatalf("missing installed archive companion file: %v", err)
	}
}

func TestInstallPreparesBundledCtxpmLocalCLI(t *testing.T) {
	root := t.TempDir()
	ctxpmRoot := filepath.Join(root, ".ctxpm", "dependencies", "skills", "ctxpm")
	if err := os.MkdirAll(ctxpmRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxpmRoot, "SKILL.md"), []byte("# ctxpm\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxpmRoot, "ctxpm-yaml.md"), []byte("version: 1.0\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{bundledCtxpmResource([]string{"generic"}, "")},
		Packages: []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Install(context.Background(), InstallOptions{Only: "ctxpm", BundledCtxpmRelease: true})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 2 {
		t.Fatalf("Install() actions = %d, want 2", len(result.Actions))
	}
	if result.Actions[1].Kind != "tool" || result.Actions[1].Name != "ctxpm local cli" {
		t.Fatalf("Install() cli action = %+v", result.Actions[1])
	}
	cliPath := filepath.Join(ctxpmRoot, "cli", "ctxpm")
	info, err := os.Stat(cliPath)
	if err != nil {
		t.Fatalf("missing local CLI: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("local CLI is not executable: %v", info.Mode())
	}
}

func TestInstallUsesDeclaredSourceForCtxpmDependency(t *testing.T) {
	server := newCtxpmSkillUpdateServer(t, "# remote ctxpm\n")
	defer server.Close()
	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "ctxpm",
				Type:   "skill",
				Layout: manifest.LayoutDir,
				Path:   ".ctxpm/dependencies/skills/ctxpm",
				Entry:  "SKILL.md",
				Source: &manifest.Source{
					Type:  "url",
					URL:   server.URL + "/",
					Files: []string{"SKILL.md", "ctxpm-yaml.md", "cli/README.md"},
					Entry: "SKILL.md",
				},
			},
		},
		Packages: []manifest.Resource{},
	})

	result, err := New(root).Install(context.Background(), InstallOptions{Only: "ctxpm"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) < 1 || result.Actions[0].Status != "installed" {
		t.Fatalf("Install() actions = %+v", result.Actions)
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/skills/ctxpm/SKILL.md")); got != "# remote ctxpm\n" {
		t.Fatalf("installed ctxpm skill = %q", got)
	}
}

func TestInstallUsesBundledCtxpmSnapshotForReleaseSync(t *testing.T) {
	root := t.TempDir()
	obsoleteDir := filepath.Join(root, ".ctxpm/dependencies/skills/ctxpm/legacy")
	obsolete := filepath.Join(obsoleteDir, "obsolete.md")
	if err := os.MkdirAll(filepath.Dir(obsolete), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(obsolete, []byte("obsolete"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "ctxpm",
				Type:   "skill",
				Layout: manifest.LayoutDir,
				Path:   ".ctxpm/dependencies/skills/ctxpm",
				Entry:  "SKILL.md",
				Source: &manifest.Source{
					Type:  "git",
					URL:   "https://invalid.example/should-not-be-fetched.git",
					Path:  "resources/skills/ctxpm",
					Entry: "SKILL.md",
				},
				Version: "stale",
			},
		},
		Packages: []manifest.Resource{},
	})

	result, err := New(root).Install(context.Background(), InstallOptions{Only: "ctxpm", BundledCtxpmRelease: true})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) < 1 || result.Actions[0].Status != "installed_bundled" {
		t.Fatalf("Install() actions = %+v", result.Actions)
	}
	for relative, file := range bundledCtxpmSkillFiles {
		target := filepath.Join(root, ".ctxpm/dependencies/skills/ctxpm", filepath.FromSlash(relative))
		if got := readFileForTest(t, target); got != file.Content {
			t.Fatalf("bundled ctxpm file %s does not match the current CLI bundle", relative)
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != file.Mode.Perm() {
			t.Fatalf("bundled ctxpm file %s mode = %v, want %v", relative, info.Mode().Perm(), file.Mode.Perm())
		}
	}
	if _, err := os.Stat(obsolete); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("obsolete bundled skill file was not removed: %v", err)
	}
	if _, err := os.Stat(obsoleteDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("obsolete bundled skill directory was not removed: %v", err)
	}
}

func TestInstallUsesCtxpmReleaseLockedInManifest(t *testing.T) {
	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{{
			Name: "ctxpm", Type: "skill", Layout: manifest.LayoutDir,
			Path: ".ctxpm/dependencies/skills/ctxpm", Entry: "SKILL.md",
			Source:  &manifest.Source{Type: "git", URL: "https://invalid.example/ctxpm.git", Path: "resources/skills/ctxpm", Entry: "SKILL.md"},
			Version: "v1.2.3",
		}},
		Packages: []manifest.Resource{},
	})

	previousInstaller := ctxpmReleaseInstallHook
	defer func() { ctxpmReleaseInstallHook = previousInstaller }()
	ctxpmReleaseInstallHook = func(_ *App, _ context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		if opts.Version != "v1.2.3" || opts.CurrentVersion != "v1.0.0" || opts.Force {
			t.Fatalf("release install options = %+v", opts)
		}
		return &CtxpmReleaseUpdateResult{Status: "updated", CurrentVersion: opts.CurrentVersion, LatestVersion: opts.Version, Installed: true, BundleSynced: true}, nil
	}

	result, err := New(root).Install(context.Background(), InstallOptions{Only: "ctxpm", CurrentVersion: "v1.0.0+abcdef"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(result.Actions) != 1 || result.Actions[0].Kind != "release" || result.Actions[0].Status != "installed_release" || result.Actions[0].Version != "v1.2.3" {
		t.Fatalf("Install() actions = %+v", result.Actions)
	}
}

func TestInstallDoesNotApplyActiveEntrypointBeforeLockedRelease(t *testing.T) {
	root := t.TempDir()
	entrypoint := filepath.Join(root, ".ctxpm", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(entrypoint), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "<!-- ctxpm:begin -->\nlocked release instructions\n<!-- ctxpm:end -->\n"
	if err := os.WriteFile(entrypoint, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{{
			Name: "ctxpm", Type: "skill", Layout: manifest.LayoutDir,
			Path: ".ctxpm/dependencies/skills/ctxpm", Entry: "SKILL.md",
			Source:  &manifest.Source{Type: "git", URL: "https://example.invalid/ctxpm.git", Path: "resources/skills/ctxpm", Entry: "SKILL.md"},
			Version: "v1.2.3",
		}},
		Packages: []manifest.Resource{},
	})

	previousInstaller := ctxpmReleaseInstallHook
	defer func() { ctxpmReleaseInstallHook = previousInstaller }()
	ctxpmReleaseInstallHook = func(_ *App, _ context.Context, _ CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		if got := readFileForTest(t, entrypoint); got != original {
			t.Fatalf("entrypoint changed before locked release installation\n%s", got)
		}
		return nil, errors.New("simulated release download failure")
	}

	if _, err := New(root).Install(context.Background(), InstallOptions{Only: "ctxpm", CurrentVersion: "v1.0.0"}); err == nil {
		t.Fatal("Install() error = nil, want release failure")
	}
	if got := readFileForTest(t, entrypoint); got != original {
		t.Fatalf("entrypoint changed after failed locked release installation\n%s", got)
	}
}

func TestInstallRefreshesEntrypointFromCurrentCLIBundle(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm"), 0o755); err != nil {
		t.Fatal(err)
	}
	entrypoint := filepath.Join(root, ".ctxpm", "AGENTS.md")
	original := "Project notes\n\n<!-- ctxpm:begin -->\nstale\n<!-- ctxpm:end -->\n\nFooter\n"
	if err := os.WriteFile(entrypoint, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})

	if _, err := New(root).Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	want := "Project notes\n\n" + manifest.ManagedEntrypoint() + "\n\nFooter\n"
	if got := readFileForTest(t, entrypoint); got != want {
		t.Fatalf("entrypoint mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestUpdateAllowsCtxpmAsDependencyTargetAndRefreshesEntrypoint(t *testing.T) {
	for _, test := range []struct {
		name string
		opts UpdateOptions
	}{
		{name: "by name", opts: UpdateOptions{Names: []string{"ctxpm"}, CurrentVersion: "v1.0.0"}},
		{name: "all", opts: UpdateOptions{All: true, CurrentVersion: "v1.0.0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := newCtxpmSkillUpdateServer(t, "# updated ctxpm\n")
			defer server.Close()
			previousReleaseURL := ctxpmLatestReleaseURL
			ctxpmLatestReleaseURL = server.URL
			defer func() { ctxpmLatestReleaseURL = previousReleaseURL }()
			previousUpdater := ctxpmReleaseUpdateHook
			const releaseVersion = "v9.9.9"
			ctxpmReleaseUpdateHook = func(app *App, _ context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
				if !opts.Force {
					t.Error("ctxpm dependency updates must reinstall the authoritative release")
				}
				if _, err := manifest.UpdateResourceVersions(app.Root, map[string]string{"ctxpm": releaseVersion}); err != nil {
					return nil, err
				}
				resourceRoot := filepath.Join(app.Root, ".ctxpm/dependencies/skills/ctxpm")
				for relative, file := range bundledCtxpmSkillFiles {
					target := filepath.Join(resourceRoot, filepath.FromSlash(relative))
					if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
						return nil, err
					}
					if err := os.WriteFile(target, []byte(file.Content), file.Mode); err != nil {
						return nil, err
					}
				}
				activeCLI, err := currentExecutablePath()
				if err != nil {
					return nil, err
				}
				info, err := os.Stat(activeCLI)
				if err != nil {
					return nil, err
				}
				if err := copyFile(activeCLI, filepath.Join(resourceRoot, "cli", "ctxpm"), info.Mode()); err != nil {
					return nil, err
				}
				return &CtxpmReleaseUpdateResult{Status: "updated", CurrentVersion: opts.CurrentVersion, LatestVersion: opts.Version, Installed: true, BundleSynced: true}, nil
			}
			defer func() { ctxpmReleaseUpdateHook = previousUpdater }()
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".ctxpm"), 0o755); err != nil {
				t.Fatal(err)
			}
			entrypoint := filepath.Join(root, ".ctxpm", "AGENTS.md")
			if err := os.WriteFile(entrypoint, []byte("<!-- ctxpm:begin -->\nstale\n<!-- ctxpm:end -->\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			ctxpmResource := manifest.Resource{
				Name:    "ctxpm",
				Type:    "skill",
				Layout:  manifest.LayoutDir,
				Path:    ".ctxpm/dependencies/skills/ctxpm",
				Entry:   "SKILL.md",
				Source:  &manifest.Source{Type: "git", URL: "https://invalid.example/old-ctxpm.git", Path: "resources/skills/ctxpm", Entry: "SKILL.md"},
				Version: "0123456789abcdef0123456789abcdef01234567",
			}
			writeManifestForTest(t, root, &manifest.Manifest{
				Version:      manifest.CurrentManifestVersion,
				Project:      manifest.Project{Name: "sample"},
				Agents:       []string{"generic"},
				Dependencies: []manifest.Resource{ctxpmResource},
				Packages:     []manifest.Resource{},
			})

			result, err := New(root).Update(context.Background(), test.opts)
			if err != nil {
				t.Fatalf("Update() error = %v", err)
			}
			if len(result.Applied) != 1 || result.Applied[0].Name != "ctxpm" {
				t.Fatalf("Update() result = %+v", result)
			}
			if result.Applied[0].Kind != "release" {
				t.Fatalf("Update() action kind = %q, want release", result.Applied[0].Kind)
			}
			updatedManifest, _, err := manifest.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			updatedCtxpm, ok := findDependency(updatedManifest.Dependencies, "ctxpm")
			if !ok || updatedCtxpm.Version != releaseVersion {
				t.Fatalf("ctxpm release version was overwritten: %+v", updatedCtxpm)
			}
			if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/skills/ctxpm/SKILL.md")); got != bundledCtxpmSkillFiles["SKILL.md"].Content {
				t.Fatalf("updated ctxpm skill = %q", got)
			}
			if got := readFileForTest(t, entrypoint); got != manifest.ManagedEntrypoint() {
				t.Fatalf("entrypoint was not refreshed from the active CLI bundle\n%s", got)
			}
			activeCLI, err := currentExecutablePath()
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyProjectLocalCLI(activeCLI, root); err != nil {
				t.Fatalf("project-local CLI was not preserved: %v", err)
			}
		})
	}
}

func TestCheckUpdatesReportsCtxpmAsUnifiedDependency(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
	}))
	defer server.Close()
	previousURL := ctxpmLatestReleaseURL
	ctxpmLatestReleaseURL = server.URL
	defer func() { ctxpmLatestReleaseURL = previousURL }()

	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:    "ctxpm",
				Type:    "skill",
				Layout:  manifest.LayoutDir,
				Path:    ".ctxpm/dependencies/skills/ctxpm",
				Entry:   "SKILL.md",
				Source:  &manifest.Source{Type: "git", URL: "https://invalid.example/ctxpm.git", Path: "resources/skills/ctxpm", Entry: "SKILL.md"},
				Version: "v0.9.0",
			},
		},
		Packages: []manifest.Resource{},
	})

	result, err := New(root).CheckUpdates(context.Background(), CheckUpdatesOptions{Force: true, CurrentVersion: "v1.0.0"})
	if err != nil {
		t.Fatalf("CheckUpdates() error = %v", err)
	}
	if len(result.Dependencies) != 1 || result.Dependencies[0].Name != "ctxpm" {
		t.Fatalf("ctxpm should be reported as one unified dependency: %+v", result.Dependencies)
	}
	ctxpm := result.Dependencies[0]
	if ctxpm.CurrentVersion != "v0.9.0" || ctxpm.LatestVersion != "v1.0.0" || ctxpm.Status != "update_available" || len(ctxpm.Components) != 4 {
		t.Fatalf("CheckUpdates() ctxpm = %+v", ctxpm)
	}
}

func TestCheckUpdatesHonorsIncludeSelfFalse(t *testing.T) {
	root := t.TempDir()
	disabled := false
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		UpdatePolicy: manifest.UpdatePolicy{IncludeSelf: &disabled},
		Dependencies: []manifest.Resource{
			{
				Name:    "ctxpm",
				Type:    "skill",
				Layout:  manifest.LayoutDir,
				Path:    ".ctxpm/dependencies/skills/ctxpm",
				Entry:   "SKILL.md",
				Source:  &manifest.Source{Type: "git", URL: "https://invalid.example/ctxpm.git", Path: "resources/skills/ctxpm", Entry: "SKILL.md"},
				Version: "old",
			},
		},
		Packages: []manifest.Resource{},
	})

	result, err := New(root).CheckUpdates(context.Background(), CheckUpdatesOptions{Force: true, CurrentVersion: "v1.0.0"})
	if err != nil {
		t.Fatalf("CheckUpdates() error = %v", err)
	}
	if len(result.Dependencies) != 0 {
		t.Fatalf("CheckUpdates() should omit the ctxpm release unit: %+v", result)
	}
}

func TestCheckUpdatesRechecksLocalSelfBundleWhenRemoteResultIsCached(t *testing.T) {
	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{{
			Name: "ctxpm", Type: "skill", Layout: manifest.LayoutDir,
			Path: ".ctxpm/dependencies/skills/ctxpm", Entry: "SKILL.md",
			Source: &manifest.Source{Type: "git", URL: "https://example.invalid/ctxpm.git", Path: "resources/skills/ctxpm", Entry: "SKILL.md"},
		}},
		Packages: []manifest.Resource{},
	})
	statePath := filepath.Join(root, ".ctxpm", "state", "update-checks.json")
	m, _, err := manifest.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeCheckState(statePath, &CheckUpdatesResult{
		cacheFingerprint: checkManifestFingerprint(m, loadInstallState(root)),
		Status:           "checked",
		CheckedAt:        time.Now().UTC().Format(time.RFC3339),
		Dependencies: []DependencyUpdate{{
			Name: "ctxpm", Type: "skill", Path: ".ctxpm/dependencies/skills/ctxpm", SourceType: "release",
			Status: "up_to_date", CurrentVersion: "v1.0.0", LatestVersion: "v1.0.0",
			Components: []CtxpmReleaseComponentCheck{{Name: "cli", Status: "up_to_date"}, {Name: "skill", Status: "up_to_date"}, {Name: "entrypoint", Status: "up_to_date"}, {Name: "wrapper", Status: "up_to_date"}},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	result, err := New(root).CheckUpdates(context.Background(), CheckUpdatesOptions{CurrentVersion: "v1.0.0"})
	if err != nil {
		t.Fatalf("CheckUpdates() error = %v", err)
	}
	if result.Status != "not_due" || len(result.Dependencies) != 1 || result.Dependencies[0].Status != "update_available" {
		t.Fatalf("CheckUpdates() result = %+v", result)
	}
	entrypointStatus := ""
	for _, component := range result.Dependencies[0].Components {
		if component.Name == "entrypoint" {
			entrypointStatus = component.Status
		}
	}
	if entrypointStatus != "missing" {
		t.Fatalf("cached check entrypoint status = %q, want missing", entrypointStatus)
	}
}

func TestUpdateRefreshesManagedEntrypointBlocks(t *testing.T) {
	root := t.TempDir()
	server := newSingleFileUpdateServer(t, "/reviewer.md", "# reviewer\n")
	defer server.Close()

	entrypoint := filepath.Join(root, "AGENTS.md")
	original := "Intro\n\n<!-- ctxpm:begin agent=generic -->\nold instructions\n<!-- ctxpm:end -->\n\nFooter\n"
	if err := os.WriteFile(entrypoint, []byte(original), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "reviewer",
				Type:   "rule",
				Layout: manifest.LayoutFile,
				Path:   ".ctxpm/dependencies/rules/reviewer.md",
				Entry:  "reviewer.md",
				Source: &manifest.Source{
					Type:  "url",
					URL:   server.URL + "/reviewer.md",
					Entry: "reviewer.md",
				},
				Version:       "sha256:stale",
				Compatibility: []string{".agents/rules/reviewer.md"},
			},
		},
		Packages: []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"generic": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	app := New(root)
	result, err := app.Update(context.Background(), UpdateOptions{Names: []string{"reviewer"}})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if result.Status != "applied" {
		t.Fatalf("Update() status = %q", result.Status)
	}

	got := readFileForTest(t, entrypoint)
	want := "Intro\n\n" + manifest.ManagedEntrypoint() + "\n\nFooter\n"
	if got != want {
		t.Fatalf("entrypoint mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Dependencies[0].Version == "sha256:stale" {
		t.Fatalf("dependency version was not updated")
	}
}

func TestUpdateRefreshesAllManagedEntrypoints(t *testing.T) {
	root := t.TempDir()
	server := newSingleFileUpdateServer(t, "/reviewer.md", "# reviewer\n")
	defer server.Close()

	// New-world setup: source file lives in .ctxpm/, root AGENTS.md is a symlink.
	sourceDir := filepath.Join(root, ".ctxpm")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	sourcePath := filepath.Join(sourceDir, "AGENTS.md")
	sourceBody := "Intro\n\n<!-- ctxpm:begin -->\nshared instructions\n<!-- ctxpm:end -->\n\nFooter\n"
	if err := os.WriteFile(sourcePath, []byte(sourceBody), 0o644); err != nil {
		t.Fatalf("WriteFile(.ctxpm/AGENTS.md) error = %v", err)
	}
	// AGENTS.md and CLAUDE.md at root are symlinks pointing to the source.
	if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatalf("Symlink(AGENTS.md) error = %v", err)
	}
	if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("Symlink(CLAUDE.md) error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic", "claude-code"},
		Dependencies: []manifest.Resource{
			{
				Name:   "reviewer",
				Type:   "rule",
				Layout: manifest.LayoutFile,
				Path:   ".ctxpm/dependencies/rules/reviewer.md",
				Entry:  "reviewer.md",
				Source: &manifest.Source{
					Type:  "url",
					URL:   server.URL + "/reviewer.md",
					Entry: "reviewer.md",
				},
				Version:       "sha256:stale",
				Compatibility: []string{".agents/rules/reviewer.md"},
			},
		},
		Packages: []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"generic":     {File: "AGENTS.md", Mode: "managed"},
			"claude-code": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	app := New(root)
	if _, err := app.Update(context.Background(), UpdateOptions{Names: []string{"reviewer"}}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	got := readFileForTest(t, filepath.Join(root, ".ctxpm", "AGENTS.md"))
	want := "Intro\n\n" + manifest.ManagedEntrypoint() + "\n\nFooter\n"
	if got != want {
		t.Fatalf(".ctxpm/AGENTS.md mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// Root AGENTS.md and CLAUDE.md remain valid symlinks pointing to the source.
	if target, err := os.Readlink(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("Readlink() error = %v", err)
	} else if target != ".ctxpm/AGENTS.md" {
		t.Fatalf("CLAUDE.md symlink target = %q", target)
	}
}

func TestUpdateRunsInstallAfterManifestRefresh(t *testing.T) {
	root := t.TempDir()
	server := newSingleFileUpdateServer(t, "/reviewer.md", "# reviewer\n")
	defer server.Close()

	packagePath := ".ctxpm/packages/rules/project-review.md"
	if err := os.MkdirAll(filepath.Join(root, ".ctxpm/packages/rules"), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(packagePath)), []byte("project review\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	app := New(root)
	latest, err := app.resolveLatestVersion(context.Background(), manifest.Resource{
		Name:   "reviewer",
		Type:   "rule",
		Layout: manifest.LayoutFile,
		Path:   ".ctxpm/dependencies/rules/reviewer.md",
		Entry:  "reviewer.md",
		Source: &manifest.Source{
			Type:  "url",
			URL:   server.URL + "/reviewer.md",
			Entry: "reviewer.md",
		},
	})
	if err != nil {
		t.Fatalf("resolveLatestVersion() error = %v", err)
	}

	entrypoint := filepath.Join(root, "AGENTS.md")
	original := "Intro\n\n<!-- ctxpm:begin agent=generic -->\nold instructions\n<!-- ctxpm:end -->\n\nFooter\n"
	if err := os.WriteFile(entrypoint, []byte(original), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "reviewer",
				Type:   "rule",
				Layout: manifest.LayoutFile,
				Path:   ".ctxpm/dependencies/rules/reviewer.md",
				Entry:  "reviewer.md",
				Source: &manifest.Source{
					Type:  "url",
					URL:   server.URL + "/reviewer.md",
					Entry: "reviewer.md",
				},
				Version:       latest,
				Compatibility: []string{".agents/rules/reviewer.md"},
			},
		},
		Packages: []manifest.Resource{
			{
				Name:          "project-review",
				Type:          "rule",
				Layout:        manifest.LayoutFile,
				Path:          packagePath,
				Entry:         "project-review.md",
				Compatibility: []string{".agents/rules/project-review.md"},
			},
		},
		Entrypoints: map[string]manifest.Entrypoint{
			"generic": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	if _, err := app.Update(context.Background(), UpdateOptions{Names: []string{"reviewer"}}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if got := readFileForTest(t, entrypoint); got != "Intro\n\n"+manifest.ManagedEntrypoint()+"\n\nFooter\n" {
		t.Fatalf("entrypoint mismatch\n--- got ---\n%s", got)
	}
	if target, err := os.Readlink(filepath.Join(root, ".agents", "rules", "project-review.md")); err != nil {
		t.Fatalf("Readlink() error = %v", err)
	} else if target != "../../.ctxpm/packages/rules/project-review.md" {
		t.Fatalf("compat symlink = %q", target)
	}
}

func TestUpdateRepairsDamagedManagedBlockDuringInstall(t *testing.T) {
	root := t.TempDir()
	server := newSingleFileUpdateServer(t, "/reviewer.md", "# reviewer\n")
	defer server.Close()

	// Write damaged block at root; seedCanonicalEntrypoint will move it to .ctxpm/AGENTS.md.
	setupPath := filepath.Join(root, "AGENTS.md")
	original := "Intro\n\n<!-- ctxpm:begin agent=generic -->\nold instructions\n"
	if err := os.WriteFile(setupPath, []byte(original), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{
			{
				Name:   "reviewer",
				Type:   "rule",
				Layout: manifest.LayoutFile,
				Path:   ".ctxpm/dependencies/rules/reviewer.md",
				Entry:  "reviewer.md",
				Source: &manifest.Source{
					Type:  "url",
					URL:   server.URL + "/reviewer.md",
					Entry: "reviewer.md",
				},
				Version:       "sha256:stale",
				Compatibility: []string{".agents/rules/reviewer.md"},
			},
		},
		Packages: []manifest.Resource{},
		Entrypoints: map[string]manifest.Entrypoint{
			"generic": {File: "AGENTS.md", Mode: "managed"},
		},
	})

	app := New(root)
	if _, err := app.Update(context.Background(), UpdateOptions{Names: []string{"reviewer"}}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	movedPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
	want := "Intro\n\n" + manifest.ManagedEntrypoint() + "\n"
	if got := readFileForTest(t, movedPath); got != want {
		t.Fatalf("damaged entrypoint was not repaired\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func newSingleFileUpdateServer(t *testing.T, path, content string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
}

func newCtxpmSkillUpdateServer(t *testing.T, skillContent string) *httptest.Server {
	t.Helper()
	files := map[string]string{
		"/SKILL.md":      skillContent,
		"/ctxpm-yaml.md": "# ctxpm.yaml\n",
		"/cli/README.md": "# ctxpm CLI\n",
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`))
			return
		}
		content, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
}

func writeManifestForTest(t *testing.T, root string, m *manifest.Manifest) {
	t.Helper()
	if m.Dependencies == nil {
		m.Dependencies = []manifest.Resource{}
	}
	if m.Packages == nil {
		m.Packages = []manifest.Resource{}
	}
	if _, err := manifest.Save(root, m); err != nil {
		t.Fatalf("manifest.Save() error = %v", err)
	}
}

func containsIssue(issues []string, want string) bool {
	for _, issue := range issues {
		if strings.Contains(issue, want) {
			return true
		}
	}
	return false
}

func readFileForTest(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	return string(data)
}

func readRepoFileForTest(t *testing.T, relative string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(relative))
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", relative, err)
	}
	return string(data)
}

func initGitRepoForTest(t *testing.T, root string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", root},
		{"-C", root, "config", "user.email", "test@example.com"},
		{"-C", root, "config", "user.name", "Test"},
	} {
		out, err := runGit(context.Background(), args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}
