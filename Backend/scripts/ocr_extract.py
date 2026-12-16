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

# 文字データの読み方。MuPDF が字幅から空白を補わない（「2 0 0 4 年」のように数字が割れると伏字をすり抜ける）。
# 画像は読まない（type=1 のブロックは使わないので重いだけ）。
TEXT_FLAGS = (fitz.TEXTFLAGS_DICT | fitz.TEXT_INHIBIT_SPACES) & ~fitz.TEXT_PRESERVE_IMAGES


def lazy(factory):
    """OCR エンジンを、最初に必要になったときに1度だけ作る（文字データだけの PDF ではモデルを読み込まない）。"""
    cache = []

    def get():
        if not cache:
            cache.append(factory())
        return cache[0]

    return get


def text_layer_lines(page):
    """文字データを、OCR と同じ「1行 = 1ブロック」の (text, bbox[pt]) にする。上→下、左→右の順。

    ページの外（CropBox の外を含む）の文字は取らない。同じ文を少しずらして重ね描きした疑似太字は1行にまとめる。
    """
    lines = []
    d = page.get_text("dict", sort=True, clip=page.rect, flags=TEXT_FLAGS)
    for block in d["blocks"]:
        if block.get("type", 0) != 0:
            continue
        for line in block["lines"]:
            text = "".join(span["text"] for span in line["spans"]).strip()
            if not text:
                continue
            if lines and lines[-1][0] == text and fitz.Rect(lines[-1][1]).intersects(fitz.Rect(line["bbox"])):
                continue
            lines.append((text, line["bbox"]))
    return lines


def has_hidden_text(page):
    """人に見えない文字（描画しない・透明・白・極小）があるか。

    OCR は描画後の画像を読むので、見えない文字は AI に届かなかった。文字データの経路でもそれを保つため、
    あれば OCR に回す（白地以外に白い文字を置いた正当なデザインも OCR になるが、元の動きに戻るだけ）。
    """
    for trace in page.get_texttrace():
        if trace["type"] == 3 or trace.get("opacity", 1) == 0 or trace["size"] < MIN_VISIBLE_SIZE:
            return True
        color = trace["color"]
        color = color if isinstance(color, (list, tuple)) else (color,)
        if color and all(c >= WHITE_LEVEL for c in color) and trace["type"] == 0:
            return True
    return False


def needs_ocr(page, lines):
    """このページを OCR に回すか。文字データが足りない・化けている・画像が主体・見えない文字があるなら True。"""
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
    return has_hidden_text(page)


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
