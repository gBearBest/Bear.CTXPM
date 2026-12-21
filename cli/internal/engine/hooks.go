package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const hooksPath = ".githooks"
const hookMarker = "# ctxpm-managed-git-hook"

type HooksResult struct {
	Status  string   `json:"status"`
	Enabled bool     `json:"enabled"`
	Path    string   `json:"path"`
	Hooks   []string `json:"hooks"`
}

func (r HooksResult) Text() string {
	return fmt.Sprintf("Git hooks: %s\nPath: %s\n", r.Status, r.Path)
}

func (a *App) EnableHooks(ctx context.Context) (*HooksResult, error) {
	if err := ensureGitRepository(ctx, a.Root); err != nil {
		return nil, err
	}
	configured, err := configuredHooksPath(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	if configured != "" && configured != hooksPath {
		return nil, fmt.Errorf("core.hooksPath is already set to %q; ctxpm will not replace it", configured)
	}
	dir := filepath.Join(a.Root, hooksPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for name, content := range managedHookFiles() {
		path := filepath.Join(dir, name)
		if data, err := os.ReadFile(path); err == nil && !strings.Contains(string(data), hookMarker) {
			return nil, fmt.Errorf("hook %s already exists and is not managed by ctxpm", filepath.ToSlash(filepath.Join(hooksPath, name)))
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			return nil, err
		}
	}
	if _, err := runGit(ctx, "-C", a.Root, "config", "--local", "core.hooksPath", hooksPath); err != nil {
		return nil, err
	}
	return a.HooksStatus(ctx)
}

func (a *App) enableHooksByDefault(ctx context.Context) (string, error) {
	if err := ensureGitRepository(ctx, a.Root); err != nil {
		return "not_git_repository", nil
	}
	configured, err := configuredHooksPath(ctx, a.Root)
	if err != nil {
		return "", err
	}
	if configured != "" && configured != hooksPath {
		return "custom_hooks_path", nil
	}
	result, err := a.EnableHooks(ctx)
	if err != nil {
		return "", err
	}
	return result.Status, nil
}

func (a *App) HooksStatus(ctx context.Context) (*HooksResult, error) {
	if err := ensureGitRepository(ctx, a.Root); err != nil {
		return nil, err
	}
	configured, err := configuredHooksPath(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for name, content := range managedHookFiles() {
		data, err := os.ReadFile(filepath.Join(a.Root, hooksPath, name))
		if err == nil && string(data) == content {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	enabled := configured == hooksPath && len(names) == len(managedHookFiles())
	status := "disabled"
	if enabled {
		status = "enabled"
	} else if configured != "" {
		status = "custom_hooks_path"
	}
	return &HooksResult{Status: status, Enabled: enabled, Path: configured, Hooks: names}, nil
}

func ensureGitRepository(ctx context.Context, root string) error {
	if _, err := runGit(ctx, "-C", root, "rev-parse", "--is-inside-work-tree"); err != nil {
		return errors.New("ctxpm git hooks require a Git working tree")
	}
	return nil
}

func configuredHooksPath(ctx context.Context, root string) (string, error) {
	output, err := runGit(ctx, "-C", root, "config", "--local", "--get", "core.hooksPath")
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(output), nil
}

func managedHookFiles() map[string]string {
	helper := strings.Join([]string{
		"#!/bin/sh",
		hookMarker,
		"repo_root=$(git rev-parse --show-toplevel 2>/dev/null) || exit 0",
		"[ -f \"$repo_root/ctxpm.yaml\" ] || exit 0",
		"cd \"$repo_root\" || exit 0",
		"unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"project_cli=\"$repo_root/.ctxpm/dependencies/skills/ctxpm/cli/ctxpm\"",
		"if [ -x \"$project_cli\" ]; then",
		"  ctxpm_cli=$project_cli",
		"elif command -v ctxpm >/dev/null 2>&1; then",
		"  ctxpm_cli=$(command -v ctxpm)",
		"else",
		"  printf '%s\\n' 'ctxpm: automatic dependency install skipped because no ctxpm CLI is available' >&2",
		"  exit 0",
		"fi",
		"printf '%s\\n' 'ctxpm: syncing ctxpm CLI and dependencies...' >&2",
		"if ! CTXPM_GIT_HOOK=1 GIT_TERMINAL_PROMPT=0 \"$ctxpm_cli\" install </dev/null >/dev/null; then",
		"  printf '%s\\n' 'ctxpm: automatic dependency install failed; run ctxpm install manually for details' >&2",
		"fi",
		"exit 0",
		"",
	}, "\n")
	forward := func(extra ...string) string {
		lines := []string{"#!/bin/sh", hookMarker}
		lines = append(lines, extra...)
		lines = append(lines, "exec \"$(dirname \"$0\")/ctxpm-auto-install\"", "")
		return strings.Join(lines, "\n")
	}
	return map[string]string{
		"ctxpm-auto-install": helper,
		"post-checkout": forward(
			"[ \"${3:-1}\" = \"1\" ] || exit 0",
			"git_dir=$(git rev-parse --git-dir 2>/dev/null)",
			"if [ -n \"$git_dir\" ]; then",
			"  [ -d \"$git_dir/rebase-apply\" ] && exit 0",
			"  [ -s \"$git_dir/rebase-merge/git-rebase-todo\" ] && exit 0",
			"fi",
		),
		"post-merge":   forward(),
		"post-rewrite": forward("[ \"$1\" = \"rebase\" ] || exit 0"),
	}
}

func managedHookGitignoreRules(gitignorePath string) []string {
	if data, err := os.ReadFile(gitignorePath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if trimmed == ".githooks/" || trimmed == "/.githooks/" || trimmed == ".githooks" || trimmed == "/.githooks" {
				return nil
			}
		}
	}
	names := make([]string, 0, len(managedHookFiles()))
	for name := range managedHookFiles() {
		names = append(names, hooksPath+"/"+name)
	}
	sort.Strings(names)
	return names
}
