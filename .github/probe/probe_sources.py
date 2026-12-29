#!/usr/bin/env python3
"""探测用：从 GitHub 的运行环境对采集的各个来源各发一次只读请求，不重试。

不带凭据的模式（默认）做《制品采集-流水线运行与发布 设计》第 11.1 节第一步的探测：不采集、不推送、不发布、不读取任何机密。
对每个来源记下状态码、用时、字节数与限流的应答头（x-ratelimit-*、retry-after）；
另做两件隐含来源各一次：装固定版本的 Conan 2（从 PyPI 取包），取 Go 模块。
结果写成表，输出到标准输出；环境变量 GITHUB_STEP_SUMMARY 指向一个文件时，同一份表也写进去。

带令牌的模式（--with-token）做第 11.1 节第二步的探测：只对制品仓的接口 api.cnb.cool 发三个只读请求，各一次——
列出 PyPI 仓的包、列出 Conan 仓的包、取第一个包的详情。认证与组件相同：HTTP Basic，用户名固定是 cnb（不是机密），
密码是令牌，从环境变量 CNB_REGISTRY_TOKEN 读（仓库已有的机密，工作流只在这一步把它交给本程序，不新增机密）。
令牌只放在请求头里：不进命令行参数，不写进任何文件，不跟跳转（请求只发给这一个地址）。
应答的内容不打印、不保存，只记字节数，并从列包的应答里取第一个包名。
写到标准输出、运行摘要与注解里的每一段文字，写出以前先核对里面没有令牌的值与它的 Base64 写法；有的话这一段不输出，这一步以失败结束。
结果除表以外，每个请求另写成一条注解，末尾一条写结论：仓库是公开的，不登录也能经接口读到一次运行的注解（日志和摘要要登录才能看）。

用法：python3 probe_sources.py [--only 编号,编号] [--skip-install] [--install-only]
      python3 probe_sources.py --with-token [--api-base 地址]
      --api-base 只与 --with-token 一起用，只接受本机回环地址上的 http 或 https（在本机对一个假服务器核对这个模式时用）；
      不写时是组件用的 api.cnb.cool。
"""
import base64
import hashlib
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import time
import traceback
import urllib.error
import urllib.parse
import urllib.request

USER_AGENT = "ohpcd-support-sync/1.0"  # 与组件取这些来源时用的相同
CONNECT_TIMEOUT = "30"
MAX_TIME = "90"  # 每个请求最多用多少秒
PROBE_BUDGET = 9 * 60  # 请求与 git 这几步合起来最多用多少秒
TOTAL_BUDGET = 13 * 60  # 整个脚本最多用多少秒（作业的时限比它长）
CONAN_VERSION = "2.30.0"
# PyPI 上 conan 2.30.0 的 wheel 的 SHA-256（pypi.org 的接口 pypi.org/pypi/conan/2.30.0/json，2026-12-23 查到）。
# 下载到的文件与它不同就不装。
CONAN_WHEEL_SHA256 = "67a2e9a6fdc338c9bb464a247057a9c259cff3b6cd53d38cd5a3a7ee7c3e4bb6"

# 带令牌的模式（--with-token）：地址、组名与用户名与组件的默认设置相同（internal/config、internal/cnb/client.go）。
CNB_API_BASE = "https://api.cnb.cool"
CNB_GROUP = "OpenHarmonyPCDeveloper"
CNB_USER = "cnb"
CNB_AUTH_ENV = "CNB_REGISTRY_TOKEN"  # 令牌放在这个环境变量里
TOKEN_MAX_TIME = 90  # 带令牌的每个请求最多用多少秒
TOKEN_MAX_BYTES = 64 << 20  # 带令牌的每个请求最多读多少字节（与组件相同）
LOOPBACK_HOSTS = ("127.0.0.1", "::1", "localhost")

NPM_DOWNLOADS = "https://api.npmjs.org/downloads/point/last-month/"
NPM_SEARCH = "https://registry.npmjs.org/-/v1/search?text=%22%40ohos-ports%22&size=250&from=0"
GH_CONTENTS = "https://api.github.com/repos/ohos-ports/ohos-compatible-packages/contents/data"

