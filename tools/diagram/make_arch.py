#!/usr/bin/env python3
# 生成架构图（SVG）：OHPCD 制品采集的架构、周边仓库、制品仓库与数据去向，中文版与英文版各一张。
#   python3 make_arch.py              生成两种语言的 SVG，写到仓库的 docs/images/
#   python3 make_arch.py --lang en    只生成一种（zh-CN 或 en）
#   python3 make_arch.py --check      只核对，不写文件
# 文字在 arch_text_zh_cn.py、arch_text_en.py 里。核对的内容：两份文字的结构一一对应；每一种文字都放得进各自的方框，
# 方框之间不重叠、不出分区。有问题就逐条打印，并以 1 退出。
import argparse
import importlib
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import svgkit  # noqa: E402

W = 5000
Y0 = 170  # 各分区的顶边
MIN_H = 1340  # 分区至少有的高度
LANGS = ("zh-CN", "en")
REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

# 颜色：来源（制品仓库与公开来源）、组件、库、流水线、Release、以后的读方、现在还在运行的旧链路
SRC, SRC_S = "#fff3e0", "#e8710a"
PUB, PUB_S = "#fffde7", "#c49000"
CMP, CMP_S = "#e8f0fe", "#1a73e8"
JOB, JOB_S = "#d2e3fc", "#174ea6"
DBF, DB_S = "#ede7f6", "#673ab7"
PL, PL_S = "#e0f2f1", "#00897b"
REL, REL_S = "#e6f4ea", "#188038"
FUT, FUT_S = "#f3e8fd", "#8430ce"
OLD, OLD_S = "#f1f3f4", "#5f6368"
FLOW = "#202124"
CONTROL = "#00897b"


def load(lang):
    return importlib.import_module("arch_text_" + lang.replace("-", "_").lower())


def shape(value):
    if isinstance(value, (list, tuple)):
        return [shape(v) for v in value]
    return type(value).__name__


def check_packs():
    """两份文字的结构要一一对应：项目名相同，列表的层数与条数相同。"""
    packs = [load(lang) for lang in LANGS]
    names = [{n for n in vars(p) if n.isupper()} for p in packs]
    problems = [f"英文版缺一项：{n}" for n in sorted(names[0] - names[1])]
    problems += [f"英文版多一项：{n}" for n in sorted(names[1] - names[0])]
    for name in sorted(names[0] & names[1]):
        if shape(getattr(packs[0], name)) != shape(getattr(packs[1], name)):
            problems.append(f"{name} 的结构与中文版不同")
    return problems


