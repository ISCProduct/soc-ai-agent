# 検索品質の固定セット評価（#1773）

学生検索（企業向けスカウトのセマンティック検索）と企業リサーチ（キャッシュ済み文書の検索）の品質を、
固定のクエリと正解のセットで測る。埋め込みモデル・Chroma の設定・キャッシュの効かせ方を変えるときに、
変更の前後を同じ物差しで比べるために使う。検索アルゴリズムの改善そのものは対象外。

## 何を測るか

| 対象 | 通す経路（本番と同じ関数） | 固定セット |
|---|---|---|
| 学生検索 | `student_profile_store.upsert_student` → `query_students` | `rag/evaluation/search_quality/data/student_search.json`（学生20人・クエリ11件） |
| 企業リサーチ | `services/chunking.split_text`（本番の書き込み口と同じ分割）→ `vector_store.set_cached_documents` → `get_cached_documents`（企業［＋企業ハッシュ］・職種の絞り込み、職種が無ければ同じ企業へのフォールバック、鮮度判定、上位5件）。本番の入口 `services/cache.get_cached_context` は通さず、その中で呼ばれる `get_cached_documents` を直接呼ぶ（クエリ文字列の既定値と例外時の空返却は対象外）。件数5は `get_cached_context` と同じ値を評価側の定数 `COMPANY_RESEARCH_N_RESULTS` に持っているので、本番側を変えたらこちらも合わせる | `rag/evaluation/search_quality/data/company_research.json`（架空の6社・文書29件・クエリ13件）。返った chunk は元の文書へ戻して順位を付ける（同じ文書の chunk は最初の順位だけ数える） |

指標（クエリごとに計算してマクロ平均）:

- **Precision@k**: 上位 k 件のうち正解の割合。返った件数が k 未満でも分母は k
- **Recall@k**: 正解のうち上位 k 件に入った割合
- **MRR**: 最初の正解の順位の逆数
- **nDCG@k**: 2値の関連度での nDCG
- 企業リサーチの不変条件（**基準値と関係なく、0 でなければ失敗**）:
  - 他社の文書が混ざった件数（企業名またはサニタイズ前の企業名が違う文書）
  - 期限切れの文書が返った件数（固定セットの `stale: true` の文書は、取得時刻を期限切れにして保存する）
  - 上限（5件）を超えて返ったクエリの数（みなと商事の営業は6件置いてある）

k は学生検索が 1・3・5・10、企業リサーチが 1・3・5（本番が上位5件だけを使うため）。
企業リサーチは1社あたりの文書が少ないので、Precision@3・@5 は構造上低く出る。比較には Recall・MRR・nDCG を使う。

## 固定セットの作り方

- **匿名の合成データだけで作る。** 実在の学生・企業のデータは入れない。メールアドレス・電話番号・郵便番号らしき文字列があると読み込みで失敗する
- 学生プロフィールは本番の `ScoutProfileText`（`取得資格:` `希望業界:` `自己PR:` などの行）と同じ形にする
- 正解は「そのクエリの条件を満たす文書」を全部挙げる。複数条件のクエリ（例: リーダー経験があって React ができる）は、すべてを満たす文書だけを正解にする
- 企業リサーチは結果が本文で返るので、本文の重複は禁止（本文から文書 ID を引く）
- 表記違いで同じ名前にサニタイズされる企業は `company_original`（サニタイズ前の名前）で分ける。本番と同じく企業ハッシュ付きのキーで保存・検索する
- 期限切れの文書（`stale: true`）は正解にできない
- 長い文書（例: `h-eng-long`）は分割して保存される。答えが後半にだけある質問（`cq13`）で、分割が効いているかを測る
- 個人情報の検査は本文だけでなく、ID・企業名・説明など全ての文字列にかかる

## 実行方法

