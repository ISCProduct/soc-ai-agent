#!/usr/bin/env python3
import argparse
import contextlib
import io
import json
import os
import re
import sys
import time
import traceback

import fitz  # PyMuPDF
import numpy as np


def parse_ocr_line(idx, line):
    """PaddleOCR の1行をブロックJSONにする。認識スコアは捨てない（#1942）。

    line は [bbox, (text, score)]。score が無い形式は confidence を付けない。
    """
    bbox, rec = line
    text = ""
    score = None
    if isinstance(rec, (list, tuple)) and len(rec) >= 2:
        text = "" if rec[0] is None else str(rec[0])
        score = rec[1]
    elif rec is not None:
        text = str(rec)
    x_coords = [p[0] for p in bbox]
    y_coords = [p[1] for p in bbox]
    block = {
        "block_index": idx,
        "text": text,
        "bbox": [min(x_coords), min(y_coords), max(x_coords), max(y_coords)],
    }
    if score is not None:
        block["confidence"] = float(score)
    return block


def ocr_page(ocr, pix):
    img_bytes = pix.tobytes("png")
    with contextlib.redirect_stdout(io.StringIO()):
        result = ocr.ocr(img_bytes, cls=True)
    blocks = []
    if not result or not result[0]:
        return blocks
    for idx, line in enumerate(result[0]):
        blocks.append(parse_ocr_line(idx, line))
    return blocks


# OCR と同じ解像度。文字データのページも、この解像度のピクセル座標で返す
# （注釈 PDF と画面の強調は bbox ÷ ページの幅・高さで位置を決めるため、経路で座標系を変えない）。
DPI = 150
ZOOM = DPI / 72

# 文字データを使わず OCR に回す条件（SOCAIAGENT-1004）。迷ったら OCR に倒す。
# ponytail: 合成 PDF で決めた値。実書類で外れる例が出たらここを調整する
MIN_TEXT_CHARS = 20  # これ未満の文字数のページは文字データが無いとみなす
IMAGE_COVER_RATIO = 0.5  # 画像がページのこの割合以上を覆い、
IMAGE_PAGE_MAX_CHARS = 200  # 文字データがこれ未満なら、画像の中の文字を落とさないよう OCR
GARBLED_RATIO = 0.1  # 置換文字・私用領域の文字がこの割合を超えたら文字化けとみなす
MAX_PAGE_CHARS = 20000  # 1ページの文字データの上限。超えたら OCR（出力が画像の大きさで抑えられる）
MIN_VISIBLE_SIZE = 4  # これ未満(pt)の文字は人には読めない
WHITE_LEVEL = 0.95  # 塗りの色の各成分がこれ以上なら白い文字とみなす
COVER_RATIO = 0.5  # 文字より後に描いた塗り・画像・注釈が、1文字の面積のこの割合以上を覆えば隠れているとみなす
COVER_MIN_OPACITY = 0.5  # これ未満の不透明度の塗り（蛍光ペンなど）は文字が透けて見えるので覆いとみなさない
MIN_CONTRAST = 40  # 描画した文字の範囲の濃淡の幅（0〜255）がこれ未満なら、その文字は見えていないとみなす

# 文字データの読み方。MuPDF が字幅から空白を補わない（「2 0 0 4 年」のように数字が割れると伏字をすり抜ける）。
# 画像は読まない（type=1 のブロックは使わないので重いだけ）。
TEXT_FLAGS = (fitz.TEXTFLAGS_DICT | fitz.TEXT_INHIBIT_SPACES) & ~fitz.TEXT_PRESERVE_IMAGES
# 空白を文字で置かず位置だけで空ける PDF では、上の設定で英単語がつながる。英数字どうし（数字どうしは除く）の間が
# 文字の大きさのこの割合以上空いていれば空白を入れる。数字と日本語はつなげたままにする
WORD_GAP = 0.2


def lazy(factory):
    """OCR エンジンを、最初に必要になったときに1度だけ作る（文字データだけの PDF ではモデルを読み込まない）。"""
    cache = []

    def get():
        if not cache:
            cache.append(factory())
        return cache[0]

    return get


def _word_char(c):
    return c.isascii() and c.isalnum()


def line_text(line):
    """rawdict の1行を文字列にする。英単語の間だけ、位置の空きから空白を補う（WORD_GAP）。"""
    out = []
    prev = None
    for span in line["spans"]:
        for ch in span["chars"]:
            c = ch["c"]
            if (
                prev is not None
                and _word_char(prev["c"]) and _word_char(c)
                and not (prev["c"].isdigit() and c.isdigit())
                and ch["bbox"][0] - prev["bbox"][2] >= WORD_GAP * span["size"]
            ):
                out.append(" ")
            out.append(c)
            prev = ch
    return "".join(out)


