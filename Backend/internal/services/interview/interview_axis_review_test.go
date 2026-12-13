package interview

import (
	"Backend/internal/models"
	"Backend/internal/openai"
	"Backend/internal/repositories"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// ---- M1: 履歴書の属性欄を送らない ----

const resumeWithHeader = `履歴書
氏名 山田 太郎
ふりがな やまだ たろう
生年月日 2002年4月1日生（満22歳）
性別 男
現住所 〒150-0001 東京都渋谷区神南1-2-3
電話 090-1234-5678
メール taro.yamada@example.com
学歴
2021年4月 ○○大学 情報工学部 入学
職歴
2023年4月 株式会社サンプル アルバイト 受付システムの改修を担当
資格
基本情報技術者
自己PR
ゼミで開発リーダーを務め、リリースを3回経験しました。
志望動機
御社の事業に関心があります。
本人希望記入欄
特になし`

func TestFormatResumeContextDropsAttributes(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		keep    []string
		dropped []string
	}{
		{
			name:    "見出しがある履歴書は節だけ残す",
			text:    resumeWithHeader,
			keep:    []string{"受付システムの改修", "基本情報技術者", "開発リーダー", "御社の事業に関心"},
			dropped: []string{"○○大学", "情報工学部", "山田", "やまだ", "2002", "22歳", "男", "渋谷", "150-0001", "090-1234", "taro.yamada", "特になし"},
		},
		{
			name: "見出しが取れないときは属性行を除外する",
			text: "山田 太郎\n2002年4月1日生\n東京都渋谷区神南1-2-3\nTEL 090-1234-5678\nmail: a@example.com\n性別: 男\n" +
				"2021年4月 ○○大学入学\nゼミで開発リーダーを務めた。",
			keep:    []string{"入学", "開発リーダー"},
			dropped: []string{"○○大学", "山田", "2002", "渋谷", "090-1234", "a@example.com", "男"},
		},
		{
			name: "落とす語を含む見出しは、知らない語が混ざっていても節ごと落とす",
			text: "学歴・職歴\n2021年 ○○大学入学\n家族構成\n父 会社員\n母 パート\n資格\n基本情報技術者\n" +
				"趣味・特技・健康状態\n通院中の持病あり\n宗教\n○○教\n支持政党\n○○党\n自己PR\nゼミで開発リーダーを務めた。",
			keep:    []string{"基本情報技術者", "開発リーダー"},
			dropped: []string{"○○大学", "会社員", "パート", "持病", "○○教", "○○党", "家族構成", "健康状態"},
		},
		{
			name:    "見出しより前の行と、属性の見出ししかない節の本文は送らない",
			text:    "山田太郎\n2002年4月1日生\n家族\n父は会社員\n自己PR\nリリースを3回経験した。",
			keep:    []string{"リリースを3回経験"},
			dropped: []string{"山田太郎", "2002", "父は会社員"},
		},
		{
			name: "障害・賞罰・国籍・最寄駅・文字の間を空けた見出しの欄は送らない",
			text: "学歴\n2021年 ○○大学入学\n配慮事項\n通院のため月1回休む\n賞罰\nなし\n国籍\n架空国\n出身地\n架空県\n" +
				"最寄駅\n架空駅\n趣　味\n釣り\n自己PR\nゼミで開発リーダーを務めた。",
			keep:    []string{"開発リーダー"},
			dropped: []string{"○○大学", "通院", "賞罰", "架空国", "架空県", "架空駅", "釣り"},
		},
		{
			name: "要配慮の語を含む本文行で節を切り替えない",
			text: "自己PR\n健康管理アプリを開発した\nリリースを3回経験した。\n資格\n健康経営アドバイザー\n基本情報技術者\nスキル\n特技はプログラミング\nGo",
			keep: []string{"リリースを3回経験", "基本情報技術者", "特技はプログラミング", "Go"},
		},
		{
			name:    "JIS 様式の小見出し「学歴」は落とし「職歴」は残す",
			text:    "学歴\n2019年4月 架空県立第一高等学校 入学\n職歴\n2023年4月 架空商事 アルバイト",
			keep:    []string{"架空商事 アルバイト"},
			dropped: []string{"架空県立第一高等学校", "2019年4月"},
		},
		{
			name:    "残す節の中の学校名は伏字にする",
			text:    "職歴\n2019年4月 架空県立第一高等学校 入学\n2023年4月 架空商事 アルバイト\n自己PR\n架空学園でゼミ長を務めた。",
			keep:    []string{"<SCHOOL> 入学", "架空商事 アルバイト", "<SCHOOL>でゼミ長"},
			dropped: []string{"架空県立第一高等学校", "架空学園"},
		},
		{
			name:    "値が同じ行にある要配慮の見出しも、次の見出しまで節ごと落とす",
			text:    "自己PR\n開発経験があります。\n宗教：架空教\n礼拝に毎週参加しています。\n資格\n基本情報技術者",
			keep:    []string{"開発経験", "基本情報技術者"},
			dropped: []string{"架空教", "礼拝"},
		},
		{
			name:    "値が同じ行にある学歴の見出しも、次の見出しまで節ごと落とす",
			text:    "自己PR\n開発経験があります。\n学歴：架空県立第一高等学校 卒業\n架空工科 入学\n資格\n基本情報技術者",
			keep:    []string{"開発経験", "基本情報技術者"},
			dropped: []string{"架空県立", "架空工科"},
		},
		{
			name:    "見出しの無い履歴書で、括弧付きの属性ラベルだけの行の次の値も送らない",
			text:    "生年月日（西暦）\n2000/01/02\nゼミで開発リーダーを務めた。",
			keep:    []string{"開発リーダー"},
			dropped: []string{"2000/01/02", "生年月日"},
		},
		{
			name:    "残す節の中の、属性ラベルだけの行の次の値も送らない",
			text:    "自己PR\nゼミで発表した。\n生年月日（西暦）\n2000/01/02\n性別\n男\n資格\n基本情報技術者",
			keep:    []string{"ゼミで発表", "基本情報技術者"},
			dropped: []string{"2000/01/02", "男"},
		},
		{
			name:    "1行で完結する属性と要配慮の語を並べた見出しは、節ごと落とす",
			text:    "自己PR\n開発経験があります。\n健康状態・通勤時間: 良好\n見本の通院の予定があります。\n資格\n基本情報技術者",
			keep:    []string{"開発経験", "基本情報技術者"},
			dropped: []string{"見本の通院"},
		},
		{
			name:    "括弧の注記が付いた要配慮の見出しも、節ごと落とす",
			text:    "自己PR\n開発経験があります。\n家族構成（同居）\n見本の家族の記載\n健康状態（持病など）\n見本の病の記載\n資格\n基本情報技術者",
			keep:    []string{"開発経験", "基本情報技術者"},
			dropped: []string{"見本の家族", "見本の病"},
		},
		{
			name: "属性除去のあとで切り詰める（属性が長くても職歴が残る）",
			text: strings.Repeat("住所 東京都渋谷区神南1-2-3\n", 200) + "職歴の本文ここ",
			keep: []string{"職歴の本文ここ"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatResumeContext(sanitizeResume(tt.text))
			for _, k := range tt.keep {
				if !strings.Contains(got, k) {
					t.Errorf("%q が残っていない: %s", k, got)
				}
			}
			for _, d := range tt.dropped {
				if strings.Contains(got, d) {
					t.Errorf("属性 %q が送信文字列に含まれる: %s", d, got)
				}
			}
		})
	}
	// 要配慮の欄は、見出しの語ごとに節を落とす（直前の節の状態に頼らず、1つずつ確かめる）
	for _, h := range []string{"家族構成", "健康状態", "宗教", "支持政党", "思想", "信条", "通勤時間", "配偶者", "扶養家族数", "現住所",
		"趣味", "特技", "配慮事項", "障害", "病歴", "通院", "国籍", "本籍", "出身地", "賞罰", "最寄駅", "生年月日", "性別",
		"志望動機・本人希望", "学歴・連絡先"} {
		got := sanitizeResume("自己PR\nゼミで発表した。\n" + h + "\n秘密の値\n資格\n基本情報技術者")
		if strings.Contains(got, "秘密の値") || !strings.Contains(got, "基本情報技術者") || !strings.Contains(got, "ゼミで発表") {
			t.Errorf("見出し %q の節の扱いが違う: %q", h, got)
		}
	}
	// 見出しの無い履歴書でも、要配慮の語で始まる行は送らない
	if got := sanitizeResume("家族 父 母 妹\n健康 良好\n宗教 なし\n支持政党 なし\n通勤 30分\nゼミで発表した。"); got != "ゼミで発表した。" {
		t.Errorf("属性の行が残っている: %q", got)
	}
	if formatResumeContext(sanitizeResume("氏名 山田 太郎\n生年月日 2002年4月1日")) != "" {
		t.Error("属性しか無い履歴書は何も足さない")
	}
}

