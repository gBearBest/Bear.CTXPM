# ctxpm.yaml Format

This document defines the `ctxpm.yaml` schema `2.0` format used by Bear. CTXPM (CTXPM) projects.

AI agents must read this format before creating, editing, auditing, or deleting `ctxpm.yaml` entries.

## Top-Level Structure

```yaml
version: 2.0

project:
  name: your-project-name

update_policy:
  enabled: true
  interval: 1d
  include_self: true

dependencies: []

packages: []
```

## Top-Level Fields

| Field | Required | Description |
| --- | --- | --- |
| `version` | Yes | Format version: `2.0`. |
| `project.name` | Yes | Project name. |
| `agents` | No | Enrolled agent profiles used by the project. Defaults to `all` (enrolling all recognized agents) when omitted or set to `all` / `[all]`. |
| `update_policy` | No | Policy for conversational dependency update checks and confirmation-driven application. |
| `dependencies` | Yes | External AI resources grouped by upstream `source` and installed under `.ctxpm/dependencies/`. |
| `packages` | Yes | Project-local AI resources stored under `.ctxpm/packages/`. |

`update_policy.include_self` controls whether routine `check-updates` results include the registered `ctxpm` release unit. That single dependency result covers the CLI, bundled skill, and managed entrypoint; update it with `ctxpm update ctxpm` or `ctxpm update --all`.

## Core Concepts

### Resource Root

The unit of install, update, validate, versioning, and compatibility is the **resource root**.

- A resource root can be a single file or a directory.
- Local paths are derived automatically from the resource kind, `type`, and `name` (or filename).
- Compatibility paths point to the same canonical `.ctxpm` root.

### Entry File

The **entry file** is the file an AI agent should read first inside the resource root.

- Skill directories default to `SKILL.md`, and memory directories default to `MEMORY.md`.
- Other directory resources require an explicit `entry` relative to the resource root.
- File resources default to their filename.
- `source.entry` describes the upstream entry file inside the upstream source root when it differs from the default.

## Resource Types

`type` must be one of:

- `skill`
- `rule`
- `spec`
- `prompt`
- `memory`
- `mcp`

Use these directory mappings:

| Type | Package Directory | Dependency Directory |
| --- | --- | --- |
| `skill` | `.ctxpm/packages/skills/` | `.ctxpm/dependencies/skills/` |
| `rule` | `.ctxpm/packages/rules/` | `.ctxpm/dependencies/rules/` |
| `spec` | `.ctxpm/packages/specs/` | `.ctxpm/dependencies/specs/` |
| `prompt` | `.ctxpm/packages/prompts/` | `.ctxpm/dependencies/prompts/` |
| `memory` | `.ctxpm/packages/memories/` | `.ctxpm/dependencies/memories/` |
| `mcp` | `.ctxpm/packages/mcp/` | `.ctxpm/dependencies/mcp/` |

## Derived Local Paths

Schema `2.0` has no local-path override:

| Resource | Derived canonical local root |
| --- | --- |
| Dependency directory | `.ctxpm/dependencies/<type-directory>/<name>` |
| Dependency file | `.ctxpm/dependencies/<type-directory>/<upstream-filename>` |
| Package directory | `.ctxpm/packages/<type-directory>/<name>` |
| Package file | `.ctxpm/packages/<type-directory>/<entry-filename>` |

For example, a rule named `team-policy` with upstream `path: policies/policy.txt` installs as `.ctxpm/dependencies/rules/policy.txt`. Its logical name remains `team-policy` for CLI selection. Two differently named rules cannot both install as `policy.txt`. File packages specify `layout: file` and a filename-only `entry`.

Runtime resource models and CLI JSON outputs continue to report these computed local paths.

## Dependency Groups

Dependencies are grouped by their upstream `source`:

```yaml
dependencies:
  - source:
      type: git
      url: https://github.com/example/ai-resources.git
      ref: main
    type: skill
    path: skills/{name}
    resources:
      - name: reviewer
        version: 0123456789abcdef0123456789abcdef01234567
      - name: helper
        path: extras/helper
        version: 89abcdef0123456789abcdef0123456789abcdef01
```

### Group and Resource Fields

| Scope | Field | Required | Description |
| --- | --- | --- | --- |
| Group | `source` | Yes | Common upstream source (`type`, `url`, optional `ref`, `entry`, `files`). Different sources or refs require separate groups. |
| Group | `type` | No | Default AI resource type for resources in the group. `source.type` is the transport (`git`, `url`, `archive`), not the AI resource type. |
| Group | `path` | No | Upstream path template for Git/archive resources. Defaults to `{name}`. Only the literal `{name}` placeholder is supported. |
| Group | `resources` | Yes | Non-empty list of resources fetched from this group's source. |
| Resource | `name` | Yes | Project-unique stable resource name. |
| Resource | `type` | No | Overrides the group's default resource type. |
| Resource | `path` | No | Concrete upstream path (relative to repo/archive root, or `.`) that completely overrides the group template. |
| Resource | `layout` | No | `file` or `dir`. Inferred from file extension when omitted; set explicitly for extensionless files or dotted directory names. |
| Resource | `entry` | No | Entry file relative to the resource root. Required for directory resources without a default entry (`skill`/`memory`). |
| Resource | `version` | No | Optional version specifier. Defaults to floating `latest` when omitted; or pin a concrete version. |

