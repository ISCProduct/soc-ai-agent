# terraform apply 手順書（本番 / staging）

本番・staging の `terraform apply` を、人または AI が安全に最後まで進めるための手順。
事前/事後確認は `infra/scripts/tf-preflight.sh`、AI 用の要約は `.claude/skills/terraform-apply/SKILL.md`。

## 1. 対象と判断表

| 環境 | ディレクトリ | 実行基盤 | state |
|------|-------------|----------|-------|
| 本番 | `infra/terraform/environments/prod` | ECS on Fargate（クラスタ `soc-app`: backend / frontend / rag-review / chroma） | S3（`-backend-config=backend.hcl`） |
| staging | `infra/terraform/environments/staging` | EC2 上の compose（ECS サービスなし） | S3（同上） |

`backend.hcl` と `terraform.tfvars` は git 管理外（`.gitignore` 済み）。

- **staging**: 正は Secrets Manager の `soc-app/terraform-staging`。手元にファイルは置かず、`infra/scripts/tf-staging.sh` を使う（下の「staging の plan / apply」）。
- **本番**: 手元で実行するときはメインの作業ツリーにある実ファイルを使う。worktree で作業するときはコピーし、**終わったら削除する**。

| 状況 | apply が要るか | いつ・誰が |
|------|---------------|-----------|
| アプリ（Go / Next.js / Python）だけの変更 | 不要（CI のデプロイが image を差し替える） | - |
| `infra/terraform/` の変更を含む PR | 要る | PR が main にマージされ、本番デプロイ完了後に運用担当 |
| タスク定義の環境変数・コンテナ構成を変える変更 | 要る。さらに次の本番デプロイ or 強制再デプロイで反映 | 同上 |
| 一斉利用日の値（`peak.tfvars.example`） | 当日前に適用、終了後に戻す | 運用担当 |

staging は develop にマージ後、下の手順で適用する。

### staging の plan / apply

どの端末でも、AWS の認証と `terraform` / `jq` / `gh` があれば実行できる。

```bash
infra/scripts/tf-staging.sh plan              # 事前確認 → init → plan。変更一覧と照合値を出す
infra/scripts/tf-staging.sh apply <照合値>     # plan し直し、照合値が同じなら apply → 事後確認
```

- **最新の develop を取り込んだ作業ツリーで実行する**。古いブランチや main で plan すると、develop にだけある定義が「削除」として出る。身に覚えのない削除があれば apply しない。
- 設定は実行のたびに Secrets Manager から一時ディレクトリ（本人のみ読める）へ取り出し、終了時に plan ファイルごと削除する。事前確認（§2）はスクリプトが実行する。
- `apply` は、止める対象（§3）の作り直し・削除があるとき、または確認した plan と変更一覧が違うときは実行しない。照合するのは操作とリソースのアドレスだけで、属性の値は照合しない。
- 出力は操作とアドレスだけ。属性まで読むときは人が手元で `plan --show` を使う（値を含み得るので、出力を共有しない。AI は使わない）。
- `-target` などの引数は `plan` と `apply` の両方に同じものを付ける。
- 手元の `terraform.tfvars` が残っていて中身が違うと実行しない。

設定を変えるとき（変数の追加・値の変更）:

```bash
infra/scripts/tf-staging.sh edit              # $EDITOR で直す → キー名と変化の有無を確認 → yes で書き戻す
```

新しい変数を足す PR は、マージ前にここで値を入れておく。直前の版は Secrets Manager の `AWSPREVIOUS` に残る。

## 2. 事前確認

```bash
cd <repo>
infra/scripts/tf-preflight.sh prod      # staging は staging
```

確認する内容と、失敗したときの対処:

