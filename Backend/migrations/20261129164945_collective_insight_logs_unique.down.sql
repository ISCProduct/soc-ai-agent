ALTER TABLE `collective_insight_logs`
  DROP KEY `uniq_collective_insight_logs_action`,
  DROP COLUMN `uniq_key`;
