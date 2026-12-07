-- 面接練習で面接傾向を出せなかった企業（企業DBの情報もキャッシュも無かった）。
-- 管理画面に一覧で出し、管理者が企業情報を取りに行けるようにする。同じ企業は1行にまとめ、
-- 回数と最後に起きた日時を更新する。resolved_at が入ったものは一覧に出さない。
-- reporter_user_id は最初に報告した学生。1人が偽の名前で一覧を埋められないよう、1人あたりの件数を数える。
CREATE TABLE interview_hint_gaps (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  company_name VARCHAR(191) NOT NULL,
  company_id BIGINT UNSIGNED NULL,
  position VARCHAR(100) NOT NULL DEFAULT '',
  reporter_user_id BIGINT UNSIGNED NOT NULL,
  miss_count INT UNSIGNED NOT NULL DEFAULT 1,
  first_seen_at DATETIME(3) NOT NULL,
  last_seen_at DATETIME(3) NOT NULL,
  resolved_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_interview_hint_gaps_company_name (company_name),
  KEY idx_interview_hint_gaps_open (resolved_at, last_seen_at),
  KEY idx_interview_hint_gaps_reporter (reporter_user_id, resolved_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
