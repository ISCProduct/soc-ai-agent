-- スカウト承諾時に、学生が企業へメールアドレスを開示することへ同意した日時（SOCAIAGENT-897）
-- NULL は未同意。既存の承諾済みスカウトは遡って開示しないため、埋め戻しはしない。
ALTER TABLE `scouts` ADD COLUMN `contact_shared_at` DATETIME(3) NULL AFTER `status`;
