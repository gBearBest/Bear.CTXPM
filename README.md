# Bear. CTXPM Project Introduction

![Bear. CTXPM social preview](docs/assets/social-preview.en.svg)

[`en` English](README.md) | [`ja` 日本語](docs/README.ja.md) | [`ko` 한국어](docs/README.ko.md) | [`zh-CN` 简体中文](docs/README.zh-CN.md)

Bear. CTXPM (CTXPM) is a fully open-source protocol for managing AI resources. It uses unified `dependency` / `package` semantics to manage both external and internal AI resources in a project. Through documentation conventions, directory structure, and agent root entrypoint document bridging, AI agents can directly understand, discover, and use these resources inside a project.

## Background

As AI coding agents, project-level skills, rules, specifications, prompts, memories, and MCP tools become part of everyday engineering workflows, projects continuously accumulate two kinds of AI resources:

- External shared resources: resources from team-wide repositories, third-party repositories, or private registries that should be referenced and reused like dependencies, but whose original content should not be committed into the project.
- Project-local resources: resources tightly coupled to the current business domain, collaboration model, and code structure. They should be versioned like source code, participate in review, and evolve with the project.

CTXPM aims to provide a unified convention that AI can directly understand and execute, so a project can continuously manage AI resources without depending on a specific CLI or agent.

## One-line Installation Instruction for AI Agents

```text
Please follow the instructions in https://raw.githubusercontent.com/gBearBest/Bear.CTXPM/latest/INSTALL.md to inspect, install, initialize, and refactor this project into a CTXPM-compliant structure for managing AI dependencies and resources.
```

## Core Goals

CTXPM v0.1 is first a protocol, not a tool that must be installed. It focuses on:

- Managing AI resources with a unified `dependency` / `package` model.
- Integrating common `skill`, `rule`, `spec`, `prompt`, `memory`, and `mcp` directories without transforming their original formats.
- Describing resource declarations and entrypoint configuration through `ctxpm.yaml`.
- Organizing project-local and external resources through `.ctxpm/packages/` and `.ctxpm/dependencies/`.
- Connecting resources to different agents through root Markdown entrypoint documents.
- Allowing AI to perform basic resource management according to the protocol even without dedicated tooling.

## Core Concepts

### dependency

A `dependency` represents an external AI resource that the project depends on. It may come from a Git repository, direct URL, archive, or other future source types. Its content is not committed by default, but its logical declaration remains in `ctxpm.yaml`.

### package

A `package` represents an AI resource maintained inside the project. Its content lives in the project workspace and should be committed to version control and reviewed.

### resource type

A resource type describes the shape of the content. Standard resource types in CTXPM v0.1 include:

- `skill`
- `rule`
- `spec`
- `prompt`
- `memory`
- `mcp`

`dependency` / `package` determines the source and lifecycle of a resource, while `resource type` determines its content shape and consumption method.

### entrypoint

An `entrypoint` is a root Markdown entry surface that agents read before scanning `.ctxpm/...`. The managed content lives at `.ctxpm/AGENTS.md`, while all root-level agent entrypoint files (`AGENTS.md`, `CLAUDE.md`, `ANTIGRAVITY.md`, etc.) are symlinks that point directly to `.ctxpm/AGENTS.md`. CTXPM uses the managed `ctxpm` block in `.ctxpm/AGENTS.md` to provide one shared set of resource-reading instructions, and uses `ctxpm.yaml` to declare which agent profiles are enabled and which compatibility root filenames should resolve to that canonical source file.

## Recommended Directory Structure

