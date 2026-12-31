package engine

import (
	"context"
	"strings"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
)

type DoctorResult struct {
	OK                 bool                            `json:"ok"`
	Issues             []string                        `json:"issues,omitempty"`
	Entrypoint         *EntrypointDoctorResult         `json:"entrypoint,omitempty"`
	BootstrapWrapper   *BootstrapWrapperDoctorResult   `json:"bootstrap_wrapper,omitempty"`
	CompatibilityLinks *CompatibilityLinksDoctorResult `json:"compatibility_links,omitempty"`
	GitHooks           *HooksResult                    `json:"git_hooks,omitempty"`
}

func (r DoctorResult) Text() string {
	if r.OK {
		return "Doctor status: ok\n"
	}
	lines := []string{"Doctor status: failed"}
	for _, issue := range r.Issues {
		lines = append(lines, "- "+issue)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) Doctor(ctx context.Context) (*DoctorResult, error) {
	entrypoint, err := a.EntrypointDoctor()
	if err != nil {
		return nil, err
	}
	result := &DoctorResult{Entrypoint: entrypoint, OK: entrypoint.OK}
	result.Issues = append(result.Issues, entrypoint.Issues...)

	wrapperIssues := validateBootstrapWrappers(a.Root)
	result.BootstrapWrapper = &BootstrapWrapperDoctorResult{
		OK:     len(wrapperIssues) == 0,
		Issues: wrapperIssues,
	}
	if len(wrapperIssues) > 0 {
		result.OK = false
		result.Issues = append(result.Issues, wrapperIssues...)
	}

	m, _, err := manifest.Load(a.Root)
	if err != nil {
		return nil, err
	}
	linkIssues, err := inspectCtxpmCompatibilityLinks(a.Root, m, "")
	if err != nil {
		return nil, err
	}
	result.CompatibilityLinks = &CompatibilityLinksDoctorResult{
		OK:     len(linkIssues) == 0,
		Issues: linkIssues,
	}
	if len(linkIssues) > 0 {
		result.OK = false
		for _, issue := range linkIssues {
			result.Issues = append(result.Issues, formatCompatibilityLinkIssue(issue))
		}
	}

	// Git hooks are only applicable to projects inside a Git work tree.
	if _, err := runGit(ctx, "-C", a.Root, "rev-parse", "--is-inside-work-tree"); err == nil {
		hooks, err := a.HooksStatus(ctx)
		if err != nil {
			return nil, err
		}
		result.GitHooks = hooks
		if !hooks.Enabled {
			result.OK = false
			result.Issues = append(result.Issues, "Git hooks are not enabled; run `ctxpm install`")
		}
		if hooks.LastInstall != nil && (hooks.LastInstall.Status == "failed" || hooks.LastInstall.Status == "interrupted" || len(hooks.LastInstall.RestoredFiles) > 0) {
			result.OK = false
			result.Issues = append(result.Issues, formatHookInstallWarning(hooks.LastInstall))
		}
	}
	return result, nil
}