# 编号沿用《采集的各个来源能不能从 GitHub 的运行环境连上》那份底稿里的 S1 到 S13；A1 是 AtomGit。
# S1 要访问令牌，这里只匿名请求一次：预期 401，只说明从运行环境连得上。
# S13 只在组件的核对程序里是一条规则，组件不访问；这里用一个样本地址，预期 404。
# 每一项的第四个值：False 表示只记状态，True 表示把取到的 JSON 留给后面一项用，"git" 表示用 git ls-remote。
SOURCES = [
    ("S1", "制品仓的接口（匿名，预期 401）", "https://api.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages?type=pypi&page=1&page_size=1", False),
    ("S2", "制品仓的文件列表页", "https://pypi.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages/simple/pyyaml/", False),
    ("S3", "Conan 仓的搜索接口（匿名）", "https://conan.cnb.cool/OpenHarmonyPCDeveloper/Conan/-/packages/v2/conans/search?q=*&ignorecase=True", False),
    ("S4", "npm 的搜索接口", NPM_SEARCH, True),
    ("S5", "npm 的下载量接口", None, False),
    ("S6", "GitHub 的目录接口（匿名）", GH_CONTENTS, True),
    ("S7", "GitHub 的原始文件", None, False),
    ("S8", "上游适配清单（GitHub Pages）", "https://ohos-python.github.io/ohos-python-support-list/support_list.md", False),
    ("S9", "上游适配清单的分类文件", "https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories/ai-ml.json", False),
    ("S10", "配方仓库的远端分支（GitCode，只读）", "https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git", "git"),
    ("S11", "官方配方清单", "https://harmonybrew.atomgit.com/api/formula.jws.json", False),
    ("S12", "distro 仓库的远端分支（GitCode，只读）", "https://gitcode.com/OpenHarmonyPCDeveloper/distro.git", "git"),
    ("S13", "raw.atomgit.com（样本地址，预期 404）", "https://raw.atomgit.com/OpenHarmonyPCDeveloper/distro/blobs/0123456789abcdef0123456789abcdef01234567/manifest.json", False),
    ("A1", "distro 仓库的远端分支（AtomGit，只读）", "https://atomgit.com/OpenHarmonyPCDeveloper/distro.git", "git"),
]

T0 = time.time()
rows = []


def left(budget):
    return budget - (time.time() - T0)


def rate_limit_headers(text):
    """从应答头的文本里取限流相关的几项（最后一个应答的）。"""
    found = {}
    for block in text.replace("\r\n", "\n").split("\n\n"):
        all_lines = block.split("\n")
        if not all_lines or not all_lines[0].lower().startswith("http/"):
            continue
        found = {}
        for line in all_lines[1:]:
            if ":" not in line:
                continue
            k, _, v = line.partition(":")
            k = k.strip().lower()
            if k.startswith("x-ratelimit") or k == "retry-after":
                found[k] = v.strip()
    return found


def header_cell(heads):
    return " ".join("%s=%s" % (k, v) for k, v in sorted(heads.items())) or "（没有）"


