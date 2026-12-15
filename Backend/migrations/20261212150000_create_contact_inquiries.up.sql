-- お問い合わせフォームの受付（SOCAIAGENT-895）。
-- プライバシーポリシー第7項が案内する窓口で、一般の問い合わせ・開示請求・削除依頼を受ける。
-- 未ログインでも送れるので user_id は NULL を許す。
CREATE TABLE `contact_inquiries` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `user_id` bigint unsigned NULL,
  -- general / disclosure / deletion / other
  `category` varchar(20) NOT NULL,
  `name` varchar(100) NOT NULL,
  `email` varchar(254) NOT NULL,
  `body` text NOT NULL,
  `created_at` datetime(3) NULL,
  PRIMARY KEY (`id`),
  KEY `idx_contact_inquiries_user_id` (`user_id`),
  -- 退会の物理削除でユーザーの行と一緒に消す。
  CONSTRAINT `fk_contact_inquiries_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
