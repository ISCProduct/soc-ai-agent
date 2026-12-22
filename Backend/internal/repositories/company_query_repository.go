package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Backend/internal/models"

	"gorm.io/gorm"
)

// CompanyQueryRepository は CompanyRelationQueryRepository インターフェースの実装。
type CompanyQueryRepository struct {
	db *gorm.DB
}

func NewCompanyQueryRepository(db *gorm.DB) *CompanyQueryRepository {
	return &CompanyQueryRepository{db: db}
}

// guestEntryVisibilityGuard は「ゲストが投稿し、まだ公開されていない企業」を
// 指す行を除く SQL 条件を組み立てる（#1203）。
// cols には企業IDを持つ列を並べる（relations なら4つの端点、market_info なら1つ）。
// いずれかの列が非公開のゲスト投稿企業を指していれば、その行ごと返さない。
//
// /company-entry は無認証で投稿でき（honeypot とレート制限のみ）、
// 作られる企業は data_status='draft' で始まる。審査前にそのまま公開APIへ出ると、
// 任意の内容の企業を作って即座に学生へ露出させられる。
//
// data_status だけで弾けない理由:
// draft は自動収集した全企業の既定状態でもあり（crawl_*/gbizinfo 等）、
// 実データでは 842社中 752社が draft。data_status='published' で絞ると
// 公開企業一覧が9割減し、学生の企業検索・面接の企業選択・履歴書サジェストが
// 軒並み空になる。source_type='manual' も crawl_service/l1_seed_service が使うため
// 識別子にならない。
//
// ゲスト投稿は company_entry_submissions に必ず行が作られる
// （company_entry_service.go）ので、これを唯一の識別子とする。
// 管理者が公開すると data_status='published' になり、以後は表示される。
// 注意: company_entry_submissions の行が消えるとガードは fail-open する
// （投稿履歴が無い＝ゲスト投稿ではない、と判定される）。現状この行を削除する
// コードは無いが、データ整理や削除要求で消すときは data_status も合わせること。
// 逆に公開後に却下されると is_active=false になる（data_status は published のまま）ため、
// そちらも非表示に含める。これが無いと相関図にノードだけ出て詳細が404になる。
//
// 端点が複数あるときは、列ごとの NOT EXISTS を AND でつなぐ（SOCAIAGENT-1028）。
// c.id IN (端点4本) を1つの NOT EXISTS にまとめると companies を主キーで引けず、
// 関係一覧が企業数に比例して遅くなっていた。「どれかの端点が該当企業を指す行は無い」と
// 「各端点が該当企業を指していない」は同じ意味。NULL 端点は c.id = NULL が一致しないため
// 自然に通る（資本関係と取引関係で使う列が異なる）。
// publishedCompanyExists は「その企業が公開済みで有効」を要求する。
//
// guestEntryVisibilityGuard（ゲスト投稿だけを弾く NOT EXISTS）より強く、
// 掲載承認前の企業を一律に除外する。学生向けの導線はすべてこの条件に揃える。
//
// 登記照合のゲート（COMPANY_REGISTRY_GATE。SOCAIAGENT-617）が有効なら、照合済みの企業だけにする。
// 企業詳細を隠しても、求人の API から照合できていない企業が読めないように。
func publishedCompanyExists(col string) string {
	return fmt.Sprintf(`EXISTS (
	SELECT 1 FROM companies c
	WHERE c.id = %s
	  AND c.is_active = true
	  AND c.data_status = 'published'
	  AND c.deleted_at IS NULL%s
)`, col, registryGateAndSQL("c"))
}

// activeCompanyExists は col の企業が、企業詳細（GetCompanyByID）と同じ公開条件を満たすことの条件。
// 有効（is_active）・削除されていない・登記照合のゲートが有効なら照合済み（SOCAIAGENT-963）。
// 審査前のゲスト投稿は guestEntryVisibilityGuard で別に除く。col は呼び出し元がコード内のリテラルで渡す。
func activeCompanyExists(col string) string {
	return fmt.Sprintf(`EXISTS (
	SELECT 1 FROM companies c
	WHERE c.id = %s
	  AND c.is_active = true
	  AND c.deleted_at IS NULL%s
)`, col, registryGateAndSQL("c"))
}

func guestEntryVisibilityGuard(cols ...string) string {
	// companies.is_guest_entry を主たる判定に使う(#1409)。
	// 以前は company_entry_submissions の行の有無だけで判定しており、
	// その行が消えると「ゲスト投稿ではない」と見なされて審査前の企業が
	// 未認証の公開APIへ出た(fail-open)。表示可否の材料を監査用テーブルに
	// 置いていたのが原因なので、企業行側へ移した。
	//
	// company_entry_submissions 側の条件も残す。マイグレーションの埋め漏れや、
	// フラグを立てない経路が後から増えたときに、片方だけで素通りさせない。
	return notExistsPerColumn(cols, `NOT EXISTS (
	SELECT 1 FROM companies c
	WHERE c.id = %s
	  AND (c.data_status <> 'published' OR c.is_active = false)
	  AND (
	    c.is_guest_entry = true
	    OR EXISTS (SELECT 1 FROM company_entry_submissions s WHERE s.company_id = c.id)
	  )
)`)
}