| 確認 | 失敗時 |
|------|--------|
| GitHub Actions の `Deploy` が実行中/待機中でない | 完了を待つ。デプロイ中は apply しない |
| 稼働中の image / desiredCount と tfvars の `*_image` / `*_desired_count` が一致 | 表示された案どおり tfvars を直す（`--write` で tfvars のコピーへ書ける） |
| image にプレースホルダ（`ACCOUNT_ID` 等）がない | 実値に直す |
| 稼働中タスク定義の image が ECR に存在する | ECR は直近 20 件のみ保持。無い image を指していたら、存在するタグへ戻す |
| RDS の状態（`available` / `stopped`） | `stopped` のときは §5 の RDS クラス変更をしない |

なぜ必要か: CI が ECS に直接新しいタスク定義を登録するため、terraform の image 変数は実態とずれる。ずれたまま apply すると、存在しない image や desired=0 に書き換えて本番が落ちる（`aws_ecs_service` は `desired_count` を `ignore_changes` しているが、オートスケーリングの min は変数の値を使う）。

本番は普段停止している（`prod-uptime-scheduler.yml`、展示・指定日のみ稼働）。**稼働日か停止日かで tfvars の期待値が変わる**。停止日は desired=0 が正で、稼働日は 1 以上。preflight は「いまの実態」に合わせる案を出すので、稼働日に tfvars を実態へ寄せたまま停止日に apply すると、min が稼働値で残る点に注意する。

## 3. plan の読み方

本番を手元で実行する場合（staging は §1 の `tf-staging.sh`）:

```bash
cd infra/terraform/environments/<env>
terraform init -backend-config=backend.hcl
terraform plan -lock-timeout=60s -out=tf.plan
```

- 差分は要約する: 追加 / 変更 / 削除の数と、対象リソースの種別。
- `aws_ecs_task_definition` の `must be replaced` は通常動作（image やコンテナ定義が変わったとき）。サービス側は task_definition を `ignore_changes` しているので、置換だけでは稼働中のタスクは入れ替わらない。反映は次の本番デプロイ or 強制再デプロイ。

### 止める条件（1つでも該当したら apply しない）

- `aws_db_instance`（RDS）の replace / destroy
- `aws_ecs_service` / `aws_ecs_cluster` の destroy や replace
- `aws_lb` / `aws_lb_target_group` / `aws_cloudfront_distribution` の destroy や replace
- Secrets Manager の secret や version の destroy（値の消失）
  - 例外: 課題の手順書が想定内と明記した version の置換（例: [redis-jobs.md](./redis-jobs.md)「パスワードのローテーション」手順2の `soc-app/redis-url`）。secret 本体の destroy / replace が無く、置換がその手順書の対象だけであることを承認者が plan で確かめてから、手元で apply する
  - ローテーションでは、`random_password.valkey_app_a` / `_b` のうち **`valkey_app_active` で現行の側の置換**が plan に出ていたら止める（非現行側を作り直す手順1と取り違えている）
- image が プレースホルダ、または ECR に存在しない
- 変数ファイル由来で `desired_count` / `min_capacity` が実態と違う値へ変わる
- 手元の PR にない、想定外の変更が出ている（先に原因を調べる。tfvars の乖離が典型）

止めた場合は、tfvars を直して plan をやり直すか、課題の担当へ相談する。

## 4. apply と事後確認

```bash
terraform apply tf.plan            # 直前の plan をそのまま適用
```

課題によっては `-target` で先に作るものがある（§5）。`-target` は例外で、最後は必ず全体を apply して差分を 0 にする。

事後確認:

```bash
infra/scripts/tf-preflight.sh prod --post   # 各サービスの image が ECR に在り、running == desired
terraform plan -lock-timeout=60s            # 差分が出ないこと
```

