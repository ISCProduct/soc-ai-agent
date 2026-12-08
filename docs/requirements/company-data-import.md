# 企業カタログ・関係データ取込仕様（ドラフト）

## 目的

公的な法人情報を基にIT企業候補を広げ、出典付きの企業間関係を登録・更新する。ローカル、ステージング、本番で同じCLI・CSV形式を使い、誤った環境への書き込みや既存の手動審査結果の上書きを防ぐ。

## 対象データ

1. 企業CSV: 法人番号、登記上の商号、所在地、業種候補、情報源URL、データ基準日。
2. 関係CSV: 関係種別、両社の法人番号、説明、根拠URL、資料名、基準日、確認状態。
3. gBizINFOの社名検索で得る40,000件は候補集合とする。APIに日本標準産業分類の企業検索条件がないため、キーワード候補を「確認済みIT企業」と誤表示しない。
4. EDINETの有価証券報告書、企業公式の開示など、関係を直接裏付ける資料のみを確認済み関係として取り込む。根拠が見つからない場合は関係を作らない。

## 操作仕様

- `Backend/cmd/import-company-dataset` を追加する。
- CSVは `--companies` と `--relations` で指定する。両方とも省略可能とし、単独投入もできる。
- 既定は読み取り専用のdry-run。作成・更新・スキップ・拒否件数と競合を表示する。
- `--apply` でのみDBへ書き込む。`--backup <new-file>` を必須にし、既存ファイルを上書きしない。
- `--restore <backup>` で適用対象だけを条件付きで戻す。適用後に人手で変更された行は戻さない。
- 法人番号で既存企業を照合する。名前だけの一致で自動統合しない。法人番号が無い行は拒否する。
- 新規企業は provisional/draft として登録し、公開審査状態を自動で公開へ変えない。
- 既存企業の自動更新は同一法人番号の公的な商号・所在地に限定する。手動由来の値は自動上書きしない。差分はdry-runに出す。
- 関係CSVは法人番号両端・許可された関係種別・HTTP(S)の根拠URL・資料内位置・直接の根拠抜粋・基準日・確認済み状態を検証する。根拠URLだけでは確認済みにできない。未確認行は有効な相関関係として登録しない。
- 接続先の `APP_ENV` と `--target` が一致することを要求する。本番書き込みには `--confirm-production`、非loopback接続には `--allow-remote` が追加で必要。
- DB認証情報は既存の環境変数/Secret管理から読む。CSV、引数、ログに秘密情報を出さない。
- 終了コードは入力不正・接続先不一致・DB失敗で非0にする。

## 候補CSV生成

`automation/company_dataset/generate_gbiz_candidates.py` は、gBizINFO API の社名検索から法人番号付きの候補CSVを生成する。gBizINFOのAPIトークンは `GBIZINFO_API_TOKEN` 環境変数から読み、CLI引数やログには出さない。OpenAI等の有料AI APIは使わない。gBizINFO利用登録と同APIトークンは必要。

```bash
export GBIZINFO_API_TOKEN='Secret管理から設定'
python3 automation/company_dataset/generate_gbiz_candidates.py --target 40000 --output /secure/path/companies.csv
```

この生成結果は候補であり、IT企業と確認済みではない。業種は空欄で出力し、登録後も暫定・draft・未確認として扱う。実在する法人を漏れなく集める保証や、候補数が4万に達する保証はない。

## CSV形式

### companies.csv

```csv
corporate_number,name,description,main_business,location,industry,website_url,source_type,source_url,as_of,fetched_at
1234567890123,サンプル株式会社,業務システムを開発,システム開発,東京都千代田区,情報サービス・SI,https://example.co.jp,gbizinfo,https://info.gbiz.go.jp/...,2026-12-01,2026-12-02T10:00:00Z
```

`description`、`main_business`、`registry_closed_on`、`is_active` は任意列。gBizINFOの基本CSVに情報がある場合だけ値を設定し、空欄での更新は既存値を消さない。`is_active=false` は登記閉鎖などソースが明示した場合だけ指定する。別ソース由来の企業プロフィールは保持し、公式な閉鎖情報だけは非アクティブ状態と閉鎖日を反映する。

### relations.csv

