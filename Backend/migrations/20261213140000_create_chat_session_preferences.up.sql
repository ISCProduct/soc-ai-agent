-- チャット診断で本人が伝えた希望（SOCAIAGENT-850）。診断セッションごとに1行。
--
-- 職種は既存の conversation_contexts.job_category_ids をそのまま使い、ここには分野と勤務地を持つ。
-- 値は空文字=まだ聞いていない、'*'=こだわらない、それ以外はカンマ区切り。
-- 分野は companies.industry の選択肢、勤務地は都道府県名。
-- asking は、いま聞いている質問（confirm / industry / location）。空なら聞き終わり。
-- 自由入力の本文は chat_messages にだけ残し、ここには複製しない。
CREATE TABLE `chat_session_preferences` (
  `session_id` varchar(255) NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `industries` varchar(255) NOT NULL DEFAULT '',
  `prefectures` varchar(255) NOT NULL DEFAULT '',
  `asking` varchar(20) NOT NULL DEFAULT '',
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`session_id`),
  KEY `idx_chat_session_preferences_user_id` (`user_id`),
  CONSTRAINT `fk_chat_session_preferences_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
