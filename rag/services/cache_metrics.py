"""企業コンテキスト取得経路のヒット率計測（SOCAIAGENT-1038）。

cache_hit / cache_miss / web_search_started を構造化ログとインメモリカウンタで記録する。
狙いは「Web Search を踏まない割合」を数値で比較できるようにすること。

- ログ: `rag.company_context event=... company=...` の固定フォーマット。grep で率を出せる。
  company は **サニタイズ済みの企業名のみ** を渡すこと（呼び出し側で _sanitize_company_name_for_query 済み）。
- カウンタ: プロセス内の累計。snapshot() で率を読める。

ponytail: カウンタはプロセスローカルなので、ECS で複数タスクが動くと値はタスクごとに分かれる。
タスク横断で率を出すときは構造化ログを集計する（snapshot のエンドポイントは1タスク分の目安）。
"""
from __future__ import annotations

import logging
import threading
from collections import Counter
from typing import Dict

logger = logging.getLogger("main")

CACHE_HIT = "cache_hit"
CACHE_MISS = "cache_miss"
WEB_SEARCH_STARTED = "web_search_started"

_VALID_EVENTS = frozenset({CACHE_HIT, CACHE_MISS, WEB_SEARCH_STARTED})

_counts: "Counter[str]" = Counter()
_lock = threading.Lock()


def record(event: str, company: str, *, doc_type: str = "") -> None:
    """取得経路のイベントを1件記録する。company はサニタイズ済み企業名のみ渡すこと。"""
    if event not in _VALID_EVENTS:
        logger.warning("cache_metrics: 未知のイベントを無視 event=%s", event)
        return
    with _lock:
        _counts[event] += 1
    logger.info("rag.company_context event=%s company=%s doc_type=%s", event, company, doc_type)


def snapshot() -> Dict[str, float]:
    """各イベントの累計件数と、Chroma ヒット率・Web Search 実行率を返す（計測用）。

    分母 lookups は cache_hit + cache_miss（取得を試みた回数）。brief 経路は取得を伴わないので数えない。
    """
    with _lock:
        hit = _counts[CACHE_HIT]
        miss = _counts[CACHE_MISS]
        web = _counts[WEB_SEARCH_STARTED]
    lookups = hit + miss
    return {
        CACHE_HIT: hit,
        CACHE_MISS: miss,
        WEB_SEARCH_STARTED: web,
        "lookups": lookups,
        "hit_rate": round(hit / lookups, 4) if lookups else 0.0,
        "web_search_rate": round(web / lookups, 4) if lookups else 0.0,
    }


def reset() -> None:
    """テスト用。カウンタを初期化する。"""
    with _lock:
        _counts.clear()
