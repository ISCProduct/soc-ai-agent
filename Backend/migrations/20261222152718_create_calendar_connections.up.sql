-- 企業の面接官（company_users）のカレンダー連携（SOCAIAGENT-923）。
-- refresh token は AES-256-GCM（TOKEN_ENCRYPTION_KEY）で暗号化して持つ。アクセストークンは保存せず、使うたびに取り直す。
-- 連携を解除したら encrypted_refresh_token を NULL にし、revoked_at を入れる（行は監査のために残す）。
-- 予定の中身は保存しない（空き時間を問い合わせるだけ）。
CREATE TABLE calendar_connections (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    company_user_id BIGINT UNSIGNED NOT NULL,
    provider VARCHAR(20) NOT NULL,
    encrypted_refresh_token TEXT NULL,
    scopes VARCHAR(512) NOT NULL DEFAULT '',
    connected_at DATETIME(3) NULL,
    revoked_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    updated_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_calendar_connections_user_provider (company_user_id, provider),
    CONSTRAINT fk_calendar_connections_company_user FOREIGN KEY (company_user_id)
        REFERENCES company_users (id) ON DELETE CASCADE,
    CONSTRAINT chk_calendar_connections_provider CHECK (provider IN ('google', 'microsoft'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
