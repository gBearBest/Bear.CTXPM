package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/gBearBest/Bear.CTXPM/cli/internal/engine"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/manifest"
	"github.com/gBearBest/Bear.CTXPM/cli/internal/source"
)

var version string

type commandError struct {
	message string
	code    int
}

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringListFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func (e *commandError) Error() string {
	return e.message
}

func failf(code int, format string, args ...any) error {
	return &commandError{
		message: fmt.Sprintf(format, args...),
		code:    code,
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		var cmdErr *commandError
		if errors.As(err, &cmdErr) {
			if cmdErr.message != "" {
				fmt.Fprintln(os.Stderr, cmdErr.message)
			}
			os.Exit(cmdErr.code)
		}
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printHelp(os.Stdout)
		return nil
	}
	if args[0] == "__self-update-helper" {
		return engine.RunSelfUpdateHelper(args[1:])
	}
	engine.CleanupStaleSelfUpdateHelpers()

	root, err := os.Getwd()
	if err != nil {
		return err
	}
	app := engine.New(root)

	switch args[0] {
	case "help", "--help", "-h":
		printHelp(os.Stdout)
		return nil
	case "version", "--version", "-v":
		return runVersion()
	case "manifest":
		return runManifest(app, args[1:])
	case "init":
		return runInit(app, args[1:])
	case "add":
		return runAdd(app, args[1:])
	case "list":
		return runList(app, args[1:])
	case "validate":
		return runValidate(app, args[1:])
	case "install":
		return runInstall(app, args[1:])
	case "doctor":
		return runDoctor(app, args[1:])
	case "hooks":
		return runHooks(app, args[1:])
	case "detect":
		return runDetect(app, args[1:])
	case "migrate":
		return runMigrate(app, args[1:])
	case "check-updates":
		return runCheckUpdates(app, args[1:])
	case "update":
		return runUpdate(app, args[1:])
	case "remove":
		return runRemove(app, args[1:])
	case "__hook-notice":
		if notice := app.HookNotice(); notice != "" {
			fmt.Fprintln(os.Stderr, notice)
		}
		return nil
	case "__hook-install":
		return runHookInstall(app, args[1:])
	case "memory":
		return runMemory(app, args[1:])
	default:
		return failf(2, "unknown command %q", args[0])
	}
}

