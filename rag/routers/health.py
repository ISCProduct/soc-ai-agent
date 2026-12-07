"""ヘルスチェックエンドポイント。"""
from __future__ import annotations

import asyncio
import hmac
import logging
import os
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from typing import Any, Dict

from fastapi import APIRouter, HTTPException, Request
from fastapi.responses import JSONResponse

from services.settings import INTERNAL_TOKEN_HEADER

from services.model_tiers import es_review_model
from vector_store import ping_chroma

router = APIRouter()
logger = logging.getLogger(__name__)

# OpenAI への到達確認（?deep=1）の結果を覚える秒数と、確認の上限時間（SOCAIAGENT-562）。
# ヘルスチェックは頻繁に呼ばれるので、毎回 OpenAI へ問い合わせない。
_OPENAI_PROBE_TTL_SEC = 60.0
_OPENAI_PROBE_TIMEOUT_SEC = 3.0
_openai_probe: Dict[str, Any] = {"at": 0.0, "result": None}
_openai_probe_lock = threading.Lock()

# /healthz の Chroma 確認の上限時間。コンテナのヘルスチェック（urlopen の timeout=3）より短くする（SOCAIAGENT-701）。
_CHROMA_PING_TIMEOUT_SEC = 2.0
# /healthz の Chroma 確認専用のスレッド。Chroma がハングして確認が戻らなくても、
# 埋まるのはこの2本だけで、ほかの処理のスレッドプールは食い潰さない。
_ping_executor = ThreadPoolExecutor(max_workers=2, thread_name_prefix="healthz-ping")


def _chat_model() -> str:
    """ES添削などチャット系で実際に使うモデル名。

    評価ハーネス(Backend/cmd/aibench)がここから読む。プロンプトが Python 側に
    あるため ES添削は HTTP 経由で評価するしかなく、モデル名をハーネス側で
    推測すると結果に残るモデル名が嘘になる。OpenAI 側のモデル更新で同じ名前でも
    出力が変わるため、どのモデルで測ったかが分からない結果は比較に使えない。
    """
    # ES添削のモデルの決め方（services/model_tiers.es_review_model）と同じものを返す（#1526）
    return es_review_model()


def _probe_openai(api_key: str) -> Dict[str, Any]:
    """OpenAI へ届くかを確かめる（モデル一覧の取得。課金されない）。結果は一定時間覚える。"""
    now = time.monotonic()
    with _openai_probe_lock:
        cached = _openai_probe["result"]
        if cached is not None and now - _openai_probe["at"] < _OPENAI_PROBE_TTL_SEC:
            return cached
    import main as m

    try:
        m.OpenAI(api_key=api_key, timeout=_OPENAI_PROBE_TIMEOUT_SEC, max_retries=0).models.list()
        result: Dict[str, Any] = {"reachable": True}
    except Exception as exc:  # 鍵の誤り・ネットワーク・OpenAI の障害のどれでも「届かない」
        # 例外の本文は鍵の断片を含みうるので、種類だけを返す
        result = {"reachable": False, "detail": type(exc).__name__}
    with _openai_probe_lock:
        _openai_probe["at"] = now
        _openai_probe["result"] = result
    return result


def _openai_status(deep: bool) -> Dict[str, Any]:
    """OpenAI の設定（と deep なら到達性）。鍵の値は返さない（SOCAIAGENT-562）。

    以前は鍵が無くても status=ok を返し、全 LLM 経路が 500 になっていても緑のままだった。
    """
    api_key = (os.getenv("OPENAI_API_KEY") or "").strip()
    status: Dict[str, Any] = {"configured": bool(api_key)}
    if deep and api_key:
        status.update(_probe_openai(api_key))
    return status


