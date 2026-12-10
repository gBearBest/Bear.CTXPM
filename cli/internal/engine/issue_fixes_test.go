package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/source"
)

func TestDetectEnrolledAgentMissingInstallReturnsInstallRequired(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "antigravity"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	// Simulate pulling a commit that adds a dependency not yet installed locally.
	m, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	dep := manifest.Resource{
		Name:   "macos-direct-release",
		Type:   "skill",
		Layout: manifest.LayoutDir,
		Path:   ".ctxpm/dependencies/skills/macos-direct-release",
		Entry:  "SKILL.md",
		Source: &manifest.Source{
			Type:  "git",
			URL:   "https://github.com/example/skills.git",
			Path:  "skills/macos-direct-release",
			Entry: "SKILL.md",
		},
		Version: "0123456789abcdef0123456789abcdef01234567",
	}
	m.Dependencies = append(m.Dependencies, dep)
	writeManifestForTest(t, root, m)

	result, err := app.Detect(DetectOptions{Agent: "antigravity"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Status != "install_required" {
		t.Fatalf("Detect() status = %q, want install_required", result.Status)
	}
	e := result.AgentEnrollment
	if e == nil {
		t.Fatalf("expected AgentEnrollment to be set")
	}
	if !e.Enrolled || !e.EntrypointOK {
		t.Fatalf("expected Enrolled and EntrypointOK to be true, got %+v", e)
	}
	if e.ResourcesOK || e.CompatibilityOK {
		t.Fatalf("expected ResourcesOK=false and CompatibilityOK=false, got %+v", e)
	}
	if e.Suggestion != "ctxpm install" {
		t.Fatalf("Suggestion = %q, want ctxpm install", e.Suggestion)
	}
	if !containsIssue(e.MissingResources, dep.Path) {
		t.Fatalf("MissingResources = %v, want %q", e.MissingResources, dep.Path)
	}
	if !containsIssue(e.MissingLinks, ".antigravity/skills/macos-direct-release") {
		t.Fatalf("MissingLinks = %v, want .antigravity/skills/macos-direct-release", e.MissingLinks)
	}
	text := result.Text()
	if !strings.Contains(text, "run: ctxpm install") || strings.Contains(text, "ctxpm init") {
		t.Fatalf("unexpected Detect().Text():\n%s", text)
	}
	if !strings.Contains(text, "missing resource: "+dep.Path) || !strings.Contains(text, "missing compatibility link: .antigravity/skills/macos-direct-release") {
		t.Fatalf("Detect().Text() missing concrete items:\n%s", text)
	}

	// Create canonical resource on disk in non-Git dir: enrolled agent silently
	// auto-creates the missing compatibility symlink and reports clean.
	depDir := filepath.Join(root, filepath.FromSlash(dep.Path))
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "SKILL.md"), []byte("# release\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	autoCreatedResult, err := app.Detect(DetectOptions{Agent: "antigravity"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if autoCreatedResult.Status != "clean" {
		t.Fatalf("Detect() status = %q, want clean", autoCreatedResult.Status)
	}
	if !autoCreatedResult.AgentEnrollment.ResourcesOK || !autoCreatedResult.AgentEnrollment.CompatibilityOK {
		t.Fatalf("unexpected enrollment state: %+v", autoCreatedResult.AgentEnrollment)
	}
	if !containsIssue(autoCreatedResult.AgentEnrollment.AutoCreatedLinks, ".antigravity/skills/macos-direct-release") {
		t.Fatalf("AutoCreatedLinks = %v, want .antigravity/skills/macos-direct-release", autoCreatedResult.AgentEnrollment.AutoCreatedLinks)
	}
	if target, err := os.Readlink(filepath.Join(root, ".antigravity", "skills", "macos-direct-release")); err != nil {
		t.Fatalf("Readlink() error = %v", err)
	} else if filepath.ToSlash(target) != "../../.ctxpm/dependencies/skills/macos-direct-release" {
		t.Fatalf("symlink target = %q", target)
	}
}

func TestDetectAutoCreatesSafeCompatibilityLinksInGitRepo(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "antigravity"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	// Prepare a skill whose compatibility directory (.antigravity/skills/) IS ignored,
	// and a rule whose compatibility directory (.antigravity/rules/) is NOT ignored.
	skillDir := filepath.Join(root, ".ctxpm", "packages", "skills", "local-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ruleDir := filepath.Join(root, ".ctxpm", "packages", "rules")
	if err := os.MkdirAll(ruleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ruleDir, "sec.md"), []byte("# rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, _, err := manifest.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	m.Packages = append(m.Packages,
		manifest.Resource{
			Name:   "local-skill",
			Type:   "skill",
			Layout: manifest.LayoutDir,
			Path:   ".ctxpm/packages/skills/local-skill",
			Entry:  "SKILL.md",
		},
		manifest.Resource{
			Name:   "sec",
			Type:   "rule",
			Layout: manifest.LayoutFile,
			Path:   ".ctxpm/packages/rules/sec.md",
			Entry:  "sec.md",
		},
	)
	writeManifestForTest(t, root, m)

	// Explicitly add .antigravity/skills/ to .gitignore, and ensure .antigravity/rules/ is absent.
	gitignorePath := filepath.Join(root, ".gitignore")
	if _, err := ensureGitignoreRules(gitignorePath, []string{".antigravity/skills/"}); err != nil {
		t.Fatal(err)
	}
	if out, err := runGit(context.Background(), "-C", root, "add", "."); err != nil {
		t.Fatalf("git add error = %v\n%s", err, out)
	}
	if out, err := runGit(context.Background(), "-C", root, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit error = %v\n%s", err, out)
	}

	// Run Detect for enrolled antigravity:
	// - gitignored .antigravity/skills/local-skill MUST be auto-created silently
	// - non-ignored .antigravity/rules/sec.md MUST NOT be created and must remain install_required
	res, err := app.Detect(DetectOptions{Agent: "antigravity"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if res.Status != "install_required" {
		t.Fatalf("Detect() status = %q, want install_required", res.Status)
	}
	if !containsIssue(res.AgentEnrollment.AutoCreatedLinks, ".antigravity/skills/local-skill") {
		t.Fatalf("AutoCreatedLinks = %v, want .antigravity/skills/local-skill", res.AgentEnrollment.AutoCreatedLinks)
	}
	if _, err := os.Lstat(filepath.Join(root, ".antigravity", "skills", "local-skill")); err != nil {
		t.Fatalf("expected gitignored link to be auto-created: %v", err)
	}
	if !containsIssue(res.AgentEnrollment.MissingLinks, ".antigravity/rules/sec.md") {
		t.Fatalf("MissingLinks = %v, want .antigravity/rules/sec.md", res.AgentEnrollment.MissingLinks)
	}
	if _, err := os.Lstat(filepath.Join(root, ".antigravity", "rules", "sec.md")); !os.IsNotExist(err) {
		t.Fatalf("expected non-gitignored link not to be created, stat err = %v", err)
	}
	// Working tree must remain completely clean.
	gitStatus, err := runGit(context.Background(), "-C", root, "status", "--porcelain")
	if err != nil {
		t.Fatalf("git status error = %v", err)
	}
	if strings.TrimSpace(gitStatus) != "" {
		t.Fatalf("expected clean git status after Detect, got:\n%s", gitStatus)
	}

	// Unenrolled agent must NEVER auto-create links even when gitignored.
	if _, err := ensureGitignoreRules(gitignorePath, []string{".agents/skills/"}); err != nil {
		t.Fatal(err)
	}
	unenrolledRes, err := app.Detect(DetectOptions{Agent: "codex"})
	if err != nil {
		t.Fatalf("Detect(codex) error = %v", err)
	}
	if unenrolledRes.Status != "agent_not_enrolled" {
		t.Fatalf("Detect(codex) status = %q, want agent_not_enrolled", unenrolledRes.Status)
	}
	if len(unenrolledRes.AgentEnrollment.AutoCreatedLinks) != 0 {
		t.Fatalf("unenrolled agent should not auto-create links: %v", unenrolledRes.AgentEnrollment.AutoCreatedLinks)
	}
	if _, err := os.Lstat(filepath.Join(root, ".agents", "skills", "local-skill")); !os.IsNotExist(err) {
		t.Fatalf("unenrolled agent link should not exist, err = %v", err)
	}
}

func TestDetectUnenrolledAndMissingEntrypointReturnsAgentNotEnrolled(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "antigravity"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	// Unenrolled agent.
	unenrolled, err := app.Detect(DetectOptions{Agent: "codex"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if unenrolled.Status != "agent_not_enrolled" {
		t.Fatalf("Detect(codex) status = %q, want agent_not_enrolled", unenrolled.Status)
	}
	if unenrolled.AgentEnrollment == nil || unenrolled.AgentEnrollment.Suggestion != "ctxpm init --agent codex" {
		t.Fatalf("AgentEnrollment = %+v", unenrolled.AgentEnrollment)
	}

	// Enrolled agent with missing entrypoint alias.
	if err := os.Remove(filepath.Join(root, "ANTIGRAVITY.md")); err != nil {
		t.Fatalf("Remove(ANTIGRAVITY.md) error = %v", err)
	}
	missingEntrypoint, err := app.Detect(DetectOptions{Agent: "antigravity"})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if missingEntrypoint.Status != "agent_not_enrolled" {
		t.Fatalf("Detect(antigravity) status = %q, want agent_not_enrolled", missingEntrypoint.Status)
	}
	if missingEntrypoint.AgentEnrollment == nil || missingEntrypoint.AgentEnrollment.Suggestion != "ctxpm init --agent antigravity" {
		t.Fatalf("AgentEnrollment = %+v", missingEntrypoint.AgentEnrollment)
	}
}

func TestValidateWarnsOnNonPortableSSHHostAlias(t *testing.T) {
	origResolver := source.SSHConfigHostName
	t.Cleanup(func() { source.SSHConfigHostName = origResolver })
	source.SSHConfigHostName = func(_ context.Context, host string) string {
		if host == "github-custom" {
			return "github.com"
		}
		return ""
	}

	setupRepoWithURL := func(t *testing.T, rawURL string) *ValidateResult {
		t.Helper()
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".ctxpm", "dependencies", "skills", "custom"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".ctxpm", "dependencies", "skills", "custom", "SKILL.md"), []byte("# skill\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".ctxpm", "AGENTS.md"), []byte(manifest.ManagedEntrypoint()), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, ".agents", "skills"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../../.ctxpm/dependencies/skills/custom", filepath.Join(root, ".agents", "skills", "custom")); err != nil {
			t.Fatal(err)
		}
		writeManifestForTest(t, root, &manifest.Manifest{
			Version: manifest.CurrentManifestVersion,
			Project: manifest.Project{Name: "sample"},
			Agents:  []string{"generic"},
			Dependencies: []manifest.Resource{
				{
					Name:   "custom",
					Type:   "skill",
					Layout: manifest.LayoutDir,
					Path:   ".ctxpm/dependencies/skills/custom",
					Entry:  "SKILL.md",
					Source: &manifest.Source{
						Type:  "git",
						URL:   rawURL,
						Path:  "skills/custom",
						Entry: "SKILL.md",
					},
					Version: "0123456789abcdef0123456789abcdef01234567",
				},
			},
		})
		res, err := New(root).Validate()
		if err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		return res
	}

	warnRes := setupRepoWithURL(t, "git@github-custom:org/repo.git")
	if !warnRes.OK {
		t.Fatalf("Validate() OK = false, issues = %v", warnRes.Issues)
	}
	if len(warnRes.Warnings) != 1 || !strings.Contains(warnRes.Warnings[0], "github-custom") {
		t.Fatalf("Validate() warnings = %v, want warning for github-custom", warnRes.Warnings)
	}
	if !strings.Contains(warnRes.Text(), "Warnings:") {
		t.Fatalf("Validate().Text() missing Warnings section:\n%s", warnRes.Text())
	}

	for _, portableURL := range []string{
		"https://github.com/org/repo.git",
		"git@github.com:org/repo.git",
	} {
		cleanRes := setupRepoWithURL(t, portableURL)
		if !cleanRes.OK || len(cleanRes.Warnings) != 0 {
			t.Fatalf("Validate(%q) OK=%v warnings=%v, want OK with no warnings", portableURL, cleanRes.OK, cleanRes.Warnings)
		}
		if cleanRes.Text() != "Validation succeeded.\n" {
			t.Fatalf("Validate(%q).Text() = %q", portableURL, cleanRes.Text())
		}
	}
}

func TestApplyAddSSHPortabilityAndNormalizeURL(t *testing.T) {
	origResolver := source.SSHConfigHostName
	t.Cleanup(func() { source.SSHConfigHostName = origResolver })
	source.SSHConfigHostName = func(_ context.Context, host string) string {
		if host == "github-bear01001" {
			return "github.com"
		}
		return ""
	}

	res := manifest.Resource{
		Name: "assets",
		Source: &manifest.Source{
			Type: "git",
			URL:  "git@github-bear01001:BearD01001/AgentAssets.git",
		},
	}
	warnings := applyAddSSHPortability(context.Background(), &res, false)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "--normalize-url") || !strings.Contains(warnings[0], "git@github.com:BearD01001/AgentAssets.git") {
		t.Fatalf("warnings = %v", warnings)
	}
	if res.Source.URL != "git@github-bear01001:BearD01001/AgentAssets.git" {
		t.Fatalf("URL unexpectedly modified: %q", res.Source.URL)
	}

	warningsNormalized := applyAddSSHPortability(context.Background(), &res, true)
	if len(warningsNormalized) != 0 {
		t.Fatalf("expected no warnings after normalize, got %v", warningsNormalized)
	}
	if res.Source.URL != "git@github.com:BearD01001/AgentAssets.git" {
		t.Fatalf("normalized URL = %q, want git@github.com:BearD01001/AgentAssets.git", res.Source.URL)
	}
}

func TestDecorateGitSSHError(t *testing.T) {
	rawErr := errors.New("git clone ... failed: ssh: Could not resolve hostname github-bear01001: nodename nor servname provided, or not known")
	decorated := decorateGitSSHError("git@github-bear01001:BearD01001/AgentAssets.git", rawErr)
	if !strings.Contains(decorated.Error(), `hint: "github-bear01001" looks like a machine-local ~/.ssh/config alias`) {
		t.Fatalf("decorated error = %v", decorated)
	}

	httpsErr := decorateGitSSHError("https://github.com/BearD01001/AgentAssets.git", rawErr)
	if httpsErr.Error() != rawErr.Error() {
		t.Fatalf("HTTPS URL error should not get SSH alias hint, got %v", httpsErr)
	}
}

func TestDoctorAndInstallPruneOrphanedCtxpmSymlinks(t *testing.T) {
	root := t.TempDir()
	pkgDir := filepath.Join(root, ".ctxpm", "packages", "skills", "macos-direct-release")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "SKILL.md"), []byte("# release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ctxpm", "AGENTS.md"), []byte(manifest.ManagedEntrypoint()), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"AGENTS.md", "ANTIGRAVITY.md"} {
		if err := os.Symlink(".ctxpm/AGENTS.md", filepath.Join(root, alias)); err != nil {
			t.Fatal(err)
		}
	}
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic", "antigravity"},
		Packages: []manifest.Resource{
			{
				Name:   "macos-direct-release",
				Type:   "skill",
				Layout: manifest.LayoutDir,
				Path:   ".ctxpm/packages/skills/macos-direct-release",
				Entry:  "SKILL.md",
			},
		},
	})

	app := New(root)
	if _, err := app.Install(context.Background(), InstallOptions{}); err != nil {
		t.Fatalf("initial Install() error = %v", err)
	}

	// Create dangling orphaned symlinks (simulating removed package typence-release).
	for _, linkRel := range []string{
		".agents/skills/typence-release",
		".antigravity/skills/typence-release",
	} {
		if err := os.Symlink("../../.ctxpm/packages/skills/typence-release", filepath.Join(root, filepath.FromSlash(linkRel))); err != nil {
			t.Fatal(err)
		}
	}

	// Create a non-dangling orphaned symlink pointing inside .ctxpm/.
	oldDepDir := filepath.Join(root, ".ctxpm", "dependencies", "skills", "old-dep")
	if err := os.MkdirAll(oldDepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.ctxpm/dependencies/skills/old-dep", filepath.Join(root, ".agents", "skills", "old-dep")); err != nil {
		t.Fatal(err)
	}

	// Create user-managed non-ctxpm symlinks (valid & dangling) and a regular directory.
	customTarget := filepath.Join(root, "custom", "user-skill")
	if err := os.MkdirAll(customTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	userLink := filepath.Join(root, ".agents", "skills", "user-skill")
	if err := os.Symlink("../../custom/user-skill", userLink); err != nil {
		t.Fatal(err)
	}
	userDangling := filepath.Join(root, ".agents", "skills", "user-dangling")
	if err := os.Symlink("../../custom/missing", userDangling); err != nil {
		t.Fatal(err)
	}
	userDir := filepath.Join(root, ".agents", "skills", "user-dir")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}

	docBefore, err := app.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() error = %v", err)
	}
	if docBefore.OK {
		t.Fatalf("Doctor() OK = true, want false for orphaned links")
	}
	if docBefore.CompatibilityLinks == nil || docBefore.CompatibilityLinks.OK || len(docBefore.CompatibilityLinks.Issues) != 3 {
		t.Fatalf("Doctor() CompatibilityLinks = %+v, want 3 issues", docBefore.CompatibilityLinks)
	}
	for _, want := range []string{
		".agents/skills/typence-release",
		".antigravity/skills/typence-release",
		".agents/skills/old-dep",
		"ctxpm install",
	} {
		if !strings.Contains(docBefore.Text(), want) {
			t.Fatalf("Doctor().Text() missing %q:\n%s", want, docBefore.Text())
		}
	}

	dryRunRes, err := app.Install(context.Background(), InstallOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Install(DryRun) error = %v", err)
	}
	if len(dryRunRes.RemovedLinks) != 3 || !strings.Contains(dryRunRes.Text(), "would remove stale link: .agents/skills/typence-release") {
		t.Fatalf("Install(DryRun) result = %+v\n%s", dryRunRes, dryRunRes.Text())
	}
	if _, err := os.Lstat(filepath.Join(root, ".agents", "skills", "typence-release")); err != nil {
		t.Fatalf("DryRun should not remove symlinks: %v", err)
	}

	installRes, err := app.Install(context.Background(), InstallOptions{})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(installRes.RemovedLinks) != 3 {
		t.Fatalf("RemovedLinks = %v, want 3 items", installRes.RemovedLinks)
	}
	if !strings.Contains(installRes.Text(), "removed stale link: .agents/skills/typence-release") {
		t.Fatalf("Install().Text() missing removed stale link log:\n%s", installRes.Text())
	}
	for _, removed := range []string{
		".agents/skills/typence-release",
		".antigravity/skills/typence-release",
		".agents/skills/old-dep",
	} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(removed))); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed, stat err = %v", removed, err)
		}
	}
	for _, preserved := range []string{
		".agents/skills/macos-direct-release",
		".antigravity/skills/macos-direct-release",
		".agents/skills/user-skill",
		".agents/skills/user-dangling",
		".agents/skills/user-dir",
	} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(preserved))); err != nil {
			t.Fatalf("expected %s to be preserved: %v", preserved, err)
		}
	}

	docAfter, err := app.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() after install error = %v", err)
	}
	if !docAfter.OK || docAfter.Text() != "Doctor status: ok\n" {
		t.Fatalf("Doctor() after install = %+v\n%s", docAfter, docAfter.Text())
	}
}