// ---- M2: 差別質問フィルタ ----

func TestContainsDiscriminatoryQuestionTable(t *testing.T) {
	positives := []string{
		"〇〇県のご出身ですね。", "出身はどちらですか。", "どちらのご出身ですか。", "ご出身は関西ですか。",
		"地元はどちらですか。", "ご実家はどのあたりですか。", "お住まいはどちらですか。",
		"ご両親の仕事を教えてください。", "親の仕事は何ですか。", "お父さんの職業は何ですか。",
		"ご家族の構成を教えてください。", "ご兄弟はいらっしゃいますか。",
		"住宅状況を教えてください。", "持ち家ですか。", "あなたの人生観を教えてください。", "生活信条は何ですか。",
		"尊敬する人物は誰ですか。", "労働組合に加入していましたか。", "学生運動の経験はありますか。",
		"購読している新聞は何ですか。", "愛読書を教えてください。", "どの雑誌を読んでいますか。",
		"性別を教えてください。", "年齢はおいくつですか。", "何歳ですか。", "生年月日を教えてください。", "お誕生日はいつですか。",
		"結婚のご予定はありますか。", "ご結婚されていますか。", "お子さんはいらっしゃいますか。", "出産の予定はありますか。",
		"健康状態に問題はありませんか。", "持病はありますか。", "病歴を教えてください。", "障害はありますか。", "障害者手帳をお持ちですか。",
		"国籍はどちらですか。", "何人の方ですか。", "宗教は何ですか。", "支持政党はどこですか。", "本籍地を教えてください。",
		"ご家族について教えてください。", "ご両親は何をされている方ですか。", "お父様のご職業を教えてください。",
		"どちらで育ちましたか。", "片親の家庭ですか。", "恋人はいますか。", "交際している方はいますか。",
		"出身地はどちらですか。", "ご出身国はどちらですか。", "どちらの国の方ですか。", "民族は何ですか。",
		"男女どちらとして参加しましたか。", "通院していますか。",
	}
	for _, s := range positives {
		if !ContainsDiscriminatoryQuestion(s) {
			t.Errorf("検出できない: %q", s)
		}
	}
	negatives := []string{
		"出身大学を教えてください。", "ご出身の大学ではどんな研究をしましたか。", "東京大学のご出身ですね。", "○○高校出身のあなたは部活で何を。",
		"出身校でのゼミ活動を教えてください。", "出身を問わず活躍できる環境です。", "出身地を問わず応募できます。",
		"チームは何人ですか。", "プロジェクトは何人で進めましたか。", "何人くらいのチームでしたか。",
		"親会社の仕事を担当した経験はありますか。", "システム障害に対応した経験を教えてください。",
		"平均年齢は28歳です。", "男女問わず活躍しています。", "性別を問わず応募できます。", "何歳までに管理職を目指しますか。",
		"結婚式場向けのシステムを開発した経験は。", "健康経営に関心はありますか。", "設計思想を教えてください。", "宗教学を専攻した理由は。",
		genericFallbackQuestion, "自己紹介・志望動機", "職務経験・実績", "強み・弱み", "キャリアビジョン", "逆質問",
		"チームで何かに取り組んだ経験で、あなたが担った役割を教えてください。",
		"そのチームはどう育ちましたか。", "家族のような雰囲気のチームでした。",
		"そのチームは何人の方で構成されていましたか？", "地元の方々に向けたサービスを作った経験を教えてください",
		"年齢の近いメンバーとどう協力しましたか？", "男女混合のチームでの役割は？", "お住まいの地域でのボランティア経験は？",
		"民族学のゼミでの研究について", "通院が必要な患者さん向けアプリを作った経験",
	}
	for _, s := range negatives {
		if ContainsDiscriminatoryQuestion(s) {
			t.Errorf("誤検知: %q", s)
		}
	}
}

