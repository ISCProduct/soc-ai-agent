-- 登記照合の状態（SOCAIAGENT-617）。学生向けの企業一覧・詳細・マッチングを、登記と照合できた企業だけに絞るために使う。
--   verified  : 法人番号から国税庁の登記を引け、商号が一致し、登記が閉鎖されていない
--   foreign   : 外国会社等（法人種別 401）。裏の取り方が決まるまで verified にしない
--   unverified: それ以外（法人番号が無い・見つからない・商号が一致しない・閉鎖された・未照合）
-- 絞り込みは環境変数 COMPANY_REGISTRY_GATE で有効にするまで効かない。照合の日次ジョブ（verify_registry）が更新する。
ALTER TABLE `companies`
  ADD COLUMN `registry_status` VARCHAR(16) NOT NULL DEFAULT 'unverified' AFTER `registry_checked_at`,
  ADD INDEX `idx_companies_registry_status` (`registry_status`);
