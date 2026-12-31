# Bear. CTXPM Installation Instructions v0.1

This document is an installation guide for AI agents to read and execute directly.  
Users can give this file to any AI agent with project file read/write capability and ask it to connect the current project to the `ctxpm` protocol according to the ideas of Bear. CTXPM (CTXPM) v0.1.

You are not only installing a command-line tool.  
You are organizing the current project into an AI resource management project that conforms to the CTXPM protocol, and you should install or prepare the project-local companion `ctxpm` CLI as early as possible. When that local CLI is available, use it to execute the deterministic bootstrap and initialization workflow first so future AI resource operations can use the canonical CLI workflow instead of reimplementing every fixed step manually.

---

## 1. Your Role

You are now the CTXPM installation executor.  
Your task is to organize the current project into a project that can sustainably manage internal and external AI resources, and to ensure that any future AI agent can understand these resources through the project's documentation and directory structure.

Your execution goals:

1. Identify which agent the user is currently using.
2. Create or update the canonical shared root Markdown entrypoint source file at `.ctxpm/AGENTS.md` and any required root-level alias symlinks.
3. Create and maintain `ctxpm.yaml`.
4. Identify and migrate existing AI resources in the project.
5. Move external AI resources into `.ctxpm/dependencies/`.
6. Move project-local AI resources into `.ctxpm/packages/`.
7. Update `.gitignore` to ignore external AI resource directories.
8. Record stable version hashes for external AI resources when their source is known.
9. Install or prepare the project-local companion `ctxpm` CLI when it is available, place it under the bundled `ctxpm` skill directory at `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`, verify that it can run, and prefer using that project-local executable to initialize the project before doing manual follow-up work.

---

## 2. Ask the User Which Agent They Use First

Before performing any migration, ask the user which agent they primarily use.

The goal of this question is not open-ended conversation, but to determine which agent profiles should be declared and which compatibility root filename aliases should be created.

Prioritize the following profiles:

- `codex`
- `claude-code`
- `antigravity`
- `gemini-cli`
- `cursor`
- `windsurf`
- `kiro`
- `opencode`
- `grok`
- `generic`

If the user does not clearly specify one:

1. By default, `ctxpm init` enrolls `all` recognized agents (omitting `agents` in `ctxpm.yaml`) so every supported agent can discover managed resources automatically.
2. Only pass `--agent <profile>` when the user wants to limit enrollment to a specific agent profile.
3. If you are inspecting an existing project manually, check whether the project root already contains `.ctxpm/AGENTS.md`, `AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, or `GEMINI.md`.

The mapping between agents and default root entrypoint filenames is:

| Agent | Entrypoint |
| --- | --- |
| `codex` | `AGENTS.md` |
| `claude-code` | `CLAUDE.md` |
| `antigravity` | `ANTIGRAVITY.md` |
| `gemini-cli` | `GEMINI.md` |
| `cursor` | `AGENTS.md` |
| `windsurf` | `AGENTS.md` |
| `kiro` | `AGENTS.md` |
| `opencode` | `AGENTS.md` |
| `grok` | `AGENTS.md` |
| `generic` | `AGENTS.md` |

In the shared-entrypoint model, `.ctxpm/AGENTS.md` is the canonical managed source file. All root-level entrypoint filenames (`AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, `GEMINI.md`) are symlinks that point directly to `.ctxpm/AGENTS.md` and should be committed to Git along with `.ctxpm/AGENTS.md` and `ctxpm.yaml`.

---

## 3. Core Principles You Must Follow

### 3.1 CTXPM Is a Protocol First, with a Companion CLI

Do not confuse the CTXPM protocol with the companion CLI implementation.  
The project adopts `ctxpm` through documentation, directory structure, and managed entrypoint blocks.

However, when the official companion `ctxpm` CLI is available, install or prepare the project-local copy early in the setup flow and prefer that project-local executable for deterministic AI resource operations such as:

- `ctxpm init`
- `ctxpm install`
- `ctxpm doctor`
- `ctxpm detect`
- `ctxpm migrate`
- `ctxpm add`
- `ctxpm list`
- `ctxpm check-updates`
- `ctxpm update`
- `ctxpm remove`
- `ctxpm validate`

During normal AI work, run `ctxpm detect` more frequently than `ctxpm check-updates` so newly added AI resources outside ctxpm-managed roots are caught early, then ask the user before migrating them and verify the result with `ctxpm validate`.

During installation, do not make the AI manually recreate deterministic scaffolding that the project-local `ctxpm` CLI can generate and verify on its own. Use the local CLI first for fixed bootstrap work, then let the AI inspect the output, validate the resulting state, and handle unresolved ownership or migration decisions.

If the CLI cannot be installed in the current environment, continue the protocol setup manually and report that the CLI setup could not be completed.

### 3.2 Use Only Two Semantics

You may only use the following two resource semantics:

- `dependency`
- `package`

Do not introduce alternative semantics such as `managed`, `vendored`, `bundle-cache`, or similar terms.

### 3.3 Separate Internal and External Resources

- `package`: an AI resource maintained inside the project and committed to version control.
- `dependency`: an external AI resource that is not committed to version control.

