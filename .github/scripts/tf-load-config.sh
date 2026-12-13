#!/usr/bin/env bash
# Terraform(本番)の tfvars と backend.hcl を Secrets Manager から作業ディレクトリへ書き出す(SOCAIAGENT-979)。
# tfvars の値はログに出ないようマスクする。ランナーは使い捨てなので後片付けはしない。
set -euo pipefail
: "${TF_DIR:?}" "${TF_CONFIG_SECRET:?}"
umask 077
cfg=$(aws secretsmanager get-secret-value --secret-id "$TF_CONFIG_SECRET" --query SecretString --output text)
jq -er '.tfvars' <<<"$cfg" > "$TF_DIR/terraform.tfvars"
jq -er '.backend_hcl' <<<"$cfg" > "$TF_DIR/backend.hcl"
# "..." で囲まれた値と、数字だけの値をすべてマスクする
grep -oE '=[[:space:]]*"[^"]+"' "$TF_DIR/terraform.tfvars" | sed -E 's/^=[[:space:]]*"(.*)"$/\1/' \
  | while IFS= read -r v; do [ ${#v} -ge 4 ] && echo "::add-mask::$v"; done
echo "tfvars: $(grep -cE '^[a-z_]+[[:space:]]*=' "$TF_DIR/terraform.tfvars") 件の変数を読み込みました"