CTXPM v0.1 recommends the following minimal project structure:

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
```

Where:

- `ctxpm.yaml`: a project manifest maintained jointly by users and AI.
- `.ctxpm/dependencies/`: the workspace for external resources, which should be ignored by default in `.gitignore`.
- `.ctxpm/packages/`: the directory for project-local resources, which should be committed to version control by default.
- `.ctxpm/AGENTS.md`: the canonical managed entrypoint file where content is stored.
- `.ctxpm/ctxpm` and `.ctxpm/ctxpm.cmd`: tracked bootstrap wrapper scripts (POSIX and Windows) that run the project-local CLI when present, fall back to a global `ctxpm` on `PATH`, or silently download and SHA-256-verify the release configured by the `ctxpm` dependency's `version` field (defaulting to `latest`). Commit them along with `.ctxpm/AGENTS.md`, `ctxpm.yaml`, and the root entrypoint symlinks.
- Root entrypoint filenames (`AGENTS.md`, `CLAUDE.md`, etc.): symlinks pointing directly to `.ctxpm/AGENTS.md`; created and repaired by `ctxpm install`; commit them to Git along with `.ctxpm/AGENTS.md` and `ctxpm.yaml`.

## Design Principles

- Protocol first: CTXPM is first a documented protocol, not a command set.
- Unified semantics: expose only two package semantics to users, `dependency` and `package`.
- Tool agnostic: the core model is not bound to any specific agent or implementation.
- Format compatibility first: prioritize compatibility with existing native organization patterns for skills, rules, specs, prompts, memories, MCP configuration, and similar resources.
- AI as the primary executor: AI should be able to identify, organize, and explain resources based on the project protocol.
- Entry consistency: different agents should obtain consistent resource usage guidance through root entrypoint documents.
- Internal and external separation: external resources and project-local resources have clearly separated storage locations, version control policies, and lifecycles.
- Fully open source: the project evolves in a mature open-source way and reuses existing open-source infrastructure where possible.

## Standard AI Workflow

When an AI takes over a CTXPM project, it is recommended to follow this workflow:

1. Read `AGENTS.md` (or any root entrypoint symlink) and `ctxpm.yaml`, then follow any agent profile mappings declared in `ctxpm.yaml`.
2. Scan `.ctxpm/packages/` first, then `.ctxpm/dependencies/`.
3. Identify resources by combining explicit declarations in `ctxpm.yaml` with the directory structure.
4. Decide which resources to read based on the task context, including loading `memory` resources on demand when a task depends on project history or prior decisions.
5. Maintain the managed `ctxpm` block in `.ctxpm/AGENTS.md` and keep any agent-specific root entrypoint symlinks pointing to it.
6. When an operation cannot be completed safely, report the issue and provide organization suggestions.

Commit `.ctxpm/AGENTS.md`, `.ctxpm/ctxpm`, `.ctxpm/ctxpm.cmd`, `ctxpm.yaml`, and the root entrypoint symlinks so a fresh clone can read the instructions and bootstrap `ctxpm` before dependencies are restored. On Windows or another environment where Git checks out symlinks as plain files (`core.symlinks=false`), enable symlink support and the necessary operating system permissions, then check out the repository again. Use `ctxpm doctor` to inspect the result. Existing projects may need to remove old entrypoint ignore rules and commit their links; a project locked to an older ctxpm release may keep the old behavior until upgraded.

After creating or repairing an entrypoint, ctxpm removes its exact root-anchored ignore rule (for example `/AGENTS.md`) so it can be committed. Broader or externally configured ignore rules are left in place and reported for review.

## Git Dependency Restoration

`ctxpm.yaml` declares each external dependency as either floating `latest` (default when `version` is omitted) or pinned to a concrete version. `ctxpm install` restores pinned versions and syncs floating `latest` dependencies to the newest upstream revision while using ignored local state (`.ctxpm/state/installed.json`) and Git object caches so unchanged dependencies are not fetched again. Use `ctxpm check-updates` and the confirmation-driven `ctxpm update` workflow to review and apply updates across dependencies (including advancing pinned versions).

For GitHub resources, ctxpm can use existing GitHub CLI or Git credentials when checking for updates. Git must also have read access to install private resources.

`ctxpm init` and `ctxpm install` configure repository-local hooks by default. They run `ctxpm install` after checkout, merge-based pull, rebase, and rebase-based pull. A clone does not carry ctxpm’s repository-local hook configuration, so run `.ctxpm/ctxpm install` (or `.ctxpm\ctxpm.cmd install` on Windows) after cloning to restore dependencies and configure hooks. Git may run hooks provided independently by templates or global configuration. Existing custom hook paths are left unchanged. `ctxpm doctor` reports entrypoint, bootstrap wrapper, and hook state, while `ctxpm install` repairs hooks and wrappers. The hooks are non-blocking.

## Non-goals in v0.1

CTXPM v0.1 does not require:

- A self-hosted online registry.
- Agent-specific intermediate export directories.
- A core workflow that strongly depends on network-connected AI.
- A lockfile mechanism.
- Dedicated metadata files for every resource package.
- Installing or running a dedicated CLI.

## Use Cases

CTXPM is suitable for projects that want to maintain AI resources over the long term, especially when:

- Teams want to reuse shared AI rules, specifications, prompts, memories, or skills.
- A project already has AI resources that need to evolve together with the code.
- Multiple AI agents need to read consistent resource entrypoints in the same project.
- Teams want to establish AI resource management conventions without binding themselves to a specific toolchain.

## Compact Manifests (Schema 2.0)

Schema 2.0 groups dependencies by source and lets a group declare defaults such
as `type: skill` and `path: skills/{name}`. Resources usually need only `name`
(defaulting `version` to floating `latest`) or an optional pinned `version`;
exceptional resources override the upstream path. Canonical local paths are
derived, and individual resource versioning and updates stay independent.

Legacy schema 1.0 manifests can be migrated explicitly after upgrading the
project-local ctxpm CLI:

```sh
ctxpm manifest capabilities --json
ctxpm manifest migrate --to 2.0 --dry-run
ctxpm manifest migrate --to 2.0
```

Upgrade the project-local ctxpm CLI first. Conversion performs no downloads; when
applied, it omits `agents` (enrolling all recognized agents and syncing entrypoints,
compatibility links, and `.gitignore`), unpins dependencies to omitted (`latest`)
while seeding `.ctxpm/state/installed.json`, and relocates non-standard local paths
to their derived schema 2.0 paths.
See [the schema reference](resources/skills/ctxpm/ctxpm-yaml.md#schema-20-dependencies-grouped-by-source).

## Related Documents

- [Installation instructions v0.1](INSTALL.md)
