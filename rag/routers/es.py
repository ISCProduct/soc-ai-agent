"""ES添削エンドポイント。"""
from __future__ import annotations

import json
import logging
import queue
import threading
from concurrent.futures import ThreadPoolExecutor
from typing import Dict, Generator, List, Optional

from fastapi import APIRouter, HTTPException
from fastapi.responses import StreamingResponse

from models import ESReviewModelUsage, ESReviewRequest, ESReviewResponse, ESReviewUsage
from services import usage_meter
from services.sanitize import _sanitize_company_name_for_query
from vector_store import build_cache_key

logger = logging.getLogger("main")

ES_REVIEW_STREAM_ERROR_MESSAGE = "ES添削に失敗しました。時間をおいてもう一度お試しください。"
ES_REVIEW_IMPROVE_ERROR_MESSAGE = (
    "改善文の作成に失敗しました。評価結果はそのままご利用いただけます。"
    "時間をおいて再度お試しください。"
)

# 処理中に送る SSE コメント行の間隔。Backend の無通信切断（既定60秒）より十分短くする
ES_REVIEW_KEEPALIVE_SEC = 15.0
_SSE_KEEPALIVE = ": keepalive\n\n"

router = APIRouter()


def _with_keepalive(events: Generator[str, None, None]) -> Generator[str, None, None]:
    """events を別スレッドで進め、ES_REVIEW_KEEPALIVE_SEC 何も出ない間はコメント行を挟む。

    評価・改善文の生成は同期で長いと60秒近くかかり、その間 SSE が無通信になる。
    コメント行はクライアントの SSE 解析では無視される。
    """
    q: queue.Queue[Optional[str]] = queue.Queue()

    def pump() -> None:
        try:
            for item in events:
                q.put(item)
        finally:
            q.put(None)

    # ponytail: 利用者が切断してもスレッドは処理を最後まで進める（各 AI 呼び出しの期限で止まる）
    threading.Thread(target=usage_meter.bind(pump), daemon=True).start()
    while True:
        try:
            item = q.get(timeout=ES_REVIEW_KEEPALIVE_SEC)
        except queue.Empty:
            yield _SSE_KEEPALIVE
            continue
        if item is None:
            return
        yield item


# 観点ごとの Web Search の職種（パイプラインの job_title）と、キャッシュキーの役割。
# 一般は今までのキー（役割なし）。エンジニア向けは別のキーにし、技術スタックの有無で
# キャッシュの中身が来た順に変わらないようにする（スタック無しの要約が先に入ると、後から来た
# エンジニア向けの ES も TTL の間は一般だけになる、という食い違いを防ぐ）。
_ES_VIEWS = {
    "general": ("", "general"),
    "engineer": ("エンジニア", "engineer"),
}


def _es_web_search(m, company_name: str, views: List[str]) -> Dict[str, Optional[str]]:
    """ES 添削の企業情報を、観点ごとに Web Search で取る（SOCAIAGENT-553）。

    以前は「一般」と「エンジニア」の2本を、職種に関係なく毎回走らせていた。1企業の初回で
    Web Search が倍になり、エンジニア以外の ES でもエンジニア向けの検索を払っていた。
    ここでは呼び出し側が決めた観点（キャッシュに無いものだけ）を走らせる。

    2本のときは #2440 と同じく、スレッドごとに _run_async（独立したイベントループ）で並列にする。
    片方が例外なら例外を投げ、呼び出し側が企業情報なしで続ける（#2440 と同じ扱い）。
    """
    if len(views) == 1:
        job, _ = _ES_VIEWS[views[0]]
        return {views[0]: m._run_async(m._run_web_search_pipeline, company_name, job)}
    with ThreadPoolExecutor(max_workers=len(views)) as pool:
        futures = {
            # 使用量を集める文脈を引き継ぐ（SOCAIAGENT-555）
            v: pool.submit(usage_meter.bind(m._run_async, m._run_web_search_pipeline, company_name, _ES_VIEWS[v][0]))
            for v in views
        }
        return {v: f.result() for v, f in futures.items()}