def text_layer_lines(page):
    """文字データを、OCR と同じ「1行 = 1ブロック」の (text, bbox[pt]) にする。上→下、左→右の順。

    ページの外（CropBox の外を含む）の文字は取らない。同じ文を少しずらして重ね描きした疑似太字は1行にまとめる。
    """
    lines = []
    d = page.get_text("rawdict", sort=True, clip=page.rect, flags=TEXT_FLAGS)
    for block in d["blocks"]:
        if block.get("type", 0) != 0:
            continue
        for line in block["lines"]:
            text = line_text(line).strip()
            if not text:
                continue
            if lines and lines[-1][0] == text and fitz.Rect(lines[-1][1]).intersects(fitz.Rect(line["bbox"])):
                continue
            lines.append((text, line["bbox"]))
    return lines


def has_hidden_text(traces):
    """人に見えない文字（描画しない・透明・白（塗り・輪郭）・極小）があるか。

    OCR は描画後の画像を読むので、見えない文字は AI に届かなかった。文字データの経路でもそれを保つため、
    あれば OCR に回す（白地以外に白い文字を置いた正当なデザインも OCR になるが、元の動きに戻るだけ）。
    """
    for trace in traces:
        if trace["type"] == 3 or trace.get("opacity", 1) == 0 or trace["size"] < MIN_VISIBLE_SIZE:
            return True
        color = trace["color"]
        color = color if isinstance(color, (list, tuple)) else (color,)
        # 塗り(0)・輪郭(1)だけの白い文字。塗りと輪郭の両方(2)は輪郭の色が分からないので数えない
        if color and all(c >= WHITE_LEVEL for c in color) and trace["type"] in (0, 1):
            return True
    return False


def _opaque(value):
    return (1 if value is None else value) >= COVER_MIN_OPACITY


def _stroke_covers(d):
    """線で描いた図形が覆う範囲を (外側, 内側) で返す。四角の枠は線の幅の帯だけを覆う（中は覆わない）。"""
    w = d["width"] / 2
    for item in d["items"]:
        if item[0] in ("re", "qu"):
            rect = fitz.Rect(item[1] if item[0] == "re" else item[1].rect)
            inner = rect + (w, w, -w, -w)
            yield rect + (-w, -w, w, w), (inner if inner.is_valid and not inner.is_empty else None)
        else:  # 直線・曲線は点を囲む範囲を線の幅だけ広げる
            xs = [pt.x for pt in item[1:]]
            ys = [pt.y for pt in item[1:]]
            yield fitz.Rect(min(xs) - w, min(ys) - w, max(xs) + w, max(ys) + w), None


def has_covered_text(page, traces):
    """文字より後に描いた塗り・画像・注釈・太い線が、文字を覆っているか（黒塗りなど）。

    OCR は描画後の画像を読むので、黒塗りの下の文字は AI に届かなかった。文字データの経路でもそれを保つ。
    描いた順は seqno で比べる（get_texttrace / get_drawings の seqno と get_bboxlog の並びは同じ番号）。
    注釈（黒い四角の注釈など）も本文の後の描画として get_drawings / get_bboxlog に入る（1.20.2 で確認）。
    下線や細い罫線は1文字の一部しか覆わないので、覆いの合計が文字の面積の COVER_RATIO 以上のときだけ数える。
    """
    covers = []  # (描いた順, 外側, 内側)。内側があれば、外側から内側を除いた帯だけを覆う
    for d in page.get_drawings():
        if d.get("fill") is not None and _opaque(d.get("fill_opacity")):
            covers.append((d["seqno"], fitz.Rect(d["rect"]), None))
        if d.get("color") is not None and d.get("width") and _opaque(d.get("stroke_opacity")):
            covers.extend((d["seqno"], outer, inner) for outer, inner in _stroke_covers(d))
    for seqno, (kind, rect) in enumerate(page.get_bboxlog()):
        if kind in ("fill-image", "fill-imgmask", "fill-shade"):
            covers.append((seqno, fitz.Rect(rect), None))
    for trace in traces:
        later = [(o, i) for seqno, o, i in covers if seqno > trace["seqno"] and o.intersects(trace["bbox"])]
        for char in trace["chars"] if later else ():
            box = fitz.Rect(char[3])
            area = box.get_area()
            # 覆いごとではなく合計で見る（40% ずつ2枚でも隠れる）。覆いどうしの重なりは二重に数えるが、OCR に倒れるだけ
            covered = sum((box & o).get_area() - ((box & i).get_area() if i else 0) for o, i in later)
            if area and covered >= COVER_RATIO * area:
                return True
    return False


def has_invisible_chars(page, traces):
    """描画した結果で、文字の範囲に濃淡が無い（何も見えない）文字があるか。

    クリップで切られた文字・背景と同じ色の文字・図形で塗りつぶされた文字は、文字データには残るが画面には出ない。
    OCR は描画後の画像を読むのでこれらは AI に届かなかった。同じ基準を保つため、描画して確かめる。
    """
    pix = page.get_pixmap(dpi=DPI, colorspace=fitz.csGRAY)
    img = np.frombuffer(pix.samples, dtype=np.uint8).reshape(pix.height, pix.stride)[:, :pix.width]
    for trace in traces:
        for char in trace["chars"]:
            if chr(char[0]).isspace():
                continue
            x0, y0, x1, y1 = (int(round(v * ZOOM)) for v in char[3])
            area = img[max(y0, 0):max(y1, 0), max(x0, 0):max(x1, 0)]
            if area.size and int(area.max()) - int(area.min()) < MIN_CONTRAST:
                return True
    return False


