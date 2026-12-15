-- 本選考の選考ステップの明細（SOCAIAGENT-911）。1行が1ラウンド。
-- 段階は戻らないため、応募ごとに同じ段階は1行だけ（UNIQUE）。同時更新の二重登録もここで止める。
-- 行が無い応募は「書類（screening）」として扱う（既存の応募はバックフィルしない）。
CREATE TABLE application_stages (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    application_id BIGINT UNSIGNED NOT NULL,
    stage VARCHAR(20) NOT NULL,
    result VARCHAR(20) NOT NULL DEFAULT 'pending',
    decided_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_application_stages_application_stage (application_id, stage),
    CONSTRAINT fk_application_stages_application FOREIGN KEY (application_id)
        REFERENCES user_application_statuses (id) ON DELETE CASCADE,
    CONSTRAINT chk_application_stages_stage CHECK (stage IN ('screening', 'first', 'second', 'final', 'offer')),
    CONSTRAINT chk_application_stages_result CHECK (result IN ('pending', 'passed', 'rejected'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
