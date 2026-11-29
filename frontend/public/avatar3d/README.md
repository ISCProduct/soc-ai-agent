# 3D面接官モデル

`interviewers/male.glb` と `interviewers/female.glb` を置く（制作仕様の骨・表情名に従う）。

- 公開リポジトリには入れない（S3 からビルド時に取り込む想定）。
- 検査: `npm run check:avatar3d -- public/avatar3d/interviewers/male.glb`
- 有効化: `NEXT_PUBLIC_AVATAR_RENDERER=three`