def http(sid, title, url, tmp, keep_body):
    hdr, body = tmp / (sid + ".headers"), tmp / (sid + ".body")
    limit = int(min(int(MAX_TIME), max(10, left(PROBE_BUDGET))))
    cmd = ["curl", "--silent", "--show-error", "--location", "--max-redirs", "3", "--request", "GET",
           "--user-agent", USER_AGENT, "--connect-timeout", CONNECT_TIMEOUT, "--max-time", str(limit),
           "--dump-header", str(hdr), "--output", str(body), "--write-out", "%{json}", url]
    t0 = time.time()
    try:
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=limit + 20)
    except subprocess.TimeoutExpired:
        rows.append([sid, title, "超时", "%.1f" % (time.time() - t0), "", "", "超过 %d 秒" % limit])
        return None
    try:
        info = json.loads(p.stdout)
    except json.JSONDecodeError:
        info = {}
    status = info.get("response_code") or 0
    note = []
    if p.returncode != 0:
        note.append("curl 退出码 %d：%s" % (p.returncode, (p.stderr.strip() or info.get("errormsg", ""))[:160]))
    if info.get("num_redirects"):
        note.append("跟了 %s 次跳转" % info["num_redirects"])
    if info.get("remote_ip"):
        note.append("对端 %s" % info["remote_ip"])
    heads = rate_limit_headers(hdr.read_text(encoding="utf-8", errors="replace")) if hdr.exists() else {}
    rows.append([sid, title, str(status), "%.2f" % float(info.get("time_total") or 0),
                 str(info.get("size_download") or 0), header_cell(heads), "；".join(note) or ""])
    if not (keep_body and status == 200):
        return None
    try:
        return json.loads(body.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


def git_ls(sid, title, url):
    limit = int(min(int(MAX_TIME), max(10, left(PROBE_BUDGET))))
    t0 = time.time()
    env = dict(os.environ, GIT_TERMINAL_PROMPT="0", GIT_ASKPASS="true")
    try:
        p = subprocess.run(["git", "ls-remote", "--heads", url], capture_output=True, text=True, timeout=limit + 10, env=env)
    except subprocess.TimeoutExpired:
        rows.append([sid, title, "超时", "%.1f" % (time.time() - t0), "", "", "超过 %d 秒" % limit])
        return
    refs = [line.split("\t") for line in p.stdout.splitlines() if "\t" in line]
    if p.returncode == 0:
        state, note = "列出 %d 个分支" % len(refs), ""
    else:
        state, note = "失败", "退出码 %d：%s" % (p.returncode, p.stderr.strip().replace("\n", " ")[:200])
    sample = "、".join(r[1].replace("refs/heads/", "") for r in refs[:6])
    rows.append([sid, title, state, "%.2f" % (time.time() - t0), "", "", "；".join(x for x in (note, sample) if x)])


def run(name, cmd, timeout, cwd=None, env=None):
    """运行一条命令，返回 [名称, 结果, 用时, 说明, 输出的全文]。"""
    limit = int(min(timeout, max(5, left(TOTAL_BUDGET))))
    t0 = time.time()
    try:
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=limit, cwd=cwd, env=env)
    except subprocess.TimeoutExpired:
        return [name, "超时", "%.1f" % (time.time() - t0), "超过 %d 秒" % limit, ""]
    except OSError as e:  # 命令不存在等
        return [name, "没有做成", "%.1f" % (time.time() - t0), str(e)[:200], ""]
    out = (p.stderr.strip() + ("\n" if p.stderr.strip() and p.stdout.strip() else "") + p.stdout.strip())
    return [name, "成功" if p.returncode == 0 else "失败（退出码 %d）" % p.returncode, "%.1f" % (time.time() - t0),
            out.replace("\n", " | ")[-300:], out]


