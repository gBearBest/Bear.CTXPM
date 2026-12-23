package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

type HookInstallOptions struct {
	Hook           string
	CurrentVersion string
	Progress       func(ProgressEvent)
	Log            io.Writer
	LogToFile      bool
}

type hookFileSnapshot struct {
	Exists        bool
	IsSymlink     bool
	SymlinkTarget string
	Mode          os.FileMode
	Content       []byte
}

type hookWorkspaceSnapshot struct {
	InGitRepo     bool
	ManagedPaths  func(rel string) bool
	BeforeEntries map[string]string
	BeforeBackups map[string]hookFileSnapshot
	Gitignore     hookFileSnapshot
}

func normalizeHookName(name string) string {
	switch strings.TrimSpace(name) {
	case "post-checkout", "post-merge", "post-rewrite":
		return strings.TrimSpace(name)
	default:
		return "hook"
	}
}

func writeHookInstallStatus(root string, status HookInstallStatus) error {
	statusPath := hookInstallStatusPath(root)
	if err := os.MkdirAll(filepath.Dir(statusPath), 0o755); err != nil {
		return err
	}
	if status.LogPath == "" {
		status.LogPath = hookInstallLogRelPath
	}
	data, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(statusPath), "hook-install-status-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, statusPath)
}

func (a *App) HookNotice() string {
	status := readHookInstallStatus(a.Root)
	if status == nil {
		return ""
	}
	return formatHookInstallNotice(status)
}

func hookInstallLockPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(hookInstallLockRelPath))
}

func hookInstallRerunPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(hookInstallRerunRelPath))
}

func hookInstallLogPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(hookInstallLogRelPath))
}

func tryAcquireHookInstallLock(root string) (*os.File, bool, error) {
	lockPath := hookInstallLockPath(root)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, false, err
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	locked, err := tryLockCacheFile(file)
	if err != nil {
		_ = file.Close()
		return nil, false, err
	}
	if !locked {
		_ = file.Close()
		return nil, false, nil
	}
	return file, true, nil
}

func markHookInstallRerun(root, hookName string) {
	rerunPath := hookInstallRerunPath(root)
	_ = os.MkdirAll(filepath.Dir(rerunPath), 0o755)
	_ = os.WriteFile(rerunPath, []byte(hookName+"\n"), 0o644)
}

func consumeHookInstallRerun(root string) (string, bool) {
	rerunPath := hookInstallRerunPath(root)
	data, err := os.ReadFile(rerunPath)
	if err != nil {
		return "", false
	}
	_ = os.Remove(rerunPath)
	return normalizeHookName(string(data)), true
}

func (a *App) RunHookInstall(ctx context.Context, opts HookInstallOptions) error {
	hookName := normalizeHookName(opts.Hook)

	lockFile, acquired, err := tryAcquireHookInstallLock(a.Root)
	if err != nil {
		return err
	}
	if !acquired {
		markHookInstallRerun(a.Root, hookName)
		return nil
	}
	defer func() {
		_ = unlockCacheFile(lockFile)
		_ = lockFile.Close()
	}()

	var logFile *os.File
	logWriter := opts.Log
	if opts.LogToFile {
		logPath := hookInstallLogPath(a.Root)
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err == nil {
			if f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); openErr == nil {
				logFile = f
				defer f.Close()
				if logWriter != nil {
					logWriter = io.MultiWriter(f, logWriter)
				} else {
					logWriter = f
				}
			}
		}
	}
	if logWriter == nil {
		logWriter = io.Discard
	}

	const maxCoalescedPasses = 3
	var lastErr error
	for pass := 0; pass < maxCoalescedPasses; pass++ {
		_ = os.Remove(hookInstallRerunPath(a.Root))
		passOpts := opts
		passOpts.Hook = hookName
		passOpts.Log = logWriter
		if passOpts.Progress == nil && logFile != nil {
			passOpts.Progress = func(ev ProgressEvent) {
				writeHookProgressLine(logWriter, ev)
			}
		}
		lastErr = a.runSingleHookInstallPass(ctx, passOpts)

		nextHook, rerun := consumeHookInstallRerun(a.Root)
		if !rerun {
			break
		}
		hookName = nextHook
		_, _ = fmt.Fprintf(logWriter, "ctxpm: coalesced new git hook trigger (%s); re-syncing...\n", hookName)
	}
	return lastErr
}

