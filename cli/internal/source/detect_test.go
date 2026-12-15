package source

import (
	"context"
	"strings"
	"testing"
)

func TestDetectGitHubTreeURL(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "https://github.com/example/resources/tree/main/skills/reviewer",
		ResourceType: "skill",
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Resource.Source.Type != "git" {
		t.Fatalf("source type = %q, want git", result.Resource.Source.Type)
	}
	if result.Resource.Source.Path != "skills/reviewer" {
		t.Fatalf("source path = %q", result.Resource.Source.Path)
	}
	if result.Name != "reviewer" {
		t.Fatalf("name = %q", result.Name)
	}
	if result.Canonical != ".ctxpm/dependencies/skills/reviewer" {
		t.Fatalf("canonical = %q", result.Canonical)
	}
}

func TestDetectGitLabTreeURL(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "https://gitlab.company.com/team/resources/-/tree/main/rules/security",
		ResourceType: "rule",
		Layout:       "dir",
		Entry:        "policy.md",
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Resource.Source.Path != "rules/security" {
		t.Fatalf("source path = %q", result.Resource.Source.Path)
	}
	if result.Name != "security" {
		t.Fatalf("name = %q", result.Name)
	}
	if result.Resource.Source.Entry != "policy.md" {
		t.Fatalf("source entry = %q", result.Resource.Source.Entry)
	}
}

func TestDetectDirectURLInfersNameAndEntry(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "https://example.com/prompts/release-note.md",
		ResourceType: "prompt",
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Resource.Source.Type != "url" {
		t.Fatalf("source type = %q, want url", result.Resource.Source.Type)
	}
	if result.Name != "release-note" {
		t.Fatalf("name = %q", result.Name)
	}
	if result.Resource.Source.Entry != "release-note.md" {
		t.Fatalf("entry = %q", result.Resource.Source.Entry)
	}
	if result.Canonical != ".ctxpm/dependencies/prompts/release-note.md" {
		t.Fatalf("canonical = %q", result.Canonical)
	}
}

func TestDetectMultiFileURL(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "https://example.com/skills/reviewer/",
		ResourceType: "skill",
		Layout:       "dir",
		Entry:        "SKILL.md",
		Files:        []string{"SKILL.md", "rules/review.md"},
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Resource.Source.Type != "url" {
		t.Fatalf("source type = %q", result.Resource.Source.Type)
	}
	if result.Resource.Layout != "dir" {
		t.Fatalf("layout = %q", result.Resource.Layout)
	}
	if result.Resource.Source.URL != "https://example.com/skills/reviewer/" {
		t.Fatalf("source url = %q", result.Resource.Source.URL)
	}
	if len(result.Resource.Source.Files) != 2 {
		t.Fatalf("source files = %v", result.Resource.Source.Files)
	}
	if result.Canonical != ".ctxpm/dependencies/skills/reviewer" {
		t.Fatalf("canonical = %q", result.Canonical)
	}
}

func TestDetectArchiveURL(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "https://example.com/reviewer-skill.zip",
		ResourceType: "skill",
		SourceType:   "archive",
		SourcePath:   "skills/reviewer",
		Entry:        "SKILL.md",
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Resource.Source.Type != "archive" {
		t.Fatalf("source type = %q", result.Resource.Source.Type)
	}
	if result.Resource.Source.Path != "skills/reviewer" {
		t.Fatalf("source path = %q", result.Resource.Source.Path)
	}
	if result.Resource.Entry != "SKILL.md" {
		t.Fatalf("entry = %q", result.Resource.Entry)
	}
}

func TestDetectMemoryMultiFileURLDefaultsToMemoryEntry(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "https://example.com/memories/project-history/",
		ResourceType: "memory",
		Files:        []string{"MEMORY.md", "entries/decisions.md"},
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.Resource.Entry != "MEMORY.md" {
		t.Fatalf("entry = %q", result.Resource.Entry)
	}
	if result.Canonical != ".ctxpm/dependencies/memories/project-history" {
		t.Fatalf("canonical = %q", result.Canonical)
	}
}


func TestParseGitHubShorthand(t *testing.T) {
	valid := []struct {
		input string
		owner string
		repo  string
		url   string
		skill string
	}{
		{
			input: "vercel-labs/agent-skills",
			owner: "vercel-labs",
			repo:  "agent-skills",
			url:   "https://github.com/vercel-labs/agent-skills.git",
		},
		{
			input: "vercel-labs/agent-skills.git",
			owner: "vercel-labs",
			repo:  "agent-skills",
			url:   "https://github.com/vercel-labs/agent-skills.git",
		},
		{
			input: "vercel-labs/agent-skills@web-design-guidelines",
			owner: "vercel-labs",
			repo:  "agent-skills",
			url:   "https://github.com/vercel-labs/agent-skills.git",
			skill: "web-design-guidelines",
		},
		{
			input: "gBearBest/Bear.CTXPM@ctxpm",
			owner: "gBearBest",
			repo:  "Bear.CTXPM",
			url:   "https://github.com/gBearBest/Bear.CTXPM.git",
			skill: "ctxpm",
		},
	}

	for _, tc := range valid {
		got, ok := ParseGitHubShorthand(tc.input)
		if !ok {
			t.Fatalf("ParseGitHubShorthand(%q) = false, want true", tc.input)
		}
		if got.Owner != tc.owner || got.Repo != tc.repo || got.CloneURL != tc.url || got.Skill != tc.skill {
			t.Fatalf("ParseGitHubShorthand(%q) = %+v, want owner=%q repo=%q url=%q skill=%q", tc.input, got, tc.owner, tc.repo, tc.url, tc.skill)
		}
	}

	invalid := []string{
		"",
		"https://github.com/owner/repo",
		"git@github.com:owner/repo.git",
		"example.com/prompt.md",
		"./local/repo",
		"/abs/path",
		"~/repo/name",
		"owner/repo/extra",
		"owner/repo@a/b",
		"owner/repo@",
		"owner/repo@a@b",
		"owner/archive.zip",
		"owner/..",
	}
	for _, raw := range invalid {
		if got, ok := ParseGitHubShorthand(raw); ok {
			t.Fatalf("ParseGitHubShorthand(%q) = %+v, want false", raw, got)
		}
	}
}