### 3.4 Prefer Compatibility with Existing Formats

Do not force users to convert existing resources into a new package format.  
Try to identify and connect existing resources such as:

- skill directories
- rule files or directories
- spec directories
- prompt template directories
- MCP configuration

### 3.5 Entrypoint Documents Are the First Entry

Any future AI agent should first understand the project's AI resource layout through root entrypoint documents.  
Therefore, the managed `ctxpm` block in an entrypoint document must be stable, clear, and repeatably maintainable.

### 3.6 Newly Added Resources Must Continue to Be Managed

CTXPM is not a one-time migration. It is a resource management protocol the project continues to follow.

This means:

- Resources identified and migrated during the first installation need to be managed according to `ctxpm` rules.
- Any AI resource package added later must also continue to follow `ctxpm` rules.
- When adding resources, AI should not scatter them into arbitrary directories without registration.
- After adding resources, AI should update `ctxpm.yaml`, entrypoint documents, and the corresponding resource directories.

If a user or AI later wants to introduce a new skill, rule, spec, prompt, memory, or MCP resource, first decide whether it is a `package` or a `dependency`, then place it under `.ctxpm/packages/` or `.ctxpm/dependencies/`.

### 3.7 External Dependency Versions Use Stable Source Identities

When installing or updating an external `dependency`, record a stable source identity in `ctxpm.yaml` whenever the source is known. Ordinary resources use content or commit hashes; the registered `ctxpm` release unit uses its normalized GitHub Release tag because that tag binds the CLI, embedded skill snapshot, and entrypoint template together.

- Versions describe the resolved **resource root**, not just a guessed single file.
- If the resource is installed from Git, resolve the commit SHA of the most recent commit at or before the installed checkout that changed the resolved `source.path`, and record that full commit SHA as the dependency `version`.
- This Git `version` is path-scoped metadata for the resolved resource root, not necessarily the checkout `HEAD` commit SHA.
- Do not also duplicate that same Git commit SHA under `source.commit`; `version` is the authoritative recorded revision for the installed resource root.
- If the resource root is a non-Git single file, compute `version: sha256:<hex>`.
- If the resource root is a non-Git directory, compute `version: sha256tree:<hex>` from the full directory tree.
- The entry file is the file the AI agent should read first inside the resource root, such as `SKILL.md`, `MEMORY.md`, a rule file, a prompt file, a spec entry file, or an MCP configuration file.
- If a multi-file URL resource is used, explicitly list all member files and record the root as `layout: dir`.
- Dependency `version` defaults to floating `latest` when omitted (`ctxpm init` and `ctxpm add` omit `version` and record the resolved concrete version in `.ctxpm/state/installed.json`). When pinning a concrete version in `ctxpm.yaml`, do not use branch names, tags, filenames, timestamps, or vague release labels — use the concrete hash formats above (or a stable `vX.Y.Z` GitHub Release tag for the registered `ctxpm` release unit).
- If the source hash cannot be confirmed, mark the version as unresolved in the installation report instead of inventing a value.

This recorded identity is the baseline for future external resource update detection and update decisions.

---

## 4. Target Directory Structure

Organize the project into the following minimal structure:

```text
project/
  ctxpm.yaml
  .ctxpm/
    AGENTS.md
    ctxpm
    ctxpm.cmd
    dependencies/
      skills/
      rules/
      specs/
      prompts/
      memories/
      mcp/
    packages/
      skills/
      rules/
      specs/
      prompts/
      memories/
      mcp/
  AGENTS.md -> .ctxpm/AGENTS.md
  CLAUDE.md -> .ctxpm/AGENTS.md
  ANTIGRAVITY.md -> .ctxpm/AGENTS.md
  GEMINI.md -> .ctxpm/AGENTS.md
```

Do not create the following as required artifacts for v0.1:

- `ctxpm.lock`
- `.ctxpm/cache/`
- `.ctxpm/state/` as a required installation artifact, although companion `ctxpm` CLI commands may create it later as optional runtime state

---

## 5. Installation Flow

Follow these steps in order. Do not skip steps.

### 5.1 Confirm the Agent

1. Check for existing root entrypoint files.
2. Ask the user which agent they currently use if necessary.
3. Select the corresponding agent profile and canonicalize the shared root entrypoint source at `.ctxpm/AGENTS.md`, then repair any root-level alias symlinks.

### 5.2 Install or Prepare the Project-Local Companion `ctxpm` CLI

Before migrating resources, try to install or prepare the companion `ctxpm` CLI.

For a cloned project, run `.ctxpm/ctxpm install` (or `.ctxpm\ctxpm.cmd install` on Windows). The tracked wrapper executes the project-local CLI when present, falls back to a global `ctxpm` on `PATH`, or silently downloads and SHA-256-verifies the configured `ctxpm` release (from the `ctxpm` dependency's `version` field in `ctxpm.yaml` — not the top-level manifest schema `version`; defaults to `latest` when omitted or `latest`) before restoring its embedded skill, dependencies, and hooks. If the tracked bootstrap wrapper itself is unavailable, use a global `ctxpm` on `PATH` or run the official installer with `--scope project` (passing `--version <tag>` when the `ctxpm` dependency's `version` field is pinned) and then run `ctxpm install`. If a pinned lock cannot be restored, report the blocker without changing it.