@router.post("/es/review", response_model=ESReviewResponse)
def es_review(request: ESReviewRequest) -> ESReviewResponse:
    # 企業情報の Web Search・要約の使用量も、添削の使用量（usage）に足して返す（SOCAIAGENT-555）
    with usage_meter.metering() as meter:
        response = _es_review(request)
    return _with_research_usage(response, meter)


@router.post("/es/review/stream")
def es_review_stream(request: ESReviewRequest) -> StreamingResponse:
    """評価完了後に改善文を待たず evaluation を流し、最後に complete を送る（SOCAIAGENT-1041）。"""

    def generate() -> Generator[str, None, None]:
        import main as m

        sent_eval = False
        with usage_meter.metering() as meter:
            try:
                ctx = _es_review_context(request)
                gen = m._iter_es_review(
                    es_text=request.es_text,
                    question_type=request.question_type,
                    company_name=ctx.safe_company_name,
                    context_docs=ctx.context_docs,
                    company_context_source=ctx.context_source,
                    tech_stack=request.tech_stack,
                    char_limit=request.char_limit,
                    char_limit_mode=request.char_limit_mode,
                    include_feedback_items=request.include_feedback_items,
                    stream_evaluation=True,
                )
                while True:
                    phase, partial = next(gen)
                    if phase != "evaluation":
                        continue
                    sent_eval = True
                    payload = partial.model_dump(mode="json")
                    payload.pop("usage", None)
                    yield "data: {}\n\n".format(
                        json.dumps({"type": "evaluation", "result": payload}, ensure_ascii=False)
                    )
            except StopIteration as stop:
                final = _with_research_usage(stop.value, meter)
                result = final.model_dump(mode="json")
                usage = result.pop("usage", None)
                complete: Dict[str, object] = {"type": "complete", "result": result}
                if usage is not None:
                    # Backend が記録する。利用者へは転送しない（complete は Backend で止まる）
                    complete["usage"] = usage
                yield "data: {}\n\n".format(json.dumps(complete, ensure_ascii=False))
            except HTTPException:
                if sent_eval:
                    yield "data: {}\n\n".format(
                        json.dumps(
                            {"type": "improve_error", "message": ES_REVIEW_IMPROVE_ERROR_MESSAGE},
                            ensure_ascii=False,
                        )
                    )
                else:
                    yield "data: {}\n\n".format(
                        json.dumps(
                            {"type": "error", "message": ES_REVIEW_STREAM_ERROR_MESSAGE},
                            ensure_ascii=False,
                        )
                    )
            except Exception as exc:
                logger.error("es review stream failed error=%s", type(exc).__name__)
                if sent_eval:
                    yield "data: {}\n\n".format(
                        json.dumps(
                            {"type": "improve_error", "message": ES_REVIEW_IMPROVE_ERROR_MESSAGE},
                            ensure_ascii=False,
                        )
                    )
                else:
                    yield "data: {}\n\n".format(
                        json.dumps(
                            {"type": "error", "message": ES_REVIEW_STREAM_ERROR_MESSAGE},
                            ensure_ascii=False,
                        )
                    )

    return StreamingResponse(_with_keepalive(generate()), media_type="text/event-stream")


def _with_research_usage(response: ESReviewResponse, meter: usage_meter.UsageMeter) -> ESReviewResponse:
    """添削の usage に、企業情報の取得で使った分のモデルごとの内訳と合計を足す。"""
    extra = usage_meter.usage_payload(meter)
    if not extra:
        return response
    if response.usage is None:
        response.usage = ESReviewUsage(**extra)
        return response
    response.usage.prompt_tokens += extra["prompt_tokens"]
    response.usage.completion_tokens += extra["completion_tokens"]
    response.usage.calls += extra["calls"]
    response.usage.web_search_calls += extra["web_search_calls"]
    # 同じモデルは1行にまとめる（添削と企業情報の取得が同じモデルだと、記録の行が重複するため）
    by_model = {row.model: row for row in response.usage.by_model}
    for row in extra["by_model"]:
        if row["model"] in by_model:
            merged = by_model[row["model"]]
            merged.prompt_tokens += row["prompt_tokens"]
            merged.completion_tokens += row["completion_tokens"]
            merged.calls += row["calls"]
            merged.web_search_calls += row["web_search_calls"]
        else:
            by_model[row["model"]] = ESReviewModelUsage(**row)
    response.usage.by_model = list(by_model.values())
    return response


