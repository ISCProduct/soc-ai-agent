#!/usr/bin/env bash
# app-env の規約設定を稼働中インスタンスの .env に反映する。
set -euo pipefail

env_file=$1
config=$(jq -c '{terms_version, terms_body_base64, terms_reconsent_enabled}')
# 既存の app-env に設定が一切ない場合は、現在の設定を維持する。
if jq -e 'all(.[]; . == null)' <<< "$config" >/dev/null; then
  exit 0
fi

# 本文は改行やシェルの特殊文字を含められるよう Base64 で管理する。
# 3項目を同時に設定し、版や再同意フラグが .env の別の行に紛れ込まないようにする。
if ! jq -e '
  (.terms_version | type == "string" and test("^([0-9]{4}-[0-9]{2}-[0-9]{2})?$")) and
  (.terms_body_base64 | type == "string" and test("^[A-Za-z0-9+/]*={0,2}$")) and
  (.terms_reconsent_enabled == "true" or .terms_reconsent_enabled == "false")
' <<< "$config" >/dev/null; then
  echo "利用規約の app-env 設定が不正です。3項目を確認してください。" >&2
  exit 1
fi
jq -j '.terms_body_base64' <<< "$config" | base64 --decode >/dev/null

# 他の環境変数を保持し、規約設定だけを一括で置き換える。途中で失敗しても元の .env が残る。
tmp=$(mktemp "${env_file}.terms.XXXXXX")
trap 'rm -f -- "$tmp"' EXIT
sed -E '/^TERMS_(VERSION|BODY|BODY_BASE64|RECONSENT_ENABLED)=/d' "$env_file" > "$tmp"
jq -br 'to_entries[] | "\(.key | ascii_upcase)=\(.value)"' <<< "$config" >> "$tmp"
mv -- "$tmp" "$env_file"
