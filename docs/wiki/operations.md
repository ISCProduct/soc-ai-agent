# 運用手順書

> インフラ（terraform）の反映は [terraform apply 手順書](./terraform-apply-runbook.md) に従う。
> 障害に気づいたら、まず [障害時の初動チェックリスト](./incident-first-response.md) を使う。
>
> 環境の前提: 本番は ECS on Fargate（クラスタ `soc-app`）、staging は EC2（ASG）上の docker compose（ECS クラスタは無い）。
> このページの `docker compose` のコマンドは staging（インスタンスの `/opt/app`）かローカル用で、本番では使わない。

## 目次

1. [デプロイ手順](#1-デプロイ手順)
   - [停止日の本番デプロイ](#11-停止日の本番デプロイ-1518)
   - [staging は常時起動](#12-staging-は常時起動デプロイ後の自動停止は廃止)
2. [定期バッチ作業](#2-定期バッチ作業)
3. [監視項目](#3-監視項目)
   - [リクエストIDでサービス横断追跡](#31-リクエストidでサービス横断追跡-1188)
   - [メトリクスを見る](#32-メトリクスを見る-1186)
   - [稼働日の前日チェックリスト](#33-稼働日の前日チェックリスト-1388)
   - [エラートラッキング(Sentry)の有効化](#34-エラートラッキングsentryの有効化-1185)
   - [エラートラッキング（Sentry）](#34-エラートラッキングsentry619--1185)
   - [クライアントIPをBFFからBackendへ引き継ぐ](#35-クライアントipをbffからbackendへ引き継ぐ-1407)
   - [プロンプト版ラベルの切り替えと比較](#36-プロンプト版ラベルの切り替えと比較-1778)
4. [障害対応](#4-障害対応)
5. [データベース管理](#5-データベース管理)
6. [管理画面操作](#6-管理画面操作)

---

## 1. デプロイ手順

### デプロイの経路

- **本番（ECS on Fargate）**: `main` への push で `deployment.yml` が自動デプロイする（中身は 1.1 節）。手でコンテナを起動・再起動しない。
- **staging（EC2 + docker compose）**: `develop` への push で `deployment.yml` が SSH でインスタンスに入り、`/opt/app` で `docker compose pull` → `migrate up` → `up -d` を行う。
- **ローカル**: リポジトリ直下で `docker compose up -d --build`。

### ログを見る

```sh
# 本番（CloudWatch Logs。ロググループは backend / frontend / rag-review / chroma）
aws logs tail /ecs/soc-app/backend --since 30m --format short
aws logs tail /ecs/soc-app/backend --follow --format short

# staging（インスタンスの /opt/app で。サービス名は backend / frontend / edge / rag-review / chroma / redis）
docker compose logs -f backend
docker compose restart backend   # staging だけ。本番は再起動しない
```

### メール送信（Resend / #758）

本番・staging は独自ドメインを使う。`soc-ai-agent.com` ではなく検証済みの `shukatsu-ai.jp`。

```env
EMAIL_PROVIDER=resend
RESEND_API_KEY=re_xxxxxxxxx
EMAIL_FROM=noreply@shukatsu-ai.jp
```

Resend ダッシュボードで `shukatsu-ai.jp` が Verified であること。API キーは Secrets のみ（リポジトリに置かない）。試験送信は登録確認メールで確認する。

### ヘルスチェック確認

```sh
curl -s https://api.shukatsu-ai.jp/healthz       # 本番（生存のみ）
curl -s https://api.shukatsu-ai.jp/ready         # 本番（DB まで見る。失敗で 503）
curl -s https://api-stg.shukatsu-ai.jp/healthz   # staging
curl -s http://localhost:8080/healthz            # ローカル
```

### プロセス停止（SIGTERM）

ECS の `stopTimeout` は未指定で、既定の 30 秒です。SIGTERM を受けたら、その内側（25 秒）で次を同時に止めます。

1. 受け付け済みの HTTP（`Shutdown`）。途中で切れた接続はエラーログに残します。
2. フォールバックの面接レポート生成。期限内に終わらない sessionID はログに残して諦めます。Redis 上の asynq ジョブは別途、同じ期限で停止します。
3. 2 回目の SIGINT / SIGTERM は、この待ちを中断してプロセスを終わらせます。

`jobCh` は閉じません。HTTP の待ちが先にタイムアウトしたあと、残ったハンドラが閉じたチャネルへ送ると panic になるためです。

ALB の `deregistration_delay`（10 秒）は SIGTERM と同時に始まります。解除直後の短いあいだ、新規リクエストがリスナーを閉じたあとのタスクへ届くことがあります。遅延は 10 秒に短縮済みです。

### マイグレーション

バージョン管理型マイグレーション（`Backend/migrations/`、`cmd/migrate`）を使用（GORMの `AutoMigrate` は禁止）。CI/CD（`.github/workflows/deployment.yml`）で以下の通り自動適用される（#618）。

- **staging**: `docker compose up -d` の前に `docker compose run --rm --no-deps -T backend /bin/migrate up` を実行。失敗するとサービスを起動せず、デプロイジョブが失敗する。
- **production**: 新イメージのタスク定義を登録し、backendサービスと同じネットワーク設定でワンオフECSタスクとして `/bin/migrate up` を実行。マイグレーションが失敗した場合はサービスの更新（新イメージへの切り替え）自体を行わない。

手動実行する場合:

```sh
cd Backend && go run ./cmd/migrate            # up
cd Backend && go run ./cmd/migrate down       # 直近1件をロールバック
cd Backend && go run ./cmd/migrate version    # 現在のバージョン確認
```

### デプロイのロールバック（#618）

**backend/frontend（ECS Fargate, 本番）:**

直前の安定リビジョンに戻す。マイグレーションが絡む変更は、先に対応する `down` マイグレーションを実行してからサービスを戻す。

```sh
# 1. 直前のタスク定義リビジョンを確認
aws ecs list-task-definitions --family-prefix soc-app-backend --sort DESC --max-items 5

# 2. スキーマ変更を伴う場合、先にロールバック（本番DBに対して慎重に実行）
cd Backend && go run ./cmd/migrate down

# 3. サービスを直前のリビジョンへ戻す
aws ecs update-service --cluster soc-app --service backend \
  --task-definition soc-app-backend:<直前のリビジョン番号>
aws ecs update-service --cluster soc-app --service frontend \
  --task-definition soc-app-frontend:<直前のリビジョン番号>
```

**staging（EC2 + Docker Compose）:**

```sh
# IMAGE_TAG=staging は都度上書きされるため、直前に安定していたコミットへ再デプロイする
# のが確実（GitHub Actions を workflow_dispatch で該当コミットに対して再実行）
gh workflow run deployment.yml --ref <直前の安定コミットSHA>
```

**戻す前に、戻し先のイメージがECRに在ることを必ず確認する（#1518）。**
ECRのライフサイクルで失効していると、リビジョンは残っていても `CannotPullContainerError`
で起動できない。

```sh
img=$(aws ecs describe-task-definition --task-definition soc-app-backend:<リビジョン> \
  --query 'taskDefinition.containerDefinitions[0].image' --output text)
aws ecr describe-images --repository-name soc-backend \
  --image-ids imageTag="${img##*:}" --query 'imageDetails[0].imagePushedAt' --output text
```

---

## 1.1 停止日の本番デプロイ (#1518)

本番は「指定日のみ終日起動」なので、通常日のデプロイは **RDS とECSサービスを一時的に
起動して確認し、終わったら desired=0 とRDS停止へ戻す**。`deployment.yml` の
`deploy-production` ジョブが1ジョブの中で次の順に行う。

1. Playwright スモークの準備（`npm ci` / ブラウザ取得）
   ※**本番AWS認証情報を入れる前**に済ませる。`configure-aws-credentials` 以降は
   ECS/RDS/ECR を操作できるキーがジョブ全体の環境変数に残るため、その状態で
   `npm ci` を走らせると依存パッケージの install スクリプトから本番を触れる。
   スモーク本体のステップも `AWS_ACCESS_KEY_ID` などを空で上書きしてから実行する。
2. イメージのビルド / push（`--provenance=false`。理由は後述）
3. 新しいタスク定義を登録し、ワンオフタスクで `migrate up`（backend 変更時のみ）
4. 各サービスへ新しいタスク定義を適用
5. **一時起動**（`automation/ops/prod-scale.sh 1`）
6. ECSの安定待ち（一時起動したときは chroma を含む**全サービス**を待つ。
   変更のあったサービスだけ待つと、cold start 中の frontend をスモークが叩いて落ちる）
7. **Playwright スモーク**（`frontend/e2e/smoke/smoke.spec.ts`。結果は Discord へ）
8. desired=0 へ戻す（`always()`、`override=on` と起動日は尊重する）
9. **タスク定義のイメージ存在検査**（`automation/ops/verify-task-def-images.sh`、`always()`）
   ※0へ戻した**後**に置く。一時起動のままだと稼働中のタスクを失う側に倒して
   復旧を見送るため、先に0へ戻して running=0 にしてから検査する。
10. このデプロイが起動したRDSを停止（`always()`）。
    backend を変更していない停止日のデプロイでも 5 のために RDS を起動するので、
    停止の条件は「このデプロイが起動したか（`started_by_deploy`）」だけで見る。

**この5〜9の間（数分）、本番の公開URLが実際に生きる。** 停止日でも
`https://shukatsu-ai.jp` が応答するのはこのためで、スモークを足した分だけ
その時間は伸びた（従来の「起動確認だけ」より1〜2分程度）。

長時間ハングでRDSを起動したまま `concurrency` を占有しないよう、`npm ci` と
スモークのステップには `timeout-minutes: 15` を入れている。ジョブ全体ではなく
ステップに入れるのは、ジョブのタイムアウトだと後段の `always()`（desired=0 へ戻す /
RDS停止）まで打ち切られ、停止日の本番が起動したまま残るため。

### 毎時の起動/停止ジョブとの排他

`prod-uptime-scheduler.yml`（毎時5分）は、**本番デプロイが実行中（`in_progress`）なら
停止処理を見送る**（`gh run list --workflow deployment.yml --branch main` で確認）。
起動処理は見送らない。

見送るのは `in_progress` だけ。`queued`（ランナー待ち）/ `waiting`（承認待ち）/
`pending` / `requested` は**まだ本番を一度も触っていない**ので、その上で停止してよい。
これらまで見送ると、承認待ちのまま放置されたデプロイ1本で毎時の停止が無期限に見送られ、
ECSとRDSが承認まで課金され続ける。未開始のデプロイの上で止めて問題ないのは、
停止が「ECSを0にしてからRDSを止める」順で完了しており、後から始まるデプロイは
落ち着いた `desired=0` を読んで `was_down=true` と記録する（一時起動と後片付けが走る）、
かつデプロイ側のRDS起動ループが `stopping` を待って `stopped` を見るたび
`start-db-instance` を打ち直すため。

見送らないと、デプロイの最中にスケジューラがRDSを停止し、起動した backend がDBへ繋がらず
ヘルスチェックに落ち、ECSのサーキットブレーカーが旧リビジョンへ戻す。その旧イメージが
ECRから失効していると、**backend が起動不能なタスク定義を指したまま残る**（停止日なので
即時の障害にはならず、次の稼働日に発覚する）。

見送りは「最大1時間、停止が遅れる」だけで、デプロイ自身が最後に必ず0へ戻す。

**判定できなかった場合（API障害・権限不足）は停止しない。** そのまま停止へ進むと、
上のロールバック事故をGitHub APIが不調なたびに再発させることになる。
代わりにスケジューラのジョブを失敗させ、Discord（`@here`）へ理由を流す。

確認と停止のあいだにデプロイが始まる競合を避けるため、確認は
**RDSを止める直前にもう一度**行う（ECSの縮退ループに1〜2分かかるため）。
この再確認で実行中（`in_progress`）のデプロイを検知した（または判定できなかった）ときは、**既に0にしたECSを
`automation/ops/prod-scale.sh 1` で起動状態へ戻してから**見送る。戻さないと、縮退の
途中でデプロイ側が desired 合計を読んで `was_down=false` と記録し（一時起動も後片付けも
しない）、安定待ちは desired=0 を安定状態として通過、スモークだけ落ちて本番が停止した
まま残る。戻せなかった場合はジョブを失敗させて Discord へ流す。
GitHub Actions の `concurrency` を `deploy-production` と共有する形の厳密な排他は
採っていない。同一 group では「pending のジョブは後から pending になったジョブに
キャンセルされる」ため、毎時のこのジョブが main へのデプロイを取り消しうる。

### ロールバック先の健全性

ECSのデプロイサーキットブレーカーは「直前の安定デプロイ」へ戻すが、そのイメージが
ECRに在るかは見ない。そこで、デプロイの最後に
`automation/ops/verify-task-def-images.sh` が各サービスのタスク定義を検査し、
イメージが無ければ**今回のデプロイで登録したリビジョンへ戻したうえでジョブを失敗させる**。

ただし**自動で戻すのは running=0 かつ pending=0 のサービスだけ**（desired は見ない）。稼働日に
「タグはECRから失効しているが既存タスクは動き続けている」旧リビジョンへ
サーキットブレーカーが戻した場合、そこで新リビジョン（＝直前にヘルスチェックに
落ちたもの）へ向け直すと、`minimumHealthyPercent=0` のため健全な稼働タスクが先に
落とされて本番が停止する。稼働中は検査結果を出してジョブを失敗させるだけにし、
復旧は人が判断する。

判断材料を running / pending にしているのは、**失うものがあるかを決めるのは稼働中・起動中の
タスクであって desired ではない**ため。desired=0 まで求めると、停止日デプロイの一時起動中や、
0へ戻すステップが `override=on` で見送られた場合に「検知はするが直せない」で終わる
（上の「起動不能なタスク定義のまま残る」状態が解消されない）。
`pending` も見るのは、旧イメージを既に pull し終えたタスクが RUNNING へ遷移する直前に
ECRのタグが失効した場合、`running=0` でも「これから起動するタスク」が居るため。
そこで向け直すと、回復しかけた本番を直前にヘルスチェックで落ちた定義へ入れ替えて再び止める。
向け直すのはタスク定義だけで `desiredCount` は触らないため、起動状態は変わらない。

**`desired=0` のときは、running/pending が0になるまで最大2分待ってから判断する。**
`update-service --desired-count 0` は即座に返るが、既存タスクは ALB の
`deregistration_delay` と `stopTimeout` のあいだ `runningCount=1` のまま残る。
待たずに検査すると「稼働中だから見送る」で終わり、その後0になっても再試行する経路が
無いため、壊れたタスク定義のまま次の稼働日を迎える。稼働日（`desired>=1`）は
タスクが減らないので待たず、即座に見送る。

手で確認・復旧する場合:

```sh
PROJECT_NAME=soc-app ./automation/ops/verify-task-def-images.sh \
  backend=arn:aws:ecs:ap-northeast-1:<account>:task-definition/soc-app-backend:<リビジョン>
```

### ECRのライフサイクル

ECRリポジトリ（`soc-backend` / `soc-frontend` / `soc-rag-review`）は **staging と本番で
共用**で、Terraform では `environments/staging` の `module "ecr"` が持つ。

| ルール | 対象 | 保持数 |
| --- | --- | --- |
| 1 | タグ無し（タグが外れた古い index / 古い buildcache 等） | `lifecycle_untagged_keep_count`（既定60） |
| 2 | タグ付き（リリースのSHAタグ / `staging` / `buildcache-*`） | `lifecycle_keep_count`（既定20） |

以前は `tagStatus=any` の1ルール（20件）だけだった。1ビルドで積まれるマニフェストは
4件（image index・その子のプラットフォーム manifest・attestation・buildcache）で、
**タグ無しの山がタグ付きのリリースイメージを枠から押し出していた**。
staging のデプロイ回数もそのまま本番イメージの寿命を削るため、実質4デプロイ程度で
前回の本番イメージが消えていた。

あわせてビルドに `--provenance=false` を付け、1タグあたりのマニフェストを
index+attestation の分だけ減らしている（provenance は誰も参照していない）。

---

## 1.2 staging は常時起動（デプロイ後の自動停止は廃止）

以前はコスト削減のため、デプロイから1時間で ASG(desired=0) と RDS を止める
`staging-auto-stop` ジョブがあった（#1693 で次のデプロイとの競合対策も入れていた）。
停止後は次のデプロイか手動の起動操作まで staging が落ちたままになり、
「staging が起動していない」状態が日常的に起きていたため廃止した。

起動/停止は SSM `/soc-app/staging-uptime`（`on` / `off`）だけで決まる。

- 既定は `on`。`staging-uptime-scheduler.yml` が毎時 ASG(min=1,desired=1) と RDS を起動状態に保つ。
- 止めたいときは Discord の `/staging state:off`。戻すときは `/staging state:on`。
  反映は次のスケジューラ実行（最大1時間後）。すぐ反映したいときは
  `staging-uptime-scheduler.yml` を `workflow_dispatch` で手動実行する。
- GitHub の `schedule` は遅延・欠落することがある（実測で4〜8時間空いた）。止まっていたら
  同じく手動実行する。
- `deploy-staging` の `Wait for staging infra ready` は、止まっていたら起動し直す自己修復を残している。


---

## 2. 定期バッチ作業

### 週次推奨作業

| 作業 | APIエンドポイント | 頻度 | 説明 |
|------|-----------------|------|------|
| 企業プロファイル再計算 | `POST /api/admin/profile-recalculation/run` | 週1回 | 通過実績からCompanyWeightProfileを更新 |
| 集合知サマリー再集計 | `POST /api/admin/collective-insights/rebuild-summaries` | 週1回 | 企業別通過率サマリーを更新 |
| スコアキャリブレーション | `POST /api/admin/score-validation/calibration/run` | 月1回 | 通過率データからスコア重みを調整 |

### バッチ実行例（curl）

```sh
# 認証ヘッダーが必要（管理者メール/パスワードのBase64）
AUTH="Authorization: Basic $(echo -n 'admin@example.com:password' | base64)"

# 企業プロファイル再計算
curl -X POST http://localhost:8080/api/admin/profile-recalculation/run \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"min_samples": 3}'

# 集合知サマリー再集計
curl -X POST http://localhost:8080/api/admin/collective-insights/rebuild-summaries \
  -H "$AUTH"

# スコアキャリブレーション
curl -X POST http://localhost:8080/api/admin/score-validation/calibration/run \
  -H "$AUTH"
```

---

## 3. 監視項目

### 3.6 プロンプト版ラベルの切り替えと比較 (#1778)

版ラベルはプロンプト本文を識別する運用メタデータである。本文を変更するリリースでは、同じリリースで
`PROMPT_VERSION_<STAGE>` も更新する。工程別値は `PROMPT_VERSION` より優先され、未設定時は `v2`。
設定例と Terraform 変数は `.env.example` と `infra/terraform/environments/` を参照する。

指定できるのはコードで宣言した版（`prompts.declaredPromptVersions`）だけで、それ以外を指定すると
Backend は不正な環境変数名を出して起動しない（SOCAIAGENT-661）。本番のデプロイは、マイグレーションの前に
新しいイメージの `/bin/promptcheck` をタスク定義の `PROMPT_VERSION*` で実行し、不正ならジョブを止める。
staging は確認の工程が無いので、起動しなければ `docker compose logs backend` で `Invalid prompt version settings` を確かめ、
`/opt/app/.env` を直す。手元では `go run ./cmd/promptcheck` で同じ確認ができる。

staging の Terraform 変数 `prompt_version` / `prompt_versions` は新規インスタンスの user_data にしか
届かない。稼働中のインスタンスへ反映するときは、`/opt/app/.env` も手で更新する。

デプロイ後、利用ログの工程別件数と版ラベルを確認する:

```sql
SELECT prompt_stage, prompt_version, COUNT(*) AS calls
FROM api_call_logs
WHERE called_at >= UTC_TIMESTAMP() - INTERVAL 30 DAY
GROUP BY prompt_stage, prompt_version
ORDER BY prompt_stage, prompt_version;
```

質問・評価・企業情報・マッチング理由の生成結果に記録されたラベルは、それぞれ
`ai_generated_questions.prompt_version`、`user_weight_scores.prompt_version`、
`companies.info_prompt_version`、`user_company_matches.match_reason_prompt_version` で確認する。
A/B 割当（`PROMPT_AB_<STAGE>`）を設定した工程は、割り当てた群ごとに比べる。群が空の呼び出しは A/B の対象外:

```sql
SELECT prompt_stage, prompt_ab_group, COUNT(*) AS calls, SUM(cost_usd) AS cost_usd
FROM api_call_logs
WHERE called_at >= UTC_TIMESTAMP() - INTERVAL 30 DAY AND prompt_ab_group <> ''
GROUP BY prompt_stage, prompt_ab_group
ORDER BY prompt_stage, prompt_ab_group;
```

設定は Terraform 変数 `prompt_ab`（例: `{ score_evaluation = "v2:50,v3:50" }`）で渡す。prod は `terraform apply` でタスク定義へ入る。
staging は `prompt_versions` と同じく新規インスタンスの user_data にしか届かないので、稼働中のインスタンスは `/opt/app/.env` も手で更新する。
設定が無効（候補の本文が未登録など）なら、起動後の最初の呼び出しで `プロンプトの A/B 設定を無視します` の警告が出る。
`prompt_stage='unknown'` は工程メタデータが付与されていない呼び出しを表す。

prod のデプロイはイメージを差し替えるだけなので、`PROMPT_VERSION` と工程別ラベルをタスク定義へ入れるには `terraform apply` が必要。

詳細は [プロンプト版の記録](./prompt-versioning.md) を参照。

### APIコスト監視

OpenAI APIのコストを管理画面で確認できます:

```sh
GET /api/admin/costs/summary   # 総コストサマリー
GET /api/admin/costs/daily     # 日別コスト
GET /api/admin/costs/monthly   # 月別コスト
```

**アラート設定:**
- OpenAI API 全体（`api_call_logs`）: `OPENAI_COST_ALERT_THRESHOLD_USD=40`（UTC 月次）を超過すると Slack/Discord
  - `OPENAI_COST_ALERT_SLACK_WEBHOOK_URL` / `OPENAI_COST_ALERT_DISCORD_WEBHOOK_URL`
  - Slack 未設定時は `REALTIME_ALERT_SLACK_WEBHOOK_URL` へフォールバック
  - 同一月は1回のみ通知
- Realtime: `REALTIME_MONTHLY_ALERT_THRESHOLD_USD=200` を超えるとメール/Slack
  - `REALTIME_ALERT_EMAILS` / `REALTIME_ALERT_SLACK_WEBHOOK_URL`
- 月次アラート（OpenAI 全体・Realtime・企業 Search・面接）の「今月は通知済み」は、共有 Redis（`REDIS_URL`）があれば
  `alert:<種別>:<YYYY-MM>` を SETNX して判定する。タスクが複数でも、デプロイしても、同じ月の通知は1回（SOCAIAGENT-965）
  - 種別は `openai_cost` / `realtime_cost` / `company_search_budget` / `interview_budget`。印は40日で消える
  - Redis が無い・その場で使えないときは、プロセスごとに月1回（タスク数・デプロイの回数だけ重なることがある）
  - 同じ月にもう一度通知させたいときは、その印の鍵を消す

`api_call_logs` の生の行は呼び出しから24ヶ月残す。それより古い行は、日次の合計 `api_call_log_daily` へ畳んでから消す（SOCAIAGENT-528）。合計に残すのはトークン、金額、音声の秒数、文字数、Web検索回数、件数と、モデル・機能・推論先・学校・組織・プロンプトの工程と版・単価の根拠・フォールバックかどうか。利用者 ID と遅延は畳まない。退会では消さない。管理画面の日次（最大90日）と月次（最大24ヶ月）は、残っている生の行を読む。


### AI利用予算（利用者・学校単位）

利用者と学校ごとに日次・月次の上限を設定できる（`/api/admin/ai-budgets`、管理画面のコスト画面）。上限は既定で未設定で、0 は「上限なし」を表す。

- **判定:** AI を実行するルートで、認証の後に過去の利用額を読む。超過なら 429 と `code: ai_budget_exceeded`、判定できなければ 503（fail-closed）を返す
- **超過の許容:** ロックも予約もしない。同時に走ったリクエストのぶんだけ上限を少し超えることがある。ロックを持つと AI の応答待ちの間 DB 接続を占有し、同じ学校の利用者を直列化するため
- **窓:** 日次は毎日 0:00、月次は毎月 1 日 0:00（いずれも日本時間）に切り替わる。既存のコスト集計は UTC 基準なので、月末月初の数字は一致しない
- **集計対象:** `api_call_logs` と `realtime_usage_logs`。終了していないリアルタイム音声は経過時間から見積もる。日次には当日 0:00 以降の経過だけを足すので、日付をまたいで続く通話も新しい日の上限に入る。月次は開始月に入る。開始時刻が現在より後の行は 0 として数える。学校は記録時点の所属で帰属する。導入前のログには `school_id` がないので、導入した月の学校の月次は実態より小さく出る。記録時に所属校を引けなかった（DB の失敗）呼び出しは学校の利用額に入らず、ログに `[AIBudget] school lookup failed` が出る
- **対象外:** 開始後の面接（turn / utterances / finish）と保存済みレポートのメール送信は止めない。未ログインの利用者はレート制限で保護する。面接レポートと診断後のマッチングはワーカーで動くので止めず、利用額は利用者に帰属させる。ワーカーのマッチングでも AI 理由の生成の前には利用者の予算を判定し、上限ならテンプレートの理由のままにする
- **DB 接続:** `DB_MAX_OPEN_CONNS`（既定30）と `DB_MAX_IDLE_CONNS`（既定10）でタスクごとの接続数を制限する。prod には接続数のアラーム（`rds_connections`）がある
- **既存のブレーキとの違い:** `OpenAIFallbackGuard` はフォールバックの課金だけを見る別の財布で、DB 障害時は fail-open。`OPENAI_COST_ALERT_THRESHOLD_USD` は通知だけで止めない

### govulncheck の例外

CI の `Security scan (govulncheck)` は、コードから到達する脆弱性があると失敗する。修正版がなく、該当機能を使っていない場合だけ、`.github/govulncheck-allowlist.json` に理由と期限を付けて例外にできる。次の場合は例外が効かなくなり、CI が失敗する。

- 期限を過ぎた
- 修正版が公開された（依存を更新して例外を消す）
- 例外の前提である機能をコードが使い始めた（`forbidden_patterns`）

**現在の例外（期限 2027-03-31）:** orjson の PYSEC-2026-4403〜4406（修正版が未リリース）。

chromadb の PYSEC-2026-3813 / 3814 / 3815 は、本番の依存をクライアント専用の `chromadb-client` にして例外から外した（SOCAIAGENT-1105）。本番の依存に `chromadb` 本体が混ざると、audit ジョブが失敗する。ただし別コンテナで動かしている `chromadb/chroma:0.6.3`（docker-compose・staging・prod）のサーバーは引き続き対象で、pip-audit では見ていないので、修正版が出たらサーバーのイメージを上げる。

### pip-audit の例外（RAG）

RAG（Python）の依存は、`RAG Python Tests` の `Dependency audit (pip-audit)` が検査する（SOCAIAGENT-578）。本番と同じ Python 3.12 で `-c rag/constraints.txt` 付きで入れ、実際に入った版（`pip freeze`）を `pip-audit` で調べる。考え方は govulncheck と同じで、修正版がなく、該当機能を使っていない場合だけ `.github/pip-audit-allowlist.json` に理由と期限を付けて例外にできる。期限切れ・修正版の公開・別のパッケージでの検出・前提の使い方（`forbidden_patterns`、`rag/` のテスト以外のコードと設定を探す）のどれかで例外が効かなくなり、CI が失敗する。判定のテストは `automation/test/pip-audit-filter-test.sh`。

- 依存を変えなくても新しい脆弱性は公開されるので、**週1回（月曜 9:00 JST）の定期実行**でも検査する。手動実行（workflow_dispatch）もできる
- 例外には `reason`（理由）が必須で、空なら設定エラーで失敗する。期限が30日以内に近づくと、ジョブのログに警告（`::warning::`）を出す
- `forbidden_patterns` は大文字小文字を区別せずに探す（`CHROMA_SERVER_AUTHZ_PROVIDER` なども拾う）。ただし目安で、動的 import などの書き方は拾えない
- ワークフローのトークンは読み取りだけ（`permissions: contents: read`）

**現在の例外（期限 2026-12-31）:** chromadb 0.6.3 の PYSEC-2026-3813 / 3814 / 3815（Chroma サーバーの HTTP API の認可漏れ・`trust_remote_code` によるコード実行・RBAC のテナント確認漏れ）。修正版がない。RAG の chromadb パッケージはクライアント（`HttpClient`）か埋め込み（`PersistentClient`）として使い、サーバーを動かさない。ただし別コンテナで動かしている `chromadb/chroma:0.6.3`（docker-compose・staging・prod）のサーバーは対象なので、修正版が出たらサーバーのイメージも上げる。

### 面接セッション監視

同時接続数の上限: `REALTIME_MAX_CONCURRENT_CONNECTIONS=30`

超過した場合はサーバーログに `[Realtime] connection limit reached` が出力されます。

### ログ確認コマンド

```sh
# 本番: バックエンドのエラーログ（リクエストログは JSON）
aws logs tail /ecs/soc-app/backend --since 1h --format short --filter-pattern '{ $.level = "ERROR" }'
aws logs tail /ecs/soc-app/backend --since 1h --format short --filter-pattern '?panic ?failed'

# 本番: クロス機能連携の警告 / 面接レポート生成の状況
aws logs tail /ecs/soc-app/backend --since 1h --format short --filter-pattern '"[CrossFeature]"'
aws logs tail /ecs/soc-app/backend --since 1h --format short --filter-pattern '"[Interview]"'

# staging（/opt/app で）
docker compose logs backend | grep -i "error\|failed\|panic"
docker compose logs backend | grep "\[Interview\]"
```

### ログのメトリクスフィルタ（本番、SOCAIAGENT-1068）

本番 Backend のログ（`/ecs/<project>/backend`）から次を数え、名前空間 `SocApp/Logs` に出します。定義は `infra/terraform/environments/prod/log_alarms.tf`。通知は既存のアラーム用 SNS トピックに届き、ログ本文は載りません（件数だけ）。本文は CloudWatch Logs で確かめます。

| メトリクス | 拾うログ | 通知の条件 |
|---|---|---|
| `Panic` | `goroutine が panic しました`（safego）/ `[PANIC RECOVER]`（Echo）/ `panic:`（クラッシュ） | 5分で1件以上 |
| `InterviewReportFailed` | `[Interview] Report generation failed` | 5分で1件以上 |
| `QueueTaskFailed` | `[queue] task failed`（再試行中を含む） | 5分で5件以上 |
| `RedisUnavailable` | `Redis に繋がらない` / `Redis 失敗のため` | 5分で1件以上 |
| `BatchOK`（次元 `BatchName`） | 日次バッチの成功ログ `{"msg":"[batch] ok","name":"<バッチ名>"}` | 稼働中（Backend の ALB ターゲットが健全）の26時間続けて0件（`<project>-batch-stale-<バッチ名>`） |

- 文言を変えるとフィルタが黙って拾わなくなります。Backend 側の該当行には「メトリクスフィルタが参照」とコメントがあるので、変えるときは `log_alarms.tf` も直してください。
- 日次バッチを足したら、`startMaintenanceJobs` で `dailyBatch("<名前>", ...)` に包み、`log_alarms.tf` の `daily_batches` に同じ名前を足します。
- `batch-stale-*` は停止中の時間を正常として扱うため、起動停止の切り替えで止める必要はありません。ただし起動が26時間連続しないとバッチ停止は検知されません。
- 適用順: 成功ログを出す Backend を本番に入れてから terraform を apply します。逆だと `batch-stale-*` が鳴ります。

---

## 3.1 リクエストIDでサービス横断追跡 (#1188)

1リクエストに1つのIDを振り、FE -> BE -> RAG のログを同じIDで突き合わせる。
追加のトレーシング基盤（OpenTelemetry / Jaeger）は導入していない。構造化ログの
突き合わせで足りるため、コスト削減方針と両立させている。

| 区間 | ヘッダー | 採番/検証 |
| --- | --- | --- |
| ブラウザ -> Next.js | `X-Request-ID` | `frontend/middleware.ts` が採番。クライアント指定値は `^[A-Za-z0-9_-]{1,64}$` のみ採用し、それ以外は採番し直す |
| Next.js -> Backend | `X-Request-ID` | Route Handler が `extractUserAuthHeaders` / `adminProxyHeaders` で転送 |
| Backend 内 | - | `middleware.RequestIDMiddleware` がコンテキストへ格納。レスポンスにも同ヘッダーを返す |
| Backend -> RAG | `X-Trace-ID` + `X-Request-ID` | `ragclient.SetAuthHeader` がコンテキストから付与 |
| RAG 内 | - | `_trace_id_middleware` が `trace_id` として構造化ログへ出力し、両ヘッダーで返す |

ユーザーから不具合報告を受けたときは、ブラウザのレスポンスヘッダー `X-Request-ID`
を聞き取り、各サービスのログを横断 grep する。

```sh
RID=<X-Request-ID の値>
# 本番
for g in backend rag-review frontend; do
  aws logs tail "/ecs/soc-app/$g" --since 2h --format short --filter-pattern "\"$RID\""
done
# staging（/opt/app で）
docker compose logs backend    | grep "$RID"
docker compose logs rag-review | grep "$RID"
```

バックグラウンド処理（求人情報のRAGへのpush等）はリクエストのキャンセルは
引き継がず、IDのみ引き継ぐ。呼び出し元リクエストが完了済みでも追跡できる。

### 現時点のカバレッジと制限

Next.js の Route Handler が Backend へ転送するのは、共通ヘルパー
（`extractUserAuthHeaders` / `adminProxyHeaders`）を使っている Handler だけ。
ヘッダーを自前で組んでいる Handler が **64本** 残っており、そこを通った
リクエストは Backend が別のIDを採番する。

つまりブラウザに返った `X-Request-ID` で grep しても、この64本経由の
リクエストは Backend のログに出てこない。その場合は時刻とパスで絞り込み、
Backend が採番したIDを拾ってから RAG のログを追う。

新しい Route Handler は共通ヘルパーを使うこと。
`frontend/tests/app/request-id-propagation.test.ts` が自前ヘッダーの
Handler 数を監視していて、増やすとテストが落ちる。
残りの64本の移行は #1188 のフォローアップとして別PRで行う。

---

## 3.2 メトリクスを見る (#1186)

Backend と RAG は Prometheus 形式のメトリクスを `/metrics` で出す。
**Prometheus / Grafana は常設していない。** 本番は稼働日のみ起動する運用なので、
監視スタックを常時動かすと稼働していない日も課金が続く。見たいときだけ手元で起動して
スクレイプする。

### 何が取れるか

| 指標 | 内容 |
|---|---|
| `backend_requests_total` | メソッド・パス・ステータス別のリクエスト数（RED の Rate / Errors） |
| `backend_request_duration_seconds` | レイテンシのヒストグラム（RED の Duration） |
| `http_request_duration_seconds`（RAG） | RAG 側の同等指標 |
| `go_*` / `process_*` | GC・メモリ・FD 数（USE の Utilization / Saturation） |

ALB のヘルスチェック（`/health`, `/healthz`）は計装から除外している。30秒ごとに来るため、
含めるとリクエスト数の大半を占めて実際のトラフィックが読めなくなる。

**ルートに一致しないリクエスト（404）も除外している。** この場合 Echo の `c.Path()` が空になり、
ライブラリは `url` ラベルへ生のパスを入れる。ALB はインターネット直結でスキャンを日常的に
受けるため、そのまま計装するとラベルの種類が無限に増え、プロセスとスクレイパのメモリを
食いつぶす。404 の総数を見たい場合は ALB 側の `HTTPCode_Target_4XX_Count` を使う。

一致したルートは `url="/api/users/:id"` のようにパターンで記録されるため、パスパラメータで
ラベルが増えることはない。

### 有効化

Backend は `METRICS_TOKEN` が設定されているときだけ `/metrics` を公開する（計装自体も行わない）。
backend の ALB はインターネットに直結しているため、既定では開けない。

```bash
# 値は Secrets Manager の soc-app/admin などに置き、タスク定義から注入する
METRICS_TOKEN=<ランダムな長い文字列>
```

RAG 側は追加設定不要。`/metrics` は既存の内部認証ミドルウェアの対象なので、
`X-Internal-Token`（`RAG_INTERNAL_TOKEN`）が必要になる。

### 取得する

```bash
# Backend
curl -H "Authorization: Bearer $METRICS_TOKEN" https://api.shukatsu-ai.jp/metrics

# RAG（VPC 内部からのみ。ALB 経由では公開していない）
curl -H "X-Internal-Token: $RAG_INTERNAL_TOKEN" http://<rag-host>:9000/metrics
```

### 手元の Prometheus でスクレイプする

```yaml
# prometheus.yml
scrape_configs:
  - job_name: soc-backend
    scheme: https
    static_configs:
      - targets: ["api.shukatsu-ai.jp"]
    authorization:
      type: Bearer
      credentials: "<METRICS_TOKEN>"
```

```bash
docker run --rm -p 9090:9090 \
  -v "$PWD/prometheus.yml:/etc/prometheus/prometheus.yml" \
  prom/prometheus
```

稼働日が増えて常時監視が必要になったら、ここを常設の Prometheus + Grafana に置き換える。
その判断はコストとの兼ね合いで決める。

常時計測している指標と信頼性目標は [SLO とアラート](./slo.md) を参照（計測ソースは ALB の
CloudWatch メトリクス）。

---

## 3.3 稼働日の前日チェックリスト (#1388)

本番は稼働日のみ起動する。**起動を毎時の GitHub cron に任せきりにしないこと。**

### なぜ前日に起動するのか

`prod-uptime-scheduler.yml` は `cron: "5 * * * *"` と書いてあるが、GitHub ホストの scheduled workflow は
ベストエフォートで、**1時間ごとには発火しない**（数時間空くことがある。#1388）。

JST 0時に稼働日へ入っても、次の発火は数時間後になる。**当日の朝に本番が上がっていない可能性がある。**
#1355 の失敗通知は「ジョブが動いて失敗した」ときに鳴るもので、**発火しなければ鳴らない**。

EventBridge Scheduler へ移すまで（#1388）は、以下を手順として実施する。

### 前日（夕方〜夜）

1. **本番を起動する**

   Discord で `/prod state:on`

   これでオーバーライドが `on` になり、日付リストに関係なく起動する。

   `/prod state:on expiry:<YYYY-MM-DD>` の形にすると、その日に自動で `auto` へ戻る。
   復帰日なしの `on` は戻し忘れると課金が続くため、展示会が終わったら
   **`/prod state:auto` に戻す**。復帰日を過ぎた `on:<過去日>` は失効扱いになり、
   スケジューラもデプロイ後の停止処理も `auto` と同じに読む
   （`automation/test/prod-deploy-scale-down-test.sh` で固定）。

   **Discord の返信が「反映を開始しました」であることを確認する。**
   即時実行は `GITHUB_DISPATCH_TOKEN` / `GITHUB_DISPATCH_REPO` が揃っているときだけで、
   未設定・API 失敗時は「⚠️ 即時反映の起動に失敗しました。次の毎時実行(最大1時間後)で
   反映されます。」が返る。この手順は「最大1時間待ち」を避けるためのものなので、
   そこで気づけないと意味が無い。

2. **起動を確認する**（RDS の起動待ちがあるため10分ほど見る）

   ```bash
   curl -s -o /dev/null -w '%{http_code}\n' https://api.shukatsu-ai.jp/health   # 200 を期待
   curl -s -o /dev/null -w '%{http_code}\n' https://shukatsu-ai.jp               # 200 を期待
   aws ecs describe-services --cluster soc-app --services chroma rag-review backend frontend \
     --query 'services[].{n:serviceName,d:desiredCount,r:runningCount}' --output text
   ```

   **4サービス全部を見ること。** 起動ジョブは `chroma rag-review backend frontend` を
   回しており、ここから漏れると稼働日でも RAG 機能だけ落ちる。

3. **主要フローを1回ずつ手で通す**（チャット / 面接 / 履歴書レビュー）

   起動しただけでは、シークレットの参照ミスや外部APIキーの失効は分からない。
   存在しないシークレットを参照するタスク定義は起動すらできないが、停止中は
   誰も起動しないので気づけない（#1371）。

### 当日

4. 朝いちばんで `/health` を確認する（上のコマンド）

   **`/health` と `/healthz` は生存確認だけ**で、DB 接続も外部 API も見ていない
   （`cmd/server/server.go`。ALB のヘルスチェックは `/healthz` のまま）。
   DB まで見るのは `/ready`（ping に失敗すると 503）。認証は無く、返すのは `ok` / `unavailable` だけなので、外から分かるのは DB の生死です。ALB のヘルスチェックは `/healthz` のままにする。
   `/ready` に向けると、DB の瞬断でタスクが落ちる。RDS が落ちている・タスク定義が古い状態でも `/health` は 200 になるので、
   これだけで「動いている」と判断しないこと。前日ステップ3を1本だけでも通すのが確実。
5. 異常があれば Discord の運用アラートチャンネルを確認する（#1355 の通知先）

### 終了後

6. **本番を停止する**

   Discord で `/prod state:off`（明示的に停止）

   **当日中に止めたいなら `auto` ではなく `off`。** 当日を日付リストに登録して
   いる場合、`auto` に戻しても JST 0時までは起動が続き、そこから先の停止も
   毎時 cron 頼みになる（この節が問題にしている遅延が停止側にそのまま効く）。
   `off` は即時実行されるので確実に落ちる。翌日以降も稼働日が続くなら `auto` でよい。

   **`on` のまま放置すると課金が続く。** 起動ジョブは `on` のとき毎回
   「常時起動に固定されています」と警告を出すので、実行ログにも残る。

### 停止中にやってはいけないこと

- **本番へのデプロイ**: デプロイはワンオフ ECS タスクで `migrate up` を実行するため、
  RDS が停止していると必ず失敗する。デプロイ前に RDS を起動しておくこと
  （ECS タスクまで起動する必要はない。RDS だけでよい）

  ```bash
  aws rds start-db-instance --db-instance-identifier soc-app-mysql
  ```

  `/prod state:on` でも起きるが、そちらは ECS も上げるので停止中のデプロイのためだけなら
  余計に課金される。

## 3.4 エラートラッキング（Sentry）（#619 / #1185）

本番の未処理エラーを Backend / Frontend / RAG から Sentry へ送る。
**DSN 未設定時はすべて no-op**（ローカル開発では依存しない）。

### 環境変数

| 変数 | 対象 | 説明 |
|---|---|---|
| `SENTRY_DSN` | Backend / RAG / FE(server) | プロジェクトの DSN |
| `RAG_SENTRY_DSN` | RAG（任意） | RAG 専用プロジェクトの DSN。あれば `SENTRY_DSN` より優先する（staging は Backend と `.env` を共有するため別名にしている） |
| `NEXT_PUBLIC_SENTRY_DSN` | Frontend(browser) | ブラウザ用 DSN（公開してよい値）。**ビルド時に渡す必要がある**（下記） |
| `SENTRY_RELEASE` | 共通（任意） | リリース識別子（git SHA など）。リリース単位の追跡に使う |
| `SENTRY_TRACES_SAMPLE_RATE` | Backend / RAG（任意） | トレース（性能の計測）を送る割合 0〜1。未設定・不正値は `0.1`、`0` で止まる |
| `NEXT_PUBLIC_SENTRY_ERROR_SAMPLE_RATE` | Frontend（任意） | 例外の送信割合（`0`〜`1`、未設定は `1`）。ビルド時に渡す |
| `SENTRY_ERROR_SAMPLE_RATE` | Frontend(server、任意) | サーバー側の送信割合を実行時に上書きする |
| `APP_ENV` | 共通 | `development` / `staging` / `production`（Sentry environment） |

`NEXT_PUBLIC_*` は実行時ではなく**ビルド時にバンドルへ埋め込まれる**。ブラウザ側を動かすには
環境に対応する GitHub のリポジトリシークレット `SENTRY_DSN_FRONTEND_STAGING` または `SENTRY_DSN_FRONTEND_PROD` を設定すること（デプロイワークフローが
`--build-arg` で Docker ビルドへ渡す）。未設定のままだと SDK は積まれるが初期化されず、
バンドルだけ増えて1件も送信されない。

DSN の形式にも注意。2023年以降に作られた組織の DSN は `https://oNNN.ingest.us.sentry.io/...`
のようにリージョンが入る。CSP（`frontend/next.config.ts`）は `https://*.sentry.io` を
許可しているのでどちらの形式でも通るが、ここを狭めるとブラウザからの送信が全部ブロックされる。

DSN は Secrets Manager 等に置き、リポジトリには置かない。

### 送信しないもの

Backend の `beforeSend` で次を落とす（履歴書・チャット本文などの個人情報対策）:

- リクエストボディ / Cookie / QueryString
- `Authorization` / `X-Admin-Token` / `X-User-Token` / `X-Company-User-Token` / `X-Internal-Token`
- `X-Origin-Token`（CloudFront の経路証明。漏れると公開ALB直叩きで詐称XFFを署名させられる）/ `Referer`（遷移元のクエリにワンタイムトークンが載る）

トレース（span）は `beforeSend` を通らないため、Backend / RAG では `BeforeSendTransaction` /
`before_send_transaction` に `beforeSend` と同じ処理を入れている。

### トレース（性能の計測）

Sentry の Performance / Insights（API の応答時間など）はトレースが無いと空になる。
送るのは Backend と RAG だけで、割合は上の `SENTRY_TRACES_SAMPLE_RATE` で決める。
Frontend（ブラウザ・サーバーとも）は送信内容を許可リストで組み立てて例外だけを送る方式のため、トレースは送らない。
次は送らない:

- ヘルスチェックと監視（`/health`・`/healthz`・`/metrics`）。ALB / ECS / 監視が定期的に叩くため
- Backend でルートに一致しないリクエスト（スキャン等の 404）。生のパスが名前になり種類が無限に増えるため

Backend は上流の `sentry-trace` の送る/送らないの判断を使わず、自分で決める（frontend は常に「送らない」を伝えてくるため）。RAG は Backend の判断を引き継ぐ。

Backend では `X-Request-ID`（`request_id` タグ）でログと突合できる（3.1 節）。
Frontend の送信項目は下の「送信前に落としているもの」を参照。

### メトリクス

Sentry の Explore → Metrics で見る。SDK の初期化だけで有効になり、追加の設定は要らない（DSN が無ければ送らない）。

| 名前 | 種類 | 送る場所 | 属性 |
|---|---|---|---|
| `ai.calls` | count | Backend（AI 呼び出しの記録時。RAG の AI 利用分も含む） | `feature` `prompt_stage` `model` `provider` `via_fallback` `cache_hit` |
| `ai.cost_usd` | distribution | 同上（合計で費用を見る） | 同上 |
| `ai.tokens` / `ai.latency` | distribution | 同上（0 のときは送らない） | 同上 |
| `rag.cache_lookup` | count | RAG（企業情報キャッシュの照会） | `collection` `result`（`hit_role` / `hit_company` / `miss` / `error`） |

利用者・組織の ID と会社名は属性に入れない。

### 通知

Sentry の Alert Rule で Discord の運用チャンネルへ転送する。CloudWatch アラーム（`slo.md`）と同じチャンネルに揃える。
設定は Sentry の画面で行う（コードと terraform には無い）。

**1. Discord 連携を入れる（組織で1回）**

1. Sentry の Settings → Integrations → Discord → Add Installation
2. 表示される Discord の認可画面で運用チャンネルのあるサーバーを選ぶ（サーバーの「サーバー管理」権限が要る）。Sentry のボットがサーバーに入る
3. 投稿先チャンネルの ID を控える（Discord の設定 → 詳細設定 → 開発者モードを有効にし、チャンネルを右クリック → ID をコピー）。ボットがそのチャンネルに投稿できる権限を持っていること

**2. Alert Rule を作る（Backend / Frontend / RAG の各プロジェクト）**

| 項目 | 値 |
|---|---|
| 種類 | Issues（Issue Alert） |
| Environment | `production`（staging も通知するなら `staging` で別ルールを作る） |
| When（いずれか） | A new issue is created / The issue changes state from resolved to unresolved |
| If（絞り込み） | The issue's level is equal to or greater than `error` |
| Then | Send a notification to the Discord server（手順1のサーバー・チャンネル ID） |
| Action interval | 30 minutes（同じ Issue の連続通知を抑える） |
| 名前 | `production: new or regressed error → Discord` など、環境と転送先が分かる名前 |

新しい種類のエラーと、直したはずのエラーの再発だけを知らせる。同じエラーが続くこと自体は CloudWatch の `target-5xx` が拾う。

**3. 確かめる**

1. Alert Rule の編集画面の「Send Test Notification」で、Discord の運用チャンネルにテスト通知が届くこと
2. 実際の経路も確かめるときは staging で意図的にエラーを起こし（下の「動作確認」）、`staging` のルールで届くこと
3. 設定の有無は Sentry の Alerts 一覧で、各プロジェクトに上のルールがあることを見る

### 動作確認

1. staging に DSN を設定してデプロイ
2. 意図的に 500 を起こす（または Sentry の test event）
3. Sentry Issues で対象環境のイベントを開く。Frontend はルート名とスタック位置、Backend は `request_id` タグを確認する

### 受け入れ条件との対応（#619）

| 受け入れ条件 | 状態 |
|---|---|
| 本番の未処理エラーが通知される | Sentry（本節）。DSN 設定と Alert Rule が必要 |
| 基本メトリクスがダッシュボードで確認できる | `/metrics`（3.2 節 / #1186）+ ALB CloudWatch |
| SLOとアラートルールが文書化されている | [slo.md](./slo.md)（#1187） |

---

## 3.4 エラートラッキング(Sentry)の有効化 (#1185)

**DSN を設定しない限り Sentry は何も送信しない。** コードは Backend / Frontend / RAG の3つに入っているが、
いずれも DSN 未設定なら初期化自体をスキップする（`frontend/lib/sentry.ts` の `sentrySharedOptions()` は
null を返し、`Backend/internal/observability/sentry.go` も DSN 空なら初期化しない）。

### 段階導入の順序

1. **staging で有効化し、1週間ほど様子を見る**
2. 実際に届いたイベントを開いて、**個人情報やトークンが混ざっていないことを自分の目で確認する**
3. 問題なければ本番を有効化する

**展示会など本番の稼働日の直前に有効化しない。** 新しい外部送信を当日直前に増やさない。

### staging を有効化する

| 対象 | 設定先 | 値 |
|---|---|---|
| ブラウザ側 | GitHub リポジトリシークレット `SENTRY_DSN_FRONTEND_STAGING` | Sentry の Frontend プロジェクトの DSN |
| サーバー側(Backend/RAG) | Terraform 変数 `sentry_dsn`（staging の tfvars） | Sentry の Backend プロジェクトの DSN |

ブラウザ側の DSN は `NEXT_PUBLIC_*` なので**ビルド時にバンドルへ焼き込まれる**。
シークレットを登録したあと、frontend を再ビルドするデプロイが走って初めて有効になる。
送信割合は GitHub Actions の変数 `SENTRY_ERROR_SAMPLE_RATE_STAGING` / `SENTRY_ERROR_SAMPLE_RATE_PROD` で環境ごとに指定する。
`0` または範囲外・不正な値では送信が止まる。割合は件数上限と別に、Sentry の契約に応じて超過課金と受理上限を設定する。

サーバー側は staging の `terraform apply` で `.env` に渡り、Backend と rag-review の両方が読む
（同じ `.env` を `env_file` で共有しているため）。

### 本番を有効化する（展示会後）

| 対象 | 設定先 |
|---|---|
| ブラウザ側 | シークレット `SENTRY_DSN_FRONTEND_PROD` |
| サーバー側 | 本番タスク定義の環境変数 `SENTRY_DSN` |

**シークレットは staging と本番で分けてある。** 同じ名前を使うと、staging を有効化した瞬間に
次の本番デプロイでも有効になり、段階導入ができない。

本番のサーバー側だけ注意点がある。`SENTRY_DSN` は ECS タスク定義の `container_definitions` の中
にあり、`terraform apply` で新しいリビジョンは登録されるが、`aws_ecs_service` が `task_definition`
を `ignore_changes` しているため**稼働中のタスクは入れ替わらない**
（`modules/ecs_service_fargate/main.tf`）。反映するには apply 後にデプロイを1回走らせる
（`deployment.yml` は最新リビジョンを取得して image だけ差し替えるので、terraform が入れた
環境変数はそのまま引き継がれる）。frontend/backend に差分が無い場合は
[3.5 の「本番タスク定義へ反映する」](#本番タスク定義へ反映する)と同じ手順で手動反映する。

> かつては `container_definitions` も `ignore_changes` に入っていて、**Terraform に環境変数を
> 足しても永久に本番へ届かなかった**（#1407）。現在は外してあるので、一時的に ignore を外す
> といった作業は不要。

### 送信前に落としているもの

Frontend は `frontend/lib/sentry.ts` の `beforeSend` で許可項目だけをコピーする。
Sentry で確認できるのは、定型化した例外の種類、Next.js チャンクのスタック位置、ビルド時に確定したルート名、ブラウザの種類、環境名とリリース。
面接録画のアップロード失敗には、原因調査用に定義済みの処理段階も付ける。
ルートの動的な値やテナントのホスト名は送らない。メッセージは `[Filtered]` に置き換え、リクエスト情報・ユーザー情報・パンくず・添付は除外する。
送信データを加工できなかった場合や、フィルターを通らない SDK 内部イベントは破棄する。トレースとセッションリプレイは収集しない。
ブラウザのイベントは同一オリジンの `/api/sentry` を経由する。中継側でエラーイベントを再検査し、設定済みの DSN へ転送する。テナントのホスト名やブラウザが送った HTTP ヘッダーは転送しない。

---

## 3.5 クライアントIPをBFFからBackendへ引き継ぐ (#1407)

Next.js の Route Handler（BFF）が Backend を呼ぶと、Backend から見た送信元は
frontend タスクの出口IP1つに収束する。転送しないと「IP単位」のレート制限
（ログイン 20回/分、パスワードリセット 5回/時、企業情報のゲスト投稿 5回/時、
ゲストAI）が**全利用者合計の上限**として効き、展示会など同時アクセスが増える場面で
無関係な利用者が 429 で締め出される。

### 信頼境界

backend の ALB はインターネットに直結しているため、`X-Client-IP` は誰でも送れる。
無条件に採用するとIP単位の制限を詐称で回避できるので、**BFF と共有するトークンが
一致した場合に限り**採用する。

| 区間 | ヘッダー | 採用条件 |
| --- | --- | --- |
| ブラウザ -> CloudFront/ALB/nginx -> Next.js | `X-Forwarded-For` | 各プロキシが末尾へ直前の送信元を追記する。クライアント指定値は先頭に残る |
| CloudFront -> ALB -> Next.js | `X-Origin-Token` | CloudFront のカスタムオリジンヘッダー。ビューアーが同名ヘッダーを送っても CloudFront が上書きするので詐称できない |
| Next.js -> Backend | `X-Client-IP` + `X-Internal-Token` | `lib/api-proxy.ts` の `clientIpHeaders` が、XFF の末尾から `TRUSTED_PROXY_HOPS` 番目の要素だけを載せる。クライアントが送ってきた `X-Client-IP` は読まない |
| Backend | - | `middleware.GetClientIP` が `BFF_INTERNAL_TOKEN` と定数時間比較し、一致かつIPとして妥当なときだけ採用。それ以外は従来どおり ALB が付けた XFF 末尾へフォールバック |

トークン未設定なら BFF は何も送らず、Backend も何も見ない（従来の挙動のまま）。
シークレット未配布でサイトが落ちないようにするための無効化であって、素通しではない。

#### CloudFront を迂回する経路を数えない

本番の ALB は `0.0.0.0/0` に開いており、`api.shukatsu-ai.jp` から得た同じ ALB の IP へ
frontend の Host/SNI で直接接続できる。この迂回経路で
`X-Forwarded-For: <詐称IP>` を送ると、ALB が実IPを末尾へ足して**要素数2の XFF**が
出来上がり、CloudFront 経由の正規リクエストと段数では区別が付かない。
段数だけで信用すると、詐称した先頭を BFF が内部トークン付きで署名して Backend へ渡し、
IP単位の制限を任意のIPごとに分散できてしまう。

そのため `CLOUDFRONT_ORIGIN_TOKEN` を設定した環境では、CloudFront が付けた
`X-Origin-Token` が一致したときだけ段数を信用する。一致しない（＝ALB 直叩き）場合は
何も転送せず、Backend は BFF の出口IPへフォールバックする。

### 環境変数

| 変数 | 置き場所 | 値 |
| --- | --- | --- |
| `BFF_INTERNAL_TOKEN` | frontend タスクと backend タスクの両方 | 同じランダム文字列。prod は Secrets Manager `soc-app/bff-internal` の `bff_internal_token`、staging は Secrets Manager `soc-stg/app-env` の `bff_internal_token`（EC2 の共有 `.env` へ起動時に展開）+ SSM `/soc-stg/bff-internal-token`（いずれも Terraform の `random_password` が生成。staging は全インスタンスで同一必須） |
| `TRUSTED_PROXY_HOPS` | frontend タスクのみ | frontend の手前にいる**必ず通る**プロキシの段数。prod(CloudFront+ALB)=2、prod で `enable_error_fallback=false`(ALBのみ)=1、staging(ALB+edge nginx)=2、ローカル=未設定(1) |
| `CLOUDFRONT_ORIGIN_TOKEN` | frontend タスクのみ | CloudFront が `X-Origin-Token` として付ける値。Secrets Manager `soc-app/bff-internal` の `cloudfront_origin_token`。CloudFront を迂回できる環境（prod）でのみ設定する |

`TRUSTED_PROXY_HOPS` は経路を1段でも増減させたら必ず合わせる。多く見積もると
クライアントが先頭に詰めた詐称値を拾いうるため、迷ったら小さい値（＝より末尾側）にする。
値が XFF の要素数を超えた場合は推測せず転送しない。

数えてよいのは**成功経路に必ず存在し、かつ迂回できない段**だけ。
staging の CloudFront は Route53 SECONDARY の S3 エラーページ専用（失敗時のみ）なので
段数に数えず、常に 2（ALB + edge nginx。nginx へは ALB の SG からしか届かない）。
prod の CloudFront は迂回できるので、段数に数える代わりに
`CLOUDFRONT_ORIGIN_TOKEN` で経路を認証する。

### 本番タスク定義へ反映する

`environment` / `secrets` は ECS タスク定義の `container_definitions` の中にある。
`terraform apply` で新リビジョンは登録されるが、`aws_ecs_service` は `task_definition` を
`ignore_changes` しているため**稼働中のタスクは入れ替わらない**
（`infra/terraform/modules/ecs_service_fargate/main.tf` の `lifecycle`）。反映するには apply 後に
デプロイを1回走らせる（`deployment.yml` は最新リビジョンを取得して image だけ差し替えるので、
terraform が入れた環境変数はそのまま引き継がれる）。frontend/backend に差分が無い場合は
下記の手順で手動反映する。

`BFF_INTERNAL_TOKEN` は frontend と backend の**両方**に入って初めて機能する。
frontend だけ入れ替えると backend は旧リビジョンのまま期待トークンが空になり、
`GetClientIP` が転送された `X-Client-IP` を全て捨てて frontend の出口IP1つへ
再び集約される。必ず2サービスとも流す。

> **`--task-definition soc-app-<svc>`（リビジョン省略）で update-service してはいけない。**
> リビジョンを省略すると AWS CLI は**最新の ACTIVE リビジョン**＝ terraform が
> `var.backend_image` / `var.frontend_image` から登録したものを選ぶ。本番デプロイ
> (`.github/workflows/deployment.yml`) は `soc-backend:<SHA>` / `soc-frontend:<SHA>` しか
> push せず `latest` を更新しないため、tfvars が `:latest`
> (`infra/terraform/environments/prod/terraform.tfvars.example`) のままだと、
> 稼働中のイメージを古いものへ巻き戻すか、存在しないタグでデプロイを失敗させる。

安全な手順は deployment.yml と同じ「最新リビジョンを取って image だけ差し替えて登録」で、
差し替える先を新しい SHA ではなく**稼働中サービスが今使っている image** にする。

```sh
CLUSTER=soc-app

for svc in backend frontend; do
  container="soc-$svc"   # タスク定義上のコンテナ名(soc-backend / soc-frontend)

  # 1) 稼働中サービスが今使っている image を控える（これを維持するのが目的）
  running_td=$(aws ecs describe-services --cluster "$CLUSTER" --services "$svc" \
    --query 'services[0].taskDefinition' --output text)
  running_image=$(aws ecs describe-task-definition --task-definition "$running_td" \
    --query "taskDefinition.containerDefinitions[?name=='$container'].image | [0]" --output text)
  echo "$svc: 稼働中 $running_td / $running_image"
  case "$running_image" in ""|None) echo "image を取得できない。中止" >&2; exit 1;; esac

  # 2) terraform が登録した最新リビジョン(= 新しい environment/secrets 入り)を取り、
  #    image だけ 1) の値へ戻して新リビジョンとして登録する
  aws ecs describe-task-definition --task-definition "$CLUSTER-$svc" \
    --query 'taskDefinition' \
    | jq --arg c "$container" --arg img "$running_image" \
        'del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy)
         | .containerDefinitions |= map(if .name == $c then .image = $img else . end)' \
    > "/tmp/$svc-td.json"

  new_td=$(aws ecs register-task-definition --cli-input-json "file:///tmp/$svc-td.json" \
    --query 'taskDefinition.taskDefinitionArn' --output text)

  # 3) 反映前に、狙った環境変数が入っていて image が変わっていないことを確認する
  aws ecs describe-task-definition --task-definition "$new_td" \
    --query "taskDefinition.containerDefinitions[?name=='$container'].{image:image,env:environment[?name=='TRUSTED_PROXY_HOPS'||name=='CLOUDFRONT_ORIGIN_TOKEN'],secrets:secrets[?name=='BFF_INTERNAL_TOKEN']}"

  # 4) リビジョンを明示して適用する（family だけ渡すと 1) の image が上書きされる）
  aws ecs update-service --cluster "$CLUSTER" --service "$svc" --task-definition "$new_td"
done

# 両方が新リビジョンで安定するまで待つ
aws ecs wait services-stable --cluster soc-app --services backend frontend
```

`--force-new-deployment` は不要（`--task-definition` を変えた時点で新しいデプロイが走る）。
本番が停止日（`desired_count=0`）なら update-service だけ打っておけばよく、
`services-stable` は即座に返る。次にスケジューラが起動した時点で新リビジョンが使われる。

### staging の `.env` はどこから来るか (#1158)

staging は EC2 上の docker compose で、全コンテナが `/opt/app/.env`（0600）を共有する。
**シークレットは user_data に平文で置かない。** user_data は launch template の
バージョンとして保存されるため、`ec2:DescribeLaunchTemplateVersions` を持つ IAM ユーザー
なら誰でも読めてしまう（インスタンス上からは IMDS 経由でも読める）。staging と本番で
同じ値のシークレットも使わない。

| 値 | 置き場所 |
| --- | --- |
| `DB_PASSWORD` | Secrets Manager `<project>/db` の `password`（正本は `modules/rds` の `random_password`） |
| `OPENAI_API_KEY` / `RESEND_API_KEY` / `GOOGLE_CLIENT_SECRET` / `GITHUB_CLIENT_SECRET` / `GITHUB_DISPATCH_TOKEN` / `HOUJIN_BANGOU_APP_ID` / `GBIZINFO_API_KEY` / `SENTRY_DSN` / `ADMIN_SECRET` / `SERVICE_SECRET` | Secrets Manager `<project>/app-env`（初回 apply のみ tfvars から書き込み、以降は Secrets Manager 側が正） |
| `USER_SECRET` / `OAUTH_STATE_SECRET` / `TOKEN_ENCRYPTION_KEY` / `BFF_INTERNAL_TOKEN` | Secrets Manager `<project>/app-env`（Terraform の `random_password` が生成） |
| 上記以外（ドメイン・モデル名・ポートなど） | user_data（秘密ではないのでそのまま） |

user_data は起動時にインスタンスロールでこの2本を読み、`.env` へ展開する。
取得に失敗した場合は `.env` を書かずに異常終了する（空の値のまま起動して
「認証だけ通らない」状態になるのを避けるため）。

`<project>/app-env` のキー名は `.env` の変数名の小文字。user_data 側は
`to_entries | ascii_upcase` で展開するだけなので、**新しいシークレットを配るときは
`environments/staging/main.tf` の `aws_secretsmanager_secret_version.app_env` に
キーを足せばよい**（user_data の編集は不要）。

`SERVICE_SECRET` だけは CI（`sync-whats-new`）が staging の
`/api/admin/whats-new/ingest` を既知の値で叩くため自動生成にできない。GitHub の
リポジトリシークレット `SERVICE_SECRET` と同値にし、**`ADMIN_SECRET` とも本番とも
必ず別値**にする。

値のローテーションは `terraform apply` では行えない（`ignore_changes = [secret_string]`）。
AWS CLI で書き換える。手順は本番と同じなので
[`prod-secrets-rotation.md`](prod-secrets-rotation.md) を参照（`--secret-id` を
`soc-stg/app-env` に読み替える）。**書き換えたあと反映するにはインスタンスの入れ替えが必要**
（user_data は起動時にしか読まない）。

### staging の既存インスタンスへ反映する

`.env` を書くのは launch template の user_data
だけ。ASG は `version = "$Latest"` を指定しており、新しい LT 版を作っても**この指定自体は
変化しない**ため instance refresh は起きない。つまり apply しても稼働中のインスタンスは
古い `.env` のままになる。

そのため `deployment.yml` のデプロイ手順で `.env` を更新している。
**デプロイを1回流せば反映される**。

`BFF_INTERNAL_TOKEN` は **staging 全インスタンスで同じ値でなければならない**。
frontend は `BACKEND_URL=https://<backend_domain>`、つまり ALB 配下の任意のインスタンスの
backend を叩くため、インスタンス毎に生成した値だと組み合わせ次第で検証に失敗し、
`X-Client-IP` が捨てられて全利用者が frontend の出口IP1つへ再集約される
（負荷試験で ASG が最大3台まで増えると顕在化する）。

配り方は1系統に揃えてある:

| 対象 | 経路 |
| --- | --- |
| 新規インスタンス | launch template の user_data が Secrets Manager `<project>/app-env` の `bff_internal_token` を読んで `.env` へ書く |
| 稼働中インスタンス | `deployment.yml` が SSM `/<project>/bff-internal-token` を読んで `.env` を上書き |

SSM パラメータの中身は `random_password.bff_internal_token` と同じ値なので、
どちらの経路でも必ず一致する。SSM を読めなかった場合はデプロイログに `WARN` を出し、
`.env` は変更しない（user_data が書いた正しい値を消さないため）。
`deployment.yml` は **running のインスタンス全台**へ SSH するので、ASG が複数台へ
増えていても配り漏れは出ない。

同じ経路を `SERVICE_SECRET`（CI・運用からのサービス間呼び出し用。#1158）にも使う。
出どころは `var.service_secret_plain` で、新規インスタンスは user_data、稼働中インスタンスは
SSM `/<project>/service-secret` から受け取る。届いていないと staging への更新情報の
取り込みが 503 のまま回復しない（`X-Admin-Secret` が照合するのは `ADMIN_SECRET` ではなく
`SERVICE_SECRET`）。SSM 経由で配るシークレットを増やしたときの継ぎ足しの足し忘れは
`automation/test/staging-env-topup-test.sh` が検出する。

デプロイを待たずに確認するなら。**トークンの値そのものは表示しない**
（端末のスクロールバック・セッション録画・貼り付けたログに残り、拾った者は
公開 backend ALB へ任意の `X-Client-IP` を送って送信元IPを詐称できる）。
ハッシュの先頭12桁だけを突き合わせる:

```sh
# terraform 側の正解（値は出さずハッシュだけ）
EXPECTED=$(aws ssm get-parameter --name /soc-stg/bff-internal-token \
  --query Parameter.Value --output text \
  | tr -d '\n' | openssl dgst -sha256 | awk '{print substr($NF,1,12)}')
echo "expected: $EXPECTED"

# 全 running インスタンスの実値のハッシュ（すべて expected と一致していること）
aws ec2 describe-instances \
  --filters Name=tag:Name,Values=soc-stg-app Name=instance-state-name,Values=running \
  --query 'Reservations[].Instances[].PublicIpAddress' --output text \
  | tr '\t' '\n' | while read -r ip; do
      printf '%s: ' "$ip"
      ssh ubuntu@"$ip" "sudo sed -n 's/^BFF_INTERNAL_TOKEN=//p' /opt/app/.env \
        | tr -d '\n' | sha256sum | cut -c1-12"
    done
```

### 効いているか確認する

```sh
# 別々の回線（テザリング等）から2回ログインに失敗させ、
# 一方が 429 になっても他方が通ることを見る
curl -i -X POST https://shukatsu-ai.jp/api/company-auth/login \
  -H 'Content-Type: application/json' -d '{"email":"...","password":"..."}'
```

企業情報のゲスト投稿の監査ログ（`company_entry_submissions.source_ip`）も同じ経路でIPを取るため、
転送が効いていれば投稿ごとに異なるIPが記録される。

---

## 4. 障害対応

最初の確認は [障害時の初動チェックリスト](./incident-first-response.md)（症状別。アラームの Runbook の飛び先）。
この節は症状ごとの補足。

### 面接レポートが生成されない

**原因候補:**
1. `interview:report` ジョブの失敗（リトライを使い切って archived）
2. OpenAI APIキー無効

**対処:**
```sh
# 本番
aws logs tail /ecs/soc-app/backend --since 1h --format short \
  --filter-pattern '?"[Interview] Report generation failed" ?"[queue] task failed"'
# staging（/opt/app で）
docker compose logs backend | grep "\[Interview\] Report generation failed"
```

回復は利用者のレポート画面の「再試行」（`POST /api/interviews/:id/report/regenerate`）。
仕組みは [redis-jobs.md「未生成レポートの再生成」](./redis-jobs.md#未生成レポートの再生成1476)。

### 職務経歴書レビューが失敗する

**原因候補:**
1. S3接続失敗
2. RAGサービス（rag-review）が停止
3. PDFからテキスト抽出不可

**本番:**
```sh
aws ecs describe-services --cluster soc-app --services rag-review chroma \
  --query 'services[].{n:serviceName,d:desiredCount,r:runningCount}' --output text
aws logs tail /ecs/soc-app/rag-review --since 30m --format short
aws logs tail /ecs/soc-app/chroma --since 30m --format short
```

**ローカル（staging はインスタンスの `/opt/app` で `docker compose ps` と `logs` だけを使う）:**
```sh
# RAG + Chroma を確実に起動（ビルド込み）
make rag-up

# 状態確認（vector_store.ok 必須）
curl -s http://localhost:9000/health
curl -s http://localhost:8000/api/v2/heartbeat
curl -s http://localhost:9000/vector/status

# 旧イメージ疑い → 強制 rebuild
make rag-rebuild

# ログ
docker compose logs --tail 80 chroma rag-review
```

### ES添削が結果を返さない / 504 になる（#1556）

**経路のどれか1つが短いとそこが実効上限**になり、RAG が正常に生成中でも結果も 422 の
案内文も利用者へ届かない。

本番の経路は **ALB を2回通る**（`BACKEND_URL = https://<backend_domain>` なので BFF →
Backend も ALB 経由）。

```
browser → CloudFront(90) → ALB frontend(90) → Next.js BFF
        → ALB backend(90) → Go(85) → RAG
```

staging は CloudFront が無く（`enable_error_fallback` 既定 false）、代わりに edge nginx が入る。

```
browser → ALB frontend(90) → edge nginx(90) → Next.js BFF
        → ALB backend(90) → Go(85) → RAG
```

| ホップ | 設定 | 値 | 効く環境 |
|---|---|---|---|
| CloudFront | `origin_read_timeout`（`modules/cloudfront_app_proxy`） | 90秒 | 本番のみ（`enable_error_fallback = true` のとき） |
| ALB（frontend / backend の2回） | `idle_timeout`（`modules/alb`） | 90秒 | staging / 本番 |
| edge nginx | `proxy_read_timeout`（`infra/nginx/staging-edge.conf`） | 90秒 | staging のみ |
| Go | `http.Client{Timeout}`（`es/review_controller.go`） | 85秒 | 全環境 |
| RAG | `RAG_OPENAI_TIMEOUT_SEC` | 60秒（LLM 1回あたり） | 全環境 |

- **Go の85秒は利用者に見える文面を変えない。** 本番の CloudFront は
  `custom_error_response` で **502 も 504 も 503 + `/service-unavailable.html`** に差し替え、
  staging の nginx も `error_page 502 503 504 =503` で「起動中」ページに差し替える。
  85秒で切っても90秒で切っても画面は同じ。1段短くしている目的は、上流の汎用504より
  先に手放して **Go のログと ALB アクセスログに原因を残す**こと。
- **90秒は「待つ上限」で「処理の上限」ではない。** 1回の LLM 呼び出しが最大
  `RAG_OPENAI_TIMEOUT_SEC` × SDKリトライ1回で、現状は最悪3回直列（評価の段2回＋改善文の段1回。
  改善文の段は `max_tokens` を渡さず引き上げ余地が無いため再試行しない / #1521, #1564）なので
  理論上は90秒を超えうる（#1523 の字数上限が入るとさらに増える）。処理側の打ち切りと併用して
  初めて成立する。
- **#1523 の45秒の経過時間ガードは Web Search を数えていない。** Web Search は
  `rag/routers/es.py` が `_run_es_review` を呼ぶ前に実行し、ガードの時計は
  `_run_es_review` の中で始まる。Web Search 30秒 → ガード内44秒 → 再生成1回 という
  順で合計90秒を超えうる。#1523 が入ったら **ガードを Web Search 込みの締め切りへ
  直す**必要がある（#1588 単体＝`char_limit` が無い状態ではこの経路は存在しない）。
- 90秒の根拠は develop の実測帯。通常15〜35秒、企業名指定で企業情報がキャッシュミスすると
  前段の Web Search が直列に +10〜30秒乗って合計25〜65秒で、これが60秒を超えて 504 に
  なっていた。最悪ケースまでは延ばさない（延ばしても落ちている経路を掴んだまま待つ
  時間が伸びるだけで、利用者には何も届かない）。
- CloudFront の `origin_read_timeout` はクォータ「Response timeout per origin」で既定
  1〜120秒。**120秒を超える値は引き上げ申請が必要**。
- ALB の `idle_timeout` は **ES添削以外の全リクエストにも効く**（有効範囲 1〜4000秒）。
  無応答の接続を掴む時間が 60 → 90秒に伸びるぶん、同時接続数と LCU がわずかに増える。
- **本番デプロイ中は `deregistration_delay = 10`（staging は既定300）が先に効く。**
  切り替え中に走っている ES添削は10秒で切られる。長い処理を確実に通したいなら
  デプロイ中は避ける。

**ターゲット側のアイドルタイムアウトは ALB より長くする**（AWS 推奨。短いとターゲットが
先に接続を閉じ、ALB が再利用しようとして 502 になる）。

| ホップ | 設定 | 値 |
|---|---|---|
| staging edge nginx | `keepalive_timeout`（nginx 既定75秒） | 100s |
| Next.js（両環境の ALB ターゲット） | `next start --keepAliveTimeout`（Node 既定5秒） | 100000ms |

- `--keepAliveTimeout` が無いと Node は既定5秒で TCP 接続を**ALB に通知せず**切る。
  ALB 側が 60 → 90秒に伸びたので「アイドル60〜90秒」の帯が新たに危険になる。低トラフィック
  ではこの帯が最も頻出で、`enable_access_logs` で見えた ELB 5xx の第一候補でもある。
- **staging ではこのリスクを再現できない**。edge nginx は `upstream ... keepalive` を
  持たないため nginx → Next.js は毎回新規接続になる。

**切り分け:**

`curl` のステータスコードでは切り分けられない（前述のとおり本番も staging も 502/504 を
同じ 503 + 静的HTML に差し替える）。一次情報は ALB アクセスログと Go のログ。

```sh
# ALB アクセスログ（#1513 で有効化済み）から該当リクエストの行を取り出す。
# 行の並びは type time elb client:port target:port request_processing_time
# target_processing_time response_processing_time elb_status_code target_status_code ...
aws s3 cp s3://<alb-access-logs-bucket>/<prefix>/<file>.log.gz - | gunzip | grep 'es/review'

# Go 側。context deadline exceeded なら 85秒に到達している
docker compose logs backend | grep es_review                     # staging（/opt/app で）
aws logs tail /ecs/<project>/backend --filter-pattern es_review   # 本番
```

読み方:

- `target_status_code` が `502` で `target_processing_time` が **85前後** → Go が RAG を
  待ちきれずに諦めた側（＝処理が85秒を超えている。RAG 側を見る）
- `target_status_code` が `-` で `elb_status_code` が `504`、`target_processing_time` が
  **90前後** → ALB（本番はさらに手前の CloudFront も候補）が先に切った側
- `target_processing_time` が **10前後**でデプロイ時刻と重なる → `deregistration_delay = 10`

### スコアキャリブレーション「サンプル不足」エラー

各カテゴリのサンプルが5件以上必要です。十分なデータが溜まるまでは手動キャリブレーションは不要です。

### 集合知レコメンドが空を返す

**原因:** 類似ユーザー（コサイン類似度 >= 0.85）が見つからない

**対処:**
1. より多くのユーザーが行動ログを蓄積するまで待つ
2. 類似度閾値の引き下げ（`findSimilarUsers` の `threshold` パラメータ）
3. `POST /api/admin/collective-insights/rebuild-summaries` でサマリーを再集計

---

## 5. データベース管理

### デモ企業データのクリーンアップ（Issue #558）

旧 Seed で投入された `example.com` 系のデモ企業は、起動時の `SeedData` 内で `CleanupDemoCompanies` が冪等実行され自動削除されます。既存環境で手動実行する場合:

```sh
cd Backend && go run ./cmd/migrate
```

`cmd/migrate` はスキーマ更新後に `SeedData` を呼び出すため、デモ企業・関連子テーブルも合わせてクリーンアップされます。サーバー起動時（`go run ./cmd/server`）でも同様に実行されます。

**確認クエリ:**

```sql
SELECT id, name, website_url FROM companies
WHERE website_url LIKE '%.example.com%'
   OR website_url = 'https://example.com'
   OR name IN (
     '株式会社テックイノベーション',
     'エンタープライズシステムズ株式会社',
     'クリエイティブラボ株式会社'
   );
-- 0 件であること
```

### バックアップ・DR体制（#620）

本番/staging は RDS（MySQL）を使用。設定は Terraform 管理（`infra/terraform/modules/rds/`）:

| 項目 | 本番（`soc-app-mysql`） | staging（`soc-stg-mysql`） |
|---|---|---|
| 保存データ暗号化 | `storage_encrypted = true`（デフォルトAWS管理キー） | 同左 |
| 自動バックアップの保持期間 | 7日（`rds_backup_retention_period`） | 3日（`modules/rds` の既定値） |
| 削除保護 | `deletion_protection = true` | 無効 |
| PITR（ポイントインタイムリカバリ） | 保持期間内の任意時点 | 同左 |

実値は次で確かめる（読み取りのみ）:

```sh
aws rds describe-db-instances \
  --query 'DBInstances[].{id:DBInstanceIdentifier,retention:BackupRetentionPeriod,deletion:DeletionProtection}' --output table
```

S3（履歴書・面接動画）は `infra/terraform/modules/s3/` でサーバーサイド暗号化（SSE）を設定済み。

**復旧手順（PITR、RDS）:**

```sh
# 1. 復旧先の一時DBインスタンスを作成（元インスタンスは変更しない）
aws rds restore-db-instance-to-point-in-time \
  --source-db-instance-identifier soc-app-mysql \
  --target-db-instance-identifier soc-app-mysql-restore-test \
  --restore-time <YYYY-MM-DDThh:mm:ssZ>

# 2. 復旧確認後、アプリのDB接続先を切り替える（DNS/接続文字列の更新が必要）
# 3. 検証済みであれば旧インスタンスを削除、または保持して後日削除
```

**ChromaDB（ベクトルストア）復旧:** 永続ボリューム喪失時は `rag/` の再インデックス処理（企業ドキュメントの再embed）で再構築する。手順は [`chroma-migration.md`](chroma-migration.md) を参照。

> 復旧リハーサル（実際の `restore-db-instance-to-point-in-time` 実行・結果記録）は本番環境への影響を伴うため未実施。実施する場合は本番から隔離された一時インスタンスに対して行い、結果をこのセクションに追記すること。

**ローカル/開発環境の簡易バックアップ:**

```sh
docker compose exec db mysqldump -u root -p app_db > backup_$(date +%Y%m%d).sql
```

**ローカル/開発環境のリストア:**

```sh
docker compose exec -T db mysql -u root -p app_db < backup_YYYYMMDD.sql
```

### よく使うクエリ

```sql
-- ユーザー別スコア確認
SELECT user_id, weight_category, score
FROM user_weight_scores
WHERE user_id = 1
ORDER BY score DESC;

-- 企業別選考通過率
SELECT c.name, uas.status, COUNT(*) as cnt
FROM user_application_statuses uas
JOIN companies c ON c.id = uas.company_id
GROUP BY c.name, uas.status
ORDER BY c.name;

-- 集合知ログ蓄積状況
SELECT action_type, COUNT(*) as cnt
FROM collective_insight_logs
GROUP BY action_type;

-- キャリブレーション履歴
SELECT category, version, weight, pass_rate, correlation, is_active
FROM score_calibration_weights
ORDER BY version DESC, category;
```

---

## 6. 管理画面操作

### 企業プロファイル再計算（#202）

1. `POST /api/admin/profile-recalculation/run` を実行
2. `GET /api/admin/profile-recalculation/history/{companyID}` で更新履歴を確認
3. 問題がある場合は `POST /api/admin/profile-recalculation/{companyID}/rollback` でロールバック

### スコア相関レポート確認（#203）

```sh
GET /api/admin/score-validation/correlation
```

レスポンスの `low_correlated` に含まれるカテゴリは通過率との相関が低いため、質問内容の見直しが推奨されます。

### A/Bテスト設定（#203）

1. バリアント作成:
```sh
POST /api/admin/score-validation/variants
{
  "experiment_name": "phase1_q3_2024",
  "variant_name": "treatment_a",
  "description": "新しい技術志向質問セット",
  "traffic_ratio": 0.5
}
```

2. 結果確認（一定期間後）:
```sh
GET /api/admin/score-validation/variants/results?experiment=phase1_q3_2024
```

### 監査ログ確認

```sh
GET /api/admin/audit-logs
```

全管理操作（企業作成・更新・削除等）が記録されています。

---

## 本番の可観測性（#1497）

本番で障害を検知・追跡するために、ALB アクセスログ・Sentry・CloudWatch アラームを入れた。
アラームが鳴ったときの初動は [障害時の初動チェックリスト](./incident-first-response.md)。

### 入れたもの

**ALB アクセスログ** — `s3://soc-app-alb-logs`、保持30日。
`enable_access_logs` で切り替える。staging は既定の `false` のまま（コスト）。

**Sentry** — `SENTRY_DSN` / `SENTRY_ENVIRONMENT` を backend のタスク定義へ。
`terraform.tfvars` の `sentry_dsn` に値を入れる。空なら `InitSentry` が no-op に
なるので、未設定のままでも起動はする。

**CloudWatch アラーム** — SNS トピック `soc-app-alarms` 経由で Discord の運用チャンネルへ届く。
中継は staging の Lambda `soc-stg-discord`（`infra/terraform/environments/staging/alarm_relay.tf`）。
投稿先は staging terraform の `alarm_discord_webhook_url`（秘密値。`TF_VAR_` で渡し、tfvars には書かない）。
メール（`alarm_email`）も併用できる。メールは届いたメールで **Confirm するまで有効にならない**。
確認は `aws cloudwatch set-alarm-state --alarm-name <名前> --state-value ALARM --state-reason test`（次の評価で元に戻る）。

| アラーム | 条件 |
| --- | --- |
| `target-5xx` | アプリの5xxが5分で5件超 |
| `target-latency` | backend TG の p95 応答が10秒超を15分（5分×3回） |
| `rds-free-storage` | 空き2GiB未満 |
| `rds-connections` | 接続数がしきい値超を2回 |
| `rds-cpu` | CPU 80%超が10分 |
| `valkey-storage` / `valkey-ecpu` | Valkey Serverless の保存容量・ECPU が上限の75%（[redis-jobs.md](./redis-jobs.md)） |

**staging のアラーム** — SNS トピック `soc-stg-alarms`（prod とは別）。
`infra/terraform/environments/staging/alarms.tf` に、prod と同じ5本（`target-5xx` / `target-latency` /
`rds-free-storage` / `rds-connections` / `rds-cpu`）を置く。しきい値と「停止中は鳴らさない」設計は prod と同じ。
ただし `target-5xx` / `target-latency` は5分×3回連続（15分）で超えたときだけ鳴る（prod の `target-5xx` は1回で鳴る）。
staging は compose 再起動でデプロイするのでデプロイ中に一時的な 5xx・遅延が出る。それでは鳴らさず、続く障害にだけ反応させるため。
5xx の件数は 5xx が無い5分には値が出ない（欠損）。欠損を飛ばすと間隔の空いたデプロイが「連続」に数えられるので、`target-5xx` は `FILL(m1, 0)` で欠損を0に埋めて判定する。
通知先は本番と同じ Discord の運用チャンネル（同じ Lambda が中継し、通知に「staging」と出る）。反映は `terraform apply`（staging）で行う。

**稼働監視**（`prod/alarms.tf` の後半、`prod/uptime_checks.tf`）— 名前が `soc-app-uptime-` で始まるアラームは
稼働中だけ有効。`prod-uptime-scheduler.yml` が起動完了（backend の `/health` が 200）で有効にし、停止を始める前に無効にする。

| アラーム | 条件 | 停止中 |
| --- | --- | --- |
| `uptime-be-healthy-hosts` / `uptime-fe-healthy-hosts` | TG の健全なターゲットが3分続けて0台 | 無効 |
| `uptime-rag-running` | rag-review のタスクが3分続けて0台（ECS の CPU 指標の欠損） | 無効 |
| `uptime-elb-502` / `uptime-elb-504` | ALB 自身の 502 / 504 が5分で5件超（503 は停止中の値なので対象外） | 無効 |
| `uptime-ready-check`（us-east-1） | Route53 ヘルスチェックで `https://api.<domain>/ready` が3分続けて失敗 | 無効 |
| EventBridge `soc-app-ecs-deploy-failed` | ECS の `SERVICE_DEPLOYMENT_FAILED` | 常時 |
| `soc-stg-discord-lambda-errors`（staging） | Discord Lambda（起動トリガー・リマインド・アラーム中継）の Errors が5分で1件以上 | 常時 |

有効/無効の確認: `aws cloudwatch describe-alarms --alarm-name-prefix soc-app-uptime- --query 'MetricAlarms[].[AlarmName,ActionsEnabled]'`（外形監視は `--region us-east-1` を付ける）。

### 設計上の要点: 計画停止中に鳴らさない

本番は「指定日のみ終日起動」で、**稼働していない時間の方が長い**。
停止中に鳴るアラームを置くと通知が無視される状態になり、結局いまと同じになる。

- `treat_missing_data = "notBreaching"`（データが無い＝停止中は正常扱い）
- **停止中でも出る `HTTPCode_ELB_5XX` は対象にしない**。これはターゲット全滅時に
  ALB が返す503で、計画停止中は常時発生する
- 稼働していないと発生しない指標だけを見る

### 停止中の見え方

frontend は CloudFront 経由で、ALB が 500/502/503/504 を返すと
`s3://soc-app-errors-production/service-unavailable.html` へフェイルオーバーする
（`enable_error_fallback`、既定 `true`）。学生には「ただいまメンテナンス中です」の案内が出る。

API (`api.shukatsu-ai.jp`) は JSON を返す前提のため対象外で、素の503になる。
