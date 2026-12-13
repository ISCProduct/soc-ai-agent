-- 推薦一覧の並び（matchrank.OrderSQL: preference_tier DESC, match_score DESC, ...）を索引の順で読む（SOCAIAGENT-850）。
--
-- 旧索引 idx_ucm_user_session_rank は消さない。MATCHING_PREFERENCE_TIER=off（切り戻し）と、
-- 推薦一覧以外で上位を読むところ（matchrank.LegacyOrderSQL: 品質チェック・分析・メール）が使う。
ALTER TABLE user_company_matches
  ADD INDEX idx_ucm_user_session_pref_rank (
    user_id, session_id, preference_tier DESC, match_score DESC, match_tie_key, company_id, id
  );
