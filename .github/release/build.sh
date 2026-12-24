#!/bin/bash
# 编译发布用的程序包（《README》「下载现成的程序」一节）。由工作流 release.yml 调用，也可以在本机运行。
#
#   build.sh <仓库目录> <输出目录> <版本> <提交号>
#
# 四个平台各一个压缩包：ohpcd-artifacts-<版本>-<系统>-<架构>.tar.gz，里面是程序 ohpcd-artifacts、LICENSE 与 NOTICE；
# 另写校验文件 SHA256SUMS（四个压缩包各一行）。程序包里的文件名与数据包的附件（catalog- 开头的 Release）不冲突。
# 版本与提交号在编译时写进程序（internal/buildinfo），`ohpcd-artifacts version` 打印它们。
# 输出目录还不存在，或者是空目录。压缩包的内容是确定的：文件的次序、属主与时间都固定，同一个提交编出相同的压缩包
# （环境变量 SOURCE_DATE_EPOCH 给出时间，不给时是 0）。用的 Go 的版本写在 go.mod 里。
# 退出码：0 成功，1 编译或核对出错，2 用法不对。在当前这个平台上能运行的那个程序包，编译以后试运行一次 version，核对版本写对了。
set -euo pipefail

usage() {
	echo "用法：build.sh <仓库目录> <输出目录> <版本> <提交号>" >&2
	exit 2
}

[ $# -eq 4 ] || usage
repo=$1
out=$2
version=$3
commit=$4
[ -d "$repo/cmd/ohpcd-artifacts" ] || { echo "仓库目录里没有 cmd/ohpcd-artifacts：$repo" >&2; exit 2; }
[ ! -e "$out" ] || [ -z "$(ls -A "$out")" ] || { echo "输出目录里已经有东西，换一个空的：$out" >&2; exit 2; }
grep -Eq '^[0-9A-Za-z.+-]+$' <<<"$version" || { echo "版本里只能有数字、字母、点、加号与连字符：$version" >&2; exit 2; }
grep -Eq '^[0-9a-f]{7,40}$' <<<"$commit" || { echo "提交号应是 7 到 40 位十六进制：$commit" >&2; exit 2; }

pkg=github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/buildinfo
name=ohpcd-artifacts
work="$(mktemp -d "${TMPDIR:-/tmp}/ohpcd-build-XXXXXX")"
trap 'rm -rf -- "$work"' EXIT
mkdir -p "$out"
cd "$repo"

# 一个平台一个压缩包：先编程序，与 LICENSE、NOTICE 一起放进一个目录，再打包。
for target in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
	os=${target%-*}
	arch=${target#*-}
	dir=$name-$version-$target
	mkdir -p "$work/$dir"
	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -buildvcs=false \
		-ldflags "-s -w -X $pkg.Version=$version -X $pkg.Commit=$commit" -o "$work/$dir/$name" ./cmd/ohpcd-artifacts
	cp LICENSE NOTICE "$work/$dir/"
	chmod 755 "$work/$dir" "$work/$dir/$name"
	chmod 644 "$work/$dir/LICENSE" "$work/$dir/NOTICE"
	if [ "$(go env GOOS)/$(go env GOARCH)" = "$target" ]; then
		# 在这个平台上能运行：核对版本与提交号写进程序了（链接参数里的包名写错时不会报错，只能这样发现）。
		got="$("$work/$dir/$name" version)"
		grep -q "\"version\":\"$version\"" <<<"$got" || { echo "程序里的版本不对：$got" >&2; exit 1; }
		grep -q "\"commit\":\"$commit\"" <<<"$got" || { echo "程序里的提交号不对：$got" >&2; exit 1; }
	fi
	tar -C "$work" --sort=name --owner=0 --group=0 --numeric-owner --mtime="@${SOURCE_DATE_EPOCH:-0}" -cf - "$dir" \
		| gzip -n -9 >"$out/$dir.tar.gz"
done

# 校验文件里写压缩包的名字（不带目录）与 SHA-256。
(
	cd "$out"
	sha256sum ./*.tar.gz | sed 's|^\(.*\)  \./\(.*\)$|\1  \2|' >SHA256SUMS
	sha256sum -c SHA256SUMS
)
ls -l "$out"
