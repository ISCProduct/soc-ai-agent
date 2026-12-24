"""SOCAIAGENT-1039: embed_texts / cache の非同期化に合わせたテスト用ヘルパー。"""
from __future__ import annotations

import asyncio
from typing import Any, Awaitable, Callable, List, TypeVar
from unittest.mock import AsyncMock

from services import cache as cache_module

T = TypeVar("T")

_CACHE_RUN_ASYNC_NAMES = frozenset({"get_cached_context", "set_cached_context"})


def make_run_async_stub(
    *,
    default_return: Any = None,
    default_callable: Callable[..., Any] | None = None,
) -> Callable[..., Any]:
    """同期ルートの _run_async 差し替え。cache だけ本物に通し、それ以外はスタブ返却。"""
    from services.async_utils import _run_async as real_run_async

    def _is_cache_fn(fn: Callable[..., Any]) -> bool:
        import main as main_module

        return (
            fn is main_module.get_cached_context
            or fn is main_module.set_cached_context
            or getattr(fn, "__name__", "") in _CACHE_RUN_ASYNC_NAMES
        )

    def _run_async(fn: Callable[..., Any], /, *args: Any, **kwargs: Any) -> Any:
        if _is_cache_fn(fn):
            return real_run_async(fn, *args, **kwargs)
        if default_callable is not None:
            return default_callable(fn, *args, **kwargs)
        return default_return

    return _run_async


def run_cache_get(*args: Any, **kwargs: Any) -> List[str]:
    return asyncio.run(cache_module.get_cached_context(*args, **kwargs))


def run_cache_set(*args: Any, **kwargs: Any) -> None:
    asyncio.run(cache_module.set_cached_context(*args, **kwargs))


def async_fn_from_sync(fn: Callable[..., T], /) -> Callable[..., Awaitable[T]]:
    """同期スタブを await 可能にする（monkeypatch 用）。"""

    async def _wrapped(*args: Any, **kwargs: Any) -> T:
        return fn(*args, **kwargs)

    return _wrapped


def embed_from_sync(fn: Callable[[List[str]], List[List[float]]], /) -> AsyncMock:
    async def _embed(texts: List[str]) -> List[List[float]]:
        return fn(texts)

    return AsyncMock(side_effect=_embed)


def constant_embed(per_text: float = 0.1) -> AsyncMock:
    async def _embed(texts: List[str]) -> List[List[float]]:
        return [[per_text] for _ in texts]

    return AsyncMock(side_effect=_embed)