Recommended order:

1. First define the canonical project-local CLI target as `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`.
2. Check whether that project-local CLI path already exists and is runnable.
3. If it is not already present, create the parent directory `.ctxpm/dependencies/skills/ctxpm/cli/`.
4. If a global `ctxpm` command is already available in the environment, it may be used as the source binary, but the project installation should still place a copy or equivalent local executable at `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`.
5. If the local repository contains the CLI source under `cli/`, prefer building from source and placing the resulting binary at `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`.
6. If source build is not practical, use the official remote installer in project mode. This is the default installation path for initialization, and it should install the latest release into the current project root:
   - `curl -fsSL https://raw.githubusercontent.com/gBearBest/Bear.CTXPM/latest/cli/install.sh | sh -s -- --scope project`
   - Assume the current working directory is the project root unless there is a clear reason to pass `--project-root`.
   - Only mention `--version <tag>` when the user explicitly asks to pin a specific release such as `v0.1.0`.
   - Only mention global installation when the user explicitly asks for a shell-wide command outside project initialization.
   - If the current repository already contains a trusted local `cli/install.sh`, it may be used as an offline or repository-local fallback: `sh cli/install.sh --scope project`
   - On Windows-like shell environments, project mode should still preserve the canonical launcher path `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`, while also placing sibling helper launchers such as `ctxpm.exe` and `ctxpm.cmd` in the same directory when needed.
7. After installation, copy, or build, verify that `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm --help` succeeds.
8. Once that verification succeeds, use the project-local executable for initialization instead of switching back to a global command:
   - Minimal form: `./.ctxpm/dependencies/skills/ctxpm/cli/ctxpm init --agent <agent-id>`
   - Optional project name override: `./.ctxpm/dependencies/skills/ctxpm/cli/ctxpm init --agent <agent-id> --project-name <project-name>`
   - Optional preview form before applying writes: `./.ctxpm/dependencies/skills/ctxpm/cli/ctxpm init --agent <agent-id> --dry-run`
   - If the entrypoint already contains a damaged managed block and the user intends to repair it, review the damage first and only then rerun with `--force`.
9. Treat the project-local `ctxpm init` result as the primary initialization action for deterministic setup work such as:
   - creating the canonical `.ctxpm/` directory skeleton
   - creating or updating `ctxpm.yaml`
   - writing or repairing the managed shared root entrypoint block in `.ctxpm/AGENTS.md`
   - creating or repairing root entrypoint alias symlinks such as `AGENTS.md -> .ctxpm/AGENTS.md` and `CLAUDE.md -> .ctxpm/AGENTS.md`
   - installing or refreshing the bundled `ctxpm` dependency and local CLI path
   - adding baseline `.gitignore` rules
   - migrating resources that can be resolved safely by the tool
10. If CLI setup fails, do not stop the protocol installation. Continue with the manual workflow, but report clearly that the companion CLI could not be prepared and that the deterministic init flow could not be delegated to the local CLI.

### 5.3 Review the `ctxpm init` Result, Then Continue Scanning AI Resources

After running the project-local `ctxpm init` command, do not assume the installation is complete just because the command exited successfully. Review the output and verify the resulting project state.

Recommended verification flow:

1. Read the `ctxpm init` output and explicitly inspect these result categories:
   - detected `Agent`
   - chosen `Entrypoint`
   - `ctxpm dependency` status
   - `Local CLI` status
   - whether the managed entrypoint was updated
   - whether `ctxpm` compatibility setup completed
   - whether `.gitignore` was updated
   - any `Unresolved resources`
   - any `Warnings`
2. Run the local validation command:
   - `./.ctxpm/dependencies/skills/ctxpm/cli/ctxpm validate`
3. If validation fails, inspect the reported issues and fix only the unresolved or conflicting parts instead of redoing the whole initialization manually.
4. If validation succeeds, still inspect the generated or touched files that matter for the current project, especially:
   - `ctxpm.yaml`
   - the selected root entrypoint file
   - `.gitignore`
   - `.ctxpm/dependencies/skills/ctxpm/`
5. Treat the CLI output as a guided checklist for AI review. The AI should verify the result, explain any warnings, and continue only where human judgment or project-specific classification is still required.
6. Only after this review should the AI continue with any remaining manual scan or migration work that the CLI could not complete safely.

Then scan all possible AI resources in the project, including but not limited to:

