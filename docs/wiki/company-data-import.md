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

## 1.0 上場企業を法人番号の一覧から候補にする

社名のキーワードで集める 1. の候補には、社名に「ソフト」「システム」などを含まない企業（有名な Web 系・SaaS 企業など）が入りません（SOCAIAGENT-848 の調査）。上場企業は、社名を見ずに EDINET コードリスト（金融庁）から法人番号で集めます（SOCAIAGENT-1036）。

```bash
# コードリストは https://disclosure2dl.edinet-fsa.go.jp/searchdocument/codelist/Edinetcode.zip から取得する
python3 automation/company_dataset/generate_listed_candidates.py \
  --edinet-zip /secure/path/Edinetcode.zip \
  --industry 情報・通信業 --industry サービス業 \
  --output /secure/path/listed.csv
```

- 上場区分が「上場」で、法人番号のある提出者だけを候補にします。`--industry` は EDINET の「提出者業種」で絞ります（複数指定できる。省略すると上場企業すべて）
- 業種（`industry`）には「提出者業種」をそのまま入れます。公的な分類なので、社名から推定する 1. の候補と違い空欄にしません
- 出典は `source_type=edinet`、`source_url` はコードリストの URL です
- 上場していない企業は、法人番号の一覧（1 行 1 件、`#` からはコメント）を `--numbers` で渡すと足せます。社名・所在地は gBizINFO から法人番号で引くので、`GBIZINFO_API_TOKEN` が必要です。見つからなかった法人番号は最後に表示します
- 出力は 1. と同じ列なので、そのまま下の取込（dry-run から）に渡せます
- 取込は、DB にある企業の `source_type` が CSV の行と違うとき、その行を飛ばします。そのため、すでに gBizINFO 由来（`gbizinfo`）で入っている企業には、この CSV（`edinet`）を取り込んでも EDINET の業種は付きません。新しい企業は作られます。dry-run の「取込計画」の行では、こうした企業は企業の「スキップ」の数に入ります（`source_type` が補完で `gbizinfo+scrape` などに変わった企業も同じです）
- `--numbers` で gBizINFO に問い合わせている途中に、404 以外の誤り（429・5xx など）が出ると、そこで止まり、それまでに引いた分も出力しません。件数の多い一覧は分けて流してください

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

## 2.1 IR・プレスリリースから資本関係の比率を取り込む（未確認）

有価証券報告書を出していない会社の出資比率は、企業の公式サイトの IR ページ（グループ会社一覧など）やプレスリリース（子会社化・資本提携のお知らせ）にしか載っていないことが多いです。これを AI で取り出し、**未確認**（`verification_status=unverified`）として保存するクロールジョブがあります。人が確認して確認済みにするまでは、確認済みの関係とは区別されます。

