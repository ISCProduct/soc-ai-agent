-- 公開根拠を追跡できる関係データをCSVから取り込む（企業データ整備）。
-- 既存行は legacy として扱い、関係の有効状態は変更しない。
ALTER TABLE `company_relations`
  ADD COLUMN `source_type` varchar(32) NOT NULL DEFAULT 'legacy' AFTER `description`,
  ADD COLUMN `source_url` varchar(500) NOT NULL DEFAULT '' AFTER `source_type`,
  ADD COLUMN `source_title` varchar(255) NOT NULL DEFAULT '' AFTER `source_url`,
  ADD COLUMN `source_as_of` date DEFAULT NULL AFTER `source_title`,
  ADD COLUMN `source_fetched_at` datetime(3) DEFAULT NULL AFTER `source_as_of`,
  ADD COLUMN `verification_status` varchar(16) NOT NULL DEFAULT 'legacy' AFTER `source_fetched_at`;
