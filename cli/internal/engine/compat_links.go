package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

type CompatibilityLinkIssue struct {
	Path     string `json:"path"`
	Target   string `json:"target"`
	Expected string `json:"expected,omitempty"`
	Reason   string `json:"reason"`
}

type CompatibilityLinksDoctorResult struct {
	OK     bool                     `json:"ok"`
	Issues []CompatibilityLinkIssue `json:"issues,omitempty"`
}

func managedDiscoveryDirs(agents []string, filterType string) []string {
	dirs := []string{}
	for _, agent := range manifest.EffectiveAgents(agents) {
		prefix := manifest.AgentCompatibilityPrefix(agent)
		if prefix == "" {
			continue
		}
		for _, resType := range manifest.SupportedTypes() {
			if filterType != "" && resType != filterType {
				continue
			}
			dirs = append(dirs, filepath.ToSlash(filepath.Join(prefix, manifest.TypeDir(resType))))
		}
	}
	sort.Strings(dirs)
	return dedupe(dirs)
}

func declaredCompatibilityTargets(root string, m *manifest.Manifest) map[string]string {
	targets := map[string]string{}
	if m == nil {
		return targets
	}
	for _, res := range append(append([]manifest.Resource(nil), m.Dependencies...), m.Packages...) {
		targetAbs := filepath.Clean(filepath.Join(root, filepath.FromSlash(res.Path)))
		for _, compat := range manifest.DerivedCompatibilityPaths(m.Agents, res) {
			targets[compat] = targetAbs
		}
	}
	return targets
}

func resolveCtxpmLinkTarget(root, linkAbs, rawTarget string) (string, bool) {
	var targetAbs string
	if filepath.IsAbs(rawTarget) {
		targetAbs = filepath.Clean(rawTarget)
	} else {
		targetAbs = filepath.Clean(filepath.Join(filepath.Dir(linkAbs), rawTarget))
	}
	ctxpmRoot := filepath.Clean(filepath.Join(root, ".ctxpm"))
	rel, err := filepath.Rel(ctxpmRoot, targetAbs)
	inside := err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	return targetAbs, inside
}

func inspectCtxpmCompatibilityLinks(root string, m *manifest.Manifest, filterType string) ([]CompatibilityLinkIssue, error) {
	if m == nil {
		return nil, nil
	}
	declared := declaredCompatibilityTargets(root, m)
	issues := []CompatibilityLinkIssue{}
	for _, relDir := range managedDiscoveryDirs(m.Agents, filterType) {
		absDir := filepath.Join(root, filepath.FromSlash(relDir))
		entries, err := os.ReadDir(absDir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			linkRel := filepath.ToSlash(filepath.Join(relDir, entry.Name()))
			linkAbs := filepath.Join(root, filepath.FromSlash(linkRel))
			info, err := os.Lstat(linkAbs)
			if err != nil {
				return nil, err
			}
			if info.Mode()&os.ModeSymlink == 0 {
				continue
			}
			rawTarget, err := os.Readlink(linkAbs)
			if err != nil {
				return nil, err
			}
			targetAbs, inside := resolveCtxpmLinkTarget(root, linkAbs, rawTarget)
			if !inside {
				continue
			}
			_, statErr := os.Stat(linkAbs)
			dangling := errors.Is(statErr, os.ErrNotExist)

			expectedAbs, isDeclared := declared[linkRel]
			switch {
			case !isDeclared:
				reason := "orphaned"
				if dangling {
					reason = "dangling_orphaned"
				}
				issues = append(issues, CompatibilityLinkIssue{
					Path:   linkRel,
					Target: filepath.ToSlash(rawTarget),
					Reason: reason,
				})
			case targetAbs != expectedAbs:
				expectedRel, _ := filepath.Rel(filepath.Dir(linkAbs), expectedAbs)
				issues = append(issues, CompatibilityLinkIssue{
					Path:     linkRel,
					Target:   filepath.ToSlash(rawTarget),
					Expected: filepath.ToSlash(expectedRel),
					Reason:   "stale_target",
				})
			case dangling:
				issues = append(issues, CompatibilityLinkIssue{
					Path:   linkRel,
					Target: filepath.ToSlash(rawTarget),
					Reason: "dangling",
				})
			}
		}
	}
	sort.Slice(issues, func(i, j int) bool {
		return issues[i].Path < issues[j].Path
	})
	return issues, nil
}

func formatCompatibilityLinkIssue(issue CompatibilityLinkIssue) string {
	switch issue.Reason {
	case "dangling_orphaned":
		return fmt.Sprintf("dangling orphaned compatibility link %q -> %q (not declared in ctxpm.yaml); run `ctxpm install` to clean it up", issue.Path, issue.Target)
	case "orphaned":
		return fmt.Sprintf("orphaned compatibility link %q -> %q (not declared in ctxpm.yaml); run `ctxpm install` to clean it up", issue.Path, issue.Target)
	case "dangling":
		return fmt.Sprintf("dangling compatibility link %q -> %q (target does not exist); run `ctxpm install` to restore it", issue.Path, issue.Target)
	case "stale_target":
		return fmt.Sprintf("stale compatibility link %q -> %q (expected %q); run `ctxpm install` to repair it", issue.Path, issue.Target, issue.Expected)
	default:
		return fmt.Sprintf("compatibility link issue %q -> %q; run `ctxpm install`", issue.Path, issue.Target)
	}
}

func pruneStaleCtxpmLinks(root string, m *manifest.Manifest, filterType string, dryRun bool, skippedDeclared map[string]bool) ([]string, error) {
	issues, err := inspectCtxpmCompatibilityLinks(root, m, filterType)
	if err != nil {
		return nil, err
	}
	pruned := []string{}
	for _, issue := range issues {
		shouldPrune := issue.Reason == "orphaned" ||
			issue.Reason == "dangling_orphaned" ||
			(!dryRun && issue.Reason == "dangling" && !skippedDeclared[issue.Path])
		if !shouldPrune {
			continue
		}
		if !dryRun {
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(issue.Path))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		pruned = append(pruned, issue.Path)
	}
	return pruned, nil
}

func isInsideGitWorkTree(root string) bool {
	_, err := runGit(context.Background(), "-C", root, "rev-parse", "--is-inside-work-tree")
	return err == nil
}

func canAutoCreateCompatLink(root, compat string, inGitRepo bool) bool {
	if !inGitRepo {
		return true
	}
	if _, err := runGit(context.Background(), "-C", root, "ls-files", "--error-unmatch", "--", compat); err == nil {
		return false
	}
	out, err := runGit(context.Background(), "-C", root, "check-ignore", "--", compat)
	return err == nil && strings.TrimSpace(out) != ""
}

func tryAutoCreateCompatLink(root, compat, canonicalPath string) bool {
	linkAbs := filepath.Join(root, filepath.FromSlash(compat))
	targetAbs := filepath.Join(root, filepath.FromSlash(canonicalPath))
	if _, err := os.Lstat(linkAbs); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	relTarget, err := filepath.Rel(filepath.Dir(linkAbs), targetAbs)
	if err != nil {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(linkAbs), 0o755); err != nil {
		return false
	}
	if err := os.Symlink(relTarget, linkAbs); err != nil {
		if errors.Is(err, os.ErrExist) {
			current, readErr := os.Readlink(linkAbs)
			return readErr == nil && filepath.ToSlash(current) == filepath.ToSlash(relTarget)
		}
		return false
	}
	return true
}
