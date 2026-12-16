-- SOCAIAGENT-1001: 説明が書き換わって列ではシードと分からなくなった資本関係を、シード一覧どおりの説明・比率に戻す。
--
-- 以前の AI 取得の保存（UpsertCapitalRelation）は、シードの行の説明と比率も書き換えていた。説明の末尾
-- 「（出所: 公開情報）」が消えた行は、出典の無い推定（SourceRank 0）とみなされ、API が比率を返さない。
-- 末尾だけを付け直すと、AI の説明・比率に公開情報の出典が付いてしまうので、シード一覧
-- （internal/models/seed_company_relations.go の SeedCapitalRelations）が保存する説明と比率に戻す。
--
-- 対象は、親子の法人番号と種別がシード一覧に当たり、説明がシードの末尾で終わらない、論理削除されていない行のうち、
-- 出典の列がすべて既定値のままの行（20261216100000 が「推定」とみなす条件と同じ）だけ。
-- 出典つき・確認済み・CSV 取込の行（EDINET の取り込みを含む）は書き換えない。
-- シード一覧と下の値がずれると TestRestoreSeedCapitalRelations_MatchesSeedList が落ちる。
--
-- down で戻した行だけを元の説明・比率に戻せるよう、控えのテーブルに残す（SOCAIAGENT-1000 の 20261216100000 と同じ方式）。
CREATE TABLE IF NOT EXISTS `company_relation_seed_restore_backup` (
  `relation_id` bigint unsigned NOT NULL,
  `old_description` text,
  `old_ratio` double DEFAULT NULL,
  `seed_description` text NOT NULL,
  `seed_ratio` double NOT NULL,
  PRIMARY KEY (`relation_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, 'トヨタ自動車の完全子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '1180301018771' AND child.`corporate_number` = '7180301018923'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '豊田自動織機の子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '3180301014273' AND child.`corporate_number` = '5180301014305'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, 'NECの連結子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '7010401022916' AND child.`corporate_number` = '7010601022674'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, 'MUFGグループの連結子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '4010001073486' AND child.`corporate_number` = '6010001008770'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, 'MUFGグループの連結子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '4010001073486' AND child.`corporate_number` = '8010001000016'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, 'ヤマトホールディングスグループの子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '7010001034964' AND child.`corporate_number` = '9010601029263'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '内田洋行の子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '1010001034730' AND child.`corporate_number` = '3010401099784'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, 'パーソルホールディングスグループの子会社（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '8011001058176' AND child.`corporate_number` = '3180001032055'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385' AND child.`corporate_number` = '6010601062093'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385' AND child.`corporate_number` = '2011101056358'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385' AND child.`corporate_number` = '6010601032609'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385' AND child.`corporate_number` = '4010001012386'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）', 100
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385' AND child.`corporate_number` = '7010001130664'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

INSERT IGNORE INTO `company_relation_seed_restore_backup` (`relation_id`, `old_description`, `old_ratio`, `seed_description`, `seed_ratio`)
SELECT relation_row.`id`, relation_row.`description`, relation_row.`ratio`, '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合45%、2025年3月31日現在）（出所: 公開情報）', 45
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385' AND child.`corporate_number` = '9020001021753'
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = ''
  AND (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）');

UPDATE `company_relations` AS relation_row
JOIN `company_relation_seed_restore_backup` AS backup_row
  ON backup_row.`relation_id` = relation_row.`id`
SET relation_row.`description` = backup_row.`seed_description`,
    relation_row.`ratio` = backup_row.`seed_ratio`
WHERE (relation_row.`description` IS NULL OR relation_row.`description` NOT LIKE '%（出所: 公開情報）')
  AND relation_row.`deleted_at` IS NULL
  AND relation_row.`source_type` = 'legacy'
  AND relation_row.`verification_status` = 'legacy'
  AND relation_row.`source_url` = ''
  AND relation_row.`source_title` = ''
  AND relation_row.`source_locator` = ''
  AND (relation_row.`source_excerpt` IS NULL OR relation_row.`source_excerpt` = '')
  AND relation_row.`source_as_of` IS NULL
  AND relation_row.`source_fetched_at` IS NULL
  AND relation_row.`data_import_id` = '';
