# Bear.CTXPM 项目介绍

![Bear.CTXPM 社交预览图](assets/social-preview.zh-CN.svg)

[`en` English](README.en.md) | [`ja` 日本語](README.ja.md) | [`ko` 한국어](README.ko.md) | [`zh-CN` 简体中文](README.zh-CN.md)

Bear.CTXPM 是一个完全开源的 AI 资源管理协议。它用统一的 `dependency` / `package` 语义管理项目中的外部与内部 AI 资源，并通过文档约定、目录结构和 agent 根入口文档桥接机制，让 AI 可以直接在项目中理解、发现和使用这些资源。

## 背景

随着 AI coding agent、项目级 skill、规则、规范、prompt、记忆和 MCP 工具逐渐进入日常工程流程，项目中会持续积累两类 AI 资源：

- 外部共享资源：来自团队公共仓库、第三方仓库或私有 registry，希望像依赖一样被引用和复用，但不希望把原始内容提交到项目版本控制中。
- 项目内资源：与当前业务、团队协作方式、代码结构强相关，需要像源码一样进入版本控制、参与 review，并随项目一起演进。

Bear.CTXPM 的目标是提供一套 AI 可以直接理解和执行的统一约定，让项目不依赖特定 CLI 或特定 agent，也能持续管理这些 AI 资源。

## 给 AI 的一句话安装指令

```text
请按照 https://raw.githubusercontent.com/gBearBest/Bear.CTXPM/latest/INSTALL.md 文档中的说明，对本项目进行检测、安装、初始化与改造，使其成为用于管理 AI 依赖与 AI 资源的 Bear.CTXPM 协议结构。
```

## 核心目标

Bear.CTXPM v0.1 首先是一套协议，而不是一个必须先安装的工具。它聚焦于：

- 用统一的 `dependency` / `package` 模型管理 AI 资源。
- 在不改造原始资源格式的前提下接入常见 `skill`、`rule`、`spec`、`prompt`、`memory`、`mcp` 目录。
- 通过 `ctxpm.yaml` 描述项目中的资源声明与入口配置。
- 通过 `.ctxpm/packages/` 与 `.ctxpm/dependencies/` 组织项目内资源和外部资源。
- 通过根入口 Markdown 文档把资源接入不同 agent。
- 让 AI 在没有专门工具的前提下，也能根据协议完成基础资源管理。

## 核心概念

### dependency

`dependency` 表示项目依赖的外部 AI 资源。它可以来自 Git 仓库、直接 URL、压缩包（archive）或未来扩展的其他来源。其内容默认不进入项目版本控制，但逻辑声明会保留在 `ctxpm.yaml` 中。

### package

`package` 表示项目内维护的 AI 资源。它的内容位于项目工作区中，应进入版本控制并参与 review。

### resource type

资源类型描述内容形态。Bear.CTXPM v0.1 的标准资源类型包括：

- `skill`
- `rule`
- `spec`
- `prompt`
- `memory`
- `mcp`

`dependency` / `package` 决定资源来源与生命周期，`resource type` 决定内容形态与消费方式。

### entrypoint

`entrypoint` 指 agent 在扫描 `.ctxpm/...` 之前优先读取的根 Markdown 入口面。在共享入口模型下，`.ctxpm/AGENTS.md` 是 canonical 受管源文件，`AGENTS.md`、`CLAUDE.md`、`ANTIGRAVITY.md` 等根入口文件则作为 compatibility symlink 直接指向 `.ctxpm/AGENTS.md`。Bear.CTXPM 通过 `.ctxpm/AGENTS.md` 中的 `ctxpm` 受管区块提供统一的资源读取说明，并通过 `ctxpm.yaml` 声明当前项目启用了哪些 agent profile，以及哪些根入口文件名应解析到这份 canonical 源内容。

## 推荐目录结构

Bear.CTXPM v0.1 推荐项目采用以下最小结构：

