"""
共通 pytest フィクスチャ（RAG テスト）
"""
import os
import sys
import types
from unittest.mock import MagicMock
import pytest
from fastapi.testclient import TestClient

# rag/ をパスに追加
sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

# テストで必要な環境変数を設定（テスト用ダミーキー）
os.environ.setdefault("OPENAI_API_KEY", "sk-test")
os.environ.setdefault("RAG_INTERNAL_TOKEN", "test-internal-token")
# 起動時の backfill（SOCAIAGENT-659）はスタブの chromadb を叩くので、テストでは流さない
os.environ.setdefault("RAG_BACKFILL_ON_STARTUP", "0")
# TTL は vector_store の import 時に読むので、開発者の環境変数に左右されないよう固定する
os.environ["RAG_SEARCH_CACHE_TTL_SECONDS"] = "86400"

# crewai をスタブ化（requirements.txt から除外済みのため、ローカルで未インストール）
_crewai_mock = types.ModuleType("crewai")
_crewai_mock.Agent = MagicMock()
_crewai_mock.Task = MagicMock()
_crewai_mock.Crew = MagicMock()
_crewai_mock.Process = MagicMock()
sys.modules.setdefault("crewai", _crewai_mock)

# chromadb をスタブ化する。
# chromadb 0.6.x の Settings クラスが pydantic.v1 互換層（Python 3.14 環境）で
# type inference エラーを起こすため、import 前にモックを注入して回避する。
# 実際の DB 接続はテストでは不要で、各テストが get_chroma_client 等を個別にモックする。
_chroma_client_mock = MagicMock()
_chromadb_mock = types.ModuleType("chromadb")
_chromadb_mock.PersistentClient = MagicMock(return_value=_chroma_client_mock)
_chromadb_mock.HttpClient = MagicMock(return_value=_chroma_client_mock)
sys.modules.setdefault("chromadb", _chromadb_mock)
_chromadb_config_mock = types.ModuleType("chromadb.config")
_chromadb_config_mock.Settings = MagicMock()
_chromadb_mock.config = _chromadb_config_mock
sys.modules.setdefault("chromadb.config", _chromadb_config_mock)

# main を遅延インポートして TestClient を提供
import main


@pytest.fixture(autouse=True)
def _clear_chunking_env(monkeypatch):
    """分割と距離の閾値の設定は、開発者の環境変数に左右されないよう消す（SOCAIAGENT-660）。"""
    for name in ("RAG_CHUNK_TOKENS", "RAG_CHUNK_OVERLAP_TOKENS", "RAG_MAX_DISTANCE"):
        monkeypatch.delenv(name, raising=False)


@pytest.fixture
def client():
    """TestClient を返すフィクスチャ（内部認証トークン付き #615）"""
    return TestClient(
        main.app,
        headers={"X-Internal-Token": os.environ["RAG_INTERNAL_TOKEN"]},
    )


@pytest.fixture(autouse=True)
def _reset_vector_store_client():
    """各テスト前にベクトルストアのシングルトンをクリアする。"""
    import vector_store
    from services.cache import clear_hints_result_cache, clear_query_embedding_cache
    vector_store.reset_chroma_client_for_tests()
    # クエリの埋め込みのキャッシュも、テストの間で持ち越さない（SOCAIAGENT-556）
    clear_query_embedding_cache()
    # 面接ヒントの結果のキャッシュも同じ（SOCAIAGENT-1030）
    clear_hints_result_cache()
    yield
    vector_store.reset_chroma_client_for_tests()
    clear_query_embedding_cache()
    clear_hints_result_cache()
