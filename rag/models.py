"""RAG API の Pydantic リクエスト/レスポンスモデル。"""
from __future__ import annotations

import logging
from typing import List, Literal, Optional

from pydantic import BaseModel, Field, field_validator

logger = logging.getLogger(__name__)

# 企業コンテキスト（Backend 共有 brief）の受け入れ上限。
# プロンプト側でさらに短く切られる参考情報なので、422 でリクエストを落とさず
# 切り詰める（DoS・入力トークンのコスト上限 / #1591）。
COMPANY_CONTEXT_MAX_LENGTH = 20000
# 質問種別は FE 側は固定の選択肢だが、自由記述で送れてしまうので上限を付ける(#1591)。
QUESTION_TYPE_MAX_LENGTH = 100
# 職種名。FE の選択肢は最長でも数十字で、これを超える値は入力ミスか攻撃(#1591)
POSITION_MAX_LENGTH = 100
# context_type の上限。Backend が送るのは jobs / persona だけで、最長でも十数字（SOCAIAGENT-773）
CONTEXT_TYPE_MAX_LENGTH = 32
# 文書の種類として残す値。これ以外（空白だけ・未知の短い文字列）は general に揃える。
# 未知の値をそのまま残すと、同じ企業の別文書が増える（SOCAIAGENT-740）。
_KNOWN_CONTEXT_TYPES = frozenset({"jobs", "persona", "general", "brief", "job_fetch"})
# 企業名。プロンプト・キャッシュキー・ログに入るので上限を置く（SOCAIAGENT-701）
COMPANY_NAME_MAX_LENGTH = 200
# 技術スタック（ESリライト経路の任意入力）の上限（SOCAIAGENT-701）
TECH_STACK_MAX_LENGTH = 2000


def _normalize_company_context(value: str, field_name: str) -> str:
    normalized = (value or "").strip()
    if len(normalized) > COMPANY_CONTEXT_MAX_LENGTH:
        logger.info(
            "company context truncated field=%s original_chars=%d max_chars=%d",
            field_name,
            len(normalized),
            COMPANY_CONTEXT_MAX_LENGTH,
        )
        return normalized[:COMPANY_CONTEXT_MAX_LENGTH]
    return normalized


def _normalize_context_type(value: str) -> str:
    """空白だけ・未知の値は general。既知の値は小文字に揃えて残す。"""
    cleaned = (value or "").strip().lower()
    if cleaned in _KNOWN_CONTEXT_TYPES:
        return cleaned
    return "general"


def _require_text(value: str, field_name: str) -> str:
    """前後の空白を除き、空なら ValueError（FastAPI が 422 にする）。

    min_length=1 は空白も1字に数えるので、空白だけの本文がここで抜ける（SOCAIAGENT-773）。
    """
    stripped = value.strip()
    if not stripped:
        raise ValueError(f"{field_name} must not be blank")
    return stripped


class ReviewRequest(BaseModel):
    resume_text: str = Field(min_length=1, max_length=10000)
    company_name: str = Field(min_length=1, max_length=COMPANY_NAME_MAX_LENGTH)
    job_title: str = Field(default="", max_length=POSITION_MAX_LENGTH)
    # Backend 共有キャッシュの brief（Search なし）。あればキャッシュ/Searchより優先
    company_context: str = Field(default="")
    # Backend がチャット診断スコアから組み立てた候補者プロファイル（企業キャッシュには混ぜない）
    candidate_context: str = Field(default="", max_length=2000)

    @field_validator("job_title")
    @classmethod
    def normalize_job_title(cls, v: str) -> str:
        return v.strip()

    @field_validator("resume_text")
    @classmethod
    def require_resume_text(cls, v: str) -> str:
        return _require_text(v, "resume_text")

    @field_validator("company_context")
    @classmethod
    def normalize_company_context(cls, v: str) -> str:
        return _normalize_company_context(v, "review")

    @field_validator("candidate_context")
    @classmethod
    def normalize_candidate_context(cls, v: str) -> str:
        return (v or "").strip()


class ReviewResponse(BaseModel):
    report: str
    # RAG が使った OpenAI の使用量（企業情報の Web Search・要約・レポートの生成。SOCAIAGENT-555）。
    # 形は ESReviewUsage と同じ。Backend が api_call_logs へ記録する。公開 API へは出さない
    usage: Optional["ESReviewUsage"] = None


