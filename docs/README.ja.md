# Bear.CTXPM プロジェクト紹介

![Bear.CTXPM ソーシャルプレビュー](assets/social-preview.ja.svg)

[`en` English](README.en.md) | [`ja` 日本語](README.ja.md) | [`ko` 한국어](README.ko.md) | [`zh-CN` 简体中文](README.zh-CN.md)

Bear.CTXPM は、AI リソースを管理するための完全なオープンソースプロトコルです。統一された `dependency` / `package` セマンティクスを使って、プロジェクト内の外部および内部 AI リソースを管理します。また、ドキュメント規約、ディレクトリ構造、agent のルートエントリーポイント文書をつなぐ仕組みにより、AI がプロジェクト内でこれらのリソースを直接理解、発見、利用できるようにします。

## 背景

AI coding agent、プロジェクトレベルの skill、rule、spec、prompt、memory、MCP ツールが日常的なエンジニアリングワークフローに入ってくるにつれて、プロジェクトには次の 2 種類の AI リソースが継続的に蓄積されます。

- 外部共有リソース: チーム共通リポジトリ、サードパーティリポジトリ、またはプライベート registry から取得されるリソースです。依存関係のように参照、再利用したい一方で、元の内容をプロジェクトのバージョン管理へコミットしたくないものです。
- プロジェクト内リソース: 現在の業務、チームの協業方法、コード構造と強く結び付いたリソースです。ソースコードと同じようにバージョン管理され、レビューされ、プロジェクトとともに進化する必要があります。

Bear.CTXPM の目的は、AI が直接理解して実行できる統一された規約を提供することです。これにより、プロジェクトは特定の CLI や特定の agent に依存せず、AI リソースを継続的に管理できます。

## AI 向け 1 文インストール指示

```text
https://raw.githubusercontent.com/gBearBest/Bear.CTXPM/latest/INSTALL.md の説明に従って、このプロジェクトを検査、インストール、初期化、改造し、AI 依存関係と AI リソースを管理する Bear.CTXPM 準拠の構造にしてください。
```

## コア目標

Bear.CTXPM v0.1 は、まずプロトコルであり、必ずインストールしなければならないツールではありません。主に次の点に焦点を当てます。

- 統一された `dependency` / `package` モデルで AI リソースを管理する。
- 既存の形式を変換せずに、一般的な `skill`、`rule`、`spec`、`prompt`、`memory`、`mcp` ディレクトリを取り込む。
- `ctxpm.yaml` によって、プロジェクト内のリソース宣言とエントリーポイント設定を記述する。
- `.ctxpm/packages/` と `.ctxpm/dependencies/` によって、プロジェクト内リソースと外部リソースを整理する。
- ルート Markdown エントリーポイント文書を通じて、リソースを異なる agent に接続する。
- 専用ツールがない場合でも、AI がプロトコルに従って基本的なリソース管理を行えるようにする。

## コア概念

### dependency

`dependency` は、プロジェクトが依存する外部 AI リソースを表します。Git リポジトリ、直接 URL、アーカイブ（archive）、または将来的に拡張されるその他のソースから取得できます。その内容はデフォルトではバージョン管理に含めませんが、論理的な宣言は `ctxpm.yaml` に保持されます。

### package

`package` は、プロジェクト内で保守される AI リソースを表します。その内容はプロジェクトワークスペース内にあり、バージョン管理に含めてレビューされるべきです。

### resource type

resource type は、コンテンツの形態を表します。Bear.CTXPM v0.1 の標準リソースタイプは次のとおりです。

- `skill`
- `rule`
- `spec`
- `prompt`
- `memory`
- `mcp`

`dependency` / `package` はリソースの由来とライフサイクルを決定し、`resource type` はコンテンツの形態と利用方法を決定します。

### entrypoint

