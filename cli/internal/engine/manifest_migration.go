package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"gopkg.in/yaml.v3"
)

// Capability probing avoids guessing which future release first supports v2.
// The probe is read-only and is also used before invoking a downloaded CLI.
type ManifestCapabilities struct {
	Version string   `json:"version"`
	Schemas []string `json:"schemas"`
}

func probeManifestSupport(ctx context.Context, executable, schema string) (*ManifestCapabilities, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, executable, "manifest", "capabilities", "--json")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("CLI %s does not advertise schema %s support; upgrade ctxpm before converting the manifest", executable, schema)
	}
	var capabilities ManifestCapabilities
	if err = json.Unmarshal(output, &capabilities); err != nil {
		return nil, fmt.Errorf("invalid CLI manifest capabilities: %w", err)
	}
	for _, supported := range capabilities.Schemas {
		if supported == schema {
			return &capabilities, nil
		}
	}
	return nil, fmt.Errorf("CLI %s does not support schema %s", executable, schema)
}
func requireProjectSchemaSupport(ctx context.Context, executable, root string) error {
	schemaVersion, err := readRawManifestSchemaVersion(root)
	if err != nil {
		return err
	}
	if schemaVersion == "" || schemaVersion == manifest.CurrentManifestVersion {
		return nil
	}
	_, err = probeManifestSupport(ctx, executable, schemaVersion)
	return err
}

func readRawManifestSchemaVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "ctxpm.yaml"))
	if err != nil {
		return "", err
	}
	var header struct {
		Version string `yaml:"version"`
	}
	if err := yaml.Unmarshal(data, &header); err != nil {
		return "", err
	}
	return strings.TrimSpace(header.Version), nil
}

type ManifestMigrationOptions struct {
	To     string
	DryRun bool
}
type ManifestMigrationResult struct {
	Status         string                        `json:"status"`
	From           string                        `json:"from"`
	To             string                        `json:"to"`
	ManifestPath   string                        `json:"manifest_path"`
	Preview        string                        `json:"preview,omitempty"`
	AgentsMigrated bool                          `json:"agents_migrated,omitempty"`
	Unpinned       []string                      `json:"unpinned,omitempty"`
	Relocations    []manifest.ResourceRelocation `json:"relocations,omitempty"`
	DiskSynced     bool                          `json:"disk_synced,omitempty"`
}

func (r ManifestMigrationResult) Text() string {
	text := fmt.Sprintf("Manifest migration: %s (%s -> %s)\n", r.Status, r.From, r.To)
	if r.AgentsMigrated {
		text += "Agents: migrated to default (all)\n"
	}
	if len(r.Unpinned) > 0 {
		text += fmt.Sprintf("Unpinned dependencies (%d): %s\n", len(r.Unpinned), joinStrings(r.Unpinned, ", "))
	}
	for _, rel := range r.Relocations {
		text += fmt.Sprintf("- relocate %s %s: %s -> %s\n", rel.Kind, rel.Name, rel.From, rel.To)
	}
	if r.DiskSynced {
		text += "Disk state synchronized: yes\n"
	}
	if r.Preview != "" {
		text += "\n" + r.Preview
	}
	return text
}

func joinStrings(items []string, sep string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += sep
		}
		out += item
	}
	return out
}

func (a *App) suggestManifestMigration() *MigrationSuggestion {
	m, manifestPath, err := manifest.Load(a.Root)
	if err != nil {
		return nil
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil
	}
	converted, relocations, err := manifest.MigrateGrouped(m)
	if err != nil {
		return nil
	}
	if m.Version == manifest.GroupedManifestVersion && bytes.Equal(converted, before) && len(relocations) == 0 {
		return nil
	}
	var unpinned []string
	for _, dep := range m.Dependencies {
		if !dep.IsLatestVersion() {
			unpinned = append(unpinned, dep.Name)
		}
	}
	agentsMigrated := len(m.Agents) > 0
	var parts []string
	if m.Version != manifest.GroupedManifestVersion {
		parts = append(parts, fmt.Sprintf("schema %s -> %s", m.Version, manifest.GroupedManifestVersion))
	}
	if agentsMigrated {
		parts = append(parts, "enroll all agents by default")
	}
	if len(unpinned) > 0 {
		parts = append(parts, fmt.Sprintf("unpin %d dependencies to default latest", len(unpinned)))
	}
	if len(relocations) > 0 {
		parts = append(parts, fmt.Sprintf("relocate %d non-standard paths", len(relocations)))
	}
	msg := "migrate ctxpm.yaml to schema 2.0 defaults"
	if len(parts) > 0 {
		msg += " (" + joinStrings(parts, ", ") + ")"
	}
	return &MigrationSuggestion{
		Available:      true,
		TargetSchema:   manifest.GroupedManifestVersion,
		AgentsMigrated: agentsMigrated,
		Unpinned:       unpinned,
		Relocations:    len(relocations),
		PreviewCommand: "ctxpm manifest migrate --to 2.0 --dry-run",
		ApplyCommand:   "ctxpm manifest migrate --to 2.0",
		Message:        msg,
	}
}

