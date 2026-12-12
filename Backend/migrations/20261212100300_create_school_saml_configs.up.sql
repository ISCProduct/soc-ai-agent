-- 学校ごとの SAML ログインの設定（SOCAIAGENT-858）。学校1つにつき1行。
-- status は disabled（使わない）/ testing（属性の確認だけ）/ enabled（ログインに使う）。
-- allowed_email_domains が空なら、誰もログインできない（設定漏れで全員を通さない）。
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
