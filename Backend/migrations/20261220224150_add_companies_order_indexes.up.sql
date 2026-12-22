-- 企業一覧・相関の候補・企業検索の並び順から filesort を外す（SOCAIAGENT-1032）。
--
-- クエリ（SQL は変えない）:
--   検索語なし: WHERE is_active = true AND ... ORDER BY updated_at DESC, id ASC
--   検索語あり: WHERE is_active = true AND name LIKE ? ... ORDER BY name ASC, id ASC
--
-- 既存の idx_companies_active_status_* は2列目が data_status で、一覧の WHERE は data_status を見ないため並び順に使えない。
-- updated_at は DESC で持つ。並び順が updated_at DESC, id ASC と向きが混ざっており、昇順だけのインデックスでは
-- 逆順に読んでも id DESC になって filesort が残る（MySQL 8.0 以降は降順インデックスに対応）。
--
-- セカンダリインデックスの追加はオンライン DDL（読み書きを止めない）。
-- LOCK=NONE を明示して、COPY アルゴリズムへ黙ってフォールバックした場合に失敗で気づけるようにする。
ALTER TABLE `companies`
  ADD INDEX `idx_companies_active_updated_id` (`is_active`, `updated_at` DESC, `id`),
  ADD INDEX `idx_companies_active_name_id` (`is_active`, `name`, `id`),
  ALGORITHM=INPLACE, LOCK=NONE;
