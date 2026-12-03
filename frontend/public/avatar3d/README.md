# 3D面接官モデル

`interviewers/male.glb` と `interviewers/female.glb` を置く（制作仕様の骨・表情名に従う）。

## 配置方針

| 環境 | 置き場所 |
|---|---|
| ローカル | このディレクトリに手置き（Git には入れない） |
| staging / 本番ビルド | 非公開 S3 `s3://$LIVE2D_ASSETS_BUCKET/avatar3d/` から `./automation/ops/fetch-avatar3d-assets.sh` で展開 |

- 公開リポジトリには `.glb` を入れない（Live2D 実行時モデルと同じ）。
- 検査: `npm run check:avatar3d`（ディレクトリ指定可）
- 配送手順: `docs/wiki/avatar3d-assets.md`
- 有効化: `NEXT_PUBLIC_AVATAR_RENDERER=three`
- S3 のキー例: `avatar3d/interviewers/male.glb` / `female.glb`
