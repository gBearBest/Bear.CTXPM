package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

type BootstrapWrapperDoctorResult struct {
	OK     bool     `json:"ok"`
	Issues []string `json:"issues,omitempty"`
}

type bootstrapWrapperSpec struct {
	relPath string
	content string
	mode    os.FileMode
	execBit bool
}

func bootstrapWrapperSpecs() []bootstrapWrapperSpec {
	return []bootstrapWrapperSpec{
		{
			relPath: manifest.BootstrapWrapperFile(),
			content: manifest.BootstrapWrapperPOSIX(),
			mode:    0o755,
			execBit: true,
		},
		{
			relPath: manifest.BootstrapWrapperWindowsFile(),
			content: manifest.BootstrapWrapperWindows(),
			mode:    0o644,
			execBit: false,
		},
	}
}

func syncBootstrapWrappers(root string) ([]string, error) {
	files := make([]string, 0, 2)
	for _, spec := range bootstrapWrapperSpecs() {
		absPath := filepath.Join(root, filepath.FromSlash(spec.relPath))
		if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
			return nil, err
		}
		if err := ensureBootstrapWrapperFile(absPath, spec); err != nil {
			return nil, err
		}
		files = append(files, absPath)
	}
	return files, nil
}

func ensureBootstrapWrapperFile(absPath string, spec bootstrapWrapperSpec) error {
	info, err := os.Lstat(absPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return os.WriteFile(absPath, []byte(spec.content), spec.mode)
	case err != nil:
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		if err := os.RemoveAll(absPath); err != nil {
			return err
		}
		return os.WriteFile(absPath, []byte(spec.content), spec.mode)
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
	if string(data) != spec.content {
		if err := os.WriteFile(absPath, []byte(spec.content), spec.mode); err != nil {
			return err
		}
		if spec.execBit && runtime.GOOS != "windows" {
			return os.Chmod(absPath, spec.mode)
		}
		return nil
	}
	if spec.execBit && runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return os.Chmod(absPath, spec.mode)
	}
	return nil
}

func validateBootstrapWrappers(root string) []string {
	var issues []string
	for _, spec := range bootstrapWrapperSpecs() {
		absPath := filepath.Join(root, filepath.FromSlash(spec.relPath))
		info, err := os.Lstat(absPath)
		switch {
		case errors.Is(err, os.ErrNotExist):
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q is missing; run `ctxpm install`", spec.relPath))
			continue
		case err != nil:
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q could not be inspected: %v", spec.relPath, err))
			continue
		}
		if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q is not a regular file; run `ctxpm install`", spec.relPath))
			continue
		}
		data, err := os.ReadFile(absPath)
		if err != nil {
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q could not be read: %v", spec.relPath, err))
			continue
		}
		if string(data) != spec.content {
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q is out of date; run `ctxpm install`", spec.relPath))
		} else if spec.execBit && runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q is not executable; run `ctxpm install`", spec.relPath))
		}
		if ignoredEntrypoint(root, spec.relPath) {
			issues = append(issues, fmt.Sprintf("bootstrap wrapper %q is ignored by Git; inspect .gitignore and Git exclude rules so it can be committed", spec.relPath))
		}
	}
	return dedupe(issues)
}

func (a *App) bundledWrapperStatus() string {
	status := "up_to_date"
	for _, spec := range bootstrapWrapperSpecs() {
		absPath := filepath.Join(a.Root, filepath.FromSlash(spec.relPath))
		info, err := os.Lstat(absPath)
		if errors.Is(err, os.ErrNotExist) {
			return "missing"
		}
		if err != nil {
			return "unresolved"
		}
		if !info.Mode().IsRegular() {
			return "update_available"
		}
		data, err := os.ReadFile(absPath)
		if err != nil {
			return "unresolved"
		}
		if string(data) != spec.content {
			return "update_available"
		}
		if spec.execBit && runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return "update_available"
		}
	}
	return status
}
