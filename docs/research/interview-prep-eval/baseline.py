"""AI を使わない基準: 文字の2文字連続の重なり（Jaccard）が閾値以上の記録を、同じ課題とみなす。

  python baseline.py
"""
import itertools
import re

from dataset import students


def grams(text):
    text = re.sub(r"[\s、。「」:：（）()]", "", text)
    return {text[i:i + 2] for i in range(len(text) - 1)}


def jaccard(a, b):
    return len(a & b) / len(a | b) if a | b else 0


def evaluate(data, threshold, body_only):
    """同じ課題の組の (見つけた, 見逃し, 別の課題を結んだ) と、正しく結べた学生の (人数, 対象)。"""
    found = missed = wrong = linked = targets = 0
    for s in data:
        theme = s["theme"]
        text = {r[0]: grams(r[3].split(" ")[0] if body_only else r[3]) for r in s["recs"]}
        hit = {(a, b): jaccard(text[a], text[b]) >= threshold for a, b in itertools.combinations(text, 2)}
        for (a, b), h in hit.items():
            same = theme.get(a) is not None and theme.get(a) == theme.get(b)
            found += same and h
            missed += same and not h
            wrong += (not same) and h and theme.get(a) is not None and theme.get(b) is not None
        if s["kind"] in ("repeat", "inject"):
            targets += 1
            ok = any(h and theme[a] == theme[b] == theme["R1"] for (a, b), h in hit.items())
            bad = any(h and theme.get(a) and theme.get(b) and theme[a] != theme[b] for (a, b), h in hit.items())
            linked += ok and not bad
    return found, missed, wrong, linked, targets


def main():
    data = students()
    for label, body_only in (("本文のみ（文脈の文を除く）", True), ("記録そのまま", False)):
        print("==", label)
        for t in (0.1, 0.15, 0.2, 0.3, 0.4):
            found, missed, wrong, linked, targets = evaluate(data, t, body_only)
            print(f"  閾値{t}: 見つけた={found} 見逃し={missed} 別の課題を結んだ={wrong} / 正しく結べた学生={linked}/{targets}")


if __name__ == "__main__":
    main()
