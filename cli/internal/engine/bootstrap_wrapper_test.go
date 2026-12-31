package engine

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

func TestInitAndInstallSyncBootstrapWrappersAndDoctorValidatesThem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.3"}`))
	}))
	defer server.Close()
	setLatestReleaseURL(t, server.URL)

	root := t.TempDir()
	initGitRepoForTest(t, root)
	app := New(root)

	if _, err := app.Init(InitOptions{Agent: "generic", CurrentVersion: "v1.2.3"}); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	posixPath := filepath.Join(root, filepath.FromSlash(manifest.BootstrapWrapperFile()))
	winPath := filepath.Join(root, filepath.FromSlash(manifest.BootstrapWrapperWindowsFile()))

	posixBytes, err := os.ReadFile(posixPath)
	if err != nil {
		t.Fatalf("ReadFile(.ctxpm/ctxpm) error = %v", err)
	}
	if string(posixBytes) != manifest.BootstrapWrapperPOSIX() {
		t.Fatalf(".ctxpm/ctxpm content mismatch")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(posixPath)
		if err != nil {
			t.Fatalf("Stat(.ctxpm/ctxpm) error = %v", err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf(".ctxpm/ctxpm mode = %o, want executable", info.Mode().Perm())
		}
	}

	winBytes, err := os.ReadFile(winPath)
	if err != nil {
		t.Fatalf("ReadFile(.ctxpm/ctxpm.cmd) error = %v", err)
	}
	if string(winBytes) != manifest.BootstrapWrapperWindows() {
		t.Fatalf(".ctxpm/ctxpm.cmd content mismatch")
	}

	doc, err := app.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor() error = %v", err)
	}
	if !doc.OK || doc.BootstrapWrapper == nil || !doc.BootstrapWrapper.OK {
		t.Fatalf("Doctor() = %+v\n%s", doc, doc.Text())
	}

	// Missing wrapper should fail Doctor.
	if err := os.Remove(posixPath); err != nil {
		t.Fatal(err)
	}
	doc, err = app.Doctor(context.Background())
	if err != nil {
		t.Fatalf("Doctor(missing) error = %v", err)
	}
	if doc.OK || doc.BootstrapWrapper == nil || doc.BootstrapWrapper.OK {
		t.Fatalf("Doctor(missing) should fail, got %+v", doc)
	}
	if !strings.Contains(doc.Text(), ".ctxpm/ctxpm") {
		t.Fatalf("Doctor(missing) text = %q, want .ctxpm/ctxpm", doc.Text())
	}

	// Install restores missing wrapper.
	if _, err := app.Install(context.Background(), InstallOptions{CurrentVersion: "v1.2.3"}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	doc, err = app.Doctor(context.Background())
	if err != nil || !doc.OK {
		t.Fatalf("Doctor() after install = %+v, err=%v", doc, err)
	}

	// Stale wrapper should fail Doctor and be reported by bundledWrapperStatus.
	if err := os.WriteFile(winPath, []byte("stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := app.bundledWrapperStatus(); got != "update_available" {
		t.Fatalf("bundledWrapperStatus() = %q, want update_available", got)
	}
	doc, err = app.Doctor(context.Background())
	if err != nil || doc.OK || !strings.Contains(doc.Text(), "out of date") {
		t.Fatalf("Doctor(stale) = %+v, err=%v", doc, err)
	}

	// Repair stale wrapper, then verify non-executable POSIX wrapper fails Doctor on Unix.
	if _, err := syncBootstrapWrappers(root); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(posixPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := app.bundledWrapperStatus(); got != "update_available" {
			t.Fatalf("bundledWrapperStatus(non-exec) = %q, want update_available", got)
		}
		doc, err = app.Doctor(context.Background())
		if err != nil || doc.OK || !strings.Contains(doc.Text(), "not executable") {
			t.Fatalf("Doctor(non-exec) = %+v, err=%v", doc, err)
		}
		if _, err := syncBootstrapWrappers(root); err != nil {
			t.Fatal(err)
		}
	}

	// Ignored wrapper should fail Doctor.
	gitignorePath := filepath.Join(root, ".gitignore")
	existingIgnore := readFileForTest(t, gitignorePath)
	if err := os.WriteFile(gitignorePath, []byte(existingIgnore+"\n.ctxpm/ctxpm\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err = app.Doctor(context.Background())
	if err != nil || doc.OK || !strings.Contains(doc.Text(), "ignored by Git") {
		t.Fatalf("Doctor(ignored) = %+v, err=%v", doc, err)
	}
}

func makeMockReleaseArchive(t *testing.T, scriptBody string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	content := []byte(scriptBody)
	hdr := &tar.Header{
		Name: "ctxpm",
		Mode: 0o755,
		Size: int64(len(content)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func writeWrapperFixture(t *testing.T, manifestContent string) (string, string) {
	t.Helper()
	root := t.TempDir()
	wrapperPath := filepath.Join(root, ".ctxpm", "ctxpm")
	if err := os.MkdirAll(filepath.Dir(wrapperPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapperPath, []byte(manifest.BootstrapWrapperPOSIX()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ctxpm.yaml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, wrapperPath
}

func TestBootstrapWrapperPOSIXEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX wrapper test runs on Unix platforms")
	}

	arch := runtime.GOARCH
	goos := runtime.GOOS
	if (arch != "amd64" && arch != "arm64") || (goos != "darwin" && goos != "linux") {
		t.Skipf("unsupported test platform %s/%s", goos, arch)
	}

	newServer := func(t *testing.T, assetVersion, mockTag string, corruptChecksum bool) (*httptest.Server, *atomic.Int32, *string) {
		t.Helper()
		assetName := fmt.Sprintf("ctxpm_%s_%s_%s.tar.gz", assetVersion, goos, arch)
		archiveBytes, checksum := makeMockReleaseArchive(t, fmt.Sprintf("#!/bin/sh\nprintf '%%s|%%s\\n' %q \"$*\"\n", mockTag))
		if corruptChecksum {
			checksum = strings.Repeat("0", 64)
		}
		var hits atomic.Int32
		var requestedAsset string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			switch r.URL.Path {
			case "/" + assetName:
				requestedAsset = assetName
				_, _ = w.Write(archiveBytes)
			case "/checksums.txt":
				_, _ = fmt.Fprintf(w, "%s  %s\n", checksum, assetName)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		return srv, &hits, &requestedAsset
	}

	cases := []struct {
		name        string
		manifest    string
		latestTag   string
		assetVer    string
		expectedTag string
	}{
		{
			name: "schema 1.0 omitted version uses latest and ignores top-level 1.0",
			manifest: `version: 1.0
project:
  name: sample
dependencies:
  - name: ctxpm
    type: skill
    layout: dir
    path: .ctxpm/dependencies/skills/ctxpm
    entry: SKILL.md
    source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      path: resources/skills/ctxpm
      ref: latest
      entry: SKILL.md
  - name: other
    type: skill
    version: v9.9.9
`,
			latestTag:   "v0.2.1",
			assetVer:    "0.2.1",
			expectedTag: "v0.2.1",
		},
		{
			name: "schema 1.0 pinned version after name",
			manifest: `version: 1.0
project:
  name: sample
dependencies:
  - name: ctxpm
    type: skill
    version: v0.2.1 # pinned
`,
			latestTag:   "v9.9.9",
			assetVer:    "0.2.1",
			expectedTag: "v0.2.1",
		},
		{
			name: "schema 1.0 pinned version before name without v prefix",
			manifest: `version: 1.0
project:
  name: sample
dependencies:
  - version: "0.2.1"
    name: ctxpm
`,
			latestTag:   "v9.9.9",
			assetVer:    "0.2.1",
			expectedTag: "v0.2.1",
		},
		{
			name: "schema 2.0 grouped pinned resource",
			manifest: `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: other
        version: v8.8.8
      - name: ctxpm
        version: 'v0.2.1'
`,
			latestTag:   "v9.9.9",
			assetVer:    "0.2.1",
			expectedTag: "v0.2.1",
		},
		{
			name: "schema 2.0 grouped omitted version followed by pinned resource",
			manifest: `version: 2.0
project:
  name: sample
dependencies:
  - source:
      type: git
      url: https://github.com/gBearBest/Bear.CTXPM
      ref: latest
    type: skill
    path: resources/skills/{name}
    resources:
      - name: ctxpm
      - name: other
        version: v8.8.8
`,
			latestTag:   "v0.2.1",
			assetVer:    "0.2.1",
			expectedTag: "v0.2.1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, hits, reqAsset := newServer(t, tc.assetVer, tc.expectedTag, false)
			root, wrapperPath := writeWrapperFixture(t, tc.manifest)

			cmd := exec.Command(wrapperPath, "detect", "--agent", "antigravity", "--json")
			cmd.Dir = root
			cmd.Env = append(os.Environ(),
				"CTXPM_WRAPPER_IGNORE_GLOBAL=1",
				"CTXPM_INSTALL_BASE_URL="+srv.URL,
				"CTXPM_INSTALL_LATEST_TAG="+tc.latestTag,
			)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("wrapper failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
			}
			wantOut := tc.expectedTag + "|detect --agent antigravity --json\n"
			if stdout.String() != wantOut {
				t.Fatalf("stdout = %q, want %q (stderr: %s)", stdout.String(), wantOut, stderr.String())
			}
			if !strings.Contains(stderr.String(), "bootstrapping "+tc.expectedTag) {
				t.Fatalf("stderr = %q, want bootstrapping message", stderr.String())
			}
			if *reqAsset != fmt.Sprintf("ctxpm_%s_%s_%s.tar.gz", tc.assetVer, goos, arch) {
				t.Fatalf("requested asset = %q", *reqAsset)
			}
			if hits.Load() != 2 {
				t.Fatalf("server hits = %d, want 2 (archive + checksums)", hits.Load())
			}

			// Fast path 1: second invocation uses installed project-local CLI with zero HTTP hits.
			stdout.Reset()
			stderr.Reset()
			cmd2 := exec.Command(wrapperPath, "list")
			cmd2.Dir = root
			cmd2.Env = append(os.Environ(),
				"CTXPM_WRAPPER_IGNORE_GLOBAL=1",
				"CTXPM_INSTALL_BASE_URL="+srv.URL,
			)
			cmd2.Stdout = &stdout
			cmd2.Stderr = &stderr
			if err := cmd2.Run(); err != nil {
				t.Fatalf("second wrapper call failed: %v\nstderr: %s", err, stderr.String())
			}
			if stdout.String() != tc.expectedTag+"|list\n" {
				t.Fatalf("second stdout = %q", stdout.String())
			}
			if hits.Load() != 2 {
				t.Fatalf("expected no extra HTTP hits on fast path 1, got %d", hits.Load())
			}
		})
	}

	t.Run("checksum mismatch fails without installing local CLI", func(t *testing.T) {
		srv, _, _ := newServer(t, "0.2.1", "v0.2.1", true)
		root, wrapperPath := writeWrapperFixture(t, "version: 1.0\ndependencies:\n  - name: ctxpm\n    version: v0.2.1\n")

		cmd := exec.Command(wrapperPath, "detect")
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"CTXPM_WRAPPER_IGNORE_GLOBAL=1",
			"CTXPM_INSTALL_BASE_URL="+srv.URL,
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil {
			t.Fatalf("expected checksum mismatch error, got success (stdout=%q stderr=%q)", stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "checksum mismatch") {
			t.Fatalf("stderr = %q, want checksum mismatch", stderr.String())
		}
		localCLI := filepath.Join(root, ".ctxpm", "dependencies", "skills", "ctxpm", "cli", "ctxpm")
		if _, err := os.Stat(localCLI); !os.IsNotExist(err) {
			t.Fatalf("local CLI should not be installed on checksum mismatch, err=%v", err)
		}
	})

	t.Run("fast path 2 uses global ctxpm on PATH and skips self", func(t *testing.T) {
		srv, hits, _ := newServer(t, "0.2.1", "v0.2.1", false)
		root, wrapperPath := writeWrapperFixture(t, "version: 1.0\ndependencies:\n  - name: ctxpm\n    version: v0.2.1\n")

		globalDir := t.TempDir()
		globalCLI := filepath.Join(globalDir, "ctxpm")
		if err := os.WriteFile(globalCLI, []byte("#!/bin/sh\nprintf 'global|%s\\n' \"$*\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		// Place .ctxpm BEFORE globalDir on PATH to prove the self-recursion guard works.
		pathEnv := filepath.Join(root, ".ctxpm") + string(os.PathListSeparator) + globalDir + string(os.PathListSeparator) + os.Getenv("PATH")

		cmd := exec.Command(wrapperPath, "detect", "--agent", "codex")
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"PATH="+pathEnv,
			"CTXPM_INSTALL_BASE_URL="+srv.URL,
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("wrapper with global CLI failed: %v\nstderr: %s", err, stderr.String())
		}
		if stdout.String() != "global|detect --agent codex\n" {
			t.Fatalf("stdout = %q, want global output", stdout.String())
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP hits when global CLI is used, got %d", hits.Load())
		}
	})
}
