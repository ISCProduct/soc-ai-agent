-- 集合知ログの viewed 以外を (anonymous_user_id, company_id, action_type) で一意にする（SOCAIAGENT-737）
--
-- MySQLは部分UNIQUEインデックスを直接サポートしないため、viewed では NULL になる生成列を使い、
-- 「NULLは重複可・非NULLはUNIQUE」というMySQLのインデックス挙動を利用する（000014 と同じ方式）。
-- 重複行の削除は直前のマイグレーションで済ませてある。
ALTER TABLE `collective_insight_logs`
  ADD COLUMN `uniq_key` VARCHAR(160) GENERATED ALWAYS AS (
    IF(`action_type` = 'viewed', NULL, CONCAT(`anonymous_user_id`, '|', `company_id`, '|', `action_type`))
  ) STORED,
  ADD UNIQUE KEY `uniq_collective_insight_logs_action` (`uniq_key`);