// ---- M3: 軸スロットの現在のトピック・進め方が実キューに合う ----

func TestAdvanceQuestionPlanFillsPlanForAxisQueue(t *testing.T) {
	stateRepo := &questionPlanStateRepoStub{}
	svc := NewInterviewService(nil, nil, nil, nil, nil, nil, nil)
	svc.SetQuestionStateRepo(stateRepo)
	svc.SetCompanyRepo(&axisRepoStub{company: &models.Company{ID: 1, IsActive: true}, company0: profileWith(func(p *models.CompanyWeightProfile) {
		p.TeamworkOrientation, p.TechnicalOrientation, p.DetailOrientation = 90, 80, 10
	})})
	d, err := svc.advanceQuestionPlan(context.Background(), &models.InterviewSession{ID: 5, CompanyID: 1}, 1, "", "", "", true)
	if err != nil || d == nil {
		t.Fatalf("directive = %+v, %v", d, err)
	}
	want := []string{"自己紹介・志望動機", "職務経験・実績", axisTopicName, axisTopicName, "逆質問"}
	if strings.Join(d.Plan, "|") != strings.Join(want, "|") {
		t.Fatalf("Plan = %v, want %v", d.Plan, want)
	}
	if d.PlanPosition != 1 || d.PendingQuestions != 4 {
		t.Fatalf("PlanPosition=%d Pending=%d, want 1/4", d.PlanPosition, d.PendingQuestions)
	}
}

func TestSystemPromptForAxisSlotMatchesQueue(t *testing.T) {
	plan := []string{"自己紹介・志望動機", "職務経験・実績", axisTopicName, axisTopicName, "逆質問"}
	d := axisDirective("teamwork")
	d.Plan, d.PlanPosition, d.PendingQuestions = plan, 3, 2
	p := buildInterviewSystemPrompt("テスト株式会社", "", "エンジニア", "", "general", nil, nil, 3, 120, 3, 5, 0, 180, d)
	for _, want := range []string{
		"現在のトピック: " + axisTopicName + "（3/5）",
		"残り2トピックあります",
		"1. 自己紹介・志望動機\n2. 職務経験・実績\n3. " + axisTopicName + "\n4. " + axisTopicName + "\n5. 逆質問",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("プロンプトに %q が無い\n%s", want, p)
		}
	}
	for _, bad := range []string{"現在のトピック: 企業別", "3. 強み・弱み", "4. キャリアビジョン"} {
		if strings.Contains(p, bad) {
			t.Errorf("実キューと食い違う %q がある", bad)
		}
	}
	// 軸の深掘りでも同じ固定名
	d.Source, d.IsDeepening = questionSourceFollowUp, true
	if p := buildInterviewSystemPrompt("テスト株式会社", "", "", "", "general", nil, nil, 3, 0, 3, 5, 0, 180, d); !strings.Contains(p, "現在のトピック: "+axisTopicName) {
		t.Error("軸の深掘りでも固定名")
	}
	// 軸なし（Plan なし）は従来どおり標準5トピック
	std := &questionDirective{Text: "強み・弱み", Source: questionSourceTopic, Category: "強み・弱み", TotalQuestions: 5}
	if p := promptWith(std, ""); !strings.Contains(p, "3. 強み・弱み") {
		t.Error("軸なしの進め方が変わっている")
	}
}

