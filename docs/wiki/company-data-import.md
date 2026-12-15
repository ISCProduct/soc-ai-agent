# 企業カタログ・関係データの更新

企業カタログと企業間関係は、ローカル・ステージング・本番で共通のCLIとCSV形式を使って更新します。CLIは初期状態ではdry-runで、環境を明示し、バックアップを作成しない限り書き込みません。

## 1. gBizINFO候補を生成する

gBizINFO APIの利用登録後に発行されたトークンを `GBIZINFO_API_TOKEN` 環境変数に設定して実行します。トークンの値をコマンド引数やチャット、ログに貼り付けないでください。

```bash
python3 automation/company_dataset/generate_gbiz_candidates.py \
  --target 40000 --output /secure/path/companies.csv
```

結果は社名検索で集めた法人候補です。日本に存在する全IT企業の確定リストではありません。AI検索APIは使いません。gBizINFO自体のAPIトークンは必要です。

候補CSVには社名検索で返る法人基本情報が入ります。事業概要・企業ホームページ・業種を補うには、gBizINFOのデータダウンロード画面から「基本情報」CSV（UTF-8、ZIP）を取得し、法人番号で照合します。基本情報CSVには事業概要と企業ホームページの項目がありますが、未登録の法人では空欄です。

```bash
python3 automation/company_dataset/enrich_gbiz_candidates.py \
  --companies /secure/path/companies.csv \
  --basic-info /secure/path/Kihonjoho_UTF-8.zip \
  --output /secure/path/companies-enriched.csv
```

この出力をDBへ投入し、各社の `main_business`・`website_url` を更新します。CSVに情報がない法人は既存値を消しません。

## 1.1 IT候補の確認区分

