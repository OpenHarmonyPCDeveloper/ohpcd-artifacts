# 架构图中文版的全部文字。英文版在 arch_text_en.py；两份的结构要一一对应（make_arch.py --check 会核对）。
# 只放文字，不放位置。

FONT_SCALE = 1.0

TITLE = "OHPCD 制品采集（ohpcd-artifacts）：架构、周边仓库、制品仓库与数据去向"
SUBTITLE = ("从左到右是数据的流向：外部来源与制品仓库 → 组件采集并保存在自己的库 → GitHub Actions 流水线生成数据包 → 发布到本仓库的 Release → 供给读方。"
            "下方灰色的带是现在还在生产上运行的旧链路，最下面是每张表的数据关系。")
BASIS = "依据：组件仓库的 README 与 docs/ 下的设计文档（2026-12-24 核对）。实线是流水线里现在就有的数据流；紫色点线是已定做法、尚未实现的以后的计划。"
SVG_TITLE = "OHPCD 制品采集：架构、周边仓库、制品仓库与数据去向"
SVG_DESC = "外部来源与制品仓库、组件、流水线、Release、读方、现在还在运行的旧链路，以及每张表的数据关系。"

LEGEND = "图例"
LEGEND_ITEMS = [
    "数据流（流水线里现在就有的）",
    "调用：流水线运行组件的子命令",
    "现在还在运行的旧链路（以后停用）",
    "以后的计划（做法已定，尚未实现）",
]

ZONES = [
    "一、外部来源与制品仓库",
    "二、制品采集组件 ohpcd-artifacts",
    "三、流水线 publish.yml（GitHub Actions）",
    "四、发布：本组件仓库的 Release",
    "五、数据供给谁",
]
OLD_ZONE = "六、现在还在生产上运行的旧链路（流水线可用以后停用；停用要用户同意）"
TABLE_TITLE = "七、数据关系：每张表的数据从哪里来、由哪件事采集、在 Release 里是哪个附件、谁在用"

# 一、外部来源与制品仓库
REG_HEADER = "制品仓库（CNB，本组织 OpenHarmonyPCDeveloper 名下）"
REGISTRIES = [
    ("PyPI 仓 pypi — api.cnb.cool", [
        "包清单（分页）、包详情、版本标签；版本详情接口给每个文件的大小",
        "需要令牌 CNB_REGISTRY_TOKEN（匿名访问回答 401）",
    ]),
    ("Conan 仓 conan — api.cnb.cool", [
        "包清单、包详情（与 conan list 的结果互相补充）",
        "需要令牌 CNB_REGISTRY_TOKEN",
    ]),
    ("PyPI 文件列表页 — pypi.cnb.cool/…/simple/<包>/", [
        "每个包的全部文件名与 SHA-256（wheel 级数据的来源）",
        "匿名可读",
    ]),
    ("Conan 制品仓 — remote ohpcd（conan.cnb.cool）", [
        "配方清单：conan list '*' -r ohpcd -f json",
        "搜索接口匿名可用，流水线登记 remote 后不登录",
    ]),
]
PUB_HEADER = "公开来源（匿名可读）与本组织的配方仓库"
PUBLIC_SOURCES = [
    ("上游适配清单 — ohos-python-support-list（GitHub，MIT）", [
        "support_list.md 的前 5 列，以及 8 个分类文件",
    ]),
    ("无需适配清单 — ohos-ports/ohos-compatible-packages（GitHub，MIT）", [
        "不需要适配的 npm 包名与版本（jsonl）",
        "目录列表经 GitHub 的接口取（带 GITHUB_API_TOKEN）",
    ]),
    ("npm 公开登记簿 — registry.npmjs.org、api.npmjs.org", [
        "搜索 @ohos-ports 下的适配包（名字、版本、发布时间）；每个包的月下载量",
        "npm Open Source Terms：只经公开接口取数，每月 500 万次以内",
    ]),
    ("brew 配方仓库 — OpenHarmonyPCDeveloper/ohpcd-brew（GitCode）", [
        "组件检出它，运行其中的 tools/gen_manifest.py 生成配方清单",
    ]),
    ("HarmonyBrew 官方配方清单 — harmonybrew.atomgit.com", [
        "只数配方的条数",
    ]),
]

