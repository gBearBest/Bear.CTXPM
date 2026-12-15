package source

import (
	"context"
	"strings"
	"testing"
)

func TestParseSSHGitURL(t *testing.T) {
	tests := []struct {
		raw      string
		wantOK   bool
		wantUser string
		wantHost string
		wantPort string
		wantPath string
		wantSCP  bool
	}{
		{
			raw:      "git@github-bear01001:BearD01001/AgentAssets.git",
			wantOK:   true,
			wantUser: "git",
			wantHost: "github-bear01001",
			wantPath: "BearD01001/AgentAssets.git",
			wantSCP:  true,
		},
		{
			raw:      "git@github.com:org/repo.git",
			wantOK:   true,
			wantUser: "git",
			wantHost: "github.com",
			wantPath: "org/repo.git",
			wantSCP:  true,
		},
		{
			raw:      "ssh://git@github-custom:2222/org/repo.git",
			wantOK:   true,
			wantUser: "git",
			wantHost: "github-custom",
			wantPort: "2222",
			wantPath: "org/repo.git",
			wantSCP:  false,
		},
		{
			raw:    "https://github.com/org/repo.git",
			wantOK: false,
		},
		{
			raw:    "/local/path/repo.git",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		got, ok := ParseSSHGitURL(tt.raw)
		if ok != tt.wantOK {
			t.Fatalf("ParseSSHGitURL(%q) ok = %v, want %v", tt.raw, ok, tt.wantOK)
		}
		if !ok {
			continue
		}
		if got.User != tt.wantUser || got.Host != tt.wantHost || got.Port != tt.wantPort || got.RepoPath != tt.wantPath || got.IsSCP != tt.wantSCP {
			t.Fatalf("ParseSSHGitURL(%q) = %+v", tt.raw, got)
		}
	}
}

func TestCheckSSHURLPortability(t *testing.T) {
	origResolver := SSHConfigHostName
	t.Cleanup(func() { SSHConfigHostName = origResolver })

	t.Run("standard public hosts pass without invoking ssh config lookup", func(t *testing.T) {
		SSHConfigHostName = func(context.Context, string) string {
			t.Fatalf("unexpected SSHConfigHostName call for standard host")
			return ""
		}
		for _, raw := range []string{
			"https://github.com/org/repo.git",
			"git@github.com:org/repo.git",
			"ssh://git@gitlab.com/org/repo.git",
		} {
			res := CheckSSHURLPortability(context.Background(), raw)
			if res.NonPortable {
				t.Fatalf("CheckSSHURLPortability(%q) NonPortable = true, want false (%+v)", raw, res)
			}
		}
	})

	t.Run("no-dot alias without ssh config match warns with placeholder suggestions", func(t *testing.T) {
		SSHConfigHostName = func(context.Context, string) string { return "" }
		res := CheckSSHURLPortability(context.Background(), "git@github-custom:org/repo.git")
		if !res.IsSSH || !res.NonPortable {
			t.Fatalf("CheckSSHURLPortability() = %+v, want NonPortable", res)
		}
		if res.NormalizedSSHURL != "" {
			t.Fatalf("NormalizedSSHURL = %q, want empty when unresolved", res.NormalizedSSHURL)
		}
		if !strings.Contains(res.Warning, "github-custom") || !strings.Contains(res.Warning, "https://<hostname>/org/repo.git") {
			t.Fatalf("Warning = %q", res.Warning)
		}
	})

	t.Run("ssh config resolved alias warns and provides normalized URL", func(t *testing.T) {
		SSHConfigHostName = func(_ context.Context, host string) string {
			if host == "github-bear01001" {
				return "github.com"
			}
			return ""
		}
		res := CheckSSHURLPortability(context.Background(), "git@github-bear01001:BearD01001/AgentAssets.git")
		if !res.NonPortable {
			t.Fatalf("NonPortable = false, want true")
		}
		if res.ResolvedHostName != "github.com" {
			t.Fatalf("ResolvedHostName = %q, want github.com", res.ResolvedHostName)
		}
		if res.SuggestedHTTPS != "https://github.com/BearD01001/AgentAssets.git" {
			t.Fatalf("SuggestedHTTPS = %q", res.SuggestedHTTPS)
		}
		if res.NormalizedSSHURL != "git@github.com:BearD01001/AgentAssets.git" {
			t.Fatalf("NormalizedSSHURL = %q", res.NormalizedSSHURL)
		}
		if !strings.Contains(res.Warning, "github-bear01001") || !strings.Contains(res.Warning, res.SuggestedHTTPS) || !strings.Contains(res.Warning, res.NormalizedSSHURL) {
			t.Fatalf("Warning = %q", res.Warning)
		}
	})

	t.Run("dotted alias resolving to different public host warns", func(t *testing.T) {
		SSHConfigHostName = func(_ context.Context, host string) string {
			if host == "github.work" {
				return "github.com"
			}
			return ""
		}
		res := CheckSSHURLPortability(context.Background(), "ssh://git@github.work:22/org/repo.git")
		if !res.NonPortable || res.NormalizedSSHURL != "ssh://git@github.com:22/org/repo.git" {
			t.Fatalf("CheckSSHURLPortability() = %+v", res)
		}
	})
}
