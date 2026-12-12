"""LangChain 導入のスモークテスト。"""
from __future__ import annotations

from unittest.mock import MagicMock, patch

import pytest


@pytest.fixture(autouse=True)
def _clear_embeddings_cache():
    from services import langchain_runtime as runtime

    runtime._get_embeddings_cached.cache_clear()
    runtime._last_embeddings_key_fp = None
    yield
    runtime._get_embeddings_cached.cache_clear()
    runtime._last_embeddings_key_fp = None


def test_langchain_packages_importable():
    import langchain
    import langchain_core
    import langchain_openai
    from langchain_core.documents import Document

    assert langchain.__name__ == "langchain"
    assert langchain_core.__name__ == "langchain_core"
    assert langchain_openai.__name__ == "langchain_openai"
    assert Document(page_content="x").page_content == "x"


def test_langchain_runtime_get_embeddings_requires_api_key():
    from services import langchain_runtime as runtime

    env = {k: v for k, v in __import__("os").environ.items() if k != "OPENAI_API_KEY"}
    with patch.dict("os.environ", env, clear=True):
        with pytest.raises(ValueError, match="OPENAI_API_KEY"):
            runtime.get_embeddings()


def test_langchain_runtime_local_provider_uses_base_url_without_openai_key(monkeypatch):
    from services import langchain_runtime as runtime

    monkeypatch.setenv("RAG_EMBEDDING_PROVIDER", "local")
    monkeypatch.setenv("RAG_EMBEDDING_BASE_URL", "http://ollama:11434/v1")
    monkeypatch.setenv("OPENAI_EMBEDDING_MODEL", "nomic-embed-text")
    monkeypatch.delenv("OPENAI_API_KEY", raising=False)
    with patch("services.langchain_runtime.OpenAIEmbeddings") as mock_cls:
        mock_cls.return_value = MagicMock(name="embeddings")
        runtime.get_embeddings()
        kwargs = mock_cls.call_args.kwargs
    assert kwargs["model"] == "nomic-embed-text"
    assert kwargs["base_url"] == "http://ollama:11434/v1"
    assert kwargs["api_key"] == "local"
    assert kwargs["check_embedding_ctx_length"] is False


def test_langchain_runtime_local_provider_requires_base_url(monkeypatch):
    from services import langchain_runtime as runtime

    monkeypatch.setenv("RAG_EMBEDDING_PROVIDER", "local")
    monkeypatch.delenv("RAG_EMBEDDING_BASE_URL", raising=False)
    monkeypatch.setenv("OPENAI_API_KEY", "sk-real")
    with pytest.raises(ValueError, match="RAG_EMBEDDING_BASE_URL"):
        runtime.get_embeddings()


def test_langchain_runtime_rejects_unknown_provider(monkeypatch):
    from services import langchain_runtime as runtime

    monkeypatch.setenv("RAG_EMBEDDING_PROVIDER", "unsupported")
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    with pytest.raises(ValueError, match="RAG_EMBEDDING_PROVIDER must be"):
        runtime.get_embeddings()


def test_openai_provider_rejects_custom_url_to_avoid_sending_real_key(monkeypatch):
    from services import langchain_runtime as runtime

    monkeypatch.setenv("RAG_EMBEDDING_PROVIDER", "openai")
    monkeypatch.setenv("RAG_EMBEDDING_BASE_URL", "http://ollama:11434/v1")
    monkeypatch.setenv("OPENAI_API_KEY", "sk-real")
    with pytest.raises(ValueError, match="requires RAG_EMBEDDING_PROVIDER=local"):
        runtime.get_embeddings()


def test_langchain_runtime_openai_provider_keeps_default(monkeypatch):
    from services import langchain_runtime as runtime

    monkeypatch.delenv("RAG_EMBEDDING_PROVIDER", raising=False)
    monkeypatch.delenv("RAG_EMBEDDING_BASE_URL", raising=False)
    monkeypatch.delenv("OPENAI_EMBEDDING_MODEL", raising=False)  # 開発環境のモデル設定に左右されないように
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    with patch("services.langchain_runtime.OpenAIEmbeddings") as mock_cls:
        mock_cls.return_value = MagicMock(name="embeddings")
        runtime.get_embeddings()
        kwargs = mock_cls.call_args.kwargs
    assert kwargs["model"] == "text-embedding-3-small"
    assert kwargs["api_key"] == "sk-test"
    assert "base_url" not in kwargs


def test_langchain_runtime_get_embeddings_cached(monkeypatch):
    from services import langchain_runtime as runtime

    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    with patch("services.langchain_runtime.OpenAIEmbeddings") as mock_cls:
        mock_cls.return_value = MagicMock(name="embeddings")
        a = runtime.get_embeddings("text-embedding-3-small")
        b = runtime.get_embeddings("text-embedding-3-small")
        assert a is b
        assert mock_cls.call_count == 1
        kwargs = mock_cls.call_args.kwargs
        assert kwargs["max_retries"] == 0
        assert kwargs["request_timeout"] == runtime._DEFAULT_REQUEST_TIMEOUT_SEC


def test_langchain_runtime_get_embeddings_busts_cache_on_api_key_rotation(monkeypatch):
    """APIキーがローテーションされた場合、同じ model 引数でも新しいキーで再生成されること（#944）。"""
    from services import langchain_runtime as runtime

    with patch("services.langchain_runtime.OpenAIEmbeddings") as mock_cls:
        mock_cls.side_effect = lambda **kwargs: MagicMock(name="embeddings", **{"openai_api_key": kwargs["api_key"]})

        monkeypatch.setenv("OPENAI_API_KEY", "sk-old")
        a = runtime.get_embeddings("text-embedding-3-small")
        a_again = runtime.get_embeddings("text-embedding-3-small")
        assert a is a_again  # 同一キーなら同一インスタンスを再利用

        monkeypatch.setenv("OPENAI_API_KEY", "sk-new")
        b = runtime.get_embeddings("text-embedding-3-small")

        assert a is not b  # ローテーション後は別インスタンス
        assert mock_cls.call_args.kwargs["api_key"] == "sk-new"
        assert b.openai_api_key == "sk-new"
