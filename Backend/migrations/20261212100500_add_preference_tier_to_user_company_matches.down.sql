ALTER TABLE user_company_matches
  ADD INDEX idx_ucm_user_session_rank (
    user_id, session_id, match_score DESC, match_tie_key, company_id, id
  ),
  DROP INDEX idx_ucm_user_session_pref_rank,
  DROP COLUMN preference_checks,
  DROP COLUMN preference_tier;
