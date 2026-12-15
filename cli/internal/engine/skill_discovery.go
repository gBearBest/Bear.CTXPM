package engine

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/source"
	"gopkg.in/yaml.v3"
)

// DiscoveredSkill describes a SKILL.md directory found inside a Git repository.
type DiscoveredSkill struct {
	Name            string
	DirName         string
	FrontmatterName string
	DirPath         string
	EntryFile       string
	BlobOID         string
}

func (a *App) discoverAndSelectGitSkill(ctx context.Context, detected *source.DetectionResult, input source.DetectionInput) (*source.DetectionResult, error) {
	cacheRepo, releaseCache, err := a.gitCacheRepository(ctx, detected.RepoURL, "")
	if err != nil {
		return nil, err
	}
	defer releaseCache()

	probe := manifest.Resource{
		Name: detected.RepoName,
		Type: "skill",
		Source: &manifest.Source{
			Type: "git",
			URL:  detected.RepoURL,
			Ref:  detected.RepoRef,
		},
	}
	commit, err := resolveGitCommit(ctx, cacheRepo, probe, "")
	if err != nil {
		return nil, err
	}

	skills, err := discoverGitSkills(ctx, cacheRepo, commit, detected.RepoName)
	if err != nil {
		return nil, err
	}
	selected, err := selectDiscoveredSkill(skills, detected.SkillSelector, strings.TrimSpace(input.RawURL))
	if err != nil {
		return nil, err
	}
	return source.BuildDiscoveredSkill(input, detected.RepoURL, detected.RepoRef, selected.DirPath, selected.EntryFile, selected.Name)
}

func discoverGitSkills(ctx context.Context, cacheRepo, commit, repoName string) ([]DiscoveredSkill, error) {
	listing, err := runGit(ctx, "-C", cacheRepo, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return nil, fmt.Errorf("list git repository skills: %w", err)
	}

	var candidates []DiscoveredSkill
	var blobOIDs []string
	seenBlob := map[string]bool{}
	for _, record := range strings.Split(listing, "\x00") {
		if record == "" {
			continue
		}
		metadata, entryPath, ok := strings.Cut(record, "\t")
		fields := strings.Fields(metadata)
		if !ok || len(fields) != 3 || fields[1] != "blob" {
			continue
		}
		if shouldSkipSkillDiscoveryPath(entryPath) {
			continue
		}
		entryFile := path.Base(entryPath)
		if !strings.EqualFold(entryFile, "SKILL.md") {
			continue
		}
		dirPath := path.Dir(entryPath)
		dirName := path.Base(dirPath)
		if dirPath == "." {
			dirName = strings.TrimSpace(repoName)
		}
		candidates = append(candidates, DiscoveredSkill{
			Name:      dirName,
			DirName:   dirName,
			DirPath:   dirPath,
			EntryFile: entryFile,
			BlobOID:   fields[2],
		})
		if !seenBlob[fields[2]] {
			seenBlob[fields[2]] = true
			blobOIDs = append(blobOIDs, fields[2])
		}
	}

	if len(candidates) == 0 {
		return nil, nil
	}

	if err := hydrateGitBlobs(ctx, cacheRepo, blobOIDs); err == nil {
		if contents, err := readGitBlobsBatch(ctx, cacheRepo, blobOIDs); err == nil {
			for i := range candidates {
				if content, ok := contents[candidates[i].BlobOID]; ok {
					if fmName := parseSkillFrontmatterName(content); fmName != "" {
						candidates[i].FrontmatterName = fmName
						candidates[i].Name = fmName
					}
				}
			}
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		ri, rj := skillDiscoveryRank(candidates[i].DirPath), skillDiscoveryRank(candidates[j].DirPath)
		if ri != rj {
			return ri < rj
		}
		return candidates[i].DirPath < candidates[j].DirPath
	})
	return candidates, nil
}

func shouldSkipSkillDiscoveryPath(entryPath string) bool {
	for _, seg := range strings.Split(entryPath, "/") {
		if seg == ".git" || seg == "node_modules" {
			return true
		}
	}
	return false
}

func skillDiscoveryRank(dirPath string) int {
	switch {
	case dirPath == ".":
		return 0
	case strings.HasPrefix(dirPath, "skills/") && strings.Count(dirPath, "/") == 1:
		return 1
	case strings.HasPrefix(dirPath, "skills/"):
		return 2
	case strings.HasPrefix(dirPath, "resources/skills/"):
		return 3
	default:
		return 4
	}
}

