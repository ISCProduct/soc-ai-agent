package models

// ChatPreference はチャット診断／プロフィールから読んだ希望条件（SOCAIAGENT-850）。
// 職種は conversation_contexts.job_category_ids 側。ここは分野と勤務地。
type ChatPreference struct {
	DesiredIndustryName string
	DesiredLocation     string
}