func writeHookProgressLine(w io.Writer, ev ProgressEvent) {
	switch ev.Phase {
	case ProgressResolve:
		_, _ = fmt.Fprintf(w, "resolving %s...\n", ev.Name)
	case ProgressStart:
		_, _ = fmt.Fprintf(w, "installing %s...\n", ev.Name)
	case ProgressDone:
		if ev.Err != nil {
			_, _ = fmt.Fprintf(w, "✗ %s failed: %v\n", ev.Name, ev.Err)
			return
		}
		if ev.Version != "" {
			_, _ = fmt.Fprintf(w, "✓ %s [%s] version=%s\n", ev.Name, ev.Status, ev.Version)
		} else {
			_, _ = fmt.Fprintf(w, "✓ %s [%s]\n", ev.Name, ev.Status)
		}
	}
}

func (a *App) runSingleHookInstallPass(ctx context.Context, opts HookInstallOptions) error {
	hookName := normalizeHookName(opts.Hook)
	logWriter := opts.Log
	if logWriter == nil {
		logWriter = io.Discard
	}

	ctx, unlock, err := acquireProjectWrite(ctx, a.Root)
	if err != nil {
		_, _ = fmt.Fprintf(logWriter, "ctxpm: hook install lock failed: %v\n", err)
		return err
	}
	defer unlock()

	startedAt := time.Now().UTC().Format(time.RFC3339)
	status := HookInstallStatus{
		Status:    "running",
		Hook:      hookName,
		PID:       os.Getpid(),
		StartedAt: startedAt,
		LogPath:   hookInstallLogRelPath,
	}
	_ = writeHookInstallStatus(a.Root, status)

	snapshot := captureHookWorkspaceSnapshot(ctx, a.Root)

	_, installErr := a.Install(ctx, InstallOptions{
		CurrentVersion: opts.CurrentVersion,
		FromGitHook:    true,
		Progress:       opts.Progress,
	})
	if installErr != nil {
		_, _ = fmt.Fprintf(logWriter, "ctxpm: hook install failed: %v\n", installErr)
	}

	restoredFiles, pendingFiles, restoreErr := restoreHookWorkspace(ctx, a.Root, snapshot)
	if len(pendingFiles) > 0 {
		headCommit := currentGitHeadCommit(ctx, a.Root)
		if err := saveHookPendingManifest(a.Root, hookPendingManifest{
			Hook:       hookName,
			HeadCommit: headCommit,
			CreatedAt:  time.Now().UTC().Format(time.RFC3339),
			Files:      pendingFiles,
		}); err != nil {
			_, _ = fmt.Fprintf(logWriter, "ctxpm: warning: failed to save pending workspace changes: %v\n", err)
		}
	} else {
		_ = os.RemoveAll(hookPendingDirPath(a.Root))
	}
	if len(restoredFiles) > 0 {
		_, _ = fmt.Fprintln(logWriter, "ctxpm: restored non-gitignored workspace files to keep working tree clean:")
		for _, rel := range restoredFiles {
			_, _ = fmt.Fprintf(logWriter, "- %s\n", rel)
		}
		_, _ = fmt.Fprintln(logWriter, "ctxpm: run `ctxpm hooks apply` to review and apply them, or `ctxpm hooks discard` to dismiss")
	}
	if restoreErr != nil {
		_, _ = fmt.Fprintf(logWriter, "ctxpm: warning: failed to restore some workspace files: %v\n", restoreErr)
		if installErr == nil {
			installErr = restoreErr
		}
	}

	exitCode := 0
	finalStatus := "succeeded"
	if installErr != nil {
		exitCode = 1
		finalStatus = "failed"
	}
	status.Status = finalStatus
	status.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	status.ExitCode = &exitCode
	status.RestoredFiles = restoredFiles
	_ = writeHookInstallStatus(a.Root, status)
	return installErr
}

