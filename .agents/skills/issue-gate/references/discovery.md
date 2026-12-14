# 自動調査の手順（ユーザーに聞く前に）

調べられることは聞かない。読んだ範囲と読めなかった範囲をレポートに書く。

## 1. リポジトリ状態

```bash
git remote get-url origin; git rev-parse --abbrev-ref HEAD; git rev-parse HEAD
git worktree list; git status --short | head -30
```

## 2. 規約と正本の場所

- `CLAUDE.md` / `AGENTS.md` / `README*` / `docs/` 配下の索引（例 `docs/wiki/`）
- 起票先とテンプレート: `G resolve-issue --repo .` が返す /issue 手順書を**必ず読む**（起票先が GitHub か Backlog か、ラベル・テンプレート・禁止事項）
- PRD・DesignDoc・仕様書の正本: リポジトリ内か外部（Notion 等）か。同名資料が複数あれば、更新日・承認状態・/issue 手順書の記述から正本を決め、決められなければ質問する
- 開発フロー（ブランチ戦略・フェーズ定義・ロードマップ）

## 3. 既存の課題・PR（重複と依存）

- GitHub: `gh issue list --state all --search "<キーワード>" --limit 30`、`gh pr list --state all --search "<キーワード>" --limit 30`
- Backlog 等の外部トラッカーがある場合はその API / コネクタで検索（読み取りのみ）
- 同じ問題を扱う Open/Closed の課題、進行中 PR、過去に却下された経緯を確認する

## 4. ソースコード

- 変更対象の入口（ルーティング・ハンドラ・画面）から処理を端まで追う。Serena MCP があれば参照追跡に使う
- インターフェース、データフロー、状態遷移、権限判定、テストの有無
- 資料と実装が食い違ったら、どちらが正しいかを勝手に決めない。承認済みの仕様と意思決定を探し、無ければ質問する

## 5. 記録

```bash
G hash-docs <ID> <読んだリポジトリ内資料...>
G record <ID> --key context --json '{"product":"...","phase_project":"...","phase_feature":"...","sources":[...],"unread":[...]}'
```

外部資料（Notion 等）はハッシュを取れないので、URL と最終更新日時を `context.sources` に残す。
