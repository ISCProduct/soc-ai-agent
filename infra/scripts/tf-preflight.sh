#!/usr/bin/env bash
# terraform apply の事前/事後確認（読み取りのみ。AWS・tfvars を書き換えない。--write 除く）
#
# 使い方:
#   infra/scripts/tf-preflight.sh <prod|staging> [--post] [--tfvars FILE] [--write] [--skip-deploy-check]
#     既定      apply 前。稼働中の image/desiredCount と tfvars を比較し、差分があれば非0
#     --post    apply 後。稼働中タスク定義の image が ECR に在るか、running==desired かだけ確認
#     --tfvars  比較する tfvars（既定: infra/terraform/environments/<env>/terraform.tfvars）
#     --write   差分を --tfvars のファイルへ書き込む（worktree 側のコピー専用。メイン作業ツリーには使わない）
#     --skip-deploy-check  Deploy 実行中の確認を飛ばす（plan だけの PR 用。apply する前には使わない）
# 終了コード: 0=問題なし / 1=問題あり / 2=使い方の誤り
# 手順: docs/wiki/terraform-apply-runbook.md
set -uo pipefail

ENV_NAME="${1:-}"; shift || true
POST=0; WRITE=0; TFVARS=""; DEPLOY_CHECK=1
while [ $# -gt 0 ]; do
  case "$1" in
    --post) POST=1 ;;
    --write) WRITE=1 ;;
    --skip-deploy-check) DEPLOY_CHECK=0 ;;
    --tfvars) TFVARS="${2:-}"; shift ;;
    *) echo "不明な引数: $1" >&2; exit 2 ;;
  esac
  shift
done
case "$ENV_NAME" in
  prod) PROJECT="soc-app"; SERVICES="backend frontend rag-review chroma"; RDS_ID="soc-app-mysql" ;;
  staging) PROJECT="soc-stg"; SERVICES=""; RDS_ID="soc-stg-mysql" ;; # staging は EC2 上の compose で ECS サービスなし
  *) echo "使い方: $0 <prod|staging> [--post] [--tfvars FILE] [--write]" >&2; exit 2 ;;
esac

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
[ -n "$TFVARS" ] || TFVARS="$ROOT/infra/terraform/environments/$ENV_NAME/terraform.tfvars"
FAIL=0

# アカウントIDなど12桁数字は常にマスクして出す
say() { printf '%s\n' "$*" | sed -E 's/[0-9]{12}/************/g'; }
bad() { say "NG: $*"; FAIL=1; }
ok()  { say "OK: $*"; }

# tfvars の値（クォートとコメントを除く）。無ければ空
tfval() {
  [ -f "$TFVARS" ] || return 0
  grep -E "^$1[[:space:]]*=" "$TFVARS" | tail -1 | sed -E 's/^[^=]*=[[:space:]]*"?([^"#]*)"?.*/\1/' | sed -E 's/[[:space:]]+$//'
}

is_placeholder() { case "$1" in *ACCOUNT_ID*|*xxxx*|*"<"*|*REPLACE*) return 0 ;; esac; return 1; }

# image が ECR に在るか。ECR 以外（chromadb/chroma 等）は対象外で成功扱い
ecr_has() {
  local img="$1" path repo ref
  case "$img" in *.dkr.ecr.*.amazonaws.com/*) ;; *) return 0 ;; esac
  path="${img#*/}"
  case "$path" in
    *@*) repo="${path%@*}"; ref="imageDigest=${path#*@}" ;;
    *:*) repo="${path%:*}"; ref="imageTag=${path##*:}" ;;
    *) repo="$path"; ref="imageTag=latest" ;;
  esac
  aws ecr describe-images --repository-name "$repo" --image-ids "$ref" >/dev/null 2>&1
}

say "== tf-preflight $ENV_NAME ($([ $POST = 1 ] && echo 事後 || echo 事前)) =="

# 1. Deploy ワークフローが動いていないこと（apply と競合させない）
if [ $POST = 0 ] && [ $DEPLOY_CHECK = 1 ]; then
  if n=$(gh run list --workflow Deploy --status in_progress --json databaseId --jq length 2>/dev/null) && \
     q=$(gh run list --workflow Deploy --status queued --json databaseId --jq length 2>/dev/null); then
    if [ "$((n + q))" -gt 0 ]; then bad "Deploy ワークフローが実行中/待機中（$((n + q)) 件）。完了を待つ"; else ok "Deploy ワークフローは動いていない"; fi
  else
    bad "gh で Deploy の実行状況を取得できない（gh auth / リポジトリを確認）"
  fi