func currentGitHeadCommit(ctx context.Context, root string) string {
	out, err := runGit(ctx, "-C", root, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func buildHookManagedPathMatcher(root string) func(string) bool {
	exact := map[string]bool{
		".gitignore": true,
		"ctxpm.yaml": true,
	}
	prefixes := []string{
		".ctxpm/",
	}
	if canonical := filepath.ToSlash(strings.TrimSpace(manifest.CanonicalEntrypointFile())); canonical != "" {
		exact[canonical] = true
	}
	for _, agent := range manifest.KnownAgentNames() {
		if ep := filepath.ToSlash(strings.TrimSpace(manifest.EntrypointFile(agent))); ep != "" {
			exact[ep] = true
		}
		if prefix := filepath.ToSlash(strings.TrimSpace(manifest.AgentCompatibilityPrefix(agent))); prefix != "" {
			prefixes = append(prefixes, strings.TrimSuffix(prefix, "/")+"/")
		}
	}
	if m, _, err := manifest.Load(root); err == nil && m != nil {
		allRes := append(append([]manifest.Resource(nil), m.Dependencies...), m.Packages...)
		for _, res := range allRes {
			if p := filepath.ToSlash(strings.TrimSpace(res.Path)); p != "" {
				exact[p] = true
				prefixes = append(prefixes, strings.TrimSuffix(p, "/")+"/")
			}
			for _, compat := range manifest.DerivedCompatibilityPaths(m.Agents, res) {
				if p := filepath.ToSlash(strings.TrimSpace(compat)); p != "" {
					exact[p] = true
					prefixes = append(prefixes, strings.TrimSuffix(p, "/")+"/")
				}
			}
		}
	}
	prefixes = dedupe(prefixes)
	return func(rel string) bool {
		rel = filepath.ToSlash(strings.TrimSpace(rel))
		if rel == "" {
			return false
		}
		// Never treat ctxpm's own local runtime/state/cache/dependency directories as
		// workspace files to restore or delete (even if .gitignore was temporarily absent).
		for _, excluded := range []string{".ctxpm/state", ".ctxpm/cache", ".ctxpm/dependencies"} {
			if rel == excluded || strings.HasPrefix(rel, excluded+"/") {
				return false
			}
		}
		if exact[rel] {
			return true
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(rel, prefix) || rel == strings.TrimSuffix(prefix, "/") {
				return true
			}
		}
		return false
	}
}

func captureHookWorkspaceSnapshot(ctx context.Context, root string) *hookWorkspaceSnapshot {
	snap := &hookWorkspaceSnapshot{
		ManagedPaths:  buildHookManagedPathMatcher(root),
		BeforeEntries: map[string]string{},
		BeforeBackups: map[string]hookFileSnapshot{},
	}
	if ensureGitRepository(ctx, root) != nil {
		return snap
	}
	snap.InGitRepo = true
	entries, err := gitPorcelainStatus(ctx, root)
	if err != nil {
		snap.InGitRepo = false
		return snap
	}
	snap.BeforeEntries = entries
	snap.Gitignore = captureFileSnapshot(filepath.Join(root, ".gitignore"))
	for rel := range entries {
		if snap.ManagedPaths(rel) {
			snap.BeforeBackups[rel] = captureFileSnapshot(filepath.Join(root, filepath.FromSlash(rel)))
		}
	}
	return snap
}

func captureFileSnapshot(absPath string) hookFileSnapshot {
	info, err := os.Lstat(absPath)
	if err != nil {
		return hookFileSnapshot{Exists: false}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(absPath)
		if err != nil {
			return hookFileSnapshot{Exists: true, IsSymlink: true}
		}
		return hookFileSnapshot{Exists: true, IsSymlink: true, SymlinkTarget: target}
	}
	if info.IsDir() {
		return hookFileSnapshot{Exists: true, Mode: info.Mode()}
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return hookFileSnapshot{Exists: true, Mode: info.Mode()}
	}
	return hookFileSnapshot{Exists: true, Mode: info.Mode().Perm(), Content: data}
}

func fileSnapshotEqual(a, b hookFileSnapshot) bool {
	if a.Exists != b.Exists || a.IsSymlink != b.IsSymlink {
		return false
	}
	if !a.Exists {
		return true
	}
	if a.IsSymlink {
		return a.SymlinkTarget == b.SymlinkTarget
	}
	return bytes.Equal(a.Content, b.Content)
}

func restoreFileSnapshot(root, rel string, snap hookFileSnapshot) error {
	absPath := filepath.Join(root, filepath.FromSlash(rel))
	if !snap.Exists {
		if err := os.RemoveAll(absPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		pruneEmptyParentDirs(root, filepath.Dir(absPath))
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return err
	}
	if snap.IsSymlink {
		_ = os.RemoveAll(absPath)
		return os.Symlink(snap.SymlinkTarget, absPath)
	}
	_ = os.RemoveAll(absPath)
	mode := snap.Mode
	if mode == 0 {
		mode = 0o644
	}
	return os.WriteFile(absPath, snap.Content, mode)
}

func pruneEmptyParentDirs(root, dir string) {
	cleanRoot := filepath.Clean(root)
	cur := filepath.Clean(dir)
	for cur != cleanRoot && cur != "." && cur != string(filepath.Separator) {
		if !strings.HasPrefix(cur, cleanRoot+string(filepath.Separator)) {
			break
		}
		if err := os.Remove(cur); err != nil {
			break
		}
		cur = filepath.Dir(cur)
	}
}

func gitPorcelainStatus(ctx context.Context, root string) (map[string]string, error) {
	cmd := gitCommand(ctx, "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	entries := map[string]string{}
	parts := bytes.Split(out, []byte{0})
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) < 4 {
			continue
		}
		xy := string(rec[:2])
		path := filepath.ToSlash(string(rec[3:]))
		entries[path] = xy
		if xy[0] == 'R' || xy[0] == 'C' || xy[1] == 'R' || xy[1] == 'C' {
			i++
		}
	}
	return entries, nil
}

func restoreHookWorkspace(ctx context.Context, root string, snap *hookWorkspaceSnapshot) ([]string, []HookPendingFile, error) {
	if snap == nil || !snap.InGitRepo {
		return nil, nil, nil
	}
	_ = os.RemoveAll(hookPendingDirPath(root))
	restoredSet := map[string]bool{}
	pendingByPath := map[string]HookPendingFile{}
	var errs []string

	stagePending := func(rel, action string) {
		entry, err := stashHookPendingFile(root, rel, action)
		if err != nil {
			errs = append(errs, fmt.Sprintf("stash %s: %v", rel, err))
			return
		}
		pendingByPath[rel] = entry
	}

	// Pass 1: restore .gitignore first so any newly-created files that were only
	// hidden by the updated .gitignore become visible to git status in Pass 2.
	curGitignore := captureFileSnapshot(filepath.Join(root, ".gitignore"))
	if !fileSnapshotEqual(snap.Gitignore, curGitignore) {
		action := "modified"
		if !snap.Gitignore.Exists {
			action = "created"
		} else if !curGitignore.Exists {
			action = "deleted"
		}
		stagePending(".gitignore", action)
		if err := restoreFileSnapshot(root, ".gitignore", snap.Gitignore); err != nil {
			errs = append(errs, fmt.Sprintf(".gitignore: %v", err))
		} else {
			restoredSet[".gitignore"] = true
		}
	}

	// Refresh matcher in case manifest changed during install.
	isManaged := buildHookManagedPathMatcher(root)
	matches := func(rel string) bool {
		return snap.ManagedPaths(rel) || isManaged(rel)
	}

	// Pass 2: inspect non-gitignored files under the original .gitignore.
	afterEntries, err := gitPorcelainStatus(ctx, root)
	if err != nil {
		return sortedKeys(restoredSet), sortedPendingFiles(pendingByPath), err
	}

	for rel, afterXY := range afterEntries {
		if rel == ".gitignore" || !matches(rel) {
			continue
		}
		_, existedInBefore := snap.BeforeEntries[rel]
		if !existedInBefore {
			if afterXY == "??" {
				stagePending(rel, "created")
				if err := restoreFileSnapshot(root, rel, hookFileSnapshot{Exists: false}); err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", rel, err))
				} else {
					restoredSet[rel] = true
				}
			} else {
				curSnap := captureFileSnapshot(filepath.Join(root, filepath.FromSlash(rel)))
				action := "modified"
				if !curSnap.Exists {
					action = "deleted"
				}
				stagePending(rel, action)
				if _, err := runGit(ctx, "-C", root, "checkout", "--", rel); err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", rel, err))
				} else {
					restoredSet[rel] = true
				}
			}
			continue
		}
		beforeSnap, hasBackup := snap.BeforeBackups[rel]
		if !hasBackup {
			continue
		}
		curSnap := captureFileSnapshot(filepath.Join(root, filepath.FromSlash(rel)))
		if !fileSnapshotEqual(beforeSnap, curSnap) {
			action := "modified"
			if !curSnap.Exists {
				action = "deleted"
			}
			stagePending(rel, action)
			if err := restoreFileSnapshot(root, rel, beforeSnap); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", rel, err))
			} else {
				restoredSet[rel] = true
			}
		}
	}

	// Restore any pre-existing dirty/untracked managed file that install deleted.
	for rel, beforeSnap := range snap.BeforeBackups {
		if rel == ".gitignore" || restoredSet[rel] {
			continue
		}
		curSnap := captureFileSnapshot(filepath.Join(root, filepath.FromSlash(rel)))
		if !fileSnapshotEqual(beforeSnap, curSnap) {
			action := "modified"
			if !curSnap.Exists {
				action = "deleted"
			}
			stagePending(rel, action)
			if err := restoreFileSnapshot(root, rel, beforeSnap); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", rel, err))
			} else {
				restoredSet[rel] = true
			}
		}
	}

	restored := sortedKeys(restoredSet)
	for rel, entry := range pendingByPath {
		if restoredSet[rel] {
			populatePendingBaseline(root, &entry)
			pendingByPath[rel] = entry
		}
	}
	pending := sortedPendingFiles(pendingByPath)
	if len(errs) > 0 {
		return restored, pending, errors.New(strings.Join(errs, "; "))
	}
	return restored, pending, nil
}