def conan(tmp):
    # 装进一个单独的目录（pip 的 --target），不动运行环境自己的 Python。
    # 取一次（连同它依赖的包），核对 conan 自己那一个文件的摘要，然后只从取到的这些文件里装。
    out = []
    pip = [sys.executable, "-m", "pip"]
    pkg, site = tmp / "pkg", tmp / "site"
    env = dict(os.environ, PIP_DISABLE_PIP_VERSION_CHECK="1")
    out.append(run("从 PyPI 取 conan %s 和它依赖的包" % CONAN_VERSION,
                   pip + ["download", "--dest", str(pkg), "conan==" + CONAN_VERSION], 240, env=env))
    wheels = sorted(pkg.glob("conan-*.whl")) if pkg.exists() else []
    if not wheels:
        out.append(["核对安装包的摘要", "没有做成", "0.0", "没有取到 conan 的 wheel 文件", ""])
        return out
    digest = hashlib.sha256(wheels[0].read_bytes()).hexdigest()
    out.append(["核对 conan 安装包的 SHA-256", "相同" if digest == CONAN_WHEEL_SHA256 else "不同", "0.0",
                "%s，SHA-256 是 %s；取到的文件共 %d 个" % (wheels[0].name, digest, len(list(pkg.iterdir()))), ""])
    if digest != CONAN_WHEEL_SHA256:
        out.append(["安装 Conan", "没有做", "0.0", "安装包的摘要与 PyPI 上公布的不同，不装", ""])
        return out
    out.append(run("安装（只从取到的这些文件里装）", pip + ["install", "--no-index", "--find-links", str(pkg), "--target", str(site), "conan==" + CONAN_VERSION], 180, env=env))
    out.append(run("conan --version", [sys.executable, "-c", "import sys; from conans.conan import main; sys.exit(main(sys.argv[1:]))", "--version"], 60,
                   env=dict(os.environ, PYTHONPATH=str(site))))
    out.append(run("装了哪些版本（pip freeze --path）", pip + ["freeze", "--path", str(site)], 60))
    return out


def go_modules(repo, tmp):
    out = []
    g = shutil.which("go")
    if not g:
        out.append(["取 Go 模块", "没有做成", "0.0", "运行环境里没有装 Go", ""])
        return out
    # 前两条在模块目录以外运行：在模块目录里运行任何 go 命令都可能先换成 go.mod 要求的工具链。
    out.append(run("运行环境里的 Go", [g, "version"], 30, cwd=str(tmp)))
    out.append(run("运行环境里的 GOPROXY、GOSUMDB、GOTOOLCHAIN", [g, "env", "GOPROXY", "GOSUMDB", "GOTOOLCHAIN"], 30, cwd=str(tmp)))
    out.append(run("取 Go 模块（go mod download）", [g, "mod", "download"], 420, cwd=str(repo)))
    out.append(run("在这一个模块里用的 Go 的版本", [g, "env", "GOVERSION"], 120, cwd=str(repo)))
    n = run("模块的个数（go list -m all）", [g, "list", "-m", "all"], 180, cwd=str(repo))
    if n[1] == "成功":
        n[3] = "%d 行" % len([x for x in n[4].splitlines() if x.strip()])
    out.append(n)
    out.append(run("模块缓存的大小（MB）", ["du", "-sm", subprocess.run([g, "env", "GOMODCACHE"], capture_output=True, text=True, cwd=str(tmp)).stdout.strip()], 60))
    return out


def table(head, body):
    def cell(v):
        return str(v).replace("|", "\\|").replace("\n", " ")

    return "\n".join(["| " + " | ".join(head) + " |", "|" + "---|" * len(head)]
                     + ["| " + " | ".join(cell(c) for c in r) + " |" for r in body])


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None  # 不跟跳转：带令牌的请求只发给这一个地址，3xx 的应答照常交给调用方记下


def token_forms(token):
    """令牌可能以哪几种写法出现在文字里：原值，以及它与「cnb:令牌」（认证头里的写法）各自的 Base64。"""
    forms = []
    for raw in (token, CNB_USER + ":" + token):
        b64 = base64.b64encode(raw.encode("utf-8")).decode("ascii")
        forms += [raw, b64, b64.rstrip("=")]
    return forms


class Output:
    """带令牌的模式写到外面的文字都经过这里。每一段先核对里面没有令牌的值与它的 Base64 写法，有就不输出这一段，记一次。"""

    def __init__(self, token):
        self.forms = token_forms(token) if token else []
        self.summary = os.environ.get("GITHUB_STEP_SUMMARY")
        self.leaks = 0

    def clean(self, text):
        if any(f in text for f in self.forms):
            self.leaks += 1
            return "（这一段文字里有令牌或它的 Base64 写法，没有输出）"
        return text

    def write(self, text):
        text = self.clean(text)
        print(text)
        if self.summary:
            with open(self.summary, "a", encoding="utf-8") as f:
                f.write(text + "\n")

    def annotate(self, level, title, body):
        def esc(s, props=False):
            s = s.replace("%", "%25").replace("\r", "%0D").replace("\n", "%0A")
            return s.replace(":", "%3A").replace(",", "%2C") if props else s

        print("::%s title=%s::%s" % (level, esc(self.clean(title), True), esc(self.clean(body))))


