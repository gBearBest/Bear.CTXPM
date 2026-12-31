# ctxpm CLI Reference

This file documents every `ctxpm` command and flag for AI agents that cannot run the binary directly.

The CLI binary lives alongside this file at `cli/ctxpm` relative to the skill root.

## Global notes

- Commands that change managed resources accept `--dry-run` to report planned changes without writing files.
- Most commands accept `--json` to emit structured output suitable for parsing (exceptions: `version` and `init`; `manifest capabilities` always emits JSON).
- Commands that fetch remote content require network access: `add`, ordinary dependency installation, `check-updates`, and `update`.
- Commands that only read local state are safe to run at any time: `list`, `validate`, `doctor`, `memory search`, `memory suggest`, `manifest capabilities`. (`detect` is read-only unless `--agent <profile>` auto-creates missing gitignored compatibility symlinks.)

---

## version

Print the CLI version string.

```
ctxpm version
ctxpm --version
```

---

## init

Initialize the current directory as a CTXPM project. Creates `ctxpm.yaml`, `.ctxpm/AGENTS.md`, the tracked bootstrap wrappers (`.ctxpm/ctxpm` and `.ctxpm/ctxpm.cmd`), root-level entrypoint symlinks, `.gitignore` rules, and installs the bundled `ctxpm` skill.

```
ctxpm init [--agent <profile>] [--project-name <name>] [--force] [--dry-run]
```

| Flag | Description |
|---|---|
| `--agent` | Agent profile to enroll (e.g. `all`, `codex`, `claude-code`, `antigravity`, `gemini-cli`, `cursor`, `windsurf`, `kiro`, `opencode`, `grok`). Defaults to `all` (omitting `agents` in `ctxpm.yaml` to enroll all recognized agents). |
| `--project-name` | Override the project name written into `ctxpm.yaml`. |
| `--force` | Overwrite missing managed files when a manifest already exists. |
| `--dry-run` | Report changes without writing files. |

Run once per project. Safe to re-run with `--force` to repair a partial initialization.

---

## add

Resolve an external AI resource from a URL or GitHub shorthand (`owner/repo` or `owner/repo@skill`), install it under `.ctxpm/dependencies/`, and register it in `ctxpm.yaml` (omitting `version` so it defaults to `latest`, while recording the installed concrete version in `.ctxpm/state/installed.json`).

```
ctxpm add <source-url|owner/repo[@skill]> [--type <type>] [options]
```

| Flag | Description |
|---|---|
| `--type` | Resource type: `skill`, `rule`, `spec`, `prompt`, `memory`, `mcp`. Required unless `--skill` or `owner/repo@skill` shorthand is used (which defaults to `skill`). |
| `--name` | Override the resource name derived from the URL or discovered `SKILL.md`. |
| `--skill` | Skill name to select when auto-discovering `SKILL.md` directories in a Git repository (cannot be combined with `--source-path`). |
| `--layout` | Resource layout: `file` or `dir`. Inferred when omitted. |
| `--source-type` | Source type: `git`, `url`, `archive`. Inferred from URL when omitted. |
| `--source-path` | Path inside a git repository when it cannot be inferred from the URL. |
| `--target-path` | Override the canonical install path under `.ctxpm/dependencies/`. |
| `--ref` | Override git ref (branch, tag, or commit SHA). |
| `--entry` | Entry filename relative to the resource root. |
| `--file` | Relative file path for multi-file URL resources; repeat to add more files. |
| `--normalize-url` | Rewrite local `~/.ssh/config` host aliases to their resolved canonical `HostName`. |
| `--dry-run` | Resolve and report without writing files. |
| `--json` | Emit JSON output. |

When adding a `skill` from a Git repository URL or `owner/repo` shorthand without `--source-path`, `ctxpm` scans the repository for `SKILL.md` directories (root, `skills/<name>`, `skills/.curated/<name>`, nested categories, etc.) and reads optional YAML frontmatter `name` fields. If exactly one skill is found, it is selected automatically; if multiple skills exist, select one with `--skill <name>` or `owner/repo@<name>`.

Examples:

```
ctxpm add vercel-labs/agent-skills@web-design-guidelines
ctxpm add vercel-labs/agent-skills --skill web-design-guidelines
ctxpm add owner/single-skill-repo --type skill
ctxpm add https://github.com/example/ai/tree/main/skills/reviewer --type skill
ctxpm add https://gitlab.company.com/team/ai.git --type rule --source-path rules/security
ctxpm add https://example.com/prompt.md --type prompt
```

---

## list

List all dependencies and packages registered in `ctxpm.yaml`.

```
ctxpm list [--type <type>] [--kind <kind>] [--json]
```