前提: `rag/requirements.txt` を入れた環境で実行する（`pip install -r requirements.txt -c constraints.txt`）。
費用のかからない既定（ハッシュ埋め込み・メモリ上のストア）でも、検索経路の `vector_store` が chromadb を import するため。

```sh
cd rag

# CI と同じ（費用なし）。決定的なハッシュ埋め込みとメモリ上の Chroma 互換ストア
python scripts/eval_search_quality.py

# 本番と同じ埋め込み（OPENAI_API_KEY が必要・費用がかかる）と本物の Chroma（メモリ上）
python scripts/eval_search_quality.py --embedder openai --store chroma --output /tmp/before.json

# 設定を変えてもう一度測り、前の結果と比べる（下がった指標があれば終了コード 1）
OPENAI_EMBEDDING_MODEL=text-embedding-3-large \
  python scripts/eval_search_quality.py --embedder openai --store chroma --baseline /tmp/before.json
```

`--tolerance 0.02` のように許容する下げ幅も指定できる。`--output` にはクエリごとの順位も残るので、
どのクエリで順位が変わったかを確認できる。

## CI での扱い

`rag/tests/test_search_quality.py` が、ハッシュ埋め込みとメモリ上のストアで両方の経路を通し、
同梱の基準値（`data/baseline_hash_memory.json`）と一致することを確認する。結果は決定的なので許容幅は 0。

- **ハッシュ埋め込みは品質の絶対値の目安にはならない**（文字 bigram の一致を見るだけ）。CI で見ているのは、
  絞り込み・フォールバック・鮮度・件数・順位付けといった**検索経路のコードの回帰**である
- 検索経路を意図して変えて値が変わった場合は、変化を確認したうえで基準値を更新する:
  `python scripts/eval_search_quality.py --update-baseline`
- OpenAI の埋め込みでの評価は費用と API キーが要るので CI では行わず、設定を変える PR の作成者が手元で実行し、
  前後の表を PR に貼る

### 固定セットの限界

固定セットは件数が少ない（学生検索はクエリ11件・上位10件まで、企業リサーチはクエリ12件で正解はほぼ1文書）。
1クエリの変動で平均が8〜9ポイント動き、企業リサーチの Recall@3 は 1.0 で飽和している。本番の学生検索の既定 `top_k` は 50 だが、評価は上位10件までしか見ていない。
CI での検索経路の回帰の検知には十分だが、**OpenAI の埋め込みでの前後比較（埋め込みモデルの採否など）の根拠にするには、固定セットの拡充が要る**。
小さな差は測れていないものとして扱うこと。

検索経路を変える PR は、意図した変化でも基準値との完全一致のテストが落ちる。変化を確かめたうえで基準値を更新し、その PR に含める。

### 本番の内部実装への依存

評価は `vector_store` の内部（`_chroma_client` / `_chroma_lock` / `_doc_ids` / `_sanitize_collection_name`）と、Chroma の API のうち検索経路が使う部分だけを再現したメモリ上のストアに依存している。
`vector_store` の作りを変えたときは、`rag/evaluation/search_quality/runner.py` と `memory_store.py` も合わせて直す（壊れると基準値のテストが落ちる）。

メモリ上のストアは Chroma の既定の距離（l2）に合わせている。本物の Chroma（`--store chroma`）と比べると、
距離がほぼ同じ文書の下位の並びが入れ替わることがある（Chroma は近似近傍探索と float32 を使うため）。
同梱のセットでは指標の平均は一致している。

## 関連

- [RAG サービス詳細](./rag-service.md)
- コスト削減で軽い経路に落とすとき（SOCAIAGENT-328 など）は、変更の前後でこの評価を実行する

## 文書の分割と距離の閾値（SOCAIAGENT-660）

