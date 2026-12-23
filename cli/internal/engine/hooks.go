package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	legacyHooksPath            = ".githooks"
	hookMarker                 = "# ctxpm-managed-git-hook"
	hookInstallLogRelPath      = ".ctxpm/state/hook-install.log"
	hookInstallStatusRelPath   = ".ctxpm/state/hook-install-status.json"
	hookInstallLockRelPath     = ".ctxpm/state/hook-install.lock"
	hookInstallRerunRelPath    = ".ctxpm/state/hook-install.rerun"
	hookPendingDirRelPath      = ".ctxpm/state/hook-pending"
	hookPendingManifestRelPath = ".ctxpm/state/hook-pending/manifest.json"
)

type HookPendingFile struct {
	Path              string `json:"path"`
	Action            string `json:"action"`
	IsSymlink         bool   `json:"is_symlink,omitempty"`
	SymlinkTarget     string `json:"symlink_target,omitempty"`
	Mode              uint32 `json:"mode,omitempty"`
	PayloadPath       string `json:"payload_path,omitempty"`
	BaseExists        bool   `json:"base_exists,omitempty"`
	BaseIsSymlink     bool   `json:"base_is_symlink,omitempty"`
	BaseSymlinkTarget string `json:"base_symlink_target,omitempty"`
	BaseSHA256        string `json:"base_sha256,omitempty"`
}

type HookInstallStatus struct {
	Status         string            `json:"status"`
	Hook           string            `json:"hook,omitempty"`
	PID            int               `json:"pid,omitempty"`
	StartedAt      string            `json:"started_at,omitempty"`
	FinishedAt     string            `json:"finished_at,omitempty"`
	ExitCode       *int              `json:"exit_code,omitempty"`
	LogPath        string            `json:"log_path,omitempty"`
	Summary        string            `json:"summary,omitempty"`
	RestoredFiles  []string          `json:"restored_files,omitempty"`
	PendingChanges []HookPendingFile `json:"pending_changes,omitempty"`
	ApplyCommand   string            `json:"apply_command,omitempty"`
	DiscardCommand string            `json:"discard_command,omitempty"`
}

type HooksResult struct {
	Status      string             `json:"status"`
	Enabled     bool               `json:"enabled"`
	Path        string             `json:"path"`
	Hooks       []string           `json:"hooks"`
	LastInstall *HookInstallStatus `json:"last_install,omitempty"`
}

