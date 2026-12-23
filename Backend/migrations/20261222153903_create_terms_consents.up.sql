CREATE TABLE terms_consents (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    subject_type ENUM('user', 'company_user') NOT NULL,
    subject_id BIGINT UNSIGNED NOT NULL,
    document_type ENUM('terms', 'privacy') NOT NULL,
    version CHAR(10) NOT NULL,
    consented_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_terms_consents_document (subject_type, subject_id, document_type, version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

ALTER TABLE users ADD COLUMN terms_initial_pending BOOLEAN NOT NULL DEFAULT FALSE;
