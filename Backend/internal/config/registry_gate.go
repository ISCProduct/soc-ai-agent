package config

// 登記照合による企業の表示ゲート（SOCAIAGENT-617）。

// CompanyRegistryGateEnabled は、学生向けの企業一覧・詳細・マッチングを登記照合済み（registry_status=verified）の
// 企業だけに絞るか。既定は無効（学生に見える企業は今と変わらない）。照合の日次ジョブで状態がそろってから有効にする。
// 無効に戻せば、すぐ従来どおりの表示に戻る（照合の状態の列は残る）。
func CompanyRegistryGateEnabled() bool { return boolEnv("COMPANY_REGISTRY_GATE", false) }

// RegistryVerifyDailyLimit は、照合の日次ジョブが1回に国税庁へ問い合わせる企業の上限。既定300。
// 国税庁の法人番号システム Web-API は1秒に1回なので、300件で5分ほどで終わる。
func RegistryVerifyDailyLimit() int { return getIntOrDefault("REGISTRY_VERIFY_DAILY_LIMIT", 300) }
