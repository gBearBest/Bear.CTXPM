<!-- ctxpm:begin -->
This project uses `ctxpm` to manage AI resources: `rules`, `skills`, `specs`, `prompts`, `mcp`, and `memories`.

In this project, `ctxpm` refers to `.ctxpm/dependencies/skills/ctxpm/cli/ctxpm`, relative to the project root.

Read `ctxpm.yaml` first. If the project-local CLI is unavailable, ask before installing the configured release (or latest release when `version` is omitted or `latest`) from `https://github.com/gBearBest/Bear.CTXPM/releases`; verify its checksum and do not change a pinned lock. If it cannot be restored, report the blocker. After restoring the CLI, or if the bundled skill is missing, run `ctxpm install` to restore dependencies. Read task-relevant project resources under `.ctxpm/packages/` before external resources under `.ctxpm/dependencies/`.

At session start, run `ctxpm detect --agent <current-agent>` to verify this agent is enrolled (for enrolled agents, missing gitignored compatibility links whose `.ctxpm/` targets exist locally are created silently and automatically); if the status is `agent_not_enrolled`, ask the user to confirm before running the suggested `ctxpm init --agent <agent>`, and if the status is `install_required`, run `ctxpm install` silently when no version-controlled files would be modified (ask first if tracked files such as `.gitignore` or `ctxpm.yaml` would change). At a session boundary, run `ctxpm check-updates` when `update_policy` says the check is enabled and due. Keep non-actionable results silent.

When you need to **install**, **update**, **migrate**, **validate**, or **remove** AI resources (rules, skills, specs, prompts, mcp, memories), or when detect/check-updates finds actionable candidates, read the bundled skill at `.ctxpm/dependencies/skills/ctxpm/SKILL.md` and follow its workflow. Get user confirmation before `ctxpm update` or `ctxpm migrate`. After updating `ctxpm`, run `ctxpm manifest migrate --to 2.0 --dry-run` and ask the user before running `ctxpm manifest migrate --to 2.0` if migration to schema `2.0` defaults (`all` agents, `latest` versions) is available.

<!-- ctxpm:end -->
