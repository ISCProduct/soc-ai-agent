-- 学生の技術と3段階の自己評価（SOCAIAGENT-920）。学生1人・技術1つにつき1行。
-- level は 1=学習で触った / 2=自分で作品を作れる / 3=人に教えられる・実務で使った。
-- マッチングスコア（user_weight_scores）には反映しない。
CREATE TABLE user_technologies (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id BIGINT UNSIGNED NOT NULL,
  technology_id BIGINT UNSIGNED NOT NULL,
  level TINYINT UNSIGNED NOT NULL,
  created_at DATETIME(3) NULL,
  updated_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_user_technologies_user_technology (user_id, technology_id),
  KEY idx_user_technologies_technology_level (technology_id, level),
  CONSTRAINT chk_user_technologies_level CHECK (level BETWEEN 1 AND 3),
  CONSTRAINT fk_user_technologies_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  CONSTRAINT fk_user_technologies_technology FOREIGN KEY (technology_id) REFERENCES technologies (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
