-- 希望（職種・分野・勤務地）一致を推薦並びの第一キーにする（SOCAIAGENT-850）。
-- 志向スコア（match_score）はそのまま。希望一致企業を先に出し、その中を志向の近さで並べる。
ALTER TABLE `user_company_matches`
  ADD COLUMN `preference_matched` TINYINT(1) NOT NULL DEFAULT 0 AFTER `job_matched`,
  ADD COLUMN `industry_matched` TINYINT(1) NOT NULL DEFAULT 0 AFTER `preference_matched`,
  ADD COLUMN `location_matched` TINYINT(1) NOT NULL DEFAULT 0 AFTER `industry_matched`,
  ADD INDEX `idx_ucm_user_session_pref_rank` (
    `user_id`, `session_id`, `preference_matched` DESC, `match_score` DESC, `match_tie_key`, `company_id`, `id`
  ),
  DROP INDEX `idx_ucm_user_session_rank`,
  ALGORITHM=INPLACE, LOCK=NONE;

-- チャット診断で拾った希望勤務地（自由記述から。空は未設定）。
ALTER TABLE `conversation_contexts`
  ADD COLUMN `desired_location` VARCHAR(100) NOT NULL DEFAULT '' AFTER `job_category_ids`,
  ALGORITHM=INPLACE, LOCK=NONE;
