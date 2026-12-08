"""要約失敗時に生テキストを返さないこと（SOCAIAGENT-759）。"""


def test_summarize_for_hiring_returns_empty_on_failure(monkeypatch):
    import main
    from services.research import _summarize_for_hiring

    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")

    class Boom:
        def __init__(self, **kwargs):
            self.chat = type("Chat", (), {"completions": self})()

        def create(self, **kwargs):
            raise RuntimeError("upstream down")

    monkeypatch.setattr(main, "OpenAI", Boom)
    assert _summarize_for_hiring("A社", "エンジニア", ["検索結果の生テキスト"]) == ""


def test_summarize_for_hiring_returns_empty_without_api_key(monkeypatch):
    from services.research import _summarize_for_hiring

    monkeypatch.delenv("OPENAI_API_KEY", raising=False)
    assert _summarize_for_hiring("A社", "エンジニア", ["検索結果の生テキスト"]) == ""


def test_hints_summary_returns_empty_on_failure(monkeypatch):
    import asyncio
    from concurrent.futures import ThreadPoolExecutor

    import main
    from services.hints import _hints_web_search_steps

    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    monkeypatch.setattr(main, "_web_search_openai", lambda q: "検索結果")

    class Boom:
        def __init__(self, **kwargs):
            self.chat = type("Chat", (), {"completions": self})()

        def create(self, **kwargs):
            raise RuntimeError("upstream down")

    monkeypatch.setattr(main, "OpenAI", Boom)

    with ThreadPoolExecutor(max_workers=2) as executor:
        out = asyncio.run(_hints_web_search_steps("A社", "一般職", ["q1"], executor, None))
    assert out == ""
