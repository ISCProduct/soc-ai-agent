package interview

import (
	"Backend/internal/models"
	"context"
	"fmt"
	"slices"
	"strings"
)

func (s *InterviewService) advanceQuestionPlan(
	ctx context.Context,
	session *models.InterviewSession,
	companyID uint,
	position, companyName, userAnswer string,
	isStart bool,
) (*questionDirective, error) {
	// companyID==0（WEB検索・手入力企業でDB未登録）でも標準トピック・深掘り機構は動かす。
	// カスタム質問取得のみ内部で companyID==0 をガードして空を返す（#881）。
	if s.questionStateRepo == nil {
		return nil, nil
	}

	if err := s.persistInterviewContext(session, companyID, position, companyName); err != nil {
		return nil, err
	}

	count, err := s.questionStateRepo.CountBySessionID(session.ID)
	if err != nil {
		return nil, err
	}
	totalQuestions := int(count)
	if count == 0 {
		customQuestions := s.fetchCustomQuestions(companyID, position)
		// 調査結果の読み取りに失敗しても質問キューは作る（候補なしか、今回のセッション限りの候補で続ける）。
		hints := s.confirmedResearchQuestions(ctx, companyName, position, companyQuestionHintsFromContext(ctx))
		axes := s.selectInterviewAxes(companyID, position)
		queue := BuildQuestionQueueWithAxes(session.ID, customQuestions, axes, questionSourceAIResearch, hints)
		totalQuestions = len(queue)
		if err := s.questionStateRepo.CreateBatch(queue); err != nil {
			return nil, err
		}
	}

	afterReverse := false
	if !isStart && strings.TrimSpace(userAnswer) != "" {
		if asked, err := s.questionStateRepo.FindLatestAsked(session.ID); err != nil {
			return nil, err
		} else if asked != nil {
			// 標準トピックの逆質問とその深掘りだけ。企業の質問はカテゴリを自由に付けられるので含めない（directiveAsksQuestion と同じ）
			afterReverse = asked.Category == reverseQuestionTopic && asked.CompanyQuestionID == nil
			asked.Status = questionStatusAnswered
			if err := s.questionStateRepo.Update(asked); err != nil {
				return nil, err
			}

			if shouldDeepen(userAnswer, asked.Depth, s.skipScoreThreshold) {
				// 追質問の文は面接官の応答を作る1回の呼び出しで作る（ここで別に LLM を呼ぶと、
				// ターンの応答が1往復ぶん遅れる）。ここでは狙いの定型文だけ置き、実際の発話で上書きする。
				followUpText := BuildFollowUpQuestionText(asked.QuestionText, userAnswer)
				parentID := asked.ID
				followUp := &models.InterviewQuestionState{
					SessionID:         session.ID,
					Source:            questionSourceFollowUp,
					Category:          asked.Category,
					CompanyQuestionID: asked.CompanyQuestionID,
					TargetAxis:        asked.TargetAxis,
					QuestionText:      followUpText,
					Status:            questionStatusAsked,
					ParentStateID:     &parentID,
					Depth:             asked.Depth + 1,
					SortOrder:         asked.SortOrder,
				}
				if err := s.questionStateRepo.Create(followUp); err != nil {
					return nil, err
				}
				d := &questionDirective{
					afterReverseQuestion: afterReverse,
					Text:                 followUpText,
					Source:               questionSourceFollowUp,
					Category:             asked.Category,
					CompanyQuestionID:    asked.CompanyQuestionID,
					TargetAxis:           derefAxis(asked.TargetAxis),
					IsDeepening:          true,
					TotalQuestions:       totalQuestions + 1,
					DeepeningFocus:       deepeningFocus(userAnswer),
					DeepeningOf:          asked.QuestionText,
					followUpState:        followUp,
				}
				// 軸を含むキューでは、深掘りでもプロンプトの進行表示を実キューに合わせる（軸の無いキューは nil のまま）
				if all, err := s.questionStateRepo.FindBySessionID(session.ID); err == nil {
					d.Plan, d.PlanPosition, d.PendingQuestions = describeQueue(all, slices.IndexFunc(all, func(st models.InterviewQuestionState) bool { return st.ID == asked.ID }))
				}
				return d, nil
			}
		}
	}

	states, err := s.questionStateRepo.FindBySessionID(session.ID)
	if err != nil {
		return nil, err
	}
	totalQuestions = len(states)
	nextIdx := slices.IndexFunc(states, func(st models.InterviewQuestionState) bool { return st.Status == questionStatusPending })
	if nextIdx < 0 {
		return nil, nil
	}
	next := &states[nextIdx]
	next.Status = questionStatusAsked
	if err := s.questionStateRepo.Update(next); err != nil {
		return nil, err
	}
	d := &questionDirective{
		afterReverseQuestion: afterReverse,
		Text:                 next.QuestionText,
		Source:               next.Source,
		Category:             next.Category,
		CompanyQuestionID:    next.CompanyQuestionID,
		TargetAxis:           derefAxis(next.TargetAxis),
		TotalQuestions:       totalQuestions,
		state:                next,
	}
	d.Plan, d.PlanPosition, d.PendingQuestions = describeQueue(states, nextIdx)
	return d, nil
}

func derefAxis(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// describeQueue は軸スロットを含むキューについて、実際の出題順のトピック名・現在位置（1始まり）・
// 残りの未実施数を返す。軸スロットが無いキューは標準5トピックのままなので nil を返す。
// 深掘り（follow_up）は数えない。
func describeQueue(states []models.InterviewQuestionState, current int) (plan []string, position, pending int) {
	if !slices.ContainsFunc(states, func(st models.InterviewQuestionState) bool { return st.Source == questionSourceAxis }) {
		return nil, 0, 0
	}
	for i, st := range states {
		if st.Source == questionSourceFollowUp {
			continue
		}
		switch st.Source {
		case questionSourceAxis:
			plan = append(plan, axisTopicName)
		case questionSourceTopic:
			plan = append(plan, st.Category)
		default:
			plan = append(plan, "企業別質問")
		}
		if i == current {
			position = len(plan)
		}
		if st.Status == questionStatusPending && i != current {
			pending++
		}
	}
	return plan, position, pending
}

func (s *InterviewService) persistInterviewContext(session *models.InterviewSession, companyID uint, position, companyName string) error {
	if companyID == 0 {
		return nil
	}
	changed := false
	if session.CompanyID != companyID {
		session.CompanyID = companyID
		changed = true
	}
	if position != "" && session.Position != position {
		session.Position = position
		changed = true
	}
	if companyName != "" && session.CompanyName != companyName {
		session.CompanyName = companyName
		changed = true
	}
	if !changed {
		return nil
	}
	return s.sessionRepo.Update(session)
}

// deepeningFocus は深掘りで引き出す STAR の要素を指示する。
//
// 欠けている要素を明示して、追質問の狙いを固定する（#794）。
// 指定しないと、成果が語られていない回答にも「きっかけ」を聞き返すことがある。
func deepeningFocus(userAnswer string) string {
	if _, missing := STARFollowUpQuestion(userAnswer); missing != "" {
		label := STARLabel(missing)
		return fmt.Sprintf("直前の回答には「%s」が含まれていません。「%s」を引き出す質問にしてください。", label, label)
	}
	return ""
}