def token_get(url, token, keep_body):
    """带令牌发一个 GET 请求。令牌只放进请求头；正文只数有多少字节，keep_body 时留在内存里给调用方取包名，不写进任何文件。
    返回 {state, secs, size, heads, note, ok, body}：state 是状态码，或者「失败」「超时」；ok 表示得到了完整的 2xx 应答。"""
    t0 = time.monotonic()
    auth = base64.b64encode((CNB_USER + ":" + token).encode("utf-8")).decode("ascii")
    req = urllib.request.Request(url, headers={"Authorization": "Basic " + auth, "User-Agent": USER_AGENT}, method="GET")
    try:
        resp = urllib.request.build_opener(NoRedirect()).open(req, timeout=int(CONNECT_TIMEOUT))
    except urllib.error.HTTPError as e:  # 不是 2xx 的应答也有状态码、应答头与正文
        resp = e
    except Exception as e:  # 连不上、超时、TLS 出错等
        return {"state": "失败", "secs": time.monotonic() - t0, "size": 0, "heads": {}, "note": "没有拿到应答：%s" % str(e)[:160],
                "ok": False, "body": None}
    with resp:
        code = getattr(resp, "status", None) or getattr(resp, "code", 0)
        heads = {k.lower(): v for k, v in resp.headers.items()
                 if k.lower().startswith("x-ratelimit") or k.lower() == "retry-after"}
        body, size, note, ok = (bytearray() if keep_body else None), 0, [], 200 <= code < 300
        try:
            while True:
                chunk = resp.read(65536)
                if not chunk:
                    break
                size += len(chunk)
                if body is not None and len(body) <= 4 << 20:
                    body += chunk
                if size >= TOKEN_MAX_BYTES:
                    note.append("读到 %d 字节就停了" % size)
                    break
                if time.monotonic() - t0 > TOKEN_MAX_TIME:
                    note.append("超过 %d 秒，没有读完" % TOKEN_MAX_TIME)
                    return {"state": "超时", "secs": time.monotonic() - t0, "size": size, "heads": heads, "note": "；".join(note),
                            "ok": False, "body": None}
        except Exception as e:  # 读应答时出错（连接被重置、分块传输没有传完等）：状态码照常记下，这一次不算成功
            note.append("读应答时出错：%s" % str(e)[:160])
            ok = False
        # 应答头写了 Content-Length、正文却没有传完就断开时，http.client 不报错，只是把没读到的字节数留在 resp.length 里。
        # 读到头以后它不是 0，就是应答没有读完（停下来时还没有读完的也一样），同样不算成功。
        if resp.length:
            note.append("应答没有读完：应答头说正文有 %d 字节，收到 %d 字节" % (size + resp.length, size))
            ok = False
    if not ok and not note:
        note.append(explain(code))
    return {"state": str(code), "secs": time.monotonic() - t0, "size": size, "heads": heads, "note": "；".join(note),
            "ok": ok, "body": bytes(body) if body is not None else None}


def explain(code):
    if code == 401:
        return "没有通过认证：令牌已过期或不正确（401）"
    if code == 403:
        return "没有通过认证：令牌已过期或不正确，或者这枚令牌没有权限（403）"
    if code == 429:
        return "请求太多，被限流（429）"
    if 300 <= code < 400:
        return "接口要求跳转到别的地址，没有跟（令牌只发给这一个地址）"
    if code >= 500:
        return "接口出错（%d）" % code
    return "不是 2xx（%d）" % code


