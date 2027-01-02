#!/usr/bin/env bash
# tf-staging.sh の自己チェック。aws / terraform / gh を PATH 先頭のフェイクに差し替える。
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/tmp" "$T/repo/infra/scripts" "$T/repo/infra/terraform/environments/staging"
cp "$HERE"/../tf-staging.sh "$HERE"/../tf-preflight.sh "$HERE"/../tf-plan-summary.sh "$T/repo/infra/scripts/"
SCRIPT="$T/repo/infra/scripts/tf-staging.sh"
TF_DIR="$T/repo/infra/terraform/environments/staging"

SECRET_VALUE="s3cr3t-value-should-never-appear"
printf 'plain = "%s"\nkeep = "k"\ngone = 1\n' "$SECRET_VALUE" > "$T/tfvars"
printf 'bucket = "b"\n' > "$T/backend"
jq -n --rawfile t "$T/tfvars" --rawfile b "$T/backend" '{tfvars:$t, backend_hcl:$b}' > "$T/config.json"

# フェイク aws。put-secret-value の中身は $T/put.json に残す
cat > "$T/bin/aws" <<'FAKE'
#!/usr/bin/env bash
case "$1 $2" in
  "secretsmanager get-secret-value")
    case "$*" in
      *"--query VersionId"*) echo "${FAKE_NOW_VERSION:-v1}" ;;
      *) jq -n --rawfile s "$FAKE_DIR/config.json" '{VersionId:"v1", SecretString:$s}' ;;
    esac ;;
  "secretsmanager put-secret-value")
    for a in "$@"; do case "$a" in file://*) cp "${a#file://}" "$FAKE_DIR/put.json" ;; esac; done ;;
  "rds describe-db-instances") echo available ;;
  *) exit 1 ;;
esac
FAKE
cat > "$T/bin/terraform" <<'FAKE'
#!/usr/bin/env bash
case "$*" in
  fmt*) exit 0 ;;
  *" show -json "*) printf '{"resource_changes":[{"address":"aws_x.a","type":"%s","change":{"actions":%s}}]}\n' \
      "${FAKE_TYPE:-aws_x}" "${FAKE_ACTIONS:-[\"update\"]}" ;;
  *" plan "*) [ -z "${FAKE_PLAN_FAIL:-}" ] || { echo "  3: plain = \"$FAKE_PLAN_FAIL\" 123456789012" >&2; exit 1; } ;;
  *" apply "*) echo applied >> "$FAKE_DIR/applied"; echo "Apply complete! Resources: 0 added" ;;
esac
FAKE
printf '#!/usr/bin/env bash\necho 0\n' > "$T/bin/gh"
# フェイク editor。tfvars だけ書き換える
cat > "$T/bin/fake-editor" <<'FAKE'
#!/usr/bin/env bash
case "$1" in *.tfvars) printf 'plain = "%s-new"\nkeep = "k"\nadded = <<EOT\nabc123==\nEOT\n' "s3cr3t-value-should-never-appear" > "$1" ;; esac
FAKE
chmod +x "$T/bin/"*

FAILED=0; OUT=""
run() { # 名前 期待終了コード [env...] -- コマンド
  local name="$1" want="$2" rc; shift 2
  OUT=$(env PATH="$T/bin:$PATH" TMPDIR="$T/tmp" FAKE_DIR="$T" "$@" 2>&1); rc=$?
  # shellcheck disable=SC2001 # 行頭の字下げは sed が分かりやすい
  if [ "$rc" != "$want" ]; then echo "FAIL: $name (exit=$rc, want=$want)"; sed 's/^/    /' <<<"$OUT"; FAILED=1
  elif grep -qE "$SECRET_VALUE|123456789012|abc123" <<<"$OUT"; then echo "FAIL: $name 値が出力された"; FAILED=1
  elif [ -n "$(ls -A "$T/tmp")" ]; then echo "FAIL: $name 一時ファイルが残った"; FAILED=1
  else echo "PASS: $name"; fi
}
has() { grep -qF "$1" <<<"$OUT" || { echo "FAIL: 出力に「$1」が無い"; FAILED=1; }; }

run "plan→0" 0 "$SCRIPT" plan
DIGEST=$(echo "$OUT" | sed -n 's/^照合値: //p')
run "照合値が同じ apply→0" 0 "$SCRIPT" apply "$DIGEST"
[ -f "$T/applied" ] || { echo "FAIL: apply が呼ばれていない"; FAILED=1; }
rm -f "$T/applied"
run "照合値が違う→非0" 1 "$SCRIPT" apply deadbeef
run "止める対象→非0" 1 FAKE_TYPE=aws_db_instance FAKE_ACTIONS='["delete"]' "$SCRIPT" apply "$DIGEST"
[ ! -f "$T/applied" ] || { echo "FAIL: 止めるべき apply が実行された"; FAILED=1; }
run "plan 失敗でも値を出さず後片付け" 1 FAKE_PLAN_FAIL="$SECRET_VALUE" "$SCRIPT" plan
cp "$T/tfvars" "$TF_DIR/terraform.tfvars"
run "手元の tfvars が同じ→0" 0 "$SCRIPT" plan
echo 'extra = 1' >> "$TF_DIR/terraform.tfvars"
run "手元の tfvars が違う→非0" 1 "$SCRIPT" plan
rm "$TF_DIR/terraform.tfvars"

run "edit を中止→書き戻さない" 1 EDITOR=fake-editor bash -c "echo no | '$SCRIPT' edit"
[ ! -f "$T/put.json" ] || { echo "FAIL: 中止したのに書き戻した"; FAILED=1; }
run "編集中に別の更新→書き戻さない" 1 EDITOR=fake-editor FAKE_NOW_VERSION=v2 bash -c "echo yes | '$SCRIPT' edit"
[ ! -f "$T/put.json" ] || { echo "FAIL: 競合したのに書き戻した"; FAILED=1; }
run "edit→0" 0 EDITOR=fake-editor bash -c "echo yes | '$SCRIPT' edit"
has "plain: 変化あり"; has "added: 追加"; has "gone: 削除"; has "変化なし 1 件"; has "backend.hcl: 変化なし"
jq -e '(.tfvars | contains("-new")) and .backend_hcl == "bucket = \"b\"\n"' "$T/put.json" >/dev/null \
  || { echo "FAIL: 書き戻した内容が違う"; FAILED=1; }

[ "$FAILED" = 0 ] && echo "all passed"
exit $FAILED
