package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedEntrypointPreservesBootstrapContract(t *testing.T) {
	entrypoint := ManagedEntrypoint()
	for _, want := range []string{
		"read the bundled skill",
		"Read `ctxpm.yaml` first",
		"`.ctxpm/packages/` before external resources under `.ctxpm/dependencies/`",
		"At session start, run `ctxpm detect --agent <current-agent>`",
		"install_required",
		"run `ctxpm check-updates` when `update_policy` says the check is enabled and due",
		"Keep non-actionable results silent.",
		"Get user confirmation before `ctxpm update` or `ctxpm migrate`",
		".ctxpm/ctxpm",
		".ctxpm/ctxpm.cmd",
		"`ctxpm` dependency's `version` field",
		"not the top-level manifest schema `version`",
	} {
		if !strings.Contains(entrypoint, want) {
			t.Errorf("ManagedEntrypoint() does not contain %q", want)
		}
	}
}

func TestValidateCurrentVersionMultiFileURLResource(t *testing.T) {
	resource := Resource{
		Name:   "reviewer",
		Type:   "skill",
		Layout: LayoutDir,
		Path:   ".ctxpm/dependencies/skills/reviewer",
		Entry:  "SKILL.md",
		Source: &Source{
			Type:  "url",
			URL:   "https://example.com/reviewer/",
			Entry: "SKILL.md",
			Files: []string{"SKILL.md", "rules/review.md"},
		},
	}
	if err := resource.validate("dependency"); err != nil {
		t.Fatalf("validate() error = %v", err)
	}
}

func TestValidateMemoryDirectoryDefaultsToMemoryEntry(t *testing.T) {
	resource := Resource{
		Name: "project-memory",
		Type: "memory",
		Path: ".ctxpm/packages/memories/project-memory",
	}
	if err := resource.validate("package"); err != nil {
		t.Fatalf("validate() error = %v", err)
	}
	if got := resource.EffectiveEntry(); got != "MEMORY.md" {
		t.Fatalf("EffectiveEntry() = %q, want MEMORY.md", got)
	}
}

func TestTypeDirReturnsMemoriesForMemoryResources(t *testing.T) {
	if got := TypeDir("memory"); got != "memories" {
		t.Fatalf("TypeDir(memory) = %q, want memories", got)
	}
}

func TestValidateCurrentVersionRejectsSingleFileURLDirectoryLayout(t *testing.T) {
	resource := Resource{
		Name:   "reviewer",
		Type:   "skill",
		Layout: LayoutDir,
		Path:   ".ctxpm/dependencies/skills/reviewer",
		Entry:  "SKILL.md",
		Source: &Source{
			Type:  "url",
			URL:   "https://example.com/reviewer.md",
			Entry: "SKILL.md",
		},
	}
	if err := resource.validate("dependency"); err == nil {
		t.Fatalf("validate() error = nil, want rejection")
	}
}