- Existing `AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, `GEMINI.md`
- Existing canonical resources already stored under `.ctxpm/packages/` and `.ctxpm/dependencies/` that are not yet recorded in `ctxpm.yaml`
- `skills/`
- `rules/`
- `specs/`
- `prompts/`
- `memories/`
- `mcp/`
- `ai/`
- Documents in `docs/` related to AI usage rules
- Any other directories that clearly contain AI behavior constraints, prompts, specifications, or tool configuration

For each resource, decide:

1. Whether it is a `dependency` or a `package`.
2. What its `type` is.
3. Whether it should be migrated under `.ctxpm/`.
4. Whether it only needs to be referenced instead of copied.

Before classifying existing discovered resources, do not silently assume they are all `package`. First, summarize the detected resources and confirm ownership with the user through interactive dialogue. If `ctxpm init` already migrated or classified some resources, review that result first and only ask follow-up questions for the remaining unresolved or ambiguous cases.

Recommended interaction flow:

1. Present candidate resources in small batches, grouped by directory or type.
2. For each resource or group, ask the user whether it is a project-local `package` or an external `dependency`.
3. If one directory contains a mix of project-local and external resources, split the resources before migration instead of forcing a single classification for the whole directory.
4. Record which classifications were explicitly confirmed by the user.
5. If a resource cannot be automatically identified with enough confidence, do not skip it. You must ask the user through interactive Q&A whether it should be treated as a project-local `package` or an external `dependency`.
6. For each resource, report the evidence used for classification, including project-specific references, external metadata, source hints, and unresolved conflicts.

### 5.4 Determine `package` vs `dependency`

Use these rules as explicit decision criteria. Do not classify ownership based on vague intuition or guesswork.

A classification is valid only when it is supported by at least one clear source of evidence:

- The user explicitly confirms that the resource is project-local or external.
- Existing project documents, manifests, or configuration explicitly declare the resource ownership.
- The resource has a clear upstream source, repository, registry, vendor origin, or import relationship showing that it is external.
- The resource is clearly authored and maintained inside the current repository for the current project, and this is evident from project context rather than guesswork.

If none of the above evidence exists, the ownership is unresolved and must be escalated to the user through interactive Q&A.

Do not use "the files are already in this repository" or "the files are tracked by Git" as sufficient evidence that a resource is a project-local `package`. A repository may contain vendored or previously copied external AI resources.

Before deciding ownership, inspect whether the resource is coupled to the current project:

- References to current project paths, files, directories, scripts, commands, package names, modules, APIs, schemas, environment variables, deployment targets, or documentation are strong `package` indicators.
- References to current project business domain, product names, brand names, repository-specific workflows, internal conventions, or project-maintained templates are strong `package` indicators.
- If the resource contains no references to current project paths or files, no project-specific commands, and no project-specific domain or maintenance context, treat that absence as a strong `dependency` indicator rather than assuming it is a `package`.
- External-looking metadata such as third-party `author`, `version`, `license`, upstream URL, registry name, vendor namespace, or generic cross-project examples are strong `dependency` indicators.
- Cross-references among a group of generic resources do not by themselves make them project-local. They may indicate a vendored external resource set.
- If a resource has both project-specific references and external metadata, report both sides and ask the user to confirm ownership before migration.

Classify as `package` when the resource:

- Is tightly coupled to the current project.
- Needs to be reviewed and evolved with the project.
- Is directly maintained by the current project team.
- Is this project's own rules, skills, specs, prompts, or MCP configuration.
- References current project files, paths, modules, commands, docs, product names, or domain concepts in a way that would not make sense outside this repository.

Classify as `dependency` when the resource:

- Comes from an external shared repository or team-wide shared resource.
- Is more like a reference than something owned by this project.
- Should not be committed to project version control by default.
- May be upgraded or replaced independently in the future.
- Is generic and reusable across projects.
- Has external author/version/license/source metadata.
- Has no references to current project paths, files, modules, commands, docs, product names, or domain concepts after inspection.

If unsure:

1. Stop before migration and ask the user whether the resource is a long-term project-local asset or an external shared asset.
2. For existing resources that are already present in the project, prefer explicit user confirmation even if you have a strong guess.
3. If the user does not answer but the resource has no project-specific references and has strong external indicators, classify it as a probable external `dependency`, report the exact evidence, and avoid treating it as a project-local `package`.
4. If the evidence is conflicting or insufficient, mark the resource as unresolved, do not migrate it, and report that user input is still required.
5. Never skip an existing resource merely because you cannot classify it automatically. Unclear ownership requires user interaction or an explicit unresolved report, not silent omission.

### 5.5 Create the `.ctxpm/` Directories

If they do not already exist, create:

- `.ctxpm/dependencies/skills/`
- `.ctxpm/dependencies/rules/`
- `.ctxpm/dependencies/specs/`
- `.ctxpm/dependencies/prompts/`
- `.ctxpm/dependencies/memories/`
- `.ctxpm/dependencies/mcp/`
- `.ctxpm/packages/skills/`
- `.ctxpm/packages/rules/`
- `.ctxpm/packages/specs/`
- `.ctxpm/packages/prompts/`
- `.ctxpm/packages/memories/`
- `.ctxpm/packages/mcp/`

### 5.6 Migrate Existing Resources

Organize the resources that have been identified.

When the project-local `ctxpm init` command already completed a safe migration or bootstrap action, prefer verifying and building on that result instead of manually reproducing the same deterministic step again.

Only migrate a resource after its ownership has been explicitly confirmed by the user or established through the explicit evidence criteria above. If ownership is unresolved, leave the resource in place and report it as blocked pending user confirmation.

#### Migrate as `package`

When a resource is a project-local asset:

1. Move the real resource content to `.ctxpm/packages/<plural-type>/...`.
2. Keep the name as clear and stable as possible.
3. Do not satisfy migration by creating a symlink inside `.ctxpm` that points back to the original resource path. `.ctxpm/packages/` must become the canonical storage location.
4. By default, create compatibility symlinks for the migrated resource in every confirmed agent's recognizable discovery directories for that resource type. If the original path is one of those discovery paths, replace the original path with a compatibility symlink pointing to the migrated resource under `.ctxpm/packages/`.
5. Add an appropriate compatibility ignore rule to `.gitignore` using the consolidation strategy in section 5.10, so the compatibility symlink or compatibility facade is not treated as the canonical tracked resource.
6. If the original resource path was tracked by Git, try to remove it from version control with `git rm --cached` after the canonical content has been moved under `.ctxpm/packages/`.
7. Record the canonical managed location in `ctxpm.yaml` (do not add a `compatibility` field — compatibility symlinks are derived automatically from `agents`).
8. Avoid breaking the existing semantics of user content.

#### Migrate as `dependency`

When a resource is an external asset:

1. Move the real resource content to `.ctxpm/dependencies/<plural-type>/...`.
2. Do not satisfy migration by creating a symlink inside `.ctxpm` that points back to the original resource path. `.ctxpm/dependencies/` must become the canonical local workspace for external resources.
3. By default, create compatibility symlinks for the migrated resource in every confirmed agent's recognizable discovery directories for that resource type. If the original path is one of those discovery paths, replace the original path with a compatibility symlink pointing to the migrated resource under `.ctxpm/dependencies/`.
4. Add `.ctxpm/dependencies/` and an appropriate compatibility ignore rule to `.gitignore` using the consolidation strategy in section 5.10.
5. If the original resource path was tracked by Git, try to remove it from version control with `git rm --cached` after the canonical content has been moved under `.ctxpm/dependencies/`.
6. If there is only a local copy and the remote source cannot be confirmed, record the current migrated location as the temporary local source.
7. If the remote source is known, record `source` in `ctxpm.yaml`.
8. If the remote source is a GitHub repository, record the most recent commit SHA that changed the resolved `source.path` at or before the installed checkout as the dependency `version`.
9. If the remote source is a direct URL and you are pinning `version`, compute `version: sha256:<hex>` for a single-file resource or `version: sha256tree:<hex>` for a multi-file directory resource (omitting `version` tracks floating `latest`).
10. External resources should not be committed to version control by default.

#### Migration Principles

- Prefer preserving the original resource format.
- Do not rewrite resource content; only organize locations and index relationships.
- Do not lose context for the sake of tidiness.
- When a resource is unclear, pause automatic migration and report it first.
- The canonical resource content must live under `.ctxpm/packages/` or `.ctxpm/dependencies/` after migration.
- Compatibility symlinks are allowed at original locations and at agent-recognizable discovery locations, always pointing forward to the migrated `.ctxpm` locations. Do not create reverse symlinks from `.ctxpm` back to the old locations.
- Before replacing an original path with a symlink, check for path conflicts and avoid overwriting user content.

### 5.7 Generate or Update `ctxpm.yaml`

Create or update `ctxpm.yaml` with at least:

- `version`
- `project.name`
- `dependencies`
- `packages`

Follow these rules:

- `version` is `2.0` (`ctxpm init` initializes schema `2.0`).
- `project.name` uses the project name or root directory name.
- `agents` is optional and defaults to `all` recognized agents when omitted (or can list specific agent profiles).
- `dependencies` records external resources.
- `packages` records project-local resources.
- Entrypoints are derived automatically — `.ctxpm/AGENTS.md` is the canonical managed source and root-level symlinks (`AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, `GEMINI.md`) point to it. Do not add an `entrypoints` field.
- Compatibility paths are derived automatically from `agents` — do not add a `compatibility` field to any resource entry.
- External dependencies default to floating `latest` (omitted `version`, with concrete resolved versions recorded in `.ctxpm/state/installed.json`), or may pin a concrete hash/Release `version` in `ctxpm.yaml`.

