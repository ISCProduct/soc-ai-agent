-- 希望への適合の判定に使った値（職種 ID・企業の業種・都道府県）を、判定と一緒に保存する（SOCAIAGENT-977）。
--
-- 形式: job=<職種ID>[,industry=<企業の業種>][,location=<都道府県>]。段で並べた行は常に job= を持つ（未選択は job=0）。
-- 段で並べない行は空。既存行は空のまま（判定時の企業情報は復元できないため埋めない。表示では理由を付けず、再計算で埋まる）。
-- 表示では、判定時の職種がいまと違う判定を出さず、理由文はこの値で作る（判定と理由を同じ時点に揃える）。
--
-- 末尾への列追加だけにして INSTANT で終わらせる（AFTER を付けると表の作り直しになる）。
ALTER TABLE user_company_matches
  ADD COLUMN preference_basis VARCHAR(255) NOT NULL DEFAULT '';