# 二、制品采集组件
JOBS_HEADER = "采集的四件事（流水线依次运行）"
JOBS = [
    ("registry", "每 6 小时", [
        "读制品仓接口（PyPI 仓、Conan 仓）与 PyPI 文件列表页、版本详情接口。",
        "写 registry_packages、registry_versions、registry_files，以及与平台表同列的映像 py_packages、reg_packages。",
        "列不到包时这件事记为失败；令牌缺失或接口回答 401、403 时以 4 退出。",
        "文件列表页：版本标签变了的包每一轮都取，没有变的每天取一次；取完再向版本详情接口要每个文件的大小。",
    ]),
    ("conan", "每 6 小时", [
        "运行 conan list 取 Conan 仓的配方清单，",
        "写映像 reg_packages（不删除行）。",
    ]),
    ("support", "每天", [
        "读上游适配清单、npm 搜索与月下载量、",
        "以及无需适配清单。",
        "写映像 py_support、py_support_daily、",
        "npm_packages、npm_daily、",
        "support_sync_state。",
        "热门制品统计另读制品仓的两个仓（要令牌），",
        "写 hot_packages_stats。",
    ]),
    ("brew", "每小时（定时器每 30 分钟）", [
        "检出配方仓库并运行其中的脚本，写 brew-manifest.json；另数官方配方的条数。",
    ]),
]
OTHER_HEADER = "其余子命令与核对程序"
OTHER = [
    ("package", ["从自己的库生成数据包：13 个附件、release.json、SHA256SUMS"]),
    ("state save / restore", ["把数据目录顶层的文件存成状态包 state.tar.gz，或取回来"]),
    ("due", ["按周期判断这一次要运行哪几件事"]),
    ("contractcheck", ["核对数据包与状态附件；判断这一期要不要建 Release"]),
    ("python-load / python-reload", ["生成装进平台 Python 两张表的 5 个文件（由人用 psql 执行）"]),
    ("serve", ["本机套接字上的控制接口（备用部署方式里由网关调用）"]),
    ("export", [
        "把清单推到 distro 的 data 分支；",
        "流水线第一版不运行它。",
    ]),
    ("compare / seed-adapted", ["切换时把组件的库与平台的表逐个比对"]),
]
DB_TITLE = "组件自己的库 artifacts.db（SQLite，在数据目录里）"
DB_LINES = [
    "四件事把结果写进这个库。",
    "runs：每一次运行一行（成功与否、起止时间、错误）",
    "registry_packages、registry_versions、registry_files：制品仓的包、版本、文件",
    "support_rows：上游适配清单的每一行",
    "映像（与平台的表同列）：py_support、py_support_daily、py_packages、",
    "npm_packages、npm_daily、reg_packages、hot_packages_stats、support_sync_state",
    "数据目录顶层的其他文件：brew-manifest.json；不推送时另有 fingerprints.json",
]
CONF_TITLE = "设置与凭据"
CONF_LINES = [
    "凭据只从环境变量读，不写进任何文件。CNB_REGISTRY_TOKEN（用户名固定是 cnb）：registry 与 support 的热门制品统计读制品仓时用。",
    "OHPCD_DB_URL：写平台的表、比对时用；OHPCD_GIT_PUSH_TOKEN、BREW_JWS_PRIVATE_KEY：export 推送与签名时用。",
    "OHPCD_ARTIFACTS_CONTROL_TOKEN：控制接口；流水线另用 GitHub 自动提供的 GITHUB_TOKEN 建 Release。",
    "GITHUB_API_TOKEN（流水线里由 Actions 提供）：support 列无需适配清单的目录时读 GitHub 的接口用。",
]

# 三、流水线
PIPELINE_TAG = "流水线"
STEPS = [
    ("触发", ["手动触发，可以指定只运行哪几件事；定时触发每小时一次，按周期判断。"]),
    ("1  取源码、编程序", ["编出 ohpcd-artifacts 与 contractcheck。"]),
    ("2  恢复状态", ["先试 Actions 缓存，再试上一期 Release 里的状态附件；都没有就按冷启动处理。"]),
    ("3  准备环境", ["按带摘要的清单装固定版本的 Conan 2；登记制品仓（不登录）；写流水线用的设置文件。"]),
    ("4  采集", ["collect.sh 先用 due 判断要运行哪几件事，再依次运行左边的四件事；制品仓令牌只交给 registry 与 support，GITHUB_API_TOKEN 只交给 support。"]),
    ("5  存状态", ["把组件的库与数据目录顶层的文件存成这一期的状态附件 state.tar.gz。"]),
    ("6  生成数据包并核对", ["package 生成 13 个附件、release.json、SHA256SUMS；contractcheck check-release 逐个核对。"]),
    ("7  判断这一期要不要建 Release", ["平台各表的主数据与上一期不同才建；没有变化时，距上一期满 6 小时也建一期。"]),
    ("8  建 Release（另一个作业，有写权限）", ["建草稿并上传，把附件下载回来逐个核对，通过才发布。"]),
    ("9  把状态存进缓存", ["这一次运行都成功才走到这一步：建没建 Release 都存，给下一次运行用。"]),
]

