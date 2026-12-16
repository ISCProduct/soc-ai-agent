"""注釈PDFが本文を隠さないことと、OCRスコアを残すことの確認（#1942）。"""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import fitz

from annotate_pdf import annotate_pages
from ocr_extract import parse_ocr_line


def test_parse_ocr_line_keeps_confidence():
    block = parse_ocr_line(0, ([[0, 0], [10, 0], [10, 4], [0, 4]], ("売上", 0.42)))
    assert block["text"] == "売上"
    assert block["confidence"] == 0.42
    assert block["bbox"] == [0, 0, 10, 4]


def test_parse_ocr_line_without_score_omits_confidence():
    block = parse_ocr_line(1, ([[0, 0], [8, 0], [8, 4], [0, 4]], "本文だけ"))
    assert block["text"] == "本文だけ"
    assert "confidence" not in block


def test_highlight_is_translucent_and_badge_stays_off_the_line():
    doc = fitz.open()
    page = doc.new_page(width=300, height=400)
    text_rect = fitz.Rect(72, 88, 220, 108)
    annotate_pages(doc, [{
        "page_number": 1,
        "bbox": [text_rect.x0, text_rect.y0, text_rect.x1, text_rect.y1],
        "severity": "warning",
        "message": "具体性",
        "quote": "原文が見える",
        "rewrite": "売上を前年比120%に伸ばしました",
    }])

    fills = []
    badges = []
    for drawing in page.get_drawings():
        kind = drawing["items"][0][0] if drawing["items"] else ""
        if kind == "re":
            fills.append(drawing)
        elif kind == "c":
            badges.append(drawing)

    assert fills, "ハイライト矩形が無い"
    assert all(drawing.get("fill_opacity", 1) < 0.5 for drawing in fills), fills
    assert badges, "番号印が無い"
    # 円の中心は矩形の中に入らない（行頭を隠さない）。
    for drawing in badges:
        rect = drawing["rect"]
        cx = (rect.x0 + rect.x1) / 2
        cy = (rect.y0 + rect.y1) / 2
        assert not text_rect.contains(fitz.Point(cx, cy)), rect


# ---- 文字データ（テキスト層）を使うか OCR に回すか（SOCAIAGENT-1004） ----
# 合成データのみ（架空の人物）。

from ocr_extract import DPI, process_pdf

_PR = "私は大学祭の実行委員として来場者の導線設計を担当しました。待ち時間を平均二十分から八分に短縮できました。"


class _FakeOCR:
    """PaddleOCR の代わり。呼ばれた回数を数え、固定の1行を返す。"""

    def __init__(self):
        self.calls = 0

    def ocr(self, img_bytes, cls=True):
        self.calls += 1
        return [[([[10, 10], [110, 10], [110, 30], [10, 30]], ("OCRの行", 0.9))]]


def _ocr_factory():
    fake = _FakeOCR()
    return fake, (lambda: fake)


def _text_pdf(tmp_path, lines, fontsize=9):
    doc = fitz.open()
    page = doc.new_page(width=595, height=842)
    y = 60
    for t in lines:
        page.insert_text((50, y), t, fontname="japan", fontsize=fontsize)
        y += fontsize * 1.8
    path = tmp_path / "text.pdf"
    doc.save(path)
    return path


def _image_pdf(tmp_path, with_text=None):
    """ページ全体に画像を貼った PDF（スキャン相当）。with_text があれば少しだけ文字データも置く。"""
    doc = fitz.open()
    page = doc.new_page(width=595, height=842)
    pix = fitz.Pixmap(fitz.csRGB, fitz.IRect(0, 0, 200, 280), False)
    pix.set_rect(pix.irect, (240, 240, 240))
    page.insert_image(page.rect, pixmap=pix)
    if with_text:
        page.insert_text((50, 60), with_text, fontname="japan", fontsize=9)
    path = tmp_path / "image.pdf"
    doc.save(path)
    return path


