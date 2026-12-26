#!/bin/bash
# 把一张 SVG 渲染成 PNG：用火狐离屏截图，单独用一个配置目录，不碰正在运行的火狐。
#   render.sh <SVG 文件> <PNG 文件> [放大倍数，默认 1]
# 火狐如果是 snap 安装的，读不到 /tmp，输入输出要放在用户目录下。
# 火狐没有生成新的截图时（它没有启动，或者配置目录正被另一个火狐实例占着），以 1 退出并写明原因，原来的 PNG 不动。
set -euo pipefail
svg=$1
png=$2
scale=${3:-1}
dir=$(dirname "$svg")
base=$(basename "$svg" .svg)
width=$(sed -n 's/.*<svg[^>]* width="\([0-9]*\)".*/\1/p' "$svg" | head -n 1)
height=$(sed -n 's/.*<svg[^>]* height="\([0-9]*\)".*/\1/p' "$svg" | head -n 1)
[ -n "$width" ] && [ -n "$height" ] || { echo "读不出 SVG 的大小" >&2; exit 1; }
# 配置目录放在 snap 的用户目录下：snap 安装的火狐只能读用户目录下不带点号的子目录，读不到 ~/.cache 与 /tmp。
# 用环境变量 OHPCD_DIAGRAM_FIREFOX_PROFILE 可以换成别的目录。
profile=${OHPCD_DIAGRAM_FIREFOX_PROFILE:-$HOME/snap/firefox/common/ohpcd-diagram-profile}
mkdir -p "$profile"
# 先截到同一个目录里的临时文件，压好颜色以后才替换 $png。
# 不能直接截到 $png 再看它在不在：上一次渲染出来的旧文件也在那里，火狐没有生成截图时会被当成成功。
shot="$png.part.$$"
out="$png.part.$$.log"
trap 'rm -f "$shot" "$out"' EXIT
code=0
if [ "$scale" = 1 ]; then
	timeout -k 5 120 firefox --no-remote --profile "$profile" --headless \
		--window-size "$width,$height" --screenshot "$shot" "file://$svg" >"$out" 2>&1 || code=$?
else
	# 放大：把 SVG 包进一页 HTML，按倍数设置宽高。
	html="$dir/$base.render.html"
	{
		echo '<!doctype html><html><head><meta charset="utf-8"><style>'
		echo "html,body{margin:0;padding:0;background:#fff;overflow:hidden}"
		echo "img{display:block;width:$((width * scale))px;height:$((height * scale))px}"
		echo '</style></head><body>'
		echo "<img src=\"$(basename "$svg")\" alt=\"\">"
		echo '</body></html>'
	} >"$html"
	timeout -k 5 180 firefox --no-remote --profile "$profile" --headless \
		--window-size "$((width * scale)),$((height * scale))" --screenshot "$shot" "file://$html" >"$out" 2>&1 || code=$?
	rm -f "$html"
fi
if [ "$code" -ne 0 ] || [ ! -s "$shot" ]; then
	echo "没有生成 PNG：$png" >&2
	if [ "$code" -ne 0 ]; then
		echo "  火狐的退出码是 $code。" >&2
	fi
	if [ ! -s "$shot" ]; then
		echo "  火狐没有生成新的截图。常见的原因：配置目录 $profile 正被另一个火狐实例占用" >&2
		echo "  （用环境变量 OHPCD_DIAGRAM_FIREFOX_PROFILE 可以换一个配置目录），或者火狐没有启动。" >&2
	fi
	if [ -e "$png" ]; then
		echo "  原来的 PNG 没有改动。" >&2
	fi
	if [ -s "$out" ]; then
		echo "  火狐的输出（最后 10 行）：" >&2
		tail -n 10 "$out" | sed 's/^/    /' >&2
	fi
	exit 1
fi
# 压成 256 色：这张图用的颜色很少，看起来不变，文件小得多。在临时文件上做，做完才替换 $png。
# 只输出「宽×高，多少 KB」，由后面的 echo 写成完整的一句。
compress() {
	python3 -I - "$shot" <<'PY'
import os
import sys
from PIL import Image
path = sys.argv[1]
image = Image.open(path)
size = image.size
image.quantize(colors=256, method=Image.Quantize.FASTOCTREE, dither=Image.Dither.NONE).save(path, "PNG", optimize=True)
print("%d×%d，%d KB" % (size[0], size[1], os.path.getsize(path) // 1024))
PY
}
if ! info=$(compress); then
	echo "没有生成 PNG：$png。火狐生成的截图不是完整的图片，读不了；原来的 PNG 没有改动。" >&2
	exit 1
fi
mv -f "$shot" "$png"
echo "已生成 $png（$info）"