def first_package_name(body):
    """从列包应答的正文里取第一个包名。应答的形式与组件读取的相同：一个列表，或者带 results、data、items 之一的对象。"""
    try:
        v = json.loads(body)
    except ValueError:
        return None
    items = v if isinstance(v, list) else None
    if isinstance(v, dict):
        for key in ("results", "data", "items"):
            if isinstance(v.get(key), list):
                items = v[key]
                break
    for it in items or []:
        if isinstance(it, dict) and isinstance(it.get("name"), str) and it["name"]:
            return it["name"]
    return None


def check_api_base(api_base):
    u = urllib.parse.urlsplit(api_base)
    if u.scheme not in ("http", "https") or (u.hostname or "").lower() not in LOOPBACK_HOSTS:
        return "--api-base 只接受本机回环地址上的 http 或 https 地址（%s），令牌不发给别的地址" % "、".join(LOOPBACK_HOSTS)
    return None


def describe(r):
    """一个请求的结果写成一句话（注解用）。"""
    text = "状态码 %s；用时 %.2f 秒；字节数 %d；限流的应答头 %s" % (r["state"], r["secs"], r["size"], header_cell(r["heads"]))
    return text + ("；" + r["note"] if r["note"] else "")


TITLE = "制品仓的接口：带令牌的只读请求（各一次、不重试）"
ANNOTATION = "探测（带令牌）"


def probe_with_token(api_base):
    token = os.environ.get(CNB_AUTH_ENV, "")
    # 先看机密里有没有令牌，再登记令牌的几种写法：机密只有空白时，空白本身不能当成令牌的值去核对，
    # 否则每一段带空格或换行的说明都会被换成「没有输出」。
    if not token.strip():
        text = "机密里没有令牌，这一步没有做（仓库的机密 %s 是空的；不带凭据的那一步不受影响）。" % CNB_AUTH_ENV
        out = Output("")
        out.write("## " + TITLE + "\n\n" + text)
        out.annotate("error", ANNOTATION + "：结论", text)
        return 1
    out = Output(token)
    t0 = time.time()
    try:
        rows, name, base = [], None, (api_base or CNB_API_BASE).rstrip("/") + "/" + CNB_GROUP
        plans = [("列出 PyPI 仓的包", "/pypi/-/packages?type=pypi&page=1&page_size=1", True),
                 ("列出 Conan 仓的包", "/Conan/-/packages?type=conan&page=1&page_size=1", False)]
        for title, path, keep in plans:
            r = token_get(base + path, token, keep)
            r["title"] = title
            rows.append(r)
            out.annotate("notice", ANNOTATION + "：" + title, describe(r))
            if keep and r["ok"]:
                name = first_package_name(r["body"])
        if name:
            r = token_get(base + "/pypi/-/packages/pypi/" + urllib.parse.quote(name, safe=""), token, False)
            r["title"] = "取一个包的详情：" + name
        else:
            r = {"state": "没有做", "secs": 0, "size": 0, "heads": {}, "ok": False, "note": "列包的请求没有得到 2xx，或者应答里没有包名"}
            r["title"] = "取一个包的详情"
        rows.append(r)
        out.annotate("notice", ANNOTATION + "：" + r["title"], describe(r))
    except Exception:
        # 出错时的回溯也先核对：里面有令牌或它的 Base64 写法就不输出。
        text = traceback.format_exc()
        if any(f in text for f in out.forms):
            out.leaks += 1
            text = "（回溯里有令牌或它的 Base64 写法，没有输出）"
        out.write("## " + TITLE + "\n\n出错了，这一步没有做完：\n\n```\n" + text + "\n```")
        out.annotate("error", ANNOTATION + "：结论", "出错了，这一步没有做完，见这一步的日志与摘要。")
        return 1
    ok = sum(1 for r in rows if r["ok"])
    sent = [r for r in rows if r["state"] != "没有做"]
    reasons = []
    if ok < len(rows):
        reasons.append("%d 个请求没有得到 2xx 或者没有做（%s）" % (len(rows) - ok, "、".join("%s 是 %s" % (r["title"], r["state"]) for r in rows if not r["ok"])))
    if out.leaks:
        reasons.append("有 %d 段文字里疑似有令牌，没有输出" % out.leaks)
    total = "合计：带令牌的请求 %d 个，得到 2xx 的 %d 个" % (len(sent), ok)
    total += ("；另有 %d 个没有做" % (len(rows) - len(sent)) if len(sent) < len(rows) else "") + "；这一步用时 %.1f 秒。" % (time.time() - t0)
    out.write("\n".join(["## " + TITLE, "",
                          table(["请求", "状态码", "用时（秒）", "字节数", "限流的应答头", "说明"],
                                [[r["title"], r["state"], "%.2f" % r["secs"], r["size"], header_cell(r["heads"]), r["note"]] for r in rows]),
                          "", total + "".join(" " + x + "。" for x in reasons)]))
    out.annotate("notice" if not reasons else "error", ANNOTATION + "：结论", total + "".join(" " + x + "。" for x in reasons))
    return 0 if not reasons else 1