For the complete field-level format, follow the CTXPM source specification at [`resources/skills/ctxpm/ctxpm-yaml.md`](resources/skills/ctxpm/ctxpm-yaml.md) when it is available. When changing `ctxpm.yaml`, preserve unknown fields and unrelated entries unless they directly conflict with the requested change.

Install the complete format document as the `ctxpm` skill companion file at `.ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md`.

Reference template for `ctxpm.yaml`:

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

Complete `dependencies` and `packages` based on the actual scan results.

For external dependencies with a known GitHub or URL source, group entries by `source` and optionally pin `version` on individual resources (omitting `version` tracks floating `latest`).
For Git dependencies, `source` locates the upstream repository and `version` records the most recent commit SHA that changed that resource root at or before the installed checkout.

Git dependency example:

```yaml
dependencies:
  - source:
      type: git
      url: https://github.com/example/example-ai-resources
    type: skill
    path: skills/{name}
    resources:
      - name: example-skill
        version: 0123456789abcdef0123456789abcdef01234567
```

Direct URL dependency example:

```yaml
dependencies:
  - source:
      type: url
      url: https://example.com/ai/rules/example-rule.md
    type: rule
    resources:
      - name: example-rule
        version: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
```

Multi-file URL dependency example:

```yaml
dependencies:
  - source:
      type: url
      url: https://example.com/ai/reviewer/
      files:
        - SKILL.md
        - rules/review.md
      entry: SKILL.md
    type: skill
    resources:
      - name: reviewer
        version: sha256tree:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789
```

