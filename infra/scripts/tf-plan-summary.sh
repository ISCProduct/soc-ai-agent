#!/usr/bin/env bash
# terraform の plan(JSON)から、値を含まない要約を作る(SOCAIAGENT-979)。
# 公開リポジトリなので、plan の全文(属性値・ARN・アカウントID)は PR にもログにも出さない。
# 出すのは「操作の種類とリソースのアドレス」だけ。
#
# 使い方:
#   infra/scripts/tf-plan-summary.sh plan.json            Markdown の要約を出す
#   infra/scripts/tf-plan-summary.sh --digest plan.json   変更一覧の sha256(承認後に差分が変わっていないかの照合用)
#   infra/scripts/tf-plan-summary.sh --count plan.json    変更のあるリソース数
# 終了コード: 0=問題なし / 3=止める対象の作り直し・削除を含む / 2=使い方の誤り
# 止める対象は docs/wiki/terraform-apply-runbook.md の「止める条件」と同じ。
set -euo pipefail

MODE=summary
case "${1:-}" in
  --digest) MODE=digest; shift ;;
  --count) MODE=count; shift ;;
esac
PLAN="${1:-}"
[ -f "$PLAN" ] || { echo "使い方: $0 [--digest|--count] plan.json" >&2; exit 2; }

# 変更のあるリソースを「操作<TAB>アドレス<TAB>種別」で(no-op と read は除く)
changes() {
  jq -r '
    .resource_changes[]?
    | select((.change.actions | index("no-op")) == null and .change.actions != ["read"])
    | (.change.actions | if length == 2 then "replace" else .[0] end) as $op
    | [$op, .address, .type] | @tsv' "$PLAN" | LC_ALL=C sort
}

# 作り直し・削除で止める種別(手順書の「止める条件」＋ chroma のデータを持つ EFS)
DANGER_TYPES='^(aws_db_instance|aws_rds_cluster|aws_ecs_service|aws_ecs_cluster|aws_lb|aws_alb|aws_lb_target_group|aws_cloudfront_distribution|aws_secretsmanager_secret|aws_secretsmanager_secret_version|aws_s3_bucket|aws_efs_file_system)$'

LIST="$(changes)"
DANGER="$(printf '%s\n' "$LIST" | awk -F'\t' -v re="$DANGER_TYPES" '($1=="delete" || $1=="replace") && $3 ~ re')"

case "$MODE" in
  digest) printf '%s\n' "$LIST" | cut -f1,2 | shasum -a 256 | cut -d' ' -f1; exit 0 ;;
  count) printf '%s\n' "$LIST" | grep -c . || true; exit 0 ;;
esac

n() { printf '%s\n' "$LIST" | awk -F'\t' -v op="$1" '$1==op' | grep -c . || true; }
echo "### Terraform plan（${TF_ENV_LABEL:-本番}）"
echo
if [ -z "$LIST" ]; then
  echo "差分なし。"
  exit 0
fi
echo "追加 $(n create) ／ 変更 $(n update) ／ 作り直し $(n replace) ／ 削除 $(n delete)"
echo
echo "| 操作 | リソース |"
echo "| --- | --- |"
printf '%s\n' "$LIST" | while IFS=$'\t' read -r op addr _; do
  case "$op" in create) j=追加 ;; update) j=変更 ;; replace) j=作り直し ;; delete) j=削除 ;; *) j="$op" ;; esac
  echo "| $j | \`$addr\` |"
done
echo
echo "値（秘密・ARN など）は公開リポジトリのため出していません。"
if [ -n "$DANGER" ]; then
  echo
  echo "**止める対象の作り直し・削除が含まれます。** 自動の apply はしません。手順書（terraform-apply-runbook.md）に沿って手元で確認してください。"
  printf '%s\n' "$DANGER" | while IFS=$'\t' read -r op addr _; do echo "- $op: \`$addr\`"; done
  exit 3
fi
