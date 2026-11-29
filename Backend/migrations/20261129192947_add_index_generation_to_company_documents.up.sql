ALTER TABLE company_documents
  ADD COLUMN index_generation BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER indexed_at;
