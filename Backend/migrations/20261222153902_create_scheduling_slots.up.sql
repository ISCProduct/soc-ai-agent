-- 日程調整の候補日時（SOCAIAGENT-923）。作った時点の面接官の空き時間から作る。確定するときに空きを確かめ直す。
CREATE TABLE scheduling_slots (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    request_id BIGINT UNSIGNED NOT NULL,
    start_at DATETIME(3) NOT NULL,
    end_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    KEY idx_scheduling_slots_request (request_id, start_at),
    CONSTRAINT fk_scheduling_slots_request FOREIGN KEY (request_id)
        REFERENCES scheduling_requests (id) ON DELETE CASCADE,
    CONSTRAINT chk_scheduling_slots_range CHECK (start_at < end_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
