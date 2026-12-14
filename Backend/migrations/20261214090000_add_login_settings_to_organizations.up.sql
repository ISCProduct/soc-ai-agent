-- 学園のログインの設定（SOCAIAGENT-985）。
-- login_method: none / microsoft / saml。既定は none なので、設定するまでログインの振る舞いは変わらない。
-- email_domains: 学園のメールのドメイン（カンマ区切り・小文字。学校の SAML の allowed_email_domains と同じ形）。
--   同じドメインを複数の学園・方式に設定できないことは、保存時にアプリで検査する（DB では強制できない）。
-- entra_tenant_id: Microsoft でのログインを受け入れる Entra のテナント ID（小文字の GUID）。1学園1テナント。
ALTER TABLE `organizations`
  ADD COLUMN `login_method` varchar(16) NOT NULL DEFAULT 'none',
  ADD COLUMN `email_domains` varchar(1000) NOT NULL DEFAULT '',
  ADD COLUMN `entra_tenant_id` varchar(36) DEFAULT NULL,
  ADD UNIQUE KEY `uq_organizations_entra_tenant_id` (`entra_tenant_id`);
