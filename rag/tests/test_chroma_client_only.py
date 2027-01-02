"""本番はクライアント専用の chromadb-client。CHROMA_HOST が無いときは分かるエラーにする（SOCAIAGENT-1105）。"""
import pytest

import vector_store


def test_thin_client_without_host_fails_clearly(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(vector_store, "CHROMA_HOST", "")
    monkeypatch.setattr(vector_store.chromadb, "is_thin_client", True, raising=False)
    with pytest.raises(RuntimeError, match="CHROMA_HOST"):
        vector_store.get_chroma_client()


def test_thin_client_with_host_is_accepted(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(vector_store, "CHROMA_HOST", "chroma")
    monkeypatch.setattr(vector_store.chromadb, "is_thin_client", True, raising=False)
    vector_store.require_backend()
