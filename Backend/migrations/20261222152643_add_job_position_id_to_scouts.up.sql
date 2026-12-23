-- スカウトに自社の公開中の求人を添えられるようにする（SOCAIAGENT-1045）。
-- 任意項目なので NULL 許容。既存の行は NULL のまま（求人なしの送信と同じ扱い）。
-- 求人が物理削除されたら NULL に戻す。通常の削除は論理削除（deleted_at）なので、表示側で判定する。
-- 検索用の索引は付けない（外部キーのために MySQL が自動で作る索引だけ）。
ALTER TABLE `scouts`
  ADD COLUMN `job_position_id` bigint unsigned NULL DEFAULT NULL AFTER `template_id`,
  ADD CONSTRAINT `fk_scouts_job_position` FOREIGN KEY (`job_position_id`) REFERENCES `company_job_positions` (`id`) ON DELETE SET NULL;