- 実行: 管理 API でクロールソースを `target_type=ir_capital_relations` で作り、`POST /api/admin/crawl-sources/:id/run` または定期実行で動かします。自動では作られません。**定期実行にする場合は、バッチの費用の上限 `CRAWL_BATCH_MAX_COST_USD` を必ず設定してください**（既定は上限なし）。
- 前提: 国税庁 法人番号システムの `HOUJIN_BANGOU_APP_ID`。相手の会社を特定できないため、未設定ならジョブは失敗で終わります（AI は呼びません）。
- 読む会社: 公式サイトURLの出所（`field_sources.website_url`）が gBizINFO・法人番号・EDINET の会社か、出所の記録が無く審査済み（`is_verified`）かつ公開中の会社だけです。企業ポータルで企業が変えたURL（出所 `portal`）、求人サイトのクロール・管理のグラフ取込で入ったURL（出所 `job_site`）、AI 推定のURLは読みません。求人サイト由来のURLは、ポータル・公的ソース・出所の無い既存のURLを置き換えません。CSV 取込・点検でURLを変えたときは、管理画面の手入力と同じく出所の記録を消します。管理の「確定して保存」（職員も使える）でURLを変えたときは出所を `manual_confirm` にし、IR の取り込みは読みません（送られた出所の記録は使いません。AI・求人サイト・gBizINFO の再同期では置き換えません）。gBizINFO の再同期は求人サイト由来のURLを公的な値に置き換えます。EDINET 由来の資本関係がある会社と、30日以内に取り込んだ会社も読みません。
- 読む範囲: その公式サイトURLと同じホストだけ。robots.txt を守り、連続アクセスの間隔を空けます。別ホストへの転送は追従しません。1社あたりトップに加えて最大3ページです。
- AI へ送る範囲: 「%」ごとの短い断片のうち、直前の名前に法人格（株式会社・有限会社・合同会社・Co., Ltd. など）があり、出資・議決権などの語を含むものだけです。「%」の直前の名前が法人でない（個人株主など）比率は、前に法人の名前があっても送りません。役職語・大株主に続く氏名は伏字にしてから送り、保存する抜き出しにも同じ伏字をかけます。該当部分が無いサイトでは AI を呼びません。1回の返却は10件までです。
- 保存する条件（すべて満たす行だけ）:
  - 根拠の抜き出しが、読んだ本文の1つの断片にそのまま含まれる（200字以内）
  - 抜き出しに、比率と同じ数値の「%」・相手の社名・所在地が含まれ、比率の直前に出資・議決権・持株・保有のどれかがある
  - 比率が1つに決まる（「異動前20%→異動後100%」のような記述は保存しない）
  - 比率が 20% 以上 100% 以下
  - 抜き出しの「親会社」「子会社」と向きが矛盾しない
  - 基準日が本文から読める（西暦か和暦の年が本文にある）。いつの値か分からない比率は保存しない
  - 相手の社名と所在地で法人番号が一意に決まり、その法人番号の有効な会社が登録済み（社名だけでは結ばない。未登録の会社は作らない）
- 保存する値: 比率、`source_type`（IR ページは `ir`、プレスリリースは `press_release`）、出典URL・ページのタイトル・リンク名、抜き出し、基準日、取得日時。種別は 50% 超が子会社、20% 以上 50% 以下が関連会社です。
- 優先順位: 同じ2社に出典のある関係（確認済み・EDINET 由来・シード・CSV 取込）があれば書きません。管理者が無効にした関係は復活させません。AI 推定（出典なし）や前回の未確認の値は更新し、逆向きの推定・未確認の関係は無効にします。
- 費用: AI の利用は `api_call_logs` に機能名 `company_crawl`、工程 `ir_capital_relations` で記録され、バッチの費用の上限（`CRAWL_BATCH_MAX_COST_USD`）に数えられます。1回に読む企業数は `IR_CAPITAL_RELATIONS_LIMIT`（既定30。実際にサイトを読んだ会社だけ数える）で、続きは次回の実行で読みます。上限・費用の上限・停止で止まったときも続きから読みます。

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

EDINET の日次取り込み（クロールジョブ `edinet_daily`、`EDINET_API_KEY` が設定された環境だけ）が、有価証券報告書を取り込むときに「関係会社の状況」の表も読み、議決権の所有割合を資本関係として保存します。相手の会社は国税庁の法人番号 API で確かめるため、`HOUJIN_BANGOU_APP_ID` も設定されている環境だけで動きます（無ければ関係会社は飛ばし、文章・数字の取り込みは続けます）。

