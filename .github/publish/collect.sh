#!/bin/bash
# 流水线里采集的第三步：依次运行组件的各个子命令（《制品采集-流水线运行与发布 设计》第 4.2 节第 4 步、第 10.1 节）。
# 由工作流 publish.yml 调用。这里只定次序与取舍；判断哪几件事今天还没有运行、采集本身都在组件程序里。
#
#   collect.sh run <组件程序> <临时目录> <设置文件> <输出文件> [要运行的几件事]
#
# <临时目录> 下用到三个目录：data（数据目录）、run（运行目录）、out（每件事的输出）。每件事写到标准输出的 JSON 存成
#   out/<事名>.json，写到标准错误的日志存成 out/<事名>.log；registry 的输出 out/registry.json 留给生成数据包那一步用。
# <输出文件> 是 GitHub 的输出文件，写出 jobs（这一次运行了哪几件，逗号分隔）与 token_failed（true 或 false）。
# 最后一个参数是手动运行时指定的几件事（逗号分隔）。不给时全部运行：手动运行没有指定要运行哪几件（《设计》第 10.1 节）。
#   写成「-」时按天判断（定时的运行用它；ohpcd-artifacts due）：每一件事今天（世界时）还没有成功运行过才运行，
#   组件的库里还没有成功的记录时全部运行。所以一天里第一次成功的定时运行把四件事都做完，之后的几次都什么也不运行。
# 依次运行 registry、conan、support、brew。运行组件时带上 CONAN_HOME（组件列包以前先检查它，由调用的一方设好）、
#   --config、--data-dir、--run-dir。制品仓的令牌（环境变量 CNB_REGISTRY_TOKEN、CNB_REGISTRY_USER）只交给 registry 与 support，
#   conan 与 brew 运行时不带。GitHub 自动提供的 GITHUB_API_TOKEN 只交给 support（它列「无需适配清单」的目录时访问 GitHub 的接口），
#   别的几件事运行时不带。日志里组件自己遮盖凭据，这里不另外打印任何机密。
# 制品仓的认证失败时（registry 以 4 退出：令牌没有配置，或者已经过期、不正确）：registry 这一件停下，其余的几件照常运行，
#   token_failed 写成 true。工作流据此不生成数据包、这一期不建 Release，状态照常保存（《设计》第 6 节）。
# 别的失败：任何一件事以别的退出码结束时立刻停下，脚本以 1 退出，后面的几件不再运行。
# 一件事没有成功时把它的日志的最后 30 行写进说明与运行日志：看得出是哪一步、什么错（组件写日志时已经遮盖凭据）。
# 说明写到标准输出（工作流把它加进运行的摘要）。退出码：0 成功（包括制品仓的认证失败），1 有一件事失败，2 用法不对。
set -euo pipefail

usage() {
	echo "用法：collect.sh run <组件程序> <临时目录> <设置文件> <输出文件> [要运行的几件事|-]" >&2
	exit 2
}

# tail_log 把一件事日志的最后 30 行写出来（每行前面空两格，放在代码块里），太长的行只留前 400 个字符。
# 组件写日志时已经遮盖凭据；这里再把「Bearer 令牌」的写法遮一层。日志文件不在时什么都不写。
tail_log() {
	[ -s "$out/$1.log" ] || return 0
	echo '  ```'
	tail -n 30 "$out/$1.log" | sed -E 's/[Bb]earer [A-Za-z0-9._~+/=-]+/Bearer …/g; s/^(.{400}).*/\1…/' | sed 's/^/  /'
	echo '  ```'
}