```text
project/
  ctxpm.yaml
  .ctxpm/
    AGENTS.md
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

其中：

- `ctxpm.yaml`：由用户和 AI 共同维护的项目清单。
- `.ctxpm/dependencies/`：外部资源工作区，默认应加入 `.gitignore`。
- `.ctxpm/packages/`：项目内资源目录，默认应进入版本控制。
- `.ctxpm/AGENTS.md`：canonical 的受管根入口源文件，内容实际存放在这里。
- 根入口文件名（`AGENTS.md`、`CLAUDE.md` 等）：当某个已声明 agent 需要特定文件名时，直接指向 `.ctxpm/AGENTS.md` 的 compatibility symlink。

## 设计原则

- 协议优先：Bear.CTXPM 首先是一套文档化协议，而不是命令集合。
- 语义统一：对用户只暴露 `dependency` 和 `package` 两种包语义。
- 工具无关：核心模型不绑定某个 agent 或某种实现方式。
- 格式兼容优先：优先兼容已有 skill、rule、spec、prompt、memory、MCP 配置等原生组织方式。
- AI 是主要执行者：AI 应能基于项目协议主动识别、整理和解释资源。
- 入口一致性：不同 agent 应能通过根入口文档获得一致的资源使用指引。
- 内外分离：外部资源与项目内资源在存储位置、版本控制策略和生命周期上明确区分。
- 完全开源：项目采用成熟开源方式演进，并尽量复用现有开源基础设施。

## AI 的标准工作流

当 AI 接管一个 Bear.CTXPM 项目时，建议遵循以下流程：

1. 先读取 `AGENTS.md`（或任一根入口 symlink）和 `ctxpm.yaml`，再根据 `ctxpm.yaml` 中声明的 agent profile 映射继续执行。
2. 优先扫描 `.ctxpm/packages/`，再扫描 `.ctxpm/dependencies/`。
3. 结合 `ctxpm.yaml` 的显式声明和目录结构识别资源。
4. 根据任务上下文判断需要查阅哪些资源，包括在任务依赖项目历史或既有决策时按需加载 `memory` 资源。
5. 维护 `.ctxpm/AGENTS.md` 中的 `ctxpm` 受管区块，并确保各 agent 的根入口 alias 始终与这份 canonical 源文件同步。
6. 在无法安全完成操作时，报告问题并给出整理建议。

请将 `.ctxpm/AGENTS.md`、`ctxpm.yaml` 和根入口软链接提交到 Git，使新克隆的项目在恢复依赖前就能读取入口。Windows 等环境若以普通文件检出链接（`core.symlinks=false`），需要启用软链接支持及系统权限后重新检出，并使用 `ctxpm doctor` 检查。已有项目可能需要移除旧入口忽略规则并提交链接；锁定旧版 ctxpm 的项目升级前可能保留旧行为。

创建或修复入口后，ctxpm 会自动移除精确的根目录忽略规则（例如 `/AGENTS.md`）以便提交；更宽泛或外部配置的忽略规则会保留并提示检查。

## Git 依赖恢复

`ctxpm.yaml` 中的外部依赖默认使用浮动 `latest`（省略 `version`），也可以固定到具体版本。`ctxpm install` 会恢复固定版本并将浮动 `latest` 依赖同步到最新上游版本，同时利用被忽略的本地状态（`.ctxpm/state/installed.json`）与 Git 对象缓存，避免重复拉取未变化的依赖。需要检查并应用更新（包括推进固定版本）时，请使用 `ctxpm check-updates` 和需要确认的 `ctxpm update` 流程。

检查 GitHub 资源更新时，ctxpm 可以使用已有的 GitHub CLI 或 Git 凭据。安装私有资源时，Git 也需要具备仓库读取权限。

`ctxpm init` 与 `ctxpm install` 会在 Git 工作树中默认配置仓库本地 hook，使 `checkout`、基于 merge 的 `pull`、`rebase` 与 `pull --rebase` 后自动执行 `ctxpm install`。克隆不会携带 ctxpm 的仓库本地 hook 配置，因此需在克隆后运行 `ctxpm install`；Git 仍可能运行由模板或全局配置独立提供的 hook。已有的自定义 hook 路径不会被覆盖。`ctxpm doctor` 会报告入口和 hook 状态，`ctxpm install` 会修复 hook。hook 不阻塞 Git 操作。

## v0.1 非目标

Bear.CTXPM v0.1 不要求：

- 自建在线 registry。
- agent 专用中间导出目录。
- 强依赖联网 AI 才能工作的核心流程。
- lockfile 机制。
- 为每个资源包引入专属元数据文件。
- 安装或运行专门的 CLI。

## 适用场景

Bear.CTXPM 适合希望长期维护 AI 资源的项目，尤其适用于：

- 团队希望复用公共 AI 规则、规范、prompt、记忆或 skill。
- 项目内已经存在需要随代码一起演进的 AI 资源。
- 多个 AI agent 需要在同一个项目中读取一致的资源入口。
- 希望在不绑定特定工具链的前提下建立 AI 资源管理约定。

## 按来源分组的紧凑配置（Schema 2.0）

Schema 2.0 将公共 `source` 提升到依赖组，以组级 `type` 和 `path: skills/{name}`
提供默认值；单个资源通常只需 `name`（省略 `version` 默认跟踪浮动 `latest`）或可选的固定 `version`，特殊路径由资源 `path` 覆盖。
本地目录由工具推导生成，各资源仍独立版本控制、安装和更新。

普通命令与新项目 `init` 继续保留 1.0。先升级项目本地 ctxpm，再通过
`ctxpm manifest capabilities --json` 查看支持能力，并运行
`ctxpm manifest migrate --to 2.0 --dry-run` 预览；确认转换后去掉 `--dry-run`。
转换不联网；应用后会省略 `agents`（默认注册全部已识别 agent 并同步入口、兼容软链接与 `.gitignore`），将依赖解除固定为省略（`latest`）并写入 `.ctxpm/state/installed.json`，同时将非标准本地路径迁移到 Schema 2.0 推导路径。
完整格式见 [schema 参考](../resources/skills/ctxpm/ctxpm-yaml.md#schema-20-dependencies-grouped-by-source)。

## 相关文档

- [安装指令 v0.1（英文）](../INSTALL.md)