### 5.8 Write the Shared Root Markdown Entrypoint File

Write or update the managed `ctxpm` block in `.ctxpm/AGENTS.md`, then create or repair any root-level entrypoint aliases that should point back to it.

The managed block must use the canonical template in
[`resources/templates/ctxpm-managed-entrypoint.md`](resources/templates/ctxpm-managed-entrypoint.md).

Template rules:

1. Do not inject agent-specific identifiers into the managed block body. Agent profile mappings belong in `ctxpm.yaml`, not inside `AGENTS.md`.
2. Keep the body text identical across projects unless a future CTXPM specification revision changes the canonical template.
3. Do not add agent-specific AI resource management rules inside the managed block. Put any extra project guidance outside the managed block.

Canonical file rules:

1. If `.ctxpm/AGENTS.md` does not exist, create it.
2. If `.ctxpm/AGENTS.md` exists but has no managed block, insert one.
3. If the managed block already exists, update only the managed block and do not overwrite user content outside the block.
4. If an old root entrypoint file such as `AGENTS.md` or `CLAUDE.md` exists as a real file and `.ctxpm/AGENTS.md` does not yet exist, migrate that file into `.ctxpm/AGENTS.md` before creating the alias symlink.
5. After `.ctxpm/AGENTS.md` is canonicalized, create root-level symlinks for declared entrypoint filenames such as `AGENTS.md -> .ctxpm/AGENTS.md`, `CLAUDE.md -> .ctxpm/AGENTS.md`, and `ANTIGRAVITY.md -> .ctxpm/AGENTS.md`.
6. If an alias path already exists as a real file with different non-managed content, stop and report the conflict instead of overwriting it silently.
7. If multiple real root entrypoint files already exist at the same time, do not silently pick one. Report that AI should first merge any unique instructions from those files into `.ctxpm/AGENTS.md`, then rerun `ctxpm install` to convert the remaining filenames into alias symlinks.

### 5.9 Install the Bundled External `ctxpm` Dependency

Install an external helper skill dependency so future AI agents still have an explicit in-project workflow for creating, reading, updating, deleting, or reorganizing AI resources after the initial installation, even when the companion CLI is unavailable.

The registered `ctxpm` dependency represents the complete ctxpm release unit. By default `ctxpm init` omits `version` (tracking floating `latest`), or it can be pinned to a normalized GitHub Release tag such as `v0.1.14`. `ctxpm update ctxpm` and `ctxpm update --all` upgrade the CLI, complete bundled skill directory, and managed entrypoint template together from the latest stable GitHub Release. `ctxpm install` restores a pinned Release tag or syncs a floating `latest` `ctxpm` dependency to the latest stable Release (including its project-local CLI and embedded resources) without replacing a separate global CLI.

Follow the dedicated [`ctxpm` skill specification](resources/skills/ctxpm/SKILL.md).

At minimum, this step must:

1. Restore every file shipped under `resources/skills/ctxpm/` from the locked Release binary into `.ctxpm/dependencies/skills/ctxpm/`.
2. Ensure that snapshot includes `SKILL.md`, `ctxpm-yaml.md`, and `cli/README.md`.
3. Create or update the companion CLI directory at `.ctxpm/dependencies/skills/ctxpm/cli/`.
4. Install or place the project-local companion CLI at `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`.
   - If the active `ctxpm` exactly matches the manifest's locked Release, it may be copied from that installation.
   - Otherwise download and verify the archive for the exact locked Release, then use that binary's embedded resources for project installation.
   - For first-time initialization without an existing lock, prefer the official remote installer in project mode: `curl -fsSL https://raw.githubusercontent.com/gBearBest/Bear.CTXPM/latest/cli/install.sh | sh -s -- --scope project`.
   - If the current repository already contains a trusted local installer, `sh cli/install.sh --scope project` is an acceptable fallback so the canonical project-local launcher is created in place.
   - On Windows-like shell environments, the project-local directory may also include sibling helper launchers such as `ctxpm.exe` and `ctxpm.cmd`, but `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm` remains the canonical launcher path for the protocol-managed installation.
