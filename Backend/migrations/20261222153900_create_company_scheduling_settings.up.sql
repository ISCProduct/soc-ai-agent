-- 面接を入れてよい時間帯（企業ごと。SOCAIAGENT-923）。行が無い企業は平日 9〜18 時（Asia/Tokyo）として扱う。
-- weekdays は Go の time.Weekday（0=日〜6=土）のカンマ区切り。分は 0 時からの分（540 = 9:00）。
CREATE TABLE company_scheduling_settings (
    company_id BIGINT UNSIGNED NOT NULL,
    weekdays VARCHAR(20) NOT NULL,
    start_minute SMALLINT UNSIGNED NOT NULL,
    end_minute SMALLINT UNSIGNED NOT NULL,
    time_zone VARCHAR(64) NOT NULL,
    updated_at DATETIME(3) NOT NULL,
    PRIMARY KEY (company_id),
    CONSTRAINT fk_company_scheduling_settings_company FOREIGN KEY (company_id)
        REFERENCES companies (id) ON DELETE CASCADE,
    CONSTRAINT chk_company_scheduling_settings_minutes CHECK (start_minute < end_minute AND end_minute <= 1440)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
