package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestInstallSyncsPinnedCtxpmFirstAndReexecsWithoutDirtyingTrackedFiles(t *testing.T) {
	root := t.TempDir()
	initGitRepoForTest(t, root)

	manifestContent := `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
        version: v0.2.0
packages: []
`
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatal(err)
	}
	entrypointPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(entrypointPath), 0o755); err != nil {
		t.Fatal(err)
	}
	newerEntrypoint := "<!-- ctxpm:begin -->\nnewer v0.2.0 template\n<!-- ctxpm:end -->\n"
	if err := os.WriteFile(entrypointPath, []byte(newerEntrypoint), 0o644); err != nil {
		t.Fatal(err)
	}
	gitignorePath := filepath.Join(root, ".gitignore")
	originalGitignore := "# existing\n"
	if err := os.WriteFile(gitignorePath, []byte(originalGitignore), 0o644); err != nil {
		t.Fatal(err)
	}

	var callOrder []string
	var reexecBinary string
	var reexecArgs []string
	var reexecEnv []string

	prevInstall := ctxpmReleaseInstallHook
	prevReexec := ctxpmReexecHook
	defer func() {
		ctxpmReleaseInstallHook = prevInstall
		ctxpmReexecHook = prevReexec
	}()

	ctxpmReleaseInstallHook = func(a *App, ctx context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		callOrder = append(callOrder, "install:"+opts.Version)
		if opts.Version != "v0.2.0" || opts.CurrentVersion != "v0.1.22" {
			t.Fatalf("unexpected release install opts: %+v", opts)
		}
		// Verify no tracked files were modified before release sync.
		if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
			t.Fatalf("ctxpm.yaml modified before release sync:\n%s", got)
		}
		if got := readFileForTest(t, entrypointPath); got != newerEntrypoint {
			t.Fatalf(".ctxpm/AGENTS.md modified before release sync:\n%s", got)
		}
		if got := readFileForTest(t, gitignorePath); got != originalGitignore {
			t.Fatalf(".gitignore modified before release sync:\n%s", got)
		}
		return &CtxpmReleaseUpdateResult{
			Status:         "installed",
			CurrentVersion: opts.CurrentVersion,
			LatestVersion:  opts.Version,
			Downloaded:     true,
			Installed:      true,
			BundleSynced:   true,
		}, nil
	}
	ctxpmReexecHook = func(ctx context.Context, binaryPath, projectRoot string, installArgs []string, extraEnv []string) error {
		callOrder = append(callOrder, "reexec")
		reexecBinary = binaryPath
		reexecArgs = append([]string(nil), installArgs...)
		reexecEnv = append([]string(nil), extraEnv...)
		return nil
	}

	res, err := New(root).Install(context.Background(), InstallOptions{
		CurrentVersion: "v0.1.22",
		AllowReexec:    true,
		ReexecArgs:     []string{"--force"},
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !res.Reexeced || res.Status != "reexeced" {
		t.Fatalf("Install() result = %+v, want Reexeced=true", res)
	}
	if len(callOrder) != 2 || callOrder[0] != "install:v0.2.0" || callOrder[1] != "reexec" {
		t.Fatalf("callOrder = %v, want [install:v0.2.0 reexec]", callOrder)
	}
	if reexecBinary != projectLocalCLIPath(root) {
		t.Fatalf("reexecBinary = %q, want %q", reexecBinary, projectLocalCLIPath(root))
	}
	if len(reexecArgs) != 1 || reexecArgs[0] != "--force" {
		t.Fatalf("reexecArgs = %v, want [--force]", reexecArgs)
	}
	if len(reexecEnv) != 1 || reexecEnv[0] != CtxpmReexecEnv+"=1" {
		t.Fatalf("reexecEnv = %v, want [%s=1]", reexecEnv, CtxpmReexecEnv)
	}
	// Tracked files must remain untouched by the outdated CLI.
	if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
		t.Fatalf("ctxpm.yaml was modified by outdated CLI:\n%s", got)
	}
	if got := readFileForTest(t, entrypointPath); got != newerEntrypoint {
		t.Fatalf(".ctxpm/AGENTS.md was modified by outdated CLI:\n%s", got)
	}
	if got := readFileForTest(t, gitignorePath); got != originalGitignore {
		t.Fatalf(".gitignore was modified by outdated CLI:\n%s", got)
	}
}

