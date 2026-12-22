-- 企業のカレンダー連携の OAuth state と PKCE の code_verifier（SOCAIAGENT-923）。
-- state は署名付きで、ここには SHA-256 の hex だけを持つ。コールバックで consumed_at を条件付き UPDATE で入れ、使い捨てにする。
-- code_verifier は暗号化して持つ（コールバックは Google から Backend へ直接来るため Cookie に置けない）。
--
-- コールバックでは連携を保存しない。認可コードを暗号化して置き、使い捨ての完了コード（SHA-256 の hex を completion_hash）を
-- 企業ポータルへ渡す。ログイン中の面接官が完了コードを送り、state を始めた本人と一致したときだけ交換して保存する
-- （他人に同意画面の URL を踏ませて、その人のカレンダーを自分に連携させることを防ぐ）。
CREATE TABLE calendar_oauth_states (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    state_hash CHAR(64) NOT NULL,
    company_user_id BIGINT UNSIGNED NOT NULL,
    provider VARCHAR(20) NOT NULL,
    encrypted_code_verifier TEXT NOT NULL,
    encrypted_code TEXT NULL,
    completion_hash CHAR(64) NULL,
    expires_at DATETIME(3) NOT NULL,
    consumed_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_calendar_oauth_states_hash (state_hash),
    UNIQUE KEY uk_calendar_oauth_states_completion (completion_hash),
    KEY idx_calendar_oauth_states_expires (expires_at),
    CONSTRAINT fk_calendar_oauth_states_company_user FOREIGN KEY (company_user_id)
        REFERENCES company_users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
