#!/usr/bin/env bash
# tf-plan-summary.sh の自己チェック(jq だけで動く。AWS・terraform は使わない)
set -uo pipefail
S="$(cd "$(dirname "$0")/.." && pwd)/tf-plan-summary.sh"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
FAIL=0
check() { if eval "$2"; then echo "ok   $1"; else echo "NG   $1"; FAIL=1; fi; }

cat > "$T/safe.json" <<'J'
{"resource_changes":[
 {"address":"aws_elasticache_serverless_cache.valkey","type":"aws_elasticache_serverless_cache","change":{"actions":["create"],"after":{"name":"secret-should-not-leak"}}},
 {"address":"aws_secretsmanager_secret_version.redis_url","type":"aws_secretsmanager_secret_version","change":{"actions":["update"],"after":{"secret_string":"rediss://app:SUPERSECRET@x"}}},
 {"address":"aws_elasticache_replication_group.redis","type":"aws_elasticache_replication_group","change":{"actions":["delete"]}},
 {"address":"aws_iam_role.x","type":"aws_iam_role","change":{"actions":["no-op"]}},
 {"address":"data.aws_caller_identity.current","type":"aws_caller_identity","change":{"actions":["read"]}}
]}
J
out=$("$S" "$T/safe.json"); rc=$?
check "止める対象が無ければ 0" '[ $rc = 0 ]'
check "件数を数える" 'printf "%s" "$out" | grep -q "追加 1 ／ 変更 1 ／ 作り直し 0 ／ 削除 1"'
check "値を出さない" '! printf "%s" "$out" | grep -qE "SUPERSECRET|secret-should-not-leak"'
check "no-op と read は出さない" '! printf "%s" "$out" | grep -qE "aws_iam_role.x|caller_identity"'
check "--count" '[ "$("$S" --count "$T/safe.json")" = 3 ]'

cat > "$T/danger.json" <<'J'
{"resource_changes":[
 {"address":"module.rds.aws_db_instance.this","type":"aws_db_instance","change":{"actions":["delete","create"]}},
 {"address":"aws_secretsmanager_secret.redis_url","type":"aws_secretsmanager_secret","change":{"actions":["delete"]}},
 {"address":"aws_secretsmanager_secret_version.redis_url","type":"aws_secretsmanager_secret_version","change":{"actions":["update"]}}
]}
J
out=$("$S" "$T/danger.json"); rc=$?
check "RDS の作り直し・シークレットの削除は 3" '[ $rc = 3 ]'
check "止める対象を列挙する" 'printf "%s" "$out" | grep -q "replace: \`module.rds.aws_db_instance.this\`" && printf "%s" "$out" | grep -q "delete: \`aws_secretsmanager_secret.redis_url\`"'

# 手順書の「止める条件」にあるもの(ターゲットグループ・シークレットの version)と、chroma のデータを持つ EFS
for t in aws_lb_target_group aws_secretsmanager_secret_version aws_efs_file_system; do
  echo "{\"resource_changes\":[{\"address\":\"$t.x\",\"type\":\"$t\",\"change\":{\"actions\":[\"delete\"]}}]}" > "$T/d-$t.json"
  "$S" "$T/d-$t.json" >/dev/null; rc=$?
  check "$t の削除は 3" '[ $rc = 3 ]'
done

echo '{"resource_changes":[]}' > "$T/empty.json"
check "差分なし" '"$S" "$T/empty.json" | grep -q "差分なし" && [ "$("$S" --count "$T/empty.json")" = 0 ]'

d1=$("$S" --digest "$T/safe.json")
jq '.resource_changes[0].change.after.name="changed-value"' "$T/safe.json" > "$T/safe2.json"
check "値だけが違っても digest は同じ" '[ "$d1" = "$("$S" --digest "$T/safe2.json")" ]'
check "変更一覧が違えば digest も違う" '[ "$d1" != "$("$S" --digest "$T/danger.json")" ]'
check "使い方の誤りは 2" '"$S" /nonexistent >/dev/null 2>&1; [ $? = 2 ]'
exit $FAIL