- 読む資料: 書類取得 API の `type=1`（インライン XBRL）の `OverviewOfAffiliatedEntitiesTextBlock` の表。CSV（`type=5`）は表のセルの区切りを前提にできないため使いません。対象は `xbrlFlag=1` で事業年度末のある有価証券報告書（書類種別 120）です。訂正有報（130）は、訂正前後の表が混ざり得るため読みません。
- 比率: 「議決権の所有（又は被所有）割合」欄の合計値。`( )` の間接所有は内数なので足さず、`[ ]` の緊密者等は外数なので含めません。数字が1つに決まらない欄（`－`、内数だけ、数字が2つ、0以下・100超）の行は保存しません。
- 表の読み方: 「名称」と「議決権」を含む行を見出しとして列を決めます。見出しらしいのに議決権の列が無い行（同じ欄の後に続く「主要な損益情報等」の表など）から先は読みません。区分と読めない括弧書きの行の後は、区分が決まるまで読みません。列数の合わない行は捨てます。
- 関係の向き: 連結子会社・非連結子会社は提出会社が親（`capital_subsidiary`）、関連会社は `capital_affiliate`。親会社（被所有）は相手が親の `capital_subsidiary`、その他の関係会社（被所有）は相手が親の `capital_affiliate`。区分と欄の「被所有」が食い違う行は保存しません。
- 相手の会社の突き合わせ: 表に法人番号は載らないため、表の社名と住所で法人番号 API を引き、法人番号が1件に決まったときだけ、その法人番号を持つ有効で仮登録でない企業（提出会社自身を除く）と結びます。住所が国内の市区町村まで書かれていない行（海外・都道府県だけ・空）は引きません。法人番号 API は1書類あたり30行までしか引きません（それを超える行は保存しません）。被所有の行（親会社・その他の関係会社）は先に引きます。同じ日次実行の中では、同じ社名＋住所の検索結果を使い回します。
- 出典: `source_type=edinet`、`source_url` は書類の PDF（無ければ閲覧ページ）、`source_title` は「有価証券報告書（YYYY年M月期） 関係会社の状況」、`source_locator` は書類 ID、`source_excerpt` は該当行の抜き出し、`source_as_of` は事業年度末、`verification_status=verified`。
- 上書きの優先順位: 関係の出典の確かさを3段階で扱います（`CompanyRelation.SourceRank`）。
  - 2: `verification_status=verified`（EDINET の取り込み、確認済み CSV の取り込み）
  - 1: 出典の手がかりがある行（下の 0 の条件のどれかを外れる行。取り込み ID のある行、シードの「（出所: 公開情報）」行を含む）
  - 0: 出典の無い行（AI 推定・旧データ）。`source_type`・`verification_status` が `legacy` で、出典の URL・題名・位置・抜粋・基準日・取得日時・取り込み ID がすべて空、説明がシードの末尾でない行（SOCAIAGENT-1000 のデータ修正が推定とみなす行と同じ）

  段階が下の値では上書きしません。AI 推定の保存（`UpsertCapitalRelation`）は、同じ2社の間に段階1以上の資本関係（親子の法人番号がシード一覧にある行を含む）があれば何も書かず、種別・向きの違う行も足しません。AI 推定で比率が分からない（NULL）ときは既存の比率を消しません。同じ段階どうしでは、基準日が古い値で新しい値を上書きしません。
- 矛盾する行の整理: EDINET の値を書いたときは、同じ2社（両方向）の他の資本関係のうち、段階が下の行、または同じ段階で基準日が古い（無い）行を無効（`is_active=false`）にします。論理削除された同じ組（親・子・種別）は、人が外したものとして EDINET の取り込みでも作り直しません。無効（`is_active=false`）はこの整理が付ける印なので、同じ組を上書きできる値（段階が上、または同じ段階で基準日が同じか新しい）なら有効に戻して書きます（例: 関連会社→子会社→関連会社と変わったら、最後の関連会社だけが有効になる）。
- 取得の失敗: `type=1` の取得で 429・通信の失敗（本文の受信途中で切れた場合を含む）・EDINET 側の 5xx が起きたら、その日を進めずに次回やり直します。404・サイズ超過など取り直しても直らない失敗は、その書類の関係会社だけを飛ばして先へ進みます。
- シードとの関係: 起動時のシードの投入は、出典を確かめた行（`verified`）と、この整理で無効にされた行を書き換えず、有効にも戻しません。
- 冪等性: 同じ書類を何度流しても、(親, 子, 種別) ごとに1行を更新するだけで行は増えません。
- 既存環境での過去分: この取り込みは、リリース後に処理する書類一覧の日付から効きます。`edinet_daily` は処理済みの日付（`crawl_sources.progress_cursor`）より先しか読まないため、リリース前に取り込み済みの有報の関係会社は自動では入りません。
- 再取り込みの手順: 管理者が DB で `crawl_sources` の `target_type='edinet_daily'` の行の `progress_cursor` を、読み直したい最初の日の前日（`YYYY-MM-DD`）に書き換えます。空にすると約15か月前から読み直します。1回の実行で読む日数は `EDINET_DAYS_PER_RUN`（既定31日）なので、数回の日次実行で追いつきます。文章・数字は本文が同じなら書き直さず、関係も (親, 子, 種別) ごとに更新するだけなので、読み直しても重複しません。
- 範囲外: 「大株主の状況」（この会社を誰が持っているか）は読みません。

## 7. 上場区分を公的データで埋める（import-market-info）

