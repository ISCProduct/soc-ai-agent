"""通常モデル Web Search スモークのレスポンス判定。"""

from types import SimpleNamespace

from scripts.smoke_web_search import inspect_response, validate_response


def test_inspect_response_collects_search_answer_and_citations():
    response = SimpleNamespace(
        output_text="回答本文",
        output=[
            SimpleNamespace(type="web_search_call", action=SimpleNamespace(type="search")),
            SimpleNamespace(
                type="message",
                content=[
                    SimpleNamespace(
                        type="output_text",
                        annotations=[
                            SimpleNamespace(
                                type="url_citation",
                                url="https://example.com/source",
                                title="公式情報",
                            )
                        ],
                    )
                ],
            ),
        ],
    )

    result = inspect_response(response)

    assert result.answer == "回答本文"
    assert result.search_calls == 1
    assert result.citations == [("公式情報", "https://example.com/source")]


def test_inspect_response_handles_missing_search_and_citations():
    response = SimpleNamespace(output_text="回答のみ", output=[])

    result = inspect_response(response)

    assert result.answer == "回答のみ"
    assert result.search_calls == 0
    assert result.citations == []
    assert validate_response(result) == "web_search の検索イベントを確認できませんでした。"


def test_validate_response_requires_answer_search_and_citation():
    result = inspect_response(
        SimpleNamespace(
            output_text="検索結果に基づく回答",
            output=[
                SimpleNamespace(type="web_search_call", action=SimpleNamespace(type="search")),
            ],
        )
    )

    assert validate_response(result) == "引用URLを確認できませんでした。"


def test_validate_response_rejects_empty_answer():
    result = inspect_response(SimpleNamespace(output_text="", output=[]))

    assert validate_response(result) == "回答本文がありません。"
