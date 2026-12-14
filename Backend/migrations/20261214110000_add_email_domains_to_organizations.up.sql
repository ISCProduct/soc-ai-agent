-- 学園のメールのドメイン（SOCAIAGENT-987）。カンマ区切り・小文字。
-- 同じドメインを複数の学園に設定できないことは、保存時にアプリで検査する（カンマ区切りのため DB では強制できない）。
ALTER TABLE `organizations`
  ADD COLUMN `email_domains` varchar(1000) NOT NULL DEFAULT '';
