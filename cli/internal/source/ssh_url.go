package source

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// SSHGitURL represents a parsed SCP-style or ssh:// Git remote URL.
type SSHGitURL struct {
	Raw      string
	User     string
	Host     string
	Port     string
	RepoPath string
	IsSCP    bool
}

// WithHost returns the SSH Git URL rewritten to use host while preserving
// user, port, path, and URL style.
func (u SSHGitURL) WithHost(host string) string {
	if u.IsSCP {
		if u.User != "" {
			return fmt.Sprintf("%s@%s:%s", u.User, host, u.RepoPath)
		}
		return fmt.Sprintf("%s:%s", host, u.RepoPath)
	}
	hostPart := host
	if u.Port != "" {
		hostPart = net.JoinHostPort(host, u.Port)
	}
	if u.User != "" {
		return fmt.Sprintf("ssh://%s@%s/%s", u.User, hostPart, u.RepoPath)
	}
	return fmt.Sprintf("ssh://%s/%s", hostPart, u.RepoPath)
}

// SSHURLPortability describes whether an SSH Git URL uses a host alias that may
// fail on other machines.
type SSHURLPortability struct {
	IsSSH            bool
	NonPortable      bool
	Host             string
	ResolvedHostName string
	SuggestedHTTPS   string
	SuggestedSSH     string
	NormalizedSSHURL string
	Warning          string
}

var standardPublicGitHosts = map[string]bool{
	"github.com":        true,
	"gitlab.com":        true,
	"bitbucket.org":     true,
	"ssh.dev.azure.com": true,
	"codeberg.org":      true,
	"git.sr.ht":         true,
}

// SSHConfigHostName resolves the effective HostName for a host using local SSH
// configuration. It is replaceable in tests to avoid reading ~/.ssh/config.
var SSHConfigHostName = resolveSSHConfigHostName

// ParseSSHGitURL parses SCP-style (git@host:org/repo.git) and ssh:// Git URLs.
func ParseSSHGitURL(rawURL string) (SSHGitURL, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return SSHGitURL{}, false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "ssh://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return SSHGitURL{}, false
		}
		host := parsed.Hostname()
		if host == "" {
			return SSHGitURL{}, false
		}
		repoPath := strings.TrimPrefix(parsed.Path, "/")
		if repoPath == "" {
			return SSHGitURL{}, false
		}
		user := ""
		if parsed.User != nil {
			user = parsed.User.Username()
		}
		return SSHGitURL{
			Raw:      trimmed,
			User:     user,
			Host:     host,
			Port:     parsed.Port(),
			RepoPath: repoPath,
			IsSCP:    false,
		}, true
	}
	if strings.Contains(trimmed, "://") {
		return SSHGitURL{}, false
	}
	colon := strings.Index(trimmed, ":")
	if colon <= 0 {
		return SSHGitURL{}, false
	}
	left := trimmed[:colon]
	repoPath := strings.TrimPrefix(trimmed[colon+1:], "/")
	if repoPath == "" || strings.ContainsAny(left, `/\`) {
		return SSHGitURL{}, false
	}
	at := strings.Index(left, "@")
	if at <= 0 || at >= len(left)-1 {
		return SSHGitURL{}, false
	}
	user := left[:at]
	host := left[at+1:]
	return SSHGitURL{
		Raw:      trimmed,
		User:     user,
		Host:     host,
		RepoPath: repoPath,
		IsSCP:    true,
	}, true
}

// CheckSSHURLPortability inspects an SSH Git URL for machine-local ~/.ssh/config
// host aliases and returns canonical URL suggestions when one is detected.
func CheckSSHURLPortability(ctx context.Context, rawURL string) SSHURLPortability {
	parsed, ok := ParseSSHGitURL(rawURL)
	if !ok {
		return SSHURLPortability{}
	}
	if standardPublicGitHosts[strings.ToLower(parsed.Host)] {
		return SSHURLPortability{
			IsSSH: true,
			Host:  parsed.Host,
		}
	}

	noDot := !strings.Contains(parsed.Host, ".") &&
		!strings.EqualFold(parsed.Host, "localhost") &&
		net.ParseIP(parsed.Host) == nil

	resolved := strings.TrimSpace(SSHConfigHostName(ctx, parsed.Host))
	lowerHost := strings.ToLower(parsed.Host)
	lowerResolved := strings.ToLower(resolved)
	resolvedDiffers := resolved != "" &&
		lowerResolved != lowerHost &&
		strings.Contains(resolved, ".") &&
		!strings.HasSuffix(lowerResolved, "."+lowerHost)

	if !noDot && !resolvedDiffers {
		return SSHURLPortability{
			IsSSH: true,
			Host:  parsed.Host,
		}
	}

	result := SSHURLPortability{
		IsSSH:       true,
		NonPortable: true,
		Host:        parsed.Host,
	}
	if resolvedDiffers {
		result.ResolvedHostName = resolved
		result.SuggestedHTTPS = fmt.Sprintf("https://%s/%s", resolved, parsed.RepoPath)
		result.NormalizedSSHURL = parsed.WithHost(resolved)
		result.SuggestedSSH = result.NormalizedSSHURL
		result.Warning = fmt.Sprintf(
			"SSH URL %q uses non-portable host alias %q (resolves to %q via ~/.ssh/config); prefer canonical HTTPS (%s) or canonical SSH (%s)",
			parsed.Raw, parsed.Host, resolved, result.SuggestedHTTPS, result.SuggestedSSH,
		)
		return result
	}

	result.SuggestedHTTPS = fmt.Sprintf("https://<hostname>/%s", parsed.RepoPath)
	result.SuggestedSSH = parsed.WithHost("<hostname>")
	result.Warning = fmt.Sprintf(
		"SSH URL %q uses non-portable host alias %q (no domain name); prefer canonical HTTPS (%s) or canonical SSH (%s)",
		parsed.Raw, parsed.Host, result.SuggestedHTTPS, result.SuggestedSSH,
	)
	return result
}

func resolveSSHConfigHostName(ctx context.Context, host string) string {
	if strings.TrimSpace(host) == "" {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(lookupCtx, "ssh", "-G", host)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, val, ok := strings.Cut(line, " ")
		if ok && strings.EqualFold(key, "hostname") {
			return strings.TrimSpace(val)
		}
	}
	return ""
}
