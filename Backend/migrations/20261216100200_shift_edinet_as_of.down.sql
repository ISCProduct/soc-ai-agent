-- SOCAIAGENT-1001 の取り消し: up で1日進めた行を1日戻し、控えのテーブルを消す。
-- up の後に取り込み直された行（as_of が進めた後の値のままでない行）は戻さない。
UPDATE `company_documents` AS doc_row
JOIN `company_edinet_as_of_shift_backup` AS backup_row
  ON backup_row.`source_table` = 'company_documents' AND backup_row.`row_id` = doc_row.`id`
SET doc_row.`as_of` = DATE_SUB(doc_row.`as_of`, INTERVAL 1 DAY)
WHERE doc_row.`as_of` = backup_row.`shifted_as_of`;

UPDATE `company_facts` AS fact_row
JOIN `company_edinet_as_of_shift_backup` AS backup_row
  ON backup_row.`source_table` = 'company_facts' AND backup_row.`row_id` = fact_row.`id`
SET fact_row.`as_of` = DATE_SUB(fact_row.`as_of`, INTERVAL 1 DAY)
WHERE fact_row.`as_of` = backup_row.`shifted_as_of`;

DROP TABLE IF EXISTS `company_edinet_as_of_shift_backup`;