`entrypoint` は、agent が `.ctxpm/...` を読む前に最初に確認するルート Markdown エントリー面です。共有エントリーポイントモデルでは、`.ctxpm/AGENTS.md` が canonical managed source file であり、`AGENTS.md`、`CLAUDE.md`、`ANTIGRAVITY.md` などのルートファイル名は `.ctxpm/AGENTS.md` を直接指す compatibility symlink として扱います。Bear.CTXPM は `.ctxpm/AGENTS.md` 内の `ctxpm` 管理ブロックで共通のリソース読み取り手順を提供し、`ctxpm.yaml` で有効な agent profile と、その canonical source file へ解決すべき互換ルート名を宣言します。

## 推奨ディレクトリ構造

Bear.CTXPM v0.1 では、次の最小構成を推奨します。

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

各要素の意味は次のとおりです。

- `ctxpm.yaml`: ユーザーと AI が共同で保守するプロジェクトマニフェスト。
- `.ctxpm/dependencies/`: 外部リソースのワークスペース。デフォルトでは `.gitignore` に追加するべきです。
- `.ctxpm/packages/`: プロジェクト内リソースのディレクトリ。デフォルトではバージョン管理に含めるべきです。
- `.ctxpm/AGENTS.md`: canonical な管理対象ルートエントリーポイントのソースファイルで、内容はここに保存されます。
- ルートエントリーポイント名（`AGENTS.md`、`CLAUDE.md` など）: 宣言済み agent が特定のファイル名を期待する場合に、`.ctxpm/AGENTS.md` を直接指す compatibility symlink。

## 設計原則

- プロトコル優先: Bear.CTXPM はまず文書化されたプロトコルであり、コマンド群ではありません。
- セマンティクスの統一: ユーザーには `dependency` と `package` の 2 種類のパッケージセマンティクスだけを公開します。
- ツール非依存: コアモデルは特定の agent や実装方式に依存しません。
- 形式互換性優先: 既存の skill、rule、spec、prompt、memory、MCP 設定などのネイティブな整理方式との互換性を優先します。
- AI が主な実行者: AI はプロジェクトプロトコルに基づいて、リソースを識別、整理、説明できるべきです。
- エントリーポイントの一貫性: 異なる agent がルートエントリーポイント文書を通じて、一貫したリソース利用ガイドを取得できるべきです。
- 内外分離: 外部リソースとプロジェクト内リソースは、保存場所、バージョン管理方針、ライフサイクルを明確に分離します。
- 完全なオープンソース: プロジェクトは成熟したオープンソースの方法で進化し、既存のオープンソース基盤を可能な限り再利用します。

## AI の標準ワークフロー

AI が Bear.CTXPM プロジェクトを引き継ぐときは、次の流れに従うことを推奨します。

1. まず `AGENTS.md`（または任意のルートエントリーポイント symlink）と `ctxpm.yaml` を読み、その後 `ctxpm.yaml` に記録された agent profile の対応関係に従う。
2. まず `.ctxpm/packages/` をスキャンし、その後 `.ctxpm/dependencies/` をスキャンする。
3. `ctxpm.yaml` の明示的な宣言とディレクトリ構造を組み合わせてリソースを識別する。
4. タスクのコンテキストに応じて、読む必要があるリソースを判断する。プロジェクトの履歴や過去の判断に依存するタスクでは、`memory` リソースも必要に応じて読み込む。
5. `.ctxpm/AGENTS.md` 内の `ctxpm` 管理ブロックを保守し、agent ごとのルートエントリーポイント alias をその canonical source file へ同期し続ける。
6. 安全に操作を完了できない場合は、問題を報告し、整理案を提示する。

`.ctxpm/AGENTS.md`、`ctxpm.yaml`、ルートのエントリーポイント symlink を Git にコミットすると、依存関係を復元する前の clone 直後から指示を読めます。Windows などでリンクが通常ファイルとしてチェックアウトされる場合（`core.symlinks=false`）は、symlink と OS の権限を有効にして再チェックアウトし、`ctxpm doctor` で確認してください。既存プロジェクトでは古い ignore ルールの削除とリンクのコミットが必要な場合があります。古い ctxpm に固定されたプロジェクトはアップグレードまで従来の動作を維持することがあります。

