package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestInitDefaultAllAgentsEnrollsEveryKnownAgent(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	res, err := app.Init(InitOptions{})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if res.Agent != manifest.AllAgentsProfile {
		t.Fatalf("Init() agent = %q, want %q", res.Agent, manifest.AllAgentsProfile)
	}

	raw := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))
	if !strings.HasPrefix(raw, "version: 2.0\n") {
		t.Fatalf("ctxpm.yaml should start with version: 2.0:\n%s", raw)
	}
	if strings.Contains(raw, "\nagents:") {
		t.Fatalf("ctxpm.yaml should omit default agents field:\n%s", raw)
	}

	// All root entrypoints must be symlinks to .ctxpm/AGENTS.md.
	for _, ep := range []string{"AGENTS.md", "CLAUDE.md", "ANTIGRAVITY.md", "GEMINI.md"} {
		target, err := os.Readlink(filepath.Join(root, ep))
		if err != nil {
			t.Fatalf("Readlink(%s) error = %v", ep, err)
		}
		if target != ".ctxpm/AGENTS.md" {
			t.Fatalf("%s -> %q, want .ctxpm/AGENTS.md", ep, target)
		}
	}

	// Every recognized agent should detect as enrolled and clean.
	for _, agent := range manifest.KnownAgentNames() {
		detectRes, err := app.Detect(DetectOptions{Agent: agent})
		if err != nil {
			t.Fatalf("Detect(%s) error = %v", agent, err)
		}
		if detectRes.Status != "clean" || detectRes.AgentEnrollment == nil || !detectRes.AgentEnrollment.Enrolled {
			t.Fatalf("Detect(%s) = status=%q enrollment=%+v, want clean & enrolled", agent, detectRes.Status, detectRes.AgentEnrollment)
		}
	}

	validation, err := app.Validate()
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if !validation.OK {
		t.Fatalf("Validate() failed: %v", validation.Issues)
	}
}

func TestInitWithAgentAllSwitchesExplicitManifestToAll(t *testing.T) {
	root := t.TempDir()
	app := New(root)
	if _, err := app.Init(InitOptions{Agent: "codex"}); err != nil {
		t.Fatalf("Init(codex) error = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("CLAUDE.md should not exist when only codex is enrolled")
	}

	if _, err := app.Init(InitOptions{Agent: "all"}); err != nil {
		t.Fatalf("Init(all) error = %v", err)
	}
	loaded, _, err := manifest.Load(root)
	if err != nil {
		t.Fatalf("manifest.Load() error = %v", err)
	}
	raw := readFileForTest(t, filepath.Join(root, "ctxpm.yaml"))
	if !strings.HasPrefix(raw, "version: 2.0\n") {
		t.Fatalf("ctxpm.yaml should start with version: 2.0:\n%s", raw)
	}
	if strings.Contains(raw, "\nagents:") {
		t.Fatalf("ctxpm.yaml should omit agents after switching to all:\n%s", raw)
	}
	if len(loaded.Agents) != 0 || !manifest.IsAllAgents(loaded.Agents) {
		t.Fatalf("loaded.Agents = %v, want omitted (all)", loaded.Agents)
	}
	for _, ep := range []string{"AGENTS.md", "CLAUDE.md", "ANTIGRAVITY.md", "GEMINI.md"} {
		if target, err := os.Readlink(filepath.Join(root, ep)); err != nil || target != ".ctxpm/AGENTS.md" {
			t.Fatalf("%s symlink = %q (err=%v), want .ctxpm/AGENTS.md", ep, target, err)
		}
	}
}
