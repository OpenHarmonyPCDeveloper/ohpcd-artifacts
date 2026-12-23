#!/bin/bash
# 把一张 SVG 渲染成 PNG：用火狐离屏截图，单独用一个配置目录，不碰正在运行的火狐。
#   render.sh <SVG 文件> <PNG 文件> [放大倍数，默认 1]
# 火狐如果是 snap 安装的，读不到 /tmp，输入输出要放在用户目录下。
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
if [ "$scale" = 1 ]; then
	timeout -k 5 120 firefox --no-remote --profile "$profile" --headless \
		--window-size "$width,$height" --screenshot "$png" "file://$svg" >/dev/null 2>&1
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
		--window-size "$((width * scale)),$((height * scale))" --screenshot "$png" "file://$html" >/dev/null 2>&1
	rm -f "$html"
fi
[ -s "$png" ] || { echo "没有生成 PNG：$png" >&2; exit 1; }
# 压成 256 色：这张图用的颜色很少，看起来不变，文件小得多。
python3 -I - "$png" <<'PY'
import os
import sys
from PIL import Image
path = sys.argv[1]
image = Image.open(path)
size = image.size
image.quantize(colors=256, method=Image.Quantize.FASTOCTREE, dither=Image.Dither.NONE).save(path, "PNG", optimize=True)
print("已生成 %s（%d×%d，%d KB）" % (path, size[0], size[1], os.path.getsize(path) // 1024))
PY