func TestDetectGitHubShorthandSkillDiscovery(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "vercel-labs/agent-skills@web-design-guidelines",
		ResourceType: "skill",
		Ref:          "main",
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if !result.NeedsDiscovery {
		t.Fatal("NeedsDiscovery = false, want true")
	}
	if result.RepoURL != "https://github.com/vercel-labs/agent-skills.git" {
		t.Fatalf("RepoURL = %q", result.RepoURL)
	}
	if result.RepoRef != "main" {
		t.Fatalf("RepoRef = %q", result.RepoRef)
	}
	if result.SkillSelector != "web-design-guidelines" {
		t.Fatalf("SkillSelector = %q", result.SkillSelector)
	}
}

func TestDetectGitHubShorthandWithExplicitSourcePath(t *testing.T) {
	result, err := Detect(context.Background(), DetectionInput{
		RawURL:       "vercel-labs/agent-skills",
		ResourceType: "skill",
		SourcePath:   "skills/web-design-guidelines",
	})
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if result.NeedsDiscovery {
		t.Fatal("NeedsDiscovery = true, want false when --source-path is set")
	}
	if result.Resource.Source.URL != "https://github.com/vercel-labs/agent-skills.git" {
		t.Fatalf("source url = %q", result.Resource.Source.URL)
	}
	if result.Resource.Source.Path != "skills/web-design-guidelines" {
		t.Fatalf("source path = %q", result.Resource.Source.Path)
	}
	if result.Name != "web-design-guidelines" {
		t.Fatalf("name = %q", result.Name)
	}
}

func TestDetectSkillSelectorValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		input   DetectionInput
		wantErr string
	}{
		{
			name: "conflicting shorthand and flag",
			input: DetectionInput{
				RawURL:       "owner/repo@alpha",
				ResourceType: "skill",
				Skill:        "beta",
			},
			wantErr: "conflicting skill selectors",
		},
		{
			name: "skill selector with non-skill type",
			input: DetectionInput{
				RawURL:       "owner/repo@alpha",
				ResourceType: "rule",
			},
			wantErr: "--skill can only be used with --type skill",
		},
		{
			name: "skill selector with source-path",
			input: DetectionInput{
				RawURL:       "owner/repo",
				ResourceType: "skill",
				Skill:        "alpha",
				SourcePath:   "skills/alpha",
			},
			wantErr: "--skill cannot be combined with --source-path",
		},
		{
			name: "skill selector with tree URL",
			input: DetectionInput{
				RawURL:       "https://github.com/owner/repo/tree/main/skills/alpha",
				ResourceType: "skill",
				Skill:        "alpha",
			},
			wantErr: "--skill cannot be combined with --source-path",
		},
		{
			name: "shorthand with non-git source-type",
			input: DetectionInput{
				RawURL:       "owner/repo",
				ResourceType: "skill",
				SourceType:   "url",
			},
			wantErr: "resolved as git",
		},
		{
			name: "shorthand non-skill without source-path",
			input: DetectionInput{
				RawURL:       "owner/repo",
				ResourceType: "rule",
			},
			wantErr: "need --source-path",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Detect(context.Background(), tc.input)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Detect() error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestBuildDiscoveredSkillRootPath(t *testing.T) {
	result, err := BuildDiscoveredSkill(
		DetectionInput{ResourceType: "skill"},
		"https://github.com/example/my-skill.git",
		"main",
		".",
		"SKILL.md",
		"custom-root-skill",
	)
	if err != nil {
		t.Fatalf("BuildDiscoveredSkill() error = %v", err)
	}
	if result.Name != "custom-root-skill" {
		t.Fatalf("name = %q", result.Name)
	}
	if result.Resource.Layout != "dir" {
		t.Fatalf("layout = %q, want dir", result.Resource.Layout)
	}
	if result.Resource.Source.Path != "." {
		t.Fatalf("source path = %q, want .", result.Resource.Source.Path)
	}
	if result.Canonical != ".ctxpm/dependencies/skills/custom-root-skill" {
		t.Fatalf("canonical = %q", result.Canonical)
	}
}
