#!/usr/bin/env python3
"""pr-to-backlog.yml の埋め込み Python が、ブランチ作成・PR オープン/更新で
Backlog のステータスを意図どおりに動かすかの検査。

ワークフローから埋め込み Python を取り出し、偽の Backlog / GitHub に対して
シナリオごとに実行して、送られた statusId の PATCH を確かめる。
ネットワークも秘密情報も使わない。
"""
import os, re, sys, json, subprocess, tempfile, shutil, textwrap
REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), '..', '..'))
yml = open(f'{REPO}/.github/workflows/pr-to-backlog.yml', encoding='utf-8').read()
body = yml.split("python3 - << 'PYEOF'\n", 1)[1].split("\n          PYEOF", 1)[0]
script = textwrap.dedent(body)

FAILED = []


def check_event(event, payload, sync, notify):
    # 本番と同じイベントファイル・GITHUB_OUTPUT 経由で、通知と同期を別々に検証する。
    with tempfile.TemporaryDirectory() as d:
        with open(f"{d}/event", "w") as f:
            json.dump(payload, f)
        subprocess.run(
            [sys.executable, f"{REPO}/.github/scripts/backlog_events.py"],
            env=dict(os.environ, GITHUB_EVENT_NAME=event, GITHUB_EVENT_PATH=f"{d}/event",
                     GITHUB_OUTPUT=f"{d}/out"), check=True,
        )
        with open(f"{d}/out") as f:
            actual = dict(line.strip().split("=", 1) for line in f)
        if actual != {"sync": str(sync).lower(), "notify": str(notify).lower()}:
            FAILED.append(f"{event} {payload}: {actual}")


for branch in ("main", "develop", "release", "feature/example"):
    for created in (True, False):
        check_event("push", {"ref": f"refs/heads/{branch}", "created": created},
                    created and branch == "feature/example", True)
for action in ("opened", "synchronize", "closed", "reopened", "edited", "ready_for_review"):
    check_event("pull_request", {"action": action}, True, action not in ("edited", "ready_for_review"))
check_event("workflow_dispatch", {}, True, False)


