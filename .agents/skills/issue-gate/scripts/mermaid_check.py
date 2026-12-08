#!/usr/bin/env python3
"""Markdown 内の ```mermaid ブロックを検証する。

1. 簡易構文チェック（常に実行）: 図種別・ブロックの開閉・括弧/引用符の対応・空ブロック
2. レンダリング検証（mmdc がある場合のみ）: mermaid-cli で実際に描画できるか

mmdc が無い環境では render は "unverified" を返す。勝手に npx でダウンロードはしない（Chromium 取得を伴うため）。
意味的検証（到達可能性・異常系の網羅など）はスクリプトでは判定できないので、SKILL の手順で人/AIが行う。

使い方: mermaid_check.py FILE.md [...]   終了コード: 0=問題なし / 1=エラーあり
"""
from __future__ import annotations

import json
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

TYPES = ("flowchart", "graph", "sequenceDiagram", "stateDiagram", "stateDiagram-v2", "erDiagram", "classDiagram",
         "journey", "gantt", "timeline", "mindmap", "C4Context", "C4Container", "C4Component", "architecture-beta",
         "block-beta", "quadrantChart", "pie", "gitGraph", "requirementDiagram", "sankey-beta", "xychart-beta")
# sequence の alt/opt/loop/par/critical/break/rect/box と flowchart の subgraph は end で閉じる
OPENERS = {
    "sequenceDiagram": re.compile(r"^(alt|opt|loop|par|critical|break|rect|box)\b"),
    "flowchart": re.compile(r"^subgraph\b"),
    "graph": re.compile(r"^subgraph\b"),
    "stateDiagram": re.compile(r"^state\s+.*\{\s*$"),
    "stateDiagram-v2": re.compile(r"^state\s+.*\{\s*$"),
}
PAIRS = {"(": ")", "[": "]", "{": "}"}
# erDiagram の ||--o{ や journey/gantt の自由文は括弧が対にならないので対象外
BRACKET_CHECKED = {"flowchart", "graph", "sequenceDiagram"}


def extract(text: str) -> list[tuple[int, str]]:
    blocks, cur, start = [], None, 0
    for i, line in enumerate(text.splitlines(), 1):
        s = line.strip()
        if cur is None and re.match(r"^(```|~~~)\s*mermaid\s*$", s):
            cur, start = [], i
        elif cur is not None and re.match(r"^(```|~~~)\s*$", s):
            blocks.append((start, "\n".join(cur)))
            cur = None
        elif cur is not None:
            cur.append(line)
    if cur is not None:
        blocks.append((start, None))  # 閉じフェンス無し
    return blocks


def strip_strings(line: str) -> str:
    return re.sub(r'"[^"]*"', '""', line)


def lint(src: str) -> list[str]:
    errs = []
    lines = [l for l in src.splitlines() if l.strip() and not l.strip().startswith("%%")]
    if not lines:
        return ["空のブロック"]
    head = lines[0].strip()
    if head == "---":  # frontmatter（title 等）を飛ばす
        try:
            idx = next(i for i, l in enumerate(lines[1:], 1) if l.strip() == "---")
            lines = lines[idx + 1:]
            head = lines[0].strip()
        except (StopIteration, IndexError):
            return ["frontmatter が閉じていない"]
    kind = head.split()[0]
    if kind not in TYPES:
        return [f"未知の図種別: {kind!r}"]
    opener = OPENERS.get(kind)
    depth = 0
    for n, raw in enumerate(lines[1:], 2):
        line = raw.strip()
        if line.count('"') % 2:
            errs.append(f"{n}行目: 引用符が閉じていない")
        body = strip_strings(line)
        if kind == "sequenceDiagram":
            body = body.split(":", 1)[0]  # メッセージ本文は自由文なので対象外
        if kind in BRACKET_CHECKED:
            body = re.sub(r"\|[^|]*\|", "", body)  # エッジラベル -->|...| は自由文
            stack = []
            for ch in body:
                if ch in PAIRS:
                    stack.append(PAIRS[ch])
                elif ch in PAIRS.values():
                    if not stack or stack.pop() != ch:
                        errs.append(f"{n}行目: 括弧の対応が崩れている")
                        break
            else:
                if stack:
                    errs.append(f"{n}行目: 括弧が閉じていない")
        if opener and opener.match(line):
            depth += 1
        elif kind.startswith("stateDiagram") and line == "}":
            depth -= 1
        elif line == "end" and opener:
            depth -= 1
        if depth < 0:
            errs.append(f"{n}行目: 対応する開始の無い end")
            depth = 0
    if depth > 0:
        errs.append(f"閉じていないブロックが {depth} 個（end / }} 不足）")
    return errs


def render(src: str) -> str:
    mmdc = shutil.which("mmdc")
    if not mmdc:
        return "unverified"
    with tempfile.TemporaryDirectory() as d:
        i, o = Path(d, "in.mmd"), Path(d, "out.svg")
        i.write_text(src)
        r = subprocess.run([mmdc, "-q", "-i", str(i), "-o", str(o)], capture_output=True, text=True, timeout=120)
        if r.returncode == 0 and o.exists():
            return "ok"
        lines = [l.strip() for l in r.stderr.splitlines() if l.strip() and not l.strip().startswith("at ")]
        reason = next((l for l in lines if "rror" in l), lines[0] if lines else "?")
        return "error: " + reason[:300]


def check_file(path: str) -> list[dict]:
    out = []
    for start, src in extract(Path(path).read_text()):
        if src is None:
            out.append({"file": path, "line": start, "lint": ["閉じフェンス(```)が無い"], "render": "skipped"})
            continue
        errs = lint(src)
        out.append({"file": path, "line": start, "lint": errs, "render": "skipped" if errs else render(src)})
    return out


def main(argv: list[str]) -> int:
    if not argv:
        print(__doc__)
        return 2
    results = [r for f in argv for r in check_file(f)]
    print(json.dumps({"blocks": len(results), "results": results,
                      "render_tool": shutil.which("mmdc") or "なし（レンダリング未検証）"}, ensure_ascii=False, indent=2))
    return 1 if any(r["lint"] or r["render"].startswith("error") for r in results) else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
