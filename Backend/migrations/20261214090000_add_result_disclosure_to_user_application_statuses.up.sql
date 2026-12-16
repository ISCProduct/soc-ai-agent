-- 不採用の結果に公開日時を持たせる（SOCAIAGENT-911）。
-- 企業が不合格にしたら status は rejected にするが、result_disclose_at までは学生に
-- status_before_result（不合格にする前の状態）を見せる。公開の通知を出したら before 側は空にする。
ALTER TABLE `user_application_statuses`
  ADD COLUMN `result_disclose_at` datetime(3) NULL,
  ADD COLUMN `status_before_result` varchar(50) NULL,
  ADD COLUMN `status_updated_at_before_result` datetime(3) NULL,
  ADD KEY `idx_uas_result_disclosure` (`status`, `result_disclose_at`);
