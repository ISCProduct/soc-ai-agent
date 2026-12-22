-- 企業のカレンダー連携の OAuth state と PKCE の code_verifier（SOCAIAGENT-923）。
-- state は署名付きで、ここには SHA-256 の hex だけを持つ。コールバックで consumed_at を条件付き UPDATE で入れ、使い捨てにする。
-- code_verifier は暗号化して持つ（コールバックは Google から Backend へ直接来るため Cookie に置けない）。
CREATE TABLE calendar_oauth_states (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    state_hash CHAR(64) NOT NULL,
    company_user_id BIGINT UNSIGNED NOT NULL,
    provider VARCHAR(20) NOT NULL,
    encrypted_code_verifier TEXT NOT NULL,
    expires_at DATETIME(3) NOT NULL,
    consumed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_calendar_oauth_states_hash (state_hash),
    KEY idx_calendar_oauth_states_expires (expires_at),
    CONSTRAINT fk_calendar_oauth_states_company_user FOREIGN KEY (company_user_id)
        REFERENCES company_users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
