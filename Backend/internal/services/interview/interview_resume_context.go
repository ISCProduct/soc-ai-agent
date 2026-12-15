package interview

import (
	"Backend/internal/models"
	"Backend/internal/services/piimask"
	"Backend/internal/services/shared"
	"Backend/internal/services/training/masking"
	"context"
	"errors"
	"log"
	"regexp"
	"slices"
	"strings"
)

// maxResumeContextRunes は面接プロンプトへ渡す履歴書本文の上限（ルーン）。
// 軸スロットの質問のたびに system プロンプトへ載るので、費用とレイテンシのために短く切る。
const maxResumeContextRunes = 2000

// ResumeTextReader は本人の最新の履歴書の本文を返す最小の面。
// 実装は userID と organizationID の両方で絞ること（他人の履歴書を読めないこと）。
// 履歴書が無ければ空文字と nil を返す。
type ResumeTextReader interface {
	FindLatestResumeText(ctx context.Context, userID, organizationID uint) (string, error)
}

// SetResumeTextReader は経歴型の面接用に履歴書本文の読み出しを注入する（オプション）。
func (s *InterviewService) SetResumeTextReader(r ResumeTextReader) {
	s.resumeReader = r
}

type resumeReferenceContextKey struct{}

// WithResumeReference は、学生がロビーで履歴書の参照を有効のままにしたか（#2274 確認事項 Q2）を context に載せる。
// 参照の表示を見て有効のまま始めたクライアントだけが true を送る。未指定（旧クライアント）は参照しない。
func WithResumeReference(ctx context.Context, enabled bool) context.Context {
	return context.WithValue(ctx, resumeReferenceContextKey{}, enabled)
}

// ResumeReferenceFromContext は学生が履歴書の参照を有効にしたかを返す。未設定は false（参照しない）。
func ResumeReferenceFromContext(ctx context.Context) bool {
	enabled, _ := ctx.Value(resumeReferenceContextKey{}).(bool)
	return enabled
}

// buildResumeContext は面接セッションの本人の履歴書を、属性欄を除き伏字にして囲んだプロンプトの節にして返す（#2274）。
// 学生が参照を有効にしていない・履歴書が無い・読めない・伏字の準備ができないときは空文字（面接は続ける）。
// 履歴書は学生が自由に書く（アップロードする）文面なので、指示文が混ざり得る（#1600）。
// system プロンプトは外部 AI 呼び出しの入力ガード（withPIIGuard）の対象外なので、ここで明示的に伏字にする。
func (s *InterviewService) buildResumeContext(ctx context.Context, session *models.InterviewSession) string {
	if !ResumeReferenceFromContext(ctx) || s.resumeReader == nil || session == nil || session.UserID == 0 {
		return ""
	}
	// 面接の本人（セッションの所有者）の履歴書だけを読む。リクエストした userID は使わない。
	text, err := s.resumeReader.FindLatestResumeText(ctx, session.UserID, session.OrganizationID)
	if err != nil {
		log.Printf("[Interview] load resume text session=%d: %v", session.ID, err)
		return ""
	}
	if strings.TrimSpace(text) == "" {
		return ""
	}
	masker, err := s.resumeMasker(session.UserID)
	if err != nil {
		// 伏字にできないなら外部へ送らない（fail-closed）。軸だけの一般の行動質問になる
		log.Printf("[Interview] resume not sent (mask unavailable) session=%d: %v", session.ID, err)
		return ""
	}
	// 結合前の行（ブロック）単位で、履歴書レビューと同じ伏字を掛ける（連絡先の欄・行をまたぐ値・割れたメール）
	var masked []string
	masker.MaskLines(strings.Split(text, "\n"), func(_ int, line string) { masked = append(masked, line) })
	return formatResumeContext(sanitizeResume(strings.Join(masked, "\n")))
}

