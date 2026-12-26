# 架构图生成脚本 | Architecture diagram generator

[English](#english) | [简体中文](#中文)

## 中文

生成 `docs/images/architecture.zh-CN.svg` 与 `docs/images/architecture.en.svg`：制品采集组件的架构、周边仓库、制品仓库与数据去向，一图分成七块（外部来源与制品仓库、组件、流水线、Release、数据供给谁、现在还在运行的旧链路、每张表的数据关系）。

| 文件 | 内容 |
|---|---|
| `make_arch.py` | 排版与核对；`--lang zh-CN` 或 `--lang en` 只生成一种，`--check` 只核对不写文件 |
| `arch_text_zh_cn.py`、`arch_text_en.py` | 中文、英文两版图的全部文字，逐项对应 |
| `svgkit.py` | 画方框、箭头、表格、数据库的小工具，输出 SVG |
| `render.sh` | 用火狐把 SVG 渲染成 PNG，并压成 256 色；火狐没有生成新的截图时以 1 退出并写明原因，原来的 PNG 不动 |

```sh
python3 tools/diagram/make_arch.py                                   # 两种语言的 SVG
python3 tools/diagram/make_arch.py --check                           # 只核对
bash tools/diagram/render.sh docs/images/architecture.zh-CN.svg docs/images/architecture.zh-CN.png
bash tools/diagram/render.sh docs/images/architecture.en.svg docs/images/architecture.en.png
```

改了图上的文字或排版以后，要把四种文件（两种语言，SVG 与 PNG）一起重新生成并提交。

核对的内容（有问题时逐条打印，并以 1 退出；持续集成也会运行）：

- 两份文字的结构一一对应：项目名相同，列表的层数与条数相同。
- 每一个方框都放得下自己的文字，方框之间不重叠，都在各自的分区里。

依赖：Python 3、[Pillow](https://pypi.org/project/Pillow/)、Noto Sans CJK 字体（Debian、Ubuntu 上是软件包 `fonts-noto-cjk`；也可以用环境变量 `OHPCD_DIAGRAM_FONT` 指定字体文件）。渲染 PNG 另外需要火狐。

持续集成只核对并重新生成 SVG，与仓库里的比较；PNG 与渲染它的浏览器版本有关，由人在本地渲染。

## English

Generates `docs/images/architecture.zh-CN.svg` and `docs/images/architecture.en.svg`: the architecture of the artifact-collection component, its related repositories, the artifact registries and where the data goes. The diagram has seven parts (external sources and artifact registries, the component, the pipeline, Releases, who the data is supplied to, the legacy chain still running, and the data relationship of each table).

| File | Contents |
|---|---|
| `make_arch.py` | Layout and checks; `--lang zh-CN` or `--lang en` builds one language, `--check` only checks and writes nothing |
| `arch_text_zh_cn.py`, `arch_text_en.py` | All the text of the Chinese and the English diagram, item by item |
| `svgkit.py` | Small helpers for boxes, arrows, tables and databases, writing SVG |
| `render.sh` | Renders an SVG to PNG with Firefox and reduces it to 256 colours; when Firefox does not produce a new screenshot it exits with 1 and states the reason, leaving the old PNG unchanged |

```sh
python3 tools/diagram/make_arch.py                                   # both languages, SVG
python3 tools/diagram/make_arch.py --check                           # check only
bash tools/diagram/render.sh docs/images/architecture.zh-CN.svg docs/images/architecture.zh-CN.png
bash tools/diagram/render.sh docs/images/architecture.en.svg docs/images/architecture.en.png
```

After changing the text or the layout, regenerate all four files (two languages, SVG and PNG) and commit them together.

What is checked (every problem is printed and the exit status is 1; continuous integration runs the same check):

- The two text files have the same structure: the same item names, and the same nesting and number of entries in every list.
- Every box holds its own text, no two boxes overlap, and every box stays inside its own part of the diagram.

Requirements: Python 3, [Pillow](https://pypi.org/project/Pillow/) and the Noto Sans CJK font (package `fonts-noto-cjk` on Debian and Ubuntu; the environment variable `OHPCD_DIAGRAM_FONT` can point to another font file). Rendering a PNG additionally needs Firefox.

Continuous integration only checks and regenerates the SVG files, comparing them with the committed ones. PNG files depend on the browser that renders them and are rendered locally.
