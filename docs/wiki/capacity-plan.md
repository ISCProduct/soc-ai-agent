# キャパシティ計画（1万人利用のピーク想定）

SOCAIAGENT-821。ECS の max=2、RDS `db.t4g.micro`、RAG/Chroma 単一という現行の天井を、
**ピーク同時利用に耐える数値**へ見直すための前提・算出式・提案値をまとめる。

> ここに書く数値はすべて**仮定**であり、実測値ではない。学校ヒアリング（利用日・授業内の同時利用人数）の結果で
> `a` / `b` / `r` を差し替え、同じ式で再計算する。実負荷試験は行っていない。

## 1. 前提値（仮定）

| 記号 | 意味 | 仮定値 |
|---|---|---|
| N | 登録利用者数 | 10,000 |
| a | ピーク時の同時アクティブ率 | 10% |
| b | 同時アクティブのうち AI 機能（面接・添削・チャット）を同時に叩く率 | 5% |
| r | 同時アクティブ1人あたりの平均リクエスト率 | 0.1 req/s |
| Cb | backend 1タスク(0.5 vCPU)が捌ける req/s | 25（仮定） |
| Cf | frontend 1タスク(0.25 vCPU)が捌ける SSR req/s | 20（仮定） |
| Cr | rag-review 1タスクが同時に捌ける AI 処理数（LLM 待ち中心） | 15（仮定） |
| u | オートスケールの目標 CPU 使用率 | 70%（実設定値） |

## 2. 算出式と結果

- 同時アクティブ A = N × a = **1,000**
- 総リクエスト率 R = A × r = **100 req/s**
- 同時 AI 処理数 W = A × b = **50**
- backend タスク数 = R ÷ (Cb × u) ≒ 5.7 → 平常サイズで 6 台、サイズを倍(1 vCPU)にすれば 3 台
- frontend タスク数 = (R × 1/3) ÷ (Cf × u) ≒ 2.4 → 3 台（SSR は全リクエストの約 1/3 と仮定）
- rag-review タスク数 = W ÷ Cr ≒ 3.3 → 4 台
- DB 接続: backend は 1 タスクあたり最大 30 接続（`DB_MAX_OPEN_CONNS` 既定）。実使用は 1 タスク 10 程度と仮定すると 8 台で約 80。
  Realtime 面接を有効にすると、発話保存のロック用に 1 タスクあたり最大 5 接続（`DB_REALTIME_LOCK_MAX_CONNS` 既定）が別に加わる。
  MySQL の既定式（`DBInstanceClassMemory/12582880`）での `max_connections` は micro 約 85 / small 約 170 / medium 約 340。
  micro では最大台数で余裕がなくなる。

## 3. 提案値（2段構え）

**常時値**（`variables.tf` の既定。常時のコストは増えない）と、**一斉利用日だけ上げる値**（`peak.tfvars.example`）に分ける。

| 項目 | 現行 | 常時値 | 一斉利用日 |
|---|---|---|---|
| backend max_capacity | 2 | 6 | 8 |
| frontend max_capacity | 2 | 4 | 4 |
| rag-review max_capacity（新規。CPU 追跡） | なし(固定1) | 3 | 4 |
| backend CPU/メモリ | 512 / 2048 | 512 / 2048 | 1024 / 4096 |
| rag-review CPU/メモリ | 256 / 512 | 256 / 512 | 512 / 1024 |
| chroma CPU/メモリ | 512 / 1024 | 512 / 1024 | 1024 / 2048 |
| chroma desired | 1 | 1 | 1（下記） |
| RDS クラス | db.t4g.micro | db.t4g.micro | db.t4g.medium |

- `max_capacity` は上限なので、負荷が無ければ課金は増えない。常時値で引き上げる理由は、突発的な利用増でも天井に張り付かないため。
- Chroma は EFS 上の単一書き込み主体（`IS_PERSISTENT`）なので、台数では増やさずサイズで受ける。複数台化は別課題（レプリケーション方式の検討が要る）。
- 常時値のまま全台数が上限まで伸びる状況では DB 接続が micro の上限に近づく。一斉利用日が分かっているときは前日に一斉利用日の値へ上げる。