func runInit(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agent := fs.String("agent", "", "Agent profile to enroll (defaults to all recognized agents)")
	projectName := fs.String("project-name", "", "Override project name")
	force := fs.Bool("force", false, "Overwrite missing managed files when manifest already exists")
	dryRun := fs.Bool("dry-run", false, "Report changes without writing files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var progress func(engine.ProgressEvent)
	if !*dryRun {
		progress = func(ev engine.ProgressEvent) {
			writeProgressLine(os.Stderr, ev)
		}
	}

	result, err := app.Init(engine.InitOptions{
		Agent:          *agent,
		ProjectName:    *projectName,
		CurrentVersion: cliVersion(),
		Force:          *force,
		DryRun:         *dryRun,
		Progress:       progress,
	})
	if err != nil {
		return err
	}
	fmt.Print(result.Text())
	return nil
}

func runAdd(app *engine.App, args []string) error {
	args = reorderArgs(args, map[string]bool{
		"--type":        true,
		"--name":        true,
		"--skill":       true,
		"--layout":      true,
		"--source-type": true,
		"--source-path": true,
		"--target-path": true,
		"--ref":         true,
		"--entry":       true,
		"--file":        true,
	})
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	resourceType := fs.String("type", "", "Resource type: "+resourceTypeUsage())
	name := fs.String("name", "", "Override resource name")
	skill := fs.String("skill", "", "Skill name to select when discovering skills in a git repository")
	layout := fs.String("layout", "", "Resource layout: file|dir")
	sourceType := fs.String("source-type", "", "Source type: git|url|archive")
	sourcePath := fs.String("source-path", "", "Path inside a git repository when it cannot be inferred from the URL")
	targetPath := fs.String("target-path", "", "Override canonical install path")
	ref := fs.String("ref", "", "Override git ref")
	entry := fs.String("entry", "", "Entry filename relative to the resource root")
	var files stringListFlag
	fs.Var(&files, "file", "Relative file path for multi-file URL resources; repeat to add more files")
	normalizeURL := fs.Bool("normalize-url", false, "Rewrite local ~/.ssh/config host aliases to their resolved canonical HostName")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	dryRun := fs.Bool("dry-run", false, "Resolve and report without changing files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return failf(2, "usage: ctxpm add <source-url|owner/repo[@skill]> [--type <type>] [options]")
	}
	resolvedType := strings.TrimSpace(*resourceType)
	if resolvedType == "" {
		if strings.TrimSpace(*skill) != "" {
			resolvedType = "skill"
		} else if sh, ok := source.ParseGitHubShorthand(fs.Arg(0)); ok && sh.Skill != "" {
			resolvedType = "skill"
		}
	}
	if resolvedType == "" {
		return failf(2, "--type is required")
	}

	var progress func(engine.ProgressEvent)
	if !*dryRun {
		progress = func(ev engine.ProgressEvent) {
			writeProgressLine(os.Stderr, ev)
		}
	}

	result, err := app.Add(context.Background(), engine.AddOptions{
		SourceURL:    fs.Arg(0),
		Type:         resolvedType,
		Name:         *name,
		Skill:        *skill,
		Layout:       *layout,
		SourceType:   *sourceType,
		SourcePath:   *sourcePath,
		TargetPath:   *targetPath,
		Ref:          *ref,
		Entry:        *entry,
		Files:        append([]string(nil), files...),
		NormalizeURL: *normalizeURL,
		DryRun:       *dryRun,
		Progress:     progress,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runList(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	resourceType := fs.String("type", "", "Filter by resource type")
	kind := fs.String("kind", "", "Filter by kind: dependency|package")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	result, err := app.List(engine.ListOptions{
		Type: *resourceType,
		Kind: *kind,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runValidate(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	result, err := app.Validate()
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runInstall(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	resourceType := fs.String("type", "", "Only install resources of this type")
	only := fs.String("only", "", "Only install or repair a single resource by name")
	force := fs.Bool("force", false, "Reinstall dependencies even when their local state is current")
	dryRun := fs.Bool("dry-run", false, "Report the work without writing files")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var progress func(engine.ProgressEvent)
	if !*dryRun {
		progress = func(ev engine.ProgressEvent) {
			writeProgressLine(os.Stderr, ev)
		}
	}

	fromGitHook := os.Getenv(engine.CtxpmGitHookEnv) == "1"
	result, err := app.Install(context.Background(), engine.InstallOptions{
		Type:                *resourceType,
		Only:                *only,
		Force:               *force,
		DryRun:              *dryRun,
		CurrentVersion:      cliVersion(),
		BundledCtxpmRelease: os.Getenv(engine.CtxpmReleaseSyncEnv) == "1",
		AllowReexec:         true,
		ReexecArgs:          append([]string(nil), args...),
		FromGitHook:         fromGitHook,
		Progress:            progress,
	})
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return &commandError{code: exitErr.ExitCode()}
		}
		return err
	}
	if result.Reexeced {
		return nil
	}
	if fromGitHook && result.Status == "skipped" {
		for _, warning := range result.Warnings {
			fmt.Fprintln(os.Stderr, warning)
		}
		return nil
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runHookInstall(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("__hook-install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	hookName := fs.String("hook", "hook", "Git hook name that triggered the install")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return app.RunHookInstall(context.Background(), engine.HookInstallOptions{
		Hook:           *hookName,
		CurrentVersion: cliVersion(),
		LogToFile:      true,
	})
}

func runHooks(app *engine.App, args []string) error {
	if len(args) == 0 {
		return failf(2, "usage: ctxpm hooks <status|diff|apply|discard> [options]")
	}
	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("hooks status", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		jsonOutput := fs.Bool("json", false, "Emit JSON output")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		result, err := app.HooksStatus(context.Background())
		if err != nil {
			return err
		}
		return printMaybeJSON(result, *jsonOutput)
	case "diff":
		return runHooksDiff(app, args[1:], os.Stdout)
	case "apply":
		return runHooksApply(app, args[1:], os.Stdin, os.Stderr)
	case "discard":
		fs := flag.NewFlagSet("hooks discard", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		jsonOutput := fs.Bool("json", false, "Emit JSON output")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		result, err := app.DiscardHookPendingChanges(context.Background())
		if err != nil {
			return err
		}
		return printMaybeJSON(result, *jsonOutput)
	default:
		return failf(2, "unknown hooks command %q", args[0])
	}
}

func runHooksDiff(app *engine.App, args []string, out io.Writer) error {
	args = reorderArgs(args, map[string]bool{
		"--file": true,
	})
	fs := flag.NewFlagSet("hooks diff", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var files stringListFlag
	fs.Var(&files, "file", "Specific pending file path to diff; repeat to select multiple files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	selected := append([]string(nil), append([]string(files), fs.Args()...)...)
	diffText, err := app.HookPendingDiff(context.Background(), selected)
	if err != nil {
		return err
	}
	if diffText == "" {
		_, _ = fmt.Fprint(out, (engine.HookApplyResult{Status: "no_pending_changes"}).Text())
		return nil
	}
	_, _ = fmt.Fprint(out, diffText)
	return nil
}

func runHooksApply(app *engine.App, args []string, in io.Reader, promptOut io.Writer) error {
	args = reorderArgs(args, map[string]bool{
		"--file": true,
	})
	fs := flag.NewFlagSet("hooks apply", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	yes := fs.Bool("yes", false, "Apply pending changes without interactive confirmation")
	force := fs.Bool("force", false, "Apply pending changes even if HEAD or local files diverged")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	var files stringListFlag
	fs.Var(&files, "file", "Specific pending file path to apply; repeat to select multiple files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	selected := append([]string(nil), append([]string(files), fs.Args()...)...)

	if *yes || *jsonOutput {
		result, err := app.ApplyHookPendingChanges(context.Background(), engine.HookApplyOptions{
			Files: selected,
			Force: *force,
		})
		if err != nil {
			return err
		}
		return printMaybeJSON(result, *jsonOutput)
	}

	pending, err := app.HookPendingChanges()
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		fmt.Print((engine.HookApplyResult{Status: "no_pending_changes"}).Text())
		return nil
	}

	if len(selected) > 0 {
		want := map[string]bool{}
		for _, f := range selected {
			want[filepath.ToSlash(strings.TrimSpace(f))] = true
		}
		filtered := make([]engine.HookPendingFile, 0, len(selected))
		for _, item := range pending {
			if want[item.Path] {
				filtered = append(filtered, item)
			}
		}
		if len(filtered) != len(want) {
			// Delegate to engine to return the exact missing-file error.
			_, err := app.ApplyHookPendingChanges(context.Background(), engine.HookApplyOptions{
				Files: selected,
				Force: *force,
			})
			return err
		}
		pending = filtered
	}

	pendingPaths := make([]string, 0, len(pending))
	fmt.Fprintf(promptOut, "Pending workspace file changes from background git hook (%d):\n", len(pending))
	for i, item := range pending {
		pendingPaths = append(pendingPaths, item.Path)
		if item.IsSymlink && item.SymlinkTarget != "" {
			fmt.Fprintf(promptOut, "  [%d] %-8s %s -> %s\n", i+1, item.Action, item.Path, item.SymlinkTarget)
		} else {
			fmt.Fprintf(promptOut, "  [%d] %-8s %s\n", i+1, item.Action, item.Path)
		}
	}

	reader := bufio.NewReader(in)
	for {
		fmt.Fprint(promptOut, "Apply these changes to the git workspace? [a]ll / [s]elect / [v]iew diff / [d]iscard / [N]o: ")
		answer, _ := reader.ReadString('\n')
		choice := strings.ToLower(strings.TrimSpace(answer))

		switch choice {
		case "v", "view", "diff":
			diffText, err := app.HookPendingDiff(context.Background(), pendingPaths)
			if err != nil {
				return err
			}
			if diffText != "" {
				fmt.Fprint(promptOut, diffText)
			}
			continue
		case "a", "all", "y", "yes":
			result, err := app.ApplyHookPendingChanges(context.Background(), engine.HookApplyOptions{
				Files: pendingPaths,
				Force: *force,
			})
			if err != nil {
				return err
			}
			fmt.Print(result.Text())
			return nil
		case "s", "select":
			chosen := []string{}
			for _, item := range pending {
				fmt.Fprintf(promptOut, "Apply %s %s? [y/N]: ", item.Action, item.Path)
				line, _ := reader.ReadString('\n')
				if resp := strings.ToLower(strings.TrimSpace(line)); resp == "y" || resp == "yes" {
					chosen = append(chosen, item.Path)
				}
			}
			if len(chosen) == 0 {
				fmt.Fprintln(promptOut, "No files selected; pending changes left untouched.")
				return nil
			}
			result, err := app.ApplyHookPendingChanges(context.Background(), engine.HookApplyOptions{
				Files: chosen,
				Force: *force,
			})
			if err != nil {
				return err
			}
			fmt.Print(result.Text())
			return nil
		case "d", "discard":
			result, err := app.DiscardHookPendingChanges(context.Background())
			if err != nil {
				return err
			}
			fmt.Print(result.Text())
			return nil
		default:
			fmt.Fprintln(promptOut, "Canceled; pending changes left untouched.")
			return nil
		}
	}
}

func runDoctor(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := app.Doctor(context.Background())
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runDetect(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("detect", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agent := fs.String("agent", "", "Current agent profile to check enrollment (e.g. claude-code, kiro, codex)")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	result, err := app.Detect(engine.DetectOptions{Agent: *agent})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runMigrate(app *engine.App, args []string) error {
	args = reorderArgs(args, map[string]bool{
		"--path": true,
	})
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	all := fs.Bool("all", false, "Migrate every detected candidate")
	dryRun := fs.Bool("dry-run", false, "Report the work without writing files")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	var paths stringListFlag
	fs.Var(&paths, "path", "Original path or resource name of a detected candidate; repeat to migrate multiple resources")
	if err := fs.Parse(args); err != nil {
		return err
	}

	result, err := app.Migrate(engine.MigrateOptions{
		Paths:  append([]string(nil), append([]string(paths), fs.Args()...)...),
		All:    *all,
		DryRun: *dryRun,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runCheckUpdates(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("check-updates", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	force := fs.Bool("force", false, "Ignore the configured interval and check now")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	result, err := app.CheckUpdates(context.Background(), engine.CheckUpdatesOptions{
		Force:          *force,
		CurrentVersion: cliVersion(),
		Progress: func(ev engine.ProgressEvent) {
			writeProgressLine(os.Stderr, ev)
		},
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runUpdate(app *engine.App, args []string) error {
	args = reorderArgs(args, map[string]bool{})
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	all := fs.Bool("all", false, "Update every dependency with an available update")
	refresh := fs.Bool("refresh", false, "Discover current upstream versions instead of reusing a recent check")
	dryRun := fs.Bool("dry-run", false, "Resolve and report without changing files")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var progress func(engine.ProgressEvent)
	if !*dryRun {
		progress = func(ev engine.ProgressEvent) {
			writeProgressLine(os.Stderr, ev)
		}
	}

	result, err := app.Update(context.Background(), engine.UpdateOptions{
		Names:          fs.Args(),
		All:            *all,
		Refresh:        *refresh,
		CurrentVersion: cliVersion(),
		DryRun:         *dryRun,
		Progress:       progress,
	})
	if err != nil {
		if result != nil {
			if printErr := printMaybeJSON(result, *jsonOutput); printErr != nil {
				return printErr
			}
		}
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runRemove(app *engine.App, args []string) error {
	args = reorderArgs(args, map[string]bool{})
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	deleteFiles := fs.Bool("delete-files", false, "Delete canonical .ctxpm resource files and compatibility symlinks")
	keepFiles := fs.Bool("keep-files", false, "Leave canonical .ctxpm resource files on disk")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return failf(2, "usage: ctxpm remove <name> [--delete-files|--keep-files]")
	}
	if *deleteFiles && *keepFiles {
		return failf(2, "--delete-files and --keep-files are mutually exclusive")
	}

	result, err := app.Remove(engine.RemoveOptions{
		Name:        fs.Arg(0),
		DeleteFiles: *deleteFiles,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runMemory(app *engine.App, args []string) error {
	if len(args) == 0 {
		return failf(2, "usage: ctxpm memory <capture|search|suggest|prune> [options]")
	}
	switch args[0] {
	case "capture":
		return runMemoryCapture(app, args[1:])
	case "search":
		return runMemorySearch(app, args[1:])
	case "suggest":
		return runMemorySuggest(app, args[1:])
	case "prune":
		return runMemoryPrune(app, args[1:])
	default:
		return failf(2, "unknown memory command %q", args[0])
	}
}

func runMemoryCapture(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("memory capture", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	topic := fs.String("topic", "", "Optional memory topic")
	summary := fs.String("summary", "", "Memory summary content")
	resource := fs.String("resource", "", "Target writable memory resource")
	title := fs.String("title", "", "Optional entry title override")
	write := fs.Bool("write", false, "Persist the generated memory entry")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := app.MemoryCapture(engine.MemoryCaptureOptions{
		Topic:    *topic,
		Summary:  *summary,
		Resource: *resource,
		Title:    *title,
		Write:    *write,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runMemorySearch(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("memory search", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	query := fs.String("query", "", "Free-text query")
	resource := fs.String("resource", "", "Filter by memory resource name")
	title := fs.String("title", "", "Filter by document title")
	tag := fs.String("tag", "", "Filter by tag")
	path := fs.String("path", "", "Filter by relative file path")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := app.MemorySearch(engine.MemorySearchOptions{
		Query:    *query,
		Resource: *resource,
		Title:    *title,
		Tag:      *tag,
		Path:     *path,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runMemorySuggest(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("memory suggest", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	topic := fs.String("topic", "", "Optional memory topic")
	summary := fs.String("summary", "", "Task summary to evaluate")
	resource := fs.String("resource", "", "Preferred writable memory resource")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := app.MemorySuggest(engine.MemorySuggestOptions{
		Topic:    *topic,
		Summary:  *summary,
		Resource: *resource,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func runMemoryPrune(app *engine.App, args []string) error {
	fs := flag.NewFlagSet("memory prune", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	resource := fs.String("resource", "", "Filter by memory resource name")
	archive := fs.Bool("archive", false, "Archive duplicate and empty files in package memories")
	jsonOutput := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := app.MemoryPrune(engine.MemoryPruneOptions{
		Resource: *resource,
		Archive:  *archive,
	})
	if err != nil {
		return err
	}
	return printMaybeJSON(result, *jsonOutput)
}

func printMaybeJSON(value any, jsonOutput bool) error {
	if jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}

	type textRenderer interface {
		Text() string
	}
	if renderer, ok := value.(textRenderer); ok {
		fmt.Print(renderer.Text())
		return nil
	}

	return failf(2, "result does not support text rendering")
}

func writeProgressLine(w io.Writer, ev engine.ProgressEvent) {
	switch ev.Phase {
	case engine.ProgressResolve:
		fmt.Fprintf(w, "resolving %s...\n", ev.Name)
	case engine.ProgressStart:
		fmt.Fprintf(w, "installing %s...\n", ev.Name)
	case engine.ProgressDone:
		if ev.Err != nil {
			fmt.Fprintf(w, "✗ %s failed: %v\n", ev.Name, ev.Err)
			return
		}
		if ev.Version != "" {
			fmt.Fprintf(w, "✓ %s [%s] version=%s\n", ev.Name, ev.Status, ev.Version)
		} else {
			fmt.Fprintf(w, "✓ %s [%s]\n", ev.Name, ev.Status)
		}
	}
}

func printHelp(w *os.File) {
	lines := []string{
		"ctxpm - Bear.CTXPM reference CLI",
		"",
		"Usage:",
		"  ctxpm <command> [options]",
		"",
		"Commands:",
		"  version        Print CLI version information",
		"  init           Initialize the current project as a Bear.CTXPM project",
		"  add            Add and install an external AI resource from a URL",
		"  detect         Detect unmanaged AI resources that may need migration",
		"  migrate        Migrate detected AI resources into ctxpm-managed roots",
		"  install        Install dependencies and repair compatibility links",
		"  doctor         Diagnose managed entrypoints and Git dependency hooks",
		"  hooks          Inspect, apply, or discard pending background Git hook changes",
		"  list           List dependencies and packages",
		"  memory         Search, suggest, capture, or prune project memories",
		"  manifest       Inspect schema capabilities or explicitly migrate configuration",
		"  validate       Validate ctxpm.yaml and local paths",
		"  check-updates  Check dependency updates, including the ctxpm release unit",
		"  update         Update dependencies, including the ctxpm release unit",
		"  remove         Remove a dependency or package",
		"",
		"Examples:",
		"  ctxpm --version",
		"  ctxpm manifest capabilities --json",
		"  ctxpm manifest migrate --to 2.0 --dry-run",
		"  ctxpm init --agent codex",
		"  ctxpm add vercel-labs/agent-skills@web-design-guidelines",
		"  ctxpm add vercel-labs/agent-skills --skill web-design-guidelines",
		"  ctxpm add https://github.com/example/ai/tree/main/skills/reviewer --type skill",
		"  ctxpm add https://gitlab.company.com/team/ai-resources.git --type rule --source-path rules/security",
		"  ctxpm doctor",
		"  ctxpm memory search --query billing",
		"  ctxpm install",
		"  ctxpm update --all",
		"  ctxpm update ctxpm",
	}
	fmt.Fprintln(w, strings.Join(lines, "\n"))
}

func resourceTypeUsage() string {
	return strings.Join(manifest.SupportedTypes(), "|")
}

func runManifest(app *engine.App, args []string) error {
	if len(args) == 0 {
		return failf(2, "usage: ctxpm manifest capabilities|migrate")
	}
	switch args[0] {
	case "capabilities":
		fs := flag.NewFlagSet("manifest capabilities", flag.ContinueOnError)
		fs.Bool("json", false, "Emit JSON output")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return failf(2, "unexpected capabilities arguments")
		}
		return json.NewEncoder(os.Stdout).Encode(engine.ManifestCapabilities{Version: cliVersion(), Schemas: []string{manifest.CurrentManifestVersion, manifest.GroupedManifestVersion}})
	case "migrate":
		fs := flag.NewFlagSet("manifest migrate", flag.ContinueOnError)
		target := fs.String("to", manifest.GroupedManifestVersion, "Target manifest schema")
		dryRun := fs.Bool("dry-run", false, "Preview without writing project files")
		jsonOutput := fs.Bool("json", false, "Emit JSON output")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return failf(2, "unexpected migration arguments")
		}
		result, err := app.MigrateManifest(context.Background(), engine.ManifestMigrationOptions{To: *target, DryRun: *dryRun})
		if err != nil {
			return err
		}
		return printMaybeJSON(result, *jsonOutput)
	default:
		return failf(2, "unknown manifest command %q", args[0])
	}
}

func runVersion() error {
	fmt.Println(cliVersion())
	return nil
}

func cliVersion() string {
	ver := strings.TrimSpace(version)
	info, ok := debug.ReadBuildInfo()
	if ver == "" {
		if !ok {
			return "unknown"
		}
		ver = strings.TrimSpace(info.Main.Version)
		if ver == "" {
			ver = "devel"
		}
	}
	if !ok {
		return ver
	}
	revision := buildInfoSetting(info.Settings, "vcs.revision")
	if revision == "" {
		return ver
	}
	short := revision
	if len(short) > 12 {
		short = short[:12]
	}
	if buildInfoSetting(info.Settings, "vcs.modified") == "true" {
		return fmt.Sprintf("%s+%s-dirty", ver, short)
	}
	return fmt.Sprintf("%s+%s", ver, short)
}

func buildInfoSetting(settings []debug.BuildSetting, key string) string {
	for _, setting := range settings {
		if setting.Key == key {
			return setting.Value
		}
	}
	return ""
}

func reorderArgs(args []string, valueFlags map[string]bool) []string {
	flags := []string{}
	positionals := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") {
			flags = append(flags, arg)
			if strings.Contains(arg, "=") {
				continue
			}
			if valueFlags[arg] && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	return append(flags, positionals...)
}

func repoRootName(path string) string {
	return filepath.Base(path)
}