func populatePendingBaseline(root string, entry *HookPendingFile) {
	baseSnap := captureFileSnapshot(filepath.Join(root, filepath.FromSlash(entry.Path)))
	entry.BaseExists = baseSnap.Exists
	entry.BaseIsSymlink = baseSnap.IsSymlink
	entry.BaseSymlinkTarget = baseSnap.SymlinkTarget
	if baseSnap.Exists && !baseSnap.IsSymlink {
		sum := sha256.Sum256(baseSnap.Content)
		entry.BaseSHA256 = hex.EncodeToString(sum[:])
	}
}

func matchesPendingBaseline(root string, entry HookPendingFile) bool {
	cur := captureFileSnapshot(filepath.Join(root, filepath.FromSlash(entry.Path)))
	if cur.Exists != entry.BaseExists || cur.IsSymlink != entry.BaseIsSymlink {
		return false
	}
	if !cur.Exists {
		return true
	}
	if cur.IsSymlink {
		return cur.SymlinkTarget == entry.BaseSymlinkTarget
	}
	sum := sha256.Sum256(cur.Content)
	return hex.EncodeToString(sum[:]) == entry.BaseSHA256
}

type hookPendingManifest struct {
	Hook       string            `json:"hook,omitempty"`
	HeadCommit string            `json:"head_commit,omitempty"`
	CreatedAt  string            `json:"created_at,omitempty"`
	Files      []HookPendingFile `json:"files"`
}

