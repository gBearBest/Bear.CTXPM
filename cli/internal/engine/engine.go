package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/source"
)

const userAgent = "Bear.CTXPM ctxpm CLI"

type App struct {
	Root string
}

func New(root string) *App {
	return &App{Root: root}
}

func ensureManifestVersion(root string, allowMissing bool) error {
	_, err := manifest.SyncVersion(root)
	if err == nil {
		return nil
	}
	if allowMissing && errors.Is(err, manifest.ErrNotFound) {
		return nil
	}
	return err
}

func requireCurrentManifestSchema(m *manifest.Manifest) error {
	if m != nil && m.Version != manifest.CurrentManifestVersion {
		return fmt.Errorf("ctxpm.yaml uses legacy schema %s; run 'ctxpm manifest migrate --to %s' first", m.Version, manifest.CurrentManifestVersion)
	}
	return nil
}

type textResult interface {
	Text() string
}

type InitOptions struct {
	Agent          string
	ProjectName    string
	CurrentVersion string
	Force          bool
	DryRun         bool
	Progress       func(ProgressEvent)
}

type InitResult struct {
	ManifestPath               string   `json:"manifest_path"`
	Files                      []string `json:"files"`
	DryRun                     bool     `json:"dry_run"`
	Agent                      string   `json:"agent"`
	EntrypointFile             string   `json:"entrypoint_file"`
	EntrypointSourceFile       string   `json:"entrypoint_source_file"`
	PackagesCreated            []string `json:"packages_created,omitempty"`
	DependenciesCreated        []string `json:"dependencies_created,omitempty"`
	MigratedResources          []string `json:"migrated_resources,omitempty"`
	GitignoreUpdated           bool     `json:"gitignore_updated"`
	GitStaged                  []string `json:"git_staged,omitempty"`
	OwnershipConfirmed         []string `json:"ownership_confirmed,omitempty"`
	OwnershipInferred          []string `json:"ownership_inferred,omitempty"`
	UnresolvedResources        []string `json:"unresolved_resources,omitempty"`
	CtxpmDependencyStatus      string   `json:"ctxpm_dependency_status,omitempty"`
	CtxpmCompatibilityComplete bool     `json:"ctxpm_compatibility_complete"`
	ManagedEntrypointUpdated   bool     `json:"managed_entrypoint_updated"`
	CtxpmYAMLStatus            string   `json:"ctxpm_yaml_status,omitempty"`
	LocalCLIStatus             string   `json:"local_cli_status,omitempty"`
	GitHooksStatus             string   `json:"git_hooks_status,omitempty"`
	Warnings                   []string `json:"warnings,omitempty"`
	AgentDetectionEvidence     []string `json:"agent_detection_evidence,omitempty"`
	AgentDetectionSource       string   `json:"agent_detection_source,omitempty"`
}

func (r InitResult) Text() string {
	lines := []string{
		fmt.Sprintf("Initialized ctxpm project (%s)", ternary(r.DryRun, "dry-run", "applied")),
		fmt.Sprintf("Agent: %s", r.Agent),
		fmt.Sprintf("Entrypoint source: %s", r.EntrypointSourceFile),
		fmt.Sprintf("Root entrypoint alias: %s", r.EntrypointFile),
		fmt.Sprintf("Manifest: %s", r.ManifestPath),
	}
	lines = append(lines, fmt.Sprintf("ctxpm dependency: %s", fallbackString(r.CtxpmDependencyStatus, "unchanged")))
	lines = append(lines, fmt.Sprintf("Local CLI: %s", fallbackString(r.LocalCLIStatus, "not prepared")))
	lines = append(lines, fmt.Sprintf("Git hooks: %s", fallbackString(r.GitHooksStatus, "not configured")))
	lines = append(lines, fmt.Sprintf("Managed entrypoint updated: %s", ternary(r.ManagedEntrypointUpdated, "yes", "no")))
	lines = append(lines, fmt.Sprintf("ctxpm compatibility complete: %s", ternary(r.CtxpmCompatibilityComplete, "yes", "no")))
	lines = append(lines, fmt.Sprintf(".gitignore updated: %s", ternary(r.GitignoreUpdated, "yes", "no")))
	if len(r.PackagesCreated) > 0 {
		lines = append(lines, "Packages created:")
		for _, item := range r.PackagesCreated {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.DependenciesCreated) > 0 {
		lines = append(lines, "Dependencies created:")
		for _, item := range r.DependenciesCreated {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.MigratedResources) > 0 {
		lines = append(lines, "Migrated existing resources:")
		for _, item := range r.MigratedResources {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.OwnershipInferred) > 0 {
		lines = append(lines, "Ownership inferred from project evidence:")
		for _, item := range r.OwnershipInferred {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.UnresolvedResources) > 0 {
		lines = append(lines, "Unresolved resources:")
		for _, item := range r.UnresolvedResources {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.Warnings) > 0 {
		lines = append(lines, "Warnings:")
		for _, item := range r.Warnings {
			lines = append(lines, "- "+item)
		}
	}
	for _, item := range r.GitStaged {
		lines = append(lines, "git staged: "+item)
	}
	lines = append(lines, "Files touched:")
	for _, item := range r.Files {
		lines = append(lines, "- "+item)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Init(opts InitOptions) (*InitResult, error) {
	if !opts.DryRun {
		_, unlock, err := acquireProjectWrite(context.Background(), a.Root)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	projectName := strings.TrimSpace(opts.ProjectName)
	if projectName == "" {
		projectName = filepath.Base(a.Root)
	}

	if err := ensureManifestVersion(a.Root, true); err != nil {
		return nil, err
	}
	m, manifestPath, err := manifest.Load(a.Root)
	switch {
	case err == nil:
	case errors.Is(err, manifest.ErrNotFound):
		m = nil
	default:
		return nil, err
	}
	if m != nil {
		if err := requireCurrentManifestSchema(m); err != nil {
			return nil, err
		}
	}
	requestedAgent := strings.TrimSpace(opts.Agent)
	discovery := detectInitAgent(a.Root, opts.Agent, m)
	opts.Agent = discovery.agent
	if m == nil {
		var initialAgents []string
		if requestedAgent != "" && manifest.NormalizeAgent(requestedAgent) != manifest.AllAgentsProfile {
			initialAgents = []string{requestedAgent}
		}
		m = &manifest.Manifest{
			Version:      manifest.CurrentManifestVersion,
			Project:      manifest.Project{Name: projectName},
			Agents:       initialAgents,
			UpdatePolicy: manifest.DefaultPolicy(),
			Dependencies: []manifest.Resource{},
			Packages:     []manifest.Resource{},
		}
	}

	if strings.TrimSpace(m.Project.Name) == "" || opts.Force {
		m.Project.Name = projectName
	}
	m.Agents = filterEmptyStrings(m.Agents)
	if manifest.NormalizeAgent(requestedAgent) == manifest.AllAgentsProfile {
		m.Agents = nil
	} else if requestedAgent != "" {
		if !manifest.IsAllAgents(m.Agents) || !manifest.IsKnownAgent(requestedAgent) {
			m.Agents = appendIfMissing(m.Agents, requestedAgent)
		}
	}
	normalizeSharedEntrypoints(m)
	if m.UpdatePolicy.Enabled == nil && strings.TrimSpace(m.UpdatePolicy.Interval) == "" && m.UpdatePolicy.IncludeSelf == nil {
		m.UpdatePolicy = manifest.DefaultPolicy()
	}

	files := []string{}
	dirs := []string{
		filepath.Join(a.Root, ".ctxpm", "dependencies", "skills"),
		filepath.Join(a.Root, ".ctxpm", "dependencies", "rules"),
		filepath.Join(a.Root, ".ctxpm", "dependencies", "specs"),
		filepath.Join(a.Root, ".ctxpm", "dependencies", "prompts"),
		filepath.Join(a.Root, ".ctxpm", "dependencies", "mcp"),
		filepath.Join(a.Root, ".ctxpm", "dependencies", "memories"),
		filepath.Join(a.Root, ".ctxpm", "packages", "skills"),
		filepath.Join(a.Root, ".ctxpm", "packages", "rules"),
		filepath.Join(a.Root, ".ctxpm", "packages", "specs"),
		filepath.Join(a.Root, ".ctxpm", "packages", "prompts"),
		filepath.Join(a.Root, ".ctxpm", "packages", "mcp"),
		filepath.Join(a.Root, ".ctxpm", "packages", "memories"),
		filepath.Join(a.Root, ".ctxpm", "state"),
	}
	for _, dir := range dirs {
		files = append(files, dir)
		if !opts.DryRun {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
	}

	resourcePlan, err := scanAndMigrateResources(a.Root, m, projectName, opts.DryRun)
	if err != nil {
		return nil, err
	}
	for _, pkg := range resourcePlan.packages {
		m.Packages = append(m.Packages, pkg)
	}
	for _, dep := range resourcePlan.dependencies {
		m.Dependencies = append(m.Dependencies, dep)
	}
	sortResources(m.Packages)
	sortResources(m.Dependencies)

	entrypointFile := filepath.Join(a.Root, manifest.CanonicalEntrypointSourceFile())
	files = append(files, entrypointFile)
	for _, wrapperRel := range manifest.BootstrapWrapperFiles() {
		files = append(files, filepath.Join(a.Root, filepath.FromSlash(wrapperRel)))
	}
	if !opts.DryRun {
		entrypointFiles, err := syncManagedEntrypoints(a.Root, m, opts.Force)
		if err != nil {
			return nil, err
		}
		files = append(files, entrypointFiles...)
		wrapperFiles, err := syncBootstrapWrappers(a.Root)
		if err != nil {
			return nil, err
		}
		files = append(files, wrapperFiles...)
	}

	currentCtxpmVersion := currentCtxpmManifestVersion(opts.CurrentVersion)
	manifestCtxpmVersion := ""
	if existing, ok := findDependency(m.Dependencies, "ctxpm"); ok && !existing.IsLatestVersion() {
		manifestCtxpmVersion = existing.Version
	}
	ctxpmResource := bundledCtxpmResource(m.Agents, manifestCtxpmVersion)
	upsertManagedDependency(&m.Dependencies, ctxpmResource)

	gitignorePath := filepath.Join(a.Root, ".gitignore")
	files = append(files, gitignorePath)
	gitignoreUpdated := false
	ctxpmStatus := "planned"
	ctxpmYAMLStatus := "planned"
	localCLIStatus := ""
	gitHooksStatus := "planned"
	if !opts.DryRun {
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "release", Name: "ctxpm"})
		bundled, err := ensureBundledCtxpm(a.Root, m.Agents, manifestCtxpmVersion)
		if err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: "failed", Err: err})
			return nil, err
		}
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: bundled.Status, Version: currentCtxpmVersion})
		ctxpmResource = bundled.Resource
		upsertManagedDependency(&m.Dependencies, ctxpmResource)
		files = append(files, bundled.Files...)
		ctxpmStatus = bundled.Status
		ctxpmYAMLStatus = bundled.YAMLStatus
		localCLIStatus = bundled.LocalCLIStatus
		resourcePlan.warnings = append(resourcePlan.warnings, bundled.Warnings...)

		gitignoreRules := dedupe(append(
			[]string{".ctxpm/dependencies/", ".ctxpm/state/", ".ctxpm/cache/"},
			compatibilityGitignoreRules(m.Agents, m.Dependencies)...,
		))
		gitignoreRules = dedupe(append(gitignoreRules, compatibilityGitignoreRules(m.Agents, m.Packages)...))
		updated, err := ensureGitignoreRules(gitignorePath, gitignoreRules)
		if err != nil {
			return nil, err
		}
		migrated, err := migrateEntrypointGitignore(a.Root, managedEntrypointRules(m))
		if err != nil {
			return nil, err
		}
		gitignoreUpdated = updated || migrated
		resourcePlan.warnings = append(resourcePlan.warnings, entrypointCommitGuidance(a.Root, m)...)
		if _, err := manifest.Save(a.Root, m); err != nil {
			return nil, err
		}
		status, err := a.enableHooksByDefault(context.Background())
		if err != nil {
			gitHooksStatus = "failed"
			resourcePlan.warnings = append(resourcePlan.warnings, fmt.Sprintf("could not enable default Git hooks: %v", err))
		} else {
			gitHooksStatus = status
		}
	} else {
		ctxpmStatus = "planned"
		ctxpmYAMLStatus = "planned"
		localCLIStatus = "planned"
	}
	files = append(files, resourcePlan.files...)
	sort.Strings(files)

	return &InitResult{
		ManifestPath:               manifestPath,
		Files:                      dedupe(files),
		DryRun:                     opts.DryRun,
		Agent:                      opts.Agent,
		EntrypointFile:             manifest.CanonicalEntrypointFile(),
		EntrypointSourceFile:       manifest.CanonicalEntrypointSourceFile(),
		PackagesCreated:            resourceNames(resourcePlan.packages),
		DependenciesCreated:        dedupe(append(resourceNames(resourcePlan.dependencies), "ctxpm")),
		MigratedResources:          resourcePlan.migrated,
		GitignoreUpdated:           gitignoreUpdated,
		OwnershipConfirmed:         nil,
		OwnershipInferred:          dedupe(append(discovery.evidence, resourcePlan.ownershipInferred...)),
		UnresolvedResources:        dedupe(resourcePlan.unresolved),
		CtxpmDependencyStatus:      ctxpmStatus,
		CtxpmCompatibilityComplete: len(manifest.DerivedCompatibilityPaths(m.Agents, ctxpmResource)) > 0,
		ManagedEntrypointUpdated:   true,
		CtxpmYAMLStatus:            ctxpmYAMLStatus,
		LocalCLIStatus:             localCLIStatus,
		GitHooksStatus:             gitHooksStatus,
		Warnings:                   dedupe(append(discovery.warnings, resourcePlan.warnings...)),
		AgentDetectionEvidence:     discovery.evidence,
		AgentDetectionSource:       discovery.entrypointSource,
	}, nil
}

type AddOptions struct {
	SourceURL    string
	Type         string
	Name         string
	Skill        string
	Layout       string
	SourceType   string
	SourcePath   string
	Ref          string
	Entry        string
	Files        []string
	NormalizeURL bool
	DryRun       bool
	Progress     func(ProgressEvent)
}

type AddResult struct {
	Status       string            `json:"status"`
	ManifestPath string            `json:"manifest_path"`
	Resource     manifest.Resource `json:"resource"`
	Warnings     []string          `json:"warnings,omitempty"`
}

func (r AddResult) Text() string {
	lines := []string{
		fmt.Sprintf("Add status: %s", r.Status),
		fmt.Sprintf("- %s [%s] %s", r.Resource.Name, r.Resource.Source.Type, r.Resource.Path),
	}
	if len(r.Warnings) > 0 {
		lines = append(lines, "Warnings:")
		for _, warning := range r.Warnings {
			lines = append(lines, "- "+warning)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Add(ctx context.Context, opts AddOptions) (*AddResult, error) {
	if !opts.DryRun {
		var unlock func()
		var err error
		ctx, unlock, err = acquireProjectWrite(ctx, a.Root)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	if err := ensureManifestVersion(a.Root, false); err != nil {
		return nil, err
	}
	m, manifestPath, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	if err := requireCurrentManifestSchema(m); err != nil {
		return nil, err
	}
	ctx = withGitFetchScope(ctx)
	resourceType := strings.TrimSpace(opts.Type)
	if resourceType == "" {
		if strings.TrimSpace(opts.Skill) != "" {
			resourceType = "skill"
		} else if sh, ok := source.ParseGitHubShorthand(opts.SourceURL); ok && sh.Skill != "" {
			resourceType = "skill"
		}
	}
	detectionInput := source.DetectionInput{
		RawURL:       opts.SourceURL,
		ResourceType: resourceType,
		Name:         opts.Name,
		Skill:        opts.Skill,
		Layout:       opts.Layout,
		SourceType:   opts.SourceType,
		SourcePath:   opts.SourcePath,
		Ref:          opts.Ref,
		Entry:        opts.Entry,
		Files:        opts.Files,
	}
	detected, err := source.Detect(ctx, detectionInput)
	if err != nil {
		return nil, err
	}
	if detected.NeedsDiscovery {
		detected, err = a.discoverAndSelectGitSkill(ctx, detected, detectionInput)
		if err != nil {
			return nil, err
		}
	}
	warnings := applyAddSSHPortability(ctx, &detected.Resource, opts.NormalizeURL)
	if err := manifest.CheckDerivedPath(detected.Resource, "dependency"); err != nil {
		return nil, err
	}
	m.Dependencies = append(m.Dependencies, detected.Resource)
	if err := m.Validate(); err != nil {
		return nil, err
	}
	m.Dependencies = m.Dependencies[:len(m.Dependencies)-1]
	if m.HasResource(detected.Name) {
		return nil, fmt.Errorf("resource %q already exists in ctxpm.yaml", detected.Name)
	}

	if !opts.DryRun {
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: detected.Name})
		installed, err := a.installResource(ctx, m.Agents, &detected.Resource, "")
		if err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: detected.Name, Status: "failed", Err: err})
			return nil, err
		}
		installState := loadInstallState(a.Root)
		if err := recordInstalledDependencyVersion(a.Root, &installState, detected.Resource, installed.Version); err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: detected.Name, Status: "failed", Err: err})
			return nil, err
		}
		if err := saveInstallState(a.Root, installState); err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: detected.Name, Status: "failed", Err: err})
			return nil, err
		}
		detected.Resource.Version = ""
		if _, err := manifest.AddDependency(a.Root, detected.Resource); err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: detected.Name, Status: "failed", Err: err})
			return nil, err
		}
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: detected.Name, Status: "added", Version: installed.Version})
	} else {
		_, _ = a.resolveLatestVersion(ctx, detected.Resource)
		detected.Resource.Version = ""
	}

	return &AddResult{
		Status:       ternary(opts.DryRun, "dry_run", "added"),
		ManifestPath: manifestPath,
		Resource:     detected.Resource,
		Warnings:     warnings,
	}, nil
}

