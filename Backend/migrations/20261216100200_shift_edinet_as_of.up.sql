-- SOCAIAGENT-1001: EDINET 由来の文章・数字の基準日（as_of）を1日進める。
--
-- EDINET の取り込み（crawl_edinet.go）は、事業年度末を JST の0時の時刻で作って DATE の列に書いていた。
-- DB 接続は loc=Local で、本番・staging のコンテナは TZ を設定しておらず UTC で動くため、
-- 「2025-03-31 00:00 JST」は「2025-03-30 15:00 UTC」に直されて 2025-03-30（1日前）として保存されている。
-- 取り込みは Local の0時で作るように直したので、過去に入った値をここで1日進めて新しい値とそろえる。
--
-- 対象は source_type = 'edinet' で as_of のある行のうち、1日進めると月末になる行だけ（EDINET 由来の as_of を書くのは
-- crawl_edinet.go だけ）。決算日（事業年度末）はほとんどが月末なので、TZ=JST で正しく月末に入っていた行はずらさない。
-- 月末以外が決算日の会社の値は直らない（docs/wiki/migrations.md）。
-- 更新は「控えの値の前日のままの行」を控えの値にするだけなので、二重に当てても +2 日にはならない。
-- down で同じ行だけを戻せるよう、控えのテーブルに行と進めた後の値を残す（20261216100000 と同じ方式）。
CREATE TABLE IF NOT EXISTS `company_edinet_as_of_shift_backup` (
  `source_table` varchar(32) NOT NULL,
  `row_id` bigint unsigned NOT NULL,
  `shifted_as_of` date NOT NULL,
  PRIMARY KEY (`source_table`, `row_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO `company_edinet_as_of_shift_backup` (`source_table`, `row_id`, `shifted_as_of`)
SELECT 'company_documents', `id`, DATE_ADD(`as_of`, INTERVAL 1 DAY)
FROM `company_documents`
WHERE `source_type` = 'edinet' AND `as_of` IS NOT NULL
  AND DATE_ADD(`as_of`, INTERVAL 1 DAY) = LAST_DAY(`as_of`);

INSERT IGNORE INTO `company_edinet_as_of_shift_backup` (`source_table`, `row_id`, `shifted_as_of`)
SELECT 'company_facts', `id`, DATE_ADD(`as_of`, INTERVAL 1 DAY)
FROM `company_facts`
WHERE `source_type` = 'edinet' AND `as_of` IS NOT NULL
  AND DATE_ADD(`as_of`, INTERVAL 1 DAY) = LAST_DAY(`as_of`);

UPDATE `company_documents` AS doc_row
JOIN `company_edinet_as_of_shift_backup` AS backup_row
  ON backup_row.`source_table` = 'company_documents' AND backup_row.`row_id` = doc_row.`id`
SET doc_row.`as_of` = backup_row.`shifted_as_of`
WHERE doc_row.`as_of` = DATE_SUB(backup_row.`shifted_as_of`, INTERVAL 1 DAY);

UPDATE `company_facts` AS fact_row
JOIN `company_edinet_as_of_shift_backup` AS backup_row
  ON backup_row.`source_table` = 'company_facts' AND backup_row.`row_id` = fact_row.`id`
SET fact_row.`as_of` = backup_row.`shifted_as_of`
WHERE fact_row.`as_of` = DATE_SUB(backup_row.`shifted_as_of`, INTERVAL 1 DAY);
