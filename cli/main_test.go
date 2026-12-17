package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/engine"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestRunUpdatePrintsPartialJSONAndReturnsError(t *testing.T) {
	var second atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/second" && second.Add(1) > 1 {
			http.Error(w, "unavailable", 503)
			return
		}
		_, _ = w.Write([]byte("new"))
	}))
	defer server.Close()
	root := t.TempDir()
	deps := []manifest.Resource{}
	for _, name := range []string{"first", "second", "third"} {
		deps = append(deps, manifest.Resource{Name: name, Type: "rule", Layout: manifest.LayoutFile, Path: ".ctxpm/dependencies/rules/" + name + ".md", Entry: name + ".md", Source: &manifest.Source{Type: "url", URL: server.URL + "/" + name, Entry: name + ".md"}, Version: "sha256:old"})
	}
	if _, err := manifest.Save(root, &manifest.Manifest{Version: manifest.CurrentManifestVersion, Project: manifest.Project{Name: "sample"}, Dependencies: deps}); err != nil {
		t.Fatal(err)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	err = runUpdate(engine.New(root), []string{"--all", "--json"})
	os.Stdout = previous
	_ = write.Close()
	data, readErr := io.ReadAll(read)
	_ = read.Close()
	if err == nil || readErr != nil {
		t.Fatalf("err=%v read=%v", err, readErr)
	}
	var result engine.UpdateResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("invalid json %q: %v", data, err)
	}
	if result.Status != "partial" || len(result.Applied) != 1 || len(result.Skipped) != 2 || result.Skipped[0].Status != "failed" || result.Skipped[1].Status != "not_run" {
		t.Fatalf("result=%+v", result)
	}
}

func TestRunManifestCapabilities(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	err = run([]string{"manifest", "capabilities", "--json"})
	os.Stdout = previous
	_ = write.Close()
	output, readErr := io.ReadAll(read)
	_ = read.Close()
	if err != nil || readErr != nil {
		t.Fatal(err, readErr)
	}
	var result engine.ManifestCapabilities
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatal(err)
	}
	if result.Version == "" || len(result.Schemas) != 2 || result.Schemas[1] != "2.0" {
		t.Fatalf("%+v", result)
	}
}

func TestRunAddSkillFlagDefaultsTypeToSkill(t *testing.T) {
	repoDir := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	skillDir := filepath.Join(repoDir, "skills", "alpha")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	root := t.TempDir()
	if _, err := manifest.Save(root, &manifest.Manifest{
		Version: manifest.CurrentManifestVersion,
		Project: manifest.Project{Name: "sample"},
		Agents:  []string{"generic"},
	}); err != nil {
		t.Fatal(err)
	}

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	err = runAdd(engine.New(root), []string{repoDir, "--skill", "alpha", "--json"})
	os.Stdout = previous
	_ = write.Close()
	output, readErr := io.ReadAll(read)
	_ = read.Close()
	if err != nil || readErr != nil {
		t.Fatalf("runAdd() err=%v readErr=%v", err, readErr)
	}
	var result engine.AddResult
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("invalid json %q: %v", output, err)
	}
	if result.Resource.Name != "alpha" || result.Resource.Type != "skill" || result.Resource.Source.Path != "skills/alpha" {
		t.Fatalf("result=%+v", result)
	}
}

func TestRunAddShorthandWithoutSkillRequiresType(t *testing.T) {
	root := t.TempDir()
	err := runAdd(engine.New(root), []string{"owner/repo"})
	if err == nil || !strings.Contains(err.Error(), "--type is required") {
		t.Fatalf("err = %v, want '--type is required'", err)
	}
}
