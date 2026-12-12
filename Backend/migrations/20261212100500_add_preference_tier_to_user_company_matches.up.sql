-- 推薦を「希望への適合の段 → 志向の近さ」の順に並べる（SOCAIAGENT-850）。
--
-- preference_tier: 3=希望に合う、2=希望を確かめられない、1=希望の条件外、0=希望なし（従来の並び）。
-- 1セッションの行はすべて 0 か、すべて 1〜3 のどちらか。既存の行は 0 なので並びは変わらない。
-- preference_checks: 項目ごとの判定（例: job=met,industry=unknown,location=unmet）。表示用。
-- 課金・プラン・掲載優先度は使わない。
--
-- 並び（matchrank.OrderSQL）の先頭に preference_tier が入るので、索引も先頭に足して filesort を避ける。
ALTER TABLE user_company_matches
  ADD COLUMN preference_tier TINYINT NOT NULL DEFAULT 0 AFTER job_matched,
  ADD COLUMN preference_checks VARCHAR(64) NOT NULL DEFAULT '' AFTER preference_tier,
  ADD INDEX idx_ucm_user_session_pref_rank (
    user_id, session_id, preference_tier DESC, match_score DESC, match_tie_key, company_id, id
  ),
  DROP INDEX idx_ucm_user_session_rank;
