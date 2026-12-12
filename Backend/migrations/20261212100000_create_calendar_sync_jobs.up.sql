-- Google カレンダー同期の送信待ち（SOCAIAGENT-830）
--
-- 予定の保存と同じトランザクションで1行入れ、処理する側がその時点の予定に Google を合わせる。
-- 予定は物理削除されるので schedule_id に外部キーは張らない（削除後も、消すべき予定を辿るため行を残す）。
CREATE TABLE `calendar_sync_jobs` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `schedule_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `google_event_id` varchar(255) DEFAULT NULL,
  `revision` int NOT NULL DEFAULT 1,
  `attempts` int NOT NULL DEFAULT 0,
  `next_attempt_at` datetime(3) NOT NULL,
  `locked_until` datetime(3) DEFAULT NULL,
  `failed_at` datetime(3) DEFAULT NULL,
  `last_error` varchar(500) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_calendar_sync_jobs_schedule_id` (`schedule_id`),
  KEY `idx_calendar_sync_jobs_next_attempt_at` (`next_attempt_at`),
  KEY `idx_calendar_sync_jobs_user_id` (`user_id`),
  CONSTRAINT `fk_calendar_sync_jobs_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
