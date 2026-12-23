#!/usr/bin/env python3
"""按固定的版本写出带 SHA-256 的 pip 清单，流水线用它装 Conan 2（《制品采集-流水线运行与发布 设计》第 4.3 节）。

用法：python3 tools/conan_requirements.py <包名>==<版本> [<包名>==<版本> …] > .github/publish/requirements-conan.txt

每个包的 SHA-256 取自 PyPI 的接口（https://pypi.org/pypi/<包名>/<版本>/json）：列出这一个版本的全部 wheel。
运行机的 Python 版本不同时装到的 wheel 也不同，所以全部列出；装的时候带 --only-binary=:all:，不会装源码包。
更新 Conan 的版本时：先不带摘要取一次，看清装到哪些版本（pip download conan==<新版本>，再对取到的每个包各查一次接口），
把要固定的「包名==版本」全部作为参数运行本脚本，重新生成清单。
"""
import datetime
import json
import re
import sys
import urllib.parse
import urllib.request

INDEX = "https://pypi.org/pypi"
NAME_VERSION = re.compile(r"^([A-Za-z0-9][A-Za-z0-9._-]*)==([A-Za-z0-9][A-Za-z0-9.+!-]*)$")


def wheels(name, version, timeout=60):
    """取这一个版本在 PyPI 上的全部 wheel：文件名、SHA-256。接口给的不是要的包或版本时报错。"""
    url = f"{INDEX}/{urllib.parse.quote(name, safe='')}/{urllib.parse.quote(version, safe='')}/json"
    req = urllib.request.Request(url, headers={"User-Agent": "ohpcd-artifacts-requirements/1.0", "Accept": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        data = json.load(resp)
    info = data["info"]
    if info["name"].lower() != name.lower() or info["version"] != version:
        raise SystemExit(f"{name}=={version}：接口返回的是 {info['name']}=={info['version']}")
    found = sorted((f["filename"], f["digests"]["sha256"]) for f in data["urls"] if f["packagetype"] == "bdist_wheel")
    if not found:
        raise SystemExit(f"{name}=={version}：PyPI 上这一个版本没有 wheel")
    return found


def requirements(pins, today):
    """按「包名==版本」的清单写出 pip 清单的文字。pins 是 (包名, 版本, [(文件名, SHA-256) …])。"""
    lines = [
        "# Conan 2 与它依赖的包：版本与 SHA-256 都固定（《制品采集-流水线运行与发布 设计》第 4.3 节）。",
        f"# 由 tools/conan_requirements.py 按 PyPI 的接口生成（{today}）：每个包列出这一个版本的全部 wheel。",
        "# 装的时候带 --require-hashes（清单里有 --hash 时 pip 自己会带上）与 --only-binary=:all:，摘要对不上就不装。",
    ]
    for name, version, files in pins:
        hashes = [f"    --hash=sha256:{digest}" for _, digest in files]
        lines.append(f"{name}=={version} \\\n" + " \\\n".join(hashes))
    return "\n".join(lines) + "\n"


def main(argv):
    if not argv:
        sys.stderr.write(__doc__)
        return 2
    pins = []
    for arg in argv:
        m = NAME_VERSION.match(arg)
        if not m:
            raise SystemExit(f"参数要写成「包名==版本」：{arg}")
        pins.append((m.group(1), m.group(2), wheels(m.group(1), m.group(2))))
    sys.stdout.write(requirements(pins, datetime.date.today().isoformat()))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
