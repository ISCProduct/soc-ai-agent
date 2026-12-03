-- 対応する有価証券報告書ベースのデータ行だけを取り消す。
DELETE relation_row
FROM `company_relations` AS relation_row
JOIN `companies` AS parent ON parent.`id` = relation_row.`parent_id`
JOIN `companies` AS child ON child.`id` = relation_row.`child_id`
WHERE parent.`corporate_number` = '9010601021385'
  AND child.`corporate_number` IN (
    '6010601062093',
    '2011101056358',
    '6010601032609',
    '4010001012386',
    '7010001130664',
    '9020001021753'
  )
  AND relation_row.`relation_type` = 'capital_subsidiary'
  AND relation_row.`description` LIKE '有価証券報告書（2025年3月期）に連結子会社として記載%';