def needs_ocr(page, lines):
    """このページを OCR に回すか。文字データが足りない・化けている・画像が主体・見えない文字や覆われた文字があるなら True。"""
    if page.rotation:
        return True  # 回転したページの座標換算は持たない。OCR は描画後の画像を読むので向きがそろう
    chars = re.sub(r"\s", "", "".join(text for text, _ in lines))
    if len(chars) < MIN_TEXT_CHARS or len(chars) > MAX_PAGE_CHARS:
        return True
    garbled = sum(1 for c in chars if c == "\ufffd" or 0xE000 <= ord(c) <= 0xF8FF)
    if garbled / len(chars) > GARBLED_RATIO:
        return True
    page_area = page.rect.width * page.rect.height
    image_area = 0.0
    for info in page.get_image_info():
        image_area += (fitz.Rect(info["bbox"]) & page.rect).get_area()
    if image_area / page_area >= IMAGE_COVER_RATIO and len(chars) < IMAGE_PAGE_MAX_CHARS:
        return True
    traces = page.get_texttrace()
    return has_hidden_text(traces) or has_covered_text(page, traces) or has_invisible_chars(page, traces)


def text_layer_blocks(lines):
    return [
        {"block_index": idx, "text": text, "bbox": [v * ZOOM for v in bbox]}
        for idx, (text, bbox) in enumerate(lines)
    ]


def process_pdf(path, get_ocr):
    doc = fitz.open(path)
    pages = []
    for page_index in range(len(doc)):
        page = doc[page_index]
        started = time.monotonic()
        # 文字数だけ先に数え、上限を超えるページは行の組み立て（重い）をせずに OCR へ
        too_long = len(page.get_text("text", clip=page.rect, flags=TEXT_FLAGS)) > MAX_PAGE_CHARS * 2
        lines = [] if too_long else text_layer_lines(page)
        if too_long or needs_ocr(page, lines):
            pix = page.get_pixmap(dpi=DPI)
            width, height = pix.width, pix.height
            blocks = ocr_page(get_ocr(), pix)
            source = "ocr"
        else:
            # get_pixmap(dpi=150) と同じ丸めでページの大きさを出す（描画はしない）
            irect = (page.rect * fitz.Matrix(ZOOM, ZOOM)).irect
            width, height = irect.width, irect.height
            blocks = text_layer_blocks(lines)
            source = "text"
        # 本文は出さない。経路・件数・時間だけ（stdout は JSON 専用なので stderr へ）
        print(
            f"ocr_extract page={page_index + 1} source={source} blocks={len(blocks)} "
            f"ms={int((time.monotonic() - started) * 1000)}",
            file=sys.stderr,
        )
        pages.append({
            "page_number": page_index + 1,
            "width": width,
            "height": height,
            "source": source,
            "blocks": blocks,
        })
    return pages


def process_image(path, ocr):
    pix = fitz.Pixmap(path)
    blocks = ocr_page(ocr, pix)
    return [{
        "page_number": 1,
        "width": pix.width,
        "height": pix.height,
        "blocks": blocks,
    }]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=False)
    args = parser.parse_args()

    if not os.path.exists(args.input):
        print(f"input file not found: {args.input}", file=sys.stderr)
        sys.exit(1)

    def create_ocr():
        try:
            from paddleocr import PaddleOCR
        except Exception as e:
            print(f"PaddleOCR import failed: {e}", file=sys.stderr)
            traceback.print_exc(file=sys.stderr)
            sys.exit(1)
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                return PaddleOCR(use_angle_cls=True, lang="japan", show_log=False)
        except Exception as e:
            print(f"PaddleOCR initialization failed: {e}", file=sys.stderr)
            traceback.print_exc(file=sys.stderr)
            sys.exit(1)

    get_ocr = lazy(create_ocr)

    try:
        ext = os.path.splitext(args.input)[1].lower()
        if ext in [".pdf"]:
            pages = process_pdf(args.input, get_ocr)
        else:
            pages = process_image(args.input, get_ocr())
    except Exception as e:
        print(f"OCR processing failed: {e}", file=sys.stderr)
        traceback.print_exc(file=sys.stderr)
        sys.exit(1)

    payload = {"pages": pages}
    try:
        if args.output:
            with open(args.output, "w", encoding="utf-8") as f:
                json.dump(payload, f, ensure_ascii=False)
        else:
            print(json.dumps(payload, ensure_ascii=False))
    except Exception as e:
        print(f"failed to write output: {e}", file=sys.stderr)
        traceback.print_exc(file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
