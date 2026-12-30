---
description: PRD / DesignDoc / 仕様書を Notion に作り Backlog へ起票する
argument-hint: <実装したい機能やバグの概要>
---

## GitHub Workflow Commands

### 1. Issueの作成 (`/issue`)

ユーザーの指示から **PRD（要件）**・**DesignDoc（設計）**・**仕様書（一体型サマリ）** を生成し、**Notion に正本として作成**したうえで GitHub Issue を作る。
フォーマット正本: `docs/notion/prd-designdoc-format.md`

**Usage:** `/issue [実装したい機能や修正したいバグの概要]`

**Notion 宛先（このリポジトリ専用）:**

| | URL / ID |
| --- | --- |
| PRD DB | https://www.notion.so/f1d127bd13f94a3eb93fead33295ceda (`collection://ddf4c444-8ea3-4801-9faa-3e08afb6b660`) |
| DesignDoc DB | https://www.notion.so/3e6d1367035349a89b97f2237d0c04d8 (`collection://d00a06cd-426e-4b0d-a4d5-efe7671ed1ea`) |
| 仕様書 DB | https://www.notion.so/c549dd81990e468bbbd75db7cfa569f5 (`collection://d2d48cc6-2a7d-45e6-a6d2-9ac794778fcb`) |
| PRD テンプレート | https://www.notion.so/3d56ce9f823a81fdb742d509445aef29 |
| DesignDoc テンプレート | https://www.notion.so/3d56ce9f823a81bf94b0f0d44c6a8dc7 |
| 仕様書テンプレート | https://www.notion.so/3d66ce9f823a812bbfbdd7ec0ffc6e88 |

**フォーマット優先順位:** 上記【テンプレート】ページと `docs/notion/prd-designdoc-format.md` を正とする。新規フォーマットを発明しない。仕様書は既存 #1095 一体型（概要 / PRD / DesignDoc / 参照 / UI）を踏襲。

---

**Execution Workflow:**

1. **規模の決定**（Lite / Standard / Full。不明なら Standard）
2. **不足情報の確認**（ロール・成功指標・スコープ外）
3. **確認** … 要約とメタ（タイトル・`カテゴリ`・`種別`）を提示し、**承認後**に Backlog / Notion 作成へ進む

   GitHub のラベルは承認項目に入れない。`backlog-to-github-issue.yml` が作る Issue は
   title / body だけでラベルを付けないため、承認しても反映先が無い。
   トリアージは Backlog の `種別` と Notion の `カテゴリ` で持つ。
4. **Backlog 課題を作成**（番号採番のため先に作る。`SOCAIAGENT-N` は即座に得られる）

   起票先は **Backlog**。GitHub Issue は `backlog-to-github-issue.yml` が
   15分ごとのポーリングで作る（タイトルは `[SOCAIAGENT-N] ...`）。
   `gh issue create` で直接作らない。両方から作ると二重に課題ができる。

   認証情報は `.env` の `BACKLOG_SPACE_ID` / `BACKLOG_PROJECT_KEY` /
   `BACKLOG_API_KEY`。`load_backlog_env` が未設定時に `.env` から読むので
   export は不要。

   `bl_request` は汎用の HTTP ヘルパーで、課題作成の payload は補わない。
   Backlog の課題追加 API は `projectId` / `summary` / `issueTypeId` /
   `priorityId` が必須なので、次の順に解決する。

   ```python
   import sys; sys.path.insert(0, ".github/scripts")
   from backlog_client import load_backlog_env, resolve_bl_base, bl_request

   api_key, space_id, proj_key, domain = load_backlog_env()
   base, host = resolve_bl_base(space_id, api_key, domain)   # base に /api/v2 を含む
   proj  = bl_request(base, api_key, "GET", f"/projects/{proj_key}")
   types = bl_request(base, api_key, "GET", f"/projects/{proj_key}/issueTypes")
   # 優先度は /priorities（高=2 / 中=3 / 低=4）。不明なら 中。
   payload = {
       "projectId": proj["id"], "summary": "...", "description": "...",
       "issueTypeId": next(t["id"] for t in types if t["name"] == "開発要望"),
       "priorityId": 3,
   }
   # 期限（dueDate: "YYYY-MM-DD"）を付けるときは、同じ月の「YYYY年M月リリース」を milestoneId に入れる。
   # 無ければ作る（startDate=月初 / releaseDueDate=月末）。期限なしならマイルストーンは付けない。
   due = None
   if due:
       payload["dueDate"] = due
       vers = bl_request(base, api_key, "GET", f"/projects/{proj_key}/versions")
       name = f"{due[:4]}年{int(due[5:7])}月リリース"
       v = next((v for v in vers if v["name"] == name), None)
       if v is None:  # 月の作り方: POST /projects/{key}/versions name / startDate / releaseDueDate
           raise SystemExit(f"マイルストーン {name} が無い。先に作る")
       payload["milestoneId"] = [v["id"]]
   # カテゴリ（機能領域）は GET /projects/{key}/categories から選び categoryId=[id] で付ける。
   # 担当者は必ず付ける（空のまま起票しない）。既定は大橋和幸（GET /projects/{key}/users の id。2505302）。
   # 引数やユーザーの指示で別の人が決まっていればその人。
   payload["assigneeId"] = 2505302
   res = bl_request(base, api_key, "POST", "/issues", payload)
   # res["issueKey"] が SOCAIAGENT-N。親子にする場合は parentIssueId を渡す。
   ```

   **パスに `/api/v2` を付けない。** `resolve_bl_base` が返す `base` に含まれており、
   二重になると `Undefined resource` で 400 になる。
