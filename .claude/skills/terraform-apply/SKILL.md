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

## チェックリスト

1. `infra/scripts/tf-preflight.sh <prod|staging>` を実行する。非0なら apply しない。
   - Deploy 実行中 / image・desiredCount の乖離 / プレースホルダ / ECR に image なし、を検出する。
   - 乖離は tfvars を稼働中の値へ直す（worktree のコピーなら `--write`）。メインの tfvars は変えない。
2. `terraform init -backend-config=backend.hcl` → `terraform plan -lock-timeout=60s -out=tf.plan`。
3. 止める条件（RDS・ECS サービス・ALB・CloudFront の replace/destroy、secret の destroy、想定外の差分）に該当したら止めて報告する。
4. plan の要約（追加/変更/削除の数と対象種別、止める条件の該当有無）をユーザーへ出し、**一言の確認を得てから** `terraform apply tf.plan`。staging も同様。
5. apply 後に `tf-preflight.sh <env> --post` と、課題別の確認（820 はログの `[redis] connected (rediss://`）を行う。
6. 作業後、worktree にコピーした tfvars / backend.hcl / `.terraform` を削除する。

課題別（820 ElastiCache、821 キャパ、820 → 821 の順序）とロールバックは手順書の §5・§6。
