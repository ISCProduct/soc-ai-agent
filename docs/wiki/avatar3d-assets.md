# 3D面接官の資産配送

AI面接の3D面接官（`NEXT_PUBLIC_AVATAR_RENDERER=three`）は、**リポジトリに入っていない `.glb`** を使います。
入口は `frontend/app/interview/components/InterviewerAvatar.tsx`。three が失敗したときは Live2D、それも駄目なら 2D に落ちます。面接自体は止まりません。

## リポジトリに置かないもの

| 対象 | 置けるか |
|---|---|
| `male.glb` / `female.glb` | 置かない（容量・差し替え。`.gitignore` の `frontend/public/avatar3d/*`） |
| 制作用の Blender ファイル・テクスチャ元 | 置かない。S3 の `avatar3d/` にも混ぜない |

`frontend/public/avatar3d/README.md` だけを Git に残します。

## どこから来るのか

非公開バケットの `avatar3d/` を、デプロイ時に `frontend/public/avatar3d/` へ同期します。

```
s3://$LIVE2D_ASSETS_BUCKET/avatar3d/
  interviewers/male.glb
  interviewers/female.glb
```

**`avatar3d/` の下には実行時に要るものだけを置いてください。** このプレフィックスはまるごと `public/` に同期され、ブラウザへ配信されます。制作用のファイルを混ぜるとイメージに入って公開されます。

展開は `automation/ops/fetch-avatar3d-assets.sh`。staging と本番の frontend ビルド直前に呼び、その直後に `npm run check:avatar3d` で骨・表情を検査します。ファイルが空、または検査に落ちるとデプロイは失敗します。

表示の既定 `three` は **staging だけ**です。本番は Live2D のままにし、staging で口パクを見てから別の変更で切り替えます。

### 資産を差し替えるとき

```bash
aws s3 sync ./新しい資産/ s3://soc-build-assets-508897596159/avatar3d/
```

S3 を更新しただけではイメージは再ビルドされません。`frontend/` の変更を含むデプロイか、手動実行が必要です。
