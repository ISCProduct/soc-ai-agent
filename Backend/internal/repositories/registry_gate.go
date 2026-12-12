package repositories

import (
	"Backend/internal/config"
	"Backend/internal/models"

	"gorm.io/gorm"
)

// 登記照合による企業の表示ゲート（SOCAIAGENT-617）。
//
// COMPANY_REGISTRY_GATE を有効にすると、学生向けの経路を登記と照合できた企業（registry_status = verified）だけに絞る。
// 外国会社等（foreign）と未照合（unverified）は出さない。管理画面の一覧・集計は絞らない（照合できていない企業を
// 把握して是正するため）。無効（既定）のときは条件を足さないので、今と同じ表示になる。
// 対象の経路の一覧は docs/wiki/company-registry-gate.md にある（経路を足したら wiki と registry_gate_test.go も直す）。
//
// 部品は、条件をどこに書くかで分かれる（名前の末尾がそろえてある）。
//   - companies を直接引く gorm のクエリ: registryGateWhere（値を ? で渡す）/ withRegistryGate・registryGateScope（alias を渡す）
//   - 企業 ID の列を持つクエリ（EXISTS で相関させる）: registryGateExistsSQL / registryGateExistsAndSQL / registryGateExistsScope
//   - 生の SQL の中で企業の別名に条件を書く: registryGateSQL / registryGateAndSQL（alias を渡す）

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

// registryGateExistsAndSQL は生の SQL の WHERE に続けて書く「 AND EXISTS (...)」。ゲートが無効なら空文字。
// 引数は企業 ID の列（テーブル名つき）。企業の別名を渡す registryGateAndSQL と取り違えないこと。
func registryGateExistsAndSQL(companyIDColumn string) string {
	if gate := registryGateExistsSQL(companyIDColumn); gate != "" {
		return " AND " + gate
	}
	return ""
}

// registryGateSQL は、alias の企業（companies の別名。例 "companies" / "c"）が登記照合済みであることの条件。
// ゲートが無効なら空文字。alias は呼び出し元がコード内のリテラルで渡す。
func registryGateSQL(alias string) string {
	if !config.CompanyRegistryGateEnabled() {
		return ""
	}
	return alias + ".registry_status = '" + models.RegistryStatusVerified + "'"
}

// withRegistryGate は、gorm のクエリにゲートの条件を足す（無効なら何もしない）。
func withRegistryGate(q *gorm.DB, alias string) *gorm.DB {
	if cond := registryGateSQL(alias); cond != "" {
		return q.Where(cond)
	}
	return q
}

// registryGateAndSQL は生の SQL の条件に続けて書く「 AND <alias の企業が照合済み>」。ゲートが無効なら空文字。
// 引数は企業の別名（例 "companies" / "c"）。企業 ID の列を渡す registryGateExistsAndSQL と取り違えないこと。
func registryGateAndSQL(alias string) string {
	if cond := registryGateSQL(alias); cond != "" {
		return " AND " + cond
	}
	return ""
}

// registryGateScope は gorm の Scopes に渡す形のゲート（companies を直接引くクエリ向け）。
func registryGateScope(alias string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB { return withRegistryGate(q, alias) }
}

// registryGateExistsScope は gorm の Scopes に渡す形のゲート（企業 ID の列を持つクエリ向け）。
func registryGateExistsScope(companyIDColumn string) func(*gorm.DB) *gorm.DB {
	return func(q *gorm.DB) *gorm.DB {
		if gate := registryGateExistsSQL(companyIDColumn); gate != "" {
			return q.Where(gate)
		}
		return q
	}
}
