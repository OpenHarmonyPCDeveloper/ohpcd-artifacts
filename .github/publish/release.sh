#!/bin/bash
# 发布一期数据包（《制品采集-流水线运行与发布 设计》第 4.2 节第 8 步、第 5 节、第 6 节）。
# 由工作流 publish.yml 里「建 Release」的那一个作业调用：Release 的操作用运行机上自带的 gh，凭据是流水线自带的
# GITHUB_TOKEN（作业的写权限只用于这里）。
#
#   release.sh <数据包目录> <标签> <组织/仓库> <contractcheck 程序> <Release 正文的文件> <标签指向的提交号>
#
# 依次做六件事：
#   1. 再核对一遍要上传的数据包（名字、字节数、行数、SHA-256，以及标签与仓库名和说明文件里的相同）；
#   2. 列出 Release，删掉流水线上一次留下的草稿（上一次建 Release 失败、或者传附件传到一半中断时留下的）；
#      仓库里已经有同一标签的 Release 时停下（标签只写到分钟，同一分钟里不发布两期）；
#   3. 建一个草稿 Release，标签指向给出的提交，上传说明文件、校验文件与 platform/ 下的全部附件，
#      数据包里带有状态附件（state.tar.gz）时也上传它（Release 里的附件名不带目录：gh 上传时取文件的基本名字）；
#   4. 把草稿里的附件下载回来，按说明文件放回目录，逐个核对；
#   5. 核对无误才发布（改成正式发布，并标成最新的一期）。核对不过就停下，这一次运行记为失败，草稿留给下一次运行删；
#   6. 发布以后删除保留期以前的 Release：不删最新的一期与上一期，不碰不是流水线建的标签。
#      删失败不影响这一次发布，在这里写明，下一次发布以后再删。
set -euo pipefail

usage() {
	echo "用法：release.sh <数据包目录> <标签> <组织/仓库> <contractcheck 程序> <Release 正文的文件> <标签指向的提交号>" >&2
	exit 2
}
fail() {
	echo "发布没有完成：$*" >&2
	exit 1
}

[ $# -eq 6 ] || usage
dir=$1
tag=$2
repository=$3
check=$4
notes=$5
target=$6

[ -x "$check" ] || fail "没有 contractcheck 程序 $check"
[ -f "$notes" ] || fail "没有 Release 的正文文件 $notes"
[ -f "$dir/release.json" ] || fail "数据包里没有 release.json"
[ -f "$dir/SHA256SUMS" ] || fail "数据包里没有 SHA256SUMS"
[ -n "${GH_TOKEN:-}" ] || fail "环境变量里没有 GH_TOKEN"
command -v gh > /dev/null || fail "运行机上没有 gh"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
repo=(--repo "$repository")

# list_releases 把仓库里 Release 的清单写到一个文件里：每个 Release 的标签、是不是草稿、发布的时间。
# 清单是从新到旧的；上限取 1000，是为了保留期以前的旧 Release 都能列出来（流水线 14 天里至多一百来期）。
list_releases() {
	gh release list "${repo[@]}" --json tagName,isDraft,publishedAt --limit 1000
}

# 1. 再核对一遍要上传的数据包。
"$check" check-release --dir "$dir" --tag "$tag" --repository "$repository"

# 2. 删掉上一次留下的草稿。删不掉就停下：留着它，建出来的草稿可能与它同名，下载回来核对时会分不清。
list_releases > "$work/releases.json"
drafts="$("$check" release-select --list "$work/releases.json" --drafts)"
for stale in $drafts; do
	echo "删除上一次留下的草稿：$stale"
	gh release delete "$stale" "${repo[@]}" --yes
done
# 标签只写到分钟：同一分钟里再发布一期会与已经发布的这一期同名，这时停下，等过了这一分钟再运行。
if gh release view "$tag" "${repo[@]}" --json tagName > /dev/null 2>&1; then
	fail "仓库里已经有一个标签是 $tag 的 Release；标签只写到分钟，请过一分钟再运行"
fi

# 3. 建草稿并上传全部附件。状态附件只在数据包里有它时上传（说明文件里记了 state 一项才有，第 1 步核对过）。
files=("$dir/release.json" "$dir/SHA256SUMS" "$dir"/platform/*.jsonl.gz)
if [ -f "$dir/state.tar.gz" ]; then
	files+=("$dir/state.tar.gz")
fi
gh release create "$tag" "${repo[@]}" --draft --target "$target" --title "$tag" --notes-file "$notes" "${files[@]}"

# 4. 下载回来，放回目录，逐个核对。
mkdir "$work/downloaded"
gh release download "$tag" "${repo[@]}" --dir "$work/downloaded"
"$check" release-restore --dir "$work/downloaded"
if ! "$check" check-release --dir "$work/downloaded" --tag "$tag" --repository "$repository"; then
	fail "草稿里的附件与上传的不一致，没有发布；草稿 $tag 留给下一次运行删除"
fi

# 5. 发布。
gh release edit "$tag" "${repo[@]}" --draft=false --latest
echo "已发布：$tag"

# 6. 删除保留期以前的 Release。只在发布以后做；删失败不影响这一次发布。
list_releases > "$work/published.json"
old="$("$check" release-select --list "$work/published.json")"
for stale in $old; do
	if gh release delete "$stale" "${repo[@]}" --yes --cleanup-tag; then
		echo "删除了保留期以前的 Release：$stale"
	else
		echo "删除旧的 Release 失败：$stale（不影响这一次发布；下一次发布以后再删）"
	fi
done
