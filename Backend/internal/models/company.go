package models

import (
	"time"

	"gorm.io/gorm"
)

// 登記照合の状態（Company.RegistryStatus。SOCAIAGENT-617）。
const (
	RegistryStatusVerified   = "verified"   // 法人番号から登記を引け、商号が一致し、閉鎖されていない
	RegistryStatusForeign    = "foreign"    // 外国会社等（法人種別 401）。裏の取り方が決まるまで verified にしない
	RegistryStatusUnverified = "unverified" // それ以外（未照合を含む）
)

// Company 企業情報
type Company struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"type:varchar(255);not null;index:idx_companies_active_name_id,priority:2" json:"name"`
	NameReading string `gorm:"type:varchar(255)" json:"name_reading"` // 企業名の読み仮名（ふりがな）
	// NameReadingSource は読み仮名の出どころ（gbizinfo / corporate_registry / website / manual。空は出どころ不明）。
	NameReadingSource    string `gorm:"type:varchar(24);not null;default:''" json:"name_reading_source,omitempty"`
	NameReadingSourceURL string `gorm:"type:varchar(500);not null;default:''" json:"name_reading_source_url,omitempty"`
	Description          string `gorm:"type:text" json:"description"`
	Industry             string `gorm:"type:varchar(100);index:idx_companies_active_status_industry,priority:3" json:"industry"`
	EmployeeCount        int    `gorm:"default:0" json:"employee_count"`
	EmployeeCountBasis   string `gorm:"type:varchar(16);not null;default:''" json:"employee_count_basis,omitempty"` // consolidated|standalone
	FoundedYear          int    `json:"founded_year"`
	Location             string `gorm:"type:varchar(255)" json:"location"`
	WebsiteURL           string `gorm:"type:varchar(500)" json:"website_url"`
	LogoURL              string `gorm:"type:varchar(500)" json:"logo_url"`
	CorporateNumber      string `gorm:"type:varchar(13);index" json:"corporate_number"`
	// 国税庁の法人番号公表サイトで確認した状態（cmd/update-registry-status が保存する）。
	// 管理画面などの既存レスポンスには出さない（相関図は専用の出力を持つ）。
	CorporateKind     string     `gorm:"type:varchar(3);not null;default:''" json:"-"` // 法人種別コード。空は未確認
	RegistryClosedOn  *time.Time `gorm:"type:date" json:"-"`                           // 登記記録の閉鎖等年月日。nil は閉鎖なし or 未確認
	RegistryCheckedAt *time.Time `json:"-"`                                            // 国税庁で確認した日時。nil は未確認
	// RegistryStatus は登記照合の状態（verified / foreign / unverified。SOCAIAGENT-617）。
	// 照合の日次ジョブ（verify_registry）が更新し、COMPANY_REGISTRY_GATE を有効にすると学生向けは verified だけになる。
	RegistryStatus  string     `gorm:"type:varchar(16);not null;default:'unverified';index:idx_companies_registry_status" json:"-"`
	SourceType      string     `gorm:"type:varchar(50)" json:"source_type"` // official, job_site, manual, scrape, web_search
	SourceURL       string     `gorm:"type:varchar(500)" json:"source_url"`
	SourceFetchedAt *time.Time `json:"source_fetched_at,omitempty"`
	// IsProvisional・IsActive に GORM の default タグは付けない。付けると Create のとき false が true に置き換わり、
	// 「仮登録: いいえ」「無効」で作っても反映されない（SOCAIAGENT-960）。DB の DEFAULT は残してあるので、
	// 新しく作るときは値を明示する（管理画面の作成で送られなかった項目は、コントローラが true を入れる）。
	IsProvisional bool `json:"is_provisional"`
	// IsGuestEntry はゲスト投稿(/company-entry)由来かどうか。表示可否の判断に使う(#1409)。
	// 以前は company_entry_submissions に行があるかで判定していたが、
	// その行が消えると審査前の企業が公開APIへ出た(fail-open)。監査用テーブルではなく
	// 企業行そのものに持たせる。
	IsGuestEntry     bool       `gorm:"not null;default:false;index:idx_companies_guest_entry" json:"is_guest_entry"`
	DataStatus       string     `gorm:"type:varchar(20);default:'draft';index:idx_companies_active_status_industry,priority:2;index:idx_companies_active_status_id,priority:2" json:"data_status"` // draft, published
	GBizLastSyncedAt *time.Time `json:"gbiz_last_synced_at,omitempty"`
	GBizSyncStatus   string     `gorm:"type:varchar(20)" json:"gbiz_sync_status"` // success, failed
	GBizSyncMessage  string     `gorm:"type:text" json:"gbiz_sync_message"`

	// #557 フィールド別鮮度・provenance
	InfoFetchedAt       *time.Time `json:"info_fetched_at,omitempty"`
	JobsFetchedAt       *time.Time `json:"jobs_fetched_at,omitempty"`
	TechFetchedAt       *time.Time `json:"tech_fetched_at,omitempty"`
	RelationsFetchedAt  *time.Time `json:"relations_fetched_at,omitempty"`
	LastModelUsed       string     `gorm:"type:varchar(64)" json:"last_model_used,omitempty"`
	LastFetchConfidence string     `gorm:"type:varchar(16)" json:"last_fetch_confidence,omitempty"` // high|medium|low
	InfoPromptVersion   string     `gorm:"type:varchar(64);not null;default:''" json:"info_prompt_version,omitempty"`
	// フィールド→取得元(gbizinfo|houjin_bangou|edinet|website|ai)。ai は公式値が無い項目への推定(SOCAIAGENT-825)。
	// 許可ソースと優先順位は companyfetch.fieldSourcePolicy。値が無いキーは取得元不明。
	FieldSources map[string]string `gorm:"type:json;serializer:json" json:"field_sources,omitempty"`

	// 企業の特徴・文化
	Culture        string `gorm:"type:text" json:"culture"`            // 企業文化の説明
	WorkStyle      string `gorm:"type:varchar(100)" json:"work_style"` // リモート、ハイブリッド、オフィス
	WelfareDetails string `gorm:"type:text" json:"welfare_details"`    // 福利厚生の詳細

	// 技術情報
	TechStack        string `gorm:"type:text" json:"tech_stack"`                // 使用技術スタック（JSON形式: 言語・フレームワーク）
	InfraStack       string `gorm:"type:text" json:"infra_stack"`               // インフラ構成（JSON形式: AWS/GCP/Azure等）
	CicdTools        string `gorm:"type:text" json:"cicd_tools"`                // CI/CDツール（JSON形式: GitHub Actions/Jenkins等）
	DevelopmentStyle string `gorm:"type:varchar(100)" json:"development_style"` // 開発手法（スクラム/ウォーターフォール等）

	// ビジネス情報
	MainBusiness string  `gorm:"type:text" json:"main_business"` // 主要事業内容
	AverageAge   float64 `json:"average_age"`                    // 平均年齢
	FemaleRatio  float64 `json:"female_ratio"`                   // 女性比率（%）

	// 評価・ステータス
	// IsActive に GORM の default タグは付けない（IsProvisional のコメントを参照）
	// 一覧の並び順用（SOCAIAGENT-1032）: idx_companies_active_updated_id / idx_companies_active_name_id
	IsActive   bool `gorm:"index:idx_companies_active_status_industry,priority:1;index:idx_companies_active_status_id,priority:1;index:idx_companies_active_updated_id,priority:1;index:idx_companies_active_name_id,priority:1" json:"is_active"`
	IsVerified bool `gorm:"default:false" json:"is_verified"` // 認証済み企業フラグ

	// BasicOnly は公開 API で法人番号が未解決のため基本情報のみ返していること（DBの列ではない。PublicView が立てる）。
	BasicOnly bool `gorm:"-" json:"basic_only,omitempty"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `gorm:"index:idx_companies_active_updated_id,priority:2,sort:desc" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// CompanyJobPosition 企業の募集職種
type CompanyJobPosition struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	CompanyID uint    `gorm:"not null;index" json:"company_id"`
	Company   Company `gorm:"foreignKey:CompanyID" json:"company"`

	Title         string      `gorm:"type:varchar(255);not null" json:"title"`
	JobURL        string      `gorm:"type:varchar(500)" json:"job_url"`
	Description   string      `gorm:"type:text" json:"description"`
	JobCategoryID uint        `gorm:"index" json:"job_category_id"`
	JobCategory   JobCategory `gorm:"foreignKey:JobCategoryID" json:"job_category"`

	// 給与情報
	MinSalary int `json:"min_salary"` // 最低年収（万円）
	MaxSalary int `json:"max_salary"` // 最高年収（万円）

	// 勤務条件
	EmploymentType string `gorm:"type:varchar(50)" json:"employment_type"` // 正社員、契約社員など
	WorkLocation   string `gorm:"type:varchar(255)" json:"work_location"`
	RemoteOption   bool   `gorm:"default:false" json:"remote_option"`

	// 必須スキル・歓迎スキル
	RequiredSkills  string `gorm:"type:text" json:"required_skills"`  // JSON形式
	PreferredSkills string `gorm:"type:text" json:"preferred_skills"` // JSON形式

	// 募集ステータス
	IsActive   bool   `gorm:"default:true;index:idx_company_job_positions_active_status,priority:1" json:"is_active"`
	DataStatus string `gorm:"type:varchar(20);default:'draft';index:idx_company_job_positions_active_status,priority:2" json:"data_status"` // draft, published, rejected

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// CompanyWeightProfile 企業の適性プロファイル（10カテゴリの重視度）
type CompanyWeightProfile struct {
	ID            uint                `gorm:"primaryKey"`
	CompanyID     uint                `gorm:"not null;uniqueIndex:idx_company_job"`
	Company       Company             `gorm:"foreignKey:CompanyID"`
	JobPositionID *uint               `gorm:"uniqueIndex:idx_company_job"` // 職種別に設定可能
	JobPosition   *CompanyJobPosition `gorm:"foreignKey:JobPositionID"`

	// 10カテゴリの重視度（0-100のスコア）。0 は正当な値なので GORM の default タグは付けない。
	// 付けると Create のとき 0 が 50 に置き換わる（SOCAIAGENT-959）。作るときは10軸とも値を入れる。
	TechnicalOrientation  int // 技術志向
	TeamworkOrientation   int // チームワーク志向
	LeadershipOrientation int // リーダーシップ志向
	CreativityOrientation int // 創造性志向
	StabilityOrientation  int // 安定志向
	GrowthOrientation     int // 成長志向
	WorkLifeBalance       int // ワークライフバランス
	ChallengeSeeking      int // チャレンジ志向
	DetailOrientation     int // 細部志向
	CommunicationSkill    int // コミュニケーション力

	CreatedAt time.Time
	UpdatedAt time.Time
}

// CompanyL1WarmRow は L1 温存バッチ用の候補行。
type CompanyL1WarmRow struct {
	Company
	HasWeightProfile bool `json:"has_weight_profile" gorm:"column:has_weight_profile"`
}

// L1CoverageStats は公開マッチングカタログの L1 充足統計。
type L1CoverageStats struct {
	PublishedTotal int64 `json:"published_total"`
	InfoFresh      int64 `json:"info_fresh"`
	HasProfile     int64 `json:"has_profile"`
	NeedsWarm      int64 `json:"needs_warm"`
}

// UserCompanyMatch ユーザーと企業のマッチング結果
type UserCompanyMatch struct {
	ID uint `gorm:"primaryKey"`
	// uniq_user_session_company は migration 000023 で追加した一意キー（#1166 の upsert が依存）
	UserID    uint   `gorm:"not null;index:idx_user_session;uniqueIndex:uniq_user_session_company,priority:1"`
	User      User   `gorm:"foreignKey:UserID"`
	SessionID string `gorm:"type:varchar(255);index:idx_user_session;uniqueIndex:uniq_user_session_company,priority:2"`
	CompanyID uint   `gorm:"not null;index;uniqueIndex:uniq_user_session_company,priority:3"`
	// MatchTieKey は同点順位の副キー（SOCAIAGENT-674）。
	// CRC32(CONCAT(user_id, ':', company_id)) の生成列。アプリからは書かない。
	MatchTieKey   uint32              `gorm:"column:match_tie_key;->" json:"-"`
	Company       Company             `gorm:"foreignKey:CompanyID"`
	JobPositionID *uint               `gorm:"index"`
	JobPosition   *CompanyJobPosition `gorm:"foreignKey:JobPositionID"`

	// マッチングスコア
	MatchScore         float64 `gorm:"not null"` // 総合マッチ度（0-100）
	TechnicalMatch     float64 // 技術志向マッチ度
	TeamworkMatch      float64 // チームワーク志向マッチ度
	LeadershipMatch    float64 // リーダーシップ志向マッチ度
	CreativityMatch    float64 // 創造性志向マッチ度
	StabilityMatch     float64 // 安定志向マッチ度
	GrowthMatch        float64 // 成長志向マッチ度
	WorkLifeMatch      float64 // ワークライフバランスマッチ度
	ChallengeMatch     float64 // チャレンジ志向マッチ度
	DetailMatch        float64 // 細部志向マッチ度
	CommunicationMatch float64 // コミュニケーション力マッチ度

	// MatchedAxisCount は MatchScore の算出に使えた軸の数（0-10）。
	// 未計測の軸は平均に含めないため、この値が小さいほど根拠が薄い（#1124）。
	//
	// 名前を evaluated_categories にしないのは、チャットの進捗表示が返す
	// 同名のJSONフィールド（ユーザースコアの非ゼロ件数）と意味が違うため。
	MatchedAxisCount int `gorm:"not null;default:0" json:"matched_axis_count"`

	// FitMismatchAxes は、本人の傾向と企業の重視点が大きく離れた軸の名前（カンマ区切り。SOCAIAGENT-670）。
	// 企業間でばらつきのある軸だけで数える。空は「ずれる軸なし」。
	FitMismatchAxes string `gorm:"size:120;not null;default:''" json:"-"`

	// JobMatched は、本人が選んだ職種の募集がある企業か（SOCAIAGENT-670）。加点だけで、除外はしない。
	JobMatched bool `gorm:"not null;default:false" json:"-"`

	// PreferenceTier は、本人の希望（職種・分野・勤務地）への適合の段（SOCAIAGENT-850。jobpref.Tier）。
	// 3=希望に合う、2=確かめられない、1=条件外、0=希望なし。並びは段 → 志向の近さ（matchrank.OrderSQL）。
	PreferenceTier int `gorm:"type:tinyint;not null;default:0" json:"-"`
	// PreferenceChecks は項目ごとの判定（jobpref.EncodeChecks。例: job=met,location=unmet）。
	PreferenceChecks string `gorm:"size:64;not null;default:''" json:"-"`
	// PreferenceBasis は判定に使った職種 ID・企業の業種・都道府県（jobpref.EncodeBasis。例: job=12,industry=IT・ソフトウェア,location=東京都）。
	// 表示では、職種がいまと違う判定を出さず、理由文はこの値で作る（判定と理由を同じ時点に揃える。SOCAIAGENT-977）。
	PreferenceBasis string `gorm:"size:255;not null;default:''" json:"-"`

	// マッチング理由・推薦文
	MatchReason              string `gorm:"type:text"` // AIが生成したマッチング理由
	MatchReasonPromptVersion string `gorm:"size:64;not null;default:''" json:"match_reason_prompt_version,omitempty"`

	// ステータス
	IsViewed    bool `gorm:"default:false"` // ユーザーが閲覧したか
	IsFavorited bool `gorm:"default:false"` // お気に入り登録
	IsApplied   bool `gorm:"default:false"` // 応募済み

	CreatedAt time.Time
	UpdatedAt time.Time
}

// UserApplicationStatus ユーザーの応募・選考ステータス管理
type UserApplicationStatus struct {
	ID        uint    `gorm:"primaryKey"`
	UserID    uint    `gorm:"not null;index:idx_user_company_app"`
	User      User    `gorm:"foreignKey:UserID"`
	CompanyID uint    `gorm:"not null;index:idx_user_company_app"`
	Company   Company `gorm:"foreignKey:CompanyID"`
	MatchID   uint    `gorm:"not null;index"` // UserCompanyMatch との紐付け

	// 選考ステータス（ValidStatuses: docs/requirements/application-status-transition.md）
	// not_applied / applied / document_screening / document_passed /
	// interview_scheduled / interview_in_progress / offered / accepted /
	// withdrawn / rejected
	Status string `gorm:"type:varchar(50);not null;default:'applied'"`
	Notes  string `gorm:"type:text"` // メモ・備考
	// ScoreSnapshot は応募時点のカテゴリ別スコア JSON（#203）。
	// キャリブレーションが応募後の最新スコアと混ざるのを防ぐ。
	ScoreSnapshot string `gorm:"type:text;column:score_snapshot"`

	AppliedAt       *time.Time // 応募日
	StatusUpdatedAt *time.Time // ステータス最終更新日

	// ActiveDedupKey はDB生成列（#1017）。終了状態(withdrawn/rejected/accepted)ではNULLになり、
	// それ以外は "user_id-company_id" になる。UNIQUE制約により進行中の重複応募をDBレベルで防ぐ。
	// 読み取り専用（アプリ側から書き込まない）。
	ActiveDedupKey *string `gorm:"column:active_dedup_key;->"`

	// ResultDiscloseAt は不採用を学生に見せ始める日時（SOCAIAGENT-911）。NULL は即時（以前の応募を含む）。
	ResultDiscloseAt *time.Time `gorm:"column:result_disclose_at"`
	// StatusBeforeResult / StatusUpdatedAtBeforeResult は、公開日時まで学生に見せる不合格前の状態。
	// 公開の通知を出したら空にする。
	StatusBeforeResult          *string    `gorm:"column:status_before_result;type:varchar(50)"`
	StatusUpdatedAtBeforeResult *time.Time `gorm:"column:status_updated_at_before_result"`

	CreatedAt time.Time
	UpdatedAt time.Time
}

// ResultHiddenFromStudent は、不採用だが公開日時前で学生にはまだ見せない応募か。
func (a *UserApplicationStatus) ResultHiddenFromStudent(now time.Time) bool {
	return a.Status == "rejected" && a.ResultDiscloseAt != nil && now.Before(*a.ResultDiscloseAt)
}

// StatusForStudent は学生に見せる選考ステータスと更新日時を返す（SOCAIAGENT-911）。
// 公開日時前の不採用は、不合格にする前の状態を返す。学生向けの経路は必ずこれを通すこと。
func (a *UserApplicationStatus) StatusForStudent(now time.Time) (string, *time.Time) {
	if !a.ResultHiddenFromStudent(now) {
		return a.Status, a.StatusUpdatedAt
	}
	// 前の状態が欠けていても不採用は出さない（fail-closed）。
	before := "applied"
	if a.StatusBeforeResult != nil && *a.StatusBeforeResult != "" {
		before = *a.StatusBeforeResult
	}
	return before, a.StatusUpdatedAtBeforeResult
}

// ApplicationStatusEvent は選考ステータスの遷移1件。変更者はロールだけ（SOCAIAGENT-673）。
type ApplicationStatusEvent struct {
	ID            uint   `gorm:"primaryKey"`
	ApplicationID uint   `gorm:"not null;index:idx_application_status_events_application,priority:1"`
	UserID        uint   `gorm:"not null;index"`
	FromStatus    string `gorm:"type:varchar(50);not null;default:''"`
	ToStatus      string `gorm:"type:varchar(50);not null"`
	ActorRole     string `gorm:"type:varchar(32);not null"`
	CreatedAt     time.Time
}

func (ApplicationStatusEvent) TableName() string { return "application_status_events" }

// CompanyProfileUpdateHistory 企業プロファイル更新履歴（ロールバック用）
type CompanyProfileUpdateHistory struct {
	ID        uint    `gorm:"primaryKey"`
	CompanyID uint    `gorm:"not null;index"`
	Company   Company `gorm:"foreignKey:CompanyID"`

	// 更新前プロファイル（JSON）
	PreviousProfile string `gorm:"type:text;not null"`
	// 更新後プロファイル（JSON）
	NewProfile string `gorm:"type:text;not null"`

	// 更新トリガー: "auto_batch" / "admin_manual"
	Trigger string `gorm:"type:varchar(50);not null;default:'auto_batch'"`
	// 再計算に使用した通過実績件数
	SampleCount int `gorm:"not null;default:0"`

	CreatedAt time.Time
}

// CompanyReview 企業レビュー（オプション機能）
type CompanyReview struct {
	ID        uint    `gorm:"primaryKey"`
	CompanyID uint    `gorm:"not null;index"`
	Company   Company `gorm:"foreignKey:CompanyID"`
	UserID    uint    `gorm:"not null;index"`
	User      User    `gorm:"foreignKey:UserID"`

	// レビュー内容
	Rating  int    `gorm:"not null"` // 1-5の評価
	Title   string `gorm:"type:varchar(255)"`
	Comment string `gorm:"type:text"`

	// レビューカテゴリ別評価
	WorkLifeRating     int // ワークライフバランス評価
	CultureRating      int // 企業文化評価
	GrowthRating       int // 成長機会評価
	CompensationRating int // 報酬評価

	// ステータス
	IsVerified bool `gorm:"default:false"` // 認証済みレビュー
	IsPublic   bool `gorm:"default:true"`

	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// CompanyBenefit 企業の福利厚生
type CompanyBenefit struct {
	ID        uint    `gorm:"primaryKey"`
	CompanyID uint    `gorm:"not null;index"`
	Company   Company `gorm:"foreignKey:CompanyID"`

	BenefitType string `gorm:"type:varchar(100);not null"` // 健康保険、退職金、リモートワークなど
	Description string `gorm:"type:text"`

	CreatedAt time.Time
	UpdatedAt time.Time
}
