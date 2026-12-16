# DBマイグレーション運用 (#614)

## 概要

DBスキーマは [golang-migrate](https://github.com/golang-migrate/migrate) によるバージョン管理型マイグレーションで管理します。
GORM AutoMigrate は廃止済みで、**スキーマ変更は必ず `Backend/migrations/` のSQLファイルで行います**。

- マイグレーションファイルはバイナリに埋め込まれる（`embed.FS`）ため、デプロイに追加ファイルは不要
- サーバー起動時に未適用のマイグレーションが自動適用される（MySQLの `GET_LOCK` により複数インスタンスの同時起動でも安全）
- 適用状態は `schema_migrations` テーブルで管理される

**適用（ランタイム）は golang-migrate のままで、[Atlas](https://atlasgo.io) は「オーサリング補助 + CIゲート」としてのみ使います**（適用経路は一切変更していません）。Atlas は既存の golang-migrate 形式（6桁連番 up/down）を形式変換せずそのまま扱います（設定は `atlas.hcl`）。

- `Backend/migrations/atlas.sum`（整合ハッシュ）… 並行PRで採番が衝突すると `atlas.sum` が食い違い／git コンフリクトになり、**衝突がマージ前に機械的に顕在化**する
- CIの `atlas migrate lint`（`.github/workflows/test.yml` の `Atlas migrate lint` ジョブ）… このPRが足したマイグレーションに対し **破壊的変更 / データ依存変更 / 後方非互換 / 順序逆転(non-linear)** を検出する。Atlas Cloud 不要・解析用の使い捨てMySQL(docker)だけで完結
- down の運用・ロールバック・dirty 復旧はすべて従来どおり golang-migrate 側（Atlas は revert を別方式で扱うため使わない）

## Docker Compose での自動適用

ローカル開発（`compose.yml`）では `app` コンテナ起動時に

`Backend/scripts/docker-entrypoint.dev.sh` → `go run ./cmd/migrate up` → `air`

の順でマイグレーションが自動実行されます。

```bash
docker compose up -d --build db app frontend
# または
make core-up
```

dirty 状態で止まっている場合も、当該バージョンのスキーマが揃っていれば自動修復して続行します。
手動確認は次のとおりです。

```bash
docker compose --profile tools run --rm migrate
# またはコンテナ内
docker compose exec app go run ./cmd/migrate version
```

## コマンド（ホストから直接）

```bash
cd Backend
DB_HOST=127.0.0.1 go run ./cmd/migrate            # up: 未適用のマイグレーションをすべて適用（デフォルト）
DB_HOST=127.0.0.1 go run ./cmd/migrate down       # 直近のマイグレーションを1つロールバック
DB_HOST=127.0.0.1 go run ./cmd/migrate version    # 現在のバージョンと dirty フラグを表示
DB_HOST=127.0.0.1 go run ./cmd/migrate force <N>  # バージョンを強制設定（dirty 復旧用・通常は使わない）
```

`SEED_DATA=true go run ./cmd/migrate` で up 後に初期データを投入します。

初期データには、L1 カタログの約800社（`Backend/config/l1_catalog_seed.csv`、実行ファイルに埋め込み）が含まれます。社名で upsert するので、何度流しても重複しません。CSV は gBizINFO から `automation/l1_catalog/generate.py` で作ります。業種は社名キーワードによる推定なので、一度だけ、ローカルで Claude に調べさせて補います（本番の処理ではありません）:

```bash
cd Backend
ANTHROPIC_API_KEY=... go run ./cmd/l1enrich -limit 5   # まず少数で確認
ANTHROPIC_API_KEY=... go run ./cmd/l1enrich            # 全件。中断しても再実行で続きから
```

業種の確認、公式サイトの補完、事業内容（description 列）の追加、IT 企業でない社名の除外を行い、CSV を更新します。既定のモデルは `claude-haiku-4-5` です（`-model` で変更）。結果は `l1_enrich_cache.jsonl` に残り、中断しても続きから処理します。1 社あたり約 0.02 ドルかかります（Web 検索 1 回と、検索結果の入力約 1.1 万トークン）。

4 万社規模のローカル用の候補は、`python3 automation/l1_catalog/generate.py 40000 0 > Backend/config/l1_it_candidates.csv` で作れます（社名キーワードで集めるだけなので IT 以外が混ざります。`l1enrich` で除外します）。投入は `L1_SEED_CSV=config/l1_it_candidates.csv SEED_DATA=true go run ./cmd/migrate` です。ローカルの DB でも、4 万社で約 15 分かかります。

## スキーマ変更の手順

1. `make migrate-new name=add_xxx_to_users` でファイルを追加する（**日本時間(JST)タイムスタンプ採番**）

   ```
   20261114181500_add_xxx_to_users.up.sql    # 変更を適用するSQL
   20261114181500_add_xxx_to_users.down.sql  # 変更を取り消すSQL
   ```

   採番は連番からタイムスタンプへ移行済み（並行ブランチが「次の番号」を取り合わない＝
   採番衝突の根治）。既存の6桁連番(`000001`〜)はそのまま。golang-migrate は数値順に
   適用するため、タイムスタンプ(14桁)は常に6桁連番の後に適用される。
   `make migrate-new` は `atlas.sum` も自動更新する。

   > タイムゾーンは **Asia/Tokyo に固定**している（`make migrate-new` が `TZ` を指定）。
   > 正しさの条件は「UTCかJSTか」ではなく「全員が同じTZで一貫採番すること」。
   > 日本は夏時間が無いため JST は年中 +9 の単調なオフセットで、数値順＝作成時刻順が保たれる。

2. **up/down は必ずペアで作成する**（downがないとロールバックできない）
3. GORMモデル（`internal/models/`）も同じPRで変更し、スキーマと一致させる
4. ローカルで `go run ./cmd/migrate` → 動作確認 → `go run ./cmd/migrate down` → 再度 up でロールバック可能性を確認する
5. **`make migrate-hash` で `atlas.sum` を更新し、同じPRにコミットする**（整合ハッシュ。
   忘れると CI の `Atlas migrate lint` が checksum mismatch で落ちる）。
   手元で lint も回すなら `make migrate-lint`（Docker が要る）。

   > `make migrate-hash` / `make migrate-lint` には Atlas CLI が必要です。
   > **Community Edition** を入れてください（v0.38 以降、`atlas migrate lint` は
   > 公式版だと Atlas Pro=login 必須になりましたが、Community では無料・ログイン不要）。
   >
   > ```bash
   > # macOS(arm64) の例。amd64 や linux は -darwin-arm64 の部分を差し替える
   > curl -fsSL https://release.ariga.io/atlas/atlas-community-darwin-arm64-latest \
   >   -o "$(go env GOPATH)/bin/atlas" && chmod +x "$(go env GOPATH)/bin/atlas"
   > ```

### 書き方の注意

- 1ファイル1目的（1テーブルの変更、1インデックスの追加など）に分割する
- データ移行（UPDATE等）とスキーマ変更は別ファイルに分ける
- MySQLのDDLはトランザクションで巻き戻せないため、失敗時は `version`（dirtyフラグ）を確認して手動復旧する（下記）

## ロールバック手順

```bash
# 1. 現在のバージョンを確認
go run ./cmd/migrate version
# => Current version: 2 (dirty: false)

# 2. 直近のマイグレーションを1つ戻す
go run ./cmd/migrate down
# => Current version: 1 (dirty: false)
```

アプリのバージョンも合わせて戻す場合は、旧イメージへの切り戻しとセットで実施します
（旧バイナリには新しいマイグレーションが埋め込まれていないため、DBを先に戻します）。

## dirty 状態からの復旧

マイグレーション実行が途中で失敗すると `dirty: true` になり、以後の適用が止まります。

```bash
go run ./cmd/migrate version
# => Current version: 2 (dirty: true)
```

1. 失敗したマイグレーション（version 2）のSQLがどこまで適用されたかDBを直接確認する
2. 手動でSQLを補修する（残りを適用する or 適用済み分を取り消す）
3. 実際の状態に合わせてバージョンを設定する

```bash
go run ./cmd/migrate force 2   # version 2 が適用済みの状態に補修した場合
go run ./cmd/migrate force 1   # version 2 を取り消した状態に補修した場合
```

## DBがコードより先に進んでいる場合

ブランチを行き来していると、別ブランチのマイグレーションを適用したDBのまま
develop に戻ることがあります。`schema_migrations` のバージョンに対応する
ファイルが無いため、起動時の自動マイグレーションが次のエラーで失敗します。

```
Failed to migrate database: マイグレーション適用に失敗:
  no migration found for version 44: read down for version 44 .: file does not exist
Process Exit with Code: 1
```

**backend が起動しないので、frontend の SSR は `TypeError: fetch failed`
（`connect ECONNREFUSED app:8080`）になります。** 画面側のエラーだけを見ると
frontend の不具合に見えるため、まず backend のログを確認してください。

### 直し方

1. DBの実際のスキーマがどのバージョンまで当たっているかを確認する

   ```bash
   docker compose run --rm --no-deps migrate go run ./cmd/migrate version
   # => Current version: 44 (dirty: false)   ← ファイルが無いバージョン
   ```

   対応するバージョンのマイグレーションが**本当に適用されているか**を
   `information_schema` で確かめます。テーブル名・列名はマイグレーションの
   SQL から拾ってください。

   ```sql
   SELECT COUNT(*) FROM information_schema.columns
     WHERE table_schema='app_db' AND table_name='interview_reports'
       AND column_name='scores_applied_at';
   ```

2. 実際に当たっているバージョンへ `force` で合わせる

   ```bash
   docker compose run --rm --no-deps migrate go run ./cmd/migrate force 42
   docker compose run --rm --no-deps migrate go run ./cmd/migrate up
   docker compose restart app
   ```

`force` はバージョンの印を書き換えるだけで、スキーマには触りません。
**実際のスキーマと一致する値を指定すること。** 一致しない値を入れると、
以後のマイグレーションが当たらないまま進んで静かに壊れます。

他ブランチのマイグレーションが実際に適用済みだった場合は、`force` の前に
そのブランチの down を当てて取り消してください。

> 版番号は**ブランチをまたいで衝突しうる**点に注意してください。衝突は2段で検知されます。
>
> 1. **Atlas**（`atlas.sum` の不一致 + CI の `atlas migrate lint`）。並行PRが両方
>    `atlas.sum` を書き換えるため、マージ時に git コンフリクトとして顕在化します。
>    lint は順序逆転(non-linear)も見ます。
> 2. **重複検知スクリプト**（`automation/test/migration-version-unique-test.sh`）。
>    `BASE_REF=origin/develop` を渡すと develop 側との衝突も見ます（PR の CI はこの形で
>    動きます）。手元で確かめる場合も同じように渡してください。
>
> ```bash
> BASE_REF=origin/develop ./automation/test/migration-version-unique-test.sh
> ```
>
> feature ブランチ同士の衝突は、先にマージされた側が develop に入った時点で
> もう一方の CI が落ちる形で検知されます。

### 版番号を振り直す（連番時代の遺物）

> **タイムスタンプ採番（`make migrate-new`）に移行してからは、通常この振り直しは不要です。**
> 各ブランチが別のタイムスタンプを持つため採番は衝突しません。以下は、残っている6桁連番の
> マイグレーションを扱う場合や、万一タイムスタンプが衝突した場合の参考です。

衝突したら `automation/migration-renumber.sh` で振り直せます。
このブランチが追加したマイグレーションを、`BASE_REF` の次の空き番号へ昇順のまま詰めます。
up と down の両方を動かし、最後に重複検査と連番検査まで実行します。

```bash
git merge origin/develop                              # 先に取り込む（必須）
./automation/migration-renumber.sh --dry-run          # 何が動くか確認
./automation/migration-renumber.sh                    # 実行（BASE_REF の既定は origin/develop）
```

**`BASE_REF` を取り込んでいないブランチでは実行できません**（ツールが拒否します）。
取り込まずに振り直すと、`BASE_REF` 側にしか無い版番号がこのツリーで欠番になり、
連番検査が落ちます。

版番号への参照（`migrations/000065` のようなコメント）が見つかった場合は、
**警告するだけで書き換えません。** 番号だけでは、同じ番号を使う別のマイグレーションを
指している可能性を区別できないためです。警告が出たら中身を見て判断してください。

振り直した番号は **`BASE_REF` のその時点の値に対してのみ有効**です。
他のマイグレーション PR が先にマージされたら、もう一度実行してください。

## 既存DB（AutoMigrate時代）の移行

`schema_migrations` テーブルが存在せず、かつ `users` テーブルが存在するDBは、
初回の up 実行時に自動的に **version 1（初期スナップショット）適用済み** として記録されます（ベースライン処理）。
既存の本番・開発DBに対して特別な作業は不要です。

## 初期スナップショットについて

`000001_init_schema.up.sql` は、AutoMigrate廃止時点（2026-07-15）のモデル定義を
空のMySQL 8.0に適用し `mysqldump --no-data` から整形して生成したものです（63テーブル）。
以後のスキーマ変更はすべて `000002` 以降の差分ファイルで行います。

## マイグレーション一覧

| Version | 内容 |
|---------|------|
| 1 | 初期スキーマスナップショット |
| 2 | `user_refresh_tokens` |
| 3 | 退会（`withdrawn_at` / `withdrawn_users`） |
| 4 | マルチテナント（`organizations` / memberships / 主要テーブルの `organization_id`）→ [multitenancy.md](./multitenancy.md) |
| 5 | 主要テーブル `organization_id` への FK 制約 |
| 20 | 企業ユーザーの復旧・剥奪（`disabled_at` / トークンのハッシュ化 / タグFKの RESTRICT 化）→ 下の注意を必ず読むこと |
| 22 | マッチング結果の重複行の集約（`user_company_matches`）→ 下の注意を必ず読むこと |
| 23 | `user_company_matches` に一意キー `uniq_user_session_company` |
| 25 | `api_call_logs` に `provider` / `via_fallback`（AIコストの推論先別集計）→ 下の注意を読むこと |
| 26 | `user_company_matches` に `matched_axis_count`（マッチ度の算出軸数）→ 下の注意を読むこと |
| 27 | `diagnosis_quality_reports`（診断妥当性フラグ） |
| 28 | ビジネス思考系質問のカテゴリ再配置（成長志向からの切り離し） |
| 62 | AI利用予算の設定（`ai_budget_settings`） |
| 63 | `api_call_logs` と `realtime_usage_logs` に `school_id` と予算集計用のインデックスを追加 |
| 20261216100000 | 推定で入った子会社の出資比率 100% を空に戻す（SOCAIAGENT-1000）。控えのテーブル `company_relation_default_ratio_backup` を作る → 下の注意を読むこと |
| 20261216100100 | 説明が書き換わったシードの資本関係を、シード一覧どおりの説明・比率に戻す（SOCAIAGENT-1001）。控えのテーブル `company_relation_seed_restore_backup` を作る → 下の注意を読むこと |
| 20261216100200 | 1日前で保存されていた EDINET 由来の基準日（company_documents / company_facts の as_of）を1日進める（SOCAIAGENT-1001）。控えのテーブル `company_edinet_as_of_shift_backup` を作る → 下の注意を読むこと |

### version 20261216100000（推定の出資比率を空に戻す）

出典の列が既定値のままの子会社で、比率が 100 の行を NULL に戻します。確認済み・出典つき・CSV 取込・シードの行は対象外です。
空にした行の id は `company_relation_default_ratio_backup` に残ります。

- **残す理由**: `down` で、空にした行だけを正確に 100 へ戻すため（AI 取得でもともと NULL だった行と見分けられない）。
- **消す条件**: この版より前に戻す可能性が無くなったら（本番で適用後に問題が出ず、ロールバックしないと決めたら）、
  新しいマイグレーションで `DROP TABLE` してよい。その down では空のテーブルを作り直す（この版の `down` が失敗しないように）。


### version 20261216100100（シードの資本関係の説明・比率を戻す）

親子の法人番号と種別がシード一覧（`models.SeedCapitalRelations`）に当たり、説明がシードの末尾「（出所: 公開情報）」で終わらず、出典の列がすべて既定値のまま（20261216100000 が推定とみなす条件と同じ）の資本関係を、シード一覧の説明・比率に戻します。出典つき・確認済み・CSV 取込の行は書き換えません（以前の AI 取得の保存が書き換えていたため、出典の無い推定とみなされて API が比率を返さなくなっていた）。
戻した行の id と元の説明・比率は `company_relation_seed_restore_backup` に残ります。

- **残す理由**: `down` で、戻した行だけを元の説明・比率に戻すため（up の後に書き換わった行は戻さない）。
- **消す条件**: 20261216100000 と同じ。消すマイグレーションの down では空のテーブルを作り直す。

### version 20261216100200（EDINET 由来の基準日を1日進める）

EDINET の取り込みは事業年度末を JST の0時で作っていたため、TZ を設定していない（UTC の）環境では DATE の列に1日前で保存されていました。取り込みは Local の0時で作るように直し、過去の `source_type = 'edinet'` の行のうち、1日進めると月末になる行の `as_of` をここで1日進めます（決算日はほとんどが月末なので、TZ=JST で正しく月末に入っていた行はずらさない）。月末以外が決算日の会社の値は直りません（次にその会社の有報を取り込んだときに正しい日付で入り直します）。二重に当てても +2 日にはなりません。
進めた行と進めた後の値は `company_edinet_as_of_shift_backup` に残ります。

- **残す理由**: `down` で、進めた行だけを1日戻すため（up の後に取り込み直された行は戻さない）。
- **消す条件**: 20261216100000 と同じ。消すマイグレーションの down では空のテーブルを作り直す。
- **前提**: 対象の環境のアプリが UTC で動いていたこと。TZ を Asia/Tokyo にして動かしていた環境でも、月末の値はずらさないが、月末の前日が決算日の会社（まれ）の値は1日先にずれる。
### version 26 適用時の注意（#1124）

**適用後、既存のマッチ度は次回の再計算まで古い値のままです。** 列の追加だけで
既存行は書き換えません（`matched_axis_count` は 0 = 不明）。

この変更とセットで**マッチ度の計算式が変わります**。表示される数値が下がります。

| | 変更前 | 変更後 |
| --- | --- | --- |
| カテゴリ別 | シグモイド(k=12)。差20で97.3、差30で91.7 | 線形。差20で80、差30で70 |
| 未計測の軸 | 中立値(50)で埋めて10軸の平均に含める | 平均から除外し、件数を記録 |

本番相当DBの実測（1ユーザー×90社）:

| | 最小 | 中央 | 最大 | 幅 |
| --- | ---: | ---: | ---: | ---: |
| 変更前 | 91.4 | 96.9 | 99.2 | 7.8 |
| 変更後 | 74.7 | 87.2 | 93.7 | 19.0 |

変更前は全90社が91〜99%に固まり「どの企業とも高相性」としか読めなかった。
スコアを1つも持たないユーザーでも全企業と97%前後になる状態だった。

**`matched_axis_count` が小さい行はマッチ度の根拠が薄い**（10軸中2軸で
算出した85%と、10軸すべてで算出した85%は意味が違う）。

この列は低マッチ警告の抑制に使う。軸が `MIN_MATCHED_AXES_FOR_LOW_MATCH`(4) 未満の
行は「低マッチ」ではなく「計測不足」として、学生の確認ダイアログと
教員の「軌道修正の対象」一覧の**どちらからも除外する**。
再計算前の行は `matched_axis_count = 0` なので一緒に除外される。

これを入れないと、軸が2本しか埋まっていない学生が実データで90社中56社の
低マッチ判定を受け、教員には「不適切な応募を繰り返している生徒」に見える。

**業界適性ランキング（教員向け）も一緒に変わります。** `RankIndustries` は
同じ `CalculateCategoryMatch` を使うため、線形化の影響を受けます
（実測で業界適性スコアが 93.5〜97.9 → 79.2〜86.3、TOP5 の顔ぶれも入れ替わる）。
こちらは業界数が12と少なく相対順位が目的なので、未計測軸の中立50埋めは据え置きです。

**おすすめ企業の並び順も変わります。** 実測で TOP10 の重なりは 4/10、
最大で 89位 → 25位 の移動がありました。既存ユーザーには
「おすすめ企業が入れ替わった」ように見えます。

### version 28（user_company_matches のスコア順インデックス）

おすすめ企業の取得 (`FindTopMatchesByUserAndSession`) から filesort を外すための
`idx_ucm_user_session_score (user_id, session_id, match_score DESC)` を追加する。

既存の `idx_user_session` / `uniq_user_session_company` は `(user_id, session_id)` までしか
並びを持たないため、絞り込んだ後の全行をソートしていた。1セッションの行数は公開企業数と
同じ（本番想定 2,500〜4,000 行）。`ALGORITHM=INPLACE, LOCK=NONE` なので停止は不要。

冗長になる `idx_user_session` は消していない。GORM のモデルタグ
(`internal/models/company.go`) が宣言しており、そちらと併せて直す必要があるため。

### version 27（diagnosis_quality_reports）

診断完了後の妥当性フラグ保存用テーブル。`user_weight_scores` / `user_company_matches` は
更新しない。マッチング成功後に asynq `diagnosis:quality` が upsert する。

### version 28（ビジネス思考系カテゴリの再配置）

`question_weights` / `ai_question_templates` のうち、成果・顧客・社会価値の質問を
成長志向からチャレンジ志向 / コミュニケーション力 / リーダーシップ志向へ移す。
ユーザー側 Growth の構造的膨張を止めるための前方修正。

### version 25 適用時の注意（#1293）

`api_call_logs` は推論先に関係なく記録されるため、そのままでは「OpenAI への課金額」
として使えませんでした。実測で2つの壊れ方が確認されています。

1. ローカル推論（無料）の行が混ざる。しかも `calculateCost` は未知のモデル名を
   gpt-4o 単価にフォールバックするため、無料の推論が架空コストとして記録される。
2. 企業検索などの通常の OpenAI 利用と同じ財布になる。実データでは 2026-08 の合計が
   $57.99 で、フォールバックの既定月次上限 $20 を恒久的に超過していた
   （= ローカル障害時にフォールバックが一度も発動しない）。

`provider` で課金対象を切り分け、`via_fallback` でフォールバック専用予算を分離します。
`ALGORITHM=INPLACE, LOCK=NONE` なので書き込みは止まりません。

**適用順序に制約があります。アプリより先に version 25 を適用してください。**
アプリを先に出すと `models.APICallLog` に `provider` / `via_fallback` が
含まれるため INSERT が `Unknown column` で全失敗します。`LogUsage` は
エラーをログに出すだけなので気づきにくく、同時に `TotalFallbackCostSince` も
失敗して**フォールバックのUSD上限が fail-open で無効化**されます
（残るブレーキは `OPENAI_FALLBACK_MAX_REQUESTS_PER_MINUTE` だけ）。
コンテナ起動時の自動マイグレーションは無く、`go run ./cmd/migrate up` が必要です。

**既存行は `provider=''` / `via_fallback=0` になります。** `provider` が空の行は
OpenAI 扱い（従来の集計と同じ）です。フォールバック予算の集計は `via_fallback=1` の
行だけなので、適用直後は 0 から始まります。

適用前の確認:

```sql
-- ローカル推論の行が混ざっているか（混ざっていれば架空コストが計上されている）
SELECT model, COUNT(*) c, SUM(cost_usd) usd FROM api_call_logs
 WHERE called_at >= DATE_FORMAT(UTC_TIMESTAMP(), '%Y-%m-01')
 GROUP BY model ORDER BY usd DESC;
```

**down の注意。** 戻すと `via_fallback` が消えるため、フォールバックの USD 上限が
「全コール合計」で判定されます。通常の OpenAI 利用だけで上限に達し、ローカル障害時に
フォールバックが発動しなくなります。戻す場合は
`OPENAI_DAILY_HARD_LIMIT_USD` / `OPENAI_MONTHLY_HARD_LIMIT_USD` を実績に合わせて
引き上げるか、`OPENAI_FALLBACK_ENABLED=false` で明示的に無効化してください。

### version 22 / 23 適用時の注意（#1166）

**重複していたマッチング結果の行が削除されます。** version 23 で
`(user_id, session_id, company_id)` に一意キーを張るため、その前に version 22 で
重複行を1行（`MIN(id)`）へ集約します。

適用前に件数を確認してください。0件なら version 22 はどのUPDATE/DELETEも0行に作用します。

```sql
SELECT COUNT(*) FROM (
  SELECT 1 FROM user_company_matches
   GROUP BY user_id, session_id, company_id HAVING COUNT(*) > 1) x;
```

集約時に失われないよう、以下は残す行へ寄せています。

- `is_viewed` / `is_favorited` / `is_applied`（ユーザー操作の結果）は重複行の `MAX` を採用
- `user_application_statuses.match_id`（FKが無く、参照側は INNER JOIN）は残す行へ付け替え

`match_score` / `match_reason` は残した行の値がそのまま残りますが、次回のマッチング再計算で
upsert により上書きされます。`session_id IS NULL` の行は空文字へ寄せます（Go 側は
`SessionID string` のため常に空文字を書く。NULL のままだと MySQL の UNIQUE が複数 NULL を
許すため一意キーが穴になる）。

version 23 の `ADD UNIQUE KEY` は `LOCK=NONE` のため、ローリングデプロイ中に旧コード
（一意制約を前提としない read-then-write）が重複行を作ると `Error 1062` で失敗し、
`dirty=1` が残ります。**version 22 の4文はいずれも冪等**なので、その場合は
`go run ./cmd/migrate force 22` → `go run ./cmd/migrate up` で再実行すれば収束します。

`session_id` 列は nullable のままです（NOT NULL 化はテーブル再構築を伴うため分離）。
将来モデルを `*string` に変えたりデータインポートを追加すると一意キーが再び穴になるため、
別マイグレーションで `MODIFY session_id varchar(255) NOT NULL DEFAULT ''` を行うのが望ましい。

**ロールバック順序に制約があります。** 一意キー（version 23）が無い状態で新しいアプリを
動かすと、`ON DUPLICATE KEY UPDATE` が衝突を検出できず再計算ごとに重複行が増え続けます。
アプリを戻す場合は `go run ./cmd/migrate down` を先に、ではなく**アプリを先に**旧リビジョンへ
戻してから down を実行してください。集約した行と付け替えた `match_id` は down では復元されません。

### version 20 適用時の注意（#1196）

**未受諾の招待リンクが全て失効します。** 平文の `invite_token` 列を削除するため、
適用時点で受諾されていない招待メールのリンクは動かなくなります。

適用前に件数を確認してください。

```sql
SELECT COUNT(*) FROM company_users
 WHERE invite_token IS NOT NULL AND invite_expires_at > NOW();
```

招待の TTL は24時間（`config.PendingRegistrationTokenTTL`）なので、
デプロイの24時間前から新規招待を止めれば実質ゼロにできます。該当者がいる場合は、
適用後に管理画面から再招待してください（本バージョンから受諾前アカウントの再招待が可能です）。

**ロールバック順序に制約があります。** version 20 適用後にアプリだけ前のリビジョンへ戻すと
500 になります。旧コードの `CompanyUser` は `invite_token` 列を参照するためです。
アプリを戻す場合は `go run ./cmd/migrate down` を必ず同時に実行してください。
なお `down` は列を復元しますが**中身は NULL** なので、いずれにせよ未受諾招待は復活しません。

**企業ユーザーの行削除ができなくなります。** `company_student_tags.created_by` の FK を
`ON DELETE CASCADE` から `RESTRICT` に変更しました。担当者を削除するとその人が付けた
自社タグまで消えるデータ損失を防ぐためです。アクセス剥奪は削除ではなく、
管理画面の無効化（`disabled_at`）で行ってください。
