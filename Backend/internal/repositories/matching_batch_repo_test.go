package repositories_test

import (
	"Backend/internal/models"
	"context"
	"errors"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"Backend/internal/repositories"
)

func TestGetWeightProfilesByCompanyIDs(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := repositories.NewCompanyRepository(db)

	mock.ExpectQuery("SELECT \\* FROM `company_weight_profiles` WHERE company_id IN \\(\\?,\\?\\) AND job_position_id IS NULL").
		WithArgs(1, 2).
		WillReturnRows(sqlmock.NewRows([]string{"id", "company_id", "technical_orientation"}).
			AddRow(10, 1, 80).
			AddRow(11, 2, 40))

	got, err := repo.GetWeightProfilesByCompanyIDs([]uint{1, 2})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[1] == nil || got[1].TechnicalOrientation != 80 {
		t.Fatalf("unexpected profiles: %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetWeightProfilesByCompanyIDs_Empty(t *testing.T) {
	repo := repositories.NewCompanyRepository(nil)
	got, err := repo.GetWeightProfilesByCompanyIDs(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty ids should return empty map, got %v err %v", got, err)
	}
}

// newMatchRepoMock は SQL を記録しつつ正規表現マッチする sqlmock を返す。
// 「UPDATE が件数分のクエリにならないこと」(#1166 の受け入れ条件) を実SQLで検証するため。
func newMatchRepoMock(t *testing.T) (*repositories.UserCompanyMatchRepository, sqlmock.Sqlmock, *[]string) {
	t.Helper()
	captured := &[]string{}
	matcher := sqlmock.QueryMatcherFunc(func(expectedSQL, actualSQL string) error {
		*captured = append(*captured, actualSQL)
		return sqlmock.QueryMatcherRegexp.Match(expectedSQL, actualSQL)
	})
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	return repositories.NewUserCompanyMatchRepository(db), mock, captured
}

// TestCreateOrUpdateBatch_SingleUpsert は作成と更新が1回の upsert にまとまることを検証する。
func TestCreateOrUpdateBatch_SingleUpsert(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_company_matches` .* ON DUPLICATE KEY UPDATE").
		WillReturnResult(sqlmock.NewResult(100, 3))
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`=\\?,`preference_checks`=\\?,`preference_tier`=\\? WHERE \\(user_id = \\? AND session_id = \\? AND preference_tier <> 0\\) AND company_id NOT IN").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	saved, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{
		{UserID: 1, SessionID: "s1", CompanyID: 1, MatchScore: 80},
		{UserID: 1, SessionID: "s1", CompanyID: 2, MatchScore: 90},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if saved != 2 {
		t.Fatalf("saved=%d want 2", saved)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	// upsert 1回 + 計算しなかった企業の古い段を戻す1回（どちらも件数分にならない）
	if len(*captured) != 2 {
		t.Fatalf("発行クエリ数=%d want 2: %v", len(*captured), *captured)
	}
	sql := (*captured)[0]
	if strings.Contains(sql, "UPDATE `user_company_matches` SET") {
		t.Errorf("件数分の UPDATE が残っている: %s", sql)
	}

	idx := strings.Index(sql, "ON DUPLICATE KEY UPDATE")
	if idx < 0 {
		t.Fatalf("upsert になっていない: %s", sql)
	}
	assignments := sql[idx:]

	// スコア・理由・更新時刻は再計算で上書きされる（このIssueの目的）
	for _, col := range []string{"match_score", "matched_axis_count", "fit_mismatch_axes", "job_matched", "preference_tier", "preference_checks", "preference_basis", "match_reason", "updated_at"} {
		if !strings.Contains(assignments, col) {
			t.Errorf("%s が衝突時の更新対象に含まれていない: %s", col, assignments)
		}
	}
	// 理由が消える再計算で版も消える。既存の版を残す式があると、
	// 存在しないAI理由を古い版が生成したことになる。
	if !strings.Contains(assignments, "`match_reason_prompt_version`=VALUES(`match_reason_prompt_version`)") {
		t.Errorf("版が理由と一緒に更新されない: %s", assignments)
	}
	if strings.Contains(assignments, "IF(VALUES(") {
		t.Errorf("空の版で既存の版を残す式が残っている: %s", assignments)
	}
	// 10カテゴリのスコア列や job_position_id が upsertAssignments から抜け落ちても
	// 上のアサートだけでは気づけないため、更新対象列の本数も固定する
	// (job_position_id + match_score + 10カテゴリ + matched_axis_count + fit_mismatch_axes
	//  + job_matched + preference_tier + preference_checks（SOCAIAGENT-850）+ preference_basis（SOCAIAGENT-977）
	//  + match_reason + match_reason_prompt_version + updated_at = 21)。
	if n := strings.Count(assignments, "=VALUES("); n != 21 {
		t.Errorf("衝突時の更新対象列=%d want 21: %s", n, assignments)
	}
	// ユーザー操作の結果と作成時刻は再計算で消さない
	for _, col := range []string{"is_viewed", "is_favorited", "is_applied", "created_at"} {
		if strings.Contains(assignments, col) {
			t.Errorf("%s が衝突時の更新対象に含まれている: %s", col, assignments)
		}
	}
}

// TestCreateOrUpdateBatch_SplitsIntoBatches は100件超でもクエリが件数分にならないことを検証する。
// CreateInBatches の100件刻みで分割されるため、250件なら3クエリに収まる。
func TestCreateOrUpdateBatch_SplitsIntoBatches(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectBegin()
	// 外側のトランザクションの中で CreateInBatches が分割するので、セーブポイントが入る
	mock.ExpectExec("SAVEPOINT").WillReturnResult(sqlmock.NewResult(0, 0))
	for range 3 {
		mock.ExpectExec("INSERT INTO `user_company_matches` .* ON DUPLICATE KEY UPDATE").
			WillReturnResult(sqlmock.NewResult(1, 100))
	}
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`=\\?,`preference_checks`=\\?,`preference_tier`=\\? WHERE \\(user_id = \\? AND session_id = \\? AND preference_tier <> 0\\) AND company_id NOT IN").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	matches := make([]*models.UserCompanyMatch, 0, 250)
	for i := range 250 {
		matches = append(matches, &models.UserCompanyMatch{
			UserID: 1, SessionID: "s1", CompanyID: uint(i + 1), MatchScore: float64(i),
		})
	}

	saved, err := repo.CreateOrUpdateBatch(1, "s1", matches)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if saved != 250 {
		t.Fatalf("saved=%d want 250", saved)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if len(*captured) != 5 {
		t.Fatalf("発行クエリ数=%d want 5（セーブポイント＋250件が100件刻みで分割される＋古い段を戻す1回）", len(*captured))
	}
}

// TestCreateOrUpdateBatch_PropagatesError は保存失敗が呼び出し元へ伝わることを検証する（#1166）。
func TestCreateOrUpdateBatch_PropagatesError(t *testing.T) {
	repo, mock, _ := newMatchRepoMock(t)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_company_matches`").
		WillReturnError(errors.New("deadlock"))
	mock.ExpectRollback()

	saved, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{
		{UserID: 1, SessionID: "s1", CompanyID: 1, MatchScore: 80},
	})
	if err == nil {
		t.Fatal("保存失敗がエラーとして返っていない")
	}
	if saved != 0 {
		t.Fatalf("saved=%d want 0", saved)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCreateOrUpdateBatch_SkipsOtherUserSession は先頭要素と user/session が違う行を無視する既存挙動を固定する。
func TestCreateOrUpdateBatch_SkipsOtherUserSession(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_company_matches`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`=\\?,`preference_checks`=\\?,`preference_tier`=\\? WHERE \\(user_id = \\? AND session_id = \\? AND preference_tier <> 0\\) AND company_id NOT IN").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	saved, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{
		{UserID: 1, SessionID: "s1", CompanyID: 1, MatchScore: 80},
		{UserID: 2, SessionID: "s1", CompanyID: 1, MatchScore: 80},
		nil,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if saved != 1 {
		t.Fatalf("saved=%d want 1", saved)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if len(*captured) != 2 {
		t.Fatalf("発行クエリ数=%d want 2: %v", len(*captured), *captured)
	}
}

// 計算し直さなかった企業（未検証で外した企業など）の古い段を残さない。段で並べない再計算でも上に残り続ける（SOCAIAGENT-850）。
// 判定に使った値（preference_basis）も一緒に空にする（SOCAIAGENT-977）。
// 閲覧・お気に入り・応募は触らない。対象はそのセッションで、今回保存した企業以外。
func TestCreateOrUpdateBatch_ResetsStalePreferenceTier(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_company_matches`").WillReturnResult(sqlmock.NewResult(1, 2))
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`=\\?,`preference_checks`=\\?,`preference_tier`=\\? WHERE \\(user_id = \\? AND session_id = \\? AND preference_tier <> 0\\) AND company_id NOT IN").
		WithArgs("", "", 0, 1, "s1", 1, 2).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if _, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{
		{UserID: 1, SessionID: "s1", CompanyID: 1},
		{UserID: 1, SessionID: "s1", CompanyID: 2},
	}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	reset := (*captured)[len(*captured)-1]
	for _, col := range []string{"is_viewed", "is_favorited", "is_applied", "updated_at"} {
		if strings.Contains(reset, col) {
			t.Errorf("%s を書き換えている: %s", col, reset)
		}
	}
}

// 計算対象の企業が0社（全社プロファイル無し・未検証）でも、そのセッションの古い段は戻す（SOCAIAGENT-850）。
func TestCreateOrUpdateBatch_EmptyStillResetsTiers(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`=\\?,`preference_checks`=\\?,`preference_tier`=\\? WHERE user_id = \\? AND session_id = \\? AND preference_tier <> 0$").
		WithArgs("", "", 0, 1, "s1").
		WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectCommit()

	saved, err := repo.CreateOrUpdateBatch(1, "s1", nil)
	if err != nil || saved != 0 {
		t.Fatalf("saved=%d err=%v want 0/nil", saved, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("%v: %v", err, *captured)
	}
}

// 段のリセットに失敗したら upsert も戻す（新しいスコアと古い段が混ざった状態を残さない）。
func TestCreateOrUpdateBatch_ResetFailureRollsBackUpsert(t *testing.T) {
	repo, mock, _ := newMatchRepoMock(t)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_company_matches`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`").WillReturnError(errors.New("lock wait timeout"))
	mock.ExpectRollback()

	saved, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{{UserID: 1, SessionID: "s1", CompanyID: 1}})
	if err == nil {
		t.Fatal("リセットの失敗がエラーとして返っていない")
	}
	if saved != 0 {
		t.Fatalf("saved=%d want 0（ロールバックしたので保存していない）", saved)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestFindTopMatchesByUserAndSession_ExcludesCompaniesWithoutProfile は
// プロファイルを失った企業のマッチ行が推薦に出ないことを SQL レベルで固定する（#1380）。
//
// CalculateMatching はプロファイルが無い企業をスキップするだけで、既存の
// user_company_matches は残る（CreateOrUpdateBatch は upsert なので削除しない）。
// この条件が落ちると、デフォルト重み（全軸50）時代に作られた行や
// プロファイル削除前に作られた行が、再計算後も推薦一覧・メールレポートに
// 古いスコアのまま出続ける。
func TestFindTopMatchesByUserAndSession_ExcludesCompaniesWithoutProfile(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectQuery("SELECT \\* FROM `user_company_matches`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	if _, err := repo.FindTopMatchesByUserAndSession(1, "s1", 10); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*captured) == 0 {
		t.Fatal("SQLが記録されていない")
	}
	sql := (*captured)[0]
	for _, want := range []string{
		"EXISTS",                          // プロファイルを持つ企業に限定
		"company_weight_profiles",         // 突き合わせ先
		"job_position_id IS NULL",         // 会社単位プロファイルのみ（求人単位を拾わない）
		"user_company_matches.company_id", // 相関先を取り違えると全件通過する
		"companies c",
		"data_status = 'published'",
		"is_active = true",
		"match_tie_key",
		"company_id ASC",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("発行SQLに %q が無い:\n%s", want, sql)
		}
	}
	// 行自体は消さない方針（is_favorited / is_applied を守る）
	if strings.Contains(sql, "DELETE") {
		t.Errorf("読み出し経路で行を削除している: %s", sql)
	}
}

func TestFindFavoritedByUser_PicksNewestSessionAndRequiresProfile(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectQuery("SELECT id FROM").
		WithArgs(uint(7), true).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	if _, err := repo.FindFavoritedByUser(context.Background(), 7); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*captured) == 0 {
		t.Fatal("SQLが記録されていない")
	}
	sql := (*captured)[0]
	for _, want := range []string{
		"ROW_NUMBER()",
		"PARTITION BY company_id",
		"ORDER BY created_at DESC, id DESC",
		"WHERE rn = 1",
		"user_id = ?",
		"is_favorited = ?",
		"company_weight_profiles",
		"job_position_id IS NULL",
		"companies c",
		"data_status = 'published'",
		"is_active = true",
		// 無修飾の company_id だと内側の cwp.company_id に解決され、対象企業と結びつかない
		"cwp.company_id = user_company_matches.company_id",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("発行SQLに %q が無い:\n%s", want, sql)
		}
	}
	if strings.Contains(sql, "updated_at") {
		t.Errorf("代表行を updated_at で選んでいる:\n%s", sql)
	}
	if strings.Contains(sql, "LIMIT") {
		t.Errorf("1社にまとめる前に件数で切っている:\n%s", sql)
	}
}

func TestFindFavoritedByUser_LoadsPickedRowsWithCompany(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectQuery("SELECT id FROM").
		WithArgs(uint(7), true).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(11).AddRow(22))
	mock.ExpectQuery("SELECT \\* FROM `user_company_matches` WHERE id IN").
		WithArgs(uint(11), uint(22)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "company_id", "match_score"}).
			AddRow(11, 7, 10, 80).
			AddRow(22, 7, 12, 70))
	mock.ExpectQuery("SELECT \\* FROM `companies`").
		WithArgs(uint(10), uint(12)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow(10, "北見工業").
			AddRow(12, "函館工業"))

	got, err := repo.FindFavoritedByUser(context.Background(), 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2（窓で選んだ id を1社1行で読む）", len(got))
	}
	byID := map[uint]string{}
	for _, match := range got {
		byID[match.ID] = match.Company.Name
	}
	if byID[11] != "北見工業" || byID[22] != "函館工業" {
		t.Fatalf("got %#v", byID)
	}
	if len(*captured) < 2 || !strings.Contains((*captured)[1], "id IN") {
		t.Fatalf("2本目が id の読み出しではない: %#v", *captured)
	}
}

func TestUnfavoriteCompany_ScopesUserAndCompany(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE `user_company_matches`").
		WithArgs(false, sqlmock.AnyArg(), uint(7), uint(3), true).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repo.UnfavoriteCompany(context.Background(), 7, 3); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if len(*captured) == 0 {
		t.Fatal("SQLが記録されていない")
	}
	sql := (*captured)[0]
	for _, want := range []string{"user_id", "company_id", "is_favorited"} {
		if !strings.Contains(sql, want) {
			t.Errorf("発行SQLに %q が無い:\n%s", want, sql)
		}
	}
}

// TestCreateOrUpdateBatch_OnlyWritesMatchRows は、企業を持つマッチを保存しても
// user_company_matches の行だけが書かれ、企業の行へは触れないことと、
// 呼び出し元のマッチの主キーを書き換えないことを検証する。
func TestCreateOrUpdateBatch_OnlyWritesMatchRows(t *testing.T) {
	repo, mock, _ := newMatchRepoMock(t)

	// 関連の書き込みが起きると、期待していない INSERT が増えて落ちる
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `user_company_matches` .* ON DUPLICATE KEY UPDATE").
		WillReturnResult(sqlmock.NewResult(100, 1))
	mock.ExpectExec("UPDATE `user_company_matches` SET `preference_basis`=\\?,`preference_checks`=\\?,`preference_tier`=\\? WHERE \\(user_id = \\? AND session_id = \\? AND preference_tier <> 0\\) AND company_id NOT IN").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	match := &models.UserCompanyMatch{
		ID: 55, UserID: 1, SessionID: "s1", CompanyID: 7, MatchScore: 80,
		Company: models.Company{ID: 7, Name: "テスト企業"},
	}
	if _, err := repo.CreateOrUpdateBatch(1, "s1", []*models.UserCompanyMatch{match}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if match.ID != 55 {
		t.Errorf("呼び出し元のマッチの主キーが書き換わった: %d", match.ID)
	}
}

func TestGetMatchStatistics_OneQuery(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)

	mock.ExpectQuery("SELECT").
		WithArgs(uint(7), "s1").
		WillReturnRows(sqlmock.NewRows([]string{
			"total_matches", "viewed_count", "favorited_count", "applied_count", "avg_match_score",
		}).AddRow(4, 3, 2, 1, 80.5))

	got, err := repo.GetMatchStatistics(7, "s1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if len(*captured) != 1 {
		t.Fatalf("クエリ数 = %d, want 1\n%#v", len(*captured), *captured)
	}
	sql := (*captured)[0]
	for _, want := range []string{"COUNT(*)", "is_viewed", "is_favorited", "is_applied", "AVG(match_score)", "user_id", "session_id"} {
		if !strings.Contains(sql, want) {
			t.Errorf("発行SQLに %q が無い:\n%s", want, sql)
		}
	}
	if got["total_matches"] != int64(4) || got["viewed_count"] != int64(3) || got["avg_match_score"] != 80.5 {
		t.Fatalf("got %#v", got)
	}
}

func TestGetMatchStatistics_ReturnsQueryError(t *testing.T) {
	repo, mock, _ := newMatchRepoMock(t)
	mock.ExpectQuery("SELECT").WillReturnError(errors.New("db down"))

	if _, err := repo.GetMatchStatistics(7, "s1"); err == nil {
		t.Fatal("DBエラーを握りつぶしている")
	}
}

// 推薦一覧以外（品質チェック・分析・メール）は、希望の段を入れない志向の近さの順で読む（SOCAIAGENT-850）。
// 推薦一覧（FindTopMatchesByUserAndSession）だけが段の順。
func TestFindTopMatchesByScore_IgnoresPreferenceTier(t *testing.T) {
	repo, mock, captured := newMatchRepoMock(t)
	mock.ExpectQuery("SELECT \\* FROM `user_company_matches`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `user_company_matches`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := repo.FindTopMatchesByScore(context.Background(), 1, "s1", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindTopMatchesByUserAndSession(1, "s1", 5); err != nil {
		t.Fatal(err)
	}
	if len(*captured) < 2 {
		t.Fatalf("SQLが記録されていない: %v", *captured)
	}
	if byScore := (*captured)[0]; strings.Contains(byScore, "preference_tier") || !strings.Contains(byScore, "ORDER BY match_score DESC") || !strings.Contains(byScore, "data_status = 'published'") {
		t.Errorf("段なしの並びでない:\n%s", byScore)
	}
	if !strings.Contains((*captured)[1], "ORDER BY preference_tier DESC") {
		t.Errorf("推薦一覧は段の順:\n%s", (*captured)[1])
	}
}