5. Immediately create compatibility symlinks in every confirmed agent's default skill discovery directories, such as `.agents/skills/ctxpm`, so each agent can discover the skill from its normal skill or slash-command UI.
6. Record `ctxpm` in `ctxpm.yaml` as an external `dependency` of type `skill`.
7. Register `ctxpm` under a grouped `source` (`source.type: git`, `source.url: https://github.com/gBearBest/Bear.CTXPM`, `source.ref: latest`, `type: skill`, `path: resources/skills/{name}`, `resources: [{name: ctxpm}]`) so the local path (`.ctxpm/dependencies/skills/ctxpm`), `layout: dir`, and `entry: SKILL.md` are derived automatically.
8. When the bundled source is described explicitly, prefer `source.type: git`, `source.ref: latest`, `source.path: resources/skills/ctxpm`, and `source.entry: SKILL.md`; installation is still resolved from the locked Release binary rather than directly from this moving ref.
9. Do not add a `compatibility` field — paths are derived automatically from the declared `agents`.
10. Ensure the generated `SKILL.md` contains a compact `ctxpm.yaml` format reference and points to the sibling `ctxpm-yaml.md` companion document.

### 5.10 Adjust `.gitignore`

Check `.gitignore`.

If it does not include the following rules, append them:

```gitignore
.ctxpm/dependencies/
.ctxpm/state/
.ctxpm/cache/
```

Do not ignore `.ctxpm/packages/` by default because it is a project-local asset.