func TestSaveUsesTwoSpaceIndent(t *testing.T) {
	root := t.TempDir()
	m := &Manifest{
		Version: CurrentManifestVersion,
		Project: Project{Name: "sample"},
		Agents:  []string{"generic"},
		UpdatePolicy: UpdatePolicy{
			Interval: "1d",
		},
		Dependencies: []Resource{},
		Packages:     []Resource{},
		// Entrypoints is deprecated and should be stripped on save.
		Entrypoints: map[string]Entrypoint{
			"generic": {
				File: "AGENTS.md",
				Mode: "managed",
			},
		},
	}

	if _, err := Save(root, m); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got := readManifest(t, root)
	want := "" +
		"version: 2.0\n" +
		"project:\n" +
		"  name: sample\n" +
		"agents:\n" +
		"  - generic\n" +
		"update_policy:\n" +
		"  interval: 1d\n" +
		"dependencies: []\n" +
		"packages: []\n"
	if got != want {
		t.Fatalf("Save() wrote unexpected YAML\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestSyncVersionRejectsUnknownVersionWithoutWriting(t *testing.T) {
	root := t.TempDir()
	original := "version: 99.0\nproject: {name: sample}\ndependencies: []\npackages: []\n"
	writeManifest(t, root, original)
	changed, err := SyncVersion(root)
	if err == nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := readManifest(t, root); got != original {
		t.Fatal("unsupported schema was modified")
	}
}

func TestLegacyV1RejectsWritesAndSupportsReadAndVersionUpdate(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 1.0\n" +
		"project:\n" +
		"  name: legacy\n" +
		"dependencies:\n" +
		"  - name: ctxpm\n" +
		"    type: skill\n" +
		"    path: .ctxpm/dependencies/skills/ctxpm\n" +
		"    source:\n" +
		"      type: git\n" +
		"      url: https://example.com/repo.git\n" +
		"      path: resources/skills/ctxpm\n" +
		"      entry: SKILL.md\n" +
		"    version: v0.1.0\n" +
		"packages: []\n"
	writeManifest(t, root, original)

	m, err := Parse([]byte(original))
	if err != nil {
		t.Fatalf("Parse(1.0) error = %v", err)
	}
	if m.Version != LegacyManifestVersion {
		t.Fatalf("m.Version = %q, want %q", m.Version, LegacyManifestVersion)
	}
	if _, err := Marshal(m); err == nil || !strings.Contains(err.Error(), "ctxpm manifest migrate --to 2.0") {
		t.Fatalf("Marshal(1.0) err = %v, want migration error", err)
	}
	if _, err := Save(root, m); err == nil || !strings.Contains(err.Error(), "ctxpm manifest migrate --to 2.0") {
		t.Fatalf("Save(1.0) err = %v, want migration error", err)
	}
	if _, err := AddDependency(root, Resource{Name: "other", Type: "skill", Path: ".ctxpm/dependencies/skills/other"}); err == nil || !strings.Contains(err.Error(), "ctxpm manifest migrate --to 2.0") {
		t.Fatalf("AddDependency(1.0) err = %v, want migration error", err)
	}
	if _, err := RemoveDependency(root, "ctxpm"); err == nil || !strings.Contains(err.Error(), "ctxpm manifest migrate --to 2.0") {
		t.Fatalf("RemoveDependency(1.0) err = %v, want migration error", err)
	}
	if _, err := RemovePackage(root, "none"); err == nil || !strings.Contains(err.Error(), "ctxpm manifest migrate --to 2.0") {
		t.Fatalf("RemovePackage(1.0) err = %v, want migration error", err)
	}
	if got := readManifest(t, root); got != original {
		t.Fatalf("rejected writes modified 1.0 manifest:\n%s", got)
	}

	changed, err := UpdateResourceVersions(root, map[string]string{"ctxpm": "v0.2.0"})
	if err != nil || !changed {
		t.Fatalf("UpdateResourceVersions(1.0) changed=%v err=%v", changed, err)
	}
	want := strings.Replace(original, "version: v0.1.0", "version: v0.2.0", 1)
	if got := readManifest(t, root); got != want {
		t.Fatalf("UpdateResourceVersions(1.0) mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestUpdateResourceVersionsNoChangeLeavesManifestUntouched(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"\n" +
		"project:\n" +
		"  name: sample\n" +
		"\n" +
		"dependencies:\n" +
		"  - source:\n" +
		"      type: git\n" +
		"      url: https://example.com/repo.git\n" +
		"    type: skill\n" +
		"    path: resources/skills/{name}\n" +
		"    resources:\n" +
		"      - name: ctxpm\n" +
		"        version: abc123 # pinned\n" +
		"\n" +
		"packages: []\n"
	writeManifest(t, root, original)

	changed, err := UpdateResourceVersions(root, map[string]string{"ctxpm": "abc123"})
	if err != nil {
		t.Fatalf("UpdateResourceVersions() error = %v", err)
	}
	if changed {
		t.Fatalf("UpdateResourceVersions() changed = true, want false")
	}

	got := readManifest(t, root)
	if got != original {
		t.Fatalf("manifest changed unexpectedly\n--- got ---\n%s\n--- want ---\n%s", got, original)
	}
}

func TestUpdateResourceVersionsReplacesOnlyVersionValue(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"\n" +
		"# project comment\n" +
		"project:\n" +
		"  name: sample\n" +
		"\n" +
		"dependencies:\n" +
		"  - source:\n" +
		"      type: git\n" +
		"      url: https://example.com/repo.git\n" +
		"    type: skill\n" +
		"    path: resources/skills/{name}\n" +
		"    resources:\n" +
		"      - name: ctxpm\n" +
		"        version: abc123 # pinned\n" +
		"\n" +
		"packages: []\n"
	expected := strings.Replace(original, "version: abc123 # pinned", "version: def456 # pinned", 1)
	writeManifest(t, root, original)

	changed, err := UpdateResourceVersions(root, map[string]string{"ctxpm": "def456"})
	if err != nil {
		t.Fatalf("UpdateResourceVersions() error = %v", err)
	}
	if !changed {
		t.Fatalf("UpdateResourceVersions() changed = false, want true")
	}

	got := readManifest(t, root)
	if got != expected {
		t.Fatalf("manifest mismatch\n--- got ---\n%s\n--- want ---\n%s", got, expected)
	}
}

func TestUpdateResourceVersionsInsertsMissingVersion(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"project:\n" +
		"  name: sample\n" +
		"dependencies:\n" +
		"  - source:\n" +
		"      type: git\n" +
		"      url: https://example.com/repo.git\n" +
		"    type: skill\n" +
		"    path: resources/skills/{name}\n" +
		"    resources:\n" +
		"      - name: ctxpm\n" +
		"packages: []\n"
	expected := strings.Replace(original, "      - name: ctxpm\n", "      - name: ctxpm\n        version: def456\n", 1)
	writeManifest(t, root, original)

	changed, err := UpdateResourceVersions(root, map[string]string{"ctxpm": "def456"})
	if err != nil {
		t.Fatalf("UpdateResourceVersions() error = %v", err)
	}
	if !changed {
		t.Fatalf("UpdateResourceVersions() changed = false, want true")
	}

	got := readManifest(t, root)
	if got != expected {
		t.Fatalf("manifest mismatch\n--- got ---\n%s\n--- want ---\n%s", got, expected)
	}
}

func TestAddDependencyGroupsIntoMatchingSource(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"project:\n" +
		"  name: sample\n" +
		"dependencies:\n" +
		"  - source:\n" +
		"      type: git\n" +
		"      url: https://example.com/repo.git\n" +
		"    type: skill\n" +
		"    path: skills/{name}\n" +
		"    resources:\n" +
		"      - name: beta\n" +
		"        version: bbb\n" +
		"\n" +
		"packages:\n" +
		"  # keep package section untouched\n" +
		"  - name: local\n" +
		"    type: skill\n"
	writeManifest(t, root, original)

	changed, err := AddDependency(root, Resource{
		Name:    "gamma",
		Type:    "skill",
		Path:    ".ctxpm/dependencies/skills/gamma",
		Version: "ggg",
		Source: &Source{
			Type:  "git",
			URL:   "https://example.com/repo.git",
			Path:  "skills/gamma",
			Entry: "SKILL.md",
		},
	})
	if err != nil {
		t.Fatalf("AddDependency() error = %v", err)
	}
	if !changed {
		t.Fatalf("AddDependency() changed = false, want true")
	}
	got := readManifest(t, root)
	if strings.Count(got, "url:") != 1 {
		t.Fatalf("expected dependency to reuse existing source group:\n%s", got)
	}
	if !strings.Contains(got, "# keep package section untouched") {
		t.Fatalf("expected package section comment preserved:\n%s", got)
	}
	loaded, _, err := Load(root)
	if err != nil || len(loaded.Dependencies) != 2 {
		t.Fatalf("loaded = %+v, err = %v", loaded, err)
	}
}

func TestAddDependencyExpandsInlineEmptySection(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"project:\n" +
		"  name: sample\n" +
		"dependencies: []\n" +
		"packages: []\n"
	writeManifest(t, root, original)

	changed, err := AddDependency(root, Resource{
		Name:    "ctxpm",
		Type:    "skill",
		Path:    ".ctxpm/dependencies/skills/ctxpm",
		Version: "abc123",
		Source: &Source{
			Type:  "git",
			URL:   "https://example.com/repo.git",
			Path:  "resources/skills/ctxpm",
			Entry: "SKILL.md",
		},
	})
	if err != nil {
		t.Fatalf("AddDependency() error = %v", err)
	}
	if !changed {
		t.Fatalf("AddDependency() changed = false, want true")
	}

	got := readManifest(t, root)
	if !strings.Contains(got, "resources:\n") || !strings.Contains(got, "name: ctxpm") {
		t.Fatalf("expected expanded grouped dependencies:\n%s", got)
	}
}

func TestRemoveDependencyDeletesOnlyTargetBlock(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"project:\n" +
		"  name: sample\n" +
		"dependencies:\n" +
		"  - source:\n" +
		"      type: git\n" +
		"      url: https://example.com/repo.git\n" +
		"    type: skill\n" +
		"    path: skills/{name}\n" +
		"    resources:\n" +
		"      - name: alpha\n" +
		"        version: aaa\n" +
		"      - name: beta\n" +
		"        version: bbb\n" +
		"\n" +
		"packages:\n" +
		"  - name: local\n" +
		"    type: skill\n"
	writeManifest(t, root, original)

	changed, err := RemoveDependency(root, "alpha")
	if err != nil {
		t.Fatalf("RemoveDependency() error = %v", err)
	}
	if !changed {
		t.Fatalf("RemoveDependency() changed = false, want true")
	}
	got := readManifest(t, root)
	if strings.Contains(got, "name: alpha") || !strings.Contains(got, "name: beta") || !strings.Contains(got, "name: local") {
		t.Fatalf("unexpected manifest after remove:\n%s", got)
	}
}

func TestRemovePackageCollapsesEmptySection(t *testing.T) {
	root := t.TempDir()
	original := "" +
		"version: 2.0\n" +
		"project:\n" +
		"  name: sample\n" +
		"dependencies: []\n" +
		"packages:\n" +
		"  - name: local\n" +
		"    type: skill\n"
	writeManifest(t, root, original)

	changed, err := RemovePackage(root, "local")
	if err != nil {
		t.Fatalf("RemovePackage() error = %v", err)
	}
	if !changed {
		t.Fatalf("RemovePackage() changed = false, want true")
	}

	got := readManifest(t, root)
	if !strings.Contains(got, "packages: []") {
		t.Fatalf("expected collapsed packages section:\n%s", got)
	}
}

func TestAgentCompatibilityPrefix(t *testing.T) {
	tests := []struct {
		agent string
		want  string
	}{
		{agent: "generic", want: ".agents"},
		{agent: "codex", want: ".agents"},
		{agent: "claude-code", want: ".claude"},
		{agent: "antigravity", want: ".antigravity"},
		{agent: "gemini-cli", want: ".gemini"},
		{agent: "cursor", want: ".cursor"},
		{agent: "windsurf", want: ".windsurf"},
		{agent: "kiro", want: ".kiro"},
		{agent: "opencode", want: ".opencode"},
		{agent: "grok", want: ".grok"},
		{agent: "claude", want: ".claude"},
		{agent: "gemini", want: ".gemini"},
		{agent: "Claude-Code", want: ".claude"},
		{agent: "GEMINI", want: ".gemini"},
		{agent: "unknown", want: ""},
		{agent: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			got := agentCompatibilityPrefix(tt.agent)
			if got != tt.want {
				t.Errorf("agentCompatibilityPrefix(%q) = %q, want %q", tt.agent, got, tt.want)
			}
		})
	}
}

func TestEntrypointFile(t *testing.T) {
	tests := []struct {
		agent string
		want  string
	}{
		{agent: "claude-code", want: "CLAUDE.md"},
		{agent: "antigravity", want: "ANTIGRAVITY.md"},
		{agent: "gemini-cli", want: "GEMINI.md"},
		{agent: "generic", want: "AGENTS.md"},
		{agent: "codex", want: "AGENTS.md"},
		{agent: "cursor", want: "AGENTS.md"},
		{agent: "windsurf", want: "AGENTS.md"},
		{agent: "kiro", want: "AGENTS.md"},
		{agent: "opencode", want: "AGENTS.md"},
		{agent: "grok", want: "AGENTS.md"},
		{agent: "claude", want: "CLAUDE.md"},
		{agent: "gemini", want: "GEMINI.md"},
		{agent: "CLAUDE", want: "CLAUDE.md"},
		{agent: "Gemini-Cli", want: "GEMINI.md"},
		{agent: "unknown", want: "AGENTS.md"},
		{agent: "", want: "AGENTS.md"},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			got := EntrypointFile(tt.agent)
			if got != tt.want {
				t.Errorf("EntrypointFile(%q) = %q, want %q", tt.agent, got, tt.want)
			}
		})
	}
}

func TestNormalizeAgent(t *testing.T) {
	tests := []struct {
		agent string
		want  string
	}{
		{agent: "claude", want: "claude-code"},
		{agent: "gemini", want: "gemini-cli"},
		{agent: "claude-code", want: "claude-code"},
		{agent: "codex", want: "codex"},
		{agent: "unknown", want: "unknown"},
		{agent: "", want: ""},
		{agent: "Claude", want: "claude-code"},
		{agent: "CLAUDE", want: "claude-code"},
		{agent: "CLAUDE-CODE", want: "claude-code"},
		{agent: "Claude-Code", want: "claude-code"},
		{agent: "Gemini-CLI", want: "gemini-cli"},
		{agent: "  claude  ", want: "claude-code"},
		{agent: "Unknown", want: "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			got := NormalizeAgent(tt.agent)
			if got != tt.want {
				t.Errorf("NormalizeAgent(%q) = %q, want %q", tt.agent, got, tt.want)
			}
		})
	}
}

