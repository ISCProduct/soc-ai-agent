ALTER TABLE `user_application_statuses`
  DROP KEY `idx_uas_result_disclosure`,
  DROP COLUMN `status_updated_at_before_result`,
  DROP COLUMN `status_before_result`,
  DROP COLUMN `result_disclose_at`;