対象範囲の初期基準は、日本標準産業分類の **39 情報サービス業** と **40 インターネット附随サービス業**です。情報通信業の大分類 `G` だけでは、通信・放送・映像等も含むためIT企業と確定しません。[分類の公式説明](https://www.e-stat.go.jp/classifications/terms/10/04/4011)

```bash
python3 automation/company_dataset/classify_it_candidates.py \
  --candidates /secure/path/companies.csv \
  --enriched /secure/path/companies-enriched.csv \
  --output /secure/path/company-classification-report.csv
```

このレポートは作業優先度の自動仕分けで、公開・審査状態を変更しません。業種データが大分類 `G` までしかない会社、社名キーワードしか根拠がない会社は人手確認へ回します。

## 2. 関係の根拠をCSV化する

関係は開示資料や企業の公式情報で両社と関係を直接確認した行だけを `relations.csv` に入れます。1行に1関係とし、出典URL・資料名・章/ページ/見出しなど資料内の位置・関係を直接示す短い原文抜粋・基準日・取得日時を記録します。取込時にURLだけでなく、資料内位置と抜粋も必須検証します。未確認の行は `candidate` 等にしておくと取込時にスキップされます。関係が確認できない企業同士を推測で結ばないでください。

CSV列と検証条件の詳細は [company-data-import.md](../requirements/company-data-import.md) を参照してください。
初回に確認した公式根拠付きの関係データは `automation/company_dataset/verified_relations_initial.csv` にあります。再利用時は出典の公開状態・基準日を見直してから適用してください。

## 3. CSVを検証し、dry-runする

対象環境から安全に隔離したCSVを使います。最初にDB接続なしで形式検証し、その後dry-runで対象ホスト、DB名、登録・更新・スキップ・矛盾件数を確認します。

```bash
cd Backend
go run ./cmd/import-company-dataset --companies /secure/path/companies-enriched.csv --relations ../automation/company_dataset/verified_relations_initial.csv --validate-only
go run ./cmd/import-company-dataset --companies /secure/path/companies-enriched.csv --relations ../automation/company_dataset/verified_relations_initial.csv --target local
```

ローカルの `APP_ENV` は `local` / `development` / `dev` / `test` のいずれかにします。CLIは `.env` を読みます。

## 4. 環境へ適用する

ステージング・本番ではDB接続情報を環境のSecret管理から注入してください。CLIは `APP_ENV=staging|production` の場合 `.env` を読みません。staging EC2 host 上でCLIを直接実行する場合のみ、root専用の `/opt/app/.env` を `--env-file` で明示できます。dry-runの接続先と件数を確認後、適用します。

```bash
# staging
APP_ENV=staging go run ./cmd/import-company-dataset --companies /secure/path/companies-enriched.csv --relations ../automation/company_dataset/verified_relations_initial.csv --target staging --allow-remote --apply --backup /secure/path/staging-before.json --backup-s3-key company-data-import-backups/staging/replace-with-unique-id.json

# production
APP_ENV=production go run ./cmd/import-company-dataset --companies /secure/path/companies-enriched.csv --relations ../automation/company_dataset/verified_relations_initial.csv --target production --allow-remote --confirm-production --apply --backup /secure/path/production-before.json --backup-s3-key company-data-import-backups/production/replace-with-unique-id.json
```

適用前に対象環境へDB migrationを適用します。`--target` と `APP_ENV` が不一致だと拒否されます。リモートDBには `--allow-remote`、本番書き込みには追加で `--confirm-production` が必要です。適用時は新規バックアップファイルが必須で、既存ファイルは上書きされません。

### GitHub Actions から実行する（推奨）

非公開RDSへ手元から直接接続せず、環境内でCLIを実行します。データパッケージは [releases](../../automation/company_dataset/releases/README.md) の形式にし、PRでレビューしてください。

1. 変更をdevelopへ反映し、通常のstagingデプロイとスモークを成功させる。
2. GitHub Actions の `Import company dataset` を選択し、refを `develop`、targetを `staging` にして `dry-run` を実行する。
3. 登録・更新・スキップ・矛盾件数を確認し、staging画面でも確認する。
4. 同じref/リリースIDで `apply` を実行する。適用前backupはS3の `company-data-import-backups/staging/` に保存される。
5. mainへリリース後、通常の本番デプロイ成功を確認してから、refを `main`、targetを `production` にして同じリリースIDをdry-runする。
6. 差分とstaging結果が一致することを確認し、productionのGitHub Environment承認を経てapplyする。production backupは `company-data-import-backups/production/` に保存される。

workflowはbranchとtargetの組合せを固定し、通常デプロイが同じcommitで成功していない場合は中止します。stagingでは一時的にrunnerのIPだけSSH許可し、処理後にルールを削除します。productionでは現在のbackend task definition・network configurationを使った一回限りのFargate taskを実行し、常駐サービスの desired count は変えません。

本番RDSはこのworkflowから起動しません。productionのdry-run/apply/restoreはRDSが `available` の時間帯に実行してください。停止中なら本番の運用手順で起動し、作業後の停止も通常の運用スケジューラに任せます。RDSが停止中の場合は接続前にworkflowが失敗します。

復元は同じworkflowで `restore` を選び、当該環境のbackup keyを指定します。復元は取込後に変更された行を条件付きでスキップします。import対象列だけでなく、企業行のimport対象外列の指紋と、関係の出資比率も比較します。DB読み込みエラーは成功扱いにせず、復元全体を中止します。

## 5. 条件付き復元

バックアップは作成時と同じ環境に対してのみ使用できます。適用後に人が変更した行は復元対象から外し、変更のない行だけを戻します。S3 backupはCLIから `--restore-s3-key` で直接復元できます。新規企業行は、取込後に別データが紐づいている可能性があるため復元時も削除せず、draft/provisionalのまま残します。出資比率を含む関係行は、取込後に変更されていないことを確認できた場合にだけ戻します。

```bash
APP_ENV=staging go run ./cmd/import-company-dataset --restore /secure/path/staging-before.json --target staging --allow-remote
APP_ENV=production go run ./cmd/import-company-dataset --restore /secure/path/production-before.json --target production --allow-remote --confirm-production

# S3 backupから復元（stagingは APP_ENV=staging と --target staging を指定）
APP_ENV=production go run ./cmd/import-company-dataset --restore-s3-key company-data-import-backups/production/replace-with-unique-id.json --target production --allow-remote --confirm-production
```

## 6. 有価証券報告書の「関係会社の状況」からの自動取り込み（SOCAIAGENT-1001）

EDINET の日次取り込み（クロールジョブ `edinet_daily`、`EDINET_API_KEY` が設定された環境だけ）が、有価証券報告書を取り込むときに「関係会社の状況」の表も読み、議決権の所有割合を資本関係として保存します。手動の実行手順はありません。

- 読む資料: 書類取得 API の `type=1`（インライン XBRL）の `OverviewOfAffiliatedEntitiesTextBlock` の表。CSV（`type=5`）は表のセルの区切りを前提にできないため使いません。`xbrlFlag=1` の書類だけが対象です。
- 比率: 「議決権の所有（又は被所有）割合」欄の合計値。`( )` の間接所有は内数なので足さず、`[ ]` の緊密者等は外数なので含めません。数字が1つに決まらない欄（`－`、内数だけ、数字が2つ、0以下・100超）の行は保存しません。
- 関係の向き: 連結子会社・非連結子会社は提出会社が親（`capital_subsidiary`）、関連会社は `capital_affiliate`。親会社（被所有）は相手が親の `capital_subsidiary`、その他の関係会社（被所有）は相手が親の `capital_affiliate`。区分と欄の「被所有」が食い違う行は保存しません。
- 相手の会社の突き合わせ: 表に法人番号は載らないため、社名の完全一致（全角・半角と空白の違いだけをそろえる）かつ、企業の所在地に表の住所欄の文字列を含む有効な企業が、ちょうど1社のときだけ結びます。決められない行（候補なし・2社以上・住所欄が空・所在地が空・提出会社自身）は保存しません。
- 出典: `source_type=edinet`、`source_url` は書類の PDF（無ければ閲覧ページ）、`source_title` は「有価証券報告書（YYYY年M月期） 関係会社の状況」、`source_locator` は書類 ID、`source_excerpt` は該当行の抜き出し、`source_as_of` は事業年度末（文章・数字と同じ基準）、`verification_status=verified`。事業年度末の無い書類は取り込みません。
- 上書きの優先順位: 関係の出典の確かさを3段階で扱います（`CompanyRelation.SourceRank`）。
  - 2: `verification_status=verified`（EDINET の取り込み、確認済み CSV の取り込み）
  - 1: 出典の手がかりがある行（`source_type` が `legacy` 以外、出典 URL・資料内の位置・抜粋・取り込み ID のどれかがある、シードの「（出所: 公開情報）」行）
  - 0: 出典の無い行（AI 推定・旧データ）

  段階が下の値では上書きしません。AI 推定の保存（`UpsertCapitalRelation`）は、同じ2社の間に段階1以上の資本関係があれば何も書かず、種別・向きの違う行も足しません。AI 推定で比率が分からない（NULL）ときは既存の比率を消しません。同じ段階どうしでは、基準日が古い値で新しい値を上書きしません。
- 冪等性: 同じ書類を何度流しても、(親, 子, 種別) ごとに1行を更新するだけで行は増えません。過去の書類を取り込み直すときは、`edinet_daily` の `progress_cursor` を戻して再実行します（文章・数字は本文が同じなら書き直しません）。
- 範囲外: 「大株主の状況」（この会社を誰が持っているか）は読みません。

## AIエージェント向けの運用規則

- 課題キーや依頼だけを根拠に実データを本番へ書き込まない。まず候補と出典を作り、dry-run結果を提示する。
- 「候補企業」と「IT企業として確認済み」を区別する。名前のキーワードだけで業種を確定しない。
- 会社の新規登録は暫定・draft・未確認状態を維持する。既存の手動審査や別ソースの値を上書きしない。
- 企業間関係は一次資料で確認できるものだけ登録し、出典を保持する。
- CSVとバックアップは機密性のある運用データとして保護する。環境の認証情報やAPIトークンを出力しない。
- 取込矛盾が1件でもある場合は全件適用を中止し、入力データを修正してdry-runからやり直す。