## 4. コスト増分の概算（東京リージョン・オンデマンド）

単価は AWS 公開料金表（Price List、ap-northeast-1、2026-11-25〜27 版）から読み取った値。
Fargate は Linux/x86（タスク定義に `runtime_platform` 指定なし）、RDS は MySQL・Single-AZ（`multi_az = false`）。

| 項目 | 単価 |
|---|---|
| Fargate x86 vCPU | $0.05056 / 時 |
| Fargate x86 メモリ | $0.00553 / GB 時 |
| RDS db.t4g.micro | $0.025 / 時 |
| RDS db.t4g.small | $0.050 / 時 |
| RDS db.t4g.medium | $0.101 / 時 |

（参考: Fargate ARM は vCPU $0.04045・メモリ $0.00442 で約 2 割安い。現行定義は x86 のため未検討、別課題）

- 常時値: **$0**（max の引き上げは負荷が出たときだけ課金される）。
- 一斉利用日の増分は、台数がどこまで伸びるかで幅がある。いずれも稼働日の通常運用（各サービス1台・現行サイズ）との差。
  - **サイズのみ上げ、台数は各1台のまま**: 約 $0.16/時（backend +$0.036、rag-review +$0.015、chroma +$0.031、RDS medium +$0.076）。
  - **ピーク値で上限台数まで伸びた場合**（backend 8台 1 vCPU/4GB、frontend 4台、rag-review 4台 0.5 vCPU/1GB、chroma 1 vCPU/2GB、RDS medium）: 約 $0.81/時
    （backend +$0.545、frontend +$0.046、rag-review +$0.108、chroma +$0.031、RDS +$0.076）。
  - 8 時間・月 10 日で、前者は約 $13/月、後者は約 $64/月。実際の台数は負荷しだいで両者の間になる。
  - 本番は稼働日のみ起動するため、この日数だけが増える。

## 5. 適用手順と注意

- 本課題では `terraform apply` はしない。適用は人が行う。
- CPU/メモリの変更は新しいタスク定義リビジョンを登録するが、サービスは `task_definition` を `ignore_changes` しているため、
  **次の本番デプロイ**（最新リビジョンを拾う）か強制再デプロイまで反映されない。chroma はデプロイ対象外なので強制再デプロイが必要。
- RDS クラス変更は**再起動**を伴う（`apply_immediately = true`）。稼働日の前日など、DB が停止している／影響のない時間に行う。
  RDS は稼働日スケジューラが起動・停止するため、そのタイミングと重ならないようにする。
- backend/frontend/rag-review の `desired_count`・`min_capacity` は uptime スケジューラが更新し、Terraform は `ignore_changes` で尊重する。
  スケジューラ（`prod-uptime-scheduler.yml`）と `automation/ops/prod-scale.sh` は `chroma rag-review backend frontend` の4つを対象にしており、
  スケーラブルターゲットが登録済みなら min を desired に合わせる。rag-review のターゲットは今回**新規作成**されるが、
  初期 `min_capacity` は 0 固定で、サービスの `desired_count` も `ignore_changes` のため、**apply が rag-review を起動することはない**
  （停止日でも課金は増えない）。
- 稼働日に apply した場合は、min=0 のターゲットが既存の1台を CPU 追跡で縮退させうる（タスク0ではメトリクスが出ず自力復帰できない）。
  apply 後に `PROJECT_NAME=soc-app ./automation/ops/prod-scale.sh 1` を実行するか、次の毎時スケジューラ実行（最大1時間）で min が 1 に揃う。
- 並行して共有 Redis（SOCAIAGENT-820）が terraform を変更する。サイドカー redis の定義には触れていないが、apply 順は調整する。

関連: [operations.md](operations.md) / [slo.md](slo.md) / `docs/architecture/infra-decision-oci-stg-aws-prod.md`
