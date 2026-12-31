---
name: ctxpm
description: Manage project AI resources (rules, skills, specs, prompts, mcp, and memories) with Bear. CTXPM (CTXPM), including creating, installing, validating, updating, migrating, and removing managed dependencies and packages.
---

# ctxpm

`ctxpm` is the bundled CTXPM management skill. It gives future AI agents one explicit workflow for creating, installing, validating, updating, and removing AI resources in a project.

Managed resource types include `skill`, `rule`, `spec`, `prompt`, `memory`, and `mcp`.

## Resource Discovery and Precedence

Read managed project context in this order:

1. Read `ctxpm.yaml` as the canonical declaration of agent profiles, managed resources, and `update_policy`.
2. Read task-relevant resources under `.ctxpm/packages/` before `.ctxpm/dependencies/`.
3. Within each root, use this default priority: `rules`, `skills`, `specs`, `prompts`, then `mcp`.
4. Read `memories` only when the task depends on project history, prior decisions, terminology, or known pitfalls.

When resources conflict, project-maintained `packages` override external `dependencies`, and `rules` override `memories`.

## Management Boundary

- Do not install or maintain AI resources directly in agent default discovery locations. Keep canonical content under `.ctxpm/` and let ctxpm create derived compatibility links.
- Store external resources under `.ctxpm/dependencies/` and record their `source` and source-appropriate `version` in `ctxpm.yaml`.
- Store project-maintained resources under `.ctxpm/packages/` and register them in `ctxpm.yaml`.
- Use the bundled CLI for lifecycle operations when it is available. Do not hand-edit managed artifacts when the CLI can perform the operation.

## Canonical Resource Root

Treat the bundled `ctxpm` skill as a **directory resource root**, not a single Markdown file.

Canonical install root:

```text
.ctxpm/dependencies/skills/ctxpm/
  SKILL.md
  ctxpm-yaml.md
  cli/
    README.md
    ctxpm
```

Rules:

- The resource root is `.ctxpm/dependencies/skills/ctxpm/`.
- The entry file is `SKILL.md`.
- `ctxpm-yaml.md` must live beside the entry file so the skill remains self-contained.
- When the companion CLI is prepared for project-local use, place it at `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`.

## Compatibility Exposure

After installing the canonical root, the tool exposes it through every enrolled agent's default skill discovery directory via compatibility symlinks. No explicit `compatibility` field is needed in `ctxpm.yaml` — paths are derived automatically from `agents` (defaulting to `all` recognized agents when `agents` is omitted or `all`).

Example derived link for a project with `agents: [generic]`:

```text
.agents/skills/ctxpm -> ../../.ctxpm/dependencies/skills/ctxpm
```

The same derivation applies to all managed resources: canonical content stays under `.ctxpm/...` and is exposed through agent-recognizable discovery paths without writing the paths into `ctxpm.yaml`.

## `ctxpm.yaml` Registration

Record `ctxpm` as an external `dependency` of type `skill`.

Recommended 1.0 entry:

```yaml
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
      entry: SKILL.md
      ref: latest
```

Rules:

- Do not model the bundled `ctxpm` skill as a single-file URL dependency.
- Register the full skill directory as the resource root.
- Treat the registered `ctxpm` dependency as the complete ctxpm release unit. Updating it upgrades the CLI, bundled skill, and managed entrypoint together.
- `version` defaults to `latest` (omitted by `ctxpm init`), or can be pinned to a normalized GitHub Release tag such as `v0.1.14`.

## Version Rules

Dependency `version` defaults to `latest` when omitted (`ctxpm add` and `ctxpm init` omit `version`). Floating `latest` dependencies track the newest upstream revision in `.ctxpm/state/installed.json` without rewriting `ctxpm.yaml`.

When pinned (or when recording resolved versions in local state), versions must describe the resolved resource root:

- The special `ctxpm` release unit uses its normalized GitHub Release tag (`vX.Y.Z`).
- Git resources use the full commit SHA of the latest commit that changed `source.path` at or before the installed checkout.
- Single-file non-Git resources use `sha256:<hex>`.
- Directory non-Git resources use `sha256tree:<hex>`.

For multi-file URL or archive resources, compute the version from the full directory tree, not only from the entry file.

## Preferred CLI Workflow