def run(name, env, issue_status, pr=None, expect_patch=None, hits=(), expect_warn=False,
        desc='本文', expect_desc=None, routes=(), expect_rc=0):
    d = tempfile.mkdtemp()
    os.makedirs(f'{d}/.github/scripts')
    src = open(f'{REPO}/.github/scripts/backlog_client.py', encoding='utf-8').read()
    # 偽の Backlog: 課題1件をメモリ上に持ち、PATCH を記録する
    src += f'''
_STATUSES = [{{"id":1,"name":"未対応"}},{{"id":2,"name":"処理中"}},{{"id":5,"name":"PR確認待ち"}},{{"id":3,"name":"処理済み"}},{{"id":6,"name":"ステージング環境反映"}},{{"id":4,"name":"完了"}}]
_ISSUE = {{"status": {{"id": {issue_status[0]}, "name": "{issue_status[1]}"}}, "description": {json.dumps(desc)}}}
_LOG = []
def load_backlog_env(): return ("k","s","SOCAIAGENT","backlog.jp")
def resolve_bl_base(*a, **k): return ("http://fake","backlog.jp")
def bl_request(base, api_key, method, path, data=None, fatal=True, **k):
    if method == "GET" and path.endswith("/statuses"): return _STATUSES
    if method == "GET" and path == "/projects/SOCAIAGENT": return {{"id": 99}}
    if method == "GET" and path == "/issues": return {json.dumps(list(hits), ensure_ascii=False)}
    if method == "GET" and path.startswith("/issues/"): return _ISSUE
    if method == "PATCH": _LOG.append((path, data)); return {{}}
    return None
import atexit
atexit.register(lambda: print("PATCHES=" + json.dumps(_LOG, ensure_ascii=False)))
'''
    open(f'{d}/.github/scripts/backlog_client.py', 'w', encoding='utf-8').write(src)
    prelude = ''
    if pr is not None:
        prelude = f'''
import urllib.request, io, json as _j
class _R(io.BytesIO):
    def __enter__(self): return self
    def __exit__(self, *a): pass
_ROUTES = {json.dumps(list(routes), ensure_ascii=False)}
def _fake(req, *a, **k):
    for frag, resp in _ROUTES:
        # '?' を含む frag はクエリまで含めて照合する(ページ送りの検査用)
        url = req.full_url if '?' in frag else req.full_url.split('?')[0]
        if url.endswith(frag): return _R(_j.dumps(resp).encode())
    return _R(b'[]' if '/commits' in req.full_url else {json.dumps(json.dumps(pr))}.encode())
urllib.request.urlopen = _fake
'''
    e = dict(os.environ, GH_TOKEN='t', GH_REPO='o/r', **env)
    out = subprocess.run([sys.executable, '-c', prelude + script], cwd=d, env=e, capture_output=True, text=True)
    shutil.rmtree(d)
    m = re.search(r'PATCHES=(.*)', out.stdout)
    patches = json.loads(m.group(1)) if m else None
    status_patches = [p for p in (patches or []) if 'statusId' in (p[1] or {})]
    ok = out.returncode == expect_rc and (expect_patch is None and not status_patches) or (expect_patch is not None and [p[1]['statusId'] for p in status_patches] == [expect_patch])
    ok = ok and (('::warning' in out.stdout) == expect_warn)
    # 説明欄の PR URL 節。1本上書きだと追いPRでURLが消え、改行を消すと後続本文が連結する。
    desc_patches = [p[1]['description'] for p in (patches or []) if 'description' in (p[1] or {})]
    if expect_desc is not None:
        ok = ok and desc_patches[-1:] == [expect_desc]
    print(('OK  ' if ok else 'FAIL'), name, '| statusPatches=', [p[1] for p in status_patches], '| rc=', out.returncode)
    if not ok and expect_desc is not None:
        print('  desc=', desc_patches)
    if not ok:
        FAILED.append(name)
        print(out.stdout[-600:], out.stderr[-600:])

PRBASE = {'number': 9, 'title': '[SOCAIAGENT-123] x', 'body': '', 'html_url': 'u', 'merged': False, 'base': {'ref': 'develop'}, 'head': {'ref': 'feature/x'}}
run('A ブランチ作成(未対応→処理中)', dict(ACTION='branch_created', BRANCH='feature/SOCAIAGENT-123-foo', PR_NUMBER=''), (1, '未対応'), expect_patch=2)
run('B ブランチ作成(PR確認待ちは動かさない)', dict(ACTION='branch_created', BRANCH='feature/SOCAIAGENT-123-foo', PR_NUMBER=''), (5, 'PR確認待ち'))
run('B2 ブランチ作成(処理中のまま)', dict(ACTION='branch_created', BRANCH='feature/SOCAIAGENT-123-foo', PR_NUMBER=''), (2, '処理中'))
run('B3 ブランチ名にキーなし→警告(黙ってスキップしない)', dict(ACTION='branch_created', BRANCH='chore/cleanup', PR_NUMBER=''), (1, '未対応'), expect_warn=True)
run('C PR opened(処理中→PR確認待ち)', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=PRBASE, expect_patch=5)
run('D PR synchronize(ステータス不変)', dict(ACTION='synchronize', PR_NUMBER='9'), (5, 'PR確認待ち'), pr=PRBASE)
run('D2 PR synchronize(処理中のまま不変)', dict(ACTION='synchronize', PR_NUMBER='9'), (2, '処理中'), pr=PRBASE)
run('E PR opened ドラフト(未対応→処理中)', dict(ACTION='opened', PR_NUMBER='9'), (1, '未対応'), pr=dict(PRBASE, draft=True), expect_patch=2)
run('E2 ドラフト解除(処理中→PR確認待ち)', dict(ACTION='ready_for_review', PR_NUMBER='9'), (2, '処理中'), pr=PRBASE, expect_patch=5)
run('F PR opened(先へ進んだ課題は戻さない)', dict(ACTION='opened', PR_NUMBER='9'), (6, 'ステージング環境反映'), pr=PRBASE)
run('G PR reopened(未対応→PR確認待ち)', dict(ACTION='reopened', PR_NUMBER='9'), (1, '未対応'), pr=PRBASE, expect_patch=5)
# 本文にキーを書き足した(edited)ら次の push を待たずに進める。閉じた PR の編集では動かさない
run('G2 PR edited(処理中→PR確認待ち)', dict(ACTION='edited', PR_NUMBER='9'), (2, '処理中'), pr=dict(PRBASE, state='open'), expect_patch=5)
run('G3 閉じたPRの edited は動かさない', dict(ACTION='edited', PR_NUMBER='9'), (1, '未対応'), pr=dict(PRBASE, state='closed'))
run('H PRクローズ(非マージ)は従来どおり未対応', dict(ACTION='closed', PR_NUMBER='9'), (2, '処理中'), pr=PRBASE, expect_patch=1)
run('I ブランチ名の番号→GitHub Issue→Backlogキー', dict(ACTION='branch_created', BRANCH='fix/1374-guest', PR_NUMBER=''), (1, '未対応'),
    pr={'title': '', 'body': '<!-- backlog-key:SOCAIAGENT-77 -->'}, expect_patch=2)