func TestIsKnownAgent(t *testing.T) {
	tests := []struct {
		agent string
		want  bool
	}{
		{agent: "generic", want: true},
		{agent: "codex", want: true},
		{agent: "claude-code", want: true},
		{agent: "antigravity", want: true},
		{agent: "gemini-cli", want: true},
		{agent: "cursor", want: true},
		{agent: "windsurf", want: true},
		{agent: "kiro", want: true},
		{agent: "opencode", want: true},
		{agent: "grok", want: true},
		{agent: "claude", want: true},
		{agent: "gemini", want: true},
		{agent: "Claude", want: true},
		{agent: "CLAUDE-CODE", want: true},
		{agent: "unknown", want: false},
		{agent: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.agent, func(t *testing.T) {
			got := IsKnownAgent(tt.agent)
			if got != tt.want {
				t.Errorf("IsKnownAgent(%q) = %v, want %v", tt.agent, got, tt.want)
			}
		})
	}
}

func TestDerivedCompatibilityPathsNewAgents(t *testing.T) {
	tests := []struct {
		name     string
		agents   []string
		resource Resource
		want     []string
	}{
		{
			name:   "gemini-cli skill",
			agents: []string{"gemini-cli"},
			resource: Resource{
				Type: "skill",
				Path: ".ctxpm/packages/skills/my-skill",
			},
			want: []string{".gemini/skills/my-skill"},
		},
		{
			name:   "cursor rule",
			agents: []string{"cursor"},
			resource: Resource{
				Type: "rule",
				Path: ".ctxpm/packages/rules/my-rule.md",
			},
			want: []string{".cursor/rules/my-rule.md"},
		},
		{
			name:   "windsurf spec",
			agents: []string{"windsurf"},
			resource: Resource{
				Type: "spec",
				Path: ".ctxpm/packages/specs/my-spec",
			},
			want: []string{".windsurf/specs/my-spec"},
		},
		{
			name:   "kiro prompt",
			agents: []string{"kiro"},
			resource: Resource{
				Type: "prompt",
				Path: ".ctxpm/packages/prompts/my-prompt.md",
			},
			want: []string{".kiro/prompts/my-prompt.md"},
		},
		{
			name:   "multi-agent with new agents",
			agents: []string{"generic", "claude-code", "gemini-cli", "cursor"},
			resource: Resource{
				Type: "skill",
				Path: ".ctxpm/packages/skills/shared-skill",
			},
			want: []string{
				".agents/skills/shared-skill",
				".claude/skills/shared-skill",
				".gemini/skills/shared-skill",
				".cursor/skills/shared-skill",
			},
		},
		{
			name:   "all new agents memory",
			agents: []string{"gemini-cli", "cursor", "windsurf", "kiro"},
			resource: Resource{
				Type: "memory",
				Path: ".ctxpm/packages/memories/project-memory",
			},
			want: []string{
				".gemini/memories/project-memory",
				".cursor/memories/project-memory",
				".windsurf/memories/project-memory",
				".kiro/memories/project-memory",
			},
		},
		{
			name:   "unknown agent yields no paths",
			agents: []string{"unknown-agent"},
			resource: Resource{
				Type: "skill",
				Path: ".ctxpm/packages/skills/my-skill",
			},
			want: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DerivedCompatibilityPaths(tt.agents, tt.resource)
			if len(got) != len(tt.want) {
				t.Fatalf("DerivedCompatibilityPaths() len=%d, want %d\ngot:  %v\nwant: %v", len(got), len(tt.want), got, tt.want)
			}
			for i, p := range got {
				if p != tt.want[i] {
					t.Errorf("path[%d] = %q, want %q", i, p, tt.want[i])
				}
			}
		})
	}
}