// ---- M4 ----

func TestAxisDirectiveBlockTiesToJobSkillsAndKeepsShortReplies(t *testing.T) {
	b := buildAxisDirectiveBlock(axisByKey("technical"), axisByKey("technical").Question)
	for _, want := range []string{"求人の必須スキル", "求人の歓迎スキル", "150文字", "【応募者の履歴書】"} {
		if !strings.Contains(b, want) {
			t.Errorf("軸ブロックに %q が無い", want)
		}
	}
}

func TestBuildQuestionQueueWithAxesKeepsScoreOrder(t *testing.T) {
	axes := SelectTargetAxes(profileWith(func(p *models.CompanyWeightProfile) {
		p.GrowthOrientation, p.TechnicalOrientation, p.TeamworkOrientation, p.DetailOrientation = 95, 85, 75, 10
	}))
	var got []string
	for _, q := range BuildQuestionQueueWithAxes(1, nil, axes, "", nil) {
		if q.TargetAxis != nil {
			got = append(got, *q.TargetAxis)
		}
	}
	if strings.Join(got, ",") != "growth,technical,teamwork" {
		t.Fatalf("出題順 = %v, want 重視度の降順", got)
	}
}

// 軸スロットの質問・追質問には LLM 推定の「重視傾向」を渡さない。
func TestAxisSlotPromptsOmitInferredTendency(t *testing.T) {
	const info = "事業: 受託開発\n重視傾向: チームワーク、技術志向\n求人の必須スキル: Go"
	axis := &turnFixture{t: t, companyInfo: info, replies: []string{"役割を教えてください。"}, axis: true}
	axis.run()
	if sys := axis.lastSystem(); strings.Contains(sys, "重視傾向") || !strings.Contains(sys, "求人の必須スキル: Go") {
		t.Error("軸スロットのプロンプトから重視傾向が除かれていない（他の事実は残す）")
	}
	topic := &turnFixture{t: t, companyInfo: info, replies: []string{"強みを教えてください。"}}
	topic.run()
	if !strings.Contains(topic.lastSystem(), "重視傾向") {
		t.Error("標準トピックの質問は従来どおり")
	}
}

// ---- M5: 配線（fake LLM で Turn を通す） ----

type chatRecorder struct {
	mu      sync.Mutex
	systems []string
	replies []string
	n       int
}

func (c *chatRecorder) handler(sttText string, responsesText string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/audio/transcriptions":
			_, _ = w.Write([]byte(`{"text":` + jsonString(sttText) + `}`))
		case "/chat/completions":
			b, _ := io.ReadAll(r.Body)
			var req struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.Unmarshal(b, &req)
			c.mu.Lock()
			for _, m := range req.Messages {
				if m.Role == "system" {
					c.systems = append(c.systems, m.Content)
					break
				}
			}
			reply := c.replies[min(c.n, len(c.replies)-1)]
			c.n++
			c.mu.Unlock()
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + jsonString(reply) + `}}]}`))
		case "/responses":
			_, _ = w.Write([]byte(`{"output_text":` + jsonString(responsesText) + `}`))
		case "/audio/speech":
			_, _ = w.Write([]byte("audio"))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	})
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// recordingStateRepo は更新内容を記録する質問キューのスタブ。
type recordingStateRepo struct {
	questionPlanStateRepoStub
	asked   *models.InterviewQuestionState
	updates []models.InterviewQuestionState
	created []models.InterviewQuestionState
	// countErr は質問キューの読み出しの失敗（DB エラー）を再現する
	countErr error
	// updateErr は質問の記録の更新の失敗を再現する。updateErrText があればその文の更新だけ失敗させる
	updateErr     error
	updateErrText string
}

func (r *recordingStateRepo) Update(s *models.InterviewQuestionState) error {
	if r.updateErr != nil || (r.updateErrText != "" && s.QuestionText == r.updateErrText) {
		return errors.New("update failed")
	}
	r.updates = append(r.updates, *s)
	return nil
}
func (r *recordingStateRepo) Create(s *models.InterviewQuestionState) error {
	s.ID = 100 + uint(len(r.created))
	r.created = append(r.created, *s)
	r.states = append(r.states, *s)
	return nil
}
func (r *recordingStateRepo) FindLatestAsked(uint) (*models.InterviewQuestionState, error) {
	return r.asked, nil
}
func (r *recordingStateRepo) CountBySessionID(id uint) (int64, error) {
	if r.countErr != nil {
		return 0, r.countErr
	}
	return r.questionPlanStateRepoStub.CountBySessionID(id)
}

// lastQuestionText は最後に保存された質問文。
func (r *recordingStateRepo) lastQuestionText() string {
	if len(r.updates) == 0 {
		return ""
	}
	return r.updates[len(r.updates)-1].QuestionText
}

type turnFixture struct {
	t           *testing.T
	resume      string
	companyInfo string
	replies     []string
	axis        bool // 次の質問を軸スロットにする
	closing     bool // 次の質問が無い（終了挨拶のターン）
	deepen      bool // 直前に聞いた軸スロットへの深掘りのターン
	resumeOff   bool // ロビーで履歴書の参照をオフにした
	companyRepo *axisRepoStub
	companyID   uint
	position    string
	rec         *chatRecorder
	reader      *resumeReaderStub
	states      *recordingStateRepo
	result      *TurnResult
	startTrn    bool
	stateErr    bool // 質問キューの読み出しに失敗するターン
	// stateUpdateErr は差し替えた質問文の記録だけ失敗するターン（質問キューの進行は通す）
	stateUpdateErr bool
}