# 四、发布
REL_TAG_TITLE = "一期 Release：标签 catalog-<世界时的日期>-<时分>"
REL_TAG_LINES = [
    "有变化才建，正常运行每天约 4 期；保留最近 14 天，不覆盖已经发布的每一期。",
]
STATE_TITLE = "state.tar.gz — 状态附件"
STATE_LINES = [
    "组件的库与数据目录顶层的文件。只给流水线下一次运行取回状态用，读方不取它。",
]
ATT_TITLE = "数据包 platform/ 下的 13 个附件（每个是一张表的全部行，jsonl.gz，一行一条）"
ATT_HEAD = ["表", "主数据附件", "易变数据附件"]
ATT_ROWS = [
    ("python_support", "有", "有：同步时间等"),
    ("python_packages", "有", "有：uploaded_at、拉取次数"),
    ("reg_packages", "有", "有：updated_at、拉取次数"),
    ("npm_packages", "有", "有：同步时间等"),
    ("python_support_daily", "有", "—"),
    ("npm_daily", "有", "—"),
    ("python_wheels", "有", "—"),
    ("support_sync_state", "—", "有"),
    ("hot_packages_stats", "—", "有"),
]
ATT_NOTE = ("附件名是 platform/<表名>.jsonl.gz，易变数据再加 .volatile。主数据是内容变了才是新的列；易变数据是拉取次数、每行的同步时间，"
            "以及每次采集都会变的两张小表。两类都是完整的数据，读方只下载与自己手里内容不同的。")
MANIFEST_TITLE = "release.json — 说明文件"
MANIFEST_LINES = [
    "标签、仓库名、生成时间、是否冷启动；",
    "每个附件的字节数、SHA-256 与行数。",
]
SUMS_TITLE = "SHA256SUMS — 校验文件"
SUMS_LINES = [
    "每个附件与 release.json 各一行，",
    "写法与 sha256sum 的输出相同。",
]
PUB_TITLE = "发布前后"
PUB_LINES = [
    "建草稿并上传 15 个文件。",
    "把附件下载回来，逐个核对字节数与 SHA-256；核对通过才发布，并标成最新一期。",
    "删除 14 天以前的 Release（不删最新的一期与上一期）。",
]
LATER_TITLE = "以后再加"
LATER_LINES = [
    "发布签名 SHA256SUMS.jws.json、按任务编号查发布结果的小索引 task-index.jsonl.gz、发布记录文件。",
]

# 五、数据供给谁
READERS_NOTE = "数据包的读者总览（下面画的是第 2、3 行；第 4 行的读方见最下方灰色的带）："
READERS_HEAD = ["谁在读", "读什么", "从哪里读", "状态"]
READERS_ROWS = [
    ["流水线的下一次运行", "上一期的 state.tar.gz", "本仓库的 Release；Actions 缓存", "现在就有"],
    ["网站的取用任务（Go 版网关的模块）", "13 个附件、release.json、SHA256SUMS", "直连 Release；主数据先从 AtomGit 取", "以后的计划"],
    ["判定贡献者任务的程序", "版本目录里的小文件与小索引", "只读取用任务放好的版本目录", "以后的计划"],
    ["网关、门户网页、DevBox、PolarisTerm 等", "6 个文件、指纹文件、brew 配方清单", "AtomGit 按 blob 编号下载", "现在就在读"],
]
READERS_NOTE2 = "现在的读方都不核对校验值。都改读 Release 以后，data 分支要不要继续推送另行决定。"
FUT_HEADER = "以后的读方（做法已定，尚未实现）"
INGEST_TITLE = "网站的取用任务（放在改写中的 Go 版网关里，是一个单独的模块）"
INGEST_LINES = [
    "发布通知到达时取一次，另外每小时核对一次。先核对校验文件、说明文件与每个附件的字节数、SHA-256、行数，"
    "全部通过才换上；小文件与易变数据直连 Release 下载，主数据先从 AtomGit 按编号取。失败时整批不用，继续用上一次的，按 1、5、15 分钟重试。",
]
LOAD_TITLE = "组件的「写平台的表」子命令（在平台的服务器上运行）"
LOAD_LINES = [
    "读 platform/ 下的附件与说明文件，一张表一个事务；",
    "9 张表都写完才记下「已用上这个标签」。",
]
PLATFORM_DB_TITLE = "平台的数据库（PostgreSQL）"
PLATFORM_DB_LINES = [
    "python_support、python_support_daily",
    "python_packages、python_wheels",
    "reg_packages",
    "npm_packages、npm_daily",
    "support_sync_state、hot_packages_stats",
    "现在由旧链路写入；以后由上面的子命令写入。",
]
JUDGE_TITLE = "判定贡献者任务是否完成的程序"
JUDGE_LINES = [
    "只读取用任务核对后放好的版本目录：三个小文件，以及按任务编号查发布结果的小索引。",
    "小索引加进 Release 以后才能做。",
]
PAGES_TITLE = "网站的页面与接口（已经在读这 9 张表）"
PAGES_LINES = [
    "例如包列表与「已适配」的判定、分类统计的最近更新时间、支持列表、每日新增数、热门制品统计。",
]
FUT_NOTE = "这三项（取用任务、写平台的表、判定程序）都还没有实现；取用任务与发现服务、DevBox 的对接也在以后的计划里。"