func TestAllAgentsDefaultAndParsing(t *testing.T) {
	if !IsAllAgents(nil) || !IsAllAgents([]string{}) || !IsAllAgents([]string{"all"}) || !IsAllAgents([]string{"ALL"}) {
		t.Fatalf("expected nil, empty, and all to be IsAllAgents")
	}
	if IsAllAgents([]string{"claude-code"}) {
		t.Fatalf("expected explicit agent list not to be IsAllAgents")
	}

	effective := EffectiveAgents(nil)
	if len(effective) != len(KnownAgentNames()) {
		t.Fatalf("EffectiveAgents(nil) = %v, want all %d known agents", effective, len(KnownAgentNames()))
	}

	r := Resource{Name: "ctxpm", Type: "skill", Layout: LayoutDir, Path: ".ctxpm/dependencies/skills/ctxpm", Entry: "SKILL.md"}
	paths := DerivedCompatibilityPaths(nil, r)
	if len(paths) != 9 {
		t.Fatalf("DerivedCompatibilityPaths(nil) = %v (%d), want 9 unique prefixes", paths, len(paths))
	}

	for _, yamlText := range []string{
		"version: 1.0\nproject:\n  name: demo\ndependencies: []\npackages: []\n",
		"version: 1.0\nproject:\n  name: demo\nagents: all\ndependencies: []\npackages: []\n",
		"version: 1.0\nproject:\n  name: demo\nagents:\n  - all\ndependencies: []\npackages: []\n",
		"version: \"2.0\"\nproject:\n  name: demo\nagents: all\ndependencies: []\npackages: []\n",
	} {
		m, err := Parse([]byte(yamlText))
		if err != nil {
			t.Fatalf("Parse() error = %v for:\n%s", err, yamlText)
		}
		if !IsAllAgents(m.Agents) || len(m.EffectiveAgents()) != len(KnownAgentNames()) {
			t.Fatalf("parsed agents = %v, effective = %v", m.Agents, m.EffectiveAgents())
		}
	}

	if _, err := Parse([]byte("version: 1.0\nproject:\n  name: demo\nagents: claude-code\ndependencies: []\npackages: []\n")); err == nil {
		t.Fatalf("expected error for non-all scalar agents value")
	}
}

