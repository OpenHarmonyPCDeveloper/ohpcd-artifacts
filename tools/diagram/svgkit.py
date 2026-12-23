# 画架构图用的小工具：生成 SVG（方框、折线箭头、分组底色），文字换行的宽度用与渲染相同的字体量出来。
# 渲染成 PNG 由 render.sh 做（火狐离屏截图）。只依赖标准库与 Pillow。
import html
import os
import re

from PIL import ImageFont

SCALE = 1.0  # 字号的倍数：英文版用小一点的字号，内容相同的方框才放得下
FONT_FAMILY = "'Noto Sans CJK SC', 'Noto Sans SC', 'Source Han Sans SC', 'PingFang SC', 'Microsoft YaHei', sans-serif"
FONT_CANDIDATES = (
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",  # Debian、Ubuntu
    "/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
)
FONT_INDEX = 2  # .ttc 里简体中文那一个字面
# 火狐渲染出来的字比 Pillow 量的略宽，留一点余量。
WIDTH_MARGIN = 1.05

FONT_FILE = os.environ.get("OHPCD_DIAGRAM_FONT") or next((p for p in FONT_CANDIDATES if os.path.exists(p)), "")
if not FONT_FILE:
    raise SystemExit("找不到字体 Noto Sans CJK（Debian、Ubuntu 上是软件包 fonts-noto-cjk）；也可以用环境变量 OHPCD_DIAGRAM_FONT 指定字体文件。")

_fonts = {}


def px(size):
    """字号乘上倍数以后写进 SVG 的值。"""
    v = size * SCALE
    return f"{v:.0f}" if v == int(v) else f"{v:.1f}"


def font(size):
    key = round(size * SCALE)
    if key not in _fonts:
        index = FONT_INDEX if FONT_FILE.endswith(".ttc") else 0
        _fonts[key] = ImageFont.truetype(FONT_FILE, key, index=index)
    return _fonts[key]


def text_width(s, size):
    return font(size).getlength(s) * WIDTH_MARGIN


def drawn_width(s, size):
    """这一行字画出来的宽度（不加余量）。"""
    return font(size).getlength(s)


_token = re.compile(r"[A-Za-z0-9_./:@\-]+|\s+|.", re.S)


def wrap(s, size, max_width):
    """按宽度折行：英文单词、路径、标识符不拆开，中文逐字折。返回各行。"""
    if not s:
        return [""]
    lines, cur = [], ""
    for tok in _token.findall(s):
        if tok == "\n":
            lines.append(cur.rstrip())
            cur = ""
            continue
        if text_width(cur + tok, size) <= max_width or not cur.strip():
            cur += tok
            continue
        lines.append(cur.rstrip())
        cur = "" if tok.isspace() else tok
    lines.append(cur.rstrip())
    return lines


def esc(s):
    return html.escape(str(s), quote=True)


def body_lines(lines, size, width):
    """说明的各行按宽度折行以后的全部行。"""
    out = []
    for ln in lines:
        out.extend(wrap(ln, size, width))
    return out