func (r HooksResult) Text() string {
	lines := []string{
		fmt.Sprintf("Git hooks: %s", r.Status),
		fmt.Sprintf("Path: %s", r.Path),
	}
	if r.LastInstall != nil {
		lines = append(lines, fmt.Sprintf("Last hook install: %s", formatHookInstallDetail(r.LastInstall)))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) EnableHooks(ctx context.Context) (*HooksResult, error) {
	if err := ensureGitRepository(ctx, a.Root); err != nil {
		return nil, err
	}
	localConfigured, err := localConfiguredHooksPath(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	if localConfigured == legacyHooksPath {
		if err := migrateLegacyHooksDir(ctx, a.Root); err != nil {
			return nil, err
		}
	}
	configured, err := configuredHooksPath(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	if configured != "" {
		return nil, fmt.Errorf("core.hooksPath is already set to %q; ctxpm will not replace it", configured)
	}
	dir, displayPath, err := resolveDefaultGitHooksDir(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for name, content := range managedHookFiles() {
		path := filepath.Join(dir, name)
		if data, err := os.ReadFile(path); err == nil && !strings.Contains(string(data), hookMarker) {
			return nil, fmt.Errorf("hook %s already exists and is not managed by ctxpm", filepath.ToSlash(filepath.Join(displayPath, name)))
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			return nil, err
		}
	}
	return a.HooksStatus(ctx)
}

func (a *App) enableHooksByDefault(ctx context.Context) (string, error) {
	if err := ensureGitRepository(ctx, a.Root); err != nil {
		return "not_git_repository", nil
	}
	localConfigured, err := localConfiguredHooksPath(ctx, a.Root)
	if err != nil {
		return "", err
	}
	if localConfigured == legacyHooksPath {
		hasCustom, err := legacyHooksDirHasCustomFiles(a.Root)
		if err != nil {
			return "", err
		}
		if hasCustom {
			return "custom_hooks_path", nil
		}
		if err := migrateLegacyHooksDir(ctx, a.Root); err != nil {
			return "", err
		}
	}
	configured, err := configuredHooksPath(ctx, a.Root)
	if err != nil {
		return "", err
	}
	if configured != "" {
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
	if configured != "" {
		return &HooksResult{
			Status:      "custom_hooks_path",
			Enabled:     false,
			Path:        configured,
			Hooks:       []string{},
			LastInstall: readHookInstallStatus(a.Root),
		}, nil
	}
	dir, displayPath, err := resolveDefaultGitHooksDir(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for name, content := range managedHookFiles() {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil && string(data) == content {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	enabled := len(names) == len(managedHookFiles())
	status := "disabled"
	if enabled {
		status = "enabled"
	}
	return &HooksResult{
		Status:      status,
		Enabled:     enabled,
		Path:        displayPath,
		Hooks:       names,
		LastInstall: readHookInstallStatus(a.Root),
	}, nil
}

func hookInstallStatusPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(hookInstallStatusRelPath))
}

func readHookInstallStatus(root string) *HookInstallStatus {
	data, err := os.ReadFile(hookInstallStatusPath(root))
	if err != nil {
		return nil
	}
	var status HookInstallStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return nil
	}
	status.Status = strings.TrimSpace(status.Status)
	if status.Status == "" {
		return nil
	}
	if status.LogPath == "" {
		status.LogPath = hookInstallLogRelPath
	}
	if status.Status == "running" && status.PID > 0 && !processAlive(status.PID) {
		status.Status = "interrupted"
	}
	if status.Status == "failed" || status.Status == "interrupted" {
		status.Summary = readHookInstallLogSummary(root, status.LogPath)
	}
	if pending := readHookPendingFiles(root); len(pending) > 0 {
		status.PendingChanges = pending
		status.ApplyCommand = "ctxpm hooks apply"
		status.DiscardCommand = "ctxpm hooks discard"
	}
	return &status
}

func clearFailedHookInstallStatus(root string) {
	status := readHookInstallStatus(root)
	if status == nil {
		return
	}
	if status.Status == "failed" || status.Status == "interrupted" || len(status.RestoredFiles) > 0 || len(status.PendingChanges) > 0 {
		_ = os.Remove(hookInstallStatusPath(root))
		_ = os.RemoveAll(hookPendingDirPath(root))
	}
}

func readHookInstallLogSummary(root, logRelPath string) string {
	rel := strings.TrimSpace(logRelPath)
	if rel == "" {
		rel = hookInstallLogRelPath
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if len(line) > 240 {
			return line[:237] + "..."
		}
		return line
	}
	return ""
}

func formatHookInstallDetail(status *HookInstallStatus) string {
	if status == nil {
		return ""
	}
	logPath := status.LogPath
	if logPath == "" {
		logPath = hookInstallLogRelPath
	}
	switch status.Status {
	case "running":
		return fmt.Sprintf("running (pid %d, log: %s)", status.PID, logPath)
	case "failed":
		if status.ExitCode != nil {
			if status.Summary != "" {
				return fmt.Sprintf("failed (exit %d): %s (log: %s)", *status.ExitCode, status.Summary, logPath)
			}
			return fmt.Sprintf("failed (exit %d, log: %s)", *status.ExitCode, logPath)
		}
		if status.Summary != "" {
			return fmt.Sprintf("failed: %s (log: %s)", status.Summary, logPath)
		}
		return fmt.Sprintf("failed (log: %s)", logPath)
	case "interrupted":
		if status.Summary != "" {
			return fmt.Sprintf("interrupted: %s (log: %s)", status.Summary, logPath)
		}
		return fmt.Sprintf("interrupted (log: %s)", logPath)
	default:
		if len(status.RestoredFiles) > 0 {
			return fmt.Sprintf("%s (restored %s; log: %s)", status.Status, formatRestoredFileList(status.RestoredFiles), logPath)
		}
		return fmt.Sprintf("%s (log: %s)", status.Status, logPath)
	}
}

func formatRestoredFileList(files []string) string {
	if len(files) <= 4 {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf("%s, and %d more", strings.Join(files[:4], ", "), len(files)-4)
}

func formatHookInstallWarning(status *HookInstallStatus) string {
	if status == nil {
		return ""
	}
	logPath := status.LogPath
	if logPath == "" {
		logPath = hookInstallLogRelPath
	}
	restoredNote := ""
	if len(status.RestoredFiles) > 0 {
		restoredNote = fmt.Sprintf("; restored non-gitignored workspace files (%s) to keep git clean", formatRestoredFileList(status.RestoredFiles))
	}
	switch status.Status {
	case "running":
		return fmt.Sprintf("background git hook dependency sync is currently running (pid %d, log: %s)", status.PID, logPath)
	case "failed":
		detail := "last background git hook install failed"
		if status.ExitCode != nil {
			detail = fmt.Sprintf("%s (exit %d)", detail, *status.ExitCode)
		}
		if status.Summary != "" {
			detail = fmt.Sprintf("%s: %s", detail, status.Summary)
		}
		return fmt.Sprintf("%s%s; inspect %s or run `ctxpm install`", detail, restoredNote, logPath)
	case "interrupted":
		detail := "last background git hook install was interrupted before finishing"
		if status.Summary != "" {
			detail = fmt.Sprintf("%s: %s", detail, status.Summary)
		}
		return fmt.Sprintf("%s%s; inspect %s or run `ctxpm install`", detail, restoredNote, logPath)
	default:
		if len(status.RestoredFiles) > 0 {
			return fmt.Sprintf("last background git hook install restored non-gitignored workspace files (%s) to keep git clean; inspect %s, run `ctxpm hooks apply` to confirm and apply them, or `ctxpm hooks discard` to dismiss", formatRestoredFileList(status.RestoredFiles), logPath)
		}
		return ""
	}
}

func formatHookInstallNotice(status *HookInstallStatus) string {
	if status == nil {
		return ""
	}
	logPath := status.LogPath
	if logPath == "" {
		logPath = hookInstallLogRelPath
	}
	switch status.Status {
	case "failed":
		detail := "ctxpm: previous background install failed"
		if status.ExitCode != nil {
			detail = fmt.Sprintf("%s (exit %d)", detail, *status.ExitCode)
		}
		if len(status.RestoredFiles) > 0 {
			detail = fmt.Sprintf("%s and restored non-gitignored files (%s)", detail, formatRestoredFileList(status.RestoredFiles))
		}
		return fmt.Sprintf("%s; see %s or run `ctxpm install`", detail, logPath)
	case "interrupted":
		return fmt.Sprintf("ctxpm: previous background install was interrupted; see %s or run `ctxpm install`", logPath)
	default:
		if len(status.RestoredFiles) > 0 {
			return fmt.Sprintf("ctxpm: previous background install restored non-gitignored files (%s) to keep workspace clean; run `ctxpm hooks apply` to confirm, `ctxpm hooks discard` to dismiss, or inspect %s", formatRestoredFileList(status.RestoredFiles), logPath)
		}
		return ""
	}
}

func ensureGitRepository(ctx context.Context, root string) error {
	if _, err := runGit(ctx, "-C", root, "rev-parse", "--is-inside-work-tree"); err != nil {
		return errors.New("ctxpm git hooks require a Git working tree")
	}
	return nil
}

func configuredHooksPath(ctx context.Context, root string) (string, error) {
	output, err := runGit(ctx, "-C", root, "config", "--get", "core.hooksPath")
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(output), nil
}

func localConfiguredHooksPath(ctx context.Context, root string) (string, error) {
	output, err := runGit(ctx, "-C", root, "config", "--local", "--get", "core.hooksPath")
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(output), nil
}

func resolveDefaultGitHooksDir(ctx context.Context, root string) (string, string, error) {
	output, err := runGit(ctx, "-C", root, "rev-parse", "--git-path", "hooks")
	if err != nil {
		return "", "", err
	}
	raw := strings.TrimSpace(output)
	if raw == "" {
		return "", "", errors.New("could not resolve git hooks directory")
	}
	if filepath.IsAbs(raw) {
		absDir := filepath.Clean(raw)
		if rel, relErr := filepath.Rel(root, absDir); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return absDir, filepath.ToSlash(rel), nil
		}
		return absDir, filepath.ToSlash(absDir), nil
	}
	absDir := filepath.Join(root, filepath.FromSlash(raw))
	return absDir, filepath.ToSlash(filepath.Clean(raw)), nil
}

func legacyHooksDirHasCustomFiles(root string) (bool, error) {
	dir := filepath.Join(root, legacyHooksPath)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return true, nil
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return false, err
		}
		if !strings.Contains(string(data), hookMarker) {
			return true, nil
		}
	}
	return false, nil
}

func migrateLegacyHooksDir(ctx context.Context, root string) error {
	hasCustom, err := legacyHooksDirHasCustomFiles(root)
	if err != nil {
		return err
	}
	if hasCustom {
		return fmt.Errorf("core.hooksPath is already set to %q with non-ctxpm hooks; ctxpm will not replace it", legacyHooksPath)
	}
	dir := filepath.Join(root, legacyHooksPath)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		_ = os.Remove(dir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := runGit(ctx, "-C", root, "config", "--local", "--unset", "core.hooksPath"); err != nil {
		return err
	}
	return nil
}

func managedHookFiles() map[string]string {
	helper := strings.Join([]string{
		"#!/bin/sh",
		hookMarker,
		"case \"${1:-}\" in",
		"  post-checkout|post-merge|post-rewrite) hook_name=$1 ;;",
		"  *) hook_name=\"hook\" ;;",
		"esac",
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
		"state_dir=\"$repo_root/.ctxpm/state\"",
		"log_rel=\"" + hookInstallLogRelPath + "\"",
		"mkdir -p \"$state_dir\" || exit 0",
		"GIT_TERMINAL_PROMPT=0 \"$ctxpm_cli\" __hook-notice </dev/null >/dev/null",
		"printf '%s\\n' \"ctxpm: syncing dependencies in background (log: $log_rel)\" >&2",
		"sh -c '",
		"  trap \"\" HUP",
		"  ctxpm_cli=$1",
		"  hook_name=$2",
		"  CTXPM_GIT_HOOK=1 GIT_TERMINAL_PROMPT=0 \"$ctxpm_cli\" __hook-install --hook \"$hook_name\"",
		"' _ \"$ctxpm_cli\" \"$hook_name\" </dev/null >/dev/null 2>&1 &",
		"exit 0",
		"",
	}, "\n")
	forward := func(hookName string, extra ...string) string {
		lines := []string{"#!/bin/sh", hookMarker}
		lines = append(lines, extra...)
		lines = append(lines, fmt.Sprintf("exec \"$(dirname \"$0\")/ctxpm-auto-install\" %q", hookName), "")
		return strings.Join(lines, "\n")
	}
	return map[string]string{
		"ctxpm-auto-install": helper,
		"post-checkout": forward(
			"post-checkout",
			"[ \"${3:-1}\" = \"1\" ] || exit 0",
			"git_dir=$(git rev-parse --git-dir 2>/dev/null)",
			"if [ -n \"$git_dir\" ]; then",
			"  [ -d \"$git_dir/rebase-apply\" ] && exit 0",
			"  [ -s \"$git_dir/rebase-merge/git-rebase-todo\" ] && exit 0",
			"fi",
		),
		"post-merge":   forward("post-merge"),
		"post-rewrite": forward("post-rewrite", "[ \"$1\" = \"rebase\" ] || exit 0"),
	}
}