def main():
    only, skip_install, install_only, with_token, api_base, args = set(), False, False, False, None, sys.argv[1:]
    while args:
        a = args.pop(0)
        if a == "--only":
            only = set(args.pop(0).split(","))
        elif a == "--skip-install":
            skip_install = True
        elif a == "--install-only":
            install_only = True
        elif a == "--with-token":
            with_token = True
        elif a == "--api-base":
            api_base = args.pop(0)
    if with_token or api_base is not None:
        problem = None
        if not with_token:
            problem = "--api-base 只与 --with-token 一起用"
        elif only or skip_install or install_only:
            problem = "--with-token 不与 --only、--skip-install、--install-only 一起用"
        elif api_base is not None:
            problem = check_api_base(api_base)
        if problem:
            print("用法：" + problem, file=sys.stderr)
            return 2
        return probe_with_token(api_base)
    tmp = pathlib.Path(tempfile.mkdtemp(prefix="probe-"))
    first = {}
    for sid, title, url, mode in ([] if install_only else SOURCES):
        if only and sid not in only:
            continue
        if left(PROBE_BUDGET) <= 10:
            rows.append([sid, title, "没有做", "", "", "", "请求这一部分的时间用完了"])
            continue
        if mode == "git":
            git_ls(sid, title, url)
            continue
        if url is None:  # S5 用 S4 取到的第一个包名；S7 用 S6 取到的第一个文件
            name = None
            if sid == "S5" and first.get("S4"):
                name = (first["S4"].get("objects") or [{}])[0].get("package", {}).get("name")
                url = NPM_DOWNLOADS + urllib.parse.quote(name, safe="") if name else None
            if sid == "S7" and first.get("S6"):
                url = next((e.get("download_url") for e in first["S6"] if isinstance(e, dict) and e.get("type") == "file"), None)
                name = url.rsplit("/", 1)[-1] if url else None
            if not url:
                rows.append([sid, title, "没有做", "", "", "", "前一步没有取到包名或文件名"])
                continue
            title = "%s：%s" % (title, name)
        data = http(sid, title, url, tmp, mode is True)
        if data is not None:
            first[sid] = data
    out = ["## 采集的各个来源：各一次只读请求（不重试、不带凭据）", "",
           table(["编号", "来源", "状态", "用时（秒）", "取到的字节数", "限流的应答头", "说明"], rows), ""]
    inst = []
    if not only and not skip_install:
        inst += conan(tmp)
        inst += go_modules(pathlib.Path(__file__).resolve().parents[2], tmp)
        out += ["## 两件隐含的来源：各做一次", "", table(["步骤", "结果", "用时（秒）", "说明"], [r[:4] for r in inst]), ""]
    ok = sum(1 for r in rows if r[2][:1] in ("2", "3") or r[2].startswith("列出"))
    out.append("合计：HTTP 与 git 共 %d 项，得到 2xx、3xx 或列出分支的 %d 项；脚本用时 %.0f 秒。" % (len(rows), ok, time.time() - T0))
    text = "\n".join(out)
    print(text)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as f:
            f.write(text + "\n")
    shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
