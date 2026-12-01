-- 集合知ログの重複行を消す（SOCAIAGENT-737）
--
-- 次のマイグレーションで viewed 以外の (anonymous_user_id, company_id, action_type) に一意キーを張るための
-- 事前データ移行。従来は「読んでから INSERT」で一意制約が無く、同時送信で同じ行が複数入りうる。
-- 規約どおりデータ移行とスキーマ変更は別ファイルに分けている(docs/wiki/migrations.md)。
--
-- 適用前に重複件数を確認すること（0件なら DELETE は 0 行に作用する）:
--   SELECT COUNT(*) FROM (
--     SELECT 1 FROM collective_insight_logs WHERE action_type <> 'viewed'
--      GROUP BY anonymous_user_id, company_id, action_type HAVING COUNT(*) > 1) x;
--
-- 閲覧(viewed)は繰り返し記録する仕様なので対象外。最小 id（最初の記録）を残す。
DELETE t FROM `collective_insight_logs` t
JOIN (
  SELECT `anonymous_user_id`, `company_id`, `action_type`, MIN(`id`) AS keep_id
    FROM `collective_insight_logs`
   WHERE `action_type` <> 'viewed'
   GROUP BY `anonymous_user_id`, `company_id`, `action_type`
  HAVING COUNT(*) > 1
) d
  ON t.`anonymous_user_id` = d.`anonymous_user_id`
 AND t.`company_id` = d.`company_id`
 AND t.`action_type` = d.`action_type`
WHERE t.`id` <> d.keep_id;