// resumeMasker は本人の登録情報（氏名・メール・学校名）で伏字の辞書を作る。登録情報が読めなければエラー。
func (s *InterviewService) resumeMasker(userID uint) (*piimask.Masker, error) {
	if s.userRepo == nil {
		return nil, errors.New("user repository not configured")
	}
	u, err := s.userRepo.GetUserByID(userID)
	if err != nil {
		return nil, err
	}
	if u == nil || strings.TrimSpace(u.Name) == "" {
		// 氏名の辞書が作れないと本文中の氏名を伏字にできない
		return nil, errors.New("user name unavailable for masking")
	}
	return piimask.ForLLM(piimask.Subject{Name: u.Name, Email: u.Email, SchoolName: u.SchoolName})
}

// 履歴書の節（見出し）。職歴・資格・自己PR・志望動機だけを面接官へ渡し、属性欄は送らない。
// 学歴は学校名（登録校以外は辞書で伏字にできない）が並ぶ欄なので送らない。
var (
	resumeKeepHeadings = []string{"職歴", "職務経歴", "職務経験", "資格", "免許", "自己PR", "志望動機", "スキル"}
	resumeDropHeadings = []string{"学歴", "氏名", "基本情報", "個人情報", "連絡先", "写真", "本人希望", "本人希望記入", "履歴書", "職務経歴書"}
	// 残す節の中の学校名（「架空県立第一高等学校」）。語の切れ目まで含めて伏字にする
	resumeSchoolName = regexp.MustCompile(`[^\s　、。,，()（）「」]*(大学院|大学|短期大学|高等専門学校|高等学校|高校|専門学校|中学校|小学校|学園|学院)`)
	// 要配慮の語。見出しらしい行のどこに含まれていても、その節を丸ごと落とす（「家族構成」「趣味・特技・健康状態」など）
	resumeSensitiveHeadingWords = []string{"家族", "健康", "宗教", "政党", "思想", "信条", "通勤", "扶養", "配偶", "住所", "趣味", "特技",
		"障害", "障がい", "病", "通院", "配慮", "国籍", "本籍", "出身", "賞罰", "最寄", "生年", "性別"}
	// 見出しらしくない行（数字・句点を含む本文）は、要配慮の語を含んでも見出しとみなさない
	resumeNotHeadingLike = regexp.MustCompile(`[0-9０-９。]`)
	// resumeMaxHeadingPartRunes は見出しの区切った各部分の長さの上限。「健康管理アプリを開発」のような本文行を見出しにしない
	resumeMaxHeadingPartRunes = 6
	// 見出しの区切り（「学歴・職歴」「資格／免許」）
	resumeHeadingSplit = regexp.MustCompile(`[・/／＆&、]`)
	headingTrim        = "【】[]■□●◆◇▼▽★☆:： 　"
	pr                 = strings.NewReplacer("ＰＲ", "PR", "Ｐ Ｒ", "PR")

	// 属性の行（定型パターン）。見出しが取れない履歴書でも、これらの行は送らない。
	resumeAttributeLine = regexp.MustCompile(`^\s*(氏名|ふりがな|フリガナ|名前|生年月日|年齢|性別|住所|現住所|電話|TEL|Tel|tel|携帯|メール|E-?mail|e-?mail|mail|本籍|国籍|配偶者|扶養|連絡先|血液型|家族|健康|宗教|支持政党|通勤|出身地|障害|持病|賞罰|最寄)` +
		`|生年月日|\d{4}年\s*\d{1,2}月\s*\d{1,2}日\s*生|満\s*\d{1,2}\s*歳|〒\s*\d{3}-?\d{4}|\d{1,5}丁目` +
		`|0\d{1,4}-\d{1,4}-\d{3,4}|[A-Za-z0-9._+-]+@[A-Za-z0-9-]+\.[A-Za-z0-9.-]+|^\s*(男|女|男性|女性)\s*$|[都道府県].{1,8}[市区町村郡].{0,12}\d`)
	// 先頭行の氏名らしき行（姓と名を空白で区切った短い行）
	resumeNameLike = regexp.MustCompile(`^[\p{Han}\p{Hiragana}\p{Katakana}ー]{1,5}[\s　]+[\p{Han}\p{Hiragana}\p{Katakana}ー]{1,5}$`)
	// 1行で値が完結する属性の見出しの語。「性別: 男」はその行だけ落とし、節は切り替えない。
	// これ以外の落とす見出し（宗教・学歴・家族など）は、値が同じ行にあっても次の見出しまで節ごと落とす。
	resumeSingleLineAttributeWords = []string{"氏名", "ふりがな", "フリガナ", "名前", "性別", "生年", "年齢", "住所", "連絡先", "電話", "携帯",
		"メール", "国籍", "本籍", "出身", "最寄", "通勤", "配偶", "扶養", "写真", "血液型"}
	// 値が次の行にある属性の見出しだけの行（「生年月日（西暦）」「性別：」）。次の短い行は値なので送らない
	resumeBareAttributeLabel = regexp.MustCompile(`^(氏名|ふりがな|フリガナ|名前|生年月日|年齢|性別|住所|現住所|電話|TEL|Tel|tel|携帯|メール|E-?mail|e-?mail|mail|本籍|国籍|配偶者|扶養|連絡先|血液型|出身地|最寄駅?)` +
		`[\s　]*([（(][^）)]*[）)])?[\s　]*[:：]?$`)
)