type HookApplyOptions struct {
	Files []string
	Force bool
}

type HookApplyResult struct {
	Status    string            `json:"status"`
	Applied   []HookPendingFile `json:"applied,omitempty"`
	Remaining []HookPendingFile `json:"remaining,omitempty"`
}

func (r HookApplyResult) Text() string {
	if r.Status == "no_pending_changes" {
		return "No pending workspace changes from background git hooks.\n"
	}
	lines := []string{fmt.Sprintf("Applied %d pending workspace file(s):", len(r.Applied))}
	for _, f := range r.Applied {
		lines = append(lines, "- "+formatHookPendingLine(f))
	}
	if len(r.Remaining) > 0 {
		lines = append(lines, fmt.Sprintf("Remaining pending file(s): %d", len(r.Remaining)))
	}
	return strings.Join(lines, "\n") + "\n"
}

type HookDiscardResult struct {
	Status    string            `json:"status"`
	Discarded []HookPendingFile `json:"discarded,omitempty"`
}

func (r HookDiscardResult) Text() string {
	if r.Status == "no_pending_changes" {
		return "No pending workspace changes to discard.\n"
	}
	lines := []string{fmt.Sprintf("Discarded %d pending workspace file(s):", len(r.Discarded))}
	for _, f := range r.Discarded {
		lines = append(lines, "- "+formatHookPendingLine(f))
	}
	return strings.Join(lines, "\n") + "\n"
}

