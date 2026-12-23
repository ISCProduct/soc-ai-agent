#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
env_file="$WORK/.env"
sync_terms() { bash "$ROOT/infra/staging/sync-terms-env.sh" "$env_file"; }

printf 'OTHER=value\nTERMS_VERSION=2026-12-17\nTERMS_BODY=old\nTERMS_RECONSENT_ENABLED=true\n' > "$env_file"
cp "$env_file" "$WORK/before"
# 既存の app-env が規約設定を含まない間は上書きしない。
printf '{"other":"secret"}' | sync_terms
cmp "$env_file" "$WORK/before"

body=$'第1条\n$5 と引用符 " を含む。\n'
encoded=$(printf '%s' "$body" | base64 | tr -d '\n')
jq -n --arg body "$encoded" '{terms_version:"2026-12-21",terms_body_base64:$body,terms_reconsent_enabled:"false"}' | sync_terms
grep -Fx 'OTHER=value' "$env_file"
grep -Fx 'TERMS_VERSION=2026-12-21' "$env_file"
grep -Fx 'TERMS_RECONSENT_ENABLED=false' "$env_file"
grep -Fx "TERMS_BODY_BASE64=$encoded" "$env_file"
! grep -q '^TERMS_BODY=' "$env_file"
test "$(grep -c '^TERMS_VERSION=' "$env_file")" = 1

cp "$env_file" "$WORK/before"
if printf '{"terms_version":"invalid","terms_body_base64":"!","terms_reconsent_enabled":"true"}' | sync_terms; then
  echo '不正な設定が同期された' >&2
  exit 1
fi
cmp "$env_file" "$WORK/before"

printf '{"terms_version":"","terms_body_base64":"","terms_reconsent_enabled":"false"}' | sync_terms
grep -Fx 'TERMS_VERSION=' "$env_file"
grep -Fx 'TERMS_BODY_BASE64=' "$env_file"
grep -Fx 'TERMS_RECONSENT_ENABLED=false' "$env_file"
echo 'OK: 規約設定の更新・停止・失敗時の保持'
