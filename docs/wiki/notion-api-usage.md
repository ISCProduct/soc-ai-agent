# Notion API の使い方

このページは、SOC AI Agent の開発者とAIエージェントがNotionの仕様書を安全に検索・参照する方法を説明します。

## できることを確認した結果

2026-11-29、リポジトリ直下の `.env` にある `NOTION_MCP_APITOKEN` を使い、Notion REST APIを読み取り専用で確認しました。

- `GET /v1/users/me` — HTTP 200。トークン認証に成功。
- `POST /v1/search`（`SOCAIAGENT-727`、`page_size=10`）— HTTP 200。アクセス可能なNotionページを5件取得。
- 検索結果のSOCAIAGENT-753ページの子ブロック取得 — HTTP 200。本文ブロック11件を取得。

トークン自体はこの文書やコマンド出力に含めていません。ページの検索・読み取りができることを確認しました。作成・更新APIは試していません。

## REST API と Notion MCP の違い

`NOTION_MCP_APITOKEN` は、この環境ではNotion REST APIのBearerトークンとして使えます。環境変数名に `MCP` が入っていますが、トークンを置いただけでAI実行環境にMCPツールが追加されるわけではありません。

このリポジトリの `.cursor/mcp.json` は公式Notion MCPサーバーを指しています。CursorでMCPツールを使う場合は、CursorのMCP設定からOAuth接続してください。APIトークンでREST APIを使う方法と、MCPサーバーを接続する方法は別です。既存の案内は [`docs/mcp-resume-review.md`](../mcp-resume-review.md) を参照してください。

## セットアップ

1. リポジトリルートの `.env` にトークンを設定します。

   ```dotenv
   NOTION_MCP_APITOKEN=secret_or_ntn_token_value
   ```

2. `.env` はGit管理外です。トークンをソースコード、Markdown、ログ、チャット出力へ貼らないでください。`.env.example` や共有設定に実値を記載しないでください。
3. Notion側で対象ページをこのAPI統合に共有します。検索で見つからないページは、ページ共有・統合の権限を確認してください。

Notion APIはBearer認証と `Notion-Version` ヘッダーを使います。利用時は明示的なAPIバージョンを指定し、バージョン更新時は公式リファレンスを確認してください。現在の公式リファレンスには `2026-03-11` が掲載されています。

## ページを検索して読む

人間はNotionのページURLを指定できます。AIエージェントは、Backlogキーやページ名で検索し、検索結果からページIDを得て本文を取得します。

### implement-auto から自動で参照する

`$implement-auto`（Codex）、`/implement-auto`（Claude Code / Cursor）は、Backlogキーがあればこのキーを使ってNotionを検索します。課題担当者がBacklog本文へNotion URLを追記しなくても、`.env` の `NOTION_MCP_APITOKEN` が利用可能なら、REST APIで関連するPRDとDesignDocを探して読みます。課題キーが本文・プロパティで確認できるかを照合し、必要な子ページも読み取ります。

この手順は読み取り専用です。トークンが未設定、Notionの権限不足、検索結果の不足などで読み取れない場合は、各クライアントのNotion MCPまたはログイン済みブラウザーへフォールバックします。それでも仕様を特定できなければ、推測で実装せず、足りない情報を報告します。トークン値はスキル・チャット・ログ・PRに記載しません。

### 検索

`POST /v1/search` にJSONで `query` を渡します。検索語はページタイトルを対象にします。

```http
POST https://api.notion.com/v1/search
Authorization: Bearer <NOTION_MCP_APITOKEN>
Notion-Version: 2026-03-11
Content-Type: application/json

{"query":"SOCAIAGENT-753","page_size":10}
```

検索結果から、ページの `id`、`url`、`properties` 内で `type` が `title` のプロパティを取り出します。タイトルプロパティ名はページごとに異なることがあるため、`properties.Name` だけに決め打ちしないでください。

### ページ本文

検索結果のIDを使い、子ブロックを取得します。

