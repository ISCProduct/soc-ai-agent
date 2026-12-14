"""LangChain ランタイム（埋め込みの入口）。

埋め込み実装を LangChain（OpenAIEmbeddings）経由にするための薄いファサード。
再試行は外側（embed_texts の EMBED_MAX_RETRIES）に集約し、LangChain 側は max_retries=0。

チャット（research / 要約 / ES 添削など）は OpenAI の SDK（client.chat.completions）を直接使う。
以前ここにあった get_chat_model（LangChain の ChatOpenAI）は本線から一度も呼ばれず、テストだけが
使っていたので消した（SOCAIAGENT-566、#455 の未使用 AI アダプタの整理）。LangChain のチャットに
寄せるときは、使う経路と一緒に足すこと。
"""
from __future__ import annotations

import hashlib
import os
from functools import lru_cache

from langchain_openai import OpenAIEmbeddings

# 外側リトライと二重にしない。タイムアウトはハング防止用。
_DEFAULT_REQUEST_TIMEOUT_SEC = float(os.getenv("RAG_OPENAI_TIMEOUT_SEC", "60"))
_last_embeddings_key_fp: str | None = None
_LOCAL_API_KEY = "local"


def embedding_model_name() -> str:
    return os.getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small")


def _api_key_fingerprint(api_key: str) -> str:
    return hashlib.sha256(api_key.encode("utf-8")).hexdigest()


def _embedding_config() -> tuple[str, str, str | None, str]:
    """埋め込み先と認証情報を解決する。local には実キーを渡さない。"""
    provider = os.getenv("RAG_EMBEDDING_PROVIDER", "openai").strip().lower()
    base_url = os.getenv("RAG_EMBEDDING_BASE_URL", "").strip()
    if provider == "local":
        if not base_url:
            raise ValueError("RAG_EMBEDDING_BASE_URL is required when RAG_EMBEDDING_PROVIDER=local")
        return provider, _LOCAL_API_KEY, base_url, embedding_model_name()
    if provider != "openai":
        raise ValueError("RAG_EMBEDDING_PROVIDER must be 'openai' or 'local'")
    if base_url:
        raise ValueError("RAG_EMBEDDING_BASE_URL requires RAG_EMBEDDING_PROVIDER=local")
    api_key = os.getenv("OPENAI_API_KEY")
    if not api_key:
        raise ValueError("OPENAI_API_KEY is required")
    return provider, api_key, None, embedding_model_name()


@lru_cache(maxsize=8)
def _get_embeddings_cached(provider: str, model: str, base_url: str | None, api_key_fp: str) -> OpenAIEmbeddings:
    # キーの指紋だけをキャッシュキーに使い、実キーは環境変数から読む。
    api_key = _LOCAL_API_KEY if provider == "local" else os.getenv("OPENAI_API_KEY")
    if not api_key:
        raise ValueError("OPENAI_API_KEY is required")
    kwargs = {
        "model": model,
        "api_key": api_key,
        "max_retries": 0,
        "request_timeout": _DEFAULT_REQUEST_TIMEOUT_SEC,
    }
    if base_url:
        kwargs["base_url"] = base_url
    if provider == "local":
        # Ollama OpenAI互換APIはトークンID配列を受け付けず、文字列入力を必要とする。
        kwargs["check_embedding_ctx_length"] = False
    return OpenAIEmbeddings(**kwargs)


def get_embeddings(model: str | None = None) -> OpenAIEmbeddings:
    """OpenAI Embeddings（LangChain）。API キーは環境変数 OPENAI_API_KEY。

    キャッシュキーには API キーの指紋だけを使い、ローテーション時は旧インスタンスを破棄する。
    """
    global _last_embeddings_key_fp
    provider, api_key, base_url, configured_model = _embedding_config()
    fp = _api_key_fingerprint(api_key)
    fp = hashlib.sha256(f"{fp}:{base_url or ''}".encode("utf-8")).hexdigest()
    if _last_embeddings_key_fp is not None and _last_embeddings_key_fp != fp:
        _get_embeddings_cached.cache_clear()
    _last_embeddings_key_fp = fp
    return _get_embeddings_cached(provider, model or configured_model, base_url, fp)


def embedding_cache_fingerprint() -> str:
    """埋め込み先を含むキャッシュ識別子。接続先変更後に旧ベクトルを再利用しない。"""
    provider = os.getenv("RAG_EMBEDDING_PROVIDER", "openai").strip().lower()
    model = embedding_model_name()
    base_url = os.getenv("RAG_EMBEDDING_BASE_URL", "").strip()
    api_key = os.getenv("OPENAI_API_KEY", "")
    key_fp = "local" if provider == "local" else _api_key_fingerprint(api_key)
    raw = f"{provider}:{model}:{base_url}:{key_fp}"
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()