In this project, `ctxpm` refers to `.ctxpm/ctxpm` (or `.ctxpm/ctxpm.cmd` on Windows), relative to the project root. The tracked wrapper executes `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm` when present, falls back to a global `ctxpm` on `PATH`, or silently downloads and SHA-256-verifies the configured `ctxpm` release (from the `ctxpm` dependency's `version` field in `ctxpm.yaml`, not the top-level manifest schema `version`; defaults to `latest` when omitted or `latest`).

If the bootstrap wrapper itself is unavailable, follow the managed entrypoint's recovery instructions.

When the companion CLI is available, prefer it for routine lifecycle operations:

- `ctxpm init`
- `ctxpm install`
- `ctxpm doctor`
- `ctxpm hooks status` / `ctxpm hooks diff` / `ctxpm hooks apply` / `ctxpm hooks discard`
- `ctxpm detect --agent <current-agent>`
- `ctxpm migrate`
- `ctxpm add`
- `ctxpm list`
- `ctxpm validate`
- `ctxpm check-updates`
- `ctxpm update`
- `ctxpm remove`
- `ctxpm manifest capabilities` / `ctxpm manifest migrate`
- `ctxpm memory search`
- `ctxpm memory suggest`
- `ctxpm memory capture`
- `ctxpm memory prune`

For the full command reference — flags, options, and usage guidance for each command — read [`cli/README.md`](cli/README.md).

Run `ctxpm detect` on a shorter cadence than `ctxpm check-updates` so newly added AI resources in non-ctxpm locations are caught early. Ask for user confirmation only when migration candidates are found, then migrate them and validate the result.

If the CLI is unavailable, follow the same protocol manually instead of inventing a partial workflow.

Use `ctxpm update ctxpm` to upgrade the complete ctxpm release unit explicitly; `ctxpm update --all` includes it when an update is available. `ctxpm install` restores pinned `ctxpm` releases or syncs `latest` `ctxpm` dependencies to the latest stable Release, restoring its complete skill snapshot and managed entrypoint from that Release binary without changing a separate global installation.

## Conversational Maintenance Workflow

At a session start, identify the current agent profile (e.g. `claude-code`, `kiro`, `codex`, `gemini-cli`) and run `ctxpm detect --agent <current-agent>`. For an already-enrolled agent, `detect` silently and automatically creates missing compatibility symlinks whose `.ctxpm/` targets already exist locally whenever doing so does not affect version-controlled files (i.e. gitignored in a Git repository, or outside Git). If the result status is `agent_not_enrolled`, prompt the user: "ctxpm is not configured for this agent (`<agent>`). Run `ctxpm init --agent <agent>` to enroll it?" Wait for confirmation, then run the suggested command. If the result status is `install_required`, the agent is already enrolled but local dependencies or non-ignored compatibility links are out of sync; run `ctxpm install` silently when no files in version control would be modified, and ask the user first if it would modify version-controlled files (such as `.gitignore`, `ctxpm.yaml`, or managed entrypoints). If `detect` reports pending workspace file changes restored by a background Git hook (`hook_install.pending_changes`), list the pending files (optionally inspect `ctxpm hooks diff`) and ask the user whether to apply all of them (`ctxpm hooks apply --yes`), apply specific files (`ctxpm hooks apply --yes --file <path>`), discard them (`ctxpm hooks discard`), or leave them for later.

Perform routine read-only `ctxpm` checks without narrating them. At a session boundary, if `update_policy` says dependency checks are enabled and due, run the bundled CLI's `check-updates` command first. If updates are available, tell the user and wait for explicit confirmation before running `ctxpm update` or `ctxpm update --all` with the bundled CLI. Use the CLI for the actual resource rewrite and reinstall step; do not hand-edit resource files when the CLI can perform the update.

If `check-updates` reports no updates, `detect` reports no migration candidates, and no other actionable `ctxpm` issue exists, make no user-facing mention of `ctxpm` and continue the user's current request immediately. Surface only findings that require user confirmation or action, or that block or materially affect the request.

After updating the `ctxpm` release unit, reload the updated skill and run `ctxpm manifest migrate --to 2.0 --dry-run` to check whether the project can be migrated to schema `2.0` defaults (default `all` agents, default `latest` dependency versions, and derived paths). If migration is available (`status: dry_run`), summarize the planned changes (agents -> `all`, unpinned dependencies -> `latest`, and any path relocations) and ask the user for confirmation before running `ctxpm manifest migrate --to 2.0`. Never run `ctxpm manifest migrate --to 2.0` without explicit user confirmation.

## Compact `ctxpm.yaml` Reference

The complete schema is defined in [`ctxpm-yaml.md`](ctxpm-yaml.md). Read that sibling file before editing `ctxpm.yaml`.

Compact 1.0 example:

```yaml
version: 1.0

project:
  name: your-project-name

agents:
  - codex

dependencies:
  - name: external-resource
    type: skill
    layout: dir
    path: .ctxpm/dependencies/skills/external-resource
    entry: SKILL.md
    source:
      type: git
      url: https://github.com/example/example-ai-resources
      path: skills/external-resource
      entry: SKILL.md
    version: 0123456789abcdef0123456789abcdef01234567

packages:
  - name: project-resource
    type: memory
    layout: dir
    path: .ctxpm/packages/memories/project-resource
    entry: MEMORY.md
```

Use `.ctxpm/AGENTS.md` as the canonical managed entrypoint source file. All root-level agent entrypoint filenames (`AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, `GEMINI.md`, etc.) are symlinks pointing directly to `.ctxpm/AGENTS.md`. Commit `.ctxpm/AGENTS.md`, the tracked bootstrap wrappers (`.ctxpm/ctxpm` and `.ctxpm/ctxpm.cmd`), and the root-level entrypoint symlinks for the declared agents to Git. Their relative targets and self-bootstrapping wrappers allow a fresh clone to expose the instructions and restore dependencies cleanly. Other derived resource compatibility links remain ignored.

## Lifecycle Rules

### Create / Install

1. Classify the resource as `dependency` or `package`.
2. Install the canonical resource root under `.ctxpm/dependencies/` or `.ctxpm/packages/`.
3. Record the resource in `ctxpm.yaml` (in schema `1.0`, record `layout`, `path`, and `entry`; in schema `2.0`, local paths are derived and `layout`/`entry` are inferred when possible). Do not add a `compatibility` field — paths are derived automatically from `agents`.
4. For dependencies, record `source`, and optionally pin `version` (omitting `version` defaults to floating `latest`).
5. Repair compatibility exposure paths.
6. Ensure `.gitignore` includes safe ignore rules for repaired compatibility paths.
7. Run `ctxpm install` to repair the shared root entrypoint topology from the installed ctxpm Release's embedded template, and inspect drift with `ctxpm doctor`.

### Validate

1. Check that the resource root exists.
2. Check that the shape matches `layout`.
3. Check that the declared `entry` exists inside the root.
4. Check that compatibility links exist.
5. For `memory` directory resources, validate any `index.json` or `index.jsonl` references that point to other files inside the resource root.
6. Check that `.ctxpm/AGENTS.md` exists as the managed entrypoint source, and that all root-level entrypoint filenames are symlinks pointing directly to it.

### Update

1. Resolve the upstream resource root, recompute its version, replace the canonical root, and repair compatibility links.
2. Treat `ctxpm` as a special dependency whose update upgrades the CLI, bundled skill, and entrypoint template together from the latest release.
3. After installing updates, refresh the managed entrypoint block from the selected ctxpm Release's embedded template.
4. Only update `ctxpm.yaml` when a recorded resource version actually changed.

## Grouped Manifest Adoption

Read the schema 2.0 section of [ctxpm-yaml.md](ctxpm-yaml.md) when a project uses
`version: 2.0` or requests a compact manifest. Dependencies are grouped by
source; group `type` and upstream `path` are defaults, resource fields override
them, and local paths are derived. Keep each resource's version independent.
Do not expand compact groups during ordinary edits or confuse the new upstream
`path` with schema 1.0's local `path`.

Use `ctxpm manifest migrate --to 2.0 --dry-run` for a preview and the same command
without `--dry-run` only after explicit user confirmation. Applying the
migration relocates non-standard paths, seeds `.ctxpm/state/installed.json`, and
syncs entrypoints, compatibility links, and `.gitignore`. Check the installed
CLI's capabilities first; an unsupported lock must be upgraded in `1.0` before
conversion. Do not silently convert schemas during init/install/update without
user confirmation.
