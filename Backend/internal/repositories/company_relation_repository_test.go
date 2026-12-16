package repositories_test

// CompanyRelationRepository の資本/ビジネス Upsert テスト（Issue #572）
// 実行: cd Backend && go test ./test/repositories/ -run TestCompanyRelation -v

import (
	"context"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/models"
	"Backend/internal/repositories"
)

func newRelationRepoTestDB(t *testing.T) (*repositories.CompanyRelationRepository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock作成失敗: %v", err)
	}
	dialector := mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	})
	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm open失敗: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return repositories.NewCompanyRelationRepository(db), mock
}

func TestUpsertCapitalRelation_CreatesWithParentChild(t *testing.T) {
	repo, mock := newRelationRepoTestDB(t)

	// 2社の間の資本関係を両方向でまとめて読む（verified の有無を見るため）。無ければ作る。
	mock.ExpectQuery("SELECT .* FROM `company_relations`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_relations`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	ratio := 100.0
	wrote, err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", &ratio, "完全子会社")
	if wrote != true {
		t.Errorf("書いたか = %v, want %v", wrote, true)
	}
	if err != nil {
		t.Fatalf("UpsertCapitalRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
}

func TestUpsertBusinessRelation_CreatesWithFromTo(t *testing.T) {
	repo, mock := newRelationRepoTestDB(t)

	mock.ExpectQuery("SELECT .* FROM `company_relations`").
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_relations`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := repo.UpsertBusinessRelation(1, 2, "business_partner", "業務提携"); err != nil {
		t.Fatalf("UpsertBusinessRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
}

func TestIsCapitalRelationType(t *testing.T) {
	if !models.IsCapitalRelationType("capital_subsidiary") {
		t.Fatal("expected capital_subsidiary to be capital")
	}
	if models.IsCapitalRelationType("business_partner") {
		t.Fatal("expected business_partner not to be capital")
	}
}

// relRow は既存の関係1行（sqlmock 用）。
type relRow struct {
	id, parent, child uint
	typ, status       string
	desc, importID    string
	sourceType        string
	sourceURL         string
	ratio             any
	asOf              *time.Time
	inactive, deleted bool
}

func relationRows(id, parentID, childID uint, relationType, status string, asOf *time.Time) *sqlmock.Rows {
	return relationRow(relRow{id: id, parent: parentID, child: childID, typ: relationType, status: status, asOf: asOf, ratio: 60.0})
}

func relationRow(rs ...relRow) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id", "parent_id", "child_id", "relation_type", "ratio", "description", "source_type", "source_url", "verification_status", "data_import_id", "source_as_of", "is_active", "deleted_at"})
	for _, r := range rs {
		if r.sourceType == "" {
			r.sourceType = "legacy"
		}
		var a, del any
		if r.asOf != nil {
			a = *r.asOf
		}
		if r.deleted {
			del = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		rows.AddRow(r.id, r.parent, r.child, r.typ, r.ratio, r.desc, r.sourceType, r.sourceURL, r.status, r.importID, a, !r.inactive, del)
	}
	return rows
}

// 出典の確かな値（EDINET・確認済み CSV = verified）は、出典の無い AI 推定（UpsertCapitalRelation）で上書きしない（SOCAIAGENT-1001）。
func TestUpsertCapitalRelation_KeepsVerified(t *testing.T) {
	tests := []struct {
		name       string
		existing   *sqlmock.Rows
		wantUpdate bool
	}{
		{"同じ種別の verified は上書きしない", relationRows(5, 1, 2, "capital_subsidiary", "verified", nil), false},
		{"別の種別でも verified があれば足さない", relationRows(5, 1, 2, "capital_affiliate", "verified", nil), false},
		{"向きが逆でも verified があれば足さない", relationRows(5, 2, 1, "capital_subsidiary", "verified", nil), false},
		{"AI 推定・旧データ（legacy）は上書きしてよい", relationRows(5, 1, 2, "capital_subsidiary", "legacy", nil), true},
		{"シードの（出所: 公開情報）行は上書きしない", relationRow(relRow{id: 5, parent: 1, child: 2, typ: "capital_subsidiary", status: "legacy", ratio: 45.0,
			desc: "有価証券報告書に連結子会社として記載（議決権所有割合45%）（出所: 公開情報）"}), false},
		{"データ取り込みの行は上書きしない", relationRow(relRow{id: 5, parent: 1, child: 2, typ: "capital_subsidiary", status: "legacy", importID: "import-1"}), false},
		{"EDINET 由来の行は上書きしない", relationRow(relRow{id: 5, parent: 1, child: 2, typ: "capital_subsidiary", status: "legacy", sourceType: "edinet"}), false},
		{"出典 URL だけある行も上書きしない", relationRow(relRow{id: 5, parent: 1, child: 2, typ: "capital_subsidiary", status: "legacy", sourceURL: "https://example.com/ir"}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newRelationRepoTestDB(t)
			mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(tt.existing)
			if tt.wantUpdate {
				expectCorporateNumbers(mock, "1111111111111", "2222222222222")
				mock.ExpectBegin()
				mock.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			ratio := 100.0
			wrote, err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", &ratio, "AI 推定")
			if wrote != tt.wantUpdate {
				t.Errorf("書いたか = %v, want %v", wrote, tt.wantUpdate)
			}
			if err != nil {
				t.Fatalf("UpsertCapitalRelation failed: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
		})
	}
}

// newRelationRepoCaptureDB は sqlmock の DB に加え、INSERT/UPDATE で書き込まれる関係の値を記録する。
func newRelationRepoCaptureDB(t *testing.T) (*repositories.CompanyRelationRepository, sqlmock.Sqlmock, *[]models.CompanyRelation) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock作成失敗: %v", err)
	}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("gorm open失敗: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	written := &[]models.CompanyRelation{}
	capture := func(tx *gorm.DB) {
		if r, ok := tx.Statement.Dest.(*models.CompanyRelation); ok {
			*written = append(*written, *r)
		}
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:capture_create", capture); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:capture_update", capture); err != nil {
		t.Fatal(err)
	}
	return repositories.NewCompanyRelationRepository(db), mock, written
}

// existingCapitalRow は SELECT が返す既存の資本関係（比率 45、説明「原文」）。
func existingCapitalRow(sourceURL, verificationStatus, dataImportID, description string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "parent_id", "child_id", "relation_type", "ratio", "description",
		"source_type", "source_url", "verification_status", "data_import_id", "is_active"}).
		AddRow(10, 1, 2, "capital_subsidiary", 45.0, description, "legacy", sourceURL, verificationStatus, dataImportID, true)
}

func ptrFloat(v float64) *float64 { return &v }

// SOCAIAGENT-1000: 比率の分からない新しい関係は NULL のまま作る。
func TestUpsertCapitalRelation_CreatesWithNilRatio(t *testing.T) {
	repo, mock, written := newRelationRepoCaptureDB(t)
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	wrote, err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", nil, "")
	if wrote != true {
		t.Errorf("書いたか = %v, want %v", wrote, true)
	}
	if err != nil {
		t.Fatalf("UpsertCapitalRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
	if len(*written) != 1 || (*written)[0].Ratio != nil {
		t.Fatalf("比率は NULL で作る: %+v", *written)
	}
}

// SOCAIAGENT-1000: 出典の無い既存行は更新するが、渡された比率が nil なら既存の比率を消さない。
func TestUpsertCapitalRelation_UpdatesLegacyRow(t *testing.T) {
	tests := []struct {
		name      string
		ratio     *float64
		wantRatio float64
	}{
		{"比率が nil なら既存の比率を残す", nil, 45},
		{"比率があれば置き換える", ptrFloat(60), 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock, written := newRelationRepoCaptureDB(t)
			mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(existingCapitalRow("", "legacy", "", "原文"))
			expectCorporateNumbers(mock, "1111111111111", "2222222222222")
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			wrote, err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", tt.ratio, "AIの説明")
			if wrote != true {
				t.Errorf("書いたか = %v, want %v", wrote, true)
			}
			if err != nil {
				t.Fatalf("UpsertCapitalRelation failed: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
			if len(*written) != 1 {
				t.Fatalf("UPDATE が 1 回ではない: %d", len(*written))
			}
			got := (*written)[0]
			if got.Ratio == nil || *got.Ratio != tt.wantRatio {
				t.Errorf("ratio = %v, want %v", got.Ratio, tt.wantRatio)
			}
			if got.Description != "AIの説明" {
				t.Errorf("description = %q, want %q", got.Description, "AIの説明")
			}
		})
	}
}

// SOCAIAGENT-1000: 確認済み・出典つき・取込・シードの行は、AI 取得で比率も説明も書き換えない。
func TestUpsertCapitalRelation_KeepsConfirmedRow(t *testing.T) {
	tests := []struct {
		name               string
		sourceURL          string
		verificationStatus string
		dataImportID       string
		description        string
	}{
		{"確認済み", "", "verified", "", "原文"},
		{"取込の行", "", "legacy", "imp-1", "原文"},
		{"出典 URL つき", "https://example.com/a.pdf", "legacy", "", "原文"},
		{"シードの行", "", "legacy", "", "有価証券報告書に記載" + models.FactRelationDescSuffix},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock, written := newRelationRepoCaptureDB(t)
			mock.ExpectQuery("SELECT .* FROM `company_relations`").
				WillReturnRows(existingCapitalRow(tt.sourceURL, tt.verificationStatus, tt.dataImportID, tt.description))

			wrote, err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", ptrFloat(100), "AIの説明")
			if wrote != false {
				t.Errorf("書いたか = %v, want %v", wrote, false)
			}
			if err != nil {
				t.Fatalf("UpsertCapitalRelation failed: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
			if len(*written) != 0 {
				t.Errorf("確認済みの行を書き換えた: %+v", *written)
			}
		})
	}
}

// expectCorporateNumbers は推定行だけのときに読む親子（id 1, 2）の法人番号を返す。
func expectCorporateNumbers(mock sqlmock.Sqlmock, parent, child string) {
	mock.ExpectQuery("SELECT .* FROM `companies`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "corporate_number"}).AddRow(1, parent).AddRow(2, child))
}

// SOCAIAGENT-1000/1001: 説明が書き換わって列では推定に見えるシードの行も、親子の法人番号がシード一覧にあれば書き換えない。
func TestUpsertCapitalRelation_KeepsSeedPairByCorporateNumber(t *testing.T) {
	seed := models.SeedCapitalRelationCorporateNumbers()[0]
	repo, mock, written := newRelationRepoCaptureDB(t)
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(existingCapitalRow("", "legacy", "", "AI が書き換えた説明"))
	expectCorporateNumbers(mock, seed[0], seed[1])
	wrote, err := repo.UpsertCapitalRelation(1, 2, "capital_subsidiary", ptrFloat(100), "AIの説明")
	if wrote != false {
		t.Errorf("書いたか = %v, want %v", wrote, false)
	}
	if err != nil {
		t.Fatalf("UpsertCapitalRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
	if len(*written) != 0 {
		t.Errorf("シードの行を書き換えた: %+v", *written)
	}
}

// 確かな出典どうしなら、EDINET（verified）はシードの行を新しい値で置き換えてよい。
func TestUpsertSourcedCapitalRelation_ReplacesSeed(t *testing.T) {
	repo, mock, written := newRelationRepoCaptureDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT .* FROM `company_relations`").
		WillReturnRows(existingCapitalRow("", "legacy", "", "記載"+models.FactRelationDescSuffix))
	mock.ExpectExec("UPDATE `company_relations`").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	parent, child := uint(1), uint(2)
	if err := repo.UpsertSourcedCapitalRelation(context.Background(), &models.CompanyRelation{
		ParentID: &parent, ChildID: &child, RelationType: "capital_subsidiary", Ratio: ptrFloat(46), SourceType: "edinet", VerificationStatus: "verified",
	}); err != nil {
		t.Fatalf("UpsertSourcedCapitalRelation failed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
	if len(*written) != 1 || (*written)[0].Ratio == nil || *(*written)[0].Ratio != 46 || (*written)[0].VerificationStatus != "verified" {
		t.Errorf("EDINET の値で置き換える: %+v", *written)
	}
}

// 出典つきの保存（SOCAIAGENT-1001）。同じ確かさなら古い時点の値で新しい値を上書きしない。同じ書類を何度流しても行は増えない。
// 書いたときは、同じ2社（両方向）の他の資本関係のうち、確かさが下、または同じ確かさで基準日が古い（無い）行を無効にする。
// 論理削除された同じ組は、人が外したものとして戻さない。無効（is_active=false）は supersedes が付けた印なので、上書きできれば戻す。
func TestUpsertSourcedCapitalRelation(t *testing.T) {
	d := func(y int) *time.Time {
		v := time.Date(y, 3, 31, 0, 0, 0, 0, time.UTC)
		return &v
	}
	target := func(r relRow) relRow { r.id, r.parent, r.child, r.typ = 5, 1, 2, "capital_subsidiary"; return r }
	other := func(parent, child uint, typ string, r relRow) relRow {
		r.id, r.parent, r.child, r.typ = 6, parent, child, typ
		return r
	}
	tests := []struct {
		name       string
		existing   []relRow
		want       string // "insert" / "update" / "none"。":candidate" を付けると新しい値を未確認の IR 等にする
		deactivate bool   // id 6 を無効にするか
	}{
		{"無ければ作る", nil, "insert", false},
		{"AI 推定（legacy）は上書きする", []relRow{target(relRow{status: "legacy"})}, "update", false},
		{"同じ時点（再実行）は同じ行を更新し、増やさない", []relRow{target(relRow{status: "verified", asOf: d(2025)})}, "update", false},
		{"古い時点の verified は新しい時点で上書きする", []relRow{target(relRow{status: "verified", asOf: d(2024)})}, "update", false},
		{"新しい時点の verified は古い時点で上書きしない", []relRow{target(relRow{status: "verified", asOf: d(2026)})}, "none", false},
		{"出典の手がかりだけの値（IR など）は、時点が新しくても verified で置き換える", []relRow{target(relRow{status: "candidate", sourceType: "press_release", sourceURL: "https://example.com/ir", asOf: d(2026)})}, "update", false},
		{"verified でない値では verified を上書きしない", []relRow{target(relRow{status: "verified", asOf: d(2024)})}, "none:candidate", false},
		{"(a) AI 推定の別種別は無効にする", []relRow{other(1, 2, "capital_affiliate", relRow{status: "legacy"})}, "insert", true},
		{"(b) AI 推定の逆向きは無効にする", []relRow{other(2, 1, "capital_subsidiary", relRow{status: "legacy"})}, "insert", true},
		{"(c) 前期の verified の別種別は無効にする", []relRow{other(1, 2, "capital_affiliate", relRow{status: "verified", asOf: d(2024)})}, "insert", true},
		{"同じ確かさで基準日の無い別種別は無効にする", []relRow{other(1, 2, "capital_affiliate", relRow{status: "candidate", sourceURL: "https://example.com/ir"})}, "insert:candidate", true},
		{"同じ2社に確かさが上の有効な行があれば、作らない", []relRow{other(1, 2, "capital_affiliate", relRow{status: "verified", asOf: d(2024)})}, "none:candidate", false},
		{"同じ2社に新しい期の有効な行があれば、作らない", []relRow{other(1, 2, "capital_affiliate", relRow{status: "verified", asOf: d(2026)})}, "none", false},
		{"逆向きの新しい期の有効な行があっても、作らない", []relRow{other(2, 1, "capital_subsidiary", relRow{status: "verified", asOf: d(2026)})}, "none", false},
		{"新しい期の行が無効なら、作る", []relRow{other(1, 2, "capital_affiliate", relRow{status: "verified", asOf: d(2026), inactive: true})}, "insert", false},
		{"同じ期の verified の別種別は無効にしない", []relRow{other(1, 2, "capital_affiliate", relRow{status: "verified", asOf: d(2025)})}, "insert", false},
		{"既に無効の行は書き直さない", []relRow{other(1, 2, "capital_affiliate", relRow{status: "legacy", inactive: true})}, "insert", false},
		{"論理削除された同じ組は作り直さない", []relRow{target(relRow{status: "legacy", deleted: true})}, "none", false},
		{"無効の同じ組は、上書きできれば有効に戻して書く（無効にするのは supersedes だけ）", []relRow{target(relRow{status: "verified", asOf: d(2024), inactive: true})}, "update", false},
		{"無効の同じ組でも、新しい期の値なら書かない", []relRow{target(relRow{status: "verified", asOf: d(2026), inactive: true})}, "none", false},
		{"論理削除された行と生きている行があれば、生きている行を使う", []relRow{target(relRow{status: "legacy", deleted: true}), func() relRow { r := target(relRow{status: "legacy"}); r.id = 7; return r }()}, "update", false},
		{"上書きしないときは他の行も無効にしない", []relRow{target(relRow{status: "verified", asOf: d(2026)}), other(1, 2, "capital_affiliate", relRow{status: "legacy"})}, "none", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, mock := newRelationRepoTestDB(t)
			status, sourceType := "verified", "edinet"
			if want, st, ok := strings.Cut(tt.want, ":"); ok {
				// EDINET 以外（IR など）の未確認の値
				tt.want, status, sourceType = want, st, "press_release"
			}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(relationRow(tt.existing...))
			switch tt.want {
			case "insert":
				mock.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(1, 1))
			case "update":
				mock.ExpectExec("UPDATE `company_relations` SET .*`source_type`=\\?.*`verification_status`=\\?").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if tt.deactivate {
				mock.ExpectExec("UPDATE `company_relations` SET `is_active`=\\?").WithArgs(false, sqlmock.AnyArg(), 6).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			parent, child, ratio := uint(1), uint(2), 51.0
			rel := &models.CompanyRelation{
				ParentID: &parent, ChildID: &child, RelationType: "capital_subsidiary", Ratio: &ratio,
				SourceType: sourceType, SourceURL: "https://example.com/doc", SourceAsOf: d(2025), VerificationStatus: status, IsActive: true,
			}
			if err := repo.UpsertSourcedCapitalRelation(context.Background(), rel); err != nil {
				t.Fatalf("UpsertSourcedCapitalRelation failed: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("未充足の SQL 期待: %v", err)
			}
		})
	}
}

func TestUpsertSourcedCapitalRelation_RejectsInvalid(t *testing.T) {
	repo, _ := newRelationRepoTestDB(t)
	one := uint(1)
	for name, rel := range map[string]*models.CompanyRelation{
		"親が無い":    {ChildID: &one, RelationType: "capital_subsidiary"},
		"資本関係でない": {ParentID: &one, ChildID: &one, RelationType: "business_partner"},
	} {
		if err := repo.UpsertSourcedCapitalRelation(context.Background(), rel); err == nil {
			t.Errorf("%s: エラーにする", name)
		}
	}
}

// FY2024 関連会社30% → FY2025 子会社55% → FY2026 関連会社40% と変わったとき、最後は関連会社40%だけが有効になる。
// 無効の行（FY2025 に無効にした関連会社）を FY2026 で有効に戻し、子会社の行を無効にする（SOCAIAGENT-1001）。
func TestUpsertSourcedCapitalRelation_TypeChangesBackAndForth(t *testing.T) {
	fy := func(y int) *time.Time {
		v := time.Date(y, 3, 31, 0, 0, 0, 0, time.UTC)
		return &v
	}
	parent, child := uint(1), uint(2)
	write := func(typ string, ratio float64, y int) *models.CompanyRelation {
		return &models.CompanyRelation{ParentID: &parent, ChildID: &child, RelationType: typ, Ratio: ptrFloat(ratio),
			SourceType: "edinet", SourceAsOf: fy(y), VerificationStatus: "verified", IsActive: true}
	}
	repo, mock, written := newRelationRepoCaptureDB(t)

	// FY2024: 関連会社30%（行なし→作る）
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(relationRow())
	mock.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(5, 1))
	mock.ExpectCommit()
	if err := repo.UpsertSourcedCapitalRelation(context.Background(), write("capital_affiliate", 30, 2024)); err != nil {
		t.Fatal(err)
	}
	// FY2025: 子会社55%（作る）。関連会社（id 5）は無効にする
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(relationRow(
		relRow{id: 5, parent: 1, child: 2, typ: "capital_affiliate", status: "verified", sourceType: "edinet", ratio: 30.0, asOf: fy(2024)}))
	mock.ExpectExec("INSERT INTO `company_relations`").WillReturnResult(sqlmock.NewResult(6, 1))
	mock.ExpectExec("UPDATE `company_relations` SET `is_active`=\\?").WithArgs(false, sqlmock.AnyArg(), 5).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := repo.UpsertSourcedCapitalRelation(context.Background(), write("capital_subsidiary", 55, 2025)); err != nil {
		t.Fatal(err)
	}
	// FY2026: 関連会社40%。無効の関連会社（id 5）を有効に戻して書き、子会社（id 6）を無効にする
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(relationRow(
		relRow{id: 5, parent: 1, child: 2, typ: "capital_affiliate", status: "verified", sourceType: "edinet", ratio: 30.0, asOf: fy(2024), inactive: true},
		relRow{id: 6, parent: 1, child: 2, typ: "capital_subsidiary", status: "verified", sourceType: "edinet", ratio: 55.0, asOf: fy(2025)}))
	mock.ExpectExec("UPDATE `company_relations` SET .*`source_type`=\\?").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE `company_relations` SET `is_active`=\\?").WithArgs(false, sqlmock.AnyArg(), 6).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := repo.UpsertSourcedCapitalRelation(context.Background(), write("capital_affiliate", 40, 2026)); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
	last := (*written)[len(*written)-1]
	if last.ID != 5 || last.RelationType != "capital_affiliate" || last.Ratio == nil || *last.Ratio != 40 || !last.IsActive {
		t.Errorf("最後は関連会社40%%（id 5）を有効に戻して書く: id=%d type=%s ratio=%v active=%v", last.ID, last.RelationType, last.Ratio, last.IsActive)
	}
}

// FY2024→FY2025→FY2026 の後に、相手側の会社の古い有報（FY2025 の子会社55%）が来ても、子会社を有効に戻さない。
// 同じ2社に新しい期の有効な行（関連会社40%）があるので書かない（SOCAIAGENT-1001 の再テスト）。
func TestUpsertSourcedCapitalRelation_OlderReportAfterNewer(t *testing.T) {
	fy := func(y int) *time.Time {
		v := time.Date(y, 3, 31, 0, 0, 0, 0, time.UTC)
		return &v
	}
	repo, mock, written := newRelationRepoCaptureDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT .* FROM `company_relations`").WillReturnRows(relationRow(
		relRow{id: 5, parent: 1, child: 2, typ: "capital_affiliate", status: "verified", sourceType: "edinet", ratio: 40.0, asOf: fy(2026)},
		relRow{id: 6, parent: 1, child: 2, typ: "capital_subsidiary", status: "verified", sourceType: "edinet", ratio: 55.0, asOf: fy(2025), inactive: true}))
	mock.ExpectCommit()
	parent, child := uint(1), uint(2)
	if err := repo.UpsertSourcedCapitalRelation(context.Background(), &models.CompanyRelation{
		ParentID: &parent, ChildID: &child, RelationType: "capital_subsidiary", Ratio: ptrFloat(55),
		SourceType: "edinet", SourceAsOf: fy(2025), VerificationStatus: "verified", IsActive: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未充足の SQL 期待: %v", err)
	}
	if len(*written) != 0 {
		t.Errorf("古い期の値で書いた: %+v", *written)
	}
}