Validation rules:

- Grouping does not synchronize updates or introduce a repository-wide version; each resource tracks its own version independently.
- Empty explicit paths/types/layouts/entries, unknown placeholders, path traversal (`..`), duplicate names, and colliding local/agent targets (including case-only collisions) are rejected.

## Dependency Sources

`source.type` supports:

- `git`
- `url`
- `archive`

### Git Source

Use Git for single-file or directory resources stored in a repository.

```yaml
dependencies:
  - source:
      type: git
      url: https://github.com/example/ai-resources
      ref: main
    type: skill
    path: skills/{name}
    resources:
      - name: reviewer
        version: 0123456789abcdef0123456789abcdef01234567
      - name: notice
        type: rule
        path: NOTICE
        layout: file
```

Rules:

- Group `path` (or resource override `path`) is the upstream resource root inside the repository.
- `source.entry` (optional when inferable) is the upstream entry file relative to the upstream resource root.
- When pinned (or recorded in local state), `version` is the most recent commit SHA at or before the installed checkout that changed the resolved upstream path.
- For Git dependencies, that commit SHA is path-scoped to the resource root and may differ from the checkout `HEAD` commit when later commits did not modify that resource path.

### Single-File URL Source

```yaml
dependencies:
  - source:
      type: url
      url: https://example.com/ai/rules/release-rule.md
    type: rule
    resources:
      - name: release-rule
        version: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
```

Rules:

- When `source.files` is omitted, the URL source is a single-file resource and requires a concrete filename.
- URL groups must contain exactly one resource and must not declare a group or resource `path`.
- When pinned (or recorded in local state), `version` must use `sha256:<hex>`.

### Multi-File URL Source

```yaml
dependencies:
  - source:
      type: url
      url: https://example.com/ai/reviewer/
      files:
        - SKILL.md
        - prompts/release.md
        - rules/review.md
      entry: SKILL.md
    type: skill
    resources:
      - name: reviewer
        version: sha256tree:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789
```

Rules:

- `url` is the base URL or directory prefix.
- `files` lists every file that belongs to the resource root (relative, no `..`).
- `source.entry` must be one of the listed files.
- URL groups must contain exactly one resource and must not declare a group or resource `path`.
- When pinned (or recorded in local state), `version` must use `sha256tree:<hex>`.

### Archive Source

```yaml
dependencies:
  - source:
      type: archive
      url: https://example.com/downloads/analyzer.zip
    type: skill
    path: skills/{name}
    resources:
      - name: analyzer
        version: sha256tree:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210
```

Rules:

- The archive is downloaded and extracted before resolving the resource root.
- Archive groups support the same `path` templates and resource `path` overrides as Git groups.
- `source.entry` is relative to the upstream resource root.
- Use `sha256:<hex>` for file roots and `sha256tree:<hex>` for directory roots.

## Version Semantics

Dependency versions default to `latest` when `version` is omitted in `ctxpm.yaml`.

| Mode | Manifest `version` | Behavior |
| --- | --- | --- |
| Floating `latest` (default) | Omitted or `latest` | `ctxpm install` and `ctxpm update` resolve the newest upstream revision, record the concrete resolved version in `.ctxpm/state/installed.json`, and keep `version` omitted/`latest` in `ctxpm.yaml`. |
| Pinned | Concrete version (see table below) | `ctxpm install` restores the exact recorded version; `ctxpm update` advances both local files and `version` in `ctxpm.yaml`. |

Concrete (pinned or resolved) dependency versions must describe the resolved **resource root**, not just a single guessed file:

| Source shape | Concrete version format |
| --- | --- |
| Registered `ctxpm` release unit | Normalized GitHub Release tag, such as `v0.2.1` |
| Git file or directory root | Full commit SHA of the latest commit that changed the upstream path |
| Non-Git single-file root | `sha256:<hex>` |
| Non-Git directory root | `sha256tree:<hex>` |

During normal AI work, evaluate `update_policy` at a session boundary. If checks are enabled and due, call `ctxpm check-updates`, then ask for confirmation only when an update is available and before invoking `ctxpm update`. Keep no-update results silent unless the user explicitly asks.

`sha256tree` is computed from the full directory tree:

