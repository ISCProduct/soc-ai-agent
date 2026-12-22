-- 面接の日程調整の依頼（SOCAIAGENT-923）。面接官の空き時間から作った候補を学生に提示し、学生が選んだら確定する。
-- token_hash は学生に送るリンクのトークンの SHA-256。リンクは応募した学生本人のセッションでしか使えない。
-- interviewer_ids は面接官（company_users.id）の JSON 配列。先頭の面接官のカレンダーに予定を作り、他の面接官は出席者にする。
-- calendar_event_id は作った予定の ID（取り消し用）。予定の中身は保存しない。
-- 確定は status を open → confirming（confirmed_slot_id に選んだ枠）にして押さえてから Google に予定を作り、confirmed にする。
-- 同じ面接官を含む confirming / confirmed の枠と重なる枠は押さえられない（二重予約を DB 側でも防ぐ）。
CREATE TABLE scheduling_requests (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    company_id BIGINT UNSIGNED NOT NULL,
    application_id BIGINT UNSIGNED NOT NULL,
    created_by BIGINT UNSIGNED NULL,
    stage VARCHAR(20) NOT NULL,
    duration_min SMALLINT UNSIGNED NOT NULL,
    interviewer_ids JSON NOT NULL,
    token_hash CHAR(64) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'open',
    confirmed_slot_id BIGINT UNSIGNED NULL,
    selection_interview_id BIGINT UNSIGNED NULL,
    calendar_event_id VARCHAR(255) NULL,
    confirmed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    updated_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_scheduling_requests_token (token_hash),
    KEY idx_scheduling_requests_application (application_id, status),
    CONSTRAINT fk_scheduling_requests_application FOREIGN KEY (application_id)
        REFERENCES user_application_statuses (id) ON DELETE CASCADE,
    CONSTRAINT fk_scheduling_requests_created_by FOREIGN KEY (created_by)
        REFERENCES company_users (id) ON DELETE SET NULL,
    CONSTRAINT fk_scheduling_requests_interview FOREIGN KEY (selection_interview_id)
        REFERENCES selection_interviews (id) ON DELETE SET NULL,
    CONSTRAINT chk_scheduling_requests_stage CHECK (stage IN ('first', 'second', 'final')),
    CONSTRAINT chk_scheduling_requests_status CHECK (status IN ('open', 'confirming', 'confirmed', 'cancelled'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
