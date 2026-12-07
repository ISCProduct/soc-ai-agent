-- 確認済み関係に、出典資料内の位置と直接の根拠記述を保存する。
ALTER TABLE `company_relations`
  ADD COLUMN `source_locator` varchar(255) NOT NULL DEFAULT '' AFTER `source_title`,
  ADD COLUMN `source_excerpt` text AFTER `source_locator`;
