-- 予定の通知の設定（SOCAIAGENT-603）。学生が前日・当日の朝・メールをそれぞれ止められるようにする。
-- 行が無い学生は初期値（前日オン・当日オン・メールオフ）として扱う。
-- メールの初期値をオフにするのは、オンだと本番で全学生に一斉に届き始めるため。
CREATE TABLE notification_settings (
  user_id BIGINT UNSIGNED NOT NULL,
  schedule_day_before TINYINT(1) NOT NULL DEFAULT 1,
  schedule_same_day TINYINT(1) NOT NULL DEFAULT 1,
  schedule_email TINYINT(1) NOT NULL DEFAULT 0,
  updated_at DATETIME(3) NOT NULL,
  PRIMARY KEY (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
