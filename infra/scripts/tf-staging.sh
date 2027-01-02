#!/usr/bin/env bash
# staging の terraform を、Secrets Manager の設定(tfvars / backend.hcl)で実行する。
# 設定の正は Secrets Manager の soc-app/terraform-staging。手元にファイルは置かない。
# 取り出したファイルと plan は一時ディレクトリに置き、終了時に必ず消す。
#
# 使い方:
#   infra/scripts/tf-staging.sh plan  [--show] [terraform plan の引数...]
#       要約(操作とリソースのアドレス)と照合値を出す。--show は plan 全文(値を含み得る。人が手元で読む用)
#   infra/scripts/tf-staging.sh apply <照合値> [plan と同じ引数...]
#       plan し直し、照合値が同じで、止める対象の作り直し・削除が無ければ apply する
#   infra/scripts/tf-staging.sh edit
#       設定を $EDITOR で直し、キー名と変化の有無を確かめてから Secrets Manager へ書き戻す(値は表示しない)
# 手順: docs/wiki/terraform-apply-runbook.md
set -euo pipefail

SECRET_ID=soc-app/terraform-staging
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
TF_DIR="$ROOT/infra/terraform/environments/staging"
export AWS_REGION="${AWS_REGION:-ap-northeast-1}"
unset TF_LOG

usage() { echo "使い方: $0 plan [--show] [args...] | apply <照合値> [args...] | edit" >&2; exit 2; }
die() { echo "NG: $*" >&2; exit 1; }
# アカウントIDと、エラーに引用される設定の値を伏せる
mask() { sed -E 's/[0-9]{12}/************/g; s/(=[[:space:]]*)".*"/\1"***"/g'; }

CMD="${1:-}"; shift || true
SHOW=0; EXPECT=""
case "$CMD" in
  plan) if [ "${1:-}" = --show ]; then SHOW=1; shift; fi ;;
  apply) EXPECT="${1:-}"; [ -n "$EXPECT" ] || usage; shift ;;
  edit) [ $# = 0 ] || usage ;;
  *) usage ;;
esac

umask 077
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
trap 'exit 130' INT TERM HUP

aws secretsmanager get-secret-value --secret-id "$SECRET_ID" --output json > "$TMP/secret.json" \
  || die "Secrets Manager から設定を取得できない"
VERSION=$(jq -r '.VersionId' "$TMP/secret.json")
jq -r '.SecretString' "$TMP/secret.json" > "$TMP/config.json"
jq -je '.tfvars' "$TMP/config.json" > "$TMP/terraform.tfvars" || die "シークレットにキー tfvars が無い"
jq -je '.backend_hcl' "$TMP/config.json" > "$TMP/backend.hcl" || die "シークレットにキー backend_hcl が無い"

