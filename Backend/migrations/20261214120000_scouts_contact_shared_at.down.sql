-- 先にアプリを戻してから down する（同意の記録は消える）。
ALTER TABLE `scouts` DROP COLUMN `contact_shared_at`;