class SVG:
    def __init__(self, width, height):
        self.width, self.height = width, height
        self.parts = []
        self.defs = []
        self.items = []  # 画过的每一块（方框、表格、说明、分区），problems() 用它们核对有没有重叠、出界
        self.problems = []

    # ---------- 基本图元 ----------
    def raw(self, s):
        self.parts.append(s)

    def rect(self, x, y, w, h, fill="#fff", stroke="none", sw=2, rx=0, dash=None, opacity=None):
        extra = ""
        if dash:
            extra += f' stroke-dasharray="{dash}"'
        if opacity is not None:
            extra += f' fill-opacity="{opacity}"'
        self.raw(
            f'<rect x="{x:.0f}" y="{y:.0f}" width="{w:.0f}" height="{h:.0f}" rx="{rx}" fill="{fill}" '
            f'stroke="{stroke}" stroke-width="{sw}"{extra}/>'
        )

    def text(self, x, y, s, size=20, anchor="start", fill="#111", weight="normal", italic=False):
        style = ' font-style="italic"' if italic else ""
        self.raw(
            f'<text x="{x:.0f}" y="{y:.0f}" font-size="{px(size)}" '
            f'text-anchor="{anchor}" fill="{fill}" font-weight="{weight}"{style}>{esc(s)}</text>'
        )

    def label(self, x, y, s, size=20, anchor="start", fill="#111", weight="normal", check=True):
        """不在方框里的一行字（分区里的小标题等）。"""
        self.text(x, y, s, size=size, anchor=anchor, fill=fill, weight=weight)
        if check:
            w = text_width(s, size)
            x0 = x - (w if anchor == "end" else w / 2 if anchor == "middle" else 0)
            self.items.append(("label", x0, y - size * SCALE * 0.95, w, size * SCALE * 1.25, s))

    def line(self, x1, y1, x2, y2, stroke="#333", sw=2, dash=None):
        extra = f' stroke-dasharray="{dash}"' if dash else ""
        self.raw(
            f'<line x1="{x1:.0f}" y1="{y1:.0f}" x2="{x2:.0f}" y2="{y2:.0f}" stroke="{stroke}" '
            f'stroke-width="{sw}"{extra} stroke-linecap="round"/>'
        )

    def circle(self, cx, cy, r, fill="#fff", stroke="none", sw=2):
        self.raw(f'<circle cx="{cx:.0f}" cy="{cy:.0f}" r="{r}" fill="{fill}" stroke="{stroke}" stroke-width="{sw}"/>')

    def path(self, d, stroke="#333", sw=2, fill="none", dash=None, marker_end=None, opacity=None):
        extra = ""
        if dash:
            extra += f' stroke-dasharray="{dash}"'
        if marker_end:
            extra += f' marker-end="url(#{marker_end})"'
        if opacity is not None:
            extra += f' stroke-opacity="{opacity}"'
        self.raw(f'<path d="{d}" stroke="{stroke}" stroke-width="{sw}" fill="{fill}"{extra} stroke-linejoin="round"/>')

    def marker(self, name, color):
        """登记一种颜色的箭头头部。"""
        self.defs.append(
            f'<marker id="{name}" viewBox="0 0 10 10" refX="9.5" refY="5" markerWidth="7" markerHeight="7" '
            f'orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="{color}"/></marker>'
        )

    # ---------- 组合图元 ----------
    def zone(self, x, y, w, h, title, fill="#f8f9fa", stroke="#dadce0", title_fill="#202124"):
        """一块分区：浅色底、左上角写分区名。返回分区里可用的起始 y。"""
        self.rect(x, y, w, h, fill=fill, stroke=stroke, sw=2, rx=18)
        self.text(x + 22, y + 40, title, size=28, weight="bold", fill=title_fill)
        if drawn_width(title, 28) > w - 44:
            self.problems.append(f"分区名太宽：{title}")
        self.items.append(("zone", x, y, w, h, title))
        return y + 62

    @staticmethod
    def need(w, title, lines, title_size, body_size, pad=14):
        """方框放得下这些文字时至少要有的高度。"""
        n = len(body_lines(lines, body_size, w - 2 * pad))
        return pad + title_size * SCALE * 1.3 + n * body_size * SCALE * 1.45 + pad - 4

    @staticmethod
    def db_need(w, title, lines, title_size=21, body_size=17):
        """数据库的圆柱放得下这些文字时至少要有的高度。"""
        return 16 + 26 + title_size * SCALE * 0.35 + len(body_lines(lines, body_size, w - 28)) * body_size * SCALE * 1.45 + 16

    def box(self, x, y, w, h, title, lines=(), fill="#fff", stroke="#5f6368", sw=2, rx=10,
            title_size=22, body_size=18, dash=None, title_fill=None, align="center", pad=14, tag=None):
        """一个方框：第一行是标题，下面是说明各行。返回实际用掉的高度（放不下时记下问题）。"""
        title_fill = title_fill or stroke if stroke != "none" else "#111"
        # 量宽度时传没有乘倍数的字号（font() 里会乘）；算高度时用乘过倍数的字号。
        ts, bs = title_size * SCALE, body_size * SCALE
        inner = w - 2 * pad
        body = body_lines(lines, body_size, inner)
        # 标题不折行：量的时候留出余量，右边可以占用一点内边距。
        if tag and text_width(title, title_size) + text_width(tag, body_size - 2) + 40 > w - pad:
            self.problems.append(f"标题与角标放不下：{title}")
        elif text_width(title, title_size) > w - pad:
            self.problems.append(f"标题超出方框的宽度：{title}")
        need = self.need(w, title, lines, title_size, body_size, pad)
        if need > h + 0.6:
            self.problems.append(f"方框放不下文字：{title} 需要 {need:.0f}，给了 {h:.0f}")
        self.items.append(("box", x, y, w, h, title))
        self.rect(x, y, w, h, fill=fill, stroke=stroke, sw=sw, rx=rx, dash=dash)
        tx = x + w / 2 if align == "center" else x + pad
        anchor = "middle" if align == "center" else "start"
        ty = y + pad + ts * 1.02
        line_h = bs * 1.45
        if tag:
            tw = text_width(tag, body_size - 2) + 16
            self.rect(x + w - tw - 8, y + 8, tw, bs + 6, fill=stroke, rx=9)
            self.text(x + w - tw / 2 - 8, y + 8 + bs - 1, tag, size=body_size - 2, anchor="middle", fill="#fff")
        self.text(tx, ty, title, size=title_size, anchor=anchor, fill=title_fill, weight="bold")
        yy = ty + ts * 0.55 + line_h
        for ln in body:
            self.text(tx, yy, ln, size=body_size, anchor=anchor, fill="#202124")
            yy += line_h
        return h

    def db(self, x, y, w, h, title, lines=(), fill="#ede7f6", stroke="#673ab7", title_size=21, body_size=17):
        """数据库：圆柱形。"""
        ry = 16
        ts, bs = title_size * SCALE, body_size * SCALE
        body = body_lines(lines, body_size, w - 28)
        if text_width(title, title_size) > w - 14:
            self.problems.append(f"标题超出方框的宽度：{title}")
        need = self.db_need(w, title, lines, title_size, body_size)
        if need > h:
            self.problems.append(f"数据库放不下文字：{title} 需要 {need:.0f}，给了 {h:.0f}")
        self.items.append(("box", x, y, w, h, title))
        self.raw(
            f'<path d="M{x} {y + ry} A{w / 2} {ry} 0 0 1 {x + w} {y + ry} L{x + w} {y + h - ry} '
            f'A{w / 2} {ry} 0 0 1 {x} {y + h - ry} Z" fill="{fill}" stroke="{stroke}" stroke-width="2"/>'
        )
        self.raw(
            f'<path d="M{x} {y + h - ry} A{w / 2} {ry} 0 0 0 {x + w} {y + h - ry}" fill="none" stroke="{stroke}" stroke-width="2"/>'
        )
        self.text(x + w / 2, y + ry + 26, title, size=title_size, anchor="middle", fill=stroke, weight="bold")
        yy = y + ry + 26 + bs * 1.5
        for ln in body:
            self.text(x + w / 2, yy, ln, size=body_size, anchor="middle", fill="#202124")
            yy += bs * 1.45

    def arrow(self, pts, color="#333", sw=2.5, dash=None, label=None, label_at=None, label_size=17,
              label_dx=0, label_dy=-9, marker=None):
        """折线箭头。pts 是拐点列表；label 写在 label_at 这一段的中点（默认最后一段）。
        marker 不给时用这种颜色的箭头头部，写成 False 时这一端不画箭头。"""
        if marker is None:
            marker = "m" + color.lstrip("#")
        d = "M" + " L".join(f"{p[0]:.0f} {p[1]:.0f}" for p in pts)
        self.path(d, stroke=color, sw=sw, dash=dash, marker_end=f"#{marker}" if marker else None)
        if label:
            i = len(pts) - 1 if label_at is None else label_at
            (x1, y1), (x2, y2) = pts[i], pts[i + 1]
            mx, my = (x1 + x2) / 2 + label_dx, (y1 + y2) / 2 + label_dy
            tw = text_width(label, label_size)
            self.rect(mx - tw / 2 - 6, my - label_size * SCALE * 0.95, tw + 12, label_size * SCALE * 1.35, fill="#fff", rx=5, opacity=0.92)
            self.text(mx, my, label, size=label_size, anchor="middle", fill=color)

    def note(self, x, y, s, size=17, fill="#5f6368", max_width=None, check=True):
        """一段说明文字，可以折行。返回下一行的 y。"""
        lines = wrap(s, size, max_width) if max_width else s.split("\n")
        for ln in lines:
            self.text(x, y, ln, size=size, fill=fill)
            y += size * SCALE * 1.45
        if check:
            width = max(text_width(ln, size) for ln in lines)
            self.items.append(("note", x, y - size * SCALE * 1.45 * len(lines) - size * SCALE * 0.15, width,
                               size * SCALE * (1.45 * (len(lines) - 1) + 1.15), s[:24]))
        return y

    def table(self, x, y, col_widths, header, rows, size=18, head_fill="#3c4043", head_color="#fff",
              row_fills=("#ffffff", "#f8f9fa"), aligns=None, stroke="#dadce0"):
        """简单的表格：每格自动折行，行高取这一行里最高的。返回表格底边的 y。"""
        aligns = aligns or ["start"] * len(col_widths)
        pad = 10

        def cell_lines(s, i):
            out = []
            for part in str(s).split("\n"):
                out.extend(wrap(part, size, col_widths[i] - 2 * pad))
            return out or [""]

        line_h = size * SCALE * 1.38
        yy = y
        for r, row in enumerate([header] + rows):
            cells = [cell_lines(c, i) for i, c in enumerate(row)]
            h = max(len(c) for c in cells) * line_h + 2 * pad - (line_h - size * SCALE)
            xx = x
            for i, lines in enumerate(cells):
                fill = head_fill if r == 0 else row_fills[(r - 1) % len(row_fills)]
                self.rect(xx, yy, col_widths[i], h, fill=fill, stroke=stroke, sw=1)
                ty = yy + pad + size * SCALE
                for ln in lines:
                    self.text(xx + pad, ty, ln, size=size, fill=head_color if r == 0 else "#202124",
                              weight="bold" if r == 0 else "normal")
                    ty += line_h
                xx += col_widths[i]
            yy += h
        self.items.append(("table", x, y, sum(col_widths), yy - y, " ".join(header)))
        return yy

    def check(self):
        """核对画过的每一块：互相不重叠，并且都在某一分区里（或者图的上沿、分区以外的地方）。问题写进 problems。"""
        def overlap(a, b):
            return a[1] < b[1] + b[3] - 0.5 and b[1] < a[1] + a[3] - 0.5 and a[2] < b[2] + b[4] - 0.5 and b[2] < a[2] + a[4] - 0.5

        blocks = [it for it in self.items if it[0] != "zone"]
        zones = [it for it in self.items if it[0] == "zone"]
        for i, a in enumerate(blocks):
            for b in blocks[i + 1:]:
                if overlap(a, b):
                    self.problems.append(f"两块重叠：{a[5]} 与 {b[5]}")
            if not any(z[1] <= a[1] and z[2] <= a[2] and a[1] + a[3] <= z[1] + z[3] + 0.5 and a[2] + a[4] <= z[2] + z[4] + 0.5
                       for z in zones):
                self.problems.append(f"不在任何一个分区里：{a[5]}")
        for a in blocks:
            if a[2] < 0 or a[2] + a[4] > self.width:
                self.problems.append(f"超出图的宽度：{a[5]}")
        return self.problems

    def to_string(self, title, desc=""):
        defs = "<defs>" + "".join(self.defs) + "</defs>"
        return (
            f'<svg xmlns="http://www.w3.org/2000/svg" width="{int(self.width)}" height="{int(self.height)}" '
            f'viewBox="0 0 {int(self.width)} {int(self.height)}"><title>{esc(title)}</title>'
            f'<desc>{esc(desc)}</desc>{defs}<style>text{{font-family:{FONT_FAMILY}}}</style>'
            f'<rect width="100%" height="100%" fill="#ffffff"/>' + "".join(self.parts) + "</svg>"
        )

    def save(self, path, title, desc=""):
        with open(path, "w", encoding="utf-8") as f:
            f.write(self.to_string(title, desc))