// inactiveCompanyGuard は端点のいずれかが停止中の企業である行を除く条件を返す。
// 相関図(SOCAIAGENT-694)は停止中の企業を出さないため、関係一覧から選べても開けない企業が残らないよう揃える。
func inactiveCompanyGuard(cols ...string) string {
	return notExistsPerColumn(cols, `NOT EXISTS (SELECT 1 FROM companies c WHERE c.id = %s AND c.is_active = false)`)
}

// notExistsPerColumn は列ごとに format（%s に列名）を埋め、複数なら AND でつないで括弧で囲む。
// 列名は呼び出し元がコード内のリテラルで渡す（外部入力を入れない）。
func notExistsPerColumn(cols []string, format string) string {
	parts := make([]string, len(cols))
	for i, col := range cols {
		parts[i] = fmt.Sprintf(format, col)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

// GetByCompanyID 指定企業IDに関連する企業関係を取得
func (r *CompanyQueryRepository) GetByCompanyID(companyID uint) ([]models.CompanyRelation, error) {
	var relations []models.CompanyRelation
	err := r.db.
		Preload("Parent").
		Preload("Child").
		Preload("From").
		Preload("To").
		Where("parent_id = ? OR child_id = ? OR from_id = ? OR to_id = ?",
			companyID, companyID, companyID, companyID).
		Where("is_active = ?", true).
		// 端点のいずれかが審査前のゲスト投稿なら、その関係ごと返さない（#1203）。
		// Preload("Parent"/"Child"/"From"/"To") が models.Company を丸ごと返すため、
		// ここを塞がないと企業一覧を絞っても隣から読めてしまう。
		Where(guestEntryVisibilityGuard("parent_id", "child_id", "from_id", "to_id")).
		Where(inactiveCompanyGuard("parent_id", "child_id", "from_id", "to_id")).
		Find(&relations).Error
	return relations, err
}

// GetAll 全企業関係を取得
func (r *CompanyQueryRepository) GetAll() ([]models.CompanyRelation, error) {
	var relations []models.CompanyRelation
	err := r.db.
		Preload("Parent").
		Preload("Child").
		Preload("From").
		Preload("To").
		Where("is_active = ?", true).
		Where(guestEntryVisibilityGuard("parent_id", "child_id", "from_id", "to_id")).
		Where(inactiveCompanyGuard("parent_id", "child_id", "from_id", "to_id")).
		Find(&relations).Error
	return relations, err
}

// GetMarketInfoByCompanyID 指定企業の市場情報を取得。
// 企業詳細と同じ公開条件を満たさない企業（非公開・削除済み・登記照合前・審査前のゲスト投稿）は返さない（SOCAIAGENT-963）。
func (r *CompanyQueryRepository) GetMarketInfoByCompanyID(companyID uint) (*models.CompanyMarketInfo, error) {
	var marketInfo models.CompanyMarketInfo
	err := r.db.
		Preload("Company").
		Where("company_id = ?", companyID).
		Where(activeCompanyExists("company_market_info.company_id")).
		Where(guestEntryVisibilityGuard("company_id")).
		First(&marketInfo).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &marketInfo, nil
}

// GetAllMarketInfo 全企業の市場情報を取得。公開条件は GetMarketInfoByCompanyID と同じ（SOCAIAGENT-963）。
func (r *CompanyQueryRepository) GetAllMarketInfo() ([]models.CompanyMarketInfo, error) {
	var marketInfos []models.CompanyMarketInfo
	err := r.db.
		Preload("Company").
		Where(activeCompanyExists("company_market_info.company_id")).
		Where(guestEntryVisibilityGuard("company_id")).
		Find(&marketInfos).Error
	return marketInfos, err
}

// GetJobPositionsByCompany 企業の公開済み求人一覧を取得
func (r *CompanyQueryRepository) GetJobPositionsByCompany(companyID uint) ([]models.CompanyJobPosition, error) {
	var positions []models.CompanyJobPosition
	err := r.db.
		Where("company_id = ? AND is_active = ? AND data_status = ?", companyID, true, "published").
		// 求人側の data_status だけでなく企業側も見る。
		//
		// 以前は guestEntryVisibilityGuard で企業側を見ていたが、あれは
		// company_entry_submissions に行があるゲスト投稿企業にしか効かない。
		// 通常経路で作られた draft 企業（＝まだ掲載承認していない企業）の求人は
		// この未認証エンドポイントからそのまま読めていた。
		//
		// 企業一覧・マッチングが使う FindAllPublished と同じ条件に揃える。
		Where(publishedCompanyExists("company_job_positions.company_id")).
		Preload("JobCategory").
		Order("created_at desc").
		Find(&positions).Error
	return positions, err
}

// GetCompanyByID 指定IDの企業を取得。
// 審査前のゲスト投稿は返さない（#1203）。
func (r *CompanyQueryRepository) GetCompanyByID(id uint) (*models.Company, error) {
	var company models.Company
	q := r.db.
		Where("id = ? AND is_active = ?", id, true).
		Where(guestEntryVisibilityGuard("companies.id"))
	if cond, v, ok := registryGateWhere(); ok {
		q = q.Where(cond, v) // 登記照合のゲート（SOCAIAGENT-617。有効なときだけ）
	}
	err := q.First(&company).Error
	if err != nil {
		return nil, err
	}
	return &company, nil
}

// GetCompaniesFiltered フィルタリングされた企業一覧と総件数を取得
func (r *CompanyQueryRepository) GetCompaniesFiltered(limit, offset int, industry, name, tech string) ([]models.Company, int64, error) {
	var total int64
	if err := applyCompanyFilters(r.db.Model(&models.Company{}), industry, name, tech).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	order := "updated_at DESC, id ASC"
	if name != "" {
		// 同名の企業の並びを固定する（SOCAIAGENT-781）
		order = "name ASC, id ASC"
	}

	var companies []models.Company
	err := applyCompanyFilters(r.db, industry, name, tech).
		Limit(limit).
		Offset(offset).
		Order(order).
		Find(&companies).Error
	return companies, total, err
}

// GetCorrelationCompaniesFiltered は相関図が表示できる企業だけを、名前検索・ページングして返す。
// graph service の correlationExcluded と同じ除外条件をSQLで適用し、対象外の公的機関や閉鎖企業が
// 起点候補に混ざって選択後404になることを防ぐ。
func (r *CompanyQueryRepository) GetCorrelationCompaniesFiltered(ctx context.Context, limit, offset int, name string) ([]models.Company, int64, error) {
	query := correlationCompanyOptionsQuery(r.db.WithContext(ctx), name)
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order := "updated_at DESC, id ASC"
	if strings.TrimSpace(name) != "" {
		order = "name ASC, id ASC"
	}
	var companies []models.Company
	err := query.Order(order).Limit(limit).Offset(offset).Find(&companies).Error
	return companies, total, err
}

func correlationCompanyOptionsQuery(db *gorm.DB, name string) *gorm.DB {
	query := db.Model(&models.Company{}).
		Where("companies.is_active = ?", true).
		Where(guestEntryVisibilityGuard("companies.id")).
		Where(`(companies.registry_checked_at IS NULL OR (
			companies.corporate_kind NOT IN (?, ?) AND
			(companies.registry_closed_on IS NULL OR COALESCE(companies.employee_count, 0) >= ? OR EXISTS (
				SELECT 1 FROM company_market_info cmi WHERE cmi.company_id = companies.id AND cmi.is_listed = true
			))
		))`, "101", "201", 1000)
	if cond, v, ok := registryGateWhere(); ok {
		query = query.Where(cond, v)
	}
	if name = strings.TrimSpace(name); name != "" {
		// ワイルドカード（% と _）は文字どおりに扱う（SOCAIAGENT-962。エスケープは companyNameLikeCond と同じ '!'）
		query = query.Where("companies.name LIKE ? ESCAPE '!'", "%"+escapeCompanyNameLike(name)+"%")
	}
	return query
}

// applyCompanyFilters は無認証の企業検索に共通の絞り込みを適用する。
// 審査前のゲスト投稿を除く理由は unreviewedGuestEntryCondition のコメント参照（#1203）。
func applyCompanyFilters(db *gorm.DB, industry, name, tech string) *gorm.DB {
	db = db.Where("is_active = ?", true).Where(guestEntryVisibilityGuard("companies.id"))
	if cond, v, ok := registryGateWhere(); ok {
		db = db.Where(cond, v) // 登記照合のゲート（SOCAIAGENT-617。有効なときだけ）
	}
	if industry != "" {
		db = db.Where("industry = ?", industry)
	}
	// 検索語のワイルドカード（% と _）は文字どおりに扱う（SOCAIAGENT-962）
	if name != "" {
		db = db.Where(companyNameLikeCond, "%"+escapeCompanyNameLike(name)+"%")
	}
	if tech != "" {
		like := "%" + escapeCompanyNameLike(tech) + "%"
		db = db.Where("tech_stack LIKE ? ESCAPE '!' OR infra_stack LIKE ? ESCAPE '!' OR cicd_tools LIKE ? ESCAPE '!'", like, like, like)
	}
	return db
}
