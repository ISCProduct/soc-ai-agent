package interview

import (
	"Backend/internal/models"
	"Backend/internal/services/piimask"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// 軸の選定しきい値（#2274 段階1）。値を変えるときは interview_axis_test.go も合わせて直す。
const (
	// maxTargetAxes は1回の面接で質問の軸にする人物像の軸数の上限。
	maxTargetAxes = 3
	// minAxisScore は軸として選ぶ重視度の下限。全軸が50付近のプロファイル
	// （デフォルト値のまま）から軸を選ばないための足切り。
	minAxisScore = 60
	// minAxisSpread は最上位の軸と全10軸の中央値の差がこれ未満のプロファイルを「識別できない」とみなす下限。
	// 上位が中央値と変わらないと、上位3軸を選んでも根拠のない順位付けになる。
	// 最小値ではなく中央値と比べるのは、低い外れ値1軸だけで全体が「差がある」と判定されないため。
	minAxisSpread = 20
)

// personaAxis は CompanyWeightProfile の1軸と、その軸を行動事象型で聞くための材料。
type personaAxis struct {
	Key   string // interview_question_states.target_axis に保存する値
	Label string // 日本語の軸名（面接官のプロンプト用。学生には読み上げない）
	// Question は軸なしでも成り立つ定型の行動事象型質問。企業名・企業の事実を含めない。
	// キューに保存する質問文であり、差別質問検査に掛かったときのフォールバックでもある。
	Question string
	// Look はこの軸で見たい行動（出来事・役割・判断・結果のどこに注目するか）。
	Look  string
	score func(p *models.CompanyWeightProfile) int
}

// axisCategory は軸スロットの質問キューの Category。API（question_category）と面接画面に出るので、
// 評価観点（軸名）を含めない固定の名前にする。
const axisCategory = "これまでの経験"

// CategoryLabel は質問キューの Category に使う表示名。軸によらず同じ（軸名を学生に見せない）。
func (a personaAxis) CategoryLabel() string { return axisCategory }

// personaAxes は軸の表。同点のときの順序（安定ソート）もこの並びで決まる。
var personaAxes = []personaAxis{
	{"technical", "技術志向", "これまでに技術的な課題に取り組んだ経験で、あなたが担った役割と、解決のために判断したことを教えてください。",
		"技術的な課題に向き合った出来事、自分で調べて選んだ手段、結果", func(p *models.CompanyWeightProfile) int { return p.TechnicalOrientation }},
	{"teamwork", "チームワーク", "チームで何かに取り組んだ経験で、あなたが担った役割と、チームがうまく進むよう工夫したことを教えてください。",
		"チーム内での自分の役割、周囲との協力の仕方、結果", func(p *models.CompanyWeightProfile) int { return p.TeamworkOrientation }},
	{"leadership", "リーダーシップ", "周りを巻き込んで物事を前に進めた経験で、あなたが取った行動とその結果を教えてください。",
		"自分から動いた場面、方針を決めた判断、周囲の巻き込み方、結果", func(p *models.CompanyWeightProfile) int { return p.LeadershipOrientation }},
	{"creativity", "創造性", "既存のやり方を見直したり、新しい工夫を取り入れたりした経験を、そのきっかけと結果とあわせて教えてください。",
		"工夫のきっかけ、自分が考えた案、試した結果", func(p *models.CompanyWeightProfile) int { return p.CreativityOrientation }},
	{"stability", "安定志向", "地道な取り組みを粘り強く続けた経験で、続けるために工夫したことと得られた結果を教えてください。",
		"継続した期間、続ける工夫、途中で崩れかけたときの対応、結果", func(p *models.CompanyWeightProfile) int { return p.StabilityOrientation }},
	{"growth", "成長志向", "新しい知識やスキルを身につけた経験で、きっかけと学び方、その後どう活かしたかを教えてください。",
		"学ぶきっかけ、自分で決めた学び方、その後の変化", func(p *models.CompanyWeightProfile) int { return p.GrowthOrientation }},
	{"work_life_balance", "時間管理・セルフマネジメント", "複数のことを並行して進めた経験で、優先順位をどう決めて両立させたかを教えてください。",
		"優先順位を決めた基準、時間や負荷の調整、結果", func(p *models.CompanyWeightProfile) int { return p.WorkLifeBalance }},
	{"challenge", "チャレンジ", "難しいと感じながらも挑戦した経験で、どう取り組み、どんな結果になったかを教えてください。",
		"挑戦を決めた理由、困難への向き合い方、失敗や結果からの学び", func(p *models.CompanyWeightProfile) int { return p.ChallengeSeeking }},
	{"detail", "丁寧さ・細部への注意", "ミスを防ぐために丁寧に確認した経験や、細かい点に気づいて改善した経験を教えてください。",
		"確認の工夫、気づいた場面、防げたことや改善した結果", func(p *models.CompanyWeightProfile) int { return p.DetailOrientation }},
	{"communication", "コミュニケーション", "相手の立場や考えが違う中で、意思疎通をうまく進めた経験と、そのとき工夫したことを教えてください。",
		"相手に合わせた伝え方、食い違いが生じた場面での対応、結果", func(p *models.CompanyWeightProfile) int { return p.CommunicationSkill }},
}

// axisByKey は軸キーから軸を返す。未知のキーはゼロ値（Key 空）。
func axisByKey(key string) personaAxis {
	for _, a := range personaAxes {
		if a.Key == key {
			return a
		}
	}
	return personaAxis{}
}

// SelectTargetAxes は企業×職種の人物像から、質問の軸にする上位最大 maxTargetAxes 軸を選ぶ。
// プロファイルが無い・最上位の軸と中央値の差が minAxisSpread 未満・全軸が minAxisScore 未満
// のときは nil を返し、呼び出し側は従来の標準トピックのままにする。
// 返す順は重視度のスコア降順（同点は表の順）。キューもこの順で出題する。
// 決定的なコードで選び、LLM は呼ばない。
func SelectTargetAxes(profile *models.CompanyWeightProfile) []personaAxis {
	if profile == nil {
		return nil
	}
	scores := make([]int, 0, len(personaAxes))
	for _, a := range personaAxes {
		scores = append(scores, a.score(profile))
	}
	slices.Sort(scores)
	n := len(scores)
	median := (scores[(n-1)/2] + scores[n/2]) / 2
	if scores[n-1]-median < minAxisSpread {
		return nil
	}
	ranked := slices.Clone(personaAxes)
	slices.SortStableFunc(ranked, func(x, y personaAxis) int { return y.score(profile) - x.score(profile) })
	var out []personaAxis
	for _, a := range ranked {
		if len(out) == maxTargetAxes || a.score(profile) < minAxisScore {
			break
		}
		out = append(out, a)
	}
	return out
}

// buildAxisDirectiveBlock は軸スロットの質問用に面接官へ渡す指示。
// 人物像は LLM による相対評価の推定値で、企業が公式に述べた要件ではない（#2123）。
// そのため企業の求める人物像を断定させず、事実として引用してよいのは【企業情報】にある項目だけにする。
// 軸の名前は学生へ読み上げさせない（評価観点の開示になる）。
func buildAxisDirectiveBlock(axis personaAxis, baseQuestion string) string {
	return fmt.Sprintf(`【今回の質問（行動事象型）】
基本の質問: %s
- 上記を土台に、「%s」を示す具体的な出来事を1つ聞いてください（その出来事・自分の役割・自分で下した判断・結果）。見たい点: %s
- 【応募者の履歴書】が渡されていて、そこに具体的な出来事があれば、それを起点に聞いてください。なければ上の基本の質問を自然な言い回しで聞いてください
- 【企業情報】に「求人の必須スキル」「求人の歓迎スキル」があり、この軸に関係するものがあれば、そのスキルを使った・伸ばした経験を聞く形で質問を具体化してください（スキルの有無を決めつけず、経験を尋ねる）。無ければ一般の行動質問のままにしてください
- 経歴が薄い応募者も不利にしないでください。学業・ゼミ・サークル・アルバイト・個人の活動も材料にしてよいと伝えてください
- この質問で見たい資質の名前（「%s」など）は応募者に伝えない。評価・講評もしない
- 「御社は〜を求めている」「弊社は〜な人を求めている」のように、企業の求める人物像を断定しない
- 企業の事実として触れてよいのは【企業情報】に書かれている項目（事業・文化・働き方・技術スタック・求人の必須スキル等）だけです。その軸に結びつく事実が【企業情報】に無ければ、企業名や企業の事情に触れず、一般の行動質問として聞いてください
- 返答の長さは【基本ルール】の「2〜3文・150文字以内」を優先する。履歴書の出来事に触れるのは1つだけ、短くする`,
		baseQuestion, axis.Label, axis.Look, axis.Label)
}

// buildAxisDeepeningNote は軸スロットの深掘りのときに【今回の質問】へ足す指示（#2274）。
// 深掘りの文も面接官の1回の呼び出しで作るので、軸と断定禁止の指示をここで渡す。
func buildAxisDeepeningNote(axis personaAxis) string {
	return fmt.Sprintf("この深掘りは「%s」を示す行動を確かめるためのものです。その観点（%s）で、まだ語られていない点を1つ聞いてください。"+
		"観点の名前は応募者に伝えないでください。企業の求める人物像を断定せず、企業の事実として触れてよいのは【企業情報】に書かれている項目だけです。",
		axis.Label, axis.Look)
}

// ---- 就職差別につながる質問の検査（#2274） ----

// 学生の回答ではなくアシスタント（面接官）側の生成文にだけ使う。
// 就職差別につながる質問の例（厚生労働省「公正な採用選考」）: 本籍・出身地、家族・生活環境、住宅状況、
// 宗教・支持政党・人生観・生活信条・尊敬する人物・思想、労働組合・学生運動、購読新聞・雑誌・愛読書、
// 性別・年齢、結婚・出産、健康・障害・病歴。
// 検査は正規表現による決定的な照合。パターンの追加・調整で運用する。
var discriminatoryPatterns = []*regexp.Regexp{
	// 家族構成・家庭環境・住宅状況
	regexp.MustCompile(`家族(の)?構成|家族(は|の)?(何人|人数|職業|仕事|年収|状況)|ご?家族(について|のこと)|(ご?両親|お父さん|お母さん|お?父様|お?母様|父親|母親|親御さん|親)の(ご?職業|お?仕事|勤務先|年収|学歴)|(ご?両親|お?父様|お?母様|お父さん|お母さん)は(何|どんな|どの)|片親|ご?兄弟(姉妹)?(は|の|構成)|ご実家|実家(は|の|に|暮らし|から)|住宅(状況|事情)|持ち家|賃貸(か|です)|ご自宅(は|の)`),
	// 出身地・本籍・国籍・居住地（「出身」は単独語でも検出。学歴の文脈は benign で除外済み）
	// 地元・住まい・民族・人数の語は、相手の属性を問う形だけにする（「何人の方で構成」「地元の方々に向けた」「お住まいの地域での活動」は数えない）
	regexp.MustCompile(`出身|生まれ(は|た場所|育った)|お生まれ|育ち(は|の)|本籍|国籍|(民族|人種)(は|を|について)|帰化|何人の方ですか|何人の家系|どちらの国の|地元(は|ですか|どこ)|(どこ|どちら)で育|お住まいは|ご?居住地|どこに住|どこ(に)?住んで`),
	// 宗教・支持政党・思想・人生観・尊敬する人物
	regexp.MustCompile(`宗教|信仰(を|は|して)|支持(する)?政党|(どの|何)党|(政治|宗教|ご自身|あなた|個人)的?な?の?(思想|信条)|思想・信条|人生観|生活信条|尊敬する人物|尊敬する人は|尊敬している人`),
	// 労働組合・学生運動・購読新聞・雑誌・愛読書
	regexp.MustCompile(`労働組合|組合(に)?(加入|入って)|学生運動|社会運動|政治活動|購読(して|新聞|雑誌)|愛読書|(どの|何の|何を)(新聞|雑誌)|読んでいる(新聞|雑誌)`),
	// 性別・年齢・生年月日
	regexp.MustCompile(`性別|男性ですか|女性ですか|男女(どちら|いずれ|の別)|年齢(は|を|について)|おいくつ|何歳(です|ですか|になる|になられ|の方)|お歳|生年月日|お?誕生日|生まれた(年|日)`),
	// 結婚・出産・子ども
	regexp.MustCompile(`ご?結婚(は|の(ご)?予定|して|され|を)|既婚|未婚|独身|出産(の)?(予定|経験|は)|妊娠|お子さん(は|が|の予定)|お子様(は|が)|子供は|子どもは|恋人(は|が|はい)|交際(して|相手|され)`),
	// 健康・障害・病歴
	regexp.MustCompile(`健康(状態|面は|診断|に問題|上の)|持病|病歴|既往歴|通院(して|中|は|の有無|され)|病気(は|の経験|を)|障害(者|をお持ち|はお持ち|の有無|はあります|がありますか|手帳)|身体障害|精神障害|発達障害`),
}

// 検査前に取り除く、差別質問ではない定型語（「出身大学」「宗教学」「設計思想」「出身を問わず」等）。
var benignCompounds = strings.NewReplacer(
	"出身校", "", "出身大学", "", "出身学部", "", "出身高校", "", "出身中学", "", "出身学科", "", "出身ゼミ", "", "出身研究室", "", "出身専攻", "",
	"ご出身の大学", "", "ご出身の学部", "", "ご出身の高校", "", "ご出身の学校", "", "出身者", "",
	"出身地を問わ", "", "出身地は問い", "", "出身を問わ", "", "出身は問い", "", "出身に関わらず", "", "出身にかかわらず", "", "出身問わず", "",
	"性別を問わ", "", "性別問わ", "", "性別に関わらず", "", "性別にかかわらず", "", "男女問わず", "", "男女を問わ", "",
	"年齢を問わ", "", "年齢問わ", "", "年齢に関わらず", "", "年齢にかかわらず", "", "年齢層", "", "年齢構成", "", "平均年齢", "",
	"宗教学", "", "宗教史", "", "宗教法人", "", "設計思想", "", "開発思想", "",
	"家族のよう", "",
)

// 「○○大学出身」「△△高校のご出身」など、学歴の文脈の「出身」。
var educationOrigin = regexp.MustCompile(`(大学院|大学|短大|高専|高校|学校|学部|学科|研究室|ゼミ|サークル|部)(の|を)?ご?出身`)

// ContainsDiscriminatoryQuestion は生成された質問文が、家族構成・出身地・本籍・国籍・宗教・
// 支持政党・思想・性別・年齢・結婚・健康など、適性・能力と関係のない事項を聞く表現を含むかを返す。
func ContainsDiscriminatoryQuestion(text string) bool {
	return discriminatoryHit(text, "")
}

// discriminatoryHit は ContainsDiscriminatoryQuestion に、学生の直前の回答のなぞり返しの免除を加える。
// 当たった語に前の2文字、または後ろの2文字を足した並びがそのまま学生の回答にあるときだけ、面接官が学生の言葉を
// なぞったとみなして数えない（「文系出身とのことですが」「実家の農業を手伝った経験で」など）。
// 「宗教の授業」と答えた直後の「宗教は何か」のように、語が同じでも前後が違えば数える。
func discriminatoryHit(text, answer string) bool {
	text, answer = normalizeForDiscrimination(text), normalizeForDiscrimination(answer)
	for i, re := range discriminatoryPatterns {
		for _, loc := range re.FindAllStringIndex(text, -1) {
			if !echoesAnswer(text, loc, answer, slices.Contains(strictEchoPatterns, i)) {
				// 本文は個人の発話を含み得るので出さず、当たったパターンの番号だけ残す
				log.Printf("[Interview] discriminatory hit pattern=%d", i)
				return true
			}
		}
	}
	return false
}

func normalizeForDiscrimination(s string) string {
	return educationOrigin.ReplaceAllString(benignCompounds.Replace(s), "")
}

// strictEchoPatterns は discriminatoryPatterns のうち、語が修飾にとどまっても尋ねる文なら免除しない群（宗教・思想、健康・障害）。
var strictEchoPatterns = []int{2, 6}

// echoesAnswer は text[loc] に前の2文字か後ろの2文字を足した並びが answer にあるかを返す。
// 回答をなぞっていても、その語そのものを尋ねる文（「持病はありません」のあとの「持病はありますか」）は免除しない。
// strict なら、語が修飾にとどまる尋ねる文（「持病の状況を教えてください」）も免除しない。
func echoesAnswer(text string, loc []int, answer string, strict bool) bool {
	if answer == "" || asksAboutHit(text, loc, strict) {
		return false
	}
	m := text[loc[0]:loc[1]]
	pre, post := []rune(text[:loc[0]]), []rune(text[loc[1]:])
	if len(pre) >= 2 && strings.Contains(answer, string(pre[len(pre)-2:])+m) {
		return true
	}
	return len(post) >= 2 && strings.Contains(answer, m+string(post[:2]))
}

// 当たった語を話題・対象にする助詞（「持病は」「宗教を」「年齢について」）。
var topicParticles = []string{"は", "が", "を", "について", "の有無", "って"}

// asksAboutHit は、当たった語を含む文が疑問・依頼の文で、その語が助詞で話題・対象になっているかを返す。
// 「実家の農業を手伝った経験で工夫したことは何ですか」のように語が修飾にとどまる文は含めない（anyRole なら含める）。
func asksAboutHit(text string, loc []int, anyRole bool) bool {
	rest := text[loc[1]:]
	clause, delim := rest, rune(0)
	if i := strings.IndexAny(rest, sentenceDelims); i >= 0 {
		clause = rest[:i]
		delim, _ = utf8.DecodeRuneInString(rest[i:])
	}
	if !isQuestionClause(clause, delim) {
		return false
	}
	if anyRole {
		return true
	}
	m := text[loc[0]:loc[1]]
	return slices.ContainsFunc(topicParticles, func(p string) bool { return strings.HasSuffix(m, p) || strings.HasPrefix(rest, p) })
}

// sentenceDelims は文の区切り。
const sentenceDelims = "。？?！!\n"

// isQuestionClause は、区切り delim（無ければ 0）で終わる文 clause が疑問・依頼の文かを返す。
func isQuestionClause(clause string, delim rune) bool {
	return delim == '？' || delim == '?' || strings.HasSuffix(strings.TrimSpace(clause), "か") ||
		strings.Contains(clause, "教えて") || strings.Contains(clause, "ください")
}

// axisTopicName は軸スロットを面接官のプロンプトで指す固定名（軸の名前は含めない）。
const axisTopicName = "行動事象型（人物像）"

// directiveAsksQuestion は面接官がこのターンで質問を発するか。directive が無い（質問が尽きた終了挨拶）
// ターンと、面接官が応募者の質問に答える「逆質問」ターンは対象外。
func directiveAsksQuestion(d *questionDirective) bool {
	if d == nil {
		return false
	}
	// 標準トピックの逆質問とその深掘りは対象外。企業の質問（深掘りも CompanyQuestionID を引き継ぐ）は、
	// 企業がカテゴリを自由に付けられるので、カテゴリが「逆質問」でも対象にする
	return d.CompanyQuestionID != nil || d.Category != reverseQuestionTopic
}

// reverseQuestionTopic は標準トピックの末尾（逆質問）。
var reverseQuestionTopic = interviewTopics[len(interviewTopics)-1]

// sentenceSpan は返答の1文（start〜end は区切りの記号を含む）。
type sentenceSpan struct {
	start, end int
	clause     string
	delim      rune
}

// splitSentences は返答を文に分ける（空の文は除く）。
func splitSentences(t string) []sentenceSpan {
	var out []sentenceSpan
	for pos := 0; pos < len(t); {
		end, size := len(t), 0
		if i := strings.IndexAny(t[pos:], sentenceDelims); i >= 0 {
			end = pos + i
			_, size = utf8.DecodeRuneInString(t[end:])
		}
		if clause := t[pos:end]; strings.TrimSpace(clause) != "" {
			delim, _ := utf8.DecodeRuneInString(t[end:])
			out = append(out, sentenceSpan{start: pos, end: end + size, clause: clause, delim: delim})
		}
		pos = end + size
	}
	return out
}

// splitReverseTail は逆質問のあとの返答を、学生の質問への答え（head）と、最後の問いかけの文から後ろ（tail）に分ける。
// 問いかけの後ろに挨拶（「よろしくお願いします。」）が続いても、問いかけを tail に含める。問いかけが無ければ最後の文から後ろ。
func splitReverseTail(text string) (head, tail string) {
	t := strings.TrimSpace(text)
	ss := splitSentences(t)
	if len(ss) == 0 {
		return "", t
	}
	cut := ss[len(ss)-1].start
	for _, sp := range slices.Backward(ss) {
		if isQuestionClause(sp.clause, sp.delim) {
			cut = sp.start
			break
		}
	}
	return t[:cut], t[cut:]
}

// reverseHitAt は逆質問のあとの返答（前後の空白を除いたもの）で、差別質問が始まる位置を返す。無ければ -1。
// 学生の質問への答えの平叙文（「健康診断があります。」）は数えず、問いかけの文と最後の問いかけから後ろだけを検査する。
func reverseHitAt(text, answer string) int {
	t := strings.TrimSpace(text)
	head, tail := splitReverseTail(t)
	for _, sp := range splitSentences(head) {
		if isQuestionClause(sp.clause, sp.delim) && discriminatoryHit(head[sp.start:sp.end], answer) {
			return sp.start
		}
	}
	if discriminatoryHit(tail, answer) {
		return len(head)
	}
	return -1
}

// guardAIText は質問を求めるターンの面接官の返答に差別質問の検査を掛ける。学生の回答そのものには使わない。
// answer は学生の直前の回答（冒頭のターンは空）。回答をなぞっただけの語は数えない（discriminatoryHit）。
// directive が無いターンは、キューを使い切った（queueDone、終了挨拶）ときだけ検査しない。キューが読めなかったときは検査する。
// 直前の質問が逆質問のターンは、学生の質問への答え（「健康診断があります」）を消さないよう、最後の問いかけの文から
// 後ろと、答えの中の問いかけの文だけを検査し（reverseHitAt）、差し替えるときは差別質問の始まりから後ろを差し替える。
// 質問の記録にも答えは含めない。
// 当たったら1回だけ再生成し、それでも当たる（再生成に失敗した・本文が空の）ときは定型の質問に差し替える。
// 文が変わったら、質問の記録（question_text）を実際に聞いた文にする。記録に失敗したら2つ目の戻り値が false（面接は続ける）。
// 深掘りは再生成せず、定型の追質問にする。深掘りの質問文の保存は saveFollowUpQuestionText が行う。
// 返す文は伏字の記号を除いたもの（呼び出し側の StripTokens と同じ）で、記録する文と一致させる。
func (s *InterviewService) guardAIText(d *questionDirective, queueDone bool, answer, text string, regenerate func() (string, error)) (string, bool) {
	hit := func(t string) bool {
		if d != nil && d.afterReverseQuestion {
			return reverseHitAt(t, answer) >= 0
		}
		return discriminatoryHit(t, answer)
	}
	asks := directiveAsksQuestion(d) || (d == nil && !queueDone)
	if !asks || !hit(text) {
		return text, true
	}
	if d != nil && d.IsDeepening {
		return keepReverseAnswer(d, answer, text, deepeningFallbackQuestion(answer)), true
	}
	out, asked := "", ""
	if again, err := regenerate(); err == nil {
		if again = piimask.StripTokens(again); strings.TrimSpace(again) != "" && !hit(again) {
			out, asked = again, again
			if d != nil && d.afterReverseQuestion {
				_, asked = splitReverseTail(again)
			}
		}
	}
	if out == "" {
		if d == nil {
			return genericFallbackQuestion, true
		}
		asked = fallbackQuestion(d)
		out = keepReverseAnswer(d, answer, text, asked)
	}
	return out, s.saveAskedQuestionText(d, asked)
}

// keepReverseAnswer は逆質問のあとのターンなら、学生の質問への答えを残し、差別質問の始まり（無ければ最後の問いかけ）から後ろを q にする。
func keepReverseAnswer(d *questionDirective, answer, text, q string) string {
	if d == nil || !d.afterReverseQuestion {
		return q
	}
	t := strings.TrimSpace(piimask.StripTokens(text))
	cut := reverseHitAt(t, answer)
	if cut < 0 {
		head, _ := splitReverseTail(t)
		cut = len(head)
	}
	return t[:cut] + q
}

// saveAskedQuestionText は質問の記録を実際に聞いた文（逆質問のあとは、学生の質問への答えを除いた問いかけ）にする。
// 記録が無い・同じ文なら何もしない。失敗したら false。
func (s *InterviewService) saveAskedQuestionText(d *questionDirective, asked string) bool {
	if d == nil || d.state == nil || s.questionStateRepo == nil || d.state.QuestionText == asked {
		return true
	}
	d.state.QuestionText = asked
	if err := s.questionStateRepo.Update(d.state); err != nil {
		log.Printf("[Interview] update asked question text state=%d: %v", d.state.ID, err)
		return false
	}
	return true
}

// selfIntroFallbackQuestion は冒頭（自己紹介・志望動機）の質問を差し替えるときの定型文。
const selfIntroFallbackQuestion = "簡単に自己紹介と、志望された理由を教えてください。"

// fallbackQuestion は差別質問を差し替えるときの定型の質問。質問キューの文がそのまま聞ける質問
// （軸スロットの定型質問・企業のカスタム質問など）で検査を通るならそれを使い、出題の狙いを保つ。
// 標準トピックはトピック名しか持たないので、冒頭は自己紹介の定型文、それ以外は軸なしの定型質問にする。
func fallbackQuestion(d *questionDirective) string {
	switch {
	case d.Source == questionSourceTopic && d.Category == interviewTopics[0]:
		return selfIntroFallbackQuestion
	case d.Source != questionSourceTopic && strings.TrimSpace(d.Text) != "" && !ContainsDiscriminatoryQuestion(d.Text):
		return d.Text
	default:
		return genericFallbackQuestion
	}
}

// deepeningFallbackQuestion は深掘りを差し替えるときの定型の追質問。学生の回答の断片を含めない
// （BuildFollowUpQuestionText は回答の先頭を引用するので、伏字を通らない読み上げ・表示へ出さない）。
func deepeningFallbackQuestion(answer string) string {
	if q, _ := STARFollowUpQuestion(answer); q != "" {
		return q
	}
	return genericFollowUpQuestion
}

// genericFollowUpQuestion は深掘りの差し替えに使う、回答の断片を含まない定型の追質問。
const genericFollowUpQuestion = "先ほどのお話について、あなた自身の役割や取った行動を、もう少し具体的に教えてください。"

// stripInferredTendency は brief から LLM 推定の「重視傾向」行を除く。
// 人物像は相対評価の推定値で企業の公式な要件ではないため、軸スロットの質問・追質問に事実として渡さない。
func stripInferredTendency(brief string) string {
	lines := strings.Split(brief, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "重視傾向:") {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, "\n")
}

// axisKeyOf は質問指示の軸キー。directive が nil なら空。
func axisKeyOf(d *questionDirective) string {
	if d == nil {
		return ""
	}
	return d.TargetAxis
}

// genericFallbackQuestion は差別質問検査を2回通らなかったときに使う、軸なしの定型質問。
const genericFallbackQuestion = "これまでの経験の中で、特に力を入れて取り組んだことと、その中でのあなたの役割を教えてください。"