func formatHookPendingLine(f HookPendingFile) string {
	if f.IsSymlink && f.SymlinkTarget != "" {
		return fmt.Sprintf("%-8s %s -> %s", f.Action, f.Path, f.SymlinkTarget)
	}
	return fmt.Sprintf("%-8s %s", f.Action, f.Path)
}

func hookPendingDirPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(hookPendingDirRelPath))
}

func hookPendingManifestPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(hookPendingManifestRelPath))
}

func stashHookPendingFile(root, rel, action string) (HookPendingFile, error) {
	rel = filepath.ToSlash(strings.TrimSpace(rel))
	entry := HookPendingFile{
		Path:   rel,
		Action: action,
	}
	snap := captureFileSnapshot(filepath.Join(root, filepath.FromSlash(rel)))
	if !snap.Exists {
		entry.Action = "deleted"
		return entry, nil
	}
	if snap.IsSymlink {
		entry.IsSymlink = true
		entry.SymlinkTarget = snap.SymlinkTarget
		return entry, nil
	}
	payloadRel := filepath.ToSlash(filepath.Join("files", rel))
	payloadAbs := filepath.Join(hookPendingDirPath(root), filepath.FromSlash(payloadRel))
	if err := os.MkdirAll(filepath.Dir(payloadAbs), 0o755); err != nil {
		return entry, err
	}
	mode := snap.Mode.Perm()
	if mode == 0 {
		mode = 0o644
	}
	if err := os.WriteFile(payloadAbs, snap.Content, mode); err != nil {
		return entry, err
	}
	entry.Mode = uint32(mode)
	entry.PayloadPath = payloadRel
	return entry, nil
}

func saveHookPendingManifest(root string, m hookPendingManifest) error {
	manifestPath := hookPendingManifestPath(root)
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(manifestPath), "manifest-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, manifestPath)
}

func loadHookPendingManifest(root string) (*hookPendingManifest, error) {
	data, err := os.ReadFile(hookPendingManifestPath(root))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m hookPendingManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func readHookPendingFiles(root string) []HookPendingFile {
	m, err := loadHookPendingManifest(root)
	if err != nil || m == nil || len(m.Files) == 0 {
		return nil
	}
	return m.Files
}

func (a *App) HookPendingChanges() ([]HookPendingFile, error) {
	m, err := loadHookPendingManifest(a.Root)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, nil
	}
	return m.Files, nil
}

