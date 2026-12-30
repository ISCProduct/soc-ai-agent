-- 学校のメールのドメインと契約（SOCAIAGENT-989）。学園（organizations）と同じ意味の列を学校にも持たせる。
-- email_domains はカンマ区切り・小文字。別の学園のドメインと重ならないことは、保存時にアプリで検査する。
-- plan / contract_end_date が NULL の学校は学園の契約を引き継ぐ。
ALTER TABLE `schools`
  ADD COLUMN `email_domains` varchar(1000) NOT NULL DEFAULT '',
  ADD COLUMN `plan` varchar(20) NULL,
  ADD COLUMN `contract_start_date` date NULL,
  ADD COLUMN `contract_end_date` date NULL;
