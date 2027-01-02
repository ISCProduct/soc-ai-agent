---
name: terraform-apply
description: terraform plan / apply、インフラ変更の本番・staging 反映、ElastiCache（共有 Redis）やキャパ（max_capacity・RDS クラス・peak.tfvars）変更の適用を行うときに使う。事前確認スクリプト、止める条件、確認の取り方を定める。
---

# terraform apply（本番 / staging）

手順の正は `docs/wiki/terraform-apply-runbook.md`。ここは AI 用の要約。

## 禁止（手順書にない限り）

- `terraform destroy` / `import` / `state rm|mv` / `force-unlock`
- AWS への書き込み（ECS 更新、RDS 変更など）
- 秘密の値・アカウント ID を含む ARN の出力、`terraform.tfvars` / `backend.hcl` のコミット

## staging

手元の tfvars は使わない（正は Secrets Manager）。事前確認・init・後片付けはスクリプトが行う。

0. 最新の develop を取り込んだ作業ツリーで実行する（古い定義だと develop の変更が削除として出る）
1. `infra/scripts/tf-staging.sh plan`（`--show` は値を含み得るので使わない）
2. 要約をユーザーへ出し、**一言の確認を得てから** `infra/scripts/tf-staging.sh apply <照合値>`
3. 設定の変更は `infra/scripts/tf-staging.sh edit`（人が実行する）

## 本番

## チェックリスト

1. `infra/scripts/tf-preflight.sh prod` を実行する。非0なら apply しない。
   - Deploy 実行中 / image・desiredCount の乖離 / プレースホルダ / ECR に image なし、を検出する。
   - 乖離は tfvars を稼働中の値へ直す（worktree のコピーなら `--write`）。メインの tfvars は変えない。
2. `terraform init -backend-config=backend.hcl` → `terraform plan -lock-timeout=60s -out=tf.plan`。
3. 止める条件（RDS・ECS サービス・ALB・CloudFront の replace/destroy、secret の destroy、想定外の差分）に該当したら止めて報告する。
4. plan の要約（追加/変更/削除の数と対象種別、止める条件の該当有無）をユーザーへ出し、**一言の確認を得てから** `terraform apply tf.plan`。
5. apply 後に `tf-preflight.sh prod --post` と、課題別の確認（820 はログの `[redis] connected (rediss://`）を行う。
6. 作業後、worktree にコピーした tfvars / backend.hcl / `.terraform` を削除する。

課題別（820 ElastiCache、821 キャパ、820 → 821 の順序）とロールバックは手順書の §5・§6。