class _ESReviewContext:
    __slots__ = ("context_docs", "safe_company_name", "context_source")

    def __init__(self, context_docs: List[str], safe_company_name: str, context_source: str) -> None:
        self.context_docs = context_docs
        self.safe_company_name = safe_company_name
        self.context_source = context_source


def _es_review_context(request: ESReviewRequest) -> _ESReviewContext:
    import main as m

    context_docs: List[str] = []
    safe_company_name = ""
    # #1524: 企業コンテキストの取得元をレスポンスへ返す（0件なら "none"）
    context_source = "none"
    if request.company_name.strip():
        safe_company_name = _sanitize_company_name_for_query(request.company_name)
        # #938: キャッシュキーはサニタイズ前の企業名のハッシュで衝突回避する
        cache_key = build_cache_key(
            "es_review", safe_company_name, company_original=request.company_name
        )
        if request.company_context:
            context_docs = [request.company_context]
            context_source = "company_brief"
            # es route は同期のまま。非同期化した cache 関数は _run_async で橋渡しする（SOCAIAGENT-1039）
            m._run_async(
                m.set_cached_context, cache_key, context_docs, "company_brief", "es_review"
            )
        else:
            # 一般の観点は常に、エンジニア向けは技術スタックがあるときだけ（観点ごとに別のキャッシュ）
            views = ["general"] + (["engineer"] if request.tech_stack.strip() else [])
            keys = {
                v: build_cache_key("es_review", safe_company_name, _ES_VIEWS[v][1], company_original=request.company_name)
                for v in views
            }
            query = f"{safe_company_name} 求める人物像 採用 価値観"
            parts: Dict[str, List[str]] = {}
            for v in views:
                # 両方の観点とも、キーが無いときに同じ企業の別の役割の文書で代用しない。一般の観点が
                # エンジニア向けの要約を拾うと、スタック無しの ES がそれを一般の企業情報として使うため。
                # 無ければ Web Search に進む
                docs = m._run_async(m.get_cached_context, keys[v], query, False)
                if docs:
                    parts[v] = docs
            missing = [v for v in views if v not in parts]
            searched = False
            if missing and m.ALLOW_WEB_SEARCH_FALLBACK:
                logger.info("es review web search start company=%s views=%s", safe_company_name, missing)
                try:
                    summaries = _es_web_search(m, safe_company_name, missing)
                    for v, summary in summaries.items():
                        if summary:
                            parts[v] = [summary]
                            m._run_async(m.set_cached_context, keys[v], [summary], "web_search", "es_review")
                    searched = any(summaries.get(v) for v in missing)
                except Exception as exc:
                    logger.warning("es review web search failed company=%s error=%s", safe_company_name, exc)
            elif missing:
                logger.info(
                    "es review cache miss; web_search skipped company=%s views=%s",
                    safe_company_name, missing,
                )
            combined = "\n\n".join("\n\n".join(parts[v]) for v in views if v in parts)
            if combined:
                # 先頭2000文字に制限してコンテキストに注入（プロンプト長を考慮）
                context_docs = [combined[:2000]]
                context_source = "web_search" if searched else "cache"

    return _ESReviewContext(context_docs, safe_company_name, context_source)


def _es_review(request: ESReviewRequest) -> ESReviewResponse:
    import main as m

    ctx = _es_review_context(request)
    return m._run_es_review(
        es_text=request.es_text,
        question_type=request.question_type,
        company_name=ctx.safe_company_name,
        context_docs=ctx.context_docs,
        company_context_source=ctx.context_source,
        tech_stack=request.tech_stack,
        char_limit=request.char_limit,
        char_limit_mode=request.char_limit_mode,
        include_feedback_items=request.include_feedback_items,
    )
