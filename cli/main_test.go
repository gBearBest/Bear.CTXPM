package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/engine"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestRunUpdatePrintsPartialJSONAndReturnsError(t *testing.T) {
	var second atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/second.md" && second.Add(1) > 1 {
			http.Error(w, "unavailable", 503)
			return
		}
		_, _ = w.Write([]byte("new"))
	}))
	defer server.Close()
	root := t.TempDir()
	deps := []manifest.Resource{}
	for _, name := range []string{"first", "second", "third"} {
		deps = append(deps, manifest.Resource{Name: name, Type: "rule", Layout: manifest.LayoutFile, Path: ".ctxpm/dependencies/rules/" + name + ".md", Entry: name + ".md", Source: &manifest.Source{Type: "url", URL: server.URL + "/" + name + ".md", Entry: name + ".md"}, Version: "sha256:old"})
	}
	if _, err := manifest.Save(root, &manifest.Manifest{Version: manifest.CurrentManifestVersion, Project: manifest.Project{Name: "sample"}, Dependencies: deps}); err != nil {
		t.Fatal(err)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	err = runUpdate(engine.New(root), []string{"--all", "--json"})
	os.Stdout = previous
	_ = write.Close()
	data, readErr := io.ReadAll(read)
	_ = read.Close()
	if err == nil || readErr != nil {
		t.Fatalf("err=%v read=%v", err, readErr)
	}
	var result engine.UpdateResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("invalid json %q: %v", data, err)
	}
	if result.Status != "partial" || len(result.Applied) != 1 || len(result.Skipped) != 2 || result.Skipped[0].Status != "failed" || result.Skipped[1].Status != "not_run" {
		t.Fatalf("result=%+v", result)
	}
}

func TestRunManifestCapabilities(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	err = run([]string{"manifest", "capabilities", "--json"})
	os.Stdout = previous
	_ = write.Close()
	output, readErr := io.ReadAll(read)
	_ = read.Close()
	if err != nil || readErr != nil {
		t.Fatal(err, readErr)
	}
	var result engine.ManifestCapabilities
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatal(err)
	}
	if result.Version == "" || len(result.Schemas) != 2 || result.Schemas[1] != "2.0" {
		t.Fatalf("%+v", result)
	}
}

func TestRunAddSkillFlagDefaultsTypeToSkill(t *testing.T) {
	repoDir := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	skillDir := filepath.Join(repoDir, "skills", "alpha")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	root := t.TempDir()
	if _, err := manifest.Save(root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
	}); err != nil {
		t.Fatal(err)
	}

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	err = runAdd(engine.New(root), []string{repoDir, "--skill", "alpha", "--json"})
	os.Stdout = previous
	_ = write.Close()
	output, readErr := io.ReadAll(read)
	_ = read.Close()
	if err != nil || readErr != nil {
		t.Fatalf("runAdd() err=%v readErr=%v", err, readErr)
	}
	var result engine.AddResult
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("invalid json %q: %v", output, err)
	}
	if result.Resource.Name != "alpha" || result.Resource.Type != "skill" || result.Resource.Source.Path != "skills/alpha" {
		t.Fatalf("result=%+v", result)
	}
}

func TestRunAddShorthandWithoutSkillRequiresType(t *testing.T) {
	root := t.TempDir()
	err := runAdd(engine.New(root), []string{"owner/repo"})
	if err == nil || !strings.Contains(err.Error(), "--type is required") {
		t.Fatalf("err = %v, want '--type is required'", err)
	}
}

