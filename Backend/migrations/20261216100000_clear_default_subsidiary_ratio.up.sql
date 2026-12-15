-- SOCAIAGENT-1000: 比率が分からない子会社に自動で入れていた 100% を空（NULL）に戻す。
--
-- 対象は「AI 取得の保存経路が補った 100%」だけ。その経路（UpsertCapitalRelation）は出典の列を書かないため、
-- 出典の列が既定値のまま（legacy・URL/抜き出し/位置が空・取込ID なし）の capital_subsidiary で ratio = 100 の行に限る。
-- 次の行は触らない。
--   - 確認済み・出典つきの行（verification_status / source_type が legacy 以外、または出典 URL・抜き出しがある）
--   - CSV 取込の行（data_import_id がある）
--   - 有価証券報告書に基づくシードの行（description が「（出所: 公開情報）」で終わる。NTT データグループ 6 社など）
-- AI が比率 100 を返して保存した行も区別できないため空に戻る。出典のない比率は出さない方針に合わせる。
--
-- down で正確に 100 へ戻せるよう、空にした行の id を控えのテーブルに残す。
CREATE TABLE IF NOT EXISTS `company_relation_default_ratio_backup` (
  `relation_id` bigint unsigned NOT NULL,
  PRIMARY KEY (`relation_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO `company_relation_default_ratio_backup` (`relation_id`)
SELECT `id`
FROM `company_relations`
WHERE `relation_type` = 'capital_subsidiary'
  AND `ratio` = 100
  AND `source_type` = 'legacy'
  AND `verification_status` = 'legacy'
  AND `source_url` = ''
  AND `source_locator` = ''
  AND (`source_excerpt` IS NULL OR `source_excerpt` = '')
  AND `data_import_id` = ''
  AND (`description` IS NULL OR `description` NOT LIKE '%（出所: 公開情報）');

UPDATE `company_relations` AS relation_row
JOIN `company_relation_default_ratio_backup` AS backup_row
  ON backup_row.`relation_id` = relation_row.`id`
SET relation_row.`ratio` = NULL;
