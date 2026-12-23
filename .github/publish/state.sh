#!/bin/bash
# 流水线里存状态与恢复状态（《制品采集-流水线运行与发布 设计》第 4.2 节第 2 步）。由工作流 publish.yml 调用；
# 实际的活在组件程序里（ohpcd-artifacts state save、state restore），这里只定次序与取舍。
#
#   state.sh restore <数据目录> <组件程序> <缓存里的状态包> <上一期下载到的目录> <上一期的标签> <结果文件>
#   state.sh save    <数据目录> <组件程序> <输出的状态包> <这一期的标签> <运行编号>
#
# restore 按次序试两个来源，都没有就按冷启动处理（数据目录是空的）：
#   1. Actions 缓存里的状态包（上一次成功的运行存的，不管那一次建没建 Release）：核对不过就丢开它，改试下一个来源；
#   2. 上一期 Release 里的状态附件（由工作流先下载、用 contractcheck check-state 核对过）：核对不过时停下并报错，
#      不按冷启动处理——已发布的 Release 里有损坏的东西，要让运行失败、让人看到，不能悄悄丢掉以前的采集记录。
# 两个来源里的状态包，组件程序都会逐个核对包里的文件与包里的说明文件（没有损坏），后者还核对它就是这一期留下的。
# 「缓存里的状态包」「上一期下载到的目录」「上一期的标签」没有时都写成「-」。
# 结果写进 <结果文件>（GitHub 的输出文件）：cold_start=true|false、state_source=cache|release|none。
# 说明写到标准输出（工作流把它加进运行的摘要）。
#
# save 把数据目录里的状态存成 <输出的状态包>；这一次运行拿到的凭据的值出现在里面时不存（组件程序 state save 报错）。
set -euo pipefail

usage() {
	echo "用法：state.sh restore <数据目录> <组件程序> <缓存里的状态包> <上一期下载到的目录> <上一期的标签> <结果文件>" >&2
	echo "      state.sh save <数据目录> <组件程序> <输出的状态包> <这一期的标签> <运行编号>" >&2
	exit 2
}

[ $# -ge 1 ] || usage
action=$1
shift

case $action in
restore)
	[ $# -eq 6 ] || usage
	data=$1
	bin=$2
	cache=$3
	previous=$4
	tag=$5
	out=$6
	[ -x "$bin" ] || { echo "没有组件程序 $bin" >&2; exit 1; }

	# clear 把数据目录里恢复到一半的东西清掉：换下一个来源以前数据目录要是空的。
	clear() {
		if [ -d "$data" ]; then
			find "$data" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
		fi
	}
	# try 取回一个状态包：组件程序核对不过、或者表结构版本比程序新（它按冷启动处理）时都算没取到。
	try() {
		local result
		if ! result="$("$bin" state restore --data-dir "$data" "$@" 2>&1)"; then
			echo "取回状态没有成功：$result"
			clear
			return 1
		fi
		case $result in
			*'"restored":true'*) return 0 ;;
		esac
		echo "没有取回状态：$result"
		clear
		return 1
	}

	source=none
	cold=true
	if [ "$cache" != "-" ] && [ -s "$cache" ]; then
		if try --in "$cache"; then
			source=cache
			cold=false
		else
			echo "缓存里的状态核对不过，改取上一期 Release 里的。"
		fi
	fi
	if [ "$cold" = true ] && [ "$tag" != "-" ] && [ "$previous" != "-" ] && [ -s "$previous/state.tar.gz" ]; then
		if try --in "$previous/state.tar.gz" --expect-tag "$tag"; then
			source=release
			cold=false
		else
			echo "上一期 Release（$tag）里的状态附件核对不过。已发布的 Release 里有损坏的东西，这一次运行停下，不按冷启动处理。" >&2
			exit 1
		fi
	fi
	case $source in
		cache) echo "### 状态：取回了缓存里的状态（上一次成功的运行留下的）" ;;
		release) echo "### 状态：取回了上一期 Release（$tag）里的状态附件" ;;
		none) echo "### 状态：缓存里没有状态，仓库里也没有带状态附件的 Release，这一次运行按冷启动处理" ;;
	esac
	{
		echo "cold_start=$cold"
		echo "state_source=$source"
	} >> "$out"
	;;
save)
	[ $# -eq 5 ] || usage
	data=$1
	bin=$2
	file=$3
	tag=$4
	run_id=$5
	[ -x "$bin" ] || { echo "没有组件程序 $bin" >&2; exit 1; }
	mkdir -p "$(dirname "$file")"
	args=(state save --data-dir "$data" --out "$file")
	[ "$tag" = "-" ] || args+=(--tag "$tag")
	[ "$run_id" = "-" ] || args+=(--run-id "$run_id")
	result="$("$bin" "${args[@]}")"
	{
		echo "### 状态：已存（$(basename "$file")，$(wc -c < "$file") 字节，这一期的标签 $tag）"
		echo '```'
		echo "$result"
		echo '```'
	} | sed -E 's/"sha256": *"[0-9a-f]{64}"/"sha256":"…"/g'
	;;
*)
	usage
	;;
esac