func TestRunHooksApplyInteractiveModes(t *testing.T) {
	setupRepo := func(t *testing.T) (string, *engine.App) {
		t.Helper()
		root := t.TempDir()
		for _, args := range [][]string{
			{"init"},
			{"config", "user.email", "test@example.com"},
			{"config", "user.name", "Test User"},
		} {
			cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		if _, err := manifest.Save(root, &manifest.Manifest{
			Version: manifest.CurrentManifestVersion,
			Project: manifest.Project{Name: "sample"},
			Agents:  []string{"generic", "claude-code"},
		}); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "ctxpm.yaml"}, {"commit", "-m", "init"}} {
			cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		app := engine.New(root)
		if err := app.RunHookInstall(context.Background(), engine.HookInstallOptions{Hook: "post-checkout"}); err != nil {
			t.Fatalf("RunHookInstall() error = %v", err)
		}
		return root, app
	}

	t.Run("cancel keeps workspace clean and pending intact", func(t *testing.T) {
		root, app := setupRepo(t)
		var promptOut bytes.Buffer
		if err := runHooksApply(app, nil, strings.NewReader("n\n"), &promptOut); err != nil {
			t.Fatalf("runHooksApply(n) error = %v", err)
		}
		if !strings.Contains(promptOut.String(), "Apply these changes to the git workspace?") {
			t.Fatalf("prompt output = %q", promptOut.String())
		}
		if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
			t.Fatalf("AGENTS.md should not exist after cancel, err=%v", err)
		}
		pending, err := app.HookPendingChanges()
		if err != nil || len(pending) == 0 {
			t.Fatalf("pending changes should remain after cancel: %+v err=%v", pending, err)
		}
	})

	t.Run("select applies chosen file only", func(t *testing.T) {
		root, app := setupRepo(t)
		pending, err := app.HookPendingChanges()
		if err != nil || len(pending) < 2 {
			t.Fatalf("HookPendingChanges() = %+v err=%v, want at least 2", pending, err)
		}
		for _, item := range pending {
			if strings.HasPrefix(item.Path, ".ctxpm/state/") {
				t.Fatalf("pending changes must never include internal state path %q", item.Path)
			}
		}
		// Choose "s" then "y" for the first file and "n" for the rest.
		input := "s\ny\n" + strings.Repeat("n\n", len(pending)-1)
		var promptOut bytes.Buffer
		if err := runHooksApply(app, nil, strings.NewReader(input), &promptOut); err != nil {
			t.Fatalf("runHooksApply(select) error = %v", err)
		}
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(pending[0].Path))); err != nil {
			t.Fatalf("selected file %s should exist, err=%v", pending[0].Path, err)
		}
		remaining, err := app.HookPendingChanges()
		if err != nil || len(remaining) != len(pending)-1 {
			t.Fatalf("remaining = %d, want %d (err=%v)", len(remaining), len(pending)-1, err)
		}
	})

	t.Run("all applies every pending file", func(t *testing.T) {
		root, app := setupRepo(t)
		var promptOut bytes.Buffer
		if err := runHooksApply(app, nil, strings.NewReader("a\n"), &promptOut); err != nil {
			t.Fatalf("runHooksApply(a) error = %v", err)
		}
		if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); err != nil {
			t.Fatalf("AGENTS.md should exist after apply all, err=%v", err)
		}
		if _, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); err != nil {
			t.Fatalf("CLAUDE.md should exist after apply all, err=%v", err)
		}
		remaining, err := app.HookPendingChanges()
		if err != nil || len(remaining) != 0 {
			t.Fatalf("remaining after apply all = %+v, err=%v", remaining, err)
		}
	})

	t.Run("view diff then apply all", func(t *testing.T) {
		root, app := setupRepo(t)
		var promptOut bytes.Buffer
		if err := runHooksApply(app, nil, strings.NewReader("v\na\n"), &promptOut); err != nil {
			t.Fatalf("runHooksApply(v then a) error = %v", err)
		}
		if !strings.Contains(promptOut.String(), "+symlink -> .ctxpm/AGENTS.md") {
			t.Fatalf("view diff output missing symlink diff:\n%s", promptOut.String())
		}
		if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); err != nil {
			t.Fatalf("AGENTS.md should exist after view + apply all, err=%v", err)
		}
	})

	t.Run("discard clears pending changes without touching workspace", func(t *testing.T) {
		root, app := setupRepo(t)
		var promptOut bytes.Buffer
		if err := runHooksApply(app, nil, strings.NewReader("d\n"), &promptOut); err != nil {
			t.Fatalf("runHooksApply(d) error = %v", err)
		}
		if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
			t.Fatalf("AGENTS.md should not exist after discard, err=%v", err)
		}
		remaining, err := app.HookPendingChanges()
		if err != nil || len(remaining) != 0 {
			t.Fatalf("remaining after discard = %+v, err=%v", remaining, err)
		}
	})
}