`Backend/cmd/import-market-info` は、公開済みの企業の上場区分（`company_market_info`）を EDINET のコードリスト（金融庁）と東証の上場会社一覧（日本取引所グループ）から埋めます。法人番号が完全一致した企業だけが対象で、既に値がある企業は `--overwrite` のときだけ差分を更新します。データは実行環境からコマンドが公開 URL で取得するため、データ版の指定はありません。

```bash
cd Backend
go run ./cmd/import-market-info                                  # 確認のみ（社名つきの差分一覧も出る）
go run ./cmd/import-market-info --summary                        # 件数と区分ごとの集計だけ
go run ./cmd/import-market-info --apply --backup before.json     # localhost の DB に書き込む
go run ./cmd/import-market-info --restore before.json            # 書き込む前に戻す
```

staging・本番は GitHub Actions の `Import market info` から実行します。作りは `Import company dataset` と同じで、branch と target の組合せの固定、通常デプロイ中の中止、同じ commit のデプロイ成功の確認、本番の `confirm_production_write`、本番 RDS が `available` であることの確認を行います。企業データの取込と同じ concurrency group なので、同じ環境で同時には走りません。ログには `--summary` の件数と区分ごとの集計だけが出ます（社名・企業 ID は出ません）。

1. 変更を develop へ反映し、通常の staging デプロイを成功させる。
2. `Import market info` を ref `develop`、target `staging`、mode `dry-run` で実行し、新規・変更なし・未確認・差分の件数と、書き込む企業の区分（プライム/スタンダード/グロース/上場（市場不明）/非上場）を確認する。既存の値を直したいときは `overwrite` を on にする。
3. 同じ `overwrite` で mode `apply` を実行する。適用前 backup は S3 の `company-data-import-backups/staging/market-info-<commit>-<run>-<attempt>.json` に置かれ、ログに key が出る。
4. main へリリースし、通常の本番デプロイ成功を確認してから、ref `main`、target `production` で `dry-run` を実行し、staging と件数の傾向が合うことを確認する。
5. `confirm_production_write` を on にして `apply` を実行する。backup は `company-data-import-backups/production/market-info-...json` に置かれる。

戻すときは mode `restore` で、`backup_s3_key` に apply のログに出た key を指定します（本番は `confirm_production_write` も on）。書き込んだ値のままの企業だけを戻し、その後に変わった値は触りません。

取得先は `disclosure2dl.edinet-fsa.go.jp` と `www.jpx.co.jp` の HTTPS です。staging は EC2 上で、本番は public IP を持つ一回限りの Fargate task で実行するので、どちらも外向き HTTPS で直接取得します。取得に失敗したときは DB に触れずに終了します。画面に値を出す場合は出典表示（EDINET（金融庁）、日本取引所グループ）の要否を確認してください。

## 8. 定期取得（クロールジョブ）の実行時刻

管理 API（`/api/admin/crawl-sources`）の `schedule_time`（`HH:MM`）は**日本時間**です。サーバーの時刻帯（コンテナは UTC）に関係なく、日本時間で次回の実行時刻を決めます。`weekly` の曜日（`schedule_day` 0=日〜6=土）と `monthly` の日付も日本時間で判定します。自動で作るジョブ（L1 温存 03:00・法人番号の補完 04:00・EDINET 05:00・企業調査の索引 05:30）と、環境変数 `L1_WARM_SCHEDULE_TIME` も同じです。

次回の実行時刻（`next_run_at`）は、作成・更新（`PUT /api/admin/crawl-sources/:id`）のたびと、各実行の終わりに計算し直します。

## AIエージェント向けの運用規則

- 課題キーや依頼だけを根拠に実データを本番へ書き込まない。まず候補と出典を作り、dry-run結果を提示する。
- 「候補企業」と「IT企業として確認済み」を区別する。名前のキーワードだけで業種を確定しない。
- 会社の新規登録は暫定・draft・未確認状態を維持する。既存の手動審査や別ソースの値を上書きしない。
- 企業間関係は一次資料で確認できるものだけ登録し、出典を保持する。
- CSVとバックアップは機密性のある運用データとして保護する。環境の認証情報やAPIトークンを出力しない。
- 取込矛盾が1件でもある場合は全件適用を中止し、入力データを修正してdry-runからやり直す。