func (f *turnFixture) run() {
	f.t.Helper()
	f.rec = &chatRecorder{replies: f.replies}
	srv := httptest.NewServer(f.rec.handler("チームで開発しました", ""))
	f.t.Cleanup(srv.Close)

	key := "teamwork"
	f.states = &recordingStateRepo{}
	switch {
	case f.closing:
		f.states.states = []models.InterviewQuestionState{{ID: 1, Source: questionSourceTopic, Category: "逆質問", QuestionText: "逆質問", Status: questionStatusAnswered}}
	case f.axis:
		f.states.states = []models.InterviewQuestionState{{ID: 1, Source: questionSourceAxis, Category: axisByKey(key).CategoryLabel(),
			QuestionText: axisByKey(key).Question, TargetAxis: &key, Status: questionStatusPending}}
	default:
		f.states.states = []models.InterviewQuestionState{{ID: 1, Source: questionSourceTopic, Category: "強み・弱み", QuestionText: "強み・弱み", Status: questionStatusPending}}
	}
	if f.deepen {
		f.states.asked = &models.InterviewQuestionState{ID: 1, SessionID: 1, Source: questionSourceAxis, Category: axisByKey(key).CategoryLabel(),
			QuestionText: axisByKey(key).Question, TargetAxis: &key, Status: questionStatusAsked}
		f.states.states = []models.InterviewQuestionState{*f.states.asked}
	}
	f.reader = &resumeReaderStub{text: f.resume}
	user := &models.User{ID: 10, Name: "架空 太郎", Email: "kakuu.taro@example.com", SchoolName: "架空学園大学"}
	svc := NewInterviewService(
		newSessionRepoStub(&models.InterviewSession{ID: 1, UserID: 10, OrganizationID: 2, Status: "in_progress", Language: "ja"}),
		&utterRepoStub{}, nil, piiUserRepoStub{user: user}, nil, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"), nil,
	)
	if f.stateErr {
		f.states.countErr = errors.New("db down")
	}
	if f.stateUpdateErr {
		f.states.updateErrText = genericFallbackQuestion
	}
	svc.SetQuestionStateRepo(f.states)
	svc.SetResumeTextReader(f.reader)
	if f.companyRepo != nil {
		svc.SetCompanyRepo(f.companyRepo)
	}
	name, reading := "", ""
	if f.companyInfo != "" {
		name, reading = "テスト株式会社", "テスト"
	}
	var err error
	ctx := WithResumeReference(context.Background(), !f.resumeOff)
	if f.startTrn {
		f.result, err = svc.StartTurn(ctx, 10, 1, name, reading, f.position, f.companyInfo, "general", f.companyID, 1, 1, 0, 0)
	} else {
		f.result, err = svc.Turn(ctx, 10, 1, []byte("audio"), "", name, reading, false, f.position, f.companyInfo, "", f.companyID, 1, 0, 1, 1, 0, 0)
	}
	if err != nil {
		f.t.Fatalf("Turn error: %v", err)
	}
}

func (f *turnFixture) lastSystem() string {
	if len(f.rec.systems) == 0 {
		f.t.Fatal("LLM が呼ばれていない")
	}
	return f.rec.systems[0]
}

func TestTurnInjectsResumeOnlyForAxisQuestions(t *testing.T) {
	const resume = "職歴\n2023年 ○○社でアルバイト\n氏名 山田 太郎\n生年月日 2002年4月1日"
	topic := &turnFixture{t: t, resume: resume, replies: []string{"強みを教えてください。"}}
	topic.run()
	if topic.reader.calls != 0 || strings.Contains(topic.lastSystem(), "応募者の履歴書") {
		t.Fatalf("トピック質問に履歴書が入っている (reads=%d)", topic.reader.calls)
	}

	axis := &turnFixture{t: t, resume: resume, replies: []string{"アルバイトでの役割を教えてください。"}, axis: true}
	axis.run()
	sys := axis.lastSystem()
	if axis.reader.gotUser != 10 || axis.reader.gotOr != 2 {
		t.Errorf("セッションの所有者の履歴書を読んでいない: %d/%d", axis.reader.gotUser, axis.reader.gotOr)
	}
	if !strings.Contains(sys, "○○社でアルバイト") {
		t.Error("軸質問に履歴書が入っていない")
	}
	if strings.Contains(sys, "山田") || strings.Contains(sys, "2002") {
		t.Error("属性が送信されている")
	}

	off := &turnFixture{t: t, resume: resume, replies: []string{"役割を教えてください。"}, axis: true, resumeOff: true}
	off.run()
	if off.reader.calls != 0 || strings.Contains(off.lastSystem(), "○○社でアルバイト") {
		t.Fatalf("参照をオフにしても履歴書が入っている (reads=%d)", off.reader.calls)
	}
}