class CompanyHintsRequest(BaseModel):
    company_name: str = Field(min_length=1, max_length=COMPANY_NAME_MAX_LENGTH)
    # 職種はプロンプトとキャッシュキーの両方に入るので上限を置く(#1591)
    position: str = Field(default="", max_length=POSITION_MAX_LENGTH)
    company_context: str = Field(default="")

    @field_validator("position")
    @classmethod
    def normalize_position(cls, v: str) -> str:
        # 空白だけの職種は空欄と同じ扱いにする（SOCAIAGENT-773）。ルーターは falsy なら「一般職」にする
        return v.strip()

    @field_validator("company_context")
    @classmethod
    def normalize_hints_company_context(cls, v: str) -> str:
        return _normalize_company_context(v, "hints")


class CompanyHintsResponse(BaseModel):
    style_tags: List[str]
    top_questions: List[str]
    cached: bool = False
    # AI の使用量（ヒント作成の構造化・Web Search。SOCAIAGENT-1082）。形は ESReviewUsage と同じ。
    # Backend が api_call_logs へ記録する。覚えた結果を返すとき（AI を呼ばない）は付けない。公開 API へは出さない
    usage: Optional["ESReviewUsage"] = None


# ES本文の入力上限(#1564)。
# 改善文は入力の最大130%＋STAR分解(400字)を1回の出力で生成するため、
# (6000 * 1.3 + 400) * 0.85 + 120 = 7090 トークン < _MAX_OUTPUT_TOKENS(8192) に収まる。
# 旧値の10,000字は 7,300字を超えた時点で必ず出力上限に達し 422 になっていた
# （「入力は通るが必ず失敗する」帯）。上限を上げるのではなく入力側を下げて、
# 生成を2回走らせてから失敗する（＝課金してから失敗する）のをやめる。
ES_TEXT_MAX_LENGTH = 6000

# 設問の文字数上限として受け付ける範囲(#1523)。実務のESは400〜800字が中心。
ES_CHAR_LIMIT_MIN = 100
ES_CHAR_LIMIT_MAX = 2000


class ESReviewRequest(BaseModel):
    es_text: str = Field(min_length=1, max_length=ES_TEXT_MAX_LENGTH)
    question_type: str = Field(default="その他", max_length=QUESTION_TYPE_MAX_LENGTH)
    company_name: str = Field(default="", max_length=COMPANY_NAME_MAX_LENGTH)
    company_context: str = Field(default="")
    # 任意: 使用技術スタック。ESリライト経路(#1533)から渡る
    tech_stack: str = Field(default="", max_length=TECH_STACK_MAX_LENGTH)
    # 任意: 設問の文字数上限(#1523)。未指定なら従来どおり「元の110〜130%」を目安にする
    char_limit: Optional[int] = Field(
        default=None, ge=ES_CHAR_LIMIT_MIN, le=ES_CHAR_LIMIT_MAX
    )
    # within: 超過不可（「400字以内」）/ around: +10%まで許容（「400字程度」）
    char_limit_mode: Literal["within", "around"] = "within"
    # ESリライトは評価根拠を表示しないため、不要な生成を省く（Backend内部から指定）。
    include_feedback_items: bool = True

    @field_validator("es_text")
    @classmethod
    def require_es_text(cls, v: str) -> str:
        return _require_text(v, "es_text")

    @field_validator("company_context")
    @classmethod
    def normalize_es_company_context(cls, v: str) -> str:
        return _normalize_company_context(v, "es_review")


class ESStarBreakdown(BaseModel):
    """改善後テキストのSTAR分解(#1533)。ESリライト経路が表示に使う。"""

    situation: str = ""
    task: str = ""
    action: str = ""
    result: str = ""


class ESReviewModelUsage(BaseModel):
    """モデルごとのトークン量（SOCAIAGENT-559）。評価と改善文でモデルが違うと単価も違う。"""

    model: str = ""
    prompt_tokens: int = 0
    completion_tokens: int = 0
    calls: int = 0
    # web_search ツールの呼び出し回数（トークンとは別に1回ごとに課金される。SOCAIAGENT-555）
    web_search_calls: int = 0


class ESReviewUsage(BaseModel):
    """1リクエストで消費したトークン量(#1533)。

    RAGは api_call_logs を持たないため、Backend が機能別コストへ記録できるよう
    合計値を返す。公開APIへは出さない（Backend が転送前に取り除く）。
    """

    model: str = ""
    prompt_tokens: int = 0
    completion_tokens: int = 0
    calls: int = 0
    web_search_calls: int = 0  # 同上（合計）
    # モデルごとの内訳（SOCAIAGENT-559）。Backend はこれがあればモデルごとに記録する。
    # 上の model と合計は、内訳を読まない古い Backend 向けに残す（model は評価のモデル）。
    by_model: List["ESReviewModelUsage"] = Field(default_factory=list)
    # 使ったプロンプトの版（例: es_review_v6）。Backend が使用量の prompt_version に記録する。
    # 既定は空（古い Backend は読まないだけなので後方互換。SOCAIAGENT-661）
    prompt_version: str = ""