func TestInstallSyncsLatestCtxpmFirstAndReexecsWithoutRepinningManifest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.0"}`))
	}))
	defer server.Close()
	setLatestReleaseURL(t, server.URL)

	root := t.TempDir()
	initGitRepoForTest(t, root)

	manifestContent := `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
packages: []
`
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatal(err)
	}
	entrypointPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(entrypointPath), 0o755); err != nil {
		t.Fatal(err)
	}
	newerEntrypoint := "<!-- ctxpm:begin -->\nnewer v0.2.0 template\n<!-- ctxpm:end -->\n"
	if err := os.WriteFile(entrypointPath, []byte(newerEntrypoint), 0o644); err != nil {
		t.Fatal(err)
	}

	prevInstall := ctxpmReleaseInstallHook
	prevReexec := ctxpmReexecHook
	defer func() {
		ctxpmReleaseInstallHook = prevInstall
		ctxpmReexecHook = prevReexec
	}()

	installedVersion := ""
	reexecCalled := false
	ctxpmReleaseInstallHook = func(a *App, ctx context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		installedVersion = opts.Version
		return &CtxpmReleaseUpdateResult{
			Status:         "installed",
			CurrentVersion: opts.CurrentVersion,
			LatestVersion:  opts.Version,
			Downloaded:     true,
			Installed:      true,
			BundleSynced:   true,
		}, nil
	}
	ctxpmReexecHook = func(ctx context.Context, binaryPath, projectRoot string, installArgs []string, extraEnv []string) error {
		reexecCalled = true
		return nil
	}

	res, err := New(root).Install(context.Background(), InstallOptions{
		CurrentVersion: "v0.1.22",
		AllowReexec:    true,
		FromGitHook:    true,
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !res.Reexeced || !reexecCalled {
		t.Fatalf("expected reexec to occur, res=%+v reexecCalled=%v", res, reexecCalled)
	}
	if installedVersion != "v0.2.0" {
		t.Fatalf("installedVersion = %q, want v0.2.0", installedVersion)
	}
	if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
		t.Fatalf("ctxpm.yaml was modified/re-pinned:\n%s", got)
	}
	if got := readFileForTest(t, entrypointPath); got != newerEntrypoint {
		t.Fatalf(".ctxpm/AGENTS.md was reverted:\n%s", got)
	}
}

func TestInstallRecursionGuardPreventsInfiniteReexecLoop(t *testing.T) {
	t.Setenv(CtxpmReexecEnv, "1")

	root := t.TempDir()
	manifestContent := `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
        version: v0.2.0
packages: []
`
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatal(err)
	}
	entrypointPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(entrypointPath), 0o755); err != nil {
		t.Fatal(err)
	}
	newerEntrypoint := "<!-- ctxpm:begin -->\nnewer template\n<!-- ctxpm:end -->\n"
	if err := os.WriteFile(entrypointPath, []byte(newerEntrypoint), 0o644); err != nil {
		t.Fatal(err)
	}

	prevInstall := ctxpmReleaseInstallHook
	prevReexec := ctxpmReexecHook
	defer func() {
		ctxpmReleaseInstallHook = prevInstall
		ctxpmReexecHook = prevReexec
	}()
	ctxpmReleaseInstallHook = func(a *App, ctx context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		t.Fatal("ctxpmReleaseInstallHook should not be called when CTXPM_REEXEC=1")
		return nil, nil
	}
	ctxpmReexecHook = func(ctx context.Context, binaryPath, projectRoot string, installArgs []string, extraEnv []string) error {
		t.Fatal("ctxpmReexecHook should not be called when CTXPM_REEXEC=1")
		return nil
	}

	// Manual mode returns an error without modifying tracked files.
	if _, err := New(root).Install(context.Background(), InstallOptions{
		CurrentVersion: "v0.1.22",
		AllowReexec:    true,
	}); err == nil || !strings.Contains(err.Error(), "re-exec") {
		t.Fatalf("manual Install() error = %v, want re-exec mismatch error", err)
	}

	// Hook mode returns skipped with a warning and does not modify tracked files.
	res, err := New(root).Install(context.Background(), InstallOptions{
		CurrentVersion: "v0.1.22",
		AllowReexec:    true,
		FromGitHook:    true,
	})
	if err != nil {
		t.Fatalf("hook Install() error = %v, want nil (non-blocking)", err)
	}
	if res.Status != "skipped" || len(res.Warnings) == 0 {
		t.Fatalf("hook Install() result = %+v, want skipped with warning", res)
	}
	if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
		t.Fatalf("ctxpm.yaml modified on recursion guard:\n%s", got)
	}
	if got := readFileForTest(t, entrypointPath); got != newerEntrypoint {
		t.Fatalf(".ctxpm/AGENTS.md modified on recursion guard:\n%s", got)
	}
}