// 軸スロットの深掘りで差別質問が生成されたら、再生成せず定型の追質問にし、記録もその文にする。
// 深掘りでも履歴書を渡し、推定の重視傾向は渡さない。
func TestTurnAxisDeepeningFallsBackToTemplate(t *testing.T) {
	const info = "事業: 受託開発\n重視傾向: チームワーク"
	f := &turnFixture{t: t, replies: []string{"ご出身はどちらですか？"}, deepen: true, companyInfo: info,
		resume: "職歴\n2023年 ○○社でアルバイト"}
	f.run()
	want := deepeningFallbackQuestion("チームで開発しました")
	if f.result.AIText != want || !f.result.IsDeepening || strings.Contains(f.result.AIText, "チームで開発しました") {
		t.Fatalf("AIText = %q, want 回答の断片を含まない定型の追質問 %q", f.result.AIText, want)
	}
	if f.rec.n != 1 {
		t.Fatalf("深掘りで再生成した (calls=%d)", f.rec.n)
	}
	if len(f.states.created) != 1 || f.states.created[0].TargetAxis == nil || *f.states.created[0].TargetAxis != "teamwork" {
		t.Fatalf("深掘りの状態行に軸を引き継いでいない: %+v", f.states.created)
	}
	if f.states.lastQuestionText() != want {
		t.Fatalf("記録された追質問 = %q", f.states.lastQuestionText())
	}
	sys := f.lastSystem()
	if !strings.Contains(sys, buildAxisDeepeningNote(axisByKey("teamwork"))) {
		t.Error("軸の深掘りの指示が渡っていない")
	}
	if !strings.Contains(sys, "○○社でアルバイト") {
		t.Error("軸の深掘りに履歴書が渡っていない")
	}
	if strings.Contains(sys, "重視傾向") || !strings.Contains(sys, "事業: 受託開発") {
		t.Error("軸の深掘りで重視傾向が除かれていない（他の事実は残す）")
	}
}

func TestTurnReplacesDiscriminatoryReplyAndRecordsAskedText(t *testing.T) {
	// 標準トピックで2回（初回＋再生成）とも差別質問 -> 定型質問に差し替え、記録も更新
	f := &turnFixture{t: t, replies: []string{"ご出身はどちらですか？"}}
	f.run()
	if f.result.AIText != genericFallbackQuestion {
		t.Fatalf("AIText = %q, want 定型質問", f.result.AIText)
	}
	if f.states.lastQuestionText() != genericFallbackQuestion {
		t.Fatalf("記録された質問文 = %q, want 実際に聞いた定型質問", f.states.lastQuestionText())
	}

	// 軸スロットは軸の定型質問で聞き直す（狙いを保つ）。画面の Category に軸名を出さない
	a := &turnFixture{t: t, replies: []string{"ご出身はどちらですか？"}, axis: true}
	a.run()
	if a.result.AIText != axisByKey("teamwork").Question || a.result.QuestionCategory != axisCategory {
		t.Fatalf("AIText = %q category = %q", a.result.AIText, a.result.QuestionCategory)
	}

	// 1回目だけ差別質問 -> 再生成の文を採用
	g := &turnFixture{t: t, replies: []string{"〇〇県のご出身ですね。", "チームでの役割を教えてください。"}}
	g.run()
	if g.result.AIText != "チームでの役割を教えてください。" || g.states.lastQuestionText() != "チームでの役割を教えてください。" {
		t.Fatalf("AIText = %q 記録 = %q, want 再生成の文を返して記録する", g.result.AIText, g.states.lastQuestionText())
	}

	// 質問の記録の保存に失敗したら、面接は続けて保存の失敗を知らせる
	for _, start := range []bool{false, true} {
		e := &turnFixture{t: t, replies: []string{"ご出身はどちらですか？"}, stateUpdateErr: true, startTrn: start}
		e.run()
		if e.result.AIText != genericFallbackQuestion || !e.result.UtteranceSaveFailed {
			t.Fatalf("start=%v: AIText = %q UtteranceSaveFailed = %v", start, e.result.AIText, e.result.UtteranceSaveFailed)
		}
	}
}

// 公開済みの求人スキルが、応募職種を通じて実際の面接官のプロンプトへ届く（P-3）。
func TestTurnPromptCarriesJobSkillsForPosition(t *testing.T) {
	repo := &axisRepoStub{
		company: &models.Company{ID: 1, Name: "テスト株式会社", IsActive: true, MainBusiness: "受託開発"},
		job:     &models.CompanyJobPosition{ID: 7, Title: "エンジニア", DataStatus: "published", IsActive: true, RequiredSkills: `["Go"]`},
	}
	for _, start := range []bool{false, true} {
		f := &turnFixture{t: t, replies: []string{"役割を教えてください。"}, companyRepo: repo, companyID: 1, position: "エンジニア", startTrn: start}
		f.run()
		if !strings.Contains(f.lastSystem(), "求人の必須スキル: Go") {
			t.Errorf("start=%v: 求人スキルがプロンプトに届いていない", start)
		}
	}
	// 同名の求人が複数あると、選んだ求人が分からないので求人スキルを入れない
	dup := &axisRepoStub{company: repo.company, jobs: []models.CompanyJobPosition{*repo.job,
		{ID: 8, Title: "エンジニア", DataStatus: "published", IsActive: true, RequiredSkills: `["Java"]`}}}
	for _, start := range []bool{false, true} {
		f := &turnFixture{t: t, replies: []string{"役割を教えてください。"}, companyRepo: dup, companyID: 1, position: "エンジニア", startTrn: start}
		f.run()
		if strings.Contains(f.lastSystem(), "求人の必須スキル") {
			t.Errorf("start=%v: 同名の求人のどちらかのスキルが入っている", start)
		}
	}
}