- ECS タスクが running（上のスクリプトで確認）
- ログに期待行（課題別の節を参照）: `aws logs tail /ecs/soc-app/<service> --since 10m`
- ALB / 公開 URL のヘルス: `公開 URL の `/health` を `curl` で確認（稼働日のみ。停止日は 503 が正常）
- スモーク: `automation/deploy-smoke/` の既存手順、`make rag-smoke`（RAG）
- `container_definitions` の変更は、反映時にタスクの入れ替えが走る（`minimumHealthyPercent=0` / `maximumPercent=100` のため短時間停止あり）。ALB の `deregistration_delay` は別途確認する。利用の少ない時間に行う

## 4.5 CD（GitHub Actions）（SOCAIAGENT-979）

本番（`infra/terraform/environments/prod`）は `.github/workflows/terraform-prod.yml` で plan / apply する。手元での apply は、CD が止めた変更（下の「止める対象」）と初回の準備だけにする。

| きっかけ | 動き |
| --- | --- |
| 本番の Terraform を触る PR（同じリポジトリから） | plan ロールで plan → 値を含まない要約（操作とリソースのアドレスだけ）を PR にコメント。止める対象があれば失敗 |
| main への push | Deploy の完了を待つ → `tf-preflight.sh --write` で稼働中の image / desiredCount に合わせる → plan → 要約 → Environment `production-terraform` の承認待ち → 同じ変更一覧か照合して apply → `tf-preflight.sh --post` |

- 止める対象（自動の apply をしない）: RDS・ECS サービス／クラスタ・ALB／ターゲットグループ・CloudFront・Secrets Manager のシークレット／version・S3 バケット・EFS（chroma）の作り直し／削除（`infra/scripts/tf-plan-summary.sh` の `DANGER_TYPES`）。手元でこの手順書どおりに行う。
- 公開リポジトリなので、plan / apply の出力はログにもコメントにも出さない。失敗時のエラーだけ末尾20行を、12桁の数字を伏字にして出す。
- 照合は「操作とアドレスの一覧」の sha256。値だけが変わった場合（image の更新など）は照合で止まらない。
- Environment `production-terraform` に承認者（required reviewers）とデプロイブランチの制限が無ければ、apply ジョブは何もせず失敗する。
- plan ロールの権限は plan に必要な読み取りに絞っている（SOCAIAGENT-980）。PR の plan は承認なしで始まる（フォークの PR には secrets が渡らないので、動くのは同じリポジトリの PR だけ）。
- plan が `AccessDenied` で失敗したら、エラー末尾の操作名を見て `ci_terraform.tf` の plan ロールのポリシー（値を読むシークレットの一覧・データ読み取りの Deny）を見直す。`aws_secretsmanager_secret_version` を足したときは、その secret を一覧に足す。

### 初回の準備（1回だけ・手元で）

1. ロールを作る（この apply が済むまで CD は動かない）。§2 の preflight の後に:
   `terraform apply -target=aws_iam_openid_connect_provider.github -target=aws_iam_role.tf_plan -target=aws_iam_role_policy_attachment.tf_plan_readonly -target=aws_iam_role_policy.tf_plan_secrets -target=aws_iam_role_policy.tf_plan_deny_data -target=aws_iam_role.tf_apply -target=aws_iam_role_policy_attachment.tf_apply_admin`
2. 設定のシークレットを作る（tfvars と backend.hcl をそのまま入れる。値は表示しない）:
   `aws secretsmanager create-secret --name soc-app/terraform-prod --secret-string "$(jq -n --rawfile t terraform.tfvars --rawfile b backend.hcl '{tfvars:$t, backend_hcl:$b}')" >/dev/null`
3. GitHub の Secrets に `TF_PLAN_ROLE_ARN` / `TF_APPLY_ROLE_ARN` を登録する（値は `terraform output gha_terraform_plan_role_arn` / `gha_terraform_apply_role_arn`）。
4. Environment `production-terraform` を作り、承認者（required reviewers）と、デプロイブランチを `main` だけに制限する設定を入れる。`TF_APPLY_ROLE_ARN` はリポジトリではなくこの Environment の secret にする。Deploy などが使う `production` には承認者を付けない（通常のデプロイ・定期ジョブが承認待ちで止まる）。

準備が済んだ環境で SOCAIAGENT-980 を入れるときの順序:

1. main へ入れる前に、新しいポリシーで plan に要る読み取りが拒否されないことを IAM ポリシーシミュレーター（`aws iam simulate-custom-policy`、読み取りのみ）で確かめる。
2. 980 の PR を develop → release → main。main の CD で承認して apply する。
3. apply 後に IAM ポリシーシミュレーター（`aws iam simulate-principal-policy`、読み取りのみ）で、plan ロールの許可と拒否が意図どおりかを確かめる。
4. apply 後に開いた本番 Terraform の PR で、plan が通り要約がコメントされることを確かめる。
6. apply 後に main の plan が `AccessDenied` で止まったら（CD では直せない）、980 を revert した内容を §2〜§4 の手順で手元から apply して戻す。

### 準備後に変わること

- tfvars の正は Secrets Manager の `soc-app/terraform-prod` になる。変数を足したり値を変えたりしたら、手元の tfvars ではなくこのシークレットを更新する（`aws secretsmanager put-secret-value`）。
- 新しい変数を足す PR は、マージ前にシークレットへ値を入れておく（入っていないと main の plan が「変数が無い」で失敗する）。

## 5. 課題別

### SOCAIAGENT-820 / 978 共有 Redis（サイドカー → ElastiCache Serverless（Valkey））

構成・切替・ロールバックの詳細は [redis-jobs.md](./redis-jobs.md) が正。ここには apply 側の要点だけ書く。
#2809（820）のノード型は本番に apply されないまま 978 で Serverless に置き換えたので、本番はサイドカーから直接 Serverless に移る。

- `REDIS_URL` は環境変数ではなく Secrets Manager の secret `soc-app/redis-url`（キー `redis_url`）から backend の `secrets`（valueFrom）で渡る。パスワードは `random_password.valkey_app_a` / `_b` の2つで、URL には `valkey_app_active` の側が入る（ローテーションは redis-jobs.md）。
- **この PR 由来の**差分は、Serverless キャッシュ・ElastiCache ユーザー2件とユーザーグループ・SG・パスワード・`soc-app/redis-url` secret・アラーム2件の追加と、backend タスク定義（`REDIS_URL` を secrets へ移動・redis サイドカー削除）・実行ロールの secret 読み取り権限の変更だけであること。
- 同じ apply には develop に先に入った別課題の差分も乗る。frontend・rag-review などのタスク定義の置換が出たら、この PR 由来ではないので、どの課題の変更か（または image 変数と稼働中の実態のずれか。§2）を確かめる。説明がつくものだけ承認し、つかないものは §3 の「想定外の変更」として止める。
  - 典型は、CD が登録した稼働中リビジョンの image タグと、state に残る前回 apply 時の image タグのずれ（環境変数・secrets のキーや CPU/メモリは同じ）。main の apply は preflight（`--write`）で image を稼働中に合わせるので、承認時はそのジョブの `tf-preflight.sh` が OK（image・desiredCount が稼働中と一致）であることを確かめる。PR の plan は preflight を通さないため置換が出やすい。
- apply は CD の全体 apply 1回でよい（タスク定義は secret の値ができるまで待つ）。apply だけでは稼働中の backend は入れ替わらず、次の本番デプロイか [operations.md](./operations.md)「本番タスク定義へ反映する」の手順で切り替わる。その切替を利用の少ない時間帯に行う。
- 確認: backend 2 タスクとも `[redis] connected (rediss://` が出ること。`インメモリフォールバック` / `ping 失敗` なら未接続（フェイルオープンで動き続けるため見落としやすい）。戻す場合は redis-jobs.md のロールバック。
- 失われるもの: 旧サイドカー上の未処理 asynq ジョブとレート制限カウンタ（再生成 API で回復可）。

### SOCAIAGENT-821 キャパ変更

- 常時値（`max_capacity` の引き上げ、rag-review のオートスケーリング新設）: 既定値のまま apply。負荷時のみ課金。rag-review のスケーラブルターゲットは初期 min=`rag_review_desired_count`。停止日に apply すると 1 台起動して残るので、稼働日に行うか apply 後に実態へ合わせる。
- 一斉利用日: `peak.tfvars.example`（#2810 でマージされる）を使う。`terraform plan -var-file=terraform.tfvars -var-file=peak.tfvars`（peak 側を後に置く）で内容を確認して apply。終了後は同じ手順で peak を外して apply し、元へ戻す。
- RDS クラス変更は再起動を伴う（`apply_immediately=true`）。**RDS が停止している日は変更できない**。停止日に変更する場合は、先に RDS を起動してから行う（起動はコストと公開 URL に影響するので、運用担当が判断する）。
- CPU / メモリ変更は次の本番デプロイまで反映されない。chroma は専用のデプロイ経路がないため、`aws ecs update-service --force-new-deployment` で強制再デプロイする。

### SOCAIAGENT-1090 AWS WAF（本番 ALB）

- 変数は `waf_mode`（`count` / `block`、既定 `count`）と `waf_rate_limit`（IP 単位・5 分あたり、既定 2000）。初回は `count` のまま apply する。
- レート制限は経路で 2 本に分かれる。`rate-per-ip-cloudfront` は CloudFront 経由（`X-Origin-Token` が一致）を X-Forwarded-For の先頭の IP で、`rate-per-ip-direct` は ALB 直（`api.` と直叩き）を接続元 IP で数える。IP 評価（`AWSManagedRulesAmazonIpReputationList`）は ALB 直だけを見る。Count のログはこの 2 本を分けて確認する。
- apply 前: 本番 ALB に手動で付けた Web ACL が無いことを確認する（`aws wafv2 get-web-acl-for-resource --resource-arn <ALB の ARN>` が空）。plan は WAF 関連 4 リソースの追加だけであること。
- apply 後: ロググループ `aws-waf-logs-soc-ai-agent-prod` に COUNT / BLOCK の記録が出ること、通常の操作が止まっていないことを確認する。
- Block への切替は、Count で 7 日以上ログを見て誤検知が無いことを確かめてから、`waf_mode = "block"` の PR で行う。戻すときは `waf_mode = "count"` にして apply する。

### 820 と 821 の順序

両方が同じ `main.tf` / `variables.tf` を触る。**820 を先に apply し、ログで接続を確認してから 821** を適用する。間に本番デプロイが挟まれば、毎回 §2 の preflight をやり直す。

## 6. ロールバック

1. 原因の変更を `git revert` し、PR で main へ戻す（または直前のコミットへ戻した状態を作る）。
2. tfvars を戻す（稼働中の image / desired に合わせる。`tf-preflight.sh` の案を使う）。
3. `terraform plan` で、元に戻る差分だけであることを確認し、apply する。
4. 事後確認（§4）を再度行う。

課題別の戻し方: 820 は redis-jobs.md のロールバックに従う。821 は変数を既定へ戻して apply する。

## 7. AI（Claude）が実行するときの約束

本番に効く操作なので、次を守る。

- `terraform apply` の前に、plan の結果（追加 / 変更 / 削除の数と対象リソース種別、止める条件の該当有無）をユーザーへ提示し、**一言の確認を得てから** apply する。staging も同じ。
- `destroy` / `import` / `state rm|mv` / `force-unlock`、AWS への書き込み（ECS 更新、RDS 変更）は、この手順にない限りしない。
- Deploy 実行中は apply しない。preflight が失敗している間は apply しない。
- 秘密の値（Secrets の中身、パスワード、トークン、アカウント ID を含む ARN）を出力・コミット・PR に書かない。`terraform.tfvars` / `backend.hcl` はコミットしない。worktree へコピーしたものは作業後に削除する。
