ALTER TABLE `company_relations`
  DROP COLUMN `verification_status`,
  DROP COLUMN `source_fetched_at`,
  DROP COLUMN `source_as_of`,
  DROP COLUMN `source_title`,
  DROP COLUMN `source_url`,
  DROP COLUMN `source_type`;