func parseSkillFrontmatterName(content string) string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return ""
	}
	rest := normalized[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return ""
	}
	frontmatter := rest[:end]
	var meta struct {
		Name string `yaml:"name"`
	}
	if err := yaml.Unmarshal([]byte(frontmatter), &meta); err != nil {
		return ""
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" || strings.ContainsAny(name, "/\\\r\n") || name == "." || name == ".." {
		return ""
	}
	return name
}

func selectDiscoveredSkill(skills []DiscoveredSkill, selector, repoLabel string) (DiscoveredSkill, error) {
	if repoLabel == "" {
		repoLabel = "repository"
	}
	if len(skills) == 0 {
		return DiscoveredSkill{}, fmt.Errorf("no SKILL.md found in %s; specify --source-path if the resource uses a custom entry file", repoLabel)
	}
	selector = strings.TrimSpace(selector)
	if selector == "" {
		if len(skills) == 1 {
			return skills[0], nil
		}
		return DiscoveredSkill{}, fmt.Errorf(
			"multiple skills found in %s:\n%s\nSpecify --skill <name> (or <owner/repo>@<name>) or --source-path <path>",
			repoLabel,
			formatDiscoveredSkills(skills),
		)
	}

	matchers := []func(DiscoveredSkill) bool{
		func(s DiscoveredSkill) bool {
			return s.Name == selector || s.FrontmatterName == selector || s.DirName == selector
		},
		func(s DiscoveredSkill) bool {
			return strings.EqualFold(s.Name, selector) ||
				(s.FrontmatterName != "" && strings.EqualFold(s.FrontmatterName, selector)) ||
				strings.EqualFold(s.DirName, selector)
		},
		func(s DiscoveredSkill) bool {
			trimmed := strings.Trim(selector, "/")
			return s.DirPath == trimmed || strings.EqualFold(s.DirPath, trimmed)
		},
	}

	for _, match := range matchers {
		var matched []DiscoveredSkill
		for _, s := range skills {
			if match(s) {
				matched = append(matched, s)
			}
		}
		if len(matched) == 1 {
			return matched[0], nil
		}
		if len(matched) > 1 {
			return DiscoveredSkill{}, fmt.Errorf(
				"skill %q matched multiple paths in %s:\n%s\nSpecify --source-path <path> to disambiguate",
				selector,
				repoLabel,
				formatDiscoveredSkills(matched),
			)
		}
	}

	return DiscoveredSkill{}, fmt.Errorf(
		"skill %q not found in %s; available skills:\n%s",
		selector,
		repoLabel,
		formatDiscoveredSkills(skills),
	)
}

func readGitBlobsBatch(ctx context.Context, cacheRepo string, blobOIDs []string) (map[string]string, error) {
	if len(blobOIDs) == 0 {
		return nil, nil
	}
	var stdinBuf strings.Builder
	for _, oid := range blobOIDs {
		stdinBuf.WriteString(oid)
		stdinBuf.WriteByte('\n')
	}
	cmd := exec.CommandContext(ctx, "git", "-C", cacheRepo, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(stdinBuf.String())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	results := make(map[string]string, len(blobOIDs))
	reader := bufio.NewReaderSize(stdout, 64*1024)
	var readErr error
	for _, oid := range blobOIDs {
		headerLine, err := reader.ReadString('\n')
		if err != nil {
			readErr = err
			break
		}
		fields := strings.Fields(headerLine)
		if len(fields) != 3 || fields[0] != oid || fields[1] != "blob" {
			readErr = fmt.Errorf("unexpected git cat-file header %q", strings.TrimSpace(headerLine))
			break
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 {
			readErr = fmt.Errorf("invalid git blob size %q", fields[2])
			break
		}
		buf := make([]byte, size)
		if _, err := io.ReadFull(reader, buf); err != nil {
			readErr = err
			break
		}
		trailing, err := reader.ReadByte()
		if err != nil || trailing != '\n' {
			readErr = fmt.Errorf("invalid git cat-file delimiter for %s", oid)
			break
		}
		results[oid] = string(buf)
	}
	if readErr != nil {
		_, _ = io.Copy(io.Discard, stdout)
		_ = cmd.Wait()
		return nil, readErr
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("git cat-file --batch failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return results, nil
}

func formatDiscoveredSkills(skills []DiscoveredSkill) string {
	lines := make([]string, 0, len(skills))
	for _, s := range skills {
		lines = append(lines, fmt.Sprintf("  - %s (%s)", s.Name, s.DirPath))
	}
	return strings.Join(lines, "\n")
}
