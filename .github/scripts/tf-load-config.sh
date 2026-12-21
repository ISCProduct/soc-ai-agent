#!/usr/bin/env bash
# Terraform(本番)の tfvars と backend.hcl を Secrets Manager から作業ディレクトリへ書き出す(SOCAIAGENT-979)。
# tfvars の値はログに出ないようマスクする。ランナーは使い捨てなので後片付けはしない。
set -euo pipefail
: "${TF_DIR:?}" "${TF_CONFIG_SECRET:?}"
umask 077
cfg=$(aws secretsmanager get-secret-value --secret-id "$TF_CONFIG_SECRET" --query SecretString --output text)
jq -er '.tfvars' <<<"$cfg" > "$TF_DIR/terraform.tfvars"
jq -er '.backend_hcl' <<<"$cfg" > "$TF_DIR/backend.hcl"
# "..." で囲まれた値(リストの要素・backend.hcl の値も)をすべてマスクする。
# 短い値で while の最後が偽になる・一致が無い、で set -e に落ちないよう if と || true で受ける
{ grep -ohE '"[^"]+"' "$TF_DIR/terraform.tfvars" "$TF_DIR/backend.hcl" || true; } | sed -E 's/^"(.*)"$/\1/' \
  | while IFS= read -r v; do if [ ${#v} -ge 4 ]; then echo "::add-mask::$v"; fi; done
echo "tfvars: $(grep -cE '^[a-z_]+[[:space:]]*=' "$TF_DIR/terraform.tfvars") 件の変数を読み込みました"
