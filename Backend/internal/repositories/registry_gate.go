package repositories

import (
	"Backend/internal/config"
	"Backend/internal/models"
)

// 登記照合による企業の表示ゲート（SOCAIAGENT-617）。
//
// COMPANY_REGISTRY_GATE を有効にすると、学生向けの企業一覧・詳細・マッチングの候補・マッチング結果・お気に入りを、
// 登記と照合できた企業（registry_status = verified）だけに絞る。外国会社等（foreign）と未照合（unverified）は出さない。
// 管理画面の一覧・集計は絞らない（照合できていない企業を把握して是正するため）。
// 無効（既定）のときは条件を足さないので、今と同じ表示になる。

// registryGateWhere は companies を直接引くクエリに足す条件と値。ゲートが無効なら ok=false。
func registryGateWhere() (query string, value string, ok bool) {
	if !config.CompanyRegistryGateEnabled() {
		return "", "", false
	}
	return "companies.registry_status = ?", models.RegistryStatusVerified, true
}

// registryGateExistsSQL は、companyIDColumn の企業が登記照合済みであることを要求する条件。ゲートが無効なら空文字。
// companyIDColumn は呼び出し元がコード内のリテラルで渡す（外部入力を渡さない）。テーブル名つきで渡すこと。
func registryGateExistsSQL(companyIDColumn string) string {
	if !config.CompanyRegistryGateEnabled() {
		return ""
	}
	return "EXISTS (SELECT 1 FROM companies rg WHERE rg.id = " + companyIDColumn +
		" AND rg.registry_status = '" + models.RegistryStatusVerified + "')"
}

// registryGateAnd は生の SQL の WHERE に続けて書く「 AND <条件>」。ゲートが無効なら空文字。
func registryGateAnd(companyIDColumn string) string {
	if gate := registryGateExistsSQL(companyIDColumn); gate != "" {
		return " AND " + gate
	}
	return ""
}