[ $# -eq 5 ] || [ $# -eq 6 ] || usage
[ "$1" = run ] || usage
bin=$2
tmp=$3
config=$4
output=$5
chosen=${6:-}
[ -x "$bin" ] || { echo "没有组件程序 $bin" >&2; exit 1; }
[ -f "$config" ] || { echo "没有设置文件 $config" >&2; exit 1; }
if [ -z "${CONAN_HOME:-}" ] || [ ! -d "${CONAN_HOME:-}" ]; then
	echo "没有设置 CONAN_HOME，或者它指到的目录不存在：组件列包以前要检查它。" >&2
	exit 1
fi

data=$tmp/data
run=$tmp/run
out=$tmp/out
mkdir -p "$data" "$run" "$out"
touch "$output"
# 运行机临时的目录每一次都是新的；在别处重复运行时把上一次的输出清掉，不留 registry 的旧输出。
rm -f "$out"/registry.json "$out/jobs.txt"

# 1. 这一次要运行哪几件事。组件程序把每一件事写成一行：「事名 run」或「事名 skip」。按天判断只读自己的库，不带 GITHUB_API_TOKEN。
due_args=(due --config "$config" --data-dir "$data" --run-dir "$run" --write "$out/jobs.txt")
case $chosen in
"") due_args+=(--all) ;; # 手动运行没有指定：全部运行
-) ;; # 按天判断
*) due_args+=(--jobs "$chosen") ;;
esac
if ! env -u GITHUB_API_TOKEN "$bin" "${due_args[@]}" >"$out/due.json" 2>"$out/due.log"; then
	echo "判断这一次要运行哪几件事时出错：" >&2
	tail -n 1 "$out/due.log" >&2
	exit 1
fi
todo=()
skipped=()
while read -r job state; do
	case $state in
		run) todo+=("$job") ;;
		skip) skipped+=("$job") ;;
	esac
done <"$out/jobs.txt"

echo "### 采集"
if [ ${#skipped[@]} -gt 0 ]; then
	echo "今天已经成功运行过、这一次不运行的：$(IFS='、'; echo "${skipped[*]}")。"
fi
if [ ${#todo[@]} -eq 0 ]; then
	echo "今天四件事都已经成功运行过，这一次没有要运行的事。"
else
	ran=()
	token_failed=false
	status=0
	for job in "${todo[@]}"; do
		# 制品仓的令牌只交给要用它的两件事；GITHUB_API_TOKEN 只交给 support。
		case $job in
			registry) pass=(env -u GITHUB_API_TOKEN) ;;
			support) pass=(env) ;;
			*) pass=(env -u CNB_REGISTRY_TOKEN -u CNB_REGISTRY_USER -u GITHUB_API_TOKEN) ;;
		esac
		started=$SECONDS
		code=0
		"${pass[@]}" "$bin" "$job" --config "$config" --data-dir "$data" --run-dir "$run" >"$out/$job.json" 2>"$out/$job.log" || code=$?
		elapsed=$((SECONDS - started))
		ran+=("$job")
		# 组件把出错写在标准错误的最后一行（凭据已经遮盖）。
		reason="$(tail -n 1 "$out/$job.log")"
		case $job:$code in
			*:0)
				echo "- $job：成功，用时 ${elapsed} 秒"
				if [ "$job" = support ] && grep -q '"hot_error"' "$out/support.json"; then
					echo "  - 热门制品统计没有写：制品仓的包清单没有取到（多半是令牌的问题）。这一项只记日志，这一件事不算失败。"
				fi
				;;
			registry:4)
				token_failed=true
				echo "- registry：没有取到制品仓的包清单，令牌没有配置，或者已经过期、不正确。这一期不建 Release；其余的几件照常运行，状态照常保存。"
				echo "  - ${reason}"
				echo "  - registry 日志的最后 30 行："
				tail_log registry
				;;
			*)
				echo "- $job：失败（退出码 $code），用时 ${elapsed} 秒。后面的几件不再运行，这一次运行记为失败。"
				echo "  - ${reason}"
				echo "  - $job 日志的最后 30 行："
				tail_log "$job"
				status=1
				break
				;;
		esac
	done
fi
{
	echo "jobs=$(IFS=,; echo "${ran[*]-}")"
	echo "token_failed=${token_failed:-false}"
} >>"$output"
exit "${status:-0}"
