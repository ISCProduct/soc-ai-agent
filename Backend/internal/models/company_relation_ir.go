package models

// 企業の IR・プレスリリースから取り込んだ資本関係（SOCAIAGENT-1002）。
const (
	// RelationSourceIR / RelationSourcePressRelease は IR ページ・プレスリリース由来の source_type。
	// 相関図（SOCAIAGENT-1003）はこの値の許可リストで比率を表示する。
	RelationSourceIR           = "ir"
	RelationSourcePressRelease = "press_release"
	// RelationVerificationUnverified は人が確認していない値の verification_status。
	RelationVerificationUnverified = "unverified"
)

// IsUnverifiedIR は IR・プレスリリースから取り込んだ未確認の行かを返す。
// IR の取り込みは自分の以前の値だけを更新し、ほかの出典のある行（確認済み・EDINET・シード・取込）は書き換えない。
func (r CompanyRelation) IsUnverifiedIR() bool {
	return (r.SourceType == RelationSourceIR || r.SourceType == RelationSourcePressRelease) &&
		r.SourceRank() < 2 && r.DataImportID == ""
}
