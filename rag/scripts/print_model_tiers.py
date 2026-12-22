#!/usr/bin/env python3
"""現在の環境変数から RAG の層別モデル解決結果を表示する（SOCAIAGENT-1040）。

staging で AI_MODEL_PREMIUM / AI_MODEL_LIGHT を明示したあと、
意図したモデル名になっているかを確認する。外部 API は呼ばない。

使い方:
  cd rag && python3 scripts/print_model_tiers.py
"""
from __future__ import annotations

import os
import sys

# rag/ を cwd にしたときの import 用
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from services.model_tiers import (  # noqa: E402
    ENV_LIGHT,
    ENV_PREMIUM,
    es_improve_model,
    es_review_model,
    hints_parse_model,
    resume_review_model,
    summary_model,
)


def main() -> None:
    print("env:")
    for name in (
        ENV_PREMIUM,
        ENV_LIGHT,
        "OPENAI_ES_REVIEW_MODEL",
        "OPENAI_ES_IMPROVE_MODEL",
        "OPENAI_REVIEW_MODEL",
        "OPENAI_CHAT_MODEL",
        "OPENAI_HINTS_PARSE_MODEL",
    ):
        print(f"  {name}={os.getenv(name, '')!r}")
    print("resolved:")
    rows = (
        ("es_review (premium)", es_review_model()),
        ("es_improve (light)", es_improve_model()),
        ("resume_review (premium)", resume_review_model()),
        ("summary (light)", summary_model()),
        ("hints_parse (light)", hints_parse_model()),
    )
    for label, model in rows:
        print(f"  {label}: {model}")


if __name__ == "__main__":
    main()