5. **Notion Markdown** … `notion://docs/enhanced-markdown-spec` を確認してから本文を書く
6. **PRD を PRD一覧へ作成**（テンプレート見出しに従う）
7. **DesignDoc を DesignDoc一覧へ作成**し、PRD と Relation 相互リンク
8. **仕様書を仕様書一覧へ作成**（【テンプレート】仕様書の見出し。PRD/DesignDoc の要約を一体型で載せる。詳細の重複は避け、詳細版 Notion へのリンクを参照に置く）
9. **Backlog 課題の説明を書き戻す**（各セクションは Notion URL のみ）

   GitHub Issue 側は同期で本文も入るため、個別に `gh issue edit` しない。
   同期前に GitHub Issue を触ると、次のポーリングで上書きされる。

```markdown
## 概要
{{description}}

## PRD

{{prd_url}}

## DesignDoc

{{designdoc_url}}

## 仕様書

{{spec_url}}
```

10. **書き戻し** … 3ページとも `Issue番号` / `GitHub` / `Name`（`#N ` 先頭）/ `Backlogキー` を更新。`ステータス` がある DB（PRD / DesignDoc）は `承認済み`

    - **`Backlogキー`**: 手順4で得た `SOCAIAGENT-N` をそのまま入れる。
    - **GitHub の Issue 番号がまだ振られていないとき**（同期は15分ごとの設定だが、実際には1日に数回しか動かないことがある）は、空欄のまま終えない。
      - `GitHub` 欄に `未採番（Backlog→GitHub 同期待ち）` と書く。`Issue番号` は数値欄なので空のままにする。
      - `Name` は `[SOCAIAGENT-N] ...` のままにする。`#N` は番号が振られてから付ける。
      - 完了報告にも「GitHub Issue は未採番」と書き、採番されたら `Issue番号` / `GitHub`（Issue の URL）/ `Name`（`#N ` 先頭）を書き戻す。
      - 急ぐときは `gh workflow run backlog-to-github-issue.yml --ref main` で同期を手動で動かしてよい。
      - Backlog キーが無い、または複数ある場合も、`GitHub` 欄に `未採番（Backlogキーなし）`・`未採番（Backlogキーが複数）` と理由を書く。
    - **`ステータス` は `承認済み`**。`レビュー中` にしない。起票まで進んだ時点で内容は合意済みであり、`レビュー中` のまま誰も動かさないため、実際に全件が止まっていた。
    - `完了` にするのは **main へ昇格した後**。`/pr` は `develop` 宛てなので、
      develop へ入っただけでは release / main のレビューと本番反映が残っている。
      develop マージ時点では Backlog 側が `ステージング環境反映` になるのに合わせる。

**禁止・注意:**
- Notion 作成を飛ばして Issue に全文を載せない
- 仕様書だけ作って PRD/DesignDoc を省略しない（3点セット）
- migrations up/down 必須・AutoMigrate 禁止を DesignDoc/仕様書に明記
- whats-new 非掲載は PRD / 仕様書のロールアウトに書く
