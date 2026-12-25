ALTER TABLE `companies`
  DROP INDEX `idx_companies_active_name_id`,
  DROP INDEX `idx_companies_active_updated_id`,
  ALGORITHM=INPLACE, LOCK=NONE;
