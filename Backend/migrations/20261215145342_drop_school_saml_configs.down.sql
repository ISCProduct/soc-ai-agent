-- SOCAIAGENT-990 の取り消し。20261212100300_create_school_saml_configs.up.sql と同じ定義で作り直す（行は戻らない）。
CREATE TABLE school_saml_configs (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  school_id BIGINT UNSIGNED NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'disabled',
  idp_metadata_xml MEDIUMTEXT NOT NULL,
  idp_display_name VARCHAR(100) NOT NULL DEFAULT '',
  attr_email VARCHAR(255) NOT NULL DEFAULT '',
  attr_name VARCHAR(255) NOT NULL DEFAULT '',
  attr_affiliation VARCHAR(255) NOT NULL DEFAULT '',
  student_values VARCHAR(255) NOT NULL DEFAULT 'student',
  allowed_email_domains VARCHAR(1000) NOT NULL DEFAULT '',
  created_at DATETIME(3) NULL,
  updated_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_school_saml_configs_school_id (school_id),
  CONSTRAINT fk_school_saml_configs_school FOREIGN KEY (school_id) REFERENCES schools (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
