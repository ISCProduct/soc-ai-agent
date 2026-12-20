CREATE TABLE resume_shares (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id BIGINT UNSIGNED NOT NULL,
  resume_document_id BIGINT UNSIGNED NOT NULL,
  company_id BIGINT UNSIGNED NOT NULL,
  application_id BIGINT UNSIGNED NULL,
  scout_id BIGINT UNSIGNED NULL,
  shared_at DATETIME(3) NOT NULL,
  revoked_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_resume_share_application (application_id),
  UNIQUE KEY uk_resume_share_scout (scout_id),
  KEY idx_resume_share_student (user_id, shared_at),
  KEY idx_resume_share_company_student (company_id, user_id, shared_at),
  CONSTRAINT chk_resume_share_context CHECK ((application_id IS NULL) <> (scout_id IS NULL)),
  CONSTRAINT fk_resume_share_student FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  CONSTRAINT fk_resume_share_doc FOREIGN KEY (resume_document_id) REFERENCES resume_documents(id) ON DELETE CASCADE,
  CONSTRAINT fk_resume_share_company FOREIGN KEY (company_id) REFERENCES companies(id) ON DELETE CASCADE,
  CONSTRAINT fk_resume_share_application FOREIGN KEY (application_id) REFERENCES user_application_statuses(id) ON DELETE CASCADE,
  CONSTRAINT fk_resume_share_scout FOREIGN KEY (scout_id) REFERENCES scouts(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE resume_share_views (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  resume_share_id BIGINT UNSIGNED NOT NULL,
  company_user_id BIGINT UNSIGNED NULL,
  viewed_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  KEY idx_resume_share_views_share (resume_share_id, viewed_at),
  CONSTRAINT fk_resume_share_view_share FOREIGN KEY (resume_share_id) REFERENCES resume_shares(id) ON DELETE CASCADE,
  CONSTRAINT fk_resume_share_view_company_user FOREIGN KEY (company_user_id) REFERENCES company_users(id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