func TestInstallHookOfflineFallbackLeavesTrackedFilesUntouched(t *testing.T) {
	// Simulate offline / unreachable GitHub API.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer server.Close()
	setLatestReleaseURL(t, server.URL)

	t.Run("latest version resolution failure during hook", func(t *testing.T) {
		root := t.TempDir()
		manifestContent := `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
packages: []
`
		if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
			t.Fatal(err)
		}
		entrypointPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(entrypointPath), 0o755); err != nil {
			t.Fatal(err)
		}
		newerEntrypoint := "<!-- ctxpm:begin -->\nnewer template\n<!-- ctxpm:end -->\n"
		if err := os.WriteFile(entrypointPath, []byte(newerEntrypoint), 0o644); err != nil {
			t.Fatal(err)
		}
		gitignorePath := filepath.Join(root, ".gitignore")
		if err := os.WriteFile(gitignorePath, []byte("# untouched\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := New(root).Install(context.Background(), InstallOptions{
			CurrentVersion: "v0.1.22",
			AllowReexec:    true,
			FromGitHook:    true,
		})
		if err != nil {
			t.Fatalf("hook Install() error = %v, want non-blocking nil", err)
		}
		if res.Status != "skipped" || len(res.Warnings) == 0 {
			t.Fatalf("hook Install() result = %+v, want skipped with warning", res)
		}
		if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
			t.Fatalf("ctxpm.yaml modified during offline hook:\n%s", got)
		}
		if got := readFileForTest(t, entrypointPath); got != newerEntrypoint {
			t.Fatalf(".ctxpm/AGENTS.md modified during offline hook:\n%s", got)
		}
		if got := readFileForTest(t, gitignorePath); got != "# untouched\n" {
			t.Fatalf(".gitignore modified during offline hook:\n%s", got)
		}
	})

	t.Run("pinned release download failure during hook", func(t *testing.T) {
		root := t.TempDir()
		manifestContent := `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
        version: v0.2.0
packages: []
`
		if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
			t.Fatal(err)
		}
		entrypointPath := filepath.Join(root, ".ctxpm", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(entrypointPath), 0o755); err != nil {
			t.Fatal(err)
		}
		newerEntrypoint := "<!-- ctxpm:begin -->\nnewer template\n<!-- ctxpm:end -->\n"
		if err := os.WriteFile(entrypointPath, []byte(newerEntrypoint), 0o644); err != nil {
			t.Fatal(err)
		}

		prevInstall := ctxpmReleaseInstallHook
		defer func() { ctxpmReleaseInstallHook = prevInstall }()
		ctxpmReleaseInstallHook = func(a *App, ctx context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
			return nil, errors.New("network unreachable")
		}

		res, err := New(root).Install(context.Background(), InstallOptions{
			CurrentVersion: "v0.1.22",
			AllowReexec:    true,
			FromGitHook:    true,
		})
		if err != nil {
			t.Fatalf("hook Install() error = %v, want non-blocking nil", err)
		}
		if res.Status != "skipped" || len(res.Warnings) == 0 {
			t.Fatalf("hook Install() result = %+v, want skipped with warning", res)
		}
		if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
			t.Fatalf("ctxpm.yaml modified during failed hook download:\n%s", got)
		}
		if got := readFileForTest(t, entrypointPath); got != newerEntrypoint {
			t.Fatalf(".ctxpm/AGENTS.md modified during failed hook download:\n%s", got)
		}
	})

	t.Run("unsupported future schema offline fallback during hook", func(t *testing.T) {
		root := t.TempDir()
		manifestContent := `version: 9.0
project:
  name: future
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
packages: []
`
		if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := New(root).Install(context.Background(), InstallOptions{
			CurrentVersion: "v0.2.0",
			AllowReexec:    true,
			FromGitHook:    true,
		})
		if err != nil {
			t.Fatalf("hook Install() error = %v, want non-blocking nil", err)
		}
		if res.Status != "skipped" || len(res.Warnings) == 0 {
			t.Fatalf("hook Install() result = %+v, want skipped with warning", res)
		}
		if got := readFileForTest(t, filepath.Join(root, "ctxpm.yaml")); got != manifestContent {
			t.Fatalf("future ctxpm.yaml modified:\n%s", got)
		}
	})
}