def _payload(deep: bool, ok: bool | None = None, detail: str | None = None) -> Dict[str, Any]:
    if ok is None:
        ok, detail = ping_chroma()
    elif detail is None:
        # タイムアウトなど、ping の文字列が無いときの表示。接続先は出さない。
        detail = "ok" if ok else "unavailable"
    openai_status = _openai_status(deep)
    openai_ok = openai_status["configured"] and openai_status.get("reachable", True)
    return {
        "status": "ok" if ok and openai_ok else "degraded",
        # 認証なしで読める。載せるのは ping_chroma が接続先と例外本文を除いた文字列だけ（SOCAIAGENT-772）。
        "vector_store": {"ok": ok, "detail": detail},
        "openai": openai_status,
        "chat_model": _chat_model(),
    }


def _require_internal_token(request: Request) -> None:
    """内部トークンを確かめる（main の内部認証ミドルウェアと同じ判定）。

    /health と /healthz はミドルウェアの免除パスなので、?deep=1 だけここで確かめる。
    鍵が有効か（reachable）を外から誰でも読めないようにするため（SOCAIAGENT-562 のレビュー）。
    """
    expected = os.getenv("RAG_INTERNAL_TOKEN", "").strip()
    provided = request.headers.get(INTERNAL_TOKEN_HEADER, "")
    if not expected or not hmac.compare_digest(provided.encode("utf-8"), expected.encode("utf-8")):
        raise HTTPException(status_code=401, detail="Unauthorized")


@router.get("/health")
def health(request: Request, deep: bool = False) -> dict:
    """状態を返す。OpenAI の鍵が無ければ degraded。

    ?deep=1 で OpenAI への到達も確かめる。こちらは内部トークンが必要（無ければ 401）。
    """
    if deep:
        _require_internal_token(request)
    return _payload(deep)


async def _ping_chroma_with_timeout() -> tuple[bool, str]:
    """Chroma の確認を専用スレッドで行い、上限時間を過ぎたら届かないとみなす。

    ping_chroma は同期の一覧取得なので、イベントループ上で直接呼ぶと
    Chroma がハングしたときにループごと止まり、ほかのリクエストも進まなくなる。
    戻り値の文字列は ping_chroma と同じ（接続先と例外本文を除いたもの）。
    """
    loop = asyncio.get_running_loop()
    try:
        return await asyncio.wait_for(
            loop.run_in_executor(_ping_executor, ping_chroma), _CHROMA_PING_TIMEOUT_SEC
        )
    except asyncio.TimeoutError:
        logger.warning("chroma ping timed out timeout_sec=%s", _CHROMA_PING_TIMEOUT_SEC)
        return False, "unavailable"


# /healthz は ECS ターゲットグループ・ALB・Kubernetes の標準パス
# /health は後方互換のため維持
@router.get("/healthz")
async def healthz() -> dict:
    """ECS / ALB が見るパス。503 にするのはベクトルストアに届かないときと、内部トークンが未設定のとき。

    async にしてイベントループ上で返す。同期の重い処理でスレッドプールが埋まっていても、
    ヘルスチェックが待たされてタスクが入れ替えられないようにする（SOCAIAGENT-701）。
    Chroma の確認だけは同期なので、専用スレッドに逃がして上限時間で打ち切る。

    内部トークンが空だと /health 以外は全部 503 になる（main の内部認証）ので、/healthz も 503 にして
    設定の誤りに気づけるようにする。起動は失敗させない。

    OpenAI の状態は payload に載せるが、503 にはしない。OpenAI の障害でタスクを入れ替えても
    直らず、全タスクが入れ替わり続けるだけになるため。
    """
    ok, detail = await _ping_chroma_with_timeout()
    payload = _payload(deep=False, ok=ok, detail=detail)
    token_configured = bool(os.getenv("RAG_INTERNAL_TOKEN", "").strip())
    payload["internal_auth"] = {"configured": token_configured}
    if not payload["vector_store"]["ok"] or not token_configured:
        return JSONResponse(status_code=503, content=payload)
    return payload