// maxResumeAttributeValueRunes は、属性の見出しだけの行の次の行を値とみなす長さの上限（piimask と同じ）。
const maxResumeAttributeValueRunes = 40

// resumeHeadingNote は見出しの括弧の注記（「家族構成（同居）」の「（同居）」）。
var resumeHeadingNote = regexp.MustCompile(`[（(][^）)]*[）)]`)

// isSingleLineAttribute は、値が同じ行で完結する属性の見出しかを返す。
// 区切った部分のすべてが1行の属性の語を含むときだけ。「健康状態・通勤時間」のように他の語が混ざれば節ごと落とす。
func isSingleLineAttribute(label string) bool {
	return !slices.ContainsFunc(resumeHeadingSplit.Split(label, -1), func(part string) bool {
		return !slices.ContainsFunc(resumeSingleLineAttributeWords, func(w string) bool { return strings.Contains(part, w) })
	})
}

// resumeHeadingKind は行が節の見出しなら "keep"/"drop"・見出し名・見出しの後ろに続く本文（「自己PR: …」）を返す。
// 見出しでなければ kind は空。
func resumeHeadingKind(line string) (kind, label, rest string) {
	head := strings.TrimSpace(line)
	if h, r, ok := strings.Cut(head, ":"); ok {
		head, rest = h, strings.TrimSpace(r)
	} else if h, r, ok := strings.Cut(head, "："); ok {
		head, rest = h, strings.TrimSpace(r)
	}
	label = pr.Replace(strings.Trim(head, headingTrim))
	if label == "" || len([]rune(label)) > 16 {
		return "", "", ""
	}
	// 要配慮の語を含む見出しらしい行（「家族構成」「趣味・特技・健康状態」）は、知らない語が混ざっていても節ごと落とす。
	// 見出しらしくない本文行は節を切り替えない（その行は resumeAttributeLine で落ちることがある）。
	if isSensitiveHeading(label) {
		return "drop", label, rest
	}
	// 括弧の注記が付いた要配慮の見出し（「健康状態（持病など）」）も節ごと落とす。
	// 1行の属性（「生年月日（西暦）」）は見出しにせず、値の行だけを落とす（resumeBareAttributeLabel）
	if base := resumeHeadingNote.ReplaceAllString(label, ""); base != label && isSensitiveHeading(base) && !isSingleLineAttribute(base) {
		return "drop", label, rest
	}
	for _, part := range resumeHeadingSplit.Split(label, -1) {
		part = strings.TrimSuffix(strings.TrimSpace(part), "欄")
		switch {
		case slices.Contains(resumeDropHeadings, part):
			return "drop", label, rest
		case slices.Contains(resumeKeepHeadings, part):
			kind = "keep"
		default:
			return "", "", ""
		}
	}
	return kind, label, rest
}

