# 企業データの点検と一括修正

既存の `companies` を、取得時の正規化(`sanitizeCompanyInfo`)と近い基準で点検し、必要なら直すコマンド。
取得時の正規化は新規取得分にしか効かないため、すでに DB にある値の表記ゆれはこれで確認・修正する(SOCAIAGENT-326)。

## 使い方

```bash
cd Backend
# 点検のみ(既定。何も書き込まない)
go run ./cmd/company-audit
# 修正を適用(適用前の値を before.json に保存してから、1トランザクションで更新)
go run ./cmd/company-audit --apply --backup /tmp/company-before-YYYYMMDD.json
# 元の値へ戻す
go run ./cmd/company-audit --restore /tmp/company-before-YYYYMMDD.json
```

接続先は `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME`(`cmd/migrate` と同じ)。実行のたびに接続先(ホスト・DB名・`APP_ENV`)を最初に表示する。

### backup の保管

backup は**元の値を戻せる唯一の入力**で、`--restore` はこれしか読まない。リポジトリ外(`/tmp` など)に書いて誤コミットを防ぐが、`/tmp` は再起動やコンテナの作り直しで消えるため、**適用したらその場で消えない場所へ写す**。

```bash
go run ./cmd/company-audit --apply --backup /tmp/company-before-20261101.json
# 適用できたら、消えない場所へ写してから /tmp を信用しない
cp /tmp/company-before-20261101.json ~/soc-ai-agent-backups/
```

写し終わるまで元のファイルを消さない。**戻す必要がないと確認できるまで保管する**(これを失うと、適用前の値はどこにも残らない)。

## 出力

- `industry` と `work_style` の値ごとの件数(industry は選択肢そのものなら「正規」、それ以外は「ゆれ」)
- 修正対象の企業と、変更前→変更後
- 選択肢に寄せられず**そのまま残す**値(要判断)

値は `%q` で表示する(前後の空白や改行を見分けるため)。論理削除された企業は対象外。

## 何を直すか

- 業種: 表記ゆれを選択肢へ寄せる(例: 情報・通信業 → IT・ソフトウェア)。空白だけの値は空にする。
- 勤務スタイル: リモート/出社の語から寄せる(例: 週3リモート週2出社 → ハイブリッド)。
  **否定表現(不要・不可・なし 等)を含む値は寄せず、要判断として残す**(「出社不要」をオフィスにする取り違えを避ける)。
- 設立年(1800未満・翌年より先)、従業員数(負・300万超)は0にする。0になった従業員数の `employee_count_basis` も空にする。
- 公式サイトURL: 前後の空白だけ落とす。`http(s)://` で始まらない値(`www.` 始まり等)は**消さず要判断として残す**(大文字スキームは有効として残す)。

**取得時との違い:** 取得時は寄せられない値を空にするが、既存データの一括修正では**空にせず残して報告する**(元の情報を失わないため)。
残った値は一覧を見て、`industryAliases` への追加か手修正を判断する。

## 安全策

- `--apply` には `--backup` が必須。ファイルを書き出せなければ適用しない。**既存ファイルは上書きせず失敗する**(前回の戻し用データを消さない)。
- 更新は1トランザクションで、**読み込み時の値のままの行だけ**を更新する。
  読み込み後に管理画面や再取得ジョブが同じ列を更新していたら、その行を含めて全件ロールバックする。
- `--restore` も同じ条件(現在値が適用後のままの行だけ戻す)。適用後に手で直された値は巻き戻さない。
- `APP_ENV` が `production` / `prod`、または `DB_HOST` が localhost 以外のときは、書き込みに `--allow-production` が必要。
  **SSM のポートフォワードなどで localhost の先が本番でも、自動では見分けられない。** 書き込む前に表示される接続先を必ず確認する。
- 再実行しても結果は変わらない(2回目の修正対象は0社)。
- 戻しは `updated_at` を更新しない(このコマンドは `updated_at` を触らない)。

## 検証状況

- 単体テスト(判定の境界値、CAS更新のSQL、既存ファイルの保護、接続先ガード)が通る。
- ローカルの MySQL 8.4 で次を確認した: dry-run が何も書かない、適用、競合時の全件ロールバック、`--restore` での復元、backup の上書き拒否、再実行で0件。
- staging・本番での実行は未実施。本番に適用する前に、まず dry-run の出力で対象企業と「残す値」を確認する。
- gBizINFO と LLM 出力の突き合わせ(従業員数の食い違い検出)は含まない。
- 全角半角の正規化(NFKC)はしていない。全角の「ＩＴ」などは「要判断」に出る。

## フィールド別の取得元と優先順位 (SOCAIAGENT-825)

公的 API で埋まる項目を AI 検索で上書きしないため、フィールドごとに許可する取得元を決めている。
コード上の定義は `Backend/internal/companyfetch/field_sources.go` の `fieldSourcePolicy` 1か所。課金企業かどうかで優先順位は変えない。

| フィールド | 許可ソース（左ほど優先） | AI の扱い |
|---|---|---|
| 法人番号 `corporate_number` | 法人番号API / gBizINFO | 不可 |
| 所在地 `location` | 法人番号API / gBizINFO | 不可（空でも入れない） |
| 従業員数 `employee_count` | gBizINFO > EDINET > 公式サイト > AI | 空のときだけ推定として入る |
| 設立年 `founded_year` | gBizINFO > EDINET > 公式サイト > AI | 同上 |
| 公式サイトURL `website_url` | gBizINFO > 公式サイト > AI | 同上 |
| 概要・業種・主要事業 | gBizINFO > EDINET > 公式サイト > AI | 同上 |
| 社風・働き方・技術・福利厚生 | 公式サイト > AI | 同上 |

- 取得結果のマージは「空欄だけ埋める」。既にある値は AI で上書きしない。保存時と gBiz 再同期も同じ表で守る。
- gBiz 再同期は、AI が推定で入れた値（`field_sources` が `ai`）を公式値に置き換える。取得元が記録されていない既存値は上書きしない。
- 取得元は `companies.field_sources`（JSON）に `{"フィールド名": "gbizinfo|houjin_bangou|edinet|website|ai"}` で持つ。`ai` は推定、キーが無い項目は取得元不明。
- web_search の呼び出し回数は変えない。
- 所在地が gBizINFO に無く法人番号が分かっている企業は、国税庁 法人番号 API の所在地で埋めて `field_sources.location` に `houjin_bangou` と記録する（1企業1回、`HOUJIN_BANGOU_APP_ID` 未設定なら何もしない、閉鎖法人は採らない）。
- 法人番号も無い企業の所在地は空のまま。AI の所在地は入れない。法人番号が未解決の企業は基本情報のみの表示になる（SOCAIAGENT-827）。