| Flag | Description |
|---|---|
| `--type` | Filter by resource type (`skill`, `rule`, etc.). |
| `--kind` | Filter by kind: `dependency` or `package`. |
| `--json` | Emit JSON output. |

Safe, read-only. Run any time to inspect managed resources.

---

## validate

Validate `ctxpm.yaml` structure and verify that all declared local paths, entry files, and compatibility symlinks exist on disk. Also warns if Git dependency URLs use machine-local `~/.ssh/config` host aliases.

```
ctxpm validate [--json]
```

Safe, read-only. Run after manual edits to `ctxpm.yaml` or after filesystem changes.

---

## install

Install all dependencies declared in `ctxpm.yaml`, repair compatibility symlinks, keep the tracked bootstrap wrappers (`.ctxpm/ctxpm` and `.ctxpm/ctxpm.cmd`) up to date, and prune stale or orphaned symlinks pointing into `.ctxpm/`. Pinned dependencies restore their exact recorded `version`; dependencies with omitted `version` or `version: latest` check upstream and sync to the latest revision while keeping `ctxpm.yaml` unchanged. For the registered `ctxpm` dependency, `install` resolves and syncs the target Release first (pinned tag or latest stable Release when the `ctxpm` dependency's `version` field is omitted or `latest`) and re-execs the updated project-local CLI before syncing dependencies, `.ctxpm/AGENTS.md`, bootstrap wrappers, compatibility links, and Git hooks.

```
ctxpm install [--type <type>] [--only <name>] [--force] [--dry-run] [--json]
```

| Flag | Description |
|---|---|
| `--type` | Only install resources of this type. |
| `--only` | Only install or repair a single resource by name. |
| `--force` | Reinstall dependencies even when their recorded version and local content are current. |
| `--dry-run` | Report the work without writing files. |
| `--json` | Emit JSON output. |

`install` maintains ignored local state in `.ctxpm/state/installed.json`. An unchanged dependency is not fetched again; missing, changed, or newly locked dependencies are restored individually. Git sources reuse ignored object caches under `.ctxpm/cache/git/`, while URL, archive, and Release dependencies only redownload when that dependency's locked version changes. Requires network access only for resources that need restoring and when the locked ctxpm Release differs from the active CLI. Installing a project-locked ctxpm Release updates the project-local CLI without replacing a separate global CLI.

When installing a parent with `--only` or `--type`, nested dependencies outside the selection retain their existing local contents and state; missing unselected dependencies remain missing.

---

## doctor

`ctxpm init` and `ctxpm install` enable Git hooks by default when run in a Git working tree. The hooks (`ctxpm-auto-install` invoked by `post-checkout`, `post-merge`, and `post-rewrite`) are installed into `.git/hooks` by default, or into the configured `core.hooksPath` directory when a custom hooks path is set (leaving `core.hooksPath` and existing custom hooks untouched, and adding repo-local `.git/info/exclude` entries for managed files inside the working tree). They run `ctxpm install` after a branch checkout, merge-based pull, rebase, or rebase-based pull. They sync the `ctxpm` CLI and dependencies to the pinned version in the checked-out `ctxpm.yaml` or to `latest` when `version` is omitted; they never run `ctxpm update`. If resolving or downloading the target `ctxpm` release fails (for example, offline or rate-limited) during a hook run, `ctxpm` prints a non-blocking warning and skips the sync without letting an outdated CLI modify tracked files (`ctxpm.yaml`, `.ctxpm/AGENTS.md`, `.gitignore`). `ctxpm doctor` reports the managed entrypoint and Git hook state. `ctxpm install` repairs or regenerates the hooks when needed.

```
ctxpm doctor [--json]
```

A clone does not carry ctxpm's repository-local hook configuration, so run `.ctxpm/ctxpm install` (or `.ctxpm\ctxpm.cmd install` on Windows) after cloning to restore locked dependencies and configure hooks. Git can run hooks installed independently through templates or global configuration during clone. ctxpm refuses to replace a different configured hook path or an existing non-ctxpm hook file. The hooks remain non-blocking: an unavailable CLI or failed dependency restore prints a diagnostic but does not fail the Git operation.

Commit `.ctxpm/AGENTS.md`, `.ctxpm/ctxpm`, `.ctxpm/ctxpm.cmd`, and the root entrypoint symlinks along with `ctxpm.yaml`. On systems that check out Git symlinks as plain files (for example, Windows with `core.symlinks=false`), an agent cannot read the shared instructions through those files. Enable symlink support and the necessary OS permissions, then check out the repository again; use `ctxpm doctor` to inspect the result. Existing projects may need to remove old entrypoint ignore rules and commit their links. A project locked to an older ctxpm release may retain the older behavior until upgraded.

The command also checks the managed root entrypoint topology (`.ctxpm/AGENTS.md` is the single source of truth and root-level entrypoint filenames such as `AGENTS.md`, `CLAUDE.md`, and `GEMINI.md` are symlinks), verifies that the tracked bootstrap wrappers (`.ctxpm/ctxpm` and `.ctxpm/ctxpm.cmd`) are present, up to date, executable (`.ctxpm/ctxpm`), and not ignored by Git, and flags any dangling or orphaned compatibility symlinks pointing into `.ctxpm/`. Safe, read-only. Run to diagnose drift before `ctxpm install`.

---

## detect

Scan the project for AI resource files (skills, rules, prompts, memories, MCP configs) that exist outside of `.ctxpm/` and are not registered in `ctxpm.yaml`. When `--agent <profile>` is supplied, also verifies agent enrollment (`agent_not_enrolled` -> `ctxpm init --agent <profile>`) and whether local dependencies/compatibility links are synced (`install_required` -> `ctxpm install`). For an already-enrolled agent, `detect` silently and automatically creates missing compatibility symlinks whose `.ctxpm/` targets already exist locally when doing so does not modify or dirty user version control (i.e. gitignored in a Git repository, or outside Git).

```
ctxpm detect [--agent <profile>] [--json]
```

Safe to run on a shorter cadence than `check-updates` (read-only except for creating missing gitignored compatibility symlinks when `--agent` is passed for an enrolled agent). After reviewing the output, use `migrate` (with user confirmation) to bring detected resources under ctxpm management. In a conversational workflow, do not narrate a no-candidate result; continue the user's current request.

---

## migrate

Move detected unmanaged AI resources into their canonical ctxpm-managed roots under `.ctxpm/`.

```
ctxpm migrate [--path <path>] [--all] [--dry-run] [--json]
```

| Flag | Description |
|---|---|
| `--path` | Original path or resource name of a specific detected candidate. Repeat to migrate multiple. |
| `--all` | Migrate every detected candidate. |
| `--dry-run` | Report the work without writing files. |
| `--json` | Emit JSON output. |

Always run `detect` first and confirm the candidate list with the user before running `migrate`.

---

## check-updates

Check whether dependencies have upstream updates. The single `ctxpm` result represents its complete release unit and includes component status for the CLI, bundled skill, managed entrypoint, and bootstrap wrappers.

```
ctxpm check-updates [--force] [--json]
```

| Flag | Description |
|---|---|
| `--force` | Ignore the configured check interval and query upstream now. |
| `--json` | Emit JSON output. |

Requires network access. Safe, read-only — does not modify any files. Run before `update`. In a conversational workflow, this is the discovery step before asking the user to confirm an available update. Do not mention a no-update result unless the user explicitly asks about `ctxpm` status.

Dependency checks run with bounded concurrency and results retain manifest order. The local check cache is invalidated when dependency declarations or agent mappings change; unresolved checks are retried on the next invocation.

---

## update

Apply upstream updates for dependencies. Updating the special `ctxpm` dependency upgrades the CLI, bundled skill, and managed entrypoint template together.

```
ctxpm update [<name>...] [--all] [--dry-run] [--refresh] [--json]
```

| Flag | Description |
|---|---|
| positional `<name>` | One or more dependency names to update. |
| `--all` | Update every dependency with an available update. |
| `--dry-run` | Resolve and report without changing files. |
| `--refresh` | Discover upstream versions again instead of using a recent valid check. |
| `--json` | Emit JSON output. |

Requires network access. Run `check-updates` first. In a conversational workflow, call this only after the user confirms the proposed update. Use `ctxpm update ctxpm` to upgrade the complete ctxpm release unit explicitly; `ctxpm update --all` includes it when an update is available. When `ctxpm` is updated and the manifest can be migrated to schema `2.0` defaults (`all` agents, `latest` versions, derived paths), `update` reports a migration suggestion — preview with `ctxpm manifest migrate --to 2.0 --dry-run` and ask the user before applying.

When names are supplied, update discovery checks only those dependencies. The subsequent install and compatibility repair can still inspect or restore other declared resources. `--all` reports dependencies whose update checks could not be resolved as skipped.

A recent successful full check is reused when its manifest still matches; update applies the checked versions, and `--refresh` checks upstream again. GitHub dependencies sharing a repository and ref reuse cached path results when the upstream commit is unchanged.

Nested dependencies form an overlay: a parent supplies the base tree, and each child is installed at its own locked version over that tree. When both parent and child are selected, their selected target versions are used; otherwise children retain their locked versions. A selected child can be updated independently. Equal destinations and overlaps with project packages or the ctxpm release are rejected. Updating a parent requires every nested dependency to have a source and locked version.

Each independent target tree is prepared and committed together with its manifest versions and installation state. An interrupted commit is recovered before the next project write; if files were modified after interruption, recovery stops and retains the backup for inspection. Separate trees in a batch can succeed independently. Compatibility links, entrypoints, and the ctxpm self-update release are handled separately from the resource-tree transaction.

If a later tree fails, the command exits with an error and reports the dependencies already applied, those that failed, and those not run. JSON output contains the same partial result and an `error` field.

---

## remove

Remove a dependency or package from `ctxpm.yaml` and optionally delete its files.

```
ctxpm remove <name> [--delete-files | --keep-files] [--json]
```

| Flag | Description |
|---|---|
| `--delete-files` | Delete canonical `.ctxpm` resource files and any compatibility symlinks from disk. |
| `--keep-files` | Leave canonical `.ctxpm` resource files on disk (default behavior when neither flag is set). |
| `--json` | Emit JSON output. |

`--delete-files` and `--keep-files` are mutually exclusive. When neither is specified, files are kept.

---

## memory

Manage project memory resources: search entries, suggest capture targets, write new entries, and prune stale content.

### memory search

Search across all memory resources in the project.

```
ctxpm memory search [--query <text>] [--resource <name>] [--title <text>] [--tag <tag>] [--path <path>] [--json]
```

| Flag | Description |
|---|---|
| `--query` | Free-text search query. |
| `--resource` | Filter results to a specific memory resource name. |
| `--title` | Filter by document title. |
| `--tag` | Filter by tag. |
| `--path` | Filter by relative file path inside the resource. |

Safe, read-only.

### memory suggest

Evaluate a task summary and suggest which memory resource and topic to capture to.

```
ctxpm memory suggest [--topic <topic>] [--summary <text>] [--resource <name>] [--json]
```

| Flag | Description |
|---|---|
| `--summary` | Task summary to evaluate. |
| `--topic` | Optional memory topic hint. |
| `--resource` | Preferred writable memory resource name. |

Safe, read-only.

### memory capture

Generate and optionally persist a new memory entry.

```
ctxpm memory capture [--summary <text>] [--topic <topic>] [--resource <name>] [--title <title>] [--write] [--json]
```

| Flag | Description |
|---|---|
| `--summary` | Memory summary content to capture. |
| `--topic` | Optional memory topic. |
| `--resource` | Target writable memory resource name. |
| `--title` | Optional entry title override. |
| `--write` | Persist the generated memory entry to disk. Without this flag the entry is returned but not written. |

### memory prune

Remove duplicate, empty, or stale entries from memory resources.

```
ctxpm memory prune [--resource <name>] [--archive] [--json]
```

| Flag | Description |
|---|---|
| `--resource` | Filter to a specific memory resource name. |
| `--archive` | Archive duplicate and empty files in package memories instead of deleting them. |

---

## manifest

Inspect supported manifest schemas or explicitly convert the configuration:

```
ctxpm manifest capabilities --json
ctxpm manifest migrate --to 2.0 [--dry-run] [--json]
```

`capabilities` emits the executable version and supported schemas without loading
project configuration. `manifest migrate` converts the current manifest to
source groups with group-level `type`/upstream `path` defaults, per-resource
versions and overrides, and derived local paths. It is separate from `ctxpm
migrate`, which relocates unmanaged resources.

`--dry-run` returns the full preview (including planned relocations, unpinned
dependencies, and agent enrollment changes) without writing project files.
Applying the migration uses the project write lock and recoverable transaction,
performs no network fetches, omits `agents` (enrolling all recognized agents and
syncing root entrypoints, compatibility links, and `.gitignore`), unpins
dependencies to omitted (`latest`) while seeding `.ctxpm/state/installed.json`
from previous concrete versions, and relocates non-standard dependency and
package paths to their derived schema 2.0 paths. A registered ctxpm dependency
must already have an installed CLI advertising 2.0 support (and matching the
project's lock when pinned). Resolve unknown dependency sources or target
conflicts before conversion.

Existing 1.0 projects retain their schema during ordinary commands, and `init`
continues to initialize 1.0. Upgrade the project CLI before explicitly converting.
In 2.0, `add` reuses matching source groups and derives the local target;
nonstandard `--target-path` is rejected before installation. Its legacy behavior
remains available for 1.0. `install --only`, `update <name>`, and `remove <name>`
still operate on individual resources. Runtime JSON `path` fields remain local
paths even though YAML resource `path` in 2.0 means an upstream override.
