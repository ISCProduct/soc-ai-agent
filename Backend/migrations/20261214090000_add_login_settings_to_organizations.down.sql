ALTER TABLE `organizations`
  DROP INDEX `uq_organizations_entra_tenant_id`,
  DROP COLUMN `entra_tenant_id`,
  DROP COLUMN `email_domains`,
  DROP COLUMN `login_method`;