func TestLatestVersionHelpers(t *testing.T) {
	if !IsLatestVersion("") || !IsLatestVersion("   ") || !IsLatestVersion("latest") || !IsLatestVersion(" latest ") {
		t.Fatalf("expected empty and latest versions to be latest")
	}
	if IsLatestVersion("v0.1.22") || IsLatestVersion("sha256:abc") {
		t.Fatalf("expected pinned versions not to be latest")
	}

	depOmitted := Resource{Name: "a", Source: &Source{Type: "url", URL: "https://example.com/a.md"}}
	if depOmitted.EffectiveVersion() != DefaultDependencyVersion || !depOmitted.IsLatestVersion() {
		t.Fatalf("depOmitted effective = %q", depOmitted.EffectiveVersion())
	}

	depPinned := Resource{Name: "b", Source: &Source{Type: "url", URL: "https://example.com/b.md"}, Version: "sha256:1234"}
	if depPinned.EffectiveVersion() != "sha256:1234" || depPinned.IsLatestVersion() {
		t.Fatalf("depPinned effective = %q", depPinned.EffectiveVersion())
	}

	pkg := Resource{Name: "p"}
	if pkg.EffectiveVersion() != "" {
		t.Fatalf("pkg effective = %q, want empty", pkg.EffectiveVersion())
	}
}

func writeManifest(t *testing.T, root, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func readManifest(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "ctxpm.yaml"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	return string(data)
}
