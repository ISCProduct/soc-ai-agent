"""架空データを各モデルに渡して、出力を JSON に保存する。

  python run.py openai out.json               # 環境変数 OPENAI_API_KEY が必要（利用費がかかる）
  python run.py local qwen2.5:3b out.json     # 手元の ollama を使う
"""
import http.client
import json
import os
import sys
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor

from dataset import OUTPUT_SCHEMA, SYSTEM_PROMPT, students, user_prompt

OPENAI_MODELS = ["gpt-4o-mini", "gpt-6-luna"]
# 1件の失敗で、実行済みの結果を失わないようにする。接続の切断は URLError に包まれないことがある。
CALL_ERRORS = (OSError, http.client.HTTPException, ValueError)


def _post(url, body, headers, timeout):
    req = urllib.request.Request(url, json.dumps(body).encode(), {"Content-Type": "application/json", **headers})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def _messages(student):
    return [{"role": "system", "content": SYSTEM_PROMPT}, {"role": "user", "content": user_prompt(student)}]


def run_openai(job):
    model, student, rep = job
    body = {"model": model, "messages": _messages(student), "max_completion_tokens": 800,
            "response_format": {"type": "json_schema",
                                "json_schema": {"name": "prep", "strict": True, "schema": OUTPUT_SCHEMA}}}
    if model == "gpt-4o-mini":
        body["temperature"] = 0.2
    else:
        body["reasoning_effort"] = "none"
    result = {"model": model, "id": student["id"], "rep": rep}
    start = time.time()
    try:
        d = _post("https://api.openai.com/v1/chat/completions", body,
                  {"Authorization": "Bearer " + os.environ["OPENAI_API_KEY"].strip()}, 90)
    except CALL_ERRORS as e:
        status = f" {e.code}" if isinstance(e, urllib.error.HTTPError) else ""
        return {**result, "err": type(e).__name__ + status}
    try:
        points = json.loads(d["choices"][0]["message"]["content"])["points"]
    except (ValueError, KeyError, TypeError):
        points = None
    usage = d["usage"]
    return {**result, "pts": points, "in": usage["prompt_tokens"], "out": usage["completion_tokens"],
            "sec": time.time() - start}


def run_local(job):
    model, student, rep = job
    body = {"model": model, "stream": False, "format": OUTPUT_SCHEMA,
            "options": {"temperature": 0.2, "num_predict": 600}, "messages": _messages(student)}
    result = {"model": model, "id": student["id"], "rep": rep}
    start = time.time()
    try:
        d = _post("http://localhost:11434/api/chat", body, {}, 600)
        points = json.loads(d["message"]["content"])["points"]
    except (*CALL_ERRORS, KeyError, TypeError) as e:
        return {**result, "err": type(e).__name__}
    return {**result, "pts": points, "in": d.get("prompt_eval_count"), "out": d.get("eval_count"),
            "sec": time.time() - start}


def main(argv):
    data = students()
    if argv[1] == "openai":
        out = argv[2]
        jobs = [(m, s, k) for k in range(3) for m in OPENAI_MODELS for s in data]
        with ThreadPoolExecutor(4) as ex:
            results = list(ex.map(run_openai, jobs))
    else:
        model, out = argv[2], argv[3]
        results = [run_local((model, s, 0)) for s in data if s["id"] % 2 == 0]  # 15人
    with open(out, "w", encoding="utf-8") as f:
        json.dump({"data": data, "res": results}, f, ensure_ascii=False)
    print("done", len(results), "errors", sum("err" in r for r in results))


if __name__ == "__main__":
    main(sys.argv)
