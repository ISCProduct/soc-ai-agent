---
name: system-audit
description: いまのシステムに問題が無いか（稼働・CI・作業ツリー）と、UI/UX で直すべき所を点検し、見つかった改善候補を issue-gate で監査して、PASS したものだけ /issue の手順で Backlog に起票する。明示的に /system-audit（Codex は $system-audit）と呼ばれたときだけ使う。
argument-hint: "[system|ui|all] [--no-issue]"
disable-model-invocation: true
---

# システム点検 → UI/UX 監査 → issue-gate → 起票 (`/system-audit`)

引数: 呼び出し時に一緒に書かれた語（Claude Code では `$ARGUMENTS`）。
- `system` … 1 の稼働点検だけ / `ui` … 2 の UI/UX 監査から / 省略・`all` … 全部
- `--no-issue` … 3 の報告で止める（issue-gate も起票もしない）

**この手順では、コード・ドキュメントを変更しない。マージ・デプロイ・インフラ変更もしない。** 起票は 4 で issue-gate が PASS を出したものだけ。

## 1. 稼働点検（読み取りのみ）

独立したものは1回のツール呼び出しにまとめて並列に取る。

- 作業ツリー: `git status -sb`、`git diff --stat`、紛れ込んだファイル（シェルのリダイレクト跡など）が無いか。未追跡のファイルを差分が参照していないか（そのまま commit するとビルドが壊れる）。
- ローカル検査: 変更のある Go パッケージだけ `go build ./... && go vet <pkg> && go test <pkg>`（`Backend/` で）。フロントに変更があれば `cd frontend && npm run lint`。
- CI: `gh run list --branch develop --limit 6` と `--branch main`。直近3日の失敗を名前ごとに数え、失敗したものは `gh run view <id> --log` から `##[error]` の直前を読んで原因を書く（`--log-failed` は checkout の後始末しか出ないことがある）。
- 疎通: `curl` で `https://stg.shukatsu-ai.jp/api/healthz` と `https://shukatsu-ai.jp/api/healthz`（`staging.shukatsu-ai.jp` は別ホストで常に 503 なので見ない）。
- AWS（AWS の MCP が使えるときだけ。読み取りのみ、`ap-northeast-1`）: ECS の各サービスの desired/running・rollout・直近イベント、ALB の直近24時間の `HTTPCode_Target_5XX_Count` / `HTTPCode_ELB_5XX_Count` / `RequestCount`、ALARM 状態のアラーム。`TargetTracking-…-AlarmLow` はオートスケールの縮小用なので異常ではない。
- 値の扱い: `.env`・Secrets・plan の値は出さない。キー名と「設定あり/なし」だけ書く。

## 2. UI/UX 監査（読み取りのみ）

基準は `.claude/skills/school-career-ui-design/SKILL.md`。先に全部読む。

1. 重複除外の材料を集める: `gh pr list --state open --limit 60 --json number,title,baseRefName,isDraft`。
2. 次の3観点を**サブエージェントで並列に**監査する（サブエージェントが使えない CLI では順に行う）。各担当には「読み取りのみ」「基準ファイルを先に全部読む」「上の PR 一覧と `gh issue list --state open --search` で重複を除外する」「最大10件・根拠の弱いものや好みは出さない」を渡す。
   - 学生向け画面（`frontend/app` の学生画面と関連 components）: 次にやることが上部で分かるか、Loading/Empty/Error、システム用語、AI 生成物の見せ方、破壊的操作、375px
   - 教員・管理者・企業ポータル（`frontend/app/admin`・`company-portal`）: 要フォロー学生が最初に分かるか、一覧の列と検索、失敗の握りつぶし、削除確認、フォーム
   - 横断（frontend 全体を grep で数える）: aria-label の無いアイコンボタン、onClick 付き div、色だけの状態表現、直書きの色・余白、mobile 分岐の無い表、スピナーだけの Loading
3. 各候補は「タイトル / 対象 file:line / 現状（確認した事実。推測は推測と書く） / 利用者への影響 / 直し方の方向性 / 受け入れ条件 Given/When/Then / 重要度 / 重複確認」で受け取る。主張は file:line を自分で開いて確かめ、確かめられないものは落とす。

## 3. 報告（1回だけ）

途中経過は出さず、全部終わってから1回でまとめる。

- 稼働: 正常なものは1行、問題は「何が・どこで・影響・次の一手」。
- UI/UX: 重要度順の表（タイトル・対象・重要度・重複確認の結果）。対応中 PR と重複して除外したものも1行ずつ。
- `--no-issue` ならここで終える。

## 4. issue-gate で監査 → PASS だけ起票

改善候補（重要度 高・中。低はまとめて1件にするか見送る）を issue-gate にかける。
**このコマンドを利用者が明示的に呼んだこと自体を、issue-gate の明示呼び出しとして扱う。**

- 手順は `.agents/skills/issue-gate/SKILL.md` をそのとおりに実行する（`G` = `python3 ~/.agents/skills/issue-gate/scripts/gate.py`。無ければ `.agents/skills/issue-gate/scripts/install.sh` の案内を出して 3 で止める）。
- 関係の深い候補は1つの監査にまとめてよい（承認対象 JSON の `issues` に複数入れる）。関係の無いものは別監査にする。
- 判定が HOLD / DEFER / REJECT のものは起票しない。理由を報告に書く。
- PASS のものは issue-gate 手順 9 の最終承認を取る。利用者が以前から「PASS したものは確認なしで起票してよい」と言っている場合は、その発言の原文と日付を `G approve --evidence` に入れて確認を省いてよい。
- 起票は issue-gate 手順 10 のとおり `G resolve-issue --repo .` が返す手順書（このリポジトリでは `/issue`：Backlog 起票 + Notion 仕様書）を読んで実行する。`gh issue create` は使わない。

守ること:
- 公開リポジトリなので、セキュリティ上の弱点・実データ・顧客情報は Backlog 本文に書かず、非公開の Notion に書く。
- Backlog 本文に規模（Lite/Standard/Full）を書かない。規模は Notion のプロパティだけ。
- 起票後に「課題キー・タイトル・URL」と、起票しなかった候補とその理由を一覧で報告する。