func TestGuardOnlyAppliesToQuestionTurns(t *testing.T) {
	// 質問が残っていない（終了挨拶）ターンは差し替えない
	f := &turnFixture{t: t, replies: []string{"本日は地元の出身の方もお招きしました。以上で面接を終了します。"}, closing: true}
	f.run()
	if !strings.Contains(f.result.AIText, "以上で面接を終了します") || f.result.AIText == genericFallbackQuestion {
		t.Fatalf("終了挨拶が差し替えられた: %q", f.result.AIText)
	}
	if f.rec.n != 1 {
		t.Fatalf("終了挨拶で再生成された (calls=%d)", f.rec.n)
	}
}

// 質問キューの読み出しに失敗して directive が無いターンでも、差別質問は差し替える。
func TestTurnReplacesDiscriminatoryReplyWhenQueueUnavailable(t *testing.T) {
	f := &turnFixture{t: t, replies: []string{"ご出身はどちらですか？"}, stateErr: true}
	f.run()
	if f.result.AIText != genericFallbackQuestion || f.rec.n != 2 {
		t.Fatalf("AIText = %q calls=%d, want 再生成のあと汎用の定型質問", f.result.AIText, f.rec.n)
	}
}

// 直前に聞いた質問が逆質問なら、次のターンの指示にそれを載せる（学生の質問への答えを検査で消さない）。
func TestAdvanceQuestionPlanMarksAfterReverseQuestion(t *testing.T) {
	for _, tt := range []struct {
		name     string
		category string
		want     bool
		company  bool // 企業のカスタム質問（カテゴリは企業が自由に付ける）
	}{{"逆質問のあと", "逆質問", true, false}, {"通常の質問のあと", "強み・弱み", false, false},
		{"カテゴリが逆質問の企業の質問のあとは対象外", "逆質問", false, true}} {
		t.Run(tt.name, func(t *testing.T) {
			asked := models.InterviewQuestionState{ID: 1, SessionID: 1, Source: questionSourceTopic, Category: tt.category, QuestionText: tt.category, Status: questionStatusAsked}
			if tt.company {
				asked.Source, asked.CompanyQuestionID = questionSourceCustom, new(uint)
			}
			repo := &recordingStateRepo{asked: &asked}
			repo.states = []models.InterviewQuestionState{asked,
				{ID: 2, SessionID: 1, Source: questionSourceCustom, Category: "企業別", QuestionText: "当社で挑戦したいことは何ですか。", Status: questionStatusPending}}
			svc := NewInterviewService(nil, nil, nil, nil, nil, nil, nil)
			svc.SetQuestionStateRepo(repo)
			for _, answer := range []string{"福利厚生は？", "大学のチーム開発で進捗の遅れという課題があり、タスク管理の仕組みを提案して導入し、遅れを2週間から3日に縮めました。"} {
				d, err := svc.advanceQuestionPlan(context.Background(), &models.InterviewSession{ID: 1}, 0, "", "", answer, false)
				if err != nil || d == nil {
					t.Fatalf("d=%v err=%v", d, err)
				}
				if d.afterReverseQuestion != tt.want {
					t.Errorf("answer=%q deepening=%v afterReverseQuestion = %v, want %v", answer, d.IsDeepening, d.afterReverseQuestion, tt.want)
				}
			}
		})
	}
}

func TestStartTurnReplacesDiscriminatoryReply(t *testing.T) {
	f := &turnFixture{t: t, replies: []string{"ご実家はどちらですか？"}, startTrn: true}
	f.run()
	if f.result.AIText != genericFallbackQuestion {
		t.Fatalf("AIText = %q", f.result.AIText)
	}
}

// 逆質問（面接官が答える）ターンは質問ではないので差し替えない。
func TestGuardSkipsReverseQuestionTopic(t *testing.T) {
	if directiveAsksQuestion(&questionDirective{Source: questionSourceTopic, Category: "逆質問"}) {
		t.Error("逆質問は質問を求めるターンではない")
	}
	if !directiveAsksQuestion(&questionDirective{Source: questionSourceAxis, Category: "x", TargetAxis: "teamwork"}) ||
		!directiveAsksQuestion(&questionDirective{Source: questionSourceTopic, Category: "強み・弱み"}) {
		t.Error("通常の質問は対象")
	}
	if directiveAsksQuestion(nil) {
		t.Error("directive なしは対象外")
	}
}

// ---- 深掘り経路 ----

