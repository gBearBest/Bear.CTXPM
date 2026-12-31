package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestAddOmitsDefaultLatestVersionAndRecordsInstallState(t *testing.T) {
	remote := createLocalGitRepo(t, map[string]string{
		"skills/reviewer/SKILL.md": "# reviewer v1\n",
	})
	headCommit := gitOutputForTest(t, remote, "rev-parse", "HEAD")

	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version:      manifest.CurrentManifestVersion,
		Project:      manifest.Project{Name: "sample"},
		Agents:       []string{"generic"},
		Dependencies: []manifest.Resource{},
		Packages:     []manifest.Resource{},
	})

	app := New(root)
	result, err := app.Add(context.Background(), AddOptions{
		SourceURL:  remote,
		Type:       "skill",
		SourceType: "git",
		SourcePath: "skills/reviewer",
		Name:       "reviewer",
		Entry:      "SKILL.md",
	})
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if result.Resource.Version != "" {
		t.Fatalf("Add() resource version = %q, want empty (default latest)", result.Resource.Version)
	}

	raw := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))
	if strings.Contains(raw, headCommit) {
		t.Fatalf("ctxpm.yaml should not pin commit SHA %s:\n%s", headCommit, raw)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if len(loaded.Dependencies) != 1 || loaded.Dependencies[0].Version != "" || !loaded.Dependencies[0].IsLatestVersion() {
		t.Fatalf("loaded dependencies = %+v", loaded.Dependencies)
	}

	state := loadInstallState(root)
	if state.Dependencies["reviewer"].Version != headCommit {
		t.Fatalf("installed.json version = %q, want %q", state.Dependencies["reviewer"].Version, headCommit)
	}

	listed, err := app.List(ListOptions{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listed.Items) != 1 || listed.Items[0].Version != manifest.DefaultDependencyVersion {
		t.Fatalf("List() items = %+v, want version=%q", listed.Items, manifest.DefaultDependencyVersion)
	}
}

func TestLatestGitDependencyInstallSyncsAndKeepsManifestUnchanged(t *testing.T) {
	for _, declaredVersion := range []string{"", manifest.DefaultDependencyVersion} {
		name := "omitted"
		if declaredVersion != "" {
			name = declaredVersion
		}
		t.Run(name, func(t *testing.T) {
			remote := createLocalGitRepo(t, map[string]string{
				"skills/reviewer/SKILL.md": "# reviewer v1\n",
			})
			commit1 := gitOutputForTest(t, remote, "rev-parse", "HEAD")

			root := t.TempDir()
			writeManifestForTest(t, root, &manifest.Manifest{
				Version: manifest.CurrentManifestVersion,
				Project: manifest.Project{Name: "sample"},
				Agents:  []string{"generic"},
				Dependencies: []manifest.Resource{{
					Name:    "reviewer",
					Type:    "skill",
					Layout:  manifest.LayoutDir,
					Path:    ".ctxpm/dependencies/skills/reviewer",
					Entry:   "SKILL.md",
					Version: declaredVersion,
					Source: &manifest.Source{
						Type:  "git",
						URL:   remote,
						Path:  "skills/reviewer",
						Entry: "SKILL.md",
					},
				}},
				Packages: []manifest.Resource{},
			})

			app := New(root)
			first, err := app.Install(context.Background(), InstallOptions{Only: "reviewer"})
			if err != nil {
				t.Fatalf("first Install() error = %v", err)
			}
			if len(first.Actions) != 1 || first.Actions[0].Status != "installed" || first.Actions[0].Version != commit1 {
				t.Fatalf("first Install() actions = %+v, want installed at %s", first.Actions, commit1)
			}

			// Second install with no upstream change should report cached.
			second, err := app.Install(context.Background(), InstallOptions{Only: "reviewer"})
			if err != nil {
				t.Fatalf("second Install() error = %v", err)
			}
			if len(second.Actions) != 1 || second.Actions[0].Status != "cached" || second.Actions[0].Version != commit1 {
				t.Fatalf("second Install() actions = %+v, want cached at %s", second.Actions, commit1)
			}

			// Advance upstream and ensure install syncs to latest without rewriting ctxpm.yaml.
			commitFileInGitRepo(t, remote, "skills/reviewer/SKILL.md", "# reviewer v2\n", "update reviewer")
			commit2 := gitOutputForTest(t, remote, "rev-parse", "HEAD")

			third, err := app.Install(context.Background(), InstallOptions{Only: "reviewer"})
			if err != nil {
				t.Fatalf("third Install() error = %v", err)
			}
			if len(third.Actions) != 1 || third.Actions[0].Status != "installed" || third.Actions[0].Version != commit2 {
				t.Fatalf("third Install() actions = %+v, want installed at %s", third.Actions, commit2)
			}
			if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/skills/reviewer/SKILL.md")); got != "# reviewer v2\n" {
				t.Fatalf("installed content = %q, want v2", got)
			}

			loaded, _, err := manifest.Load(root)
			if err != nil {
				t.Fatalf("manifest.Load() error = %v", err)
			}
			if loaded.Dependencies[0].Version != declaredVersion {
				t.Fatalf("manifest version = %q, want preserved %q", loaded.Dependencies[0].Version, declaredVersion)
			}
			if state := loadInstallState(root); state.Dependencies["reviewer"].Version != commit2 {
				t.Fatalf("installed.json version = %q, want %q", state.Dependencies["reviewer"].Version, commit2)
			}
		})
	}
}

