-- 20261222152643 の取り消し。外部キーを外してから列を落とす（自動で作られた索引は列と一緒に消える）。
ALTER TABLE `scouts` DROP FOREIGN KEY `fk_scouts_job_position`;
ALTER TABLE `scouts` DROP COLUMN `job_position_id`;