// isSensitiveHeading は、区切った各部分が短く（resumeMaxHeadingPartRunes 以下）、既知の見出しか要配慮の語を含み、
// 1つ以上が要配慮の語を含む行かを返す。
func isSensitiveHeading(label string) bool {
	// 「趣　味」のように1文字ずつ空けた見出しは詰めて見る。それ以外で空白を含む行（「家族 父 母」）は本文
	if fields := strings.Fields(label); len(fields) > 1 {
		if slices.ContainsFunc(fields, func(f string) bool { return len([]rune(f)) > 1 }) {
			return false
		}
		label = strings.Join(fields, "")
	}
	if resumeNotHeadingLike.MatchString(label) {
		return false
	}
	sensitive := false
	for _, part := range resumeHeadingSplit.Split(label, -1) {
		part = strings.TrimSuffix(strings.TrimSpace(part), "欄")
		if part == "" || len([]rune(part)) > resumeMaxHeadingPartRunes {
			return false
		}
		has := slices.ContainsFunc(resumeSensitiveHeadingWords, func(w string) bool { return strings.Contains(part, w) })
		if !has && !slices.Contains(resumeKeepHeadings, part) && !slices.Contains(resumeDropHeadings, part) {
			return false
		}
		sensitive = sensitive || has
	}
	return sensitive
}

// sanitizeResume は履歴書本文から、職歴・資格・自己PR・志望動機の節だけを残し、残した行の学校名を伏字にする。
// 見出しが1つも取れないときは、属性らしい行（生年月日・住所・電話・メール・性別・氏名らしき先頭行）を
// 除外した残りを返す。どちらの場合も、節の中の属性行と、属性の見出しだけの行の次の値の行は落とす。
// 落とす見出しは、1行で値が完結する属性（isSingleLineAttribute）ならその行だけ、それ以外（宗教・学歴など）は
// 値が同じ行にあっても次の見出しまで節ごと落とす。切り詰めは呼び出し側が属性除去のあとに行う。
// 見出し・属性は定型パターンで照合する。様式の追加はパターンで行う。
func sanitizeResume(text string) string {
	lines := strings.Split(text, "\n")
	hasKeep := slices.ContainsFunc(lines, func(l string) bool { k, _, _ := resumeHeadingKind(l); return k == "keep" })
	var out []string
	section := ""           // 見出しのない先頭部分は ""
	content := 0            // 見出し以外の行の通し番号（氏名らしき行は先頭3行だけ見る）
	afterBareLabel := false // 直前が属性の見出しだけの行（次の行は値）
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if kind, label, rest := resumeHeadingKind(line); kind != "" {
			afterBareLabel = false
			if kind == "drop" && rest != "" && isSingleLineAttribute(label) {
				continue // 「性別: 男」のように1行で完結する項目は、その行だけ落として節は切り替えない
			}
			section = kind
			if kind == "keep" {
				out = append(out, label)
				if rest != "" && !resumeAttributeLine.MatchString(rest) {
					out = append(out, rest)
				}
			}
			continue
		}
		content++
		if afterBareLabel {
			afterBareLabel = false
			// 長くても住所（伏字済み）を含む行は、番地・建物名まで続く住所の値
			if len([]rune(line)) <= maxResumeAttributeValueRunes || strings.Contains(line, masking.TokenAddress) {
				continue
			}
		}
		if resumeBareAttributeLabel.MatchString(line) {
			afterBareLabel = true
			continue
		}
		if (hasKeep && section != "keep") || section == "drop" {
			continue
		}
		if resumeAttributeLine.MatchString(line) || (!hasKeep && content <= 3 && resumeNameLike.MatchString(line)) {
			continue
		}
		out = append(out, line)
	}
	return resumeSchoolName.ReplaceAllString(strings.Join(out, "\n"), masking.TokenSchool)
}

// formatResumeContext は属性欄を除いて伏字にした本文を上限で切り、囲んで案内文を付ける。空なら空文字。
func formatResumeContext(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if r := []rune(text); len(r) > maxResumeContextRunes {
		text = string(r[:maxResumeContextRunes])
	}
	return "【応募者の履歴書】\n" +
		shared.WrapUntrustedText(text, "応募者の履歴書") +
		"\n履歴書は質問づくりの参考資料です（属性欄は除いてあります）。書かれていない経験を決めつけず、年齢・出身・家族などの属性には触れないでください。\n"
}