func (a *App) ApplyHookPendingChanges(ctx context.Context, opts HookApplyOptions) (*HookApplyResult, error) {
	ctx, unlock, err := acquireProjectWrite(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	defer unlock()

	pendingManifest, err := loadHookPendingManifest(a.Root)
	if err != nil {
		return nil, err
	}
	if pendingManifest == nil || len(pendingManifest.Files) == 0 {
		return &HookApplyResult{Status: "no_pending_changes"}, nil
	}

	selected := map[string]bool{}
	for _, f := range opts.Files {
		selected[filepath.ToSlash(strings.TrimSpace(f))] = true
	}
	if len(selected) > 0 {
		known := map[string]bool{}
		for _, f := range pendingManifest.Files {
			known[f.Path] = true
		}
		for f := range selected {
			if !known[f] {
				return nil, fmt.Errorf("pending hook change %q not found", f)
			}
		}
	}

	var toApply []HookPendingFile
	var remaining []HookPendingFile
	for _, entry := range pendingManifest.Files {
		if len(selected) > 0 && !selected[entry.Path] {
			remaining = append(remaining, entry)
			continue
		}
		toApply = append(toApply, entry)
	}

	if !opts.Force {
		if pendingManifest.HeadCommit != "" {
			if curHead := currentGitHeadCommit(ctx, a.Root); curHead != "" && curHead != pendingManifest.HeadCommit {
				return nil, fmt.Errorf("pending hook changes were captured on commit %s, but HEAD is now %s; run `ctxpm install` to resync or `ctxpm hooks apply --force` to apply anyway", shortCommitHash(pendingManifest.HeadCommit), shortCommitHash(curHead))
			}
		}
		var conflicts []string
		for _, entry := range toApply {
			if !matchesPendingBaseline(a.Root, entry) {
				conflicts = append(conflicts, entry.Path)
			}
		}
		if len(conflicts) > 0 {
			return nil, fmt.Errorf("pending hook changes conflict with local workspace edits (%s); run `ctxpm install` to resync or `ctxpm hooks apply --force` to overwrite", strings.Join(conflicts, ", "))
		}
	}

	var applied []HookPendingFile
	for _, entry := range toApply {
		if err := applyHookPendingEntry(a.Root, entry); err != nil {
			return nil, fmt.Errorf("apply %s: %w", entry.Path, err)
		}
		applied = append(applied, entry)
	}

	if err := reconcileHookPendingAfterUpdate(a.Root, pendingManifest, remaining); err != nil {
		return nil, err
	}
	return &HookApplyResult{
		Status:    "applied",
		Applied:   applied,
		Remaining: remaining,
	}, nil
}

func shortCommitHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

func (a *App) HookPendingDiff(ctx context.Context, files []string) (string, error) {
	pendingManifest, err := loadHookPendingManifest(a.Root)
	if err != nil {
		return "", err
	}
	if pendingManifest == nil || len(pendingManifest.Files) == 0 {
		return "", nil
	}
	selected := map[string]bool{}
	for _, f := range files {
		selected[filepath.ToSlash(strings.TrimSpace(f))] = true
	}
	if len(selected) > 0 {
		known := map[string]bool{}
		for _, f := range pendingManifest.Files {
			known[f.Path] = true
		}
		for f := range selected {
			if !known[f] {
				return "", fmt.Errorf("pending hook change %q not found", f)
			}
		}
	}

	var out strings.Builder
	for _, entry := range pendingManifest.Files {
		if len(selected) > 0 && !selected[entry.Path] {
			continue
		}
		diffText, err := diffHookPendingEntry(ctx, a.Root, entry)
		if err != nil {
			return "", err
		}
		out.WriteString(diffText)
	}
	return out.String(), nil
}

func diffHookPendingEntry(ctx context.Context, root string, entry HookPendingFile) (string, error) {
	curAbs := filepath.Join(root, filepath.FromSlash(entry.Path))
	curSnap := captureFileSnapshot(curAbs)

	if entry.IsSymlink || curSnap.IsSymlink {
		var b strings.Builder
		fmt.Fprintf(&b, "diff --ctxpm a/%s b/%s\n", entry.Path, entry.Path)
		switch {
		case !curSnap.Exists:
			fmt.Fprintf(&b, "--- /dev/null\n+++ b/%s\n", entry.Path)
		case curSnap.IsSymlink:
			fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n-symlink -> %s\n", entry.Path, entry.Path, curSnap.SymlinkTarget)
		default:
			fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n-(regular file)\n", entry.Path, entry.Path)
		}
		switch {
		case entry.Action == "deleted":
			b.WriteString("+(deleted)\n")
		case entry.IsSymlink:
			fmt.Fprintf(&b, "+symlink -> %s\n", entry.SymlinkTarget)
		default:
			b.WriteString("+(regular file)\n")
		}
		return b.String(), nil
	}

	var leftPath string
	var rightPath string
	var cleanup []string
	defer func() {
		for _, p := range cleanup {
			_ = os.Remove(p)
		}
	}()

	makeEmptyTemp := func() (string, error) {
		f, err := os.CreateTemp("", "ctxpm-diff-empty-*")
		if err != nil {
			return "", err
		}
		name := f.Name()
		_ = f.Close()
		cleanup = append(cleanup, name)
		return name, nil
	}

	if curSnap.Exists {
		leftPath = curAbs
	} else {
		p, err := makeEmptyTemp()
		if err != nil {
			return "", err
		}
		leftPath = p
	}

	if entry.Action == "deleted" {
		p, err := makeEmptyTemp()
		if err != nil {
			return "", err
		}
		rightPath = p
	} else {
		rightPath = filepath.Join(hookPendingDirPath(root), filepath.FromSlash(entry.PayloadPath))
	}

	cmd := gitCommand(ctx, "diff", "--no-index", "--no-color", "--", leftPath, rightPath)
	raw, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return "", fmt.Errorf("diff %s: %w", entry.Path, err)
		}
	}
	if len(raw) == 0 {
		return fmt.Sprintf("diff --ctxpm a/%s b/%s\n(no content changes)\n", entry.Path, entry.Path), nil
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			lines[i] = fmt.Sprintf("diff --git a/%s b/%s", entry.Path, entry.Path)
		case strings.HasPrefix(line, "--- "):
			if !curSnap.Exists {
				lines[i] = "--- /dev/null"
			} else {
				lines[i] = "--- a/" + entry.Path
			}
		case strings.HasPrefix(line, "+++ "):
			if entry.Action == "deleted" {
				lines[i] = "+++ /dev/null"
			} else {
				lines[i] = "+++ b/" + entry.Path
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

func (a *App) DiscardHookPendingChanges(ctx context.Context) (*HookDiscardResult, error) {
	ctx, unlock, err := acquireProjectWrite(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	defer unlock()

	pendingManifest, err := loadHookPendingManifest(a.Root)
	if err != nil {
		return nil, err
	}
	if pendingManifest == nil || len(pendingManifest.Files) == 0 {
		clearFailedHookInstallStatus(a.Root)
		return &HookDiscardResult{Status: "no_pending_changes"}, nil
	}
	discarded := append([]HookPendingFile(nil), pendingManifest.Files...)
	if err := reconcileHookPendingAfterUpdate(a.Root, pendingManifest, nil); err != nil {
		return nil, err
	}
	return &HookDiscardResult{
		Status:    "discarded",
		Discarded: discarded,
	}, nil
}

func applyHookPendingEntry(root string, entry HookPendingFile) error {
	absPath := filepath.Join(root, filepath.FromSlash(entry.Path))
	if entry.Action == "deleted" {
		if err := os.RemoveAll(absPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		pruneEmptyParentDirs(root, filepath.Dir(absPath))
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return err
	}
	if entry.IsSymlink {
		_ = os.RemoveAll(absPath)
		return os.Symlink(entry.SymlinkTarget, absPath)
	}
	payloadAbs := filepath.Join(hookPendingDirPath(root), filepath.FromSlash(entry.PayloadPath))
	data, err := os.ReadFile(payloadAbs)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(absPath)
	mode := os.FileMode(entry.Mode).Perm()
	if mode == 0 {
		mode = 0o644
	}
	return os.WriteFile(absPath, data, mode)
}

func reconcileHookPendingAfterUpdate(root string, pendingManifest *hookPendingManifest, remaining []HookPendingFile) error {
	if len(remaining) == 0 {
		_ = os.RemoveAll(hookPendingDirPath(root))
		status := readHookInstallStatus(root)
		if status != nil {
			if status.Status == "succeeded" {
				_ = os.Remove(hookInstallStatusPath(root))
			} else {
				status.RestoredFiles = nil
				status.PendingChanges = nil
				status.ApplyCommand = ""
				status.DiscardCommand = ""
				_ = writeHookInstallStatus(root, *status)
			}
		}
		return nil
	}
	pendingManifest.Files = remaining
	if err := saveHookPendingManifest(root, *pendingManifest); err != nil {
		return err
	}
	if status := readHookInstallStatus(root); status != nil {
		restored := make([]string, 0, len(remaining))
		for _, f := range remaining {
			restored = append(restored, f.Path)
		}
		status.RestoredFiles = restored
		status.PendingChanges = nil
		status.ApplyCommand = ""
		status.DiscardCommand = ""
		_ = writeHookInstallStatus(root, *status)
	}
	return nil
}

func sortedPendingFiles(m map[string]HookPendingFile) []HookPendingFile {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]HookPendingFile, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
