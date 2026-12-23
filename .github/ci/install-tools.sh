#!/bin/bash
# 给持续集成装三个检查用的工具：shellcheck、actionlint、gitleaks。版本与 SHA-256 写死在这里，
# 下载以后先核对 SHA-256，对不上就停下。装好的程序放进指定的目录，调用的一方把它加进 PATH。
#   install-tools.sh <目标目录>
set -euo pipefail

[ $# -eq 1 ] || { echo "用法：install-tools.sh <目标目录>" >&2; exit 2; }
dest=$1
mkdir -p "$dest"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

# install_tool <名字> <下载地址> <SHA-256> <压缩包里程序的路径>
install_tool() {
	local name=$1 url=$2 sha=$3 member=$4
	curl -fsSL --retry 3 --connect-timeout 20 -o "$work/$name.archive" "$url"
	echo "$sha  $work/$name.archive" | sha256sum --check --strict - >/dev/null
	tar -xf "$work/$name.archive" -C "$work" "$member"
	mv "$work/$member" "$dest/$name"
	chmod 755 "$dest/$name"
}

install_tool shellcheck \
	https://github.com/koalaman/shellcheck/releases/download/v0.12.0/shellcheck-v0.12.0.linux.x86_64.tar.xz \
	28827970d4166f58329182a0593f506ea54b40e34f18414ff43392baff9dc754 \
	shellcheck-v0.12.0/shellcheck
install_tool actionlint \
	https://github.com/rhysd/actionlint/releases/download/v1.7.12/actionlint_1.7.12_linux_amd64.tar.gz \
	8aca8db96f1b94770f1b0d72b6dddcb1ebb8123cb3712530b08cc387b349a3d8 \
	actionlint
install_tool gitleaks \
	https://github.com/gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_x64.tar.gz \
	551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb \
	gitleaks

for tool in shellcheck actionlint gitleaks; do
	"$dest/$tool" --version | head -n 1
done
