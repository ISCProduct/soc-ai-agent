ALTER TABLE `conversation_contexts`
  DROP COLUMN `desired_location`,
  ALGORITHM=INPLACE, LOCK=NONE;

ALTER TABLE `user_company_matches`
  ADD INDEX `idx_ucm_user_session_rank` (
    `user_id`, `session_id`, `match_score` DESC, `match_tie_key`, `company_id`, `id`
  ),
  DROP INDEX `idx_ucm_user_session_pref_rank`,
  DROP COLUMN `location_matched`,
  DROP COLUMN `industry_matched`,
  DROP COLUMN `preference_matched`,
  ALGORITHM=INPLACE, LOCK=NONE;