def test_text_layer_is_used_without_ocr(tmp_path):
    lines = [_PR[i:i + 30] for i in range(0, len(_PR), 30)]
    fake, get_ocr = _ocr_factory()
    pages = process_pdf(str(_text_pdf(tmp_path, lines, fontsize=7)), get_ocr)
    assert fake.calls == 0
    assert pages[0]["source"] == "text"
    assert [b["text"] for b in pages[0]["blocks"]] == lines
    assert [b["block_index"] for b in pages[0]["blocks"]] == list(range(len(lines)))
    assert all("confidence" not in b for b in pages[0]["blocks"])


def test_text_layer_coordinates_match_the_ocr_pixel_space(tmp_path):
    path = _text_pdf(tmp_path, ["氏名 山田 架空 学歴 2023年4月 架空大学 情報学部 情報学科 入学"])
    fake, get_ocr = _ocr_factory()
    page = process_pdf(str(path), get_ocr)[0]
    assert page["source"] == "text"
    src = fitz.open(path)
    pix = src[0].get_pixmap(dpi=DPI)
    # 注釈と画面は bbox ÷ ページの幅・高さで位置を決めるので、OCR と同じピクセル系にそろえる
    assert (page["width"], page["height"]) == (pix.width, pix.height)
    x0, y0, x1, y1 = page["blocks"][0]["bbox"]
    line_bbox = src[0].get_text("dict")["blocks"][0]["lines"][0]["bbox"]
    zoom = DPI / 72
    assert abs(x0 - line_bbox[0] * zoom) < 0.01 and abs(y1 - line_bbox[3] * zoom) < 0.01
    assert 0 <= x0 < x1 <= page["width"] and 0 <= y0 < y1 <= page["height"]


def test_page_without_text_layer_goes_to_ocr(tmp_path):
    fake, get_ocr = _ocr_factory()
    pages = process_pdf(str(_image_pdf(tmp_path)), get_ocr)
    assert fake.calls == 1
    assert pages[0]["source"] == "ocr"
    assert pages[0]["blocks"][0]["text"] == "OCRの行"


def test_scanned_page_with_a_little_text_goes_to_ocr(tmp_path):
    # 画像がページを覆い、文字データは見出し程度しか無い → 画像側の文字を落とさないよう OCR
    fake, get_ocr = _ocr_factory()
    pages = process_pdf(str(_image_pdf(tmp_path, with_text="履歴書 氏名 山田 架空 2026年12月16日 現在の住所")), get_ocr)
    assert fake.calls == 1
    assert pages[0]["source"] == "ocr"


def test_garbled_text_layer_goes_to_ocr():
    # 埋め込みフォントの対応表が壊れた PDF は、文字データが置換文字や私用領域の文字になる
    from ocr_extract import needs_ocr
    doc = fitz.open()
    page = doc.new_page(width=595, height=842)
    readable = "私は大学祭の実行委員として来場者の導線設計を担当しました"
    assert not needs_ocr(page, [(readable, (0, 0, 10, 10))])
    assert needs_ocr(page, [("\ufffd" * 10 + readable, (0, 0, 10, 10))])
    assert needs_ocr(page, [("\ue000" * 10 + readable, (0, 0, 10, 10))])


def test_rotated_page_goes_to_ocr(tmp_path):
    path = _text_pdf(tmp_path, [_PR])
    doc = fitz.open(path)
    doc[0].set_rotation(90)
    rotated = tmp_path / "rotated.pdf"
    doc.save(rotated)
    fake, get_ocr = _ocr_factory()
    pages = process_pdf(str(rotated), get_ocr)
    assert fake.calls == 1
    assert pages[0]["source"] == "ocr"


def test_ocr_is_created_once_for_several_ocr_pages(tmp_path):
    doc = fitz.open()
    for _ in range(2):
        doc.new_page(width=595, height=842)
    path = tmp_path / "blank.pdf"
    doc.save(path)
    created = []

    def get_ocr():
        created.append(1)
        return _FakeOCR()

    from ocr_extract import lazy
    process_pdf(str(path), lazy(get_ocr))
    assert len(created) == 1
