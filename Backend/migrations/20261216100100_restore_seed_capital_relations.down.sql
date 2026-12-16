-- SOCAIAGENT-1001 の取り消し: up でシード一覧の説明・比率に戻した行を、元の説明・比率に戻し、控えのテーブルを消す。
-- up の後に説明か比率が変わった行（シードの値のままでない行）は上書きしない。
UPDATE `company_relations` AS relation_row
JOIN `company_relation_seed_restore_backup` AS backup_row
  ON backup_row.`relation_id` = relation_row.`id`
SET relation_row.`description` = backup_row.`old_description`,
    relation_row.`ratio` = backup_row.`old_ratio`
WHERE relation_row.`description` = backup_row.`seed_description`
  AND relation_row.`ratio` <=> backup_row.`seed_ratio`;

DROP TABLE IF EXISTS `company_relation_seed_restore_backup`;
