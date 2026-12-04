-- 取込が作成した関係だけを安全に復元し、復元後に同じデータ版を再適用できるようにする。
ALTER TABLE `company_relations`
  ADD COLUMN `data_import_id` varchar(64) NOT NULL DEFAULT '' AFTER `verification_status`,
  ADD COLUMN `data_import_restore_eligible` tinyint(1) NOT NULL DEFAULT 0 AFTER `data_import_id`;