# キー名と「追加/削除/変化あり」だけを出す(値は出さない)
# ponytail: 行頭の `名前 =` をキーの区切りにする簡易な読み方。字下げなしで入れ子を書くとキーが細かく分かれるだけ
keydiff() {
  awk '
    FNR==1 { k=""; here="" }
    { f = (FILENAME == ARGV[1]) ? 1 : 2 }
    here != "" { v[f,k] = v[f,k] $0 "\n"; t=$0; gsub(/[ \t]/, "", t); if (t == here) here=""; next }
    /^[ \t]*(#|\/\/|$)/ { next }
    /^[A-Za-z_][A-Za-z0-9_-]*[ \t]*=/ { k=$0; sub(/[ \t]*=.*/, "", k); has[f,k]=1; names[k]=1 }
    { v[f,k] = v[f,k] $0 "\n" }
    match($0, /<<-?[A-Za-z_][A-Za-z0-9_]*[ \t]*$/) { here=substr($0, RSTART, RLENGTH); gsub(/[< \t-]/, "", here) }
    END {
      for (k in names) {
        if (!((1,k) in has)) print "  " k ": 追加"
        else if (!((2,k) in has)) print "  " k ": 削除"
        else if (v[1,k] != v[2,k]) print "  " k ": 変化あり"
        else same++
      }
      print "  (変化なし " same+0 " 件)"
    }' "$1" "$2"
}

if [ "$CMD" = edit ]; then
  mkdir "$TMP/new"
  cp "$TMP/terraform.tfvars" "$TMP/backend.hcl" "$TMP/new/"
  # shellcheck disable=SC2086 # EDITOR="code --wait" のような引数つきを許す
  for f in terraform.tfvars backend.hcl; do ${EDITOR:-vi} "$TMP/new/$f"; done
  if cmp -s "$TMP/terraform.tfvars" "$TMP/new/terraform.tfvars" && cmp -s "$TMP/backend.hcl" "$TMP/new/backend.hcl"; then
    echo "変化なし。何もしない"; exit 0
  fi
  for f in terraform.tfvars backend.hcl; do
    [ -s "$TMP/new/$f" ] || die "$f が空。書き戻さない"
    if cmp -s "$TMP/$f" "$TMP/new/$f"; then echo "$f: 変化なし"; else echo "$f: 変化あり"; keydiff "$TMP/$f" "$TMP/new/$f"; fi
  done
  # 構文の誤りはエラーに値が引用されるので、内容は出さない
  terraform fmt -write=false -list=false "$TMP/new/terraform.tfvars" >/dev/null 2>&1 || die "terraform.tfvars の構文が誤っている。書き戻さない"
  printf '書き戻すには yes: '; read -r ans || ans=""
  [ "$ans" = yes ] || die "中止した。書き戻していない"
  now=$(aws secretsmanager get-secret-value --secret-id "$SECRET_ID" --query VersionId --output text)
  [ "$now" = "$VERSION" ] || die "編集中にシークレットが更新された。やり直す"
  jq --rawfile t "$TMP/new/terraform.tfvars" --rawfile b "$TMP/new/backend.hcl" \
    '.tfvars=$t | .backend_hcl=$b' "$TMP/config.json" > "$TMP/put.json"
  aws secretsmanager put-secret-value --secret-id "$SECRET_ID" --secret-string "file://$TMP/put.json" >/dev/null
  echo "OK: $SECRET_ID を更新した"
  exit 0
fi

# 手元の自動読み込みファイルがあると、Secrets Manager に無い値が混ざる
for f in "$TF_DIR"/*.auto.tfvars "$TF_DIR"/*.auto.tfvars.json "$TF_DIR/terraform.tfvars.json"; do
  [ ! -e "$f" ] || die "${f#"$ROOT"/} があると値が混ざる。退避する"
done
if [ -e "$TF_DIR/terraform.tfvars" ] && ! cmp -s "$TF_DIR/terraform.tfvars" "$TMP/terraform.tfvars"; then
  die "手元の terraform.tfvars が Secrets Manager と違う。必要な変更は edit で反映し、手元のファイルは削除する"
fi

"$ROOT/infra/scripts/tf-preflight.sh" staging --tfvars "$TMP/terraform.tfvars" || die "preflight が失敗。apply も plan もしない"

tf() { terraform -chdir="$TF_DIR" "$@" 2>"$TMP/err" || { tail -20 "$TMP/err" | mask >&2; die "terraform $1 に失敗"; }; }
tf init -input=false -reconfigure -backend-config="$TMP/backend.hcl" >/dev/null
tf plan -input=false -lock-timeout=60s -var-file="$TMP/terraform.tfvars" -out="$TMP/tf.plan" "$@" >/dev/null
tf show -json "$TMP/tf.plan" > "$TMP/plan.json"

rc=0; TF_ENV_LABEL=staging "$ROOT/infra/scripts/tf-plan-summary.sh" "$TMP/plan.json" || rc=$?
[ "$rc" = 0 ] || [ "$rc" = 3 ] || die "plan の要約に失敗"
DIGEST=$("$ROOT/infra/scripts/tf-plan-summary.sh" --digest "$TMP/plan.json")

if [ "$CMD" = plan ]; then
  [ "$SHOW" = 0 ] || tf show -no-color "$TMP/tf.plan" | mask
  echo
  echo "照合値: $DIGEST"
  exit 0
fi

[ "$rc" = 0 ] || die "止める対象の作り直し・削除がある。apply しない(手順書の「止める条件」)"
[ "$DIGEST" = "$EXPECT" ] || die "確認した plan と変更一覧が違う。plan からやり直す"
terraform -chdir="$TF_DIR" apply -input=false -lock-timeout=60s "$TMP/tf.plan" >"$TMP/apply.log" 2>&1 \
  || { tail -20 "$TMP/apply.log" | mask >&2; die "terraform apply に失敗"; }
grep '^Apply complete!' "$TMP/apply.log" || true
"$ROOT/infra/scripts/tf-preflight.sh" staging --post