1. Materialize the resource root.
2. Recursively collect every file.
3. Sort by relative path.
4. Hash each file content with SHA-256.
5. Hash the resulting path-and-hash manifest.

Do not use branch names, tags, timestamps, filenames, or vague labels as pinned dependency versions. Use `latest` (or omit `version`) for floating tracking, or pin a concrete version. The registered `ctxpm` release unit defaults to `latest` (omitted) on `ctxpm init` and may also be pinned to a stable GitHub Release tag (`vX.Y.Z`).

When `ctxpm` is pinned to a Release tag, `ctxpm install` installs exactly that recorded Release instead of discovering a newer one. When `ctxpm` tracks `latest` (omitted or `version: latest`), `ctxpm install` syncs to the latest stable GitHub Release without rewriting `ctxpm.yaml`.

## Packages

`packages` are project-local resources declared compactly without a `path` field:

```yaml
packages:
  - name: create-moment
    type: skill
  - name: project-policy
    type: rule
    layout: file
    entry: project-policy.md
```

Rules:

- Packages omit `source`, `path`, and `version`.
- Directory packages default to `.ctxpm/packages/<type-directory>/<name>`.
- File packages set `layout: file` and a filename-only `entry`, deriving `.ctxpm/packages/<type-directory>/<entry>`.

## Compatibility Paths

Compatibility paths expose a canonical `.ctxpm` resource root at the agent-recognizable discovery location expected by each agent profile.

`compatibility` is not a field in `ctxpm.yaml`. Paths are derived automatically from all enrolled agents (`agents`, or all recognized agents when `agents` is omitted or `all`) and are never written into the manifest. The tool manages symlinks based on derivation alone.

Derived paths follow this formula:

- `layout: dir` → `<agent-dir-prefix>/<type-plural>/<name>`
- `layout: file` → `<agent-dir-prefix>/<type-plural>/<filename>` (last segment of the canonical local path)

Agent profile to directory prefix:

| Agent profile | Directory prefix |
| --- | --- |
| `generic` | `.agents/` |
| `codex` | `.agents/` |
| `claude-code` | `.claude/` |
| `antigravity` | `.antigravity/` |
| `gemini-cli` | `.gemini/` |
| `cursor` | `.cursor/` |
| `windsurf` | `.windsurf/` |
| `kiro` | `.kiro/` |
| `opencode` | `.opencode/` |
| `grok` | `.grok/` |

Resource type to subdirectory:

| Type | Subdirectory |
| --- | --- |
| `skill` | `skills` |
| `rule` | `rules` |
| `spec` | `specs` |
| `prompt` | `prompts` |
| `memory` | `memories` |
| `mcp` | `mcp` |

Rules:

- Compatibility paths point from agent-recognizable discovery locations to canonical `.ctxpm` roots.
- `ctxpm install` creates and repairs compatibility symlinks derived from `agents` for both dependencies and packages.
- `ctxpm install` also ensures `.gitignore` contains safe compatibility ignore rules.

## Editing Rules

When modifying `ctxpm.yaml`:

1. Preserve unknown fields unless they directly conflict with the requested change.
2. Do not delete unrelated resources or expand compact groups during ordinary edits.
3. Do not reorder unrelated entries just for formatting.
4. Keep paths relative to the upstream source root (or project root for runtime paths).
5. Keep `dependencies` and `packages` semantically separate.
6. Prefer minimal text edits over full-file rewrites when only a small field changes.
7. Do not add `compatibility`, `entrypoints`, or `target_path` fields — they are not part of the schema.

## Migrating from Schema 1.0

Schema `1.0` manifests are read-only for mutating commands (`init`, `add`, `remove`, `migrate`). Migrate legacy `1.0` projects to schema `2.0` before modifying them:

```sh
ctxpm manifest capabilities --json
ctxpm manifest migrate --to 2.0 --dry-run
ctxpm manifest migrate --to 2.0
```

Migration previews the converted document and applies it as one recoverable transaction without fetching dependencies or discovering newer upstream versions. When applied:

- `agents` is omitted (enrolling all recognized agents by default), and root entrypoints, compatibility links, and `.gitignore` rules are synced on disk.
- Dependencies are grouped by `source` and unpinned to omitted (`latest`), while seeding `.ctxpm/state/installed.json` with their previous concrete versions for locally present dependencies.
- Dependencies and packages at non-standard local paths are relocated to their derived schema `2.0` paths after preflight collision checks, and legacy fields (`compatibility`, `entrypoints`) are removed.
- Unrelated top-level metadata and resource extensions are preserved; unknown source extensions require explicit handling.

If the project has a pinned `ctxpm` dependency whose installed CLI does not advertise schema `2.0` support, run `ctxpm update ctxpm` (or `ctxpm install`) first, then run `ctxpm manifest migrate --to 2.0`. Dependencies without an upstream `source` or with colliding local targets must be resolved before migration.
