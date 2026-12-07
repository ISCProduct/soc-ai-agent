#!/usr/bin/env bash
# 3D面接官モデル（.glb）を S3 からビルドコンテキストへ展開する（SOCAIAGENT-749）。
#
# 公開リポジトリには .glb を置かない（容量・差し替え）。Live2D と同様、非公開バケット経由。
# 使い方: ./automation/ops/fetch-avatar3d-assets.sh [宛先ディレクトリ]
#   既定の宛先は frontend/public/avatar3d
#   バケットは AVATAR3D_ASSETS_BUCKET（未指定なら LIVE2D_ASSETS_BUCKET）
#
# 置いたつもりで置けていない状態で three を有効にすると、毎セッション 404 のあと
# Live2D/2D へ落ちる。黙って進めず、揃っていなければ非ゼロで落ちる。
set -euo pipefail

DEST="${1:-frontend/public/avatar3d}"
BUCKET="${AVATAR3D_ASSETS_BUCKET:-${LIVE2D_ASSETS_BUCKET:-}}"

if [ -z "$BUCKET" ]; then
  echo "エラー: AVATAR3D_ASSETS_BUCKET（または LIVE2D_ASSETS_BUCKET）が未設定です" >&2
  exit 1
fi

mkdir -p "$DEST"
# --delete は付けない。宛先の README など Git 追跡ファイルを消さない。
aws s3 sync "s3://$BUCKET/avatar3d/" "$DEST/" --only-show-errors

required=(
  "interviewers/male.glb"
  "interviewers/female.glb"
)
missing=0
for f in "${required[@]}"; do
  if [ ! -s "$DEST/$f" ]; then
    echo "エラー: $DEST/$f が無い（または空）" >&2
    missing=1
  fi
done
if [ "$missing" -ne 0 ]; then
  echo "エラー: s3://$BUCKET/avatar3d/ の内容が不足しています。three を有効にしたままでは出せません" >&2
  exit 1
fi

echo "avatar3d 資産を配置しました:"
find "$DEST/interviewers" -type f -name '*.glb' 2>/dev/null | sort | sed "s|^$DEST/|  |"
