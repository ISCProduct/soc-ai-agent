-- 学校向け外部 API の認証情報（SOCAIAGENT-857）。
-- 学校ごとに発行する。学園全体で使う認証情報は作らない。
-- 秘密の値（client_secret / API キー）は保存せず、SHA-256 のハッシュだけを持つ。
CREATE TABLE `integration_clients` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `school_id` bigint unsigned NOT NULL,
  `name` varchar(100) NOT NULL,
  `kind` varchar(16) NOT NULL,
  `client_id` varchar(64) NOT NULL,
  `secret_hash` char(64) NOT NULL,
  `scopes` varchar(255) NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'active',
  `created_by` bigint unsigned NOT NULL,
  `revoked_at` datetime(3) NULL,
  `last_used_at` datetime(3) NULL,
  `created_at` datetime(3) NOT NULL,
  `updated_at` datetime(3) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_integration_clients_client_id` (`client_id`),
  KEY `idx_integration_clients_school` (`school_id`),
  CONSTRAINT `fk_integration_clients_school` FOREIGN KEY (`school_id`) REFERENCES `schools` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