```http
GET https://api.notion.com/v1/blocks/<PAGE_ID>/children?page_size=100
Authorization: Bearer <NOTION_MCP_APITOKEN>
Notion-Version: 2026-03-11
```

本文は `results` のブロックごとに `type` を見て読み取ります。一般的な文章は `rich_text[].plain_text`、見出しも対応するブロックの `rich_text` に入っています。`has_children=true` のブロックは、そのブロックIDを使ってさらに子ブロックを取得します。`has_more=true` の場合は `next_cursor` を `start_cursor` として次のページを取得してください。

AIエージェントは仕様確認時に、ページタイトル・Backlogキー・本文を照合し、PRDとDesignDocのどちらを読んだかを回答に記録します。検索結果が0件、または本文を取れない場合は、仕様を読めたものとして扱わず、権限やページIDを確認します。

## 人間がAPIを試す

`.env` はシェルスクリプトではないため、内容を確認せず `source .env` で実行しないでください。`.env` を読むときは、環境変数ファイルとして扱うツールか、次のように対象キーだけを読むPythonを使います。トークン値は表示しません。

```bash
python3 - <<'PY'
import json
from pathlib import Path
from urllib.request import Request, urlopen

token = None
for line in Path('.env').read_text(encoding='utf-8').splitlines():
    stripped = line.strip()
    if not stripped or stripped.startswith('#') or '=' not in stripped:
        continue
    key, value = stripped.split('=', 1)
    if key.strip() == 'NOTION_MCP_APITOKEN':
        token = value.strip().strip('"').strip("'")
        break
if not token:
    raise SystemExit('NOTION_MCP_APITOKEN が .env にありません')

request = Request(
    'https://api.notion.com/v1/search',
    data=json.dumps({'query': 'SOCAIAGENT-753', 'page_size': 10}).encode(),
    method='POST',
    headers={
        'Authorization': f'Bearer {token}',
        'Notion-Version': '2026-03-11',
        'Content-Type': 'application/json',
    },
)
with urlopen(request, timeout=20) as response:
    result = json.load(response)
    print(f'HTTP {response.status}: {len(result.get("results", []))}件')
PY
```

この例は検索結果の件数だけを表示します。レスポンス全体をログやチャットへ出す場合は、不要なページ内容やユーザー情報が含まれていないか確認してください。

## MarkdownをNotionへ作成する

リポジトリには [`scripts/notion/publish_page.py`](../../scripts/notion/publish_page.py) があります。このスクリプトはMarkdownからNotionページを作成しますが、現状はプロセス環境の `NOTION_API_KEY` または `NOTION_TOKEN` と、親ページIDの `NOTION_PARENT_PAGE_ID` を読みます。`.env` の自動読込や `NOTION_MCP_APITOKEN` という変数名には対応していません。

利用する場合は、環境変数を安全にプロセスへ渡せるローカルのdotenvローダーやシークレット管理機能を使います。`.env` の自動読込はしません。環境変数が準備できたら、スクリプト向けの別名と親ページIDを指定します。親ページは統合に共有済みのページIDにしてください。

```bash
NOTION_API_KEY="$NOTION_MCP_APITOKEN" \
NOTION_PARENT_PAGE_ID='<共有済み親ページID>' \
python3 scripts/notion/publish_page.py docs/wiki/example.md 'ページタイトル'
```

この操作はNotionにページを作成します。書き込みは、作成先と内容が決まった依頼に対してのみ実行してください。ページ作成に失敗した場合は、統合の `insert content` 権限と親ページ共有を確認します。

## エラーの見分け方

| HTTP応答 | 主な確認点 |
| --- | --- |
| `401` | トークンの値、失効、ヘッダー形式 |
| `403` | 統合の機能権限、読み取り・書き込みCapability |
| `404` | ページIDの誤り、ページが統合に共有されていない可能性 |
| `429` | レート制限。`Retry-After` を確認して待ってから再試行 |
| `200` で検索結果0件 | タイトル検索語、ページ共有、ページ名を確認 |

API認証・検索・ページ取得の仕様は[Notion API公式リファレンス](https://developers.notion.com/reference)を参照してください。
