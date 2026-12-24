#!/bin/bash
# 为程序的一个版本建草稿 Release（《README》「下载现成的程序」一节）。由工作流 release.yml 里「建草稿 Release」的那一个作业调用：
# Release 的操作用运行机上自带的 gh，凭据是流水线自带的 GITHUB_TOKEN（作业的写权限只用于这里）。
#
#   publish.sh <程序包目录> <标签> <组织/仓库> <Release 正文的文件>
#
# 依次做四件事：
#   1. 核对程序包目录：校验文件 SHA256SUMS 在，四个压缩包与它逐个对得上；
#   2. 看仓库里这个标签有没有 Release：是草稿（上一次运行留下的）就删掉重来；是已经发布出去的 Release 就停下，不碰它；
#   3. 建一个草稿 Release，上传四个压缩包与校验文件（标签已经存在时才建：--verify-tag）；
#   4. 把草稿里的文件下载回来，按校验文件再核对一遍。核对不过就停下，这一次运行记为失败，草稿留给下一次运行删除。
# 草稿不在这里发布：由人下载、核对、试运行以后再发布。数据包的 Release（标签以 catalog- 开头）由 publish.yml 管理，这里不碰。
# 退出码：0 成功，1 没有完成，2 用法不对。
set -euo pipefail

usage() {
	echo "用法：publish.sh <程序包目录> <标签> <组织/仓库> <Release 正文的文件>" >&2
	exit 2
}

fail() {
	echo "草稿 Release 没有建成：$*" >&2
	exit 1
}

[ $# -eq 4 ] || usage
dir=$1
tag=$2
repository=$3
notes=$4

[ -f "$dir/SHA256SUMS" ] || fail "程序包目录里没有 SHA256SUMS"
[ -f "$notes" ] || fail "没有 Release 的正文文件 $notes"
[ -n "${GH_TOKEN:-}" ] || fail "环境变量里没有 GH_TOKEN"
command -v gh > /dev/null || fail "运行机上没有 gh"
repo=(--repo "$repository")

# 1. 核对程序包目录：四个压缩包，与校验文件逐个对得上。
files=("$dir"/*.tar.gz)
[ -e "${files[0]}" ] || fail "程序包目录里没有压缩包"
[ "${#files[@]}" -eq 4 ] || fail "程序包目录里应有四个压缩包，现在是 ${#files[@]} 个"
(cd "$dir" && sha256sum -c SHA256SUMS) || fail "压缩包与校验文件对不上"
files+=("$dir/SHA256SUMS")

# 2. 这个标签已经有 Release 时：草稿是上一次运行留下的，删掉重来；已经发布出去的不碰。
state="$(gh release view "$tag" "${repo[@]}" --json isDraft --jq .isDraft 2> /dev/null || true)"
case $state in
"") ;;
true)
	echo "删除上一次运行留下的草稿：$tag"
	gh release delete "$tag" "${repo[@]}" --yes
	;;
*)
	fail "标签 $tag 已经有一个发布出去的 Release，不改它"
	;;
esac

# 3. 建草稿并上传。
gh release create "$tag" "${repo[@]}" --draft --verify-tag --title "$tag" --notes-file "$notes" "${files[@]}"

# 4. 下载回来再核对一遍。
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir "$work/downloaded"
gh release download "$tag" "${repo[@]}" --dir "$work/downloaded" --pattern '*.tar.gz' --pattern SHA256SUMS
if ! (cd "$work/downloaded" && sha256sum -c SHA256SUMS); then
	fail "草稿里的文件与上传的不一致；草稿 $tag 留给下一次运行删除"
fi
echo "草稿 Release $tag 已建好，五个文件下载回来核对一致。核对、试运行以后再发布。"