企業コンテキストの本文は、書き込む前にトークン数で分割し、chunk ごとに埋め込んで保存する（`rag/services/chunking.py`）。
以前は1件のまま埋め込み、埋め込みの上限（`RAG_MAX_EMBED_TOKENS`）を超えた後半は切り詰められて検索に効かなかった。
分割は `/company/context` と `services/cache.set_cached_context`（Web 検索・企業 brief の保存）の両方の書き込み口で行う。
chunk のメタデータには `chunk_index` と `chunk_count` が入る。

| 環境変数 | 既定 | 意味 |
|---|---|---|
| `RAG_CHUNK_TOKENS` | 300 | chunk のトークン数（埋め込みと同じ tiktoken で数える）。`RAG_MAX_EMBED_TOKENS` を超えない。0 で分割しない（切り戻し用） |
| `RAG_CHUNK_OVERLAP_TOKENS` | 36 | 隣の chunk と重ねるトークン数（chunk より小さくする） |
| `RAG_MAX_DISTANCE` | 未設定（無効） | 検索で返す文書の cosine 距離（1 − 類似度）の上限。コレクションの距離関数（l2 / cosine）によらず cosine 距離に直して比べる。超える文書しかなければキャッシュミス（従来の Web 検索へ）。職種違いのフォールバックにも掛かる |

### 既定値を決めた評価（2026-12-07、text-embedding-3-small・本物の Chroma）

| 分割（トークン） | chunk 数 | MRR | Recall@1 | `cq13` の順位 |
|---|---|---|---|---|
| 分割しない | 29 | 0.9615 | 0.9231 | 2 |
| 200 | 40 | 1.0 | 1.0 | 1 |
| 300（既定） | 36 | 1.0 | 1.0 | 1 |
| 400 | 33 | 0.9615 | 0.9231 | 2 |
| 500 | 32 | 0.9615 | 0.9231 | 2 |
| 800 | 31 | 0.9615 | 0.9231 | 2 |

距離（cosine 距離、分割 300）: 正解の文書は 0.33〜0.82、関連の薄い質問（天気・料理など）の1位は 0.62〜0.89 で、分布が重なる。
絶対値の閾値では両者をきれいに分けられないので、`RAG_MAX_DISTANCE` は既定で無効にした。
有効にするなら候補は 0.83（正解はすべて残り、関連の薄い質問の1位は 20 件中 8 件が落ちる）。
有効にしたあとはキャッシュのヒット・ミスのログ（`chromadb cache hit` / `cache miss`）と、閾値で落とした件数のログ
（`chromadb dropped documents beyond max distance`）でミス率を見て、Web 検索が増えすぎていないかを確かめる。

### 反映のされ方と切り戻し

分割はマージ後に新しく書き込む文書から効く。書き込み口は `/company/context`・`services/cache.set_cached_context`
（Web 検索・企業 brief の保存）・`/vector/reembed`（企業ベクトルの取り直し）の3つで、どれも分割してから埋め込む。

- 既存の文書（1件のまま保存されたもの）は、同じ企業・用途に次に書き込まれたときに置き換わる。ID は
  `{digest}_{chunk 番号}` なので1件目は同じ ID で上書きされ、余りは書き込みのあとの掃除で消える（SOCAIAGENT-659）
- 書き込まれない文書も、TTL（`RAG_SEARCH_CACHE_TTL_SECONDS`、既定 24 時間）を過ぎると検索に出ない
- 全件再構築（`scripts/rebuild_collections.py`）は文書と埋め込みを写すだけで、分割し直さない。分割のための再構築は要らない
- すぐに入れ替えたい企業は、管理画面の再取得（`/vector/reembed`）で取り直す（Web 検索の費用がかかる）

埋め込みの件数は chunk 数に比例して増える（評価セットでは 29 → 36 件）。呼び出しの回数は変わらない
（1回の書き込みの chunk をまとめて `embed_texts` に渡す）。

切り戻しは `RAG_CHUNK_TOKENS=0`（以降の書き込みを1件のままにする）。分割して保存した文書は、次の書き込みか TTL で入れ替わる。
