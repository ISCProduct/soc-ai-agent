-- SOCAIAGENT-1000 の取り消し: up で空にした行だけを 100 に戻し、控えのテーブルを消す。
-- up の後に比率が入り直した行（ratio が NULL でない）は上書きしない。
-- 戻す 100 は確かめていない値なので、ロールバックすると図に再び出典のない 100% が出る。
--
-- 控えのテーブルを up の後も残すのは、空にした行を、もともと NULL だった行（AI 取得で比率が無かった行）と
-- 見分けてここで正確に戻すため。この版より前に戻さないと決めたら、別のマイグレーションで消してよい
-- （docs/wiki/migrations.md）。そのマイグレーションの down では空のテーブルを作り直すこと（ここが失敗しないように）。
UPDATE `company_relations` AS relation_row
JOIN `company_relation_default_ratio_backup` AS backup_row
  ON backup_row.`relation_id` = relation_row.`id`
SET relation_row.`ratio` = 100
WHERE relation_row.`ratio` IS NULL;

DROP TABLE IF EXISTS `company_relation_default_ratio_backup`;
