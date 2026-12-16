"""SOCAIAGENT-660: 本物の Chroma で、書き直したあとの検索が全件を読む経路で文脈を返す。

conftest が chromadb をスタブに差し替えるので、本物の chromadb は別プロセスで動かす（学生プロフィールのテストと同じ）。
HNSW の検索（collection.query）は、同じ企業を2回書いたあとに「k に対して返せる件数が足りない」と失敗することがある
（chromadb 0.6.3 で再現を確認したと指摘された。失敗するとキャッシュミスになり、書き直されるまで文脈なしで回答される）。
失敗するかどうかは Chroma の内部の状態次第なので、ここでは query を使えない状態にして、
全件を読む経路（get(include=embeddings) で距離を計算する）が本物の Chroma でも動くことを確かめる。
"""
from __future__ import annotations

import os
import subprocess
import sys
import textwrap

import pytest

RAG_DIR = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))

_SCRIPT = textwrap.dedent(
    """
    import sys
    try:
        import chromadb
    except Exception as e:  # chromadb が import できない環境
        print("SKIP", type(e).__name__); sys.exit(0)
    sys.path.insert(0, sys.argv[1])
    import vector_store as vs
    from evaluation.search_quality.embedders import hash_embedder
    from evaluation.search_quality.runner import use_chroma_client

    def no_query(*args, **kwargs):
        raise AssertionError("vector query path used")

    vs._vector_candidates = no_query  # HNSW の検索には頼らない
    embed = hash_embedder()
    client = chromadb.EphemeralClient()
    sentence = "第{n}段落: 物流センターでは検品と保管と仕分けを一つの流れとして管理し、繁忙期の段取りを前日までに決める。"
    texts = {}
    with use_chroma_client(client):
        for c in range(30):
            company = f"会社{c:02d}"
            key = vs.build_cache_key("company_research", company, "エンジニア", company_original=company)
            text = "\\n\\n".join(f"{company} " + sentence.format(n=i) for i in range(1, 30))
            texts[key] = text
            # 同じ企業を2回書く（再取得）。書き直しの掃除で chunk の数が変わる
            for count in (len(text), len(text) - 1200):
                part = text[:count]
                chunks = [part[i:i + 400] for i in range(0, len(part), 400)]
                groups = [(part, len(chunks))]
                vs.set_cached_documents(key, chunks, embed(chunks), source="test", groups=groups)
            texts[key] = part
        failed = []
        for key, text in texts.items():
            got = vs.get_cached_documents(key, embed(["検品と保管と仕分け"])[0], n_results=5)
            if got != [text]:
                failed.append(key)
    print("FAILED", len(failed), "of", len(texts))
    sys.exit(1 if failed else 0)
    """
)


def test_scan_search_after_rewrite_returns_full_text_with_real_chroma():
    result = subprocess.run(
        [sys.executable, "-c", _SCRIPT, RAG_DIR],
        capture_output=True, text=True, timeout=300, cwd=RAG_DIR,
        env={**os.environ, "ANONYMIZED_TELEMETRY": "False"},
    )
    if result.stdout.startswith("SKIP"):
        pytest.skip(result.stdout.strip())
    assert result.returncode == 0, result.stdout + result.stderr[-2000:]