func TestLatestURLDependencyInstallCheckUpdatesAndUpdate(t *testing.T) {
	body := "# rule v1\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	hash1 := manifest.VersionPrefixSHA256 + hexSHA256([]byte("# rule v1\n"))
	hash2 := manifest.VersionPrefixSHA256 + hexSHA256([]byte("# rule v2\n"))

	root := t.TempDir()
	writeManifestForTest(t, root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
		Dependencies: []manifest.Resource{{
			Name:    "policy",
			Type:    "rule",
			Layout:  manifest.LayoutFile,
			Path:    ".ctxpm/dependencies/rules/policy.md",
			Entry:   "policy.md",
			Version: manifest.DefaultDependencyVersion,
			Source:  &manifest.Source{Type: "url", URL: server.URL + "/policy.md", Entry: "policy.md"},
		}},
		Packages: []manifest.Resource{},
	})

	app := New(root)
	if _, err := app.Install(context.Background(), InstallOptions{Only: "policy"}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	check1, err := app.CheckUpdates(context.Background(), CheckUpdatesOptions{Explicit: true, Force: true})
	if err != nil {
		t.Fatalf("CheckUpdates(1) error = %v", err)
	}
	if len(check1.Dependencies) != 1 || check1.Dependencies[0].Status != "up_to_date" || check1.Dependencies[0].CurrentVersion != hash1 {
		t.Fatalf("CheckUpdates(1) = %+v, want up_to_date at %s", check1.Dependencies, hash1)
	}

	body = "# rule v2\n"
	check2, err := app.CheckUpdates(context.Background(), CheckUpdatesOptions{Explicit: true, Force: true})
	if err != nil {
		t.Fatalf("CheckUpdates(2) error = %v", err)
	}
	if len(check2.Dependencies) != 1 || check2.Dependencies[0].Status != "update_available" ||
		check2.Dependencies[0].CurrentVersion != hash1 || check2.Dependencies[0].LatestVersion != hash2 {
		t.Fatalf("CheckUpdates(2) = %+v, want update_available %s -> %s", check2.Dependencies, hash1, hash2)
	}

	updated, err := app.Update(context.Background(), UpdateOptions{Names: []string{"policy"}})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if len(updated.Applied) != 1 || updated.Applied[0].CurrentVersion != hash1 || updated.Applied[0].LatestVersion != hash2 {
		t.Fatalf("Update() applied = %+v, want %s -> %s", updated.Applied, hash1, hash2)
	}
	if got := readFileForTest(t, filepath.Join(root, ".ctxpm/dependencies/rules/policy.md")); got != "# rule v2\n" {
		t.Fatalf("updated content = %q", got)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if loaded.Dependencies[0].Version != manifest.DefaultDependencyVersion {
		t.Fatalf("manifest version = %q, want %q", loaded.Dependencies[0].Version, manifest.DefaultDependencyVersion)
	}

	// Subsequent CheckUpdates without --force must not reuse stale cache from before Update.
	check3, err := app.CheckUpdates(context.Background(), CheckUpdatesOptions{Explicit: true})
	if err != nil {
		t.Fatalf("CheckUpdates(3) error = %v", err)
	}
	if len(check3.Dependencies) != 1 || check3.Dependencies[0].Status != "up_to_date" || check3.Dependencies[0].CurrentVersion != hash2 {
		t.Fatalf("CheckUpdates(3) = %+v, want up_to_date at %s", check3.Dependencies, hash2)
	}
}

func TestCtxpmLatestReleaseInstallAndCheckUpdates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.3"}`))
	}))
	defer server.Close()
	prevURL := ctxpmLatestReleaseURL
	ctxpmLatestReleaseURL = server.URL
	defer func() { ctxpmLatestReleaseURL = prevURL }()

	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "generic", CurrentVersion: "v1.2.3"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	if len(loaded.Dependencies) != 1 || loaded.Dependencies[0].Name != "ctxpm" || loaded.Dependencies[0].Version != "" {
		t.Fatalf("init ctxpm dep = %+v, want omitted version", loaded.Dependencies)
	}

	check, err := app.CheckUpdates(context.Background(), CheckUpdatesOptions{Explicit: true, Force: true, CurrentVersion: "v1.2.3"})
	if err != nil {
		t.Fatalf("CheckUpdates() error = %v", err)
	}
	if len(check.Dependencies) != 1 || check.Dependencies[0].Status != "up_to_date" || check.Dependencies[0].CurrentVersion != "v1.2.3" {
		t.Fatalf("CheckUpdates() = %+v, want up_to_date at v1.2.3", check.Dependencies)
	}

	installRes, err := app.Install(context.Background(), InstallOptions{Only: "ctxpm", CurrentVersion: "v1.2.3"})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if len(installRes.Actions) == 0 || installRes.Actions[0].Version != "v1.2.3" {
		t.Fatalf("Install() actions = %+v, want version v1.2.3", installRes.Actions)
	}
	loadedAfter, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() after install error = %v", err)
	}
	if loadedAfter.Dependencies[0].Version != "" {
		t.Fatalf("ctxpm version after install = %q, want omitted", loadedAfter.Dependencies[0].Version)
	}
}

func createLocalGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	initGitRepoForTest(t, repo)
	for relPath, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitOutputForTest(t, repo, "add", ".")
	gitOutputForTest(t, repo, "commit", "-m", "initial commit")
	return repo
}

func gitOutputForTest(t *testing.T, repo string, args ...string) string {
	t.Helper()
	all := append([]string{"-C", repo}, args...)
	out, err := runGit(context.Background(), all...)
	if err != nil {
		t.Fatalf("git %v error = %v", args, err)
	}
	return strings.TrimSpace(out)
}

func commitFileInGitRepo(t *testing.T, repo, relPath, content, msg string) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOutputForTest(t, repo, "add", relPath)
	gitOutputForTest(t, repo, "commit", "-m", msg)
}