func (a *App) MigrateManifest(ctx context.Context, opts ManifestMigrationOptions) (*ManifestMigrationResult, error) {
	if opts.To != manifest.GroupedManifestVersion {
		return nil, fmt.Errorf("unsupported migration target %q; use 2.0", opts.To)
	}
	m, manifestPath, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	converted, relocations, err := manifest.MigrateGrouped(m)
	if err != nil {
		return nil, err
	}
	parsed, err := manifest.Parse(converted)
	if err != nil {
		return nil, err
	}
	var unpinned []string
	for _, dep := range m.Dependencies {
		if !dep.IsLatestVersion() {
			unpinned = append(unpinned, dep.Name)
		}
	}
	agentsMigrated := len(m.Agents) > 0
	result := &ManifestMigrationResult{
		From:           m.Version,
		To:             opts.To,
		ManifestPath:   manifestPath,
		AgentsMigrated: agentsMigrated,
		Unpinned:       unpinned,
		Relocations:    relocations,
	}
	if m.Version == opts.To && bytes.Equal(converted, before) && len(relocations) == 0 {
		result.Status = "up_to_date"
		return result, nil
	}
	// An old locked release would otherwise replace this CLI during install and
	// rewrite the new document. Verify the installed release without networking.
	if dep, ok := findDependency(m.Dependencies, "ctxpm"); ok {
		if !dep.IsLatestVersion() && !isCtxpmReleaseVersion(dep.Version) {
			return nil, errors.New("ctxpm must be locked to a schema-capable Release before manifest migration; upgrade it in schema 1.0 first")
		}
		cliPath := filepath.Join(a.Root, ".ctxpm", "dependencies", "skills", "ctxpm", "cli", "ctxpm")
		if runtime.GOOS == "windows" {
			if _, err := os.Stat(cliPath + ".exe"); err == nil {
				cliPath += ".exe"
			}
		}
		capabilities, err := probeManifestSupport(ctx, cliPath, opts.To)
		if err != nil {
			return nil, err
		}
		if !dep.IsLatestVersion() && canonicalCtxpmReleaseVersion(capabilities.Version) != canonicalCtxpmReleaseVersion(dep.Version) {
			return nil, fmt.Errorf("installed ctxpm CLI version %q does not match locked release %q", capabilities.Version, dep.Version)
		}
	}
	// Preflight all disk relocations before changing any files.
	if err := preflightRelocations(a.Root, relocations); err != nil {
		return nil, err
	}
	result.Preview = string(converted)
	if opts.DryRun {
		result.Status = "dry_run"
		return result, nil
	}
	_, unlock, err := acquireProjectWrite(ctx, a.Root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	current, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(current, before) {
		return nil, errors.New("manifest changed during migration preflight; rerun migration")
	}
	if err := applyRelocations(a.Root, relocations); err != nil {
		return nil, err
	}
	if err := seedInstalledStateForMigration(a.Root, m, parsed); err != nil {
		return nil, err
	}
	snapshot, err := snapshotTransactionTarget(manifestPath)
	if err != nil {
		return nil, err
	}
	stage, payload, err := newTransactionStage(manifestPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		if _, err := os.Stat(projectTransactionPath(a.Root)); os.IsNotExist(err) {
			_ = os.RemoveAll(stage)
		}
	}()
	info, err := os.Stat(manifestPath)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(payload, converted, info.Mode().Perm()); err != nil {
		return nil, err
	}
	if err = commitProjectTransaction(a.Root, []transactionTarget{{Destination: manifestPath, Stage: stage, Expected: &snapshot}}); err != nil {
		return nil, err
	}
	if err := syncMigratedDiskState(a.Root, parsed); err != nil {
		return nil, err
	}
	result.Status = "migrated"
	result.DiskSynced = true
	result.Preview = ""
	return result, nil
}

func preflightRelocations(root string, relocations []manifest.ResourceRelocation) error {
	movingSources := map[string]bool{}
	existingSources := make([]manifest.ResourceRelocation, 0, len(relocations))
	for _, rel := range relocations {
		srcAbs := filepath.Join(root, filepath.FromSlash(rel.From))
		if _, err := os.Lstat(srcAbs); err == nil {
			movingSources[filepath.Clean(srcAbs)] = true
			existingSources = append(existingSources, rel)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, rel := range existingSources {
		dstAbs := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel.To)))
		if _, err := os.Lstat(dstAbs); err == nil && !movingSources[dstAbs] {
			return fmt.Errorf("cannot relocate %s %q from %q to %q: destination already exists", rel.Kind, rel.Name, rel.From, rel.To)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func applyRelocations(root string, relocations []manifest.ResourceRelocation) error {
	type pendingMove struct {
		rel      manifest.ResourceRelocation
		tempPath string
	}
	var moves []pendingMove
	for _, rel := range relocations {
		srcAbs := filepath.Join(root, filepath.FromSlash(rel.From))
		if _, err := os.Lstat(srcAbs); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		moves = append(moves, pendingMove{rel: rel})
	}
	if len(moves) == 0 {
		return nil
	}
	stageDir, err := os.MkdirTemp(filepath.Join(root, ".ctxpm"), ".migrate-relocate-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	for i := range moves {
		tmp := filepath.Join(stageDir, fmt.Sprintf("item-%d", i))
		srcAbs := filepath.Join(root, filepath.FromSlash(moves[i].rel.From))
		if err := movePath(srcAbs, tmp); err != nil {
			return fmt.Errorf("relocate %s %q: %w", moves[i].rel.Kind, moves[i].rel.Name, err)
		}
		moves[i].tempPath = tmp
	}
	for _, m := range moves {
		dstAbs := filepath.Join(root, filepath.FromSlash(m.rel.To))
		if err := movePath(m.tempPath, dstAbs); err != nil {
			return fmt.Errorf("relocate %s %q to %q: %w", m.rel.Kind, m.rel.Name, m.rel.To, err)
		}
	}
	return nil
}

func movePath(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	if err := replacePath(from, to); err != nil {
		return err
	}
	return os.RemoveAll(from)
}

func seedInstalledStateForMigration(root string, before, after *manifest.Manifest) error {
	state := loadInstallState(root)
	allAfter := append(append([]manifest.Resource(nil), after.Dependencies...), after.Packages...)
	afterByName := map[string]manifest.Resource{}
	for _, dep := range after.Dependencies {
		afterByName[dep.Name] = dep
	}
	changed := false
	for _, orig := range before.Dependencies {
		if orig.Name == "ctxpm" || orig.Source == nil || orig.IsLatestVersion() {
			continue
		}
		nextDep, ok := afterByName[orig.Name]
		if !ok {
			continue
		}
		localPath := filepath.Join(root, filepath.FromSlash(nextDep.Path))
		if err := validateResolvedResource(localPath, nextDep); err != nil {
			continue
		}
		nextCopy := nextDep
		nextCopy.Version = orig.Version
		rec, err := overlayInstallRecordAt(localPath, nextCopy, allAfter)
		if err != nil {
			continue
		}
		state.Dependencies[nextDep.Name] = rec
		changed = true
	}
	if !changed {
		return nil
	}
	return saveInstallState(root, state)
}

func syncMigratedDiskState(root string, m *manifest.Manifest) error {
	if _, err := syncManagedEntrypoints(root, m, false); err != nil {
		return err
	}
	allResources := append(append([]manifest.Resource(nil), m.Dependencies...), m.Packages...)
	for _, res := range allResources {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(res.Path))); err == nil {
			if err := ensureCompatibility(root, m.Agents, res); err != nil {
				return err
			}
		}
	}
	if _, err := pruneStaleCtxpmLinks(root, m, "", false, nil); err != nil {
		return err
	}
	gitignorePath := filepath.Join(root, ".gitignore")
	gitignoreRules := dedupe(append(
		append([]string{".ctxpm/dependencies/", ".ctxpm/state/", ".ctxpm/cache/"}, managedHookGitignoreRules(gitignorePath)...),
		compatibilityGitignoreRules(m.Agents, allResources)...,
	))
	if _, err := ensureGitignoreRules(gitignorePath, gitignoreRules); err != nil {
		return err
	}
	if _, err := migrateEntrypointGitignore(root, managedEntrypointRules(m)); err != nil {
		return err
	}
	return nil
}
