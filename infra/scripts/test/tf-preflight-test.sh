#!/usr/bin/env bash
# tf-preflight.sh の自己チェック。aws / gh を PATH 先頭のフェイクに差し替える。
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="$HERE/../tf-preflight.sh"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin"

# フェイク aws。FAKE_IMG: 稼働 image、FAKE_DESIRED: desiredCount、FAKE_ECR_MISSING=1 で ECR に無い扱い
cat > "$T/bin/aws" <<'FAKE'
#!/usr/bin/env bash
case "$1 $2" in
  "ecs describe-services") echo "${FAKE_DESIRED:-1} ${FAKE_DESIRED:-1} arn:aws:ecs:ap-northeast-1:123456789012:task-definition/soc-app-x:1" ;;
  "ecs describe-task-definition") echo "x	${FAKE_IMG}" ;;
  "ecr describe-images") [ "${FAKE_ECR_MISSING:-0}" = 1 ] && exit 254; exit 0 ;;
  "rds describe-db-instances") echo available ;;
  *) exit 1 ;;
esac
FAKE
# フェイク gh。FAKE_RUNNING: in_progress の件数
cat > "$T/bin/gh" <<'FAKE'
#!/usr/bin/env bash
case "$*" in *in_progress*) echo "${FAKE_RUNNING:-0}" ;; *) echo 0 ;; esac
FAKE
chmod +x "$T/bin/aws" "$T/bin/gh"

REAL="123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/soc-backend:abc"
mk_tfvars() { # $1=image $2=desired
  cat > "$T/tfvars" <<EOT
backend_image = "$1"
frontend_image = "$1"
rag_review_image = "$1"
backend_desired_count = $2
frontend_desired_count = $2
rag_review_desired_count = $2
EOT
}

FAILED=0
run() { # 名前 期待終了コード [env...] -- 追加引数
  local name="$1" want="$2"; shift 2
  local out rc
  out=$(env PATH="$T/bin:$PATH" "$@" 2>&1); rc=$?
  if [ "$rc" != "$want" ]; then echo "FAIL: $name (exit=$rc, want=$want)"; echo "$out" | sed 's/^/    /'; FAILED=1
  elif echo "$out" | grep -q 123456789012; then echo "FAIL: $name アカウントIDがマスクされていない"; FAILED=1
  else echo "PASS: $name"; fi
}

mk_tfvars "$REAL" 1
run "差分なし→0" 0 FAKE_IMG="$REAL" FAKE_DESIRED=1 "$SCRIPT" prod --tfvars "$T/tfvars"
run "desired 差分→非0" 1 FAKE_IMG="$REAL" FAKE_DESIRED=0 "$SCRIPT" prod --tfvars "$T/tfvars"
run "image 差分→非0" 1 FAKE_IMG="${REAL%abc}def" FAKE_DESIRED=1 "$SCRIPT" prod --tfvars "$T/tfvars"
run "Deploy 実行中→非0" 1 FAKE_IMG="$REAL" FAKE_DESIRED=1 FAKE_RUNNING=1 "$SCRIPT" prod --tfvars "$T/tfvars"
run "--skip-deploy-check は Deploy 実行中でも→0" 0 FAKE_IMG="$REAL" FAKE_DESIRED=1 FAKE_RUNNING=1 "$SCRIPT" prod --tfvars "$T/tfvars" --skip-deploy-check
run "ECR に無い→非0" 1 FAKE_IMG="$REAL" FAKE_DESIRED=1 FAKE_ECR_MISSING=1 "$SCRIPT" prod --tfvars "$T/tfvars"
run "--post は tfvars 不問で成功" 0 FAKE_IMG="$REAL" FAKE_DESIRED=1 "$SCRIPT" prod --post --tfvars "$T/none"
PH="ACCOUNT_ID.dkr.ecr.ap-northeast-1.amazonaws.com/soc-backend:latest"
mk_tfvars "$PH" 1
run "tfvars プレースホルダ→非0" 1 FAKE_IMG="$REAL" FAKE_DESIRED=1 "$SCRIPT" prod --tfvars "$T/tfvars"
mk_tfvars "$REAL" 1
run "稼働側プレースホルダ→非0" 1 FAKE_IMG="$PH" FAKE_DESIRED=1 "$SCRIPT" prod --tfvars "$T/tfvars"

# --write: 差分がコピーに書かれ、再実行で 0 になる
mk_tfvars "$REAL" 0
env PATH="$T/bin:$PATH" FAKE_IMG="$REAL" FAKE_DESIRED=1 "$SCRIPT" prod --tfvars "$T/tfvars" --write >/dev/null 2>&1
run "--write 後は差分なし→0" 0 FAKE_IMG="$REAL" FAKE_DESIRED=1 "$SCRIPT" prod --tfvars "$T/tfvars"

[ "$FAILED" = 0 ] && echo "all passed"
exit $FAILED
