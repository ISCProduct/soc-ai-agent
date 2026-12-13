-- 推薦を「希望への適合の段 → 志向の近さ」の順に並べる（SOCAIAGENT-850）。
--
-- preference_tier: 3=希望に合う、2=希望を確かめられない、1=希望の条件外、0=希望なし（従来の並び）。
-- 1セッションのうち計算対象の企業はすべて 0 か、すべて 1〜3。計算対象外の企業は 0。既存の行は 0 なので並びは変わらない。
-- preference_checks: 項目ごとの判定（例: job=met,industry=unknown,location=unmet）。表示用。
-- 課金・プラン・掲載優先度は使わない。
--
-- 末尾への列追加だけにして INSTANT で終わらせる（AFTER を付けると表の作り直しになる）。
-- 並び用の索引は 20261213140200 で別に足す。
ALTER TABLE user_company_matches
  ADD COLUMN preference_tier TINYINT NOT NULL DEFAULT 0,
  ADD COLUMN preference_checks VARCHAR(64) NOT NULL DEFAULT '';