fi

# 2. RDS 状態（stopped だとクラス変更不可。起動はコストと公開URLに影響するので自動では起動しない）
rds=$(aws rds describe-db-instances --db-instance-identifier "$RDS_ID" --query 'DBInstances[0].DBInstanceStatus' --output text 2>/dev/null || echo unknown)
say "RDS $RDS_ID: $rds"
[ "$rds" = "available" ] || say "  注意: available 以外。RDS クラス変更や ECS 起動を伴う apply の前に状態を確認する"

# 3. tfvars のプレースホルダ・存在
if [ $POST = 0 ]; then
  if [ ! -f "$TFVARS" ]; then
    bad "tfvars が無い: ${TFVARS#$ROOT/}"
  else
    for v in backend_image frontend_image rag_review_image rag_image; do
      val=$(tfval "$v")
      [ -n "$val" ] || continue
      if is_placeholder "$val"; then bad "$v がプレースホルダ: $val"; fi
    done
  fi
fi

# 4. サービスごとの稼働 image / desiredCount
FIXES=""
for svc in $SERVICES; do
  line=$(aws ecs describe-services --cluster "$PROJECT" --services "$svc" \
    --query 'services[0].[desiredCount,runningCount,taskDefinition]' --output text 2>/dev/null) || line=""
  if [ -z "$line" ] || [ "$line" = "None" ]; then bad "$svc: サービスを取得できない"; continue; fi
  set -- $line; desired="$1"; running="$2"; td="$3"
  img=$(aws ecs describe-task-definition --task-definition "$td" \
    --query 'taskDefinition.containerDefinitions[].[name,image]' --output text 2>/dev/null \
    | awk -v s="$svc" '$1==s {print $2; f=1; exit} NR==1 {first=$2} END {if (!f) print first}' | head -1)
  say "$svc: desired=$desired running=$running td=${td##*/}"
  say "  image=$img"
  [ -n "$img" ] || { bad "$svc: タスク定義の image を取得できない"; continue; }

  if is_placeholder "$img"; then bad "$svc: 稼働 image がプレースホルダ"; fi
  if ecr_has "$img"; then :; else bad "$svc: image が ECR に存在しない（ライフサイクルで失効の可能性）"; fi
  if [ "$POST" = 1 ] && [ "$desired" != "$running" ]; then bad "$svc: desired($desired) と running($running) が一致しない"; fi

  [ $POST = 0 ] || continue
  # 5. tfvars との差分（変数名は サービス名のハイフンを _ に置換）
  var="${svc//-/_}"
  case "$svc" in
    chroma) ;; # image は main.tf 固定、desired は変数なし
    *)
      cur=$(tfval "${var}_image")
      if [ "$cur" != "$img" ]; then bad "${var}_image が稼働と違う"; FIXES="$FIXES${var}_image=$img"$'\n'; fi
      cur=$(tfval "${var}_desired_count")
      if [ "$cur" != "$desired" ]; then
        bad "${var}_desired_count が稼働と違う（tfvars=${cur:-未設定} / 稼働=$desired）"
        FIXES="$FIXES${var}_desired_count=$desired"$'\n'
      fi
      ;;
  esac
done

if [ -n "$FIXES" ]; then
  say ""
  say "tfvars をこう直す案（自動では書き換えない。アカウントIDは伏字。実値は --write でコピーへ書ける）:"
  printf '%s' "$FIXES" | while IFS='=' read -r k v; do
    case "$k" in *_image) say "  $k = \"$v\"" ;; *) say "  $k = $v" ;; esac
  done
  if [ $WRITE = 1 ]; then
    printf '%s' "$FIXES" | while IFS='=' read -r k v; do
      case "$k" in *_image) new="$k = \"$v\"" ;; *) new="$k = $v" ;; esac
      if grep -qE "^$k[[:space:]]*=" "$TFVARS"; then
        awk -v k="$k" -v n="$new" '$0 ~ "^"k"[ \t]*=" {print n; next} {print}' "$TFVARS" > "$TFVARS.tmp" && mv "$TFVARS.tmp" "$TFVARS"
      else
        printf '%s\n' "$new" >> "$TFVARS"
      fi
    done
    say "  -> $TFVARS を更新した（コピー専用。コミットしない）"
  fi
fi

say ""
if [ $FAIL = 0 ]; then say "結果: 問題なし"; else say "結果: 問題あり。上の NG を解消するまで apply しない"; fi
exit $FAIL