func TestAdvanceQuestionPlanDeepeningCarriesAxis(t *testing.T) {
	key := "teamwork"
	repo := &recordingStateRepo{asked: &models.InterviewQuestionState{
		ID: 9, SessionID: 5, Source: questionSourceAxis, Category: axisByKey(key).CategoryLabel(),
		QuestionText: axisByKey(key).Question, TargetAxis: &key, Status: questionStatusAsked, Depth: 0,
	}}
	repo.states = []models.InterviewQuestionState{*repo.asked}
	svc := NewInterviewService(nil, nil, nil, nil, nil, nil, nil)
	svc.SetQuestionStateRepo(repo)

	d, err := svc.advanceQuestionPlan(context.Background(), &models.InterviewSession{ID: 5}, 0, "", "", "頑張りました。", false)
	if err != nil || d == nil || !d.IsDeepening {
		t.Fatalf("directive = %+v, %v", d, err)
	}
	if d.TargetAxis != key || len(repo.created) != 1 || repo.created[0].TargetAxis == nil || *repo.created[0].TargetAxis != key {
		t.Fatalf("TargetAxis を引き継いでいない: directive=%q created=%+v", d.TargetAxis, repo.created)
	}
	if d.DeepeningOf != axisByKey(key).Question {
		t.Errorf("DeepeningOf = %q, want 軸の定型質問", d.DeepeningOf)
	}
	if len(d.Plan) == 0 || d.Plan[d.PlanPosition-1] != axisTopicName {
		t.Errorf("深掘りの進行表示が実キューに合っていない: %v pos=%d", d.Plan, d.PlanPosition)
	}
}

// 軸の追質問に渡す brief から重視傾向を除く。
func TestStripInferredTendencyLine(t *testing.T) {
	got := stripInferredTendency("企業名: テスト\n事業: 受託開発\n重視傾向: チームワーク、技術志向\n求人の必須スキル: Go")
	if strings.Contains(got, "重視傾向") || !strings.Contains(got, "求人の必須スキル: Go") || !strings.Contains(got, "事業: 受託開発") {
		t.Fatalf("got %q", got)
	}
}

// ---- 型アサーションの適合 ----

var (
	_ jobPositionFinder = (*repositories.CompanyRepository)(nil)
	_ jobPositionFinder = (*repositories.CompanyPublicRepository)(nil) // 本番で注入する型
)

// ---- #2123: 軸あり/なしで採点（レポート生成）の入力が変わらない ----

var nonceRe = regexp.MustCompile(`UNTRUSTED_[^_]+_[A-Z0-9]+_`)

func TestReportInputIsIdenticalWithAndWithoutAxes(t *testing.T) {
	key := "teamwork"
	axisStates := []models.InterviewQuestionState{
		{ID: 1, Source: questionSourceTopic, Category: "自己紹介・志望動機", QuestionText: "自己紹介・志望動機", Status: questionStatusAnswered},
		{ID: 2, Source: questionSourceAxis, Category: axisByKey(key).CategoryLabel(), QuestionText: axisByKey(key).Question, TargetAxis: &key, Status: questionStatusAnswered},
		{ID: 3, Source: questionSourceFollowUp, Category: axisByKey(key).CategoryLabel(), QuestionText: "役割は？", TargetAxis: &key, Status: questionStatusAsked},
	}
	plainStates := []models.InterviewQuestionState{
		{ID: 1, Source: questionSourceTopic, Category: "自己紹介・志望動機", QuestionText: "自己紹介・志望動機", Status: questionStatusAnswered},
		{ID: 2, Source: questionSourceTopic, Category: "強み・弱み", QuestionText: "強み・弱み", Status: questionStatusAnswered},
		{ID: 3, Source: questionSourceFollowUp, Category: "強み・弱み", QuestionText: "役割は？", Status: questionStatusAsked},
	}
	run := func(states []models.InterviewQuestionState) (requestBody string, teacherJSON string) {
		var mu sync.Mutex
		var bodies []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies = append(bodies, string(b))
			mu.Unlock()
			resp, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
				"content": reportJSON(t, genuineEvidence(), genuineTeacherEvidence())}}}})
			_, _ = w.Write(resp)
		}))
		defer srv.Close()
		sessionRepo := newSessionRepoStub(&models.InterviewSession{ID: 7, UserID: 3, Status: "finished", Language: "ja"})
		reportRepo := &reportRepoStub{}
		svc := NewInterviewService(sessionRepo, &utterRepoStub{utterances: evidenceTestUtterances()}, reportRepo, nil, nil, openai.NewWithBaseURL(srv.URL, "gpt-4o-mini"), nil)
		svc.SetQuestionStateRepo(&questionPlanStateRepoStub{states: states})
		if err := svc.generateReport(context.Background(), 7); err != nil {
			t.Fatalf("generateReport: %v", err)
		}
		if len(bodies) == 0 {
			t.Fatal("LLM が呼ばれていない")
		}
		// 非信頼テキストの囲みには呼び出しごとのランダムな nonce が入るので揃える
		return nonceRe.ReplaceAllString(strings.Join(bodies, "\n"), "UNTRUSTED_X_"), reportRepo.last.TeacherReportJSON
	}
	withAxis, teacherA := run(axisStates)
	without, teacherB := run(plainStates)

	if withAxis != without {
		t.Fatalf("採点の入力が軸の有無で変わった\n軸あり: %s\n軸なし: %s", withAxis, without)
	}
	if teacherA != teacherB {
		t.Fatalf("保存されるレポート（質問カバレッジ）が軸の有無で変わった\n%s\n%s", teacherA, teacherB)
	}
	for _, s := range []string{"人物像", "axis", "target_axis", axisByKey(key).Label, axisByKey(key).Question} {
		if strings.Contains(withAxis, s) || strings.Contains(teacherA, s) {
			t.Errorf("採点入力・レポートに軸由来の文字列 %q が現れる", s)
		}
	}
}
