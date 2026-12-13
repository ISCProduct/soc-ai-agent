-- 本選考の面接の予定と Zoom/Meet の面接リンク（SOCAIAGENT-911）。
-- organization_id は学生の所属学園の写し。教員の閲覧範囲を越境させないために持つ。
-- meeting_url は https かつプロバイダの正規ホストだけをアプリ側で許す。
CREATE TABLE selection_interviews (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    organization_id BIGINT UNSIGNED NOT NULL,
    application_id BIGINT UNSIGNED NOT NULL,
    stage VARCHAR(20) NOT NULL,
    scheduled_at DATETIME(3) NOT NULL,
    meeting_provider VARCHAR(10) NOT NULL,
    meeting_url VARCHAR(512) NOT NULL,
    created_at DATETIME(3) NOT NULL,
    updated_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    KEY idx_selection_interviews_application (application_id, scheduled_at),
    KEY idx_selection_interviews_organization (organization_id),
    CONSTRAINT fk_selection_interviews_application FOREIGN KEY (application_id)
        REFERENCES user_application_statuses (id) ON DELETE CASCADE,
    CONSTRAINT chk_selection_interviews_stage CHECK (stage IN ('first', 'second', 'final')),
    CONSTRAINT chk_selection_interviews_provider CHECK (meeting_provider IN ('zoom', 'meet'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
