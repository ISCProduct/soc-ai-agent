-- NTTデータグループ 2025年3月期 有価証券報告書「関係会社の状況」に基づく。
-- 出典: https://www.nttdata.com/global/ja/-/media/nttdataglobal-ja/files/investors/library/asr/2025/yuho2025_all.pdf?rev=fdcd8d6dec834f61b5141b58f76c0f81
-- 法人番号で企業を特定し、両環境で既に公開済みであることを確認済み。
INSERT INTO `company_relations` (
  `parent_id`, `child_id`, `relation_type`, `ratio`, `description`, `is_active`, `created_at`, `updated_at`
)
SELECT
  parent.`id`, child.`id`, 'capital_subsidiary', target.`ratio`, target.`description`, 1, NOW(3), NOW(3)
FROM `companies` AS parent
JOIN (
  SELECT '6010601062093' AS `corporate_number`, 100.0 AS `ratio`,
    '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）' AS `description`
  UNION ALL SELECT '2011101056358', 100.0,
    '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）'
  UNION ALL SELECT '6010601032609', 100.0,
    '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）'
  UNION ALL SELECT '4010001012386', 100.0,
    '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）'
  UNION ALL SELECT '7010001130664', 100.0,
    '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合100%、2025年3月31日現在）（出所: 公開情報）'
  UNION ALL SELECT '9020001021753', 45.0,
    '有価証券報告書（2025年3月期）に連結子会社として記載（議決権所有割合45%、2025年3月31日現在）（出所: 公開情報）'
) AS target
  ON 1 = 1
JOIN `companies` AS child
  ON child.`corporate_number` = target.`corporate_number`
WHERE parent.`corporate_number` = '9010601021385'
  AND NOT EXISTS (
    SELECT 1
    FROM `company_relations` AS existing
    WHERE existing.`parent_id` = parent.`id`
      AND existing.`child_id` = child.`id`
      AND existing.`relation_type` = 'capital_subsidiary'
      AND existing.`deleted_at` IS NULL
  );
