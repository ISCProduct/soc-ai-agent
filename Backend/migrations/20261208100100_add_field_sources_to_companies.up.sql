-- 企業フィールドごとの取得元(gbizinfo/houjin_bangou/edinet/website/ai)。SOCAIAGENT-825
-- 例: {"employee_count":"gbizinfo","culture":"ai"}。キーが無い項目は取得元不明。
ALTER TABLE `companies` ADD COLUMN `field_sources` JSON NULL;
