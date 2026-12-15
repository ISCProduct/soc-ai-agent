package chat_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Backend/internal/controllers/mocks"
	"Backend/internal/controllers/testsupport"
	"Backend/internal/jobpref"
	"Backend/internal/models"

	"github.com/stretchr/testify/mock"
)

var calculatedAt = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

type preferenceBody struct {
	Recommendations []struct {
		PreferenceTier   int `json:"preference_tier"`
		PreferenceChecks []struct {
			Status string `json:"status"`
			Text   string `json:"text"`
		} `json:"preference_checks"`
	} `json:"recommendations"`
	Preference *struct {
		Job         string   `json:"job"`
		Prefectures []string `json:"prefectures"`
	} `json:"preference"`
}

func getPreferenceRecs(t *testing.T, pref *jobpref.Preference) preferenceBody {
	t.Helper()
	return getPreferenceRecsWith(t, pref, func(*models.UserCompanyMatch) {})
}

func getPreferenceRecsWith(t *testing.T, pref *jobpref.Preference, edit func(*models.UserCompanyMatch)) preferenceBody {
	t.Helper()
	matches := []*models.UserCompanyMatch{{
		ID: 11, UserID: 1, SessionID: "s1", CompanyID: 7, MatchScore: 70,
		Company:        models.Company{ID: 7, Name: "株式会社テスト", Location: "大阪府大阪市"},
		PreferenceTier: int(jobpref.TierUnmet), PreferenceChecks: "location=unmet",
		// 職種を選ばず、本社所在地が大阪府のときに判定した（SOCAIAGENT-977）
		PreferenceBasis: "job=0,location=大阪府",
		UpdatedAt:       calculatedAt,
	}}
	edit(matches[0])
	chatSvc := &mocks.ChatServiceMock{}
	chatSvc.On("GetUserScores", uint(1), "s1").Return([]models.UserWeightScore{}, nil)
	matchSvc := &mocks.MatchingServiceMock{Preference: pref}
	matchSvc.On("GetTopMatches", mock.Anything, uint(1), "s1", 10).Return(matches, nil)

	req := testsupport.WithUserID(httptest.NewRequest(http.MethodGet, "/api/chat/recommendations?session_id=s1", nil), 1)
	rec := httptest.NewRecorder()
	testsupport.AssertStatus(t, newChatController(chatSvc, matchSvc, nil, nil, nil).GetRecommendations, testsupport.NewCtx(req, rec), http.StatusOK)
	var body preferenceBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// 希望で並べたときは、段・「希望に合う理由」・本人の希望の要約を返す（SOCAIAGENT-850）。
func TestGetRecommendations_PreferenceChecks(t *testing.T) {
	body := getPreferenceRecs(t, &jobpref.Preference{JobName: "Webエンジニア", Prefectures: []string{"東京都"}, UpdatedAt: calculatedAt.Add(-time.Minute)})
	if body.Preference == nil || body.Preference.Prefectures[0] != "東京都" {
		t.Fatalf("希望の要約が無い: %+v", body.Preference)
	}
	r := body.Recommendations[0]
	if r.PreferenceTier != 1 || len(r.PreferenceChecks) != 1 || r.PreferenceChecks[0].Text != "本社所在地: 大阪府（希望の勤務地は東京都）" {
		t.Fatalf("%+v", r)
	}
}

// 希望で並べない（こだわらない・切り戻し中）ときは、保存済みの段があっても理由を出さない。
func TestGetRecommendations_NoPreference(t *testing.T) {
	body := getPreferenceRecs(t, nil)
	if body.Preference != nil || body.Recommendations[0].PreferenceChecks != nil {
		t.Fatalf("希望の表示は出さない: %+v", body)
	}
}

// 推薦を計算したあとに希望が変わったら、保存済みの判定は古い希望のもの。新しい希望の文言を付けない。
func TestGetRecommendations_StalePreferenceIsNotShown(t *testing.T) {
	body := getPreferenceRecs(t, &jobpref.Preference{Prefectures: []string{"大阪府"}, UpdatedAt: calculatedAt.Add(time.Minute)})
	if body.Preference != nil || body.Recommendations[0].PreferenceChecks != nil {
		t.Fatalf("計算より新しい希望は表示に使わない: %+v", body)
	}
}

// 判定のあとに職種だけ変わったら、保存済みの判定は古い職種のもの。段・理由・希望の要約を付けない（SOCAIAGENT-977）。
// PreferenceIsCurrent をモックで迂回せず、本番と同じ経路で確かめる。
func TestGetRecommendations_JobChangedIsNotShown(t *testing.T) {
	body := getPreferenceRecs(t, &jobpref.Preference{JobCategoryID: 5, JobName: "データサイエンティスト", Prefectures: []string{"東京都"}, UpdatedAt: calculatedAt.Add(-time.Minute)})
	r := body.Recommendations[0]
	if body.Preference != nil || r.PreferenceTier != 0 || r.PreferenceChecks != nil {
		t.Fatalf("古い職種での判定を出した: %+v", body)
	}
}

// 本社所在地が判定のあとに変わっても、理由文は判定時の所在地（SOCAIAGENT-977）。
func TestGetRecommendations_ReasonUsesJudgedLocation(t *testing.T) {
	// 判定時は大阪府（条件外）。その後、管理者が本社所在地を東京都に変えた。
	body := getPreferenceRecsWith(t, &jobpref.Preference{Prefectures: []string{"東京都"}, UpdatedAt: calculatedAt.Add(-time.Minute)}, func(m *models.UserCompanyMatch) {
		m.Company.Location = "東京都千代田区"
	})
	r := body.Recommendations[0]
	if len(r.PreferenceChecks) != 1 || r.PreferenceChecks[0].Text != "本社所在地: 大阪府（希望の勤務地は東京都）" {
		t.Fatalf("判定時の所在地で書いていない: %+v", r)
	}
}
