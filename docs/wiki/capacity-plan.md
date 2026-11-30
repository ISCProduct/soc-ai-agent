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

## 4. コスト増分の概算（東京リージョン・オンデマンド、概算）

単価は Fargate 約 $0.0506/vCPU 時・$0.00553/GB 時、RDS(MySQL) micro 約 $0.026/時・medium 約 $0.104/時を使う（公式料金表で再確認すること）。

- 常時値: **$0**（max の引き上げは負荷が出たときだけ課金される）。
- 一斉利用日（ピーク時の台数・サイズで稼働した場合）の増分: 1時間あたり約 $0.43
  （backend +$0.18、frontend +$0.03、rag-review +$0.11、chroma +$0.03、RDS +$0.08）。
  8 時間で約 $3.5/日、月 10 日で約 $35。本番は稼働日のみ起動するため、この日数だけが増える。

## 5. 適用手順と注意

- 本課題では `terraform apply` はしない。適用は人が行う。
- CPU/メモリの変更は新しいタスク定義リビジョンを登録するが、サービスは `task_definition` を `ignore_changes` しているため、
  **次の本番デプロイ**（最新リビジョンを拾う）か強制再デプロイまで反映されない。chroma はデプロイ対象外なので強制再デプロイが必要。
- RDS クラス変更は**再起動**を伴う（`apply_immediately = true`）。稼働日の前日など、DB が停止している／影響のない時間に行う。
  RDS は稼働日スケジューラが起動・停止するため、そのタイミングと重ならないようにする。
- backend/frontend の `desired_count`・`min_capacity` は uptime スケジューラが更新し、Terraform は `ignore_changes` で尊重する。
  rag-review のスケーラブルターゲットは今回**新規作成**され、初期 `min_capacity` は `rag_review_desired_count`（既定 1）になる。
  停止日に apply すると rag-review が 1 台起動して次の停止処理まで残るため、稼働日に apply するか、apply 後に
  `automation/ops/prod-scale.sh` で状態を実態に合わせる。
- 並行して共有 Redis（SOCAIAGENT-820）が terraform を変更する。サイドカー redis の定義には触れていないが、apply 順は調整する。

関連: [operations.md](operations.md) / [slo.md](slo.md) / `docs/architecture/infra-decision-oci-stg-aws-prod.md`