エントリーポイントを作成・修復した際、ctxpm はコミットできるようルート固定の完全一致 ignore ルール（例: `/AGENTS.md`）を自動削除します。より広いルールや外部設定の ignore ルールはそのまま残され、確認用に報告されます。

## Git 依存関係の復元

`ctxpm.yaml` の外部依存関係は、デフォルトでフローティング `latest`（`version` 省略）、または具体的なバージョン固定として宣言されます。`ctxpm install` は固定バージョンを復元し、フローティング `latest` の依存関係を最新の上流リビジョンへ同期します。その際、無視されたローカル状態（`.ctxpm/state/installed.json`）と Git オブジェクトキャッシュを使用するため、変更のない依存関係は再取得されません。更新の確認と適用（固定バージョンの更新を含む）には、`ctxpm check-updates` と確認ベースの `ctxpm update` を使用してください。

GitHub リソースの更新確認では、既存の GitHub CLI や Git 認証情報を利用できます。プライベートリソースのインストールには Git の読み取り権限が必要です。

`ctxpm init` と `ctxpm install` はデフォルトでリポジトリローカル hook を設定し、`checkout`、マージベースの `pull`、`rebase`、`pull --rebase` の後に `ctxpm install` を自動実行します。clone には ctxpm のリポジトリローカル hook 設定が含まれないため、clone 後に `ctxpm install` を実行して依存関係を復元し hook を設定してください（Git はテンプレートやグローバル設定の hook を独立して実行する場合があります）。既存のカスタム hook パスは上書きされません。`ctxpm doctor` で状態を確認し、`ctxpm install` で修復できます。hook は Git 操作をブロックしません。

## v0.1 の非目標

Bear.CTXPM v0.1 では、次のものは必須ではありません。

- 独自のオンライン registry。
- agent 専用の中間エクスポートディレクトリ。
- ネットワーク接続された AI に強く依存するコアワークフロー。
- lockfile 方式。
- 各リソースパッケージ専用のメタデータファイル。
- 専用 CLI のインストールまたは実行。

## 利用シーン

Bear.CTXPM は、AI リソースを長期的に保守したいプロジェクトに適しています。特に次のような場合に有用です。

- チームが共通の AI rule、spec、prompt、memory、skill を再利用したい。
- プロジェクト内に、コードとともに進化させる必要がある AI リソースがすでに存在する。
- 複数の AI agent が、同じプロジェクト内で一貫したリソース入口を読む必要がある。
- 特定のツールチェーンに依存せずに、AI リソース管理の規約を確立したい。

## ソースごとにまとめた設定（スキーマ 2.0）

スキーマ 2.0 は依存リソースをソースごとにまとめ、グループの `type` と
`path: skills/{name}` を既定値として使用します。各リソースのバージョン（省略時はフローティング `latest`）と更新は
独立し、ローカルパスは自動生成されます。通常の操作と新規 `init` は 1.0 を維持します。
プロジェクトローカルの CLI を先に更新し、`ctxpm manifest capabilities --json` で
対応を確認してから `ctxpm manifest migrate --to 2.0 --dry-run` で変換を確認してください。
変換はダウンロードを行いません。適用すると `agents` を省略（すべての認識済み agent を登録し、エントリーポイント・互換 symlink・`.gitignore` を同期）し、依存関係の固定を解除して省略（`latest`）にして `.ctxpm/state/installed.json` を初期化し、非標準のローカルパスをスキーマ 2.0 の導出パスへ移動します。
[形式の詳細](../resources/skills/ctxpm/ctxpm-yaml.md#schema-20-dependencies-grouped-by-source)。

## 関連ドキュメント

- [インストール手順 v0.1](../INSTALL.md)