```csv
relation_type,parent_corporate_number,child_corporate_number,from_corporate_number,to_corporate_number,description,ratio,source_type,source_title,source_url,source_locator,source_excerpt,as_of,fetched_at,verification_status
capital_subsidiary,1234567890123,2345678901234,,,,,edinet,有価証券報告書,https://disclosure2.edinet-fsa.go.jp/...,関係会社の状況 p.7,提出会社が対象会社の議決権を100%所有,2026-06-30,2026-12-02T10:00:00Z,verified
```

資本関係は `parent/child`、事業関係は `from/to` のどちらか一組だけを使う。1行に複数の関係を詰めない。
`ratio` は資本関係の百分率（0–100）。事業関係では空欄にする。

## 環境ごとの利用例

```bash
cd Backend
# まずCSV形式だけ確認（DB接続不要）
go run ./cmd/import-company-dataset --companies ../data/companies.csv --relations ../data/relations.csv --validate-only
# 接続先を読み取り、変更計画を確認（dry-run）
go run ./cmd/import-company-dataset --companies ../data/companies.csv --relations ../data/relations.csv --target local
# ローカル適用。backupは新規ファイルとして作成される
go run ./cmd/import-company-dataset --companies ../data/companies.csv --relations ../data/relations.csv --target local --apply --backup /secure/path/local-before.json
```

ステージング・本番では対象環境の `APP_ENV` / `DB_*` を既存Secret管理から注入する。ローカル `.env` は `APP_ENV=staging|production` の場合読み込まない。最初に `--target staging` または `--target production` だけでdry-runし、対象ホスト・DB名・件数を照合する。

```bash
# ステージング: dry-runで接続先と計画を確認してから適用
APP_ENV=staging go run ./cmd/import-company-dataset --companies /secure/path/companies.csv --relations /secure/path/relations.csv --target staging
APP_ENV=staging go run ./cmd/import-company-dataset --companies /secure/path/companies.csv --relations /secure/path/relations.csv --target staging --allow-remote --apply --backup /secure/path/staging-before.json

# 本番: dry-runを確認後、本番への書き込みを明示して適用
APP_ENV=production go run ./cmd/import-company-dataset --companies /secure/path/companies.csv --relations /secure/path/relations.csv --target production
APP_ENV=production go run ./cmd/import-company-dataset --companies /secure/path/companies.csv --relations /secure/path/relations.csv --target production --allow-remote --confirm-production --apply --backup /secure/path/production-before.json

# 同じ環境の適用を条件付きで復元（適用後に人が変更した行は保護してスキップ）
APP_ENV=staging go run ./cmd/import-company-dataset --restore /secure/path/staging-before.json --target staging --allow-remote
APP_ENV=production go run ./cmd/import-company-dataset --restore /secure/path/production-before.json --target production --allow-remote --confirm-production
```

適用前には migration を対象環境へ適用しておく。バックアップとCSVにはデータが含まれるため、アクセス制限した保管場所を使う。実装時点では各環境への実データ適用は行っていない。

## データベース

- `company_relations` に根拠の出典種別、URL、資料名、基準日、取得日時を保存する。
- `company_relations` に出典の章・ページ等の位置と関係を直接示す短い抜粋も保存する。抜粋は公開されている一次資料から採り、要約やAI推測を根拠欄に入れない。
- up/down migrationを対で追加し、`atlas.sum` を更新する。
- 既存関係の行はmigrationで有効状態や説明を変更しない。

## 検証

- テーブル駆動テスト: 法人番号形式、重複法人番号、関係種別、端点組、URL、日付、未確認状態、環境ターゲット、復元CAS。
- DB統合テスト: dry-runは書かない、同一入力の再実行で重複しない、手動値を保持、バックアップ復元。
- 実装時に確認するコマンド: `cd Backend && go test ./cmd/import-company-dataset`、`make migrate-hash`、必要に応じてmigration lint。

## 制約

- 公的な業種統計の企業数と本ツールの候補件数は一致しない。候補が40,000件に達しても、業種実態の確認なしに「IT企業40,000社」とは表示しない。
- 公的な関係情報が存在しない法人には関係を作らない。すべての会社に連携情報があるという保証はしない。
- 検索順位や社名キーワードだけで資本・取引関係を判定しない。
