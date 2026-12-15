-- SOCAIAGENT-1000: 比率が分からない子会社に自動で入れていた 100% を空（NULL）に戻す。
--
-- 対象は「AI 取得の保存経路が補った 100%」だけ。その経路（UpsertCapitalRelation）は出典の列を書かないため、
-- 出典の列がすべて既定値のまま（legacy・出典の URL/題名/位置/抜き出し/日付が空・取込ID なし）の
-- capital_subsidiary で ratio = 100 の行に限る。次の行は触らない。
--   - 確認済み・出典つきの行（verification_status / source_type が legacy 以外、または出典の列に値がある）
--   - CSV 取込の行（data_import_id がある）
--   - シードの行（有価証券報告書などで裏取りした比率）。説明の末尾「（出所: 公開情報）」と、
--     シード一覧（internal/models/seed_company_relations.go）の親子の法人番号の両方で除外する。
--     一覧と下の法人番号の組がずれると TestClearDefaultSubsidiaryRatio_ExcludesSeedRows が落ちる。
-- AI が比率 100 を返して保存した行も区別できないため空に戻る。出典のない比率は出さない方針に合わせる。
--
-- down で正確に 100 へ戻せるよう、空にした行の id を控えのテーブルに残す（残す理由は down を参照）。
CREATE TABLE IF NOT EXISTS `company_relation_default_ratio_backup` (
  `relation_id` bigint unsigned NOT NULL,
  PRIMARY KEY (`relation_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO `company_relation_default_ratio_backup` (`relation_id`)
SELECT relation_row.`id`
FROM `company_relations` AS relation_row
LEFT JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
LEFT JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`ratio` = 100
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）')
  AND (COALESCE(parent.`corporate_number`, ''), COALESCE(child.`corporate_number`, '')) NOT IN (
      ('1180301018771', '7180301018923'),
      ('3180301014273', '5180301014305'),
      ('7010401022916', '7010601022674'),
      ('4010001073486', '6010001008770'),
      ('4010001073486', '8010001000016'),
      ('7010001034964', '9010601029263'),
      ('1010001034730', '3010401099784'),
      ('8011001058176', '3180001032055'),
      ('9010601021385', '6010601062093'),
      ('9010601021385', '2011101056358'),
      ('9010601021385', '6010601032609'),
      ('9010601021385', '4010001012386'),
      ('9010601021385', '7010001130664'),
      ('9010601021385', '9020001021753')
  );

UPDATE `company_relations` AS relation_row
JOIN `company_relation_default_ratio_backup` AS backup_row
  ON backup_row.`relation_id` = relation_row.`id`
SET relation_row.`ratio` = NULL;