NOKEY = dict(PRBASE, title='feat(company): 企業情報の実データを検証する (#9)')
HIT = [{'issueKey': 'SOCAIAGENT-326', 'summary': 'fix(company): 企業情報の実データを検証する'}]
run('J キー無しPR→課題名の完全一致でPR確認待ち', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=NOKEY, hits=HIT, expect_patch=5)
# レビュー待ちのPRでキーが決まらないときは失敗(rc=1)にして PR 上に出す
run('K キー無しPR→一致なしは警告', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=NOKEY, hits=[{'issueKey': 'SOCAIAGENT-1', 'summary': '別の課題'}], expect_warn=True, expect_rc=1)
run('L キー無しPR→複数一致は更新せず警告', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=NOKEY, hits=HIT + [dict(HIT[0], issueKey='SOCAIAGENT-327')], expect_warn=True, expect_rc=1)
run('M キー無しPR→マージで警告(develop)', dict(ACTION='closed', PR_NUMBER='9'), (2, '処理中'), pr=dict(NOKEY, merged=True), hits=[], expect_warn=True)
JA = dict(PRBASE, title='ログイン: エラーを表示する (#9)')
run('N 日本語の分類名は落とさない(別課題に誤爆しない)', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=JA,
    hits=[{'issueKey': 'SOCAIAGENT-8', 'summary': '検索: エラーを表示する'}], expect_warn=True, expect_rc=1)
run('O 日本語の分類名が同じ課題には一致する', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=JA,
    hits=[{'issueKey': 'SOCAIAGENT-8', 'summary': 'ログイン: エラーを表示する'}], expect_patch=5)
# --- 説明欄の PR URL 節 ---
U = 'https://github.com/o/r/pull/9'
PRU = dict(PRBASE, html_url=U)
run('P 説明欄に PR URL 節を作る', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=PRU,
    expect_patch=5, expect_desc=f'本文\n\n## GitHub PR\n{U}')
run('P2 追いPRのURLを積む(前のPRを消さない)', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=PRU,
    desc='本文\n\n## GitHub PR\nhttps://github.com/o/r/pull/8',
    expect_patch=5,
    expect_desc=f'本文\n\n## GitHub PR\nhttps://github.com/o/r/pull/8\n{U}')
run('P3 節の後ろの本文を URL 行に連結しない', dict(ACTION='opened', PR_NUMBER='9'), (2, '処理中'), pr=PRU,
    desc='本文\n\n## GitHub PR\nhttps://github.com/o/r/pull/8\n追記メモ',
    expect_patch=5,
    expect_desc=f'本文\n\n## GitHub PR\nhttps://github.com/o/r/pull/8\n{U}\n追記メモ')