def build(L, step_gap=12):
    svgkit.SCALE = L.FONT_SCALE
    svg = svgkit.SVG(W, 3300)
    for name, color in (("flow", FLOW), ("control", CONTROL), ("old", OLD_S), ("future", FUT_S),
                        ("cmp", CMP_S), ("src", SRC_S), ("rel", REL_S), ("pl", PL_S), ("db", DB_S)):
        svg.marker("m-" + name, color)

    def box(x, y, w, h, title, lines, **k):
        """画方框：高度不小于给定值，文字放不下时按需要加高。返回底边的 y。"""
        need = svg.need(w, title, lines, k.get("title_size", 22), k.get("body_size", 18), k.get("pad", 14))
        return y + svg.box(x, y, w, max(h, need), title, lines, **k)

    # ---------------------------------------------------------------- 标题与图例
    svg.text(60, 78, L.TITLE, size=52, weight="bold", fill="#202124")
    svg.text(60, 124, L.SUBTITLE, size=24, fill="#5f6368")
    svg.text(60, 156, L.BASIS, size=22, fill="#80868b")

    lx, ly = 3450, 52
    svg.text(lx, ly, L.LEGEND, size=24, weight="bold", fill="#202124")
    styles = [(FLOW, None, 3, "m-flow"), (CONTROL, "12 8", 2.5, "m-control"),
              (OLD_S, "16 10", 2.5, "m-old"), (FUT_S, "3 8", 3, "m-future")]
    for i, ((color, dash, sw, marker), label) in enumerate(zip(styles, L.LEGEND_ITEMS)):
        yy = ly + 40 + (i % 2) * 44
        xx = lx + (i // 2) * 800
        svg.arrow([(xx, yy), (xx + 90, yy)], color=color, sw=sw, dash=dash, marker=marker)
        svg.text(xx + 104, yy + 8, label, size=21, fill=color)

    # 分区底最后画（高度按最高的一列定），这里先记下每一列的底边。
    zone_x = [(40, 900), (1010, 1200), (2280, 780), (3130, 860), (4060, 900)]
    zone_fill = [("#fffaf3", "#f3d9b4"), ("#f5f9ff", "#c6dafc"), ("#f3fbfa", "#b2dfdb"), ("#f5fbf6", "#b7dfc0"), ("#faf6fe", "#ddc3f2")]
    zone_bottom = [Y0] * len(L.ZONES)

    # ---------------------------------------------------------------- 一、外部来源与制品仓库
    SX, SW = 70, 840
    svg.label(SX + 6, Y0 + 100, L.REG_HEADER, size=22, weight="bold", fill="#b05a00")
    centers, y = {}, Y0 + 120
    for i, (title, lines) in enumerate(L.REGISTRIES):
        end = box(SX, y, SW, 136, title, lines, fill=SRC, stroke=SRC_S, align="start", title_size=23, body_size=20)
        centers["a%d" % (i + 1)] = (y + end) / 2
        y = end + 13
    svg.label(SX + 6, y + 30, L.PUB_HEADER, size=22, weight="bold", fill="#b05a00")
    y += 50
    for i, (title, lines) in enumerate(L.PUBLIC_SOURCES):
        end = box(SX, y, SW, (112, 112, 112, 84, 80)[i], title, lines, fill=PUB, stroke=PUB_S, align="start",
                  title_size=22, body_size=19)
        centers["b%d" % (i + 1)] = (y + end) / 2
        y = end + 12
    zone_bottom[0] = y - 12

    # ---------------------------------------------------------------- 二、组件
    JX, JW = 1040, 520
    svg.label(JX, Y0 + 100, L.JOBS_HEADER, size=22, weight="bold", fill=CMP_S)
    job_mid, job_boxes, y = [], [], Y0 + 120
    for i, (name, period, lines) in enumerate(L.JOBS):
        end = box(JX, y, JW, (435, 136, 348, 174)[i], f"{name}  ·  {period}", lines, fill=JOB, stroke=JOB_S,
                  align="start", title_size=24, body_size=20)
        job_mid.append((y + end) / 2)
        job_boxes.append((y, end))
        y = end + (13, 62, 24, 0)[i]
    zone_bottom[1] = y

    # 来源 → 采集的事（来源的中心落在要进的那件事的方框外面时，拐一下再进去）
    for key, job in (("a1", 0), ("a2", 0), ("a3", 0), ("a4", 1), ("b1", 2), ("b2", 2), ("b3", 2), ("b4", 3), ("b5", 3)):
        sy, (jy, jend) = centers[key], job_boxes[job]
        ty = min(max(sy, jy + 10), jend - 10)
        pts = [(SX + SW, sy), (975, sy), (975, ty), (JX, ty)] if ty != sy else [(SX + SW, sy), (JX, sy)]
        svg.arrow(pts, color=SRC_S, sw=2.5, marker="m-src")

    # 中间一列：其余子命令、组件自己的库、设置与凭据
    MX, MW, cw = 1590, 600, 294
    svg.label(MX, Y0 + 100, L.OTHER_HEADER, size=22, weight="bold", fill=CMP_S)
    y = Y0 + 120
    for i in range(0, len(L.OTHER), 2):
        row_end = y
        for j, (title, lines) in enumerate(L.OTHER[i:i + 2]):
            row_end = max(row_end, box(MX + j * (cw + 12), y, cw, 104, title, lines, fill=CMP, stroke=CMP_S,
                                       align="start", title_size=20, body_size=17, pad=12))
        y = row_end + 10
    grid_end = y - 10
    db_y, db_h = grid_end + 98, 408
    db_h = max(db_h, svg.db_need(MW, L.DB_TITLE, L.DB_LINES, 21, 17))
    svg.db(MX, db_y, MW, db_h, L.DB_TITLE, L.DB_LINES)
    conf_y = db_y + db_h + 18
    conf_end = box(MX, conf_y, MW, 238, L.CONF_TITLE, L.CONF_LINES, fill="#fef7e0", stroke="#b06000",
                   align="start", title_size=21, body_size=18, pad=12)
    zone_bottom[1] = max(zone_bottom[1], conf_end - 16)

    # ---------------------------------------------------------------- 三、流水线
    PX, PW = 2310, 720
    step_mid, y = [], Y0 + 120
    for i, (title, lines) in enumerate(L.STEPS):
        end = box(PX, y, PW, 104, title, lines, fill=PL, stroke=PL_S, align="start", title_size=22, body_size=18,
                  pad=12, tag=L.PIPELINE_TAG if i == 0 else None)
        step_mid.append((y + end) / 2)
        if i < len(L.STEPS) - 1:
            svg.arrow([(PX + PW / 2, end), (PX + PW / 2, end + step_gap)], color=PL_S, sw=2.5, marker="m-pl")
        y = end + step_gap
    zone_bottom[2] = y - step_gap

    # 库 → 存状态、生成数据包（这一步比库高或低时，拐一下）
    for i in (5, 6):
        sy = min(max(step_mid[i], db_y + 30), db_y + db_h - 30)
        pts = [(MX + MW, sy), (MX + MW + 30, sy), (MX + MW + 30, step_mid[i]), (PX, step_mid[i])] if sy != step_mid[i] \
            else [(MX + MW, sy), (PX, step_mid[i])]
        svg.arrow(pts, color=DB_S, sw=2.5, marker="m-db")

    # 调用：流水线的「采集」这一步运行这四件事（一条竖线分到四个方框）
    bx, ctl_y = 1575, grid_end + 70
    svg.line(bx, job_mid[0], bx, job_mid[-1], stroke=CONTROL, sw=2.5)
    for ym in job_mid:
        svg.arrow([(bx, ym), (JX + JW, ym)], color=CONTROL, sw=2.5, dash="12 8", marker="m-control")
    ctl = [(PX, step_mid[4]), (2250, step_mid[4]), (2250, ctl_y), (bx, ctl_y)] if step_mid[4] != ctl_y \
        else [(PX, ctl_y), (bx, ctl_y)]
    svg.arrow(ctl, color=CONTROL, sw=2.5, dash="12 8", marker=False)

    # ---------------------------------------------------------------- 四、Release
    RX, RW = 3160, 800
    end = box(RX, Y0 + 120, RW, 92, L.REL_TAG_TITLE, L.REL_TAG_LINES, fill=REL, stroke=REL_S, align="start",
              title_size=23, body_size=19, pad=12)
    state_y = end + 14
    end = box(RX, state_y, RW, 100, L.STATE_TITLE, L.STATE_LINES, fill="#ffffff", stroke=REL_S, dash="10 6",
              align="start", title_size=22, body_size=19, pad=12)
    state_mid = (state_y + end) / 2
    svg.label(RX, end + 38, L.ATT_TITLE, size=21, weight="bold", fill=REL_S)
    table_bottom = svg.table(RX, end + 56, [300, 170, 330], L.ATT_HEAD, L.ATT_ROWS, size=20)
    note_end = svg.note(RX, table_bottom + 26, L.ATT_NOTE, size=19, fill="#3c4043", max_width=RW)
    top = max(table_bottom + 124, note_end + 14)
    end = box(RX, top, 392, 106, L.MANIFEST_TITLE, L.MANIFEST_LINES, fill=REL, stroke=REL_S, align="start",
              title_size=21, body_size=18, pad=12)
    end = max(end, box(RX + 408, top, 392, 106, L.SUMS_TITLE, L.SUMS_LINES, fill=REL, stroke=REL_S, align="start",
                       title_size=21, body_size=18, pad=12))
    pub_y = max(step_mid[8] - 76, end + 14)
    pub_end = box(RX, pub_y, RW, 152, L.PUB_TITLE, L.PUB_LINES, fill=REL, stroke=REL_S, align="start", title_size=22,
                  body_size=19, pad=12)
    zone_bottom[3] = box(RX, pub_end + 16, RW, 104, L.LATER_TITLE, L.LATER_LINES, fill="#ffffff", stroke=FUT_S,
                         dash="3 8", align="start", title_size=22, body_size=19, pad=12)

    # 流水线 → Release；状态附件 → 流水线的「恢复状态」
    ry = min(max(step_mid[8], pub_y + 20), pub_end - 20)
    pts = [(PX + PW, step_mid[8]), (PX + PW + 60, step_mid[8]), (PX + PW + 60, ry), (RX, ry)] if ry != step_mid[8] \
        else [(PX + PW, step_mid[8]), (RX, step_mid[8])]
    svg.arrow(pts, color=REL_S, sw=3, marker="m-rel")
    svg.arrow([(RX, state_mid), (3095, state_mid), (3095, step_mid[2]), (PX + PW, step_mid[2])], color=REL_S, sw=2.5,
              dash="10 6", marker="m-rel")

    # ---------------------------------------------------------------- 五、数据供给谁
    UX, UW = 4090, 850
    readers_note_end = svg.note(UX, Y0 + 100, L.READERS_NOTE, size=20, fill="#3c4043", max_width=UW)
    readers_bottom = svg.table(UX, max(Y0 + 126, readers_note_end + 10), [230, 270, 230, 120], L.READERS_HEAD, L.READERS_ROWS, size=18)
    note2_end = svg.note(UX, readers_bottom + 30, L.READERS_NOTE2, size=18, fill="#5f6368", max_width=UW)
    fut_y = max(Y0 + 522, note2_end + 18)
    svg.label(UX, fut_y, L.FUT_HEADER, size=22, weight="bold", fill=FUT_S)
    ingest_end = box(UX, fut_y + 18, UW, 176, L.INGEST_TITLE, L.INGEST_LINES, fill=FUT, stroke=FUT_S, align="start",
                     title_size=22, body_size=19, pad=12)
    load_y = ingest_end + 20
    load_end = box(UX, load_y, 820, 112, L.LOAD_TITLE, L.LOAD_LINES, fill=FUT, stroke=FUT_S, align="start",
                   title_size=22, body_size=19, pad=12)
    db_y2 = load_end + 20
    plat_end = box(UX, db_y2, 418, 224, L.PLATFORM_DB_TITLE, L.PLATFORM_DB_LINES, fill=FUT, stroke=FUT_S,
                   align="start", title_size=21, body_size=17, pad=12)
    judge_end = box(UX + 432, db_y2, 402, 224, L.JUDGE_TITLE, L.JUDGE_LINES, fill=FUT, stroke=FUT_S, align="start",
                    title_size=21, body_size=18, pad=12)
    pages_y = max(plat_end, judge_end) + 20
    pages_end = box(UX, pages_y, UW, 114, L.PAGES_TITLE, L.PAGES_LINES, fill=CMP, stroke=CMP_S, align="start",
                    title_size=22, body_size=19, pad=12)
    zone_bottom[4] = svg.note(UX, pages_end + 36, L.FUT_NOTE, size=18, fill=FUT_S, max_width=UW)

    dashed = {"color": FUT_S, "sw": 3, "dash": "3 8", "marker": "m-future"}
    svg.arrow([(RX + RW, Y0 + 626), (UX, Y0 + 626)], **dashed)
    svg.arrow([(UX + 300, ingest_end), (UX + 300, load_y)], **dashed)
    svg.arrow([(UX + 209, load_end), (UX + 209, db_y2)], **dashed)
    svg.arrow([(UX + 209, max(plat_end, judge_end)), (UX + 209, pages_y)], **dashed)
    svg.arrow([(UX + 842, ingest_end), (UX + 842, db_y2 + 112), (UX + 834, db_y2 + 112)], **dashed)

    # ---------------------------------------------------------------- 六、旧链路（现在还在生产上运行）
    H = max(MIN_H, max(zone_bottom) + 28 - Y0)
    BY = Y0 + H + 30
    LH, LY = 196, BY + 96
    old_note_y = LY + LH + 36
    old_note_lines = len(svgkit.wrap(L.OLD_NOTE, 20, 4860))
    svg.zone(40, BY, 4920, max(352, old_note_y - BY + old_note_lines * 20 * svgkit.SCALE * 1.45), L.OLD_ZONE,
             fill="#f8f9fa", stroke="#dadce0", title_fill=OLD_S)
    old = [(70, 740), (860, 600), (1520, 740), (2320, 860), (3240, 1700)]
    for i, ((x, w), (title, lines)) in enumerate(zip(old, L.OLD)):
        box(x, LY, w, LH, title, lines, fill=OLD, stroke=OLD_S, align="start", title_size=23, body_size=19, pad=14)
        if i < len(old) - 1:
            svg.arrow([(x + w, LY + LH / 2), (old[i + 1][0], LY + LH / 2)], color=OLD_S, sw=3, dash="16 10", marker="m-old")
    svg.note(70, old_note_y, L.OLD_NOTE, size=20, fill=OLD_S, max_width=4860)

    # ---------------------------------------------------------------- 七、数据关系表
    TY = BY + max(352, old_note_y - BY + old_note_lines * 20 * svgkit.SCALE * 1.45) + 70
    svg.text(40, TY - 24, L.TABLE_TITLE, size=30, weight="bold", fill="#202124")
    bottom = svg.table(40, TY, [520, 1250, 520, 950, 1680], L.DATA_HEAD, L.DATA_ROWS, size=21)
    svg.note(40, bottom + 34, L.DATA_NOTE, size=20, fill="#5f6368", max_width=4880)
    svg.items.append(("zone", 40, TY - 50, 4920, bottom + 130 - TY, L.TABLE_TITLE))

    # ---------------------------------------------------------------- 分区底：垫在所有东西下面
    under = "".join(
        f'<rect x="{x}" y="{Y0}" width="{w}" height="{H:.0f}" rx="18" fill="{fill}" stroke="{stroke}" stroke-width="2"/>'
        for (x, w), (fill, stroke) in zip(zone_x, zone_fill))
    svg.parts.insert(0, under)
    for (x, w), title in zip(zone_x, L.ZONES):
        svg.text(x + 22, Y0 + 40, title, size=28, weight="bold", fill="#202124")
        if svgkit.drawn_width(title, 28) > w - 44:
            svg.problems.append(f"分区名太宽：{title}")
        svg.items.append(("zone", x, Y0, w, H, title))

    svg.height = bottom + 110
    svg.zone_bottom = zone_bottom
    return svg


def main():
    parser = argparse.ArgumentParser(description="生成 OHPCD 制品采集的架构图（SVG）。")
    parser.add_argument("--lang", choices=LANGS, help="只生成这一种语言；不给时两种都生成")
    parser.add_argument("--out", default=os.path.join(REPO, "docs", "images"), help="输出目录")
    parser.add_argument("--check", action="store_true", help="只核对，不写文件")
    args = parser.parse_args()

    problems = check_packs()
    for lang in LANGS:
        if args.lang and lang != args.lang:
            continue
        pack = load(lang)
        svg = build(pack)
        # 别的分区比流水线这一列高出很多时，把多出来的高度分给各步之间的间隔（每处至多再加 30），再画一遍。
        target = max(max(svg.zone_bottom[i] for i in (0, 1, 3, 4)), Y0 + MIN_H - 28)
        spare = (target - svg.zone_bottom[2]) / (len(pack.STEPS) - 1)
        if spare > 12:
            svg = build(pack, step_gap=min(42, 12 + spare))
        problems += svg.check()
        if not args.check:
            os.makedirs(args.out, exist_ok=True)
            path = os.path.join(args.out, f"architecture.{lang}.svg")
            svg.save(path, pack.SVG_TITLE, pack.SVG_DESC)
            print(f"已生成 {path}（宽 {svg.width}，高 {int(svg.height)}）")
    for p in problems:
        print("问题：", p)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
