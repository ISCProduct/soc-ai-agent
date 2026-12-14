# 登記照合による企業の表示ゲート（SOCAIAGENT-617）

学生に見せる企業を、国税庁の法人番号（登記）と照合できたものに絞るための仕組み。
Notion の PRD・DesignDoc（#2165 / SOCAIAGENT-356）の3段の公開のうち、**第1段（実在性ゲート）**にあたる。
出どころラベル（`ProvenanceBadge`）の廃止・項目ごとの表示条件（第2段）と、照合率の監視（第3段）は後続の課題で行う。

## 照合の状態（`companies.registry_status`）

| 値 | 意味 |
|---|---|
| `verified` | 法人番号から国税庁の登記を引け、商号が一致し、登記が閉鎖されていない |
| `foreign` | 外国会社等（法人種別 401）。裏の取り方が決まるまで `verified` にしない（当面は学生に出さない） |
| `unverified` | それ以外。法人番号が無い・国税庁に見つからない・商号が一致しない・閉鎖された・まだ照合していない |

判定は `company.ClassifyRegistry`。商号の比べ方は `cmd/update-registry-status` と同じ `houjinbangou.NormalizeCompanyName`。

## 照合の日次ジョブ（`verify_registry`）

- 定期取得のジョブとして毎日 04:30 に動く（法人番号の補完 `fill_corporate_numbers` の 04:00 のあと）。`HOUJIN_BANGOU_APP_ID` が無い環境では作られない
- 対象は有効・ゲスト投稿でない企業。法人番号のある企業は `FindByNumber` で登記を引いて状態を書く。
  商号が一致したときは、法人種別・閉鎖日・確認日時（`corporate_kind` / `registry_closed_on` / `registry_checked_at`）も保存する
- 商号が一致しないときは `unverified` にするだけで、登記の事実は書かない（法人番号の入力誤りの可能性があるため）
- **国税庁 API が失敗したときは状態を変えない**（障害で全社を非表示にしない）
- 法人番号が無い企業は問い合わせずに `unverified` に戻す（照合済みのあとに番号が消された企業を出し続けない）
- 1回の上限は `REGISTRY_VERIFY_DAILY_LIMIT`（既定300）。どこまで見たかを `crawl_sources.progress_cursor` に持ち、続きから再開する
- ログに件数（verified / foreign / unverified とその内訳、通信の失敗）と照合率を残す

## 表示のゲート（`COMPANY_REGISTRY_GATE`）

`true` にすると、次の学生向けの経路を `verified` の企業だけにする。既定は無効で、今と同じ表示になる。

| 経路 | 関数 |
|---|---|
| 企業一覧（`GET /api/companies`）・企業のブリーフ | `CompanyQueryRepository.GetCompaniesFiltered` |
| 企業詳細（`GET /api/companies/:id`） | `CompanyQueryRepository.GetCompanyByID` |
| マッチングの候補 | `CompanyRepository.FindAllPublished` |
| マッチング結果 | `UserCompanyMatchRepository.FindTopMatchesByUserAndSession` |
| お気に入り | `UserCompanyMatchRepository.FindFavoritedByUser` |
| 企業検索（`GET /api/companies/search`）と検索の選択肢（業界・職種） | `CompanySearchRepository.visible` / `SearchOptions` |
| 企業の市場情報（`GET /api/companies/:id/market-info`・`GET /api/companies/market-info`） | `activeCompanyExists`（`GetMarketInfoByCompanyID`・`GetAllMarketInfo`。企業詳細と同じく非公開・削除済みも除く） |
| 企業の求人一覧・職種での絞り込み | `publishedCompanyExists`（`GetJobPositionsByCompany`・企業検索の職種の条件） |
| 面接・履歴書の企業情報、企業研究AIチャット、企業名の候補、企業名のバリデーションの候補 | `CompanyPublicRepository` の `FindByID` / `FindByName` / `FindAllActiveNames` / `FindByIDs` / `FindByCorporateNumber` / `FindJobPositionByID`（基底から引き継ぐほかのメソッドにはゲートが掛からない。`company_public_repository_guard_test.go` が許可リストで管理する） |

管理画面の一覧・集計は絞らない（照合できていない企業を把握して是正するため）。
企業の関係・相関図は、この段では絞っていない（相関図には登記の状態による別の除外がある。
一覧・詳細と同じ条件に揃えるかは後続の段で決める）。

### 有効にする手順

1. 照合のジョブが全社をひととおり見終わるまで待つ（企業数 ÷ 300 日。`progress_cursor` が空に戻れば一周した）
2. 状態ごとの件数を確かめる（`SELECT registry_status, COUNT(*) FROM companies WHERE is_active = 1 GROUP BY registry_status`）。
   学生に見える企業とマッチングの件数がどれだけ減るかを見積もる
3. `COMPANY_REGISTRY_GATE=true` にして再起動する

有効にすると、企業名の確認（`POST /api/companies/validate`・`GET /api/companies/web-search`。履歴書と面接の企業選択で使う）が、
未照合の企業を DB の候補として見つけられなくなり、これまで DB で確定していた名前でも Web 検索に進む。
Web 検索の件数（費用）が増えうるので、有効にした前後で `api_call_logs` の `company_search` の件数と費用を比べる。
部分一致が1件だけのときに DB で確定する処理も、候補が減ることで別の企業に確定しやすくなる（後続で、存在の確認だけはゲートを外して引く形を検討する）。

切り戻しは `COMPANY_REGISTRY_GATE=false` にして再起動するだけ（照合の状態の列は残る）。

## 未決事項（PRD）

- 外国法人の裏の取り方（決まるまで `foreign` は表示しない）
- 出典 URL の無い項目を隠すと、企業概要などの多くが空欄になる（第2段で判断）
- 同名の法人が複数あるときの絞り込み（所在地が AI 推定だと循環する）は、法人番号の補完側（`ResolveCorporateNumber`）の課題
