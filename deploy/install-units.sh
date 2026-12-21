#!/bin/bash
# 安装组件的 systemd 单元文件（deploy/systemd 下的 5 个定时器、5 个服务、控制套接字与服务，和 tmpfiles 的一条）。
#
# 不带 --apply 时只列出要做什么，不改任何文件。
#   install-units.sh [--prefix <前缀>] [--dest <目录>] [--replace-timers] [--apply]
#     --prefix          加在每个单元名的前面（测试机上用 test-，这样不与管理页列出的定时器重名）
#     --dest            单元文件放到哪里（默认 /etc/systemd/system）
#     --replace-timers  允许替换目录里已有的定时器文件。默认不替换：生产上已有的 4 个定时器的周期不变，
#                       只换服务文件；已有的定时器文件的周期与这里的是否相同，由安装的人先核对
#     --apply           真的安装（复制文件、建立运行时目录、daemon-reload、启用定时器与套接字）
#
# 装定时器就是切换：停掉旧的采集、换成组件，要按切换步骤的次序做，这里不代劳。生产上运行要逐项得到同意。
#
# 切换以后组件写平台的表（设置里 platform.write 为真）。连接平台数据库的身份要有的权限见 README「每件事的细节」里
# 「写平台的表」一项：9 张表的读写、使用 public 模式、建临时表，python_packages_id_seq、python_wheels_id_seq、reg_packages_id_seq 三个序号上的查询、使用与设值
# （平台的触发器 trg_sync_id_seq 建在 python_packages、python_wheels、reg_packages 等带自增编号的表上，组件每一次插入都要读写被插入表的序号）。
# 这个身份与 /etc/ohpcd-artifacts/secrets.env 里的 OHPCD_DB_URL 由安装的人在建单元文件以前准备好；切换的步骤里、装定时器以前，
# 先以 ohpcd 用户运行一次 ohpcd-artifacts seed-adapted（环境里带上 OHPCD_DB_URL），见 README。
set -u

here="$(cd "$(dirname "$0")/systemd" && pwd)"
prefix=""
dest=/etc/systemd/system
replace_timers=0
apply=0
while [ $# -gt 0 ]; do
	case "$1" in
	--prefix) prefix="$2"; shift 2 ;;
	--dest) dest="$2"; shift 2 ;;
	--replace-timers) replace_timers=1; shift ;;
	--apply) apply=1; shift ;;
	*) echo "不认识的参数：$1" >&2; exit 2 ;;
	esac
done

timers="ohpcd-support-sync ohpcd-artifacts-cnb-sync ohpcd-collector ohpcd-brew-sync ohpcd-catalog-export"
units="$timers ohpcd-artifacts-serve"
rc=0
plan() { if [ "$apply" = 1 ]; then "$@"; else echo "会执行：$*"; fi; }

for u in $units; do
	for ext in service socket timer; do
		src="$here/$u.$ext"
		[ -f "$src" ] || continue
		[ "$u" = ohpcd-artifacts-serve ] && [ "$ext" = timer ] && continue
		out="$dest/$prefix$u.$ext"
		if [ -e "$out" ] && [ "$ext" = timer ] && [ "$replace_timers" != 1 ]; then
			echo "已有定时器文件，不替换（--replace-timers 才替换）：$out"
			continue
		fi
		# 带前缀时，单元里引用别的单元名的地方也要带上前缀：定时器指向的服务、控制服务要求的套接字
		edits=""
		[ "$ext" = timer ] && edits="s/^Unit=$u\.service$/Unit=$prefix$u.service/"
		[ "$u" = ohpcd-artifacts-serve ] && [ "$ext" = service ] && edits="s/^Requires=ohpcd-artifacts-serve\.socket$/Requires=$prefix"'ohpcd-artifacts-serve.socket/'
		if [ -n "$prefix" ] && [ -n "$edits" ]; then
			if [ "$apply" = 1 ]; then
				sed "$edits" "$src" > "$out" || rc=1
			else
				echo "会执行：安装 $out（单元名加上前缀 $prefix）"
			fi
		else
			plan install -m 0644 "$src" "$out" || rc=1
		fi
	done
done
# tmpfiles 的一条放在单元文件所在目录旁边的 tmpfiles.d 下（默认 /etc/tmpfiles.d）
tmpd=/etc/tmpfiles.d
[ "$dest" != /etc/systemd/system ] && tmpd="$(dirname "$dest")/tmpfiles.d"
plan install -D -m 0644 "$here/tmpfiles.d/ohpcd-artifacts.conf" "$tmpd/ohpcd-artifacts.conf" || rc=1
[ "$apply" = 1 ] && plan systemd-tmpfiles --create "$tmpd/ohpcd-artifacts.conf" || true
plan systemctl daemon-reload || rc=1
for u in $timers; do
	plan systemctl enable --now "$prefix$u.timer" || rc=1
done
plan systemctl enable "$prefix"'ohpcd-artifacts-serve.socket' || rc=1
[ "$apply" = 1 ] || echo "（这是列出，没有改动任何文件；加 --apply 才安装）"
exit $rc
