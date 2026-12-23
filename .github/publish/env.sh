#!/bin/bash
# 流水线里采集的第二步「准备环境」（《制品采集-流水线运行与发布 设计》第 4.2 节第 3 步、第 4.3 节）。由工作流 publish.yml 调用。
#
#   env.sh conan-install <安装目录> <带摘要的清单>
#   env.sh conan-remote  <安装目录> <Conan 的配置目录> <制品仓在 conan 里的名字> <制品仓的地址>
#   env.sh config        <设置文件> <临时目录> <安装目录>
#
# conan-install 在 <安装目录>/venv 里建一个虚拟环境，只按 <带摘要的清单> 装 Conan 2。清单里每个包的版本与它全部 wheel 的
#   SHA-256 都写明（清单由 tools/conan_requirements.py 按 PyPI 的接口生成），pip 逐个核对，对不上就不装；只装 wheel，
#   不装源码包；只从 PyPI 这一个源取。装完核对 conan 报的版本就是清单里写的那一个，不同时不往下做。
# conan-remote 在 Conan 的配置目录里登记制品仓，不登录（conan list 用的搜索接口匿名可用，《设计》第 8.6 节）。
#   已经有同名、同地址的条目时不改；有同名而地址不同的条目时改成给出的地址。CONAN_HOME 只在这里设置，
#   以后运行组件的步骤要自己带上它（组件列包以前先检查这个变量）。
# config 写流水线用的设置文件：不写平台的数据库（platform.write 为假）、不推送（export.push 为假），Conan 的程序与
#   brew 配方仓库检出的位置写成这里给出的目录；其余的项（制品仓接口与文件列表页的地址、支持列表的几个公开地址、
#   brew 配方仓库的地址）取组件的默认值。brew 配方仓库由组件的 brew 子命令自己检出，这里不另外克隆。
#   <临时目录> 下用到这几个目录：brew-repo（配方仓库的检出）、data（数据目录）、distro 与 distro-data（export 用的两个目录）。
# 说明写到标准输出（工作流把它加进运行的摘要）。pip 的输出写在 <安装目录>/pip.log 里，装不上时把它的末尾写出来。
set -euo pipefail

usage() {
	echo "用法：env.sh conan-install <安装目录> <带摘要的清单>" >&2
	echo "      env.sh conan-remote <安装目录> <Conan 的配置目录> <制品仓在 conan 里的名字> <制品仓的地址>" >&2
	echo "      env.sh config <设置文件> <临时目录> <安装目录>" >&2
	exit 2
}

[ $# -ge 1 ] || usage
action=$1
shift

case $action in
conan-install)
	[ $# -eq 2 ] || usage
	dir=$1
	req=$2
	if [ ! -f "$req" ]; then
		echo "找不到带摘要的清单：$req" >&2
		exit 1
	fi
	want="$(sed -n 's/^conan==\([^ ]*\).*/\1/p' "$req")"
	if [ -z "$want" ]; then
		echo "带摘要的清单里没有「conan==<版本>」这一行：$req" >&2
		exit 1
	fi
	packages="$(grep -c -E '^[A-Za-z0-9][A-Za-z0-9._-]*==' "$req")"
	mkdir -p "$dir"
	python3 -m venv "$dir/venv"
	if ! "$dir/venv/bin/python" -m pip install --disable-pip-version-check --no-cache-dir --only-binary=:all: \
		--require-hashes --index-url https://pypi.org/simple --requirement "$req" >"$dir/pip.log" 2>&1; then
		echo "按带摘要的清单装 Conan 没有成功。pip 输出的末尾：" >&2
		tail -n 20 "$dir/pip.log" >&2
		exit 1
	fi
	got="$("$dir/venv/bin/conan" --version)"
	if [ "$got" != "Conan version $want" ]; then
		echo "装上的 Conan 报的是「$got」，带摘要的清单里写的是 $want：不往下做。" >&2
		exit 1
	fi
	echo "Conan：$got。按带摘要的清单装在虚拟环境里（$packages 个包，每个文件的 SHA-256 都核对过）。"
	;;
conan-remote)
	[ $# -eq 4 ] || usage
	dir=$1
	home=$2
	name=$3
	url=$4
	conan="$dir/venv/bin/conan"
	mkdir -p "$home"
	current="$(CONAN_HOME="$home" "$conan" remote list | awk -v key="$name:" '$1 == key { print $2 }')"
	case $current in
	"$url")
		echo "制品仓 $name 已经登记，地址不变（不登录）。"
		;;
	"")
		CONAN_HOME="$home" "$conan" remote add "$name" "$url"
		echo "登记制品仓 $name（不登录）。"
		;;
	*)
		CONAN_HOME="$home" "$conan" remote add --force "$name" "$url"
		echo "制品仓 $name 原来登记的地址与给出的不同，已改成给出的地址（不登录）。"
		;;
	esac
	;;
config)
	[ $# -eq 3 ] || usage
	out=$1
	tmp=$2
	dir=$3
	mkdir -p "$(dirname "$out")"
	cat >"$out" <<EOF
# 流水线用的设置文件，由 .github/publish/env.sh config 写出。只写与组件默认值不同的项。
# 凭据不写在这里：组件运行时从环境变量读。
platform:
  write: false
conan:
  binary: "$dir/venv/bin/conan"
  remote: ohpcd
brew:
  repo_dir: "$tmp/brew-repo"
  out_path: "$tmp/data/brew-manifest.json"
export:
  push: false
  distro_dir: "$tmp/distro"
  checkout_dir: "$tmp/distro-data"
EOF
	echo "设置文件已写出：$out（不写平台的数据库，不推送）。"
	;;
*)
	usage
	;;
esac