class ESReviewFeedbackItem(BaseModel):
    """原文の箇所に結びついた添削指摘(#1532)。"""

    score_key: Literal[
        "specificity_score",
        "star_score",
        "company_fit_score",
        "length_balance_score",
    ]
    source_excerpt: str = Field(max_length=120)
    issue: str = Field(max_length=80)
    suggestion: str = Field(max_length=80)


class ESReviewResponse(BaseModel):
    # 1-10。採点の出力を2回とも数値にできなかった項目は null（「測れなかった」。SOCAIAGENT-662）
    specificity_score: Optional[int]  # 具体性
    star_score: Optional[int]  # STAR法準拠
    company_fit_score: Optional[int]  # 1-10: 企業適合性（企業名なしは null）
    length_balance_score: Optional[int]  # 文字数バランス（char_limit 指定時は指定字数に対する評価 / #1523）
    feedback: str  # 全体フィードバック文
    feedback_items: List[ESReviewFeedbackItem] = Field(default_factory=list)
    improved_text: str  # 改善後テキスト
    company_strategy: Optional[str] = None  # 企業特化の対策アドバイス（企業名なしは null）
    # 企業コンテキストの取得元(#1524)
    company_context_source: Literal["company_brief", "cache", "web_search", "none"] = "none"
    # 改善後テキストのSTAR分解(#1533)
    star: ESStarBreakdown = Field(default_factory=ESStarBreakdown)
    # 改善後テキストの文字数（count_es_chars の数え方。改行と前後の空白は数えない / #1523）
    improved_text_length: int = 0
    # 指定字数に収まったか。char_limit 未指定なら null(#1523)
    char_limit_satisfied: Optional[bool] = None
    # 改善文が目標レンジ（元の100〜130%）に入ったか。char_limit 指定時は null（#1606）
    improved_length_satisfied: Optional[bool] = None
    # 外れた理由。short は元の100%未満、long は130%超え。範囲内と char_limit 指定時は null
    improved_length_issue: Optional[Literal["short", "long"]] = None
    usage: Optional[ESReviewUsage] = None


class CompanyContextRequest(BaseModel):
    company_name: str = Field(min_length=1, max_length=COMPANY_NAME_MAX_LENGTH)
    context_type: str = Field(default="general", max_length=CONTEXT_TYPE_MAX_LENGTH)  # "jobs", "persona", "general"
    # Backend が企業横断キャッシュへ保存する本文も他の企業コンテキストと同じ上限で拒否する。
    content: str = Field(min_length=1, max_length=COMPANY_CONTEXT_MAX_LENGTH)

    @field_validator("context_type")
    @classmethod
    def normalize_context_type(cls, v: str) -> str:
        return _normalize_context_type(v)

    @field_validator("content")
    @classmethod
    def require_content(cls, v: str) -> str:
        return _require_text(v, "content")


class CompanyContextResponse(BaseModel):
    status: str
    company: str
    context_type: str
    keys_updated: int
    # 埋め込みの使用量（SOCAIAGENT-1082）。形は ESReviewUsage と同じ。Backend が記録する
    usage: Optional["ESReviewUsage"] = None


class VectorStatusResponse(BaseModel):
    backend: str
    host: Optional[str] = None
    port: Optional[int] = None
    company: Optional[str] = None
    collections: List[dict]
    total_documents: int


class VectorReembedRequest(BaseModel):
    company_name: str = Field(min_length=1, max_length=COMPANY_NAME_MAX_LENGTH)
    doc_type: Optional[str] = None  # resume_review / company_research / interview_hints / es_review
    refresh: bool = True  # True なら削除後に WebSearch で再取得


class VectorReembedResult(BaseModel):
    """再埋め込みの doc_type ごとの結果（SOCAIAGENT-658）。

    replaced: 新しい文書に置き換えた / unchanged: 再取得が空だったので旧データを残した /
    failed: 再取得か書き込みに失敗したので旧データを残した
    """

    doc_type: str
    status: Literal["replaced", "unchanged", "failed"]
    deleted: int = 0
    error: Optional[str] = None


class VectorReembedResponse(BaseModel):
    status: str
    company: str
    deleted: int
    collections: dict
    refreshed: bool
    sources: List[str] = []
    results: List[VectorReembedResult] = []
    # 取り直しの Web Search・要約の使用量（SOCAIAGENT-555）。Backend が記録して管理画面へは出さない
    usage: Optional["ESReviewUsage"] = None