func applyAddSSHPortability(ctx context.Context, resource *manifest.Resource, normalizeURL bool) []string {
	if resource == nil || resource.Source == nil || resource.Source.NormalizedType() != "git" {
		return nil
	}
	portability := source.CheckSSHURLPortability(ctx, resource.Source.URL)
	if normalizeURL && portability.NormalizedSSHURL != "" {
		resource.Source.URL = portability.NormalizedSSHURL
		portability = source.CheckSSHURLPortability(ctx, resource.Source.URL)
	}
	if !portability.NonPortable {
		return nil
	}
	warning := portability.Warning
	if !normalizeURL && portability.NormalizedSSHURL != "" {
		warning += "; rerun with --normalize-url to rewrite it automatically"
	}
	return []string{warning}
}

type ResourceListItem struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Path       string `json:"path"`
	SourceType string `json:"source_type,omitempty"`
	Version    string `json:"version,omitempty"`
	Status     string `json:"status"`
}

type ListOptions struct {
	Type string
	Kind string
}

type ListResult struct {
	Items []ResourceListItem `json:"items"`
}

func (r ListResult) Text() string {
	lines := []string{}
	for _, item := range r.Items {
		line := fmt.Sprintf("- %s [%s/%s] path=%s status=%s", item.Name, item.Kind, item.Type, item.Path, item.Status)
		if item.SourceType != "" {
			line += " source=" + item.SourceType
		}
		if item.Version != "" {
			line += " version=" + item.Version
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "No resources found.\n"
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) List(opts ListOptions) (*ListResult, error) {
	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	items := []ResourceListItem{}
	appendResource := func(kind string, resource manifest.Resource) {
		if opts.Kind != "" && opts.Kind != kind {
			return
		}
		if opts.Type != "" && opts.Type != resource.Type {
			return
		}
		item := ResourceListItem{
			Kind:    kind,
			Name:    resource.Name,
			Type:    resource.Type,
			Path:    resource.Path,
			Version: resource.EffectiveVersion(),
			Status:  localStatus(a.Root, m.Agents, resource),
		}
		if resource.Source != nil {
			item.SourceType = resource.Source.NormalizedType()
		}
		items = append(items, item)
	}
	for _, dep := range m.Dependencies {
		appendResource("dependency", dep)
	}
	for _, pkg := range m.Packages {
		appendResource("package", pkg)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind == items[j].Kind {
			return items[i].Name < items[j].Name
		}
		return items[i].Kind < items[j].Kind
	})
	return &ListResult{Items: items}, nil
}

type ValidateResult struct {
	OK       bool     `json:"ok"`
	Issues   []string `json:"issues"`
	Warnings []string `json:"warnings,omitempty"`
}

func (r ValidateResult) Text() string {
	if r.OK && len(r.Warnings) == 0 {
		return "Validation succeeded.\n"
	}
	var lines []string
	if r.OK {
		lines = append(lines, "Validation succeeded with warnings:")
	} else {
		lines = append(lines, "Validation failed:")
		for _, issue := range r.Issues {
			lines = append(lines, "- "+issue)
		}
	}
	if len(r.Warnings) > 0 {
		lines = append(lines, "Warnings:")
		for _, warning := range r.Warnings {
			lines = append(lines, "- "+warning)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Validate() (*ValidateResult, error) {
	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	issues := []string{}
	warnings := []string{}
	if err := m.Validate(); err != nil {
		issues = append(issues, err.Error())
	}
	issues = append(issues, validateManagedEntrypoints(a.Root, m)...)
	for _, dep := range m.Dependencies {
		if dep.Source != nil && dep.Source.NormalizedType() == "git" {
			if portability := source.CheckSSHURLPortability(context.Background(), dep.Source.URL); portability.NonPortable {
				warnings = append(warnings, fmt.Sprintf("dependency %q: %s", dep.Name, portability.Warning))
			}
		}
		abs := filepath.Join(a.Root, filepath.FromSlash(dep.Path))
		if err := validateResolvedResource(abs, dep); err != nil {
			issues = append(issues, err.Error())
		}
		issues = append(issues, validateMemoryResource(abs, dep)...)
		for _, compat := range manifest.DerivedCompatibilityPaths(m.Agents, dep) {
			compatAbs := filepath.Join(a.Root, filepath.FromSlash(compat))
			if _, err := os.Lstat(compatAbs); err != nil {
				issues = append(issues, fmt.Sprintf("compatibility path %q is missing", compat))
			}
		}
	}
	for _, pkg := range m.Packages {
		abs := filepath.Join(a.Root, filepath.FromSlash(pkg.Path))
		if err := validateResolvedResource(abs, pkg); err != nil {
			issues = append(issues, err.Error())
		}
		issues = append(issues, validateMemoryResource(abs, pkg)...)
		for _, compat := range manifest.DerivedCompatibilityPaths(m.Agents, pkg) {
			compatAbs := filepath.Join(a.Root, filepath.FromSlash(compat))
			if _, err := os.Lstat(compatAbs); err != nil {
				issues = append(issues, fmt.Sprintf("compatibility path %q is missing", compat))
			}
		}
	}
	return &ValidateResult{OK: len(issues) == 0, Issues: issues, Warnings: dedupe(warnings)}, nil
}

type InstallOptions struct {
	Type                string
	Only                string
	Force               bool
	DryRun              bool
	CurrentVersion      string
	BundledCtxpmRelease bool
	SkipCtxpmRelease    bool
	AllowReexec         bool
	ReexecArgs          []string
	FromGitHook         bool
	SkipDependencies    map[string]bool
	Progress            func(ProgressEvent)
}

type ProgressPhase string

const (
	ProgressStart   ProgressPhase = "start"
	ProgressResolve ProgressPhase = "resolve"
	ProgressDone    ProgressPhase = "done"
)

type ProgressEvent struct {
	Phase   ProgressPhase
	Kind    string
	Name    string
	Version string
	Status  string
	Err     error
}

func emitProgress(fn func(ProgressEvent), ev ProgressEvent) {
	if fn != nil {
		fn(ev)
	}
}

type InstallAction struct {
	Kind    string `json:"kind,omitempty"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
}

type InstallResult struct {
	Status       string          `json:"status"`
	Actions      []InstallAction `json:"actions"`
	RemovedLinks []string        `json:"removed_links,omitempty"`
	Warnings     []string        `json:"warnings,omitempty"`
	Reexeced     bool            `json:"-"`
}

func (r InstallResult) Text() string {
	lines := []string{"Install status: " + r.Status}
	for _, item := range r.Actions {
		if item.Kind == "link" && item.Status == "removed_stale_link" {
			lines = append(lines, "- removed stale link: "+item.Name)
			continue
		}
		if item.Kind == "link" && item.Status == "would_remove_stale_link" {
			lines = append(lines, "- would remove stale link: "+item.Name)
			continue
		}
		line := fmt.Sprintf("- %s [%s]", item.Name, item.Status)
		if item.Kind != "" {
			line += " kind=" + item.Kind
		}
		if item.Version != "" {
			line += " version=" + item.Version
		}
		lines = append(lines, line)
	}
	for _, warning := range r.Warnings {
		lines = append(lines, "- "+warning)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Install(ctx context.Context, opts InstallOptions) (*InstallResult, error) {
	ctx = withGitFetchScope(ctx)
	currentCtxpmVersion := currentCtxpmManifestVersion(opts.CurrentVersion)
	ctxpmReleaseTarget := ""
	ctxpmMatchedTarget := ""
	var ctxpmPreInstallResult *CtxpmReleaseUpdateResult

	shouldCheckCtxpmReleaseFirst := !opts.DryRun &&
		!opts.BundledCtxpmRelease &&
		!opts.SkipCtxpmRelease &&
		!opts.SkipDependencies["ctxpm"] &&
		(opts.Only == "" || opts.Only == "ctxpm") &&
		(opts.Type == "" || opts.Type == "skill")

	if shouldCheckCtxpmReleaseFirst {
		target, unsupportedSchema, found, err := detectCtxpmInstallTarget(a.Root)
		if err != nil {
			return nil, err
		}
		if found {
			resolvedTarget := target
			if resolvedTarget == manifest.DefaultDependencyVersion {
				latest, fetchErr := fetchLatestReleaseTag(ctx)
				if fetchErr != nil {
					if opts.FromGitHook {
						warning := fmt.Sprintf("ctxpm: warning: could not resolve latest ctxpm release (%v); skipping hook install to avoid modifying tracked files", fetchErr)
						return &InstallResult{Status: "skipped", Warnings: []string{warning}}, nil
					}
					return nil, fmt.Errorf("failed to resolve latest ctxpm release: %w", fetchErr)
				}
				resolvedTarget = canonicalCtxpmReleaseVersion(latest)
			}
			if currentCtxpmVersion != resolvedTarget || unsupportedSchema {
				if os.Getenv(CtxpmReexecEnv) == "1" {
					if opts.FromGitHook {
						warning := fmt.Sprintf("ctxpm: warning: re-execed CLI (%s) still does not match target release %s; skipping hook install to avoid modifying tracked files", currentCtxpmVersion, resolvedTarget)
						return &InstallResult{Status: "skipped", Warnings: []string{warning}}, nil
					}
					return nil, fmt.Errorf("ctxpm release version mismatch after re-exec: running %s, target %s", currentCtxpmVersion, resolvedTarget)
				}
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressResolve, Kind: "release", Name: "ctxpm"})
				releaseResult, installErr := runCtxpmReleaseInstall(a, ctx, CtxpmReleaseUpdateOptions{
					Version:        resolvedTarget,
					CurrentVersion: currentCtxpmVersion,
				})
				if installErr != nil {
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: "failed", Err: installErr})
					if opts.FromGitHook {
						warning := fmt.Sprintf("ctxpm: warning: could not sync ctxpm release %s (%v); skipping hook install to avoid modifying tracked files", resolvedTarget, installErr)
						return &InstallResult{Status: "skipped", Warnings: []string{warning}}, nil
					}
					return nil, fmt.Errorf("failed to install ctxpm release %s: %w", resolvedTarget, installErr)
				}
				installedReleaseVersion := releaseResult.LatestVersion
				if installedReleaseVersion == "" {
					installedReleaseVersion = resolvedTarget
				}
				status := "installed_release"
				if releaseResult.Status == "up_to_date" {
					status = "installed_bundled"
				}
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: status, Version: installedReleaseVersion})
				if opts.AllowReexec {
					projectCLI := projectLocalCLIPath(a.Root)
					if err := runCtxpmReexec(ctx, projectCLI, a.Root, opts.ReexecArgs, []string{CtxpmReexecEnv + "=1"}); err != nil {
						return nil, err
					}
					return &InstallResult{Status: "reexeced", Reexeced: true}, nil
				}
				ctxpmPreInstallResult = releaseResult
				ctxpmReleaseTarget = resolvedTarget
			} else {
				ctxpmMatchedTarget = resolvedTarget
			}
		}
	}

	var unlock func()
	if !opts.DryRun {
		var err error
		ctx, unlock, err = acquireProjectWrite(ctx, a.Root)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	if err := ensureManifestVersion(a.Root, false); err != nil {
		return nil, err
	}
	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	discoveredCanonical, err := discoverCanonicalResources(a.Root)
	if err != nil {
		return nil, err
	}
	manifestChanged := normalizeSharedEntrypoints(m)
	if m.Version == manifest.CurrentManifestVersion {
		for _, candidate := range discoveredCanonical {
			if m.HasResource(candidate.resource.Name) {
				continue
			}
			switch candidate.kind {
			case "dependency":
				m.Dependencies = append(m.Dependencies, candidate.resource)
			default:
				m.Packages = append(m.Packages, candidate.resource)
			}
			manifestChanged = true
		}
		if manifestChanged {
			sortResources(m.Dependencies)
			sortResources(m.Packages)
			if !opts.DryRun {
				if _, err := manifest.Save(a.Root, m); err != nil {
					return nil, err
				}
				manifestChanged = false
			}
		}
	}
	overlaps, err := resourcePathOverlaps(a.Root, m)
	if err != nil {
		return nil, err
	}
	actions := []InstallAction{}
	versionUpdates := map[string]string{}
	installState := loadInstallState(a.Root)
	installStateChanged := false
	installedResources := []manifest.Resource{}
	completedTrees := map[string]bool{}
	allResources := append(append([]manifest.Resource(nil), m.Dependencies...), m.Packages...)
	var preStore *preResolvedStore
	if !opts.DryRun {
		var ghScope *githubCheckScope
		ctx, ghScope = withGitHubCheckScope(ctx, a.Root, m.Dependencies)
		defer func() { _ = ghScope.save() }()
		preStore = a.preResolvePendingDependencies(ctx, m.Dependencies, opts, allResources, installState)
		if preStore != nil {
			defer preStore.CloseAll()
			ctx = withPreResolvedStore(ctx, preStore)
		}
	}
	for i := range m.Dependencies {
		dep := &m.Dependencies[i]
		if completedTrees[dep.Name] {
			continue
		}
		if opts.SkipDependencies[dep.Name] {
			continue
		}
		if dep.Name == "ctxpm" && opts.SkipCtxpmRelease {
			continue
		}
		if opts.Type != "" && dep.Type != opts.Type {
			continue
		}
		if opts.Only != "" && dep.Name != opts.Only {
			continue
		}
		if opts.DryRun {
			status := "would_install"
			kind := "dependency"
			version := dep.EffectiveVersion()
			if dep.Name == "ctxpm" && opts.BundledCtxpmRelease {
				status = "would_install_bundled"
				kind = "release"
			} else if isCtxpmReleaseDependency(*dep) {
				status = "would_install_release"
				kind = "release"
			} else if dep.Source == nil {
				status = "would_link"
			}
			actions = append(actions, InstallAction{Kind: kind, Name: dep.Name, Status: status, Version: version})
			continue
		}
		if dep.Name == "ctxpm" && opts.BundledCtxpmRelease {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "release", Name: dep.Name})
			previousVersion := dep.Version
			bundleVersion := dep.Version
			if !dep.IsLatestVersion() && isCtxpmReleaseVersion(currentCtxpmVersion) {
				bundleVersion = currentCtxpmVersion
			}
			bundled, err := ensureBundledCtxpm(a.Root, m.Agents, bundleVersion)
			if err != nil {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: dep.Name, Status: "failed", Err: err})
				return nil, err
			}
			if !dep.IsLatestVersion() && bundled.Resource.Version != "" {
				dep.Version = bundled.Resource.Version
			}
			if previousVersion != dep.Version {
				versionUpdates[dep.Name] = dep.Version
			}
			displayVersion := dep.Version
			if dep.IsLatestVersion() {
				displayVersion = currentCtxpmVersion
			}
			actions = append(actions, InstallAction{Kind: "release", Name: dep.Name, Status: "installed_bundled", Version: displayVersion})
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: dep.Name, Status: "installed_bundled", Version: displayVersion})
			if bundled.LocalCLIStatus != "" {
				actions = append(actions, InstallAction{Kind: "tool", Name: "ctxpm local cli", Status: bundled.LocalCLIStatus})
			}
			installedResources = append(installedResources, *dep)
			continue
		}
		if isCtxpmReleaseDependency(*dep) {
			if ctxpmPreInstallResult != nil {
				status := "installed_release"
				if ctxpmPreInstallResult.Status == "up_to_date" {
					status = "installed_bundled"
				}
				installedReleaseVersion := ctxpmPreInstallResult.LatestVersion
				if installedReleaseVersion == "" {
					installedReleaseVersion = ctxpmReleaseTarget
				}
				actions = append(actions, InstallAction{Kind: "release", Name: dep.Name, Status: status, Version: installedReleaseVersion})
				installedResources = append(installedResources, *dep)
				continue
			}
			if ctxpmMatchedTarget != "" {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "release", Name: dep.Name})
				bundleVersion := dep.Version
				if !dep.IsLatestVersion() && isCtxpmReleaseVersion(currentCtxpmVersion) {
					bundleVersion = currentCtxpmVersion
				}
				bundled, err := ensureBundledCtxpm(a.Root, m.Agents, bundleVersion)
				if err != nil {
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: dep.Name, Status: "failed", Err: err})
					return nil, err
				}
				actions = append(actions, InstallAction{Kind: "release", Name: dep.Name, Status: "installed_bundled", Version: ctxpmMatchedTarget})
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: dep.Name, Status: "installed_bundled", Version: ctxpmMatchedTarget})
				if bundled.LocalCLIStatus != "" {
					actions = append(actions, InstallAction{Kind: "tool", Name: "ctxpm local cli", Status: bundled.LocalCLIStatus})
				}
				installedResources = append(installedResources, *dep)
				continue
			}
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "release", Name: dep.Name})
			if dep.IsLatestVersion() {
				ctxpmReleaseTarget = manifest.DefaultDependencyVersion
			} else {
				ctxpmReleaseTarget = canonicalCtxpmReleaseVersion(dep.Version)
			}
			installedResources = append(installedResources, *dep)
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: dep.Name, Status: "release_pending", Version: dep.EffectiveVersion()})
			continue
		}
		if dep.Source == nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: dep.Name})
			if err := ensureResourcePresence(a.Root, *dep, "dependency"); err != nil {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
				return nil, err
			}
			if err := ensureCompatibility(a.Root, m.Agents, *dep); err != nil {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
				return nil, err
			}
			actions = append(actions, InstallAction{Kind: "dependency", Name: dep.Name, Status: "linked", Version: dep.Version})
			installedResources = append(installedResources, *dep)
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "linked", Version: dep.Version})
			if dep.Name == "ctxpm" {
				cliPath := filepath.Join(a.Root, ".ctxpm/dependencies/skills/ctxpm/cli/ctxpm")
				status, _ := prepareBundledCLI(ctx, cliPath, a.Root)
				actions = append(actions, InstallAction{Kind: "tool", Name: "ctxpm local cli", Status: status})
			}
			continue
		}
		if preStore != nil {
			if cachedVer, ok := preStore.TakeCached(dep.Name); ok {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: dep.Name})
				if err := ensureCompatibility(a.Root, m.Agents, *dep); err != nil {
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
					return nil, err
				}
				actions = append(actions, InstallAction{Kind: "dependency", Name: dep.Name, Status: "cached", Version: cachedVer})
				installedResources = append(installedResources, *dep)
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "cached", Version: cachedVer})
				continue
			}
		}
		if !opts.Force && overlayDependencyIsCurrent(a.Root, *dep, allResources, installState.Dependencies[dep.Name]) {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: dep.Name})
			if err := ensureCompatibility(a.Root, m.Agents, *dep); err != nil {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
				return nil, err
			}
			actions = append(actions, InstallAction{Kind: "dependency", Name: dep.Name, Status: "cached", Version: dep.Version})
			installedResources = append(installedResources, *dep)
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "cached", Version: dep.Version})
			continue
		}
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: dep.Name})
		if dep.Name != "ctxpm" {
			treeVersions := map[string]string{}
			if dep.IsLatestVersion() && dep.Source.NormalizedType() != "git" {
				resolved, err := a.resolveResource(ctx, *dep, resolveOptions{})
				if err != nil {
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
					return nil, err
				}
				if !opts.Force && overlayDependencyMatchesVersion(a.Root, *dep, resolved.Version, allResources, installState.Dependencies[dep.Name]) {
					cachedVer := resolved.Version
					resolved.Close()
					if err := ensureCompatibility(a.Root, m.Agents, *dep); err != nil {
						emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
						return nil, err
					}
					actions = append(actions, InstallAction{Kind: "dependency", Name: dep.Name, Status: "cached", Version: cachedVer})
					installedResources = append(installedResources, *dep)
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "cached", Version: cachedVer})
					continue
				}
				if preStore == nil {
					preStore = newPreResolvedStore()
					defer preStore.CloseAll()
					ctx = withPreResolvedStore(ctx, preStore)
				}
				preStore.Put(dep.Name, resolved.Version, resolved, nil)
				treeVersions[dep.Name] = resolved.Version
			}
			preserve := map[string]bool{}
			for _, member := range m.Dependencies {
				if (opts.Only != "" && member.Name != opts.Only) || (opts.Type != "" && member.Type != opts.Type) || opts.SkipDependencies[member.Name] {
					preserve[member.Name] = true
				}
			}
			trees, err := buildResourceTrees(a.Root, m, map[string]bool{dep.Name: true}, preserve)
			if err != nil {
				return nil, err
			}
			if err := a.commitPreparedResourceTree(ctx, m, trees[0], treeVersions, &installState); err != nil {
				return nil, fmt.Errorf("install resource tree %q: %w", dep.Name, err)
			}
			for _, member := range trees[0].Members {
				if trees[0].preserve[member.Name] {
					continue
				}
				completedTrees[member.Name] = true
				if err := ensureCompatibility(a.Root, m.Agents, member); err != nil {
					return nil, err
				}
				installedVersion := member.Version
				if rec, ok := installState.Dependencies[member.Name]; ok && rec.Version != "" {
					installedVersion = rec.Version
				}
				installedResources = append(installedResources, member)
				actions = append(actions, InstallAction{Kind: "dependency", Name: member.Name, Status: "installed", Version: installedVersion})
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: member.Name, Status: "installed", Version: installedVersion})
			}
			continue
		}
		if err := checkParentReplacement(a.Root, overlaps, dep.Name); err != nil {
			return nil, err
		}
		installed, err := a.installResource(ctx, m.Agents, dep, dep.Version)
		if err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: "failed", Err: err})
			return nil, err
		}
		if !dep.IsLatestVersion() {
			previousVersion := dep.Version
			dep.Version = installed.Version
			if previousVersion != dep.Version {
				versionUpdates[dep.Name] = dep.Version
			}
		}
		if err := recordInstalledDependencyVersion(a.Root, &installState, *dep, installed.Version); err != nil {
			return nil, err
		}
		installStateChanged = true
		actions = append(actions, InstallAction{Kind: "dependency", Name: dep.Name, Status: installed.Status, Version: installed.Version})
		installedResources = append(installedResources, *dep)
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: installed.Status, Version: installed.Version})
		if dep.Name == "ctxpm" {
			cliPath := filepath.Join(a.Root, ".ctxpm/dependencies/skills/ctxpm/cli/ctxpm")
			status, _ := prepareBundledCLI(ctx, cliPath, a.Root)
			actions = append(actions, InstallAction{Kind: "tool", Name: "ctxpm local cli", Status: status})
		}
	}
	for i := range m.Packages {
		pkg := &m.Packages[i]
		if opts.Type != "" && pkg.Type != opts.Type {
			continue
		}
		if opts.Only != "" && pkg.Name != opts.Only {
			continue
		}
		if opts.DryRun {
			actions = append(actions, InstallAction{Kind: "package", Name: pkg.Name, Status: "would_link"})
			continue
		}
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "package", Name: pkg.Name})
		if err := ensureResourcePresence(a.Root, *pkg, "package"); err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "package", Name: pkg.Name, Status: "failed", Err: err})
			return nil, err
		}
		if err := ensureCompatibility(a.Root, m.Agents, *pkg); err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "package", Name: pkg.Name, Status: "failed", Err: err})
			return nil, err
		}
		actions = append(actions, InstallAction{Kind: "package", Name: pkg.Name, Status: "linked"})
		installedResources = append(installedResources, *pkg)
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "package", Name: pkg.Name, Status: "linked"})
	}
	if !opts.DryRun && manifestChanged {
		if _, err := manifest.Save(a.Root, m); err != nil {
			return nil, err
		}
	} else if !opts.DryRun && len(versionUpdates) > 0 {
		if _, err := manifest.UpdateResourceVersions(a.Root, versionUpdates); err != nil {
			return nil, err
		}
	}
	if !opts.DryRun && installStateChanged {
		if err := saveInstallState(a.Root, installState); err != nil {
			return nil, err
		}
	}
	if !opts.DryRun && shouldSyncEntrypointFromActiveCLI(m, currentCtxpmVersion, opts.BundledCtxpmRelease, ctxpmReleaseTarget) {
		if _, err := syncManagedEntrypoints(a.Root, m, true); err != nil {
			return nil, err
		}
		if _, err := syncBootstrapWrappers(a.Root); err != nil {
			return nil, err
		}
	}
	if !opts.DryRun {
		gitignorePath := filepath.Join(a.Root, ".gitignore")
		gitignoreRules := dedupe(append(
			[]string{".ctxpm/dependencies/", ".ctxpm/state/", ".ctxpm/cache/"},
			compatibilityGitignoreRules(m.Agents, installedResources)...,
		))
		if _, err := ensureGitignoreRules(gitignorePath, gitignoreRules); err != nil {
			return nil, err
		}
	}
	if !opts.DryRun && ctxpmReleaseTarget != "" && ctxpmPreInstallResult == nil {
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressResolve, Kind: "release", Name: "ctxpm"})
		unlock()
		ctx = context.WithValue(ctx, projectWriteKey{}, nil)
		releaseResult, err := runCtxpmReleaseInstall(a, ctx, CtxpmReleaseUpdateOptions{
			Version:        ctxpmReleaseTarget,
			CurrentVersion: currentCtxpmVersion,
		})
		if err != nil {
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: "failed", Err: err})
			return nil, fmt.Errorf("failed to install ctxpm release %s: %w", ctxpmReleaseTarget, err)
		}
		status := "installed_release"
		if releaseResult.Status == "up_to_date" {
			status = "installed_bundled"
		}
		installedReleaseVersion := releaseResult.LatestVersion
		if installedReleaseVersion == "" {
			installedReleaseVersion = ctxpmReleaseTarget
		}
		actions = append(actions, InstallAction{Kind: "release", Name: "ctxpm", Status: status, Version: installedReleaseVersion})
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: status, Version: installedReleaseVersion})
	}
	if !opts.DryRun {
		// A locked release may invoke an older CLI that recreates the old rules.
		// Reacquire the write lock before migrating after that subprocess returns.
		if ctxpmReleaseTarget != "" && ctxpmPreInstallResult == nil {
			var err error
			ctx, unlock, err = acquireProjectWrite(ctx, a.Root)
			if err != nil {
				return nil, err
			}
			defer unlock()
		}
		if migrated, err := migrateEntrypointGitignore(a.Root, managedEntrypointRules(m)); err != nil {
			return nil, err
		} else if migrated {
			actions = append(actions, InstallAction{Kind: "entrypoint", Name: ".gitignore", Status: "migrated"})
		}
		if shouldSyncEntrypointFromActiveCLI(m, currentCtxpmVersion, opts.BundledCtxpmRelease, ctxpmReleaseTarget) {
			status, err := a.enableHooksByDefault(ctx)
			if err != nil {
				actions = append(actions, InstallAction{Kind: "hook", Name: "git hooks", Status: "failed"})
			} else if status != "not_git_repository" {
				actions = append(actions, InstallAction{Kind: "hook", Name: "git hooks", Status: status})
			}
		}
	}
	var removedLinks []string
	if opts.Only == "" {
		skippedDeclared := map[string]bool{}
		for _, dep := range m.Dependencies {
			if opts.SkipDependencies[dep.Name] || (dep.Name == "ctxpm" && opts.SkipCtxpmRelease) {
				for _, compat := range manifest.DerivedCompatibilityPaths(m.Agents, dep) {
					skippedDeclared[compat] = true
				}
			}
		}
		pruned, err := pruneStaleCtxpmLinks(a.Root, m, opts.Type, opts.DryRun, skippedDeclared)
		if err != nil {
			return nil, err
		}
		removedLinks = pruned
		actionStatus := ternary(opts.DryRun, "would_remove_stale_link", "removed_stale_link")
		for _, link := range pruned {
			actions = append(actions, InstallAction{Kind: "link", Name: link, Status: actionStatus})
		}
	}
	var warnings []string
	if !opts.DryRun {
		warnings = entrypointCommitGuidance(a.Root, m)
		if opts.Only == "" && opts.Type == "" {
			clearFailedHookInstallStatus(a.Root)
		}
	}
	return &InstallResult{Status: ternary(opts.DryRun, "dry_run", "applied"), Actions: actions, RemovedLinks: removedLinks, Warnings: warnings}, nil
}

const maxGitInstallConcurrency = 4

func (a *App) preResolvePendingDependencies(ctx context.Context, deps []manifest.Resource, opts InstallOptions, allResources []manifest.Resource, state installState) *preResolvedStore {
	type gitRepoGroup struct {
		url  string
		deps []manifest.Resource
	}
	groupsByURL := make(map[string]*gitRepoGroup)
	var groupOrder []string
	var nonGitDeps []manifest.Resource

	for _, dep := range deps {
		if opts.SkipDependencies[dep.Name] {
			continue
		}
		if dep.Name == "ctxpm" && (opts.SkipCtxpmRelease || opts.BundledCtxpmRelease || isCtxpmReleaseDependency(dep)) {
			continue
		}
		if opts.Type != "" && dep.Type != opts.Type {
			continue
		}
		if opts.Only != "" && dep.Name != opts.Only {
			continue
		}
		if dep.Source == nil {
			continue
		}
		if !opts.Force && overlayDependencyIsCurrent(a.Root, dep, allResources, state.Dependencies[dep.Name]) {
			continue
		}
		if dep.Source.NormalizedType() != "git" {
			nonGitDeps = append(nonGitDeps, dep)
			continue
		}
		group, ok := groupsByURL[dep.Source.URL]
		if !ok {
			group = &gitRepoGroup{url: dep.Source.URL}
			groupsByURL[dep.Source.URL] = group
			groupOrder = append(groupOrder, dep.Source.URL)
		}
		group.deps = append(group.deps, dep)
	}
	if len(groupOrder) == 0 && len(nonGitDeps) == 0 {
		return nil
	}

	store := newPreResolvedStore()
	sem := make(chan struct{}, maxGitInstallConcurrency)
	var wg sync.WaitGroup
	var progressMu sync.Mutex
	emitResolve := func(name string) {
		if opts.Progress == nil {
			return
		}
		progressMu.Lock()
		defer progressMu.Unlock()
		emitProgress(opts.Progress, ProgressEvent{Phase: ProgressResolve, Kind: "dependency", Name: name})
	}

	for _, repoURL := range groupOrder {
		group := groupsByURL[repoURL]
		for _, dep := range group.deps {
			emitResolve(dep.Name)
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(g *gitRepoGroup) {
			defer wg.Done()
			defer func() { <-sem }()
			a.preResolveGitRepoGroup(ctx, g.url, g.deps, opts.Force, allResources, state, store)
		}(group)
	}
	for _, dep := range nonGitDeps {
		d := dep
		emitResolve(d.Name)
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			expected := normalizeTargetVersion(d.Version)
			resolved, err := a.resolveResource(ctx, d, resolveOptions{
				UseRecordedVersion: true,
			})
			if err != nil {
				store.Put(d.Name, expected, nil, err)
				return
			}
			if !opts.Force && expected == "" && overlayDependencyMatchesVersion(a.Root, d, resolved.Version, allResources, state.Dependencies[d.Name]) {
				resolved.Close()
				store.PutCached(d.Name, resolved.Version)
				return
			}
			store.Put(d.Name, expected, resolved, nil)
		}()
	}
	wg.Wait()
	return store
}

func (a *App) preResolveGitRepoGroup(ctx context.Context, repoURL string, deps []manifest.Resource, force bool, allResources []manifest.Resource, state installState, store *preResolvedStore) {
	type pendingItem struct {
		dep             manifest.Resource
		expectedVersion string
		githubVersion   string
		isGitHub        bool
		cached          bool
		err             error
	}
	resolvedItems := make([]pendingItem, len(deps))
	lookupSem := make(chan struct{}, maxGitInstallConcurrency)
	var lookupWG sync.WaitGroup
	for i, dep := range deps {
		expected := normalizeTargetVersion(dep.Version)
		resolvedItems[i] = pendingItem{
			dep:             dep,
			expectedVersion: expected,
		}
		if expected != "" {
			continue
		}
		lookupWG.Add(1)
		lookupSem <- struct{}{}
		go func(idx int, d manifest.Resource) {
			defer lookupWG.Done()
			defer func() { <-lookupSem }()
			ghVer, isGH, err := a.resolveGitHubVersion(ctx, d)
			if err != nil {
				resolvedItems[idx].err = err
				return
			}
			if isGH && !force && overlayDependencyMatchesVersion(a.Root, d, ghVer, allResources, state.Dependencies[d.Name]) {
				resolvedItems[idx].githubVersion = ghVer
				resolvedItems[idx].isGitHub = true
				resolvedItems[idx].cached = true
				return
			}
			resolvedItems[idx].githubVersion = ghVer
			resolvedItems[idx].isGitHub = isGH
		}(i, dep)
	}
	lookupWG.Wait()

	items := make([]pendingItem, 0, len(deps))
	targetVersions := make([]string, 0, len(deps))
	for _, item := range resolvedItems {
		if item.err != nil {
			store.Put(item.dep.Name, item.expectedVersion, nil, item.err)
			continue
		}
		if item.cached {
			store.PutCached(item.dep.Name, item.githubVersion)
			continue
		}
		items = append(items, item)
		targetVersions = append(targetVersions, item.expectedVersion)
	}
	if len(items) == 0 {
		return
	}

	cacheRepo, releaseCache, err := a.gitCacheRepositoryForVersions(ctx, repoURL, targetVersions)
	if err != nil {
		for _, item := range items {
			store.Put(item.dep.Name, item.expectedVersion, nil, err)
		}
		return
	}
	defer releaseCache()

	type commitBucket struct {
		commit string
		items  []pendingItem
	}
	bucketsByCommit := make(map[string]*commitBucket)
	var commitOrder []string
	for _, item := range items {
		commit, err := resolveGitCommit(ctx, cacheRepo, item.dep, item.expectedVersion)
		if err != nil {
			store.Put(item.dep.Name, item.expectedVersion, nil, err)
			continue
		}
		if !force && item.expectedVersion == "" && !item.isGitHub {
			logPath := strings.TrimSpace(item.dep.Source.Path)
			if logPath == "" {
				logPath = "."
			}
			if pathCommit, logErr := runGit(ctx, "-C", cacheRepo, "log", "-1", "--format=%H", commit, "--", logPath); logErr == nil {
				pathCommit = strings.TrimSpace(pathCommit)
				if pathCommit != "" && overlayDependencyMatchesVersion(a.Root, item.dep, pathCommit, allResources, state.Dependencies[item.dep.Name]) {
					store.PutCached(item.dep.Name, pathCommit)
					continue
				}
			}
		}
		bucket, ok := bucketsByCommit[commit]
		if !ok {
			bucket = &commitBucket{commit: commit}
			bucketsByCommit[commit] = bucket
			commitOrder = append(commitOrder, commit)
		}
		bucket.items = append(bucket.items, item)
	}

	for _, commit := range commitOrder {
		bucket := bucketsByCommit[commit]
		paths := make([]string, 0, len(bucket.items))
		for _, item := range bucket.items {
			paths = append(paths, item.dep.Source.Path)
		}
		if err := hydrateGitSourcePaths(ctx, cacheRepo, commit, paths); err != nil {
			for _, item := range bucket.items {
				store.Put(item.dep.Name, item.expectedVersion, nil, err)
			}
			continue
		}
		extractSem := make(chan struct{}, maxGitInstallConcurrency)
		var extractWG sync.WaitGroup
		for _, item := range bucket.items {
			it := item
			extractWG.Add(1)
			extractSem <- struct{}{}
			go func() {
				defer extractWG.Done()
				defer func() { <-extractSem }()
				res, err := extractResolvedGitResource(ctx, cacheRepo, commit, it.dep, it.githubVersion, it.isGitHub)
				store.Put(it.dep.Name, it.expectedVersion, res, err)
			}()
		}
		extractWG.Wait()
	}
}

func isCtxpmReleaseDependency(dep manifest.Resource) bool {
	if dep.Name != "ctxpm" {
		return false
	}
	if isCtxpmReleaseVersion(dep.Version) {
		return true
	}
	if !dep.IsLatestVersion() || dep.Source == nil || dep.Source.NormalizedType() != "git" {
		return false
	}
	owner, repo, ok := githubRepository(dep.Source.URL)
	return ok && strings.EqualFold(owner, ctxpmReleaseGitHubOwner) && strings.EqualFold(repo, ctxpmReleaseGitHubRepo)
}

func shouldSyncEntrypointFromActiveCLI(m *manifest.Manifest, currentVersion string, bundledRelease bool, pendingRelease string) bool {
	if bundledRelease {
		return true
	}
	if pendingRelease != "" {
		return false
	}
	ctxpm, ok := findDependency(m.Dependencies, "ctxpm")
	if !ok || ctxpm.IsLatestVersion() || !isCtxpmReleaseVersion(ctxpm.Version) {
		return true
	}
	return canonicalCtxpmReleaseVersion(ctxpm.Version) == canonicalCtxpmReleaseVersion(currentVersion)
}

type CheckUpdatesOptions struct {
	Names          []string
	Explicit       bool
	Force          bool
	CurrentVersion string
	Progress       func(ProgressEvent)
}

type DependencyUpdate struct {
	Name           string                       `json:"name"`
	Type           string                       `json:"type"`
	Path           string                       `json:"path"`
	SourceType     string                       `json:"source_type"`
	CurrentVersion string                       `json:"current_version,omitempty"`
	LatestVersion  string                       `json:"latest_version,omitempty"`
	Status         string                       `json:"status"`
	Reason         string                       `json:"reason,omitempty"`
	Compatibility  []string                     `json:"compatibility,omitempty"`
	Components     []CtxpmReleaseComponentCheck `json:"components,omitempty"`
}

type CheckUpdatesResult struct {
	cacheFingerprint string
	Status           string                `json:"status"`
	CheckedAt        string                `json:"checked_at,omitempty"`
	LastFullCheckAt  string                `json:"last_full_check_at,omitempty"`
	NextCheckAt      string                `json:"next_check_at,omitempty"`
	Policy           manifest.UpdatePolicy `json:"policy"`
	Dependencies     []DependencyUpdate    `json:"dependencies"`
}

func (r CheckUpdatesResult) Text() string {
	lines := []string{"Update check status: " + r.Status}
	if r.CheckedAt != "" {
		lines = append(lines, "Checked at: "+r.CheckedAt)
	}
	if r.NextCheckAt != "" {
		lines = append(lines, "Next check at: "+r.NextCheckAt)
	}
	for _, dep := range r.Dependencies {
		line := fmt.Sprintf("- %s [%s]", dep.Name, dep.Status)
		if dep.CurrentVersion != "" {
			line += " current=" + dep.CurrentVersion
		}
		if dep.LatestVersion != "" {
			line += " latest=" + dep.LatestVersion
		}
		if dep.Reason != "" {
			line += " reason=" + dep.Reason
		}
		lines = append(lines, line)
		for _, component := range dep.Components {
			lines = append(lines, fmt.Sprintf("  - %s [%s]", component.Name, component.Status))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) CheckUpdates(ctx context.Context, opts CheckUpdatesOptions) (*CheckUpdatesResult, error) {
	ctx = withGitFetchScope(ctx)
	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	policy := manifest.DefaultPolicy()
	if m.UpdatePolicy.Enabled != nil {
		policy.Enabled = m.UpdatePolicy.Enabled
	}
	if m.UpdatePolicy.IncludeSelf != nil {
		policy.IncludeSelf = m.UpdatePolicy.IncludeSelf
	}
	if m.UpdatePolicy.Interval != "" {
		policy.Interval = m.UpdatePolicy.Interval
	}

	now := time.Now().UTC()
	statePath := filepath.Join(a.Root, ".ctxpm", "state", "update-checks.json")
	if !opts.Explicit && !boolValue(policy.Enabled, true) {
		return &CheckUpdatesResult{
			Status:       "disabled",
			CheckedAt:    now.Format(time.RFC3339),
			Policy:       policy,
			Dependencies: []DependencyUpdate{},
		}, nil
	}

	installState := loadInstallState(a.Root)
	allResources := append(append([]manifest.Resource(nil), m.Dependencies...), m.Packages...)
	manifestFingerprint := checkManifestFingerprint(m, installState)

	if !opts.Force && len(opts.Names) == 0 {
		if cached, ok := maybeReuseCheckState(statePath, now, policy.Interval, manifestFingerprint); ok {
			cached.Policy = policy
			ok = a.refreshCachedCtxpmCheck(cached, m, opts.CurrentVersion, boolValue(policy.IncludeSelf, true))
			if ok {
				return cached, nil
			}
		}
	}

	selected := map[string]bool{}
	for _, name := range opts.Names {
		if _, ok := findDependency(m.Dependencies, name); !ok {
			return nil, fmt.Errorf("dependency %q was not found", name)
		}
		selected[name] = true
	}
	deps := make([]manifest.Resource, 0, len(m.Dependencies))
	for _, dep := range m.Dependencies {
		if len(selected) > 0 && !selected[dep.Name] {
			continue
		}
		if dep.Name == "ctxpm" && !boolValue(policy.IncludeSelf, true) && !selected[dep.Name] {
			continue
		}
		deps = append(deps, dep)
	}
	ctx, githubScope := withGitHubCheckScope(ctx, a.Root, deps)
	results := make([]DependencyUpdate, len(deps))
	jobs := make(chan int)
	var workers sync.WaitGroup
	var progressMu, gitMu sync.Mutex
	progress := func(ev ProgressEvent) {
		progressMu.Lock()
		defer progressMu.Unlock()
		emitProgress(opts.Progress, ev)
	}
	for worker := 0; worker < 4 && worker < len(deps); worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				dep := deps[i]
				if dep.Name == "ctxpm" {
					results[i] = a.checkCtxpmDependency(ctx, dep, m.Agents, opts.CurrentVersion)
					continue
				}
				progress(ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: dep.Name})
				// Non-GitHub Git uses the filesystem cache. Keep these resolutions
				// serial until the cache lock is safe for concurrent operations.
				serialGit := false
				if dep.Source != nil && dep.Source.NormalizedType() == "git" {
					_, _, github := githubRepository(dep.Source.URL)
					serialGit = !github
				}
				if serialGit {
					gitMu.Lock()
				}
				checkCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
				version, err := a.resolveLatestVersion(checkCtx, dep)
				cancel()
				if serialGit {
					gitMu.Unlock()
				}
				currentVersion := installedDependencyVersion(a.Root, dep, allResources, installState.Dependencies[dep.Name])
				item := DependencyUpdate{Name: dep.Name, Type: dep.Type, Path: dep.Path,
					CurrentVersion: currentVersion, Compatibility: manifest.DerivedCompatibilityPaths(m.Agents, dep)}
				if dep.Source != nil {
					item.SourceType = dep.Source.NormalizedType()
				}
				if err != nil {
					item.Status, item.Reason = "unresolved", err.Error()
				} else {
					item.LatestVersion, item.Status = version, "up_to_date"
					if currentVersion != version {
						item.Status = "update_available"
					}
				}
				results[i] = item
				progress(ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: dep.Name, Status: item.Status, Version: version, Err: err})
			}
		}()
	}
	for i := range deps {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	// The cache only speeds up future checks; a failed cache write must not
	// discard otherwise valid remote results.
	_ = githubScope.save()
	result := &CheckUpdatesResult{
		cacheFingerprint: manifestFingerprint,
		Status:           "checked",
		CheckedAt:        now.Format(time.RFC3339),
		Policy:           policy,
		Dependencies:     results,
	}
	if len(opts.Names) == 0 {
		if err := writeCheckState(statePath, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (a *App) checkCtxpmDependency(ctx context.Context, dep manifest.Resource, agents []string, currentVersion string) DependencyUpdate {
	check := a.CheckCtxpmRelease(ctx, currentVersion)
	return ctxpmReleaseDependencyUpdate(dep, agents, check)
}

func ctxpmReleaseDependencyUpdate(dep manifest.Resource, agents []string, check *CtxpmReleaseCheck) DependencyUpdate {
	installedVersion := strings.TrimSpace(dep.Version)
	if dep.IsLatestVersion() {
		installedVersion = check.CurrentVersion
	} else if isCtxpmReleaseVersion(installedVersion) {
		installedVersion = canonicalCtxpmReleaseVersion(installedVersion)
	}
	return DependencyUpdate{
		Name:           dep.Name,
		Type:           dep.Type,
		Path:           dep.Path,
		SourceType:     "release",
		CurrentVersion: installedVersion,
		LatestVersion:  check.LatestVersion,
		Status:         check.Status,
		Reason:         check.Reason,
		Compatibility:  manifest.DerivedCompatibilityPaths(agents, dep),
		Components:     append([]CtxpmReleaseComponentCheck(nil), check.Components...),
	}
}

func (a *App) refreshCachedCtxpmCheck(result *CheckUpdatesResult, m *manifest.Manifest, currentVersion string, include bool) bool {
	index := -1
	for i := range result.Dependencies {
		if result.Dependencies[i].Name == "ctxpm" {
			index = i
			break
		}
	}
	var dep *manifest.Resource
	for i := range m.Dependencies {
		if m.Dependencies[i].Name == "ctxpm" {
			dep = &m.Dependencies[i]
			break
		}
	}
	if !include || dep == nil {
		if index >= 0 {
			result.Dependencies = append(result.Dependencies[:index], result.Dependencies[index+1:]...)
		}
		return true
	}
	if index < 0 {
		return false
	}
	local := a.checkCtxpmReleaseLocal(currentVersion)
	cached := result.Dependencies[index]
	applyCtxpmReleaseCheck(local, cached.LatestVersion, errorFromReason(cached.Reason))
	updated := ctxpmReleaseDependencyUpdate(*dep, m.Agents, local)
	result.Dependencies[index] = updated
	return true
}

func errorFromReason(reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil
	}
	return errors.New(reason)
}

type UpdateOptions struct {
	Names          []string
	All            bool
	Refresh        bool
	CurrentVersion string
	DryRun         bool
	Progress       func(ProgressEvent)
}

type UpdateAction struct {
	Kind           string `json:"kind,omitempty"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	CurrentVersion string `json:"current_version,omitempty"`
	LatestVersion  string `json:"latest_version,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

type MigrationSuggestion struct {
	Available      bool     `json:"available"`
	TargetSchema   string   `json:"target_schema"`
	AgentsMigrated bool     `json:"agents_migrated,omitempty"`
	Unpinned       []string `json:"unpinned,omitempty"`
	Relocations    int      `json:"relocations,omitempty"`
	PreviewCommand string   `json:"preview_command"`
	ApplyCommand   string   `json:"apply_command"`
	Message        string   `json:"message"`
}

type UpdateResult struct {
	Status              string               `json:"status"`
	Error               string               `json:"error,omitempty"`
	Applied             []UpdateAction       `json:"applied"`
	Skipped             []UpdateAction       `json:"skipped"`
	MigrationSuggestion *MigrationSuggestion `json:"migration_suggestion,omitempty"`
}

func (r UpdateResult) Text() string {
	lines := []string{"Update status: " + r.Status}
	if r.Error != "" {
		lines = append(lines, "Error: "+r.Error)
	}
	for _, item := range r.Applied {
		lines = append(lines, fmt.Sprintf("- %s [%s] %s -> %s", item.Name, item.Status, item.CurrentVersion, item.LatestVersion))
	}
	for _, item := range r.Skipped {
		line := fmt.Sprintf("- %s [%s]", item.Name, item.Status)
		if item.Reason != "" {
			line += " reason=" + item.Reason
		}
		lines = append(lines, line)
	}
	if r.MigrationSuggestion != nil && r.MigrationSuggestion.Available {
		lines = append(lines, "Migration available: "+r.MigrationSuggestion.Message)
		lines = append(lines, "  preview: "+r.MigrationSuggestion.PreviewCommand)
		lines = append(lines, "  apply (after confirmation): "+r.MigrationSuggestion.ApplyCommand)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Update(ctx context.Context, opts UpdateOptions) (out *UpdateResult, outErr error) {
	ctx = withGitFetchScope(ctx)
	var unlock func()
	if !opts.DryRun {
		var err error
		ctx, unlock, err = acquireProjectWrite(ctx, a.Root)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	if err := ensureManifestVersion(a.Root, false); err != nil {
		return nil, err
	}
	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	normalizeSharedEntrypoints(m)
	if !opts.All && len(opts.Names) == 0 {
		return nil, errors.New("no dependencies were selected for update")
	}
	for _, name := range opts.Names {
		if _, ok := findDependency(m.Dependencies, name); !ok {
			return nil, fmt.Errorf("dependency %q was not found", name)
		}
	}
	var names []string
	if !opts.All {
		names = opts.Names
	}
	installState := loadInstallState(a.Root)
	var check *CheckUpdatesResult
	if !opts.Refresh {
		interval := m.UpdatePolicy.Interval
		if interval == "" {
			interval = manifest.DefaultPolicy().Interval
		}
		cached, ok := maybeReuseCheckState(filepath.Join(a.Root, ".ctxpm", "state", "update-checks.json"), time.Now().UTC(), interval, checkManifestFingerprint(m, installState))
		includeSelf := boolValue(m.UpdatePolicy.IncludeSelf, true) || containsString(names, "ctxpm")
		if ok && a.refreshCachedCtxpmCheck(cached, m, opts.CurrentVersion, includeSelf) {
			available := make(map[string]bool, len(cached.Dependencies))
			for _, item := range cached.Dependencies {
				available[item.Name] = true
			}
			for _, name := range names {
				if !available[name] {
					ok = false
				}
			}
			if ok {
				check = cached
			}
		}
	}
	if check == nil {
		check, err = a.CheckUpdates(ctx, CheckUpdatesOptions{Force: true, Explicit: true, Names: names, CurrentVersion: opts.CurrentVersion})
		if err != nil {
			return nil, err
		}
	}
	initialFingerprint := checkManifestFingerprint(m, installState)
	byName := map[string]DependencyUpdate{}
	for _, item := range check.Dependencies {
		byName[item.Name] = item
	}
	targets := map[string]bool{}
	if opts.All {
		for _, item := range check.Dependencies {
			if item.Status == "update_available" || item.Status == "unresolved" {
				targets[item.Name] = true
			}
		}
	} else {
		for _, name := range opts.Names {
			targets[name] = true
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("no dependencies were selected for update")
	}
	result := &UpdateResult{Status: ternary(opts.DryRun, "dry_run", "applied")}
	active := map[string]bool{}
	ctxpmSelected := targets["ctxpm"]
	selected := map[string]bool{}
	versions := map[string]string{}
	for _, dep := range m.Dependencies {
		if !targets[dep.Name] || dep.Name == "ctxpm" {
			continue
		}
		item, ok := byName[dep.Name]
		if !ok {
			return nil, fmt.Errorf("dependency %q was not found", dep.Name)
		}
		switch item.Status {
		case "update_available":
			selected[dep.Name] = true
			versions[dep.Name] = item.LatestVersion
			if opts.DryRun {
				result.Applied = append(result.Applied, UpdateAction{Name: dep.Name, Status: "would_update", CurrentVersion: item.CurrentVersion, LatestVersion: item.LatestVersion})
			}
		case "up_to_date":
			result.Skipped = append(result.Skipped, UpdateAction{Name: dep.Name, Status: "up_to_date"})
		default:
			result.Skipped = append(result.Skipped, UpdateAction{Name: dep.Name, Status: item.Status, Reason: item.Reason})
		}
	}
	defer func() {
		if outErr == nil {
			return
		}
		out = result
		result.Error = outErr.Error()
		result.Status = "failed"
		if len(result.Applied) > 0 {
			result.Status = "partial"
		}
		finished := map[string]bool{}
		for _, item := range result.Applied {
			finished[item.Name] = true
		}
		for _, item := range result.Skipped {
			finished[item.Name] = true
		}
		for _, dep := range m.Dependencies {
			item, ok := byName[dep.Name]
			if !targets[dep.Name] || !ok || item.Status != "update_available" || finished[dep.Name] {
				continue
			}
			status := "not_run"
			reason := ""
			if active[dep.Name] {
				status, reason = "failed", outErr.Error()
			}
			result.Skipped = append(result.Skipped, UpdateAction{Name: dep.Name, Status: status, CurrentVersion: item.CurrentVersion, LatestVersion: item.LatestVersion, Reason: reason})
		}
	}()
	trees, err := buildResourceTrees(a.Root, m, selected)
	if err != nil {
		return nil, err
	}
	if !opts.DryRun {
		for _, tree := range trees {
			currentManifest, _, err := manifest.Load(a.Root)
			if err != nil {
				return nil, err
			}
			if checkManifestFingerprint(currentManifest, installState) != initialFingerprint {
				return nil, errors.New("manifest changed since the update plan was created; run the update again")
			}
			treeVersions := map[string]string{}
			oldVersions := map[string]string{}
			for _, member := range tree.Members {
				if v, ok := versions[member.Name]; ok {
					active[member.Name] = true
					treeVersions[member.Name] = v
					oldVersions[member.Name] = byName[member.Name].CurrentVersion
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "dependency", Name: member.Name})
				}
			}
			if err := a.commitPreparedResourceTree(ctx, m, tree, treeVersions, &installState); err != nil {
				return nil, fmt.Errorf("update resource tree %q: %w", tree.Root.Name, err)
			}
			initialFingerprint = checkManifestFingerprint(m, installState)
			for _, member := range tree.Members {
				if v, ok := treeVersions[member.Name]; ok {
					delete(active, member.Name)
					result.Applied = append(result.Applied, UpdateAction{Name: member.Name, Status: "updated", CurrentVersion: oldVersions[member.Name], LatestVersion: v})
					emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "dependency", Name: member.Name, Status: "updated", Version: v})
				}
			}
		}
		// The install step may invoke a new ctxpm process for release syncing;
		// let that operation acquire its own lock instead of inheriting ours.
		unlock()
		ctx = context.WithValue(ctx, projectWriteKey{}, nil)
		overlaps, err := resourcePathOverlaps(a.Root, m)
		if err != nil {
			return nil, err
		}
		skipParents := map[string]bool{}
		for _, overlap := range overlaps {
			if selected[overlap.Child] && !selected[overlap.Parent] {
				skipParents[overlap.Parent] = true
			}
		}
		if _, err := a.Install(ctx, InstallOptions{CurrentVersion: opts.CurrentVersion, SkipCtxpmRelease: ctxpmSelected, SkipDependencies: skipParents}); err != nil {
			return nil, err
		}
	}

	if ctxpmSelected {
		updateInfo, ok := byName["ctxpm"]
		if !ok {
			return nil, errors.New("dependency \"ctxpm\" was not found")
		}
		switch updateInfo.Status {
		case "up_to_date":
			result.Skipped = append(result.Skipped, UpdateAction{Name: "ctxpm", Status: "up_to_date"})
		case "update_available":
			if opts.DryRun {
				result.Applied = append(result.Applied, UpdateAction{Name: "ctxpm", Kind: "release", Status: "would_update", CurrentVersion: updateInfo.CurrentVersion, LatestVersion: updateInfo.LatestVersion})
				break
			}
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressStart, Kind: "release", Name: "ctxpm"})
			active["ctxpm"] = true
			ctxpmResult, err := runCtxpmReleaseUpdate(a, ctx, CtxpmReleaseUpdateOptions{Version: updateInfo.LatestVersion, CurrentVersion: opts.CurrentVersion, Force: true})
			if err != nil {
				emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: "failed", Err: err})
				return nil, err
			}
			result.Applied = append(result.Applied, UpdateAction{Name: "ctxpm", Kind: "release", Status: ctxpmResult.Status, CurrentVersion: ctxpmResult.CurrentVersion, LatestVersion: ctxpmResult.LatestVersion})
			delete(active, "ctxpm")
			emitProgress(opts.Progress, ProgressEvent{Phase: ProgressDone, Kind: "release", Name: "ctxpm", Status: ctxpmResult.Status, Version: ctxpmResult.LatestVersion})
			if suggestion := a.suggestManifestMigration(); suggestion != nil {
				result.MigrationSuggestion = suggestion
			}
		default:
			result.Skipped = append(result.Skipped, UpdateAction{Name: "ctxpm", Status: updateInfo.Status, Reason: updateInfo.Reason})
		}
	}
	return result, nil
}

type RemoveOptions struct {
	Name        string
	DeleteFiles bool
}

type RemoveResult struct {
	Status string `json:"status"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
}

func (r RemoveResult) Text() string {
	return fmt.Sprintf("Remove status: %s\n- %s [%s]\n", r.Status, r.Name, r.Kind)
}

func (a *App) Remove(opts RemoveOptions) (*RemoveResult, error) {
	_, unlock, err := acquireProjectWrite(context.Background(), a.Root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := ensureManifestVersion(a.Root, false); err != nil {
		return nil, err
	}
	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	if err := requireCurrentManifestSchema(m); err != nil {
		return nil, err
	}
	for _, dep := range m.Dependencies {
		if dep.Name != opts.Name {
			continue
		}
		if opts.DeleteFiles {
			if err := removePaths(a.Root, m.Agents, dep); err != nil {
				return nil, err
			}
		}
		if _, err := manifest.RemoveDependency(a.Root, dep.Name); err != nil {
			return nil, err
		}
		return &RemoveResult{Status: ternary(opts.DeleteFiles, "removed_and_deleted", "removed"), Kind: "dependency", Name: dep.Name}, nil
	}
	for _, pkg := range m.Packages {
		if pkg.Name != opts.Name {
			continue
		}
		if opts.DeleteFiles {
			if err := removePaths(a.Root, m.Agents, pkg); err != nil {
				return nil, err
			}
		}
		if _, err := manifest.RemovePackage(a.Root, pkg.Name); err != nil {
			return nil, err
		}
		return &RemoveResult{Status: ternary(opts.DeleteFiles, "removed_and_deleted", "removed"), Kind: "package", Name: pkg.Name}, nil
	}
	return nil, fmt.Errorf("resource %q was not found", opts.Name)
}

type MigrationCandidate struct {
	Kind              string   `json:"kind"`
	Name              string   `json:"name"`
	Type              string   `json:"type"`
	OriginalPath      string   `json:"original_path"`
	CanonicalPath     string   `json:"canonical_path"`
	Compatibility     []string `json:"compatibility,omitempty"`
	Evidence          []string `json:"evidence,omitempty"`
	RequiresMigration bool     `json:"requires_migration"`
}

type DetectOptions struct {
	Agent string
}

type AgentEnrollmentStatus struct {
	Agent            string   `json:"agent"`
	Enrolled         bool     `json:"enrolled"`
	EntrypointOK     bool     `json:"entrypoint_ok"`
	ResourcesOK      bool     `json:"resources_ok"`
	CompatibilityOK  bool     `json:"compatibility_ok"`
	MissingResources []string `json:"missing_resources,omitempty"`
	MissingLinks     []string `json:"missing_links,omitempty"`
	AutoCreatedLinks []string `json:"auto_created_links,omitempty"`
	Suggestion       string   `json:"suggestion,omitempty"`
	Recognized       bool     `json:"recognized"`
	Warning          string   `json:"warning,omitempty"`
}

type DetectResult struct {
	Status          string                 `json:"status"`
	ManifestPath    string                 `json:"manifest_path"`
	Candidates      []MigrationCandidate   `json:"candidates"`
	Unresolved      []string               `json:"unresolved_resources,omitempty"`
	Warnings        []string               `json:"warnings,omitempty"`
	AgentEnrollment *AgentEnrollmentStatus `json:"agent_enrollment,omitempty"`
	HookInstall     *HookInstallStatus     `json:"hook_install,omitempty"`
}

func (r DetectResult) Text() string {
	lines := []string{"Detection status: " + r.Status}
	for _, candidate := range r.Candidates {
		line := fmt.Sprintf("- %s [%s/%s] original=%s canonical=%s", candidate.Name, candidate.Kind, candidate.Type, candidate.OriginalPath, candidate.CanonicalPath)
		lines = append(lines, line)
	}
	if len(r.Unresolved) > 0 {
		lines = append(lines, "Unresolved:")
		for _, item := range r.Unresolved {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.Warnings) > 0 {
		lines = append(lines, "Warnings:")
		for _, item := range r.Warnings {
			lines = append(lines, "- "+item)
		}
	}
	if r.AgentEnrollment != nil {
		e := r.AgentEnrollment
		switch {
		case !e.Enrolled || !e.EntrypointOK:
			lines = append(lines, fmt.Sprintf("Agent %q is not fully enrolled; run: %s", e.Agent, e.Suggestion))
			for _, res := range e.MissingResources {
				lines = append(lines, "  missing resource: "+res)
			}
			for _, link := range e.MissingLinks {
				lines = append(lines, "  missing compatibility link: "+link)
			}
		case !e.ResourcesOK || !e.CompatibilityOK:
			lines = append(lines, fmt.Sprintf("Agent %q is enrolled, but local install is out of sync; run: %s", e.Agent, e.Suggestion))
			for _, res := range e.MissingResources {
				lines = append(lines, "  missing resource: "+res)
			}
			for _, link := range e.MissingLinks {
				lines = append(lines, "  missing compatibility link: "+link)
			}
		default:
			lines = append(lines, fmt.Sprintf("Agent %q: enrolled, entrypoint and compatibility links OK", e.Agent))
		}
		if e.Warning != "" {
			lines = append(lines, "  warning: "+e.Warning)
		}
	}
	if r.ManifestPath != "" {
		lines = append(lines, "Manifest: "+r.ManifestPath)
	}
	return strings.Join(lines, "\n") + "\n"
}

func checkAgentEnrollment(root, agent string, m *manifest.Manifest) *AgentEnrollmentStatus {
	canonical := manifest.NormalizeAgent(agent)
	recognized := manifest.IsKnownAgent(agent)

	enrolled := false
	for _, a := range m.EffectiveAgents() {
		if manifest.NormalizeAgent(a) == canonical {
			enrolled = true
			break
		}
	}

	entrypointOK := false
	entrypointFile := manifest.EntrypointFile(canonical)
	if entrypointFile != "" {
		sourceAbs := filepath.Join(root, manifest.CanonicalEntrypointSourceFile())
		aliasAbs := filepath.Join(root, entrypointFile)
		relTarget, relErr := filepath.Rel(filepath.Dir(aliasAbs), sourceAbs)
		if relErr == nil {
			if current, err := os.Readlink(aliasAbs); err == nil && filepath.ToSlash(current) == filepath.ToSlash(relTarget) {
				entrypointOK = true
			}
		}
	}

	var missingResources []string
	var missingLinks []string
	var autoCreatedLinks []string
	gitChecked := false
	inGitRepo := false
	for _, res := range append(append([]manifest.Resource(nil), m.Dependencies...), m.Packages...) {
		resErr := validateResolvedResource(filepath.Join(root, filepath.FromSlash(res.Path)), res)
		if resErr != nil {
			missingResources = append(missingResources, res.Path)
		}
		for _, compat := range manifest.DerivedCompatibilityPaths([]string{canonical}, res) {
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(compat))); err != nil {
				if enrolled && entrypointOK && resErr == nil && errors.Is(err, os.ErrNotExist) {
					if !gitChecked {
						inGitRepo = isInsideGitWorkTree(root)
						gitChecked = true
					}
					if canAutoCreateCompatLink(root, compat, inGitRepo) && tryAutoCreateCompatLink(root, compat, res.Path) {
						autoCreatedLinks = append(autoCreatedLinks, compat)
						continue
					}
				}
				missingLinks = append(missingLinks, compat)
			}
		}
	}
	missingResources = dedupe(missingResources)
	missingLinks = dedupe(missingLinks)
	autoCreatedLinks = dedupe(autoCreatedLinks)
	resourcesOK := len(missingResources) == 0
	compatOK := len(missingLinks) == 0

	status := &AgentEnrollmentStatus{
		Agent:            agent,
		Enrolled:         enrolled,
		EntrypointOK:     entrypointOK,
		ResourcesOK:      resourcesOK,
		CompatibilityOK:  compatOK,
		MissingResources: missingResources,
		MissingLinks:     missingLinks,
		AutoCreatedLinks: autoCreatedLinks,
		Recognized:       recognized,
	}
	if !recognized {
		status.Warning = fmt.Sprintf("agent profile %q is not recognized; recognized profiles: %s", agent, strings.Join(manifest.KnownAgentNames(), ", "))
	} else if canonical != agent {
		status.Warning = fmt.Sprintf("agent profile %q resolved to %q", agent, canonical)
	}
	if !enrolled || !entrypointOK {
		status.Suggestion = fmt.Sprintf("ctxpm init --agent %s", canonical)
	} else if !resourcesOK || !compatOK {
		status.Suggestion = "ctxpm install"
	}
	return status
}

func (a *App) Detect(opts DetectOptions) (*DetectResult, error) {
	m, manifestPath, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	plan, err := collectMigrationCandidates(a.Root, m, m.Project.Name)
	if err != nil {
		return nil, err
	}
	result := &DetectResult{
		Status:       "clean",
		ManifestPath: manifestPath,
		Unresolved:   plan.unresolved,
	}
	for _, candidate := range plan.candidates {
		result.Candidates = append(result.Candidates, migrationCandidateToResult(m.Agents, candidate))
	}
	if len(result.Candidates) > 0 {
		result.Status = "migration_candidates_found"
	}
	if len(result.Unresolved) > 0 {
		if result.Status == "clean" {
			result.Status = "blocked"
		} else {
			result.Status = "partial"
		}
	}
	if agent := strings.TrimSpace(opts.Agent); agent != "" {
		enrollment := checkAgentEnrollment(a.Root, agent, m)
		result.AgentEnrollment = enrollment
		if result.Status == "clean" {
			if !enrollment.Enrolled || !enrollment.EntrypointOK {
				result.Status = "agent_not_enrolled"
			} else if !enrollment.ResourcesOK || !enrollment.CompatibilityOK {
				result.Status = "install_required"
			}
		}
	}
	if hookStatus := readHookInstallStatus(a.Root); hookStatus != nil {
		if warning := formatHookInstallWarning(hookStatus); warning != "" {
			result.HookInstall = hookStatus
			result.Warnings = append(result.Warnings, warning)
		}
	}
	return result, nil
}

type MigrateOptions struct {
	Paths  []string
	All    bool
	DryRun bool
}

type MigrationAction struct {
	Name          string `json:"name"`
	Kind          string `json:"kind,omitempty"`
	Status        string `json:"status"`
	OriginalPath  string `json:"original_path,omitempty"`
	CanonicalPath string `json:"canonical_path,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

type MigrateResult struct {
	Status       string            `json:"status"`
	ManifestPath string            `json:"manifest_path,omitempty"`
	Applied      []MigrationAction `json:"applied"`
	Skipped      []MigrationAction `json:"skipped,omitempty"`
	Unresolved   []string          `json:"unresolved_resources,omitempty"`
	Validation   ValidateResult    `json:"validation"`
	Warnings     []string          `json:"warnings,omitempty"`
	Files        []string          `json:"files,omitempty"`
}

func (r MigrateResult) Text() string {
	lines := []string{"Migration status: " + r.Status}
	if r.ManifestPath != "" {
		lines = append(lines, "Manifest: "+r.ManifestPath)
	}
	if len(r.Applied) > 0 {
		lines = append(lines, "Applied:")
		for _, item := range r.Applied {
			line := fmt.Sprintf("- %s [%s] %s", item.Name, item.Status, item.OriginalPath)
			if item.CanonicalPath != "" {
				line += " -> " + item.CanonicalPath
			}
			lines = append(lines, line)
		}
	}
	if len(r.Skipped) > 0 {
		lines = append(lines, "Skipped:")
		for _, item := range r.Skipped {
			line := fmt.Sprintf("- %s [%s]", item.Name, item.Status)
			if item.Reason != "" {
				line += " reason=" + item.Reason
			}
			lines = append(lines, line)
		}
	}
	if len(r.Unresolved) > 0 {
		lines = append(lines, "Unresolved:")
		for _, item := range r.Unresolved {
			lines = append(lines, "- "+item)
		}
	}
	if len(r.Warnings) > 0 {
		lines = append(lines, "Warnings:")
		for _, item := range r.Warnings {
			lines = append(lines, "- "+item)
		}
	}
	lines = append(lines, "Validation: "+ternary(r.Validation.OK, "ok", "failed"))
	for _, issue := range r.Validation.Issues {
		lines = append(lines, "- "+issue)
	}
	if len(r.Files) > 0 {
		lines = append(lines, "Files touched:")
		for _, item := range r.Files {
			lines = append(lines, "- "+item)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Migrate(opts MigrateOptions) (*MigrateResult, error) {
	if !opts.DryRun {
		_, unlock, err := acquireProjectWrite(context.Background(), a.Root)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	m, manifestPath, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	if err := requireCurrentManifestSchema(m); err != nil {
		return nil, err
	}
	plan, err := collectMigrationCandidates(a.Root, m, m.Project.Name)
	if err != nil {
		return nil, err
	}
	selected, err := selectMigrationCandidates(plan.candidates, opts.Paths, opts.All)
	if err != nil {
		return nil, err
	}
	if err := preflightGroupedMigration(m, selected); err != nil {
		return nil, err
	}
	result := &MigrateResult{
		Status:       ternary(opts.DryRun, "dry_run", "applied"),
		ManifestPath: manifestPath,
		Unresolved:   dedupe(plan.unresolved),
	}
	if len(selected) == 0 {
		return nil, errors.New("no migration candidates were selected")
	}

	migratedResources := []manifest.Resource{}
	files := []string{manifestPath}
	for _, candidate := range selected {
		action := MigrationAction{
			Name:          candidate.resource.Name,
			Kind:          candidate.kind,
			OriginalPath:  candidate.original,
			CanonicalPath: candidate.resource.Path,
		}
		if m.HasResource(candidate.resource.Name) {
			action.Status = "blocked"
			action.Reason = "resource name already exists in ctxpm.yaml"
			result.Skipped = append(result.Skipped, action)
			continue
		}
		if opts.DryRun {
			action.Status = "would_migrate"
			result.Applied = append(result.Applied, action)
			continue
		}
		if err := moveResourceToCanonical(a.Root, candidate.original, candidate.resource.Path); err != nil {
			action.Status = "blocked"
			action.Reason = err.Error()
			result.Skipped = append(result.Skipped, action)
			continue
		}
		if err := ensureCompatibility(a.Root, m.Agents, candidate.resource); err != nil {
			return nil, err
		}
		switch candidate.kind {
		case "dependency":
			m.Dependencies = append(m.Dependencies, candidate.resource)
		default:
			m.Packages = append(m.Packages, candidate.resource)
		}
		migratedResources = append(migratedResources, candidate.resource)
		files = append(files, filepath.Join(a.Root, filepath.FromSlash(candidate.resource.Path)))
		for _, compat := range manifest.DerivedCompatibilityPaths(m.Agents, candidate.resource) {
			files = append(files, filepath.Join(a.Root, filepath.FromSlash(compat)))
		}
		action.Status = "migrated"
		result.Applied = append(result.Applied, action)
	}
	if !opts.DryRun {
		sortResources(m.Dependencies)
		sortResources(m.Packages)
		if _, err := manifest.Save(a.Root, m); err != nil {
			return nil, err
		}
		gitignoreRules := dedupe(append(
			[]string{".ctxpm/dependencies/", ".ctxpm/state/"},
			compatibilityGitignoreRules(m.Agents, migratedResources)...,
		))
		if _, err := ensureGitignoreRules(filepath.Join(a.Root, ".gitignore"), gitignoreRules); err != nil {
			return nil, err
		}
	}
	validation, err := a.Validate()
	if err != nil {
		return nil, err
	}
	result.Validation = *validation
	result.Files = dedupe(files)
	if !opts.DryRun {
		switch {
		case len(result.Applied) == 0 && len(result.Skipped) > 0:
			result.Status = "blocked"
		case len(result.Skipped) > 0:
			result.Status = "partial"
		}
	}
	return result, nil
}

func migrationCandidateToResult(agents []string, candidate discoveredResource) MigrationCandidate {
	derived := manifest.DerivedCompatibilityPaths(agents, candidate.resource)
	compatPaths := append([]string(nil), derived...)
	// Include the original path if it's not already in the derived set (transitional symlink).
	inDerived := false
	for _, p := range derived {
		if p == candidate.original {
			inDerived = true
			break
		}
	}
	if !inDerived && candidate.original != "" {
		compatPaths = append(compatPaths, candidate.original)
	}
	return MigrationCandidate{
		Kind:              candidate.kind,
		Name:              candidate.resource.Name,
		Type:              candidate.resource.Type,
		OriginalPath:      candidate.original,
		CanonicalPath:     candidate.resource.Path,
		Compatibility:     compatPaths,
		Evidence:          append([]string(nil), candidate.evidence...),
		RequiresMigration: candidate.requiresMigration,
	}
}

func selectMigrationCandidates(candidates []discoveredResource, selectors []string, all bool) ([]discoveredResource, error) {
	if all {
		return append([]discoveredResource(nil), candidates...), nil
	}
	selectors = filterEmptyStrings(selectors)
	if len(selectors) == 0 {
		return nil, nil
	}
	selected := []discoveredResource{}
	used := map[int]bool{}
	for _, selector := range selectors {
		matches := []int{}
		for i, candidate := range candidates {
			if migrationCandidateMatches(candidate, selector) {
				matches = append(matches, i)
			}
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("migration candidate %q was not found", selector)
		}
		if len(matches) > 1 {
			return nil, fmt.Errorf("migration candidate %q is ambiguous; use the original path", selector)
		}
		if used[matches[0]] {
			continue
		}
		used[matches[0]] = true
		selected = append(selected, candidates[matches[0]])
	}
	return selected, nil
}

func migrationCandidateMatches(candidate discoveredResource, selector string) bool {
	normalizedSelector := filepath.ToSlash(strings.TrimSpace(selector))
	if normalizedSelector == "" {
		return false
	}
	return normalizedSelector == candidate.original ||
		normalizedSelector == candidate.resource.Path ||
		selector == candidate.resource.Name
}

type installOutcome struct {
	Status  string
	Version string
}

func (a *App) installResource(ctx context.Context, agents []string, resource *manifest.Resource, versionOverride string) (*installOutcome, error) {
	resolved, err := a.resolveResource(ctx, *resource, resolveOptions{
		VersionOverride:    versionOverride,
		UseRecordedVersion: versionOverride == "",
	})
	if err != nil {
		return nil, err
	}
	defer resolved.Close()
	var activeCLISnapshot string
	var activeCLIMode os.FileMode
	if resource.Name == "ctxpm" {
		activeCLI, err := currentExecutablePath()
		if err != nil {
			return nil, fmt.Errorf("cannot preserve the active ctxpm CLI: %w", err)
		}
		info, err := os.Stat(activeCLI)
		if err != nil {
			return nil, fmt.Errorf("cannot inspect the active ctxpm CLI: %w", err)
		}
		tmp, err := os.CreateTemp("", "ctxpm-active-*")
		if err != nil {
			return nil, err
		}
		activeCLISnapshot = tmp.Name()
		if err := tmp.Close(); err != nil {
			_ = os.Remove(activeCLISnapshot)
			return nil, err
		}
		defer os.Remove(activeCLISnapshot)
		activeCLIMode = info.Mode()
		if err := copyFile(activeCLI, activeCLISnapshot, activeCLIMode); err != nil {
			return nil, fmt.Errorf("cannot preserve the active ctxpm CLI: %w", err)
		}
	}
	destination := filepath.Join(a.Root, filepath.FromSlash(resource.Path))
	if err := replacePath(resolved.LocalPath, destination); err != nil {
		return nil, err
	}
	if activeCLISnapshot != "" {
		cliPath := filepath.Join(destination, "cli", "ctxpm")
		if err := copyFile(activeCLISnapshot, cliPath, activeCLIMode); err != nil {
			return nil, fmt.Errorf("cannot restore the project-local ctxpm CLI: %w", err)
		}
	}
	if err := ensureCompatibility(a.Root, agents, *resource); err != nil {
		return nil, err
	}
	return &installOutcome{Status: "installed", Version: resolved.Version}, nil
}

func (a *App) resolveLatestVersion(ctx context.Context, resource manifest.Resource) (string, error) {
	if version, isGitHub, err := a.resolveGitHubVersion(ctx, resource); isGitHub {
		return version, err
	}
	resolved, err := a.resolveResource(ctx, resource, resolveOptions{})
	if err != nil {
		return "", err
	}
	defer resolved.Close()
	return resolved.Version, nil
}

func fetchURL(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("request to %s failed with status %s", rawURL, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func gitCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = sanitizedGitEnv(os.Environ())
	return cmd
}

func sanitizedGitEnv(environ []string) []string {
	filtered := make([]string, 0, len(environ)+1)
	hasTerminalPrompt := false
	for _, entry := range environ {
		key, _, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES":
			continue
		case "GIT_TERMINAL_PROMPT":
			hasTerminalPrompt = true
		}
		filtered = append(filtered, entry)
	}
	if !hasTerminalPrompt {
		filtered = append(filtered, "GIT_TERMINAL_PROMPT=0")
	}
	return filtered
}

func runGit(ctx context.Context, args ...string) (string, error) {
	cmd := gitCommand(ctx, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %s", strings.Join(args, " "), strings.TrimSpace(string(output)))
	}
	return string(output), nil
}

func ensureCompatibility(root string, agents []string, resource manifest.Resource) error {
	for _, compat := range manifest.DerivedCompatibilityPaths(agents, resource) {
		linkPath := filepath.Join(root, filepath.FromSlash(compat))
		targetPath := filepath.Join(root, filepath.FromSlash(resource.Path))
		if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
			return err
		}
		relTarget, err := filepath.Rel(filepath.Dir(linkPath), targetPath)
		if err != nil {
			return err
		}
		if current, err := os.Readlink(linkPath); err == nil {
			if current == relTarget {
				continue
			}
			if err := os.Remove(linkPath); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			if _, statErr := os.Lstat(linkPath); statErr == nil {
				return fmt.Errorf("compatibility path %s already exists and is not a symlink", compat)
			}
		}
		if _, err := os.Lstat(linkPath); err == nil {
			return fmt.Errorf("compatibility path %s already exists and is not a symlink", compat)
		}
		if err := os.Symlink(relTarget, linkPath); err != nil {
			return err
		}
	}
	return nil
}

func ensureResourcePresence(root string, resource manifest.Resource, kind string) error {
	targetPath := filepath.Join(root, filepath.FromSlash(resource.Path))
	if err := validateResolvedResource(targetPath, resource); err != nil {
		if kind == "" {
			return err
		}
		return fmt.Errorf("%s %w", kind, err)
	}
	return nil
}

func replacePath(sourcePath, destination string) error {
	return replacePathSafely(sourcePath, destination)
}

func copyDir(sourcePath, destination string) error {
	cleanSource := filepath.Clean(sourcePath)
	realSourceRoot, err := filepath.EvalSymlinks(cleanSource)
	if err != nil {
		return err
	}
	return filepath.Walk(cleanSource, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(cleanSource, current)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(current)
			if err != nil {
				return err
			}
			if filepath.IsAbs(linkTarget) {
				return fmt.Errorf("symlink %q has absolute target %q", relative, linkTarget)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(current), linkTarget))
			relToRoot, err := filepath.Rel(cleanSource, resolved)
			if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(os.PathSeparator)) {
				return fmt.Errorf("symlink %q escapes root directory (%q)", relative, linkTarget)
			}
			realTarget, err := filepath.EvalSymlinks(current)
			if err != nil {
				return fmt.Errorf("symlink %q cannot be resolved: %w", relative, err)
			}
			realRel, err := filepath.Rel(realSourceRoot, realTarget)
			if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(os.PathSeparator)) {
				return fmt.Errorf("symlink %q escapes root directory (%q)", relative, linkTarget)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(linkTarget, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		return copyFile(current, target, info.Mode())
	})
}

func copyFile(sourcePath, destination string, mode os.FileMode) error {
	input, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer input.Close()

	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer output.Close()

	_, err = io.Copy(output, input)
	return err
}

func replaceFileAtomically(sourcePath, destination string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".ctxpm-replace-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := copyFile(sourcePath, tmpPath, mode); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, destination); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func localStatus(root string, agents []string, resource manifest.Resource) string {
	if err := validateResolvedResource(filepath.Join(root, filepath.FromSlash(resource.Path)), resource); err != nil {
		return "missing"
	}
	for _, compat := range manifest.DerivedCompatibilityPaths(agents, resource) {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(compat))); err != nil {
			return "drifted"
		}
	}
	return "installed"
}

func upsertManagedDependency(resources *[]manifest.Resource, resource manifest.Resource) {
	for i := range *resources {
		if (*resources)[i].Name == resource.Name {
			(*resources)[i] = resource
			return
		}
	}
	*resources = append(*resources, resource)
}

func sortResources(resources []manifest.Resource) {
	sort.Slice(resources, func(i, j int) bool { return resources[i].Name < resources[j].Name })
}

func removePaths(root string, agents []string, resource manifest.Resource) error {
	for _, compat := range manifest.DerivedCompatibilityPaths(agents, resource) {
		if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(compat))); err != nil {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(root, filepath.FromSlash(resource.Path)))
}

func ensureGitignoreRules(path string, rules []string) (bool, error) {
	existing := ""
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	builder := strings.Builder{}
	builder.WriteString(existing)
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		builder.WriteString("\n")
	}
	updated := false
	for _, rule := range rules {
		if strings.Contains(existing, rule) {
			continue
		}
		builder.WriteString(rule)
		builder.WriteString("\n")
		updated = true
	}
	if !updated && existing != "" {
		return false, nil
	}
	return updated, os.WriteFile(path, []byte(builder.String()), 0o644)
}

func compatibilityGitignoreRules(agents []string, resources []manifest.Resource) []string {
	rules := []string{}
	for _, resource := range resources {
		rules = append(rules, compatibilityIgnoreRules(agents, resource)...)
	}
	return dedupe(rules)
}

type cachedCheckState struct {
	SchemaVersion   int                `json:"schema_version"`
	Fingerprint     string             `json:"fingerprint"`
	Status          string             `json:"status"`
	CheckedAt       string             `json:"checked_at"`
	LastFullCheckAt string             `json:"last_full_check_at"`
	NextCheckAt     string             `json:"next_check_at"`
	Dependencies    []DependencyUpdate `json:"dependencies"`
}

func checkManifestFingerprint(m *manifest.Manifest, state installState) string {
	latestInstalled := map[string]string{}
	for _, dep := range m.Dependencies {
		if dep.IsLatestVersion() {
			if rec, ok := state.Dependencies[dep.Name]; ok && rec.Version != "" {
				latestInstalled[dep.Name] = rec.Version
			}
		}
	}
	data, _ := json.Marshal(struct {
		Agents          []string
		Dependencies    []manifest.Resource
		LatestInstalled map[string]string
	}{m.EffectiveAgents(), m.Dependencies, latestInstalled})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func maybeReuseCheckState(statePath string, now time.Time, interval, fingerprint string) (*CheckUpdatesResult, bool) {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return nil, false
	}
	var cached cachedCheckState
	if err := json.Unmarshal(data, &cached); err != nil {
		return nil, false
	}
	if cached.SchemaVersion != 4 || cached.Fingerprint != fingerprint {
		return nil, false
	}
	for _, dep := range cached.Dependencies {
		if dep.Status == "unresolved" {
			return nil, false
		}
	}
	last, err := time.Parse(time.RFC3339, cached.CheckedAt)
	if err != nil {
		return nil, false
	}
	dur, err := parseInterval(interval)
	if err != nil {
		return nil, false
	}
	if now.Sub(last) < dur {
		next := last.Add(dur)
		return &CheckUpdatesResult{
			Status:          "not_due",
			CheckedAt:       now.Format(time.RFC3339),
			LastFullCheckAt: last.Format(time.RFC3339),
			NextCheckAt:     next.Format(time.RFC3339),
			Dependencies:    cached.Dependencies,
		}, true
	}
	return nil, false
}

func writeCheckState(statePath string, result *CheckUpdatesResult) error {
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cachedCheckState{
		SchemaVersion: 4,
		Fingerprint:   result.cacheFingerprint,
		Status:        result.Status,
		CheckedAt:     result.CheckedAt,
		Dependencies:  result.Dependencies,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(statePath), "update-checks-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), statePath)
}

func parseInterval(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "1d"
	}
	if len(raw) < 2 {
		return 0, fmt.Errorf("invalid interval %q", raw)
	}
	unit := raw[len(raw)-1]
	value := raw[:len(raw)-1]
	var number int
	if _, err := fmt.Sscanf(value, "%d", &number); err != nil {
		return 0, fmt.Errorf("invalid interval %q", raw)
	}
	switch unit {
	case 's':
		return time.Duration(number) * time.Second, nil
	case 'm':
		return time.Duration(number) * time.Minute, nil
	case 'h':
		return time.Duration(number) * time.Hour, nil
	case 'd':
		return time.Duration(number) * 24 * time.Hour, nil
	default:
		return 0, fmt.Errorf("invalid interval unit %q", string(unit))
	}
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func appendIfMissing(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func filterEmptyStrings(values []string) []string {
	filtered := []string{}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		filtered = append(filtered, value)
	}
	return filtered
}

func resourceNames(resources []manifest.Resource) []string {
	names := []string{}
	for _, resource := range resources {
		names = append(names, resource.Name)
	}
	sort.Strings(names)
	return names
}

func findDependency(resources []manifest.Resource, name string) (manifest.Resource, bool) {
	for _, resource := range resources {
		if resource.Name == name {
			return resource, true
		}
	}
	return manifest.Resource{}, false
}

func fallbackString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func boolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func ternary(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}