run('P4 同じURLを二重に積まない(PATCHしない)', dict(ACTION='synchronize', PR_NUMBER='9'), (5, 'PR確認待ち'), pr=PRU,
    desc=f'本文\n\n## GitHub PR\n{U}')
# --- 昇格PR: コミットが参照するPRにキーが無くても、ブランチ名の番号から Issue を辿る ---
PROMO = dict(PRBASE, number=100, title='Release: develop to main', base={'ref': 'main', 'sha': 'b100'}, head={'ref': 'release', 'sha': 'h100'}, merged=True)
PROMO_CHILD = [('/compare/b100...h100', {'total_commits': 1, 'commits': [{'commit': {'message': 'Merge pull request #50 from o/fix/x'}}]}),
               ('/issues/50', {'title': 'fix: 監査ログ [SOCAIAGENT-123]', 'body': '', 'pull_request': {}})]
for head, base in (('develop', 'release'), ('release', 'main')):
    promo_open = dict(PRBASE, number=100, title=f'deploy: {head} → {base}', html_url='promo-url', base={'ref': base, 'sha': 'b100'}, head={'ref': head, 'sha': 'h100'})
    # 含まれる PR の課題に昇格 PR の URL を載せ、ステータスは動かさない
    run(f'Q0 昇格PR({head}→{base})を開くと含まれるPRの課題を参照する', dict(ACTION='opened', PR_NUMBER='100'), (6, 'ステージング環境反映'),
        pr=promo_open, routes=PROMO_CHILD, desc='', expect_desc='\n\n## GitHub PR\npromo-url')
# 含まれる PR から課題が1件も見つからなければ赤くする
run('Q0b 昇格PRで課題が見つからなければ警告', dict(ACTION='opened', PR_NUMBER='100'), (6, 'ステージング環境反映'),
    pr=dict(PRBASE, number=100, title='deploy: develop → release', base={'ref': 'release', 'sha': 'b100'}, head={'ref': 'develop', 'sha': 'h100'}),
    routes=[('/compare/b100...h100', {'total_commits': 0, 'commits': []})], expect_warn=True, expect_rc=1)
run('Q 昇格PR→キー無しの子PRをブランチ名の番号から解決', dict(ACTION='closed', PR_NUMBER='100'), (6, 'ステージング環境反映'), pr=PROMO,
    routes=[('/compare/b100...h100', {'total_commits': 1, 'commits': [{'commit': {'message': 'fix: 監査ログ (#50)'}}]}),
            ('/issues/50', {'title': 'fix: 監査ログ (#50)', 'body': '', 'pull_request': {}}),
            ('/pulls/50', {'head': {'ref': 'fix/1991-audit-log'}}),
            ('/issues/1991', {'title': '[SOCAIAGENT-488] 監査ログ', 'body': ''})],
    expect_patch=4)

# 昇格PRのコミットが100件を超えても全件読む。/pulls/{n}/commits は1回100件・合計250件までで、
# 2026-11-24 の #2580(368件)では101件目以降の課題が「ステージング環境反映」のまま残った
_FILLER = [{'commit': {'message': f'chore: 雑多 {i}'}} for i in range(100)]
run('Q2 昇格PRのコミットが100件を超えても101件目の課題を拾う', dict(ACTION='closed', PR_NUMBER='100'), (6, 'ステージング環境反映'), pr=PROMO,
    routes=[('/compare/b100...h100?per_page=100&page=1', {'total_commits': 101, 'commits': _FILLER}),
            ('/compare/b100...h100?per_page=100&page=2', {'total_commits': 101, 'commits': [{'commit': {'message': 'Merge pull request #50 from o/fix/x'}}]}),
            ('/issues/50', {'title': 'fix: 監査ログ [SOCAIAGENT-123]', 'body': '', 'pull_request': {}})],
    expect_patch=4)

if FAILED:
    print('FAIL:', ', '.join(FAILED))
    sys.exit(1)
print('PASS')