# 六、旧链路
OLD = [
    ("平台仓库里的采集脚本与定时器（Python，读同样的外部来源）", [
        "support_sync.py 每天 04:40（末尾调用 hot_packages.py）",
        "网关进程内的 cnb-sync 每 6 小时",
        "registry_collector.py 每 6 小时",
        "brew_sync.py 每 30 分钟",
    ]),
    ("平台的数据库（PostgreSQL）", [
        "9 张表，与右上图是同一个数据库",
        "现在由这些脚本直接写入",
    ]),
    ("旧导出：distro 仓库的 tools/gen_catalogs.py", [
        "定时器 ohpcd-catalog-export，每小时一次",
        "连平台数据库生成文件，有变化才提交并推送",
        "推送后写出指纹文件（每个文件的 blob 编号与字节数）",
    ]),
    ("distro 仓库（OpenHarmonyPCDeveloper/distro）的 data 分支", [
        "catalog/ 下 6 个文件：python-status、python-packages、npm-packages、conan-packages 四个清单，manifest.json，ohpcd-brew-formula.jws.json",
        "另有只写在暂存目录的三份站点清单（软件中心、文档站、技能市场）",
    ]),
    ("现在的读方（都从 raw.atomgit.com 按 blob 编号下载，不核对校验值）", [
        "网关（Python 版；Go 版改写中）：发现接口 /api/discovery、目录接口、brew 接口；读本地的指纹文件、endpoints.json、manifest.json、brew 配方清单",
        "门户网页的开发资源页：读 manifest.json",
        "DevBox：读 5 个目录文件",
        "PolarisTerm（ai-terminal）：读 python-status、python-packages、manifest.json",
        "brew 配方页：经网关跳转取签名的配方清单",
    ]),
]
OLD_NOTE = ("这 6 个文件的内容与位置不变；第一版流水线不运行 export，不更新 data 分支。备用部署方式（组件装在生产服务器上）里，组件的 export 推送同样的 6 个文件并新增 python-wheels.json.gz，"
            "python-load 生成的装载文件由人用 psql 装进 Python 两张表。")

# 七、数据关系
DATA_HEAD = ["平台的表", "数据来自", "采集的事", "Release 里的附件", "谁在用（网站的页面与接口读平台的表）"]
DATA_ROWS = [
    ("python_support", "上游适配清单的前 5 列；制品仓的两个仓补充的行（source 是 registry_only）", "support、registry", "主数据 + 易变数据",
     "支持列表。平台里另有上报接口写进来的行（source 是 api_report），只在平台里，不进附件"),
    ("python_support_daily", "python_support 的每日快照", "support", "主数据", "每日新增数"),
    ("python_packages", "制品仓 PyPI 仓 pypi 的包、版本与详情", "registry", "主数据 + 易变数据", "包列表；「已适配」按 uploaded_at 或 registry_address 不为空来判定"),
    ("python_wheels", "PyPI 文件列表页给的文件名与 SHA-256；版本详情接口给的文件大小（size 为 0 表示未知）", "registry（由 registry_files 得出）", "主数据",
     "wheel 级数据"),
    ("reg_packages", "制品仓 Conan 仓 conan 的包清单与详情；conan list 的配方清单", "registry、conan", "主数据 + 易变数据", "包列表里各个版本按 updated_at 从新到旧排；分类统计的「最近更新时间」"),
    ("npm_packages", "npm 搜索得到的 @ohos-ports 下的适配包", "support", "主数据 + 易变数据", "npm 适配包列表"),
    ("npm_daily", "npm_packages 的每日快照", "support", "主数据", "每日新增数"),
    ("support_sync_state", "support 每一轮同步完成的时刻", "support", "易变数据", "接口原样带给前端"),
    ("hot_packages_stats", "制品仓 PyPI 仓、Conan 仓的清单与 npm 月下载量", "support（热门制品统计，要令牌）", "易变数据", "热门制品统计"),
    ("（不进附件）brew 配方清单", "ohpcd-brew 仓库里的脚本生成的 brew-manifest.json", "brew", "没有附件；随状态附件保存", "网关的 brew 目录接口读它（现在由旧的 brew_sync.py 生成）"),
]
DATA_NOTE = ("说明：附件里的行是完整数据，不是增量；写进平台的表时，python_packages 与 reg_packages 要等 registry 这一轮成功、说明文件里允许删除，才会删除列表里已经没有的行。"
             "周期是流水线里的值（registry、conan 各 6 小时，support 每天，brew 每小时）；备用部署方式里定时器的周期见上方灰色的带。")
