# 面談準備アシスタントの AI の比較（SOCAIAGENT-996）

教員の面談準備で、AI が学生の記録どうしを結び付けて「確認する点の候補」を出せるかを、架空データで比べる。
結果と判断案は [RESULTS_2026-12-16.md](RESULTS_2026-12-16.md)。

データはすべて架空で、`dataset.py` が乱数の種を固定して作る。実データは使わない・置かない。

## 使い方

Python 3.10 以上の標準ライブラリだけで動く。このディレクトリで実行する。

```bash
python baseline.py                       # AI を使わない基準（通信なし）
OPENAI_API_KEY=... python run.py openai openai.json  # 2モデル × 30人 × 3回（利用費がかかる）
python run.py local qwen2.5:3b local.json  # ollama で 15人 × 1回
python score.py openai.json              # 自動採点（local.json も同じ）
```

出力の JSON はコミットしない（`.gitignore` の対象）。
モデルの応答は実行のたびに変わるので、数字は結果の表と完全には一致しない。