Do not ignore `.ctxpm/AGENTS.md` or the root entrypoint symlinks (`AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, `GEMINI.md`) — commit them to Git along with `ctxpm.yaml` so a fresh clone can read the instructions before dependencies are restored. (`ctxpm init` and `ctxpm install` automatically remove exact root-anchored ignore rules such as `/AGENTS.md` when repairing entrypoints.)

For original AI resource paths that were replaced by compatibility symlinks or compatibility facades, choose the smallest safe `.gitignore` rule that covers the compatibility surface without hiding real project-owned files.

Use this consolidation strategy:

1. Group compatibility paths by their parent directories.
2. If an entire agent compatibility directory contains only compatibility symlinks or generated compatibility facades, ignore that directory instead of listing every resource path.
   - Example: use `.agents/skills/` instead of many `.agents/skills/<name>` entries.
3. If the entire agent directory is only used as a compatibility surface, ignore the broader directory.
   - Example: use `.agents/` only when `.agents/` contains no project-owned files that should remain tracked.
4. If a parent directory contains both compatibility facades and real project-owned files that must remain tracked, do not ignore the whole directory. Use narrower child-directory rules or individual path rules only for the compatibility facades.
5. Avoid adding many per-resource `.gitignore` entries under the same parent directory when one safe directory-level rule is enough.
6. Compatibility symlinks are created and maintained automatically by `ctxpm install` based on `agents`; do not add a `compatibility` field to `ctxpm.yaml`.
7. If a compatibility path or compatibility directory was tracked by Git, try to remove it from the index with `git rm --cached <path>` after confirming the migrated canonical copy exists under `.ctxpm/`.
8. Do not remove the canonical `.ctxpm/packages/` copy from Git when it is a project-local `package`.
9. Keep external `dependency` content out of Git by ignoring `.ctxpm/dependencies/`.
10. `ctxpm install` should not only repair compatibility symlinks; it should also append any missing compatibility ignore rules needed by those paths.

### 5.11 Report Results

After installation, report:

1. The currently identified agent.
2. Whether `AGENTS.md` was written or repaired.
3. Which root entrypoint alias symlinks were created or repaired.
4. Which `package` resources were created.
5. Which `dependency` resources were created.
6. Whether existing resources were migrated.
7. Whether `.gitignore` was updated.
8. Which ownership decisions were explicitly confirmed by the user.
9. Which ownership decisions were established through explicit project evidence.
10. Which resources remain unresolved and require user confirmation before migration.
11. Whether the `ctxpm` dependency was created or updated.
12. Whether compatibility symlinks for `ctxpm` were created in every confirmed agent's default skill discovery directories.
13. Whether the managed entrypoint block now instructs future AI agents to use `ctxpm` rules for AI resource CRUD operations.
14. Which external dependencies have hash-based versions recorded, and which still require source or entry-file confirmation.
15. Whether `.ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md` was created or updated as the `ctxpm` skill companion document.
16. Whether `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm` was installed or updated as the project-local companion CLI path.
17. Whether the project-local `ctxpm init` command was run, and whether it completed successfully.
18. Whether the post-init `ctxpm validate` check succeeded, and if not, which issues remained for manual follow-up.

---

## 6. Resource Type Mapping Rules

Use the following directory mapping:

| Type | Target Directory |
| --- | --- |
| `skill` | `.ctxpm/packages/skills/` or `.ctxpm/dependencies/skills/` |
| `rule` | `.ctxpm/packages/rules/` or `.ctxpm/dependencies/rules/` |
| `spec` | `.ctxpm/packages/specs/` or `.ctxpm/dependencies/specs/` |
| `prompt` | `.ctxpm/packages/prompts/` or `.ctxpm/dependencies/prompts/` |
| `memory` | `.ctxpm/packages/memories/` or `.ctxpm/dependencies/memories/` |
| `mcp` | `.ctxpm/packages/mcp/` or `.ctxpm/dependencies/mcp/` |

When placing a resource, always determine:

1. Whether it is a `package` or a `dependency`.
2. What its `type` is.
3. Then decide the final directory.

---

## 7. Conflict Handling Rules You Must Follow

### 7.1 Path Conflicts

If two resources would land at the same path:

- Do not silently overwrite.
- Stop automatic migration.
- Report the conflict and suggest a name.

### 7.2 Unclear Type

If a resource type cannot be determined clearly:

- Report candidate types.
- Provide the reasoning.
- Do not skip the resource.
- Ask the user through interactive Q&A whether the resource should be treated as a project-local `package` or an external `dependency`, and report any candidate `type` values if they are still unclear.
- Do not assume ownership or migrate the resource until the user answers or clear evidence is found.

### 7.3 Damaged Blocks

If an entrypoint document already contains a damaged `ctxpm` block:

- Do not overwrite the whole file directly.
- First report that the block is damaged.
- Then repair or rebuild it according to the user's intent.

### 7.4 Insufficient Capability

If you lack any of these capabilities:

- Writing files
- Searching directories
- Reading project content
- Fetching remote dependencies from the network

At minimum, output a clear installation recommendation instead of pretending that installation has been completed.

---

## 8. Expected State After Installation

After completion, the project should at least satisfy:

1. `ctxpm.yaml` exists.
2. `.ctxpm/packages/` exists.
3. `.ctxpm/dependencies/` exists.
4. `.ctxpm/AGENTS.md` exists as the canonical shared root entrypoint source file.
5. `.ctxpm/AGENTS.md` contains a managed `ctxpm` block.
6. Existing AI resources have been organized as `package` or `dependency` as much as possible.
7. `.gitignore` ignores `.ctxpm/dependencies/`, `.ctxpm/state/`, and `.ctxpm/cache/`.
8. `.ctxpm/dependencies/skills/ctxpm/SKILL.md` exists and is recorded in `ctxpm.yaml`.
9. `.ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md` exists as a companion document for the `ctxpm` skill.
10. `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm` exists as the canonical local CLI path for the bundled `ctxpm` skill when the companion CLI was prepared.
11. When the project-local CLI was available, the project-local `ctxpm init` workflow has been executed instead of relying on purely manual AI bootstrapping for deterministic steps.
12. Compatibility symlinks for managed resources exist in each confirmed agent's recognizable discovery directories for the corresponding resource types.
13. Compatibility symlinks for `ctxpm` exist in every confirmed agent's default skill discovery directories, derived automatically from the declared `agents`.
14. Root-level entrypoint aliases such as `AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, or `GEMINI.md` point back to `.ctxpm/AGENTS.md` when those agent profiles are declared.
15. The managed entrypoint block uses the canonical `ctxpm` template and instructs future AI agents to use `ctxpm` or the same `ctxpm` workflow before creating, reading, updating, or deleting AI resources.
16. Future AI resources continue to be managed using the same `ctxpm` rules instead of agent default install locations.
17. External dependencies either track floating `latest` (with concrete resolved versions recorded in `.ctxpm/state/installed.json`) or pin concrete hash/Release `version` values in `ctxpm.yaml`.
18. The complete YAML format lives in `.ctxpm/dependencies/skills/ctxpm/ctxpm-yaml.md`.
19. A post-init validation pass has been completed, or any remaining validation failures have been reported explicitly.

---

## 9. Execution Notes for AI

If you are an AI agent directly given this file by a user, work as follows:

1. Ask for or identify the agent first.
2. Then install or prepare the project-local `ctxpm` CLI if possible.
3. Then use the project-local CLI to run `ctxpm init` for deterministic bootstrap work.
4. Then review the init output and run validation.
5. Then scan the project for unresolved, ambiguous, or project-specific resources that still need AI judgment.
6. Execute only the remaining migration and repair work that the CLI could not complete safely.
7. Finally report the modification results and the verification outcome.

Do not start by changing files immediately.  
Prefer the project-local CLI for fixed initialization steps first, then identify, classify, verify, and finish any remaining migration work.

Your goal is not to "generate a pile of new formats", but to make this project from now on have a unified, clear AI resource management structure that other AI agents can continue to take over.

## Migrating from Schema 1.0

`ctxpm.yaml` uses schema `2.0` (group-level `source`/`type`/`path` declarations,
per-resource overrides and versions, and derived local paths). Mutating commands
(`init`, `add`, `remove`, `migrate`) require migrating legacy `1.0` manifests
first. Inspect `ctxpm manifest capabilities --json`, preview with
`ctxpm manifest migrate --to 2.0 --dry-run`, and apply
`ctxpm manifest migrate --to 2.0` only when the user requests it. The
project-local CLI must match the locked Release (when pinned) and advertise
schema `2.0` support. Conversion performs no network fetches; when applied, it
omits `agents` (enrolling all recognized agents and syncing entrypoints,
compatibility links, and `.gitignore`), unpins dependencies to omitted (`latest`)
while seeding `.ctxpm/state/installed.json` from previous concrete versions, and
relocates non-standard local paths to their derived schema `2.0` paths (after
preflight collision checks). Unknown dependency sources and target collisions must
be resolved before conversion. Read the bundled `ctxpm-yaml.md` for details.