func TestManagedHookGitignoreDoesNotAddGithooksRules(t *testing.T) {
	t.Run("does not add .githooks rules because managed hooks live in .git/hooks", func(t *testing.T) {
		root := t.TempDir()
		initGitRepoForTest(t, root)
		app := New(root)
		if _, err := app.Init(InitOptions{Agent: "generic", CurrentVersion: "v1.2.3"}); err != nil {
			t.Fatalf("Init() error = %v", err)
		}
		got := readFileForTest(t, filepath.Join(root, ".gitignore"))
		for _, unwanted := range []string{
			".githooks/",
			".githooks/ctxpm-auto-install",
			".githooks/post-checkout",
			".githooks/post-merge",
			".githooks/post-rewrite",
		} {
			if strings.Contains(got, unwanted) {
				t.Fatalf(".gitignore should not contain %q:\n%s", unwanted, got)
			}
		}
	})

	t.Run("preserves existing user .githooks/ ignore rule without appending per-file rules", func(t *testing.T) {
		root := t.TempDir()
		initGitRepoForTest(t, root)
		gitignorePath := filepath.Join(root, ".gitignore")
		initial := ".ctxpm/dependencies/\n.ctxpm/state/\n.ctxpm/cache/\n.githooks/\n"
		if err := os.WriteFile(gitignorePath, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
		writeManifestForTest(t, root, &manifest.Manifest{
			Version: manifest.CurrentManifestVersion,
			Project: manifest.Project{Name: "sample"},
			Agents:  []string{"generic"},
		})
		if _, err := New(root).Install(context.Background(), InstallOptions{}); err != nil {
			t.Fatalf("Install() error = %v", err)
		}
		got := readFileForTest(t, gitignorePath)
		if strings.Contains(got, ".githooks/ctxpm-auto-install") {
			t.Fatalf(".gitignore should not append per-file rules:\n%s", got)
		}
	})
}

func TestGitHookPassesCtxpmGitHookEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell hook test")
	}
	root := t.TempDir()
	initGitRepoForTest(t, root)
	if _, err := New(root).EnableHooks(context.Background()); err != nil {
		t.Fatalf("EnableHooks() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte("version: 2.0\nproject:\n  name: sample\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	markerFile := filepath.Join(root, "hook-env.txt")
	fakeCLI := projectLocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(fakeCLI), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = \"__hook-install\" ]; then\n  printf '%s|%s' \"$CTXPM_GIT_HOOK\" \"$*\" > \"" + markerFile + "\"\nfi\n"
	if err := os.WriteFile(fakeCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(filepath.Join(root, ".git", "hooks", "post-rewrite"), "rebase")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("post-rewrite hook failed: %v\n%s", err, out)
	}
	deadline := time.Now().Add(5 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(markerFile)
		if err == nil && len(data) > 0 {
			got = string(data)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got != "1|__hook-install --hook post-rewrite" {
		t.Fatalf("hook invocation recorded %q, want 1|__hook-install --hook post-rewrite", got)
	}
}

func TestRunCtxpmReexecExecutesUpdatedBinaryWithGuardEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}
	root := t.TempDir()
	manifestContent := `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
        version: v0.2.0
packages: []
`
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatal(err)
	}
	recordPath := filepath.Join(root, "reexec-record.txt")
	prevInstall := ctxpmReleaseInstallHook
	defer func() { ctxpmReleaseInstallHook = prevInstall }()
	ctxpmReleaseInstallHook = func(a *App, ctx context.Context, opts CtxpmReleaseUpdateOptions) (*CtxpmReleaseUpdateResult, error) {
		cliPath := projectLocalCLIPath(a.Root)
		if err := os.MkdirAll(filepath.Dir(cliPath), 0o755); err != nil {
			return nil, err
		}
		script := "#!/bin/sh\nprintf '%s|%s' \"$CTXPM_REEXEC\" \"$*\" > \"" + recordPath + "\"\n"
		if err := os.WriteFile(cliPath, []byte(script), 0o755); err != nil {
			return nil, err
		}
		return &CtxpmReleaseUpdateResult{
			Status:         "installed",
			CurrentVersion: opts.CurrentVersion,
			LatestVersion:  opts.Version,
			Downloaded:     true,
			Installed:      true,
			BundleSynced:   true,
		}, nil
	}

	res, err := New(root).Install(context.Background(), InstallOptions{
		CurrentVersion: "v0.1.22",
		AllowReexec:    true,
		ReexecArgs:     []string{"--json"},
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !res.Reexeced {
		t.Fatalf("expected Reexeced=true, got %+v", res)
	}
	if got := readFileForTest(t, recordPath); got != "1|install --json" {
		t.Fatalf("reexec recorded %q, want 1|install --json", got)
	}
}

