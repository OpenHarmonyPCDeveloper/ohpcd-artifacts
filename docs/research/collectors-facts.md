# 语言运行时制品与三方库采集代码：事实文件

[English](../en/research/collectors-facts.md) | 简体中文

- 调研时间：2026-12-20 22:52 至 23:23（`date` 输出 `2026-12-20 22:52:45`、`2026-12-20 23:23:32 +0800`）。
- 代码基线：平台仓库 `ECS/` 是嵌套在工作区里的独立 git 仓库，HEAD 为 `0a31476`；本文件引用的 `ECS/backend/` 下各文件，`git status --short` 对这些路径输出为空。Go 仓库 HEAD 为 `ebc1eaa`。
- 路径约定：未注明时，路径相对工作区根目录（仓库 `<私有工作区仓库>`）；「Go 仓库」指与工作区并列的 `ohpcd-system` 目录里的 `ohpcd-platform-go` 仓库。出处写成「路径:行号」。只写「:行号」而不带文件时，指同一行里它前面最近出现的那个文件（可以只有文件名，例如 `084_support_sync.sql`）；同一行里它前面没有出现文件时，指所在小节标题里的文件（第 2 节各表指 `ECS/backend/shared/schema_pg.sql`；迁移脚本的文件名在 `ECS/backend/migrations/` 下；4.4 节的单元文件在 `ECS/_archive/ops-history/systemd/` 下）。
- 行数约定：「总行数」是文件里换行符的个数；「非空非注释行」是不以 `#` 开头且不是空白的行，文档字符串计入其中。
- 方式：只读。没有运行任何采集脚本、平台后端代码或测试（只用临时脚本核对了本文件里的出处）；没有连接服务器或数据库；没有打开任务列出的凭据文件，没有读取 `ECS/_ops/` 目录下的任何文件；没有读取任何环境变量的取值；没有读取 `20261218/` 目录。联网只用于第 7 节列出的 5 个页面。
- 另一份调研 `dev/backend-go/调研/采集器脚本-调研.md` 写于平台仓库 HEAD `b5cb3d8`；本文件的行号以本次实际读到的 `0a31476` 为准。

## 结论先行

1. 写这些表的代码有三处：定时脚本 `ECS/backend/collector/support_sync.py` 写 `python_support`、`python_support_daily`、`npm_packages`、`npm_daily`、`support_sync_state`；`ECS/backend/collector/hot_packages.py` 写 `hot_packages_stats`；网关进程里的 `ECS/backend/gateway/services/cnb_sync_service.py` 写 `python_packages` 和 `reg_packages`。`ECS/backend/collector/registry_collector.py` 经网关的 `registry_repo` 写 `reg_packages`。`brew_sync.py` 只写一个 JSON 文件，`package_classifier.py` 是纯函数库，两者都不写数据库。
2. `python_wheels` 表在全仓库没有任何非测试代码写入；非测试代码里只有一处读取（包详情接口）。写入它的只有测试代码和一条格式化时间戳的迁移语句。
3. CNB 同步在网关进程里以进程内周期任务运行，默认间隔 21600 秒（6 小时），没有命令行入口；默认只同步 `conan`、`pypi` 两类；删除旧数据默认只对 `pypi` 放开。
4. 「来源是上报接口的行不覆盖」这条判断只出现在 `support_sync.py` 写 `python_support` 时，只保护 `flag` 和 `success_date` 两列；同一语句里的 `version`、`last_seen` 仍会被改写，`category` 在新值不是 `other` 时也会被改写。上报接口自己写入时不区分来源，一律覆盖，并把 `source` 写成 `api_report`。
5. 上游支持列表表格末尾新增的「已适配 Python 版本」列现在没有被读取：解析函数只取每行前 5 格。
6. Go 仓库里没有这些采集代码的 Go 实现；`backend-go/` 与 `portalapi/` 里只有读这些表的接口代码。Go 仓库的 `backend/` 目录是 Python 后端的一份副本，里面有同样的 Python 采集脚本。
7. `ECS/backend/gateway/routers/report.py` 里核实制品仓后写 `python_packages` 的语句有两处与现行建表语句对不上：冲突列写的是 `name`，而表的唯一约束是 `(name, version)`；插入语句没有给出 `category` 列，而该列非空且没有默认值。这两处在运行时的实际表现没有核实（见第 7 节）。

## 1. 六个采集脚本逐个的事实

### 1.1 `ECS/backend/collector/support_sync.py`

总行数 803，非空 700，非空非注释 666。

**入口与命令行参数**

- 入口是 `python -m collector.support_sync`，可带 `--only python` 或 `--only npm`；不带参数时两个源都跑（`:22-25`、`:763-766`、`:777`、`:783`）。
- 无论是否带 `--only`，流程末尾都会调用一次热门制品采集（`:789-796`）。
- 文件头写明由 systemd 定时器 `ohpcd-support-sync.timer` 在 04:40 触发（`:1`）。

**读入的外部地址**

环境变量名与代码里的默认地址如下；没有读取任何环境变量的取值。

| 用途 | 环境变量名 | 代码里的默认地址 | 出处 |
|---|---|---|---|
| Python 支持列表（Markdown） | `OHPCD_SUPPORT_LIST_URL` | `https://ohos-python.github.io/ohos-python-support-list/support_list.md` | `:51-54` |
| npm 搜索接口 | `OHPCD_NPM_SEARCH_URL` | `https://registry.npmjs.org/-/v1/search` | `:55-57` |
| GitHub 上无需适配清单的目录列表 | `OHPCD_GH_CONTENTS_URL` | `https://api.github.com/repos/ohos-ports/ohos-compatible-packages/contents/data` | `:61-64` |
| 同一清单的原始文件基地址 | `OHPCD_GH_RAW_BASE` | `https://raw.githubusercontent.com/ohos-ports/ohos-compatible-packages/main/data` | `:65-68` |
| 分类文件的基地址 | `OHPCD_PY_CATEGORY_BASE` | `https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories` | `:200-204` |

- npm 搜索的固定参数：搜索词是带引号的 `"@ohos-ports"`，每页 250 条，起始偏移逐页递增（`:58-59`、`:357-361`）。
- 分类文件共 8 个，文件名是 `ai-ml`、`data-science`、`database`、`dev-test`、`office`、`other`、`system-cloud`、`web-network` 加 `.json`（`:205-208`、`:336`）。
- 无需适配清单：先取目录列表，再对每个 `.jsonl` 文件用返回里的 `download_url`，没有这个字段时拼「基地址/文件名」（`:393-400`）。
- 请求头只有 `User-Agent: ohpcd-support-sync/1.0` 和 `Accept: application/json`，不带任何凭据（`:72`、`:751-756`）。
- 还读本库的 `python_packages`（取 `name`、`version`，`:653-661`）以及 `python_support`、`npm_packages` 两张表（算每日快照，`:494-507`、`:587-599`）。

**写入的表、列与方式**

| 表 | 方式 | 列 | 出处 |
|---|---|---|---|
| `python_support` | 插入；按 `name` 冲突时更新 | 插入：`name`、`version`、`flag`、`success_date`、`category`、`first_seen`、`last_seen`。更新：`version`、`flag`、`prev_success_date`、`success_date`、`category`、`last_seen` | `:443-479` |
| `python_support`（制品仓补充行） | 插入；按 `name` 冲突时更新 | 插入：`name`、`version`、`flag`（固定 `'是'`）、`success_date`（固定 NULL）、`category`、`source`（固定 `'registry_only'`）、`first_seen`、`last_seen`。更新：`version`、`last_seen` | `:672-685` |
| `python_support` | 删除 | 删除条件：`source = 'registry_only'` 且 `name` 不在 `python_packages` 里；每次运行都执行 | `:687-692` |
| `python_support_daily` | 插入；按 `date` 冲突时更新 | `date`、`total`、`native`、`pure`、`in_progress`、`new_rows`、`newly_succeeded` | `:490-517` |
| `npm_packages` | 插入；按 `name` 冲突时更新 | 插入：`name`、`version`、`type`、`is_platform_binary`、`published_at`、`first_seen`、`last_seen`。更新：`version`、`type`、`is_platform_binary`、`published_at`（新值为空时保留旧值）、`last_seen` | `:550-567` |
| `npm_packages` | 删除 | 删除条件：`type = 'adapted'` 且 `name` 不以 `@ohos-ports/` 开头；每次写完 npm 包后执行 | `:568-573` |
| `npm_daily` | 插入；按 `date` 冲突时更新 | `date`、`adapted_total`、`adapted_main`、`adapted_platform`、`compatible`、`new_adapted` | `:583-606` |
| `support_sync_state` | 插入；按 `key` 冲突时更新 | `key`、`value`；键名是 `python_last_sync_at` 和 `npm_last_sync_at` | `:622-634`、`:75-76` |

- 「在制品仓」的判据（每日快照用）：`python_packages` 里有同名的行，且 `uploaded_at` 或 `registry_address` 至少一个非空（`:414-420`）。
- 每日快照只统计当天见到过的行（`last_seen` 不早于当天，`:507`、`:599`）；日期取 UTC 日期（`:174-179`）。
- 制品仓补充行：取「在 `python_packages` 里有、在 `python_support` 里没有」的包名（`:655-659`）；这条查询没有排序，也没有按 `uploaded_at`、`registry_address` 过滤。

**来源保护**

- 更新 `python_support` 时，如果已有行的 `source` 是 `api_report`，`flag` 和 `success_date` 保留旧值（`:455-459`、`:468-472`）。
- 同一条更新语句里，`version` 无条件改写（`:451`）；`category` 在新值不是 `other` 时改写（`:473-477`）；`last_seen` 无条件改写（`:478`）；`source` 列不在更新列表里（`:450-478`）。
- `npm_packages` 没有 `source` 列，更新时不区分来源（`:558-564`）。

**失败时的处理**

- HTTP 重试：传输层错误和 5xx 最多尝试 3 次，间隔 1 秒、2 秒（`:70`、`:113-118`、`:133-137`）；429 最多再试 5 次，等待 5、15、45、135 秒，响应头里的 `Retry-After` 更大时用它（`:119-132`）；其余 4xx 不重试，直接抛出（`:138-139`）。
- 分类文件：单个文件失败只记警告并跳过，文件之间间隔 0.3 秒（`:334-345`）。
- npm 搜索：每页之间间隔 0.8 秒（`:377`）；最多 100 页（`:60`、`:372-375`）；搜索结果里只保留名字以 `@ohos-ports/` 开头的包（`:366-367`）。
- 空结果：支持列表解析出 0 行时抛异常，此时尚未写库（`:703-704`）；npm 已适配搜索结果为空时抛异常，此时尚未写 npm 的任何表（`:728-729`）。
- 写库：每个写库函数各自开一个会话并提交（`:482`、`:518`、`:574`、`:609`、`:634`、`:693`）。会话在块内出现异常时回滚（`ECS/backend/shared/db.py:205-210`）；此前已经提交的写入不回滚。
- Python 源的执行顺序是：更新支持列表、合并制品仓补充行、写当日快照、写状态键（`:709-714`）。中途失败时，前面的写入留在库里，状态键 `python_last_sync_at` 不更新。
- 主流程：Python 源与 npm 源各放在独立的异常处理里，失败只记日志并把退出码置为 1（`:777-788`、`:798`）；热门制品采集另起一个异常处理，失败只记日志，不影响退出码（`:789-796`）。
- 没有失败后的清理动作；下一次运行会重新执行上述插入、更新和两条删除语句。

**依赖的平台模块**

- `shared.dialect`：`ts_cmp`（顶层导入，`:43`），`is_pg`（`:145`、`:161`、`:176`）。
- `shared.timeutil`：`parse_iso_utc`（`:164`）、`now_iso_utc`（`:170`）。
- `shared.db.get_session`（`:427`、`:487`、`:535`、`:579`、`:623`、`:649`）。`shared/db.py` 自身导入网关的配置加载（`ECS/backend/shared/db.py:26`）。
- `collector.hot_packages.collect_hot_packages`（`:792`）。
- 第三方库：`httpx`、`sqlalchemy`（`:40-41`）。

### 1.2 `ECS/backend/collector/registry_collector.py`

总行数 319，非空 254，非空非注释 235。

**入口与命令行参数**

- 没有命令行参数。入口是 `python -m collector.registry_collector`，固定以 `ConanClient(remote="ohpcd")` 调用 `collect_all`（`:313-319`）；也可以导入后调用 `collect_all(client=..., fetch_info=False)`（`:10-12`、`:253-257`）。
- 文件注释写明入口对应 `ohpcd-collector.service`（`:314`）。

**读入**

- 不读 HTTP 接口，也不用环境变量。数据来自在本机用子进程调用 `conan` 命令行：`conan list * -r ohpcd -f json`，超时 600 秒（`:163-167`、`:318`）。
- `fetch_info` 为真时，每个包再调用一次 `conan graph info <名>/<版本> --format json`，超时 60 秒（`:178-186`）；默认为假（`:256`）。
- 本机找不到 `conan` 可执行文件时抛 `RuntimeError`（`:44-45`）。

**写入的表、列与方式**

- 写 `reg_packages`。本脚本自己不写 SQL，而是组装 `PackageUpsertInput` 后调用 `gateway.services.registry_service.bulk_upsert`（`:267`、`:304`），再由 `ECS/backend/gateway/repositories/registry_repo.py` 执行。
- 组装的字段：`name`、`version`、`category`（来自 `classify(name)`）、`license`、`homepage`、`deps`（`:289-298`）。不传 `description`、`pull_count`、`web_url`、`pusher`、`registry_address`。
- `registry_repo.upsert_package` 先按 `name` 加 `version` 查已有行（`ECS/backend/gateway/repositories/registry_repo.py:185`）：
  - 已有：`UPDATE reg_packages SET category, license, homepage, description, deps, pull_count, web_url, pusher, registry_address, updated_at`；其中后四列新值为空时保留旧值；`category`、`license`、`homepage`、`description`、`deps` 五列直接用本次传入的值改写，而采集脚本传入的 `license`、`homepage` 是空值（`ECS/backend/gateway/repositories/registry_repo.py:188-220`）。
  - 没有：`INSERT INTO reg_packages (name, version, category, license, homepage, description, deps, pull_count, web_url, pusher, registry_address, synced_at, created_at, updated_at)`，其中 `pull_count` 为空时写 0（`ECS/backend/gateway/repositories/registry_repo.py:222-250`）。
- 每一行写入后立即提交（`ECS/backend/gateway/repositories/registry_repo.py:219`、`:251`）。没有删除。

**来源保护**

- `reg_packages` 没有 `source` 列，更新时不区分来源（`ECS/backend/gateway/repositories/registry_repo.py:189-202`）。

**失败时的处理**

- 列包失败（`RuntimeError`）：记错误日志，返回 0，不写库（`:271-275`）。
- 取包详情失败：记警告，按空结果处理（`:187-189`）。
- 单个包写入抛 `OhpcdException`（例如依赖列表无法序列化、插入时唯一冲突）：跳过该包，继续其余包（`ECS/backend/gateway/repositories/registry_repo.py:274-281`、`:252-256`）。
- 没有包可写时返回 0（`:300-302`）。没有清理动作。

**依赖的平台模块**

- `collector.package_classifier.classify`（`:23`）。
- 网关的数据模型 `gateway.schemas.registry.PackageDep`、`PackageUpsertInput`（`:24`）；字段与长度限制见 `ECS/backend/gateway/schemas/registry.py:73-91`。
- `gateway.services.registry_service.bulk_upsert`（`:267`）。

**注释与代码的对应**

- `cnb_sync_service.py` 的文件头写「定时任务（collector/registry_collector.py 可选集成）」（`ECS/backend/gateway/services/cnb_sync_service.py:14`）；管理端接口的注释写「collector 定时任务仍直接调用 cnb_sync_service.sync_all（见 collector/registry_collector.py）」（`ECS/backend/gateway/routers/admin.py:178`）。
- `registry_collector.py` 全文没有导入或调用 `cnb_sync_service`（本文件 `:14-24` 的导入清单，以及 `collect_all` 的函数体 `:253-310`）。

### 1.3 `ECS/backend/collector/hot_packages.py`

总行数 211，非空 180，非空非注释 178。

**入口与命令行参数**

- 没有命令行参数。可单独运行 `python -m collector.hot_packages`（`:11`、`:208-211`）；平时由 `support_sync.py` 的主流程末尾调用 `collect_hot_packages()`（`ECS/backend/collector/support_sync.py:791-793`）。
- 另有读函数 `load_hot_packages()`，供接口 `/api/ecosystem/hot-packages` 使用（`:187-205`；`ECS/backend/gateway/routers/dashboard.py:166-178`）。

**读入**

- CNB 制品仓的包列表：通过网关的 `CnbRegistryClient.list_packages`，对 `("pypi", "pypi")` 和 `("Conan", "conan")` 各遍历一遍，每页 100 条（`:27`、`:41-61`、`:151-152`）。地址、认证来自网关配置（见 1.6）。第二个参数里的仓库名首字母大写，会原样进入接口地址的路径（`:151-152`；`ECS/backend/gateway/services/cnb_registry_client.py:100`）。
- 本库 `npm_packages` 里 `type = 'adapted'` 的包名（`:95-101`）。
- npm 下载量：逐个包请求 `https://api.npmjs.org/downloads/point/last-month/<去掉 @ohos-ports/ 前缀的包名>`；这个地址直接写在代码里，没有环境变量（`:101`、`:110`）。

**写入的表、列与方式**

- 写 `hot_packages_stats`，每个仓一行：`repo`（`pypi`、`conan`、`npm`）、`stats_date`、`payload`（整段统计的 JSON 文本）、`generated_at`（`:155-177`）。
- PostgreSQL：插入，按 `repo` 冲突时更新这四列（`:158-168`）。其他方言：`INSERT OR REPLACE`（`:170-176`）。没有删除。
- `payload` 的结构：`total_packages`、`packages_with_downloads`、`total_downloads`、`top50`（CNB 两个仓，`:74-82`）；`total_packages`、`month_total`、`coverage`、`top50`、`note`（npm，`:131-141`）。
- `stats_date` 取服务器本地日期（`:31-32`）。

**来源保护与拉取不完整时的处理**

- 表以 `repo` 为主键，更新时不区分来源（`:158-168`）。
- 这个脚本里没有「拉取不完整」的判断：接口调用失败时客户端返回空结果（`ECS/backend/gateway/services/cnb_registry_client.py:105-110`、`:120-122`），这个脚本按「本页为空」结束翻页（`ECS/backend/collector/hot_packages.py:54-56`），随后按已取到的数据计算并写库（`:65-82`、`:156-177`）。
- 翻页在「本页不足 100 条」时结束，页数上限 200（`:59-63`）。

**失败时的处理**

- npm 下载量：并发 3，每个请求前等 0.15 秒，超时 15 秒；429 等 30 秒后重试一次；其他状态码和异常都按「该包无数据」跳过（`:28`、`:105`、`:111-126`）。
- 两个 CNB 仓的采集或 npm 采集抛出异常时，异常向上传给调用方；在 `support_sync.py` 里只记日志（`ECS/backend/collector/support_sync.py:791-795`）。单独运行时异常直接抛出（`:208-211`）。
- 写库在一个会话里完成，三个仓一起提交（`:156-177`）。没有清理动作。

**依赖的平台模块**

- `gateway.config.get_settings().cnb_registry`、`gateway.services.cnb_registry_client.CnbRegistryClient`（`:43-47`）。
- `shared.timeutil.now_iso_utc`（`:36`）、`shared.db.get_session`（`:92`、`:146`、`:189`）、`shared.dialect.is_pg`（`:147`）。
- 第三方库：`httpx`、`sqlalchemy`（`:22`、`:93`、`:148`）。

### 1.4 `ECS/backend/collector/brew_sync.py`

总行数 143，非空 120，非空非注释 116。

**入口与命令行参数**

- 没有命令行参数。入口是 `python -m collector.brew_sync`，调用 `run()`（`:106`、`:141-143`）。文件头写由定时器 `ohpcd-brew-sync.timer` 每 30 分钟触发（`:13-14`）。

**读入**

- Git 仓库 `https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git`，检出到本机目录 `<配方仓库目录>`（`:27-28`）；已有检出时先 `fetch` 再硬重置到远端跟踪分支（`:85-103`）。没有环境变量。
- 仓库内的生成脚本 `tools/gen_manifest.py`（`:30`、`:119-122`）。
- 官方配方清单 `https://harmonybrew.atomgit.com/api/formula.jws.json`，超时 120 秒（`:33-34`、`:41-45`）。

**写入**

- 不写任何数据库表。
- 写文件 `<平台数据目录>/brew-manifest.json`：先由生成脚本写出，再把 `core_formula_count` 写进去（先写临时文件再替换，`:29`、`:66-82`、`:135-136`）。
- 网关读这个文件的位置：`ECS/backend/gateway/routers/brew.py:22-23`、`:35`。

**失败时的处理**

- Git 更新失败：已有旧文件时沿用旧文件并返回状态（`:108-116`）；没有旧文件时抛出异常（`:117`）。
- 生成脚本的退出码不是 0 或 2：已有旧文件时沿用旧文件（`:126-131`）；否则抛出异常（`:132`）。
- 官方清单拉取或解析失败：保留文件里原有的 `core_formula_count`；原来也没有时不写这一项（`:54-63`、`:73-77`）。
- 没有清理动作。

**依赖的平台模块**

- 只用 Python 标准库（`:17-24`）；没有导入 `shared`、`gateway` 或其他采集脚本。

### 1.5 `ECS/backend/collector/package_classifier.py`

总行数 119，非空 100，非空非注释 86。

- 纯函数库，不单独运行，不读外部地址或文件，不写数据库，没有环境变量（`:1-12`）。
- `classify(name, hint=None)`：取包名第一个斜杠之前的部分并转成小写，按规则表顺序做「包含」匹配，第一条命中的规则给出分类；没有命中返回 `uncategorized`（`:81-106`）。
- 规则表共 40 条、11 个分类，顺序即优先级（`:23-75`）。
- 另有 `is_valid_package_name`（`:109-114`）和 `known_categories`（`:117-119`）。
- 调用方：`registry_collector.py` 只传包名（`ECS/backend/collector/registry_collector.py:293`）；`cnb_sync_service.py` 另外把包描述作为提示文字传入（`ECS/backend/gateway/services/cnb_sync_service.py:155`）。

### 1.6 `ECS/backend/gateway/services/cnb_sync_service.py` 与 `ECS/backend/gateway/services/cnb_registry_client.py`

`cnb_sync_service.py` 总行数 453，非空 392，非空非注释 370。`cnb_registry_client.py` 总行数 275，非空 246，非空非注释 238。两者都在网关进程里运行。

**入口**

- 没有命令行入口。调用方有三处：
  - 网关的进程内周期任务 `cnb-sync`（`ECS/backend/gateway/services/scheduler.py:365-374`、`:393-422`）。
  - 接口 `POST /api/internal/registry/sync`，可用查询参数 `only` 指定仓库名列表（`ECS/backend/gateway/routers/internal.py:43-61`）。
  - 接口 `POST /api/admin/scheduler/tasks/{task_name}/trigger`，按任务名手动触发（`ECS/backend/gateway/routers/admin.py:230-238`）。
- 文件头写的入口是 `POST /admin/registry/sync`（`ECS/backend/gateway/services/cnb_sync_service.py:13`）；管理端接口的注释写这个地址已经移到 `/api/internal/registry/sync`（`ECS/backend/gateway/routers/admin.py:175-177`）。

**调用的 CNB 接口地址**

基地址默认 `https://api.cnb.cool`，组名默认 `OpenHarmonyPCDeveloper`（`ECS/backend/gateway/config.py:147`、`:152`）。这两项只能通过配置文件 `cnb_registry` 段改，没有对应的环境变量（`ECS/backend/gateway/config.py:398-415` 只处理用户名、令牌、清理范围三项）。

| 接口 | 地址 | 出处 |
|---|---|---|
| 列出仓库里的包（单页） | `GET <基地址>/<组>/<仓库名>/-/packages?type=<类型>&page=<页码>&page_size=<每页条数>` | `ECS/backend/gateway/services/cnb_registry_client.py:99-104` |
| 单个包的详情 | `GET <基地址>/<组>/<仓库名>/-/packages/<类型>/<包名>`，可在末尾加 `/<版本>` | `ECS/backend/gateway/services/cnb_registry_client.py:242-247` |
| 单个包的全部版本标签（分页） | `GET <基地址>/<组>/<仓库名>/-/packages/<类型>/<包名>/-/tags?page=<页码>&page_size=<每页条数>` | `ECS/backend/gateway/services/cnb_registry_client.py:195-201` |

- 支持的类型参数是 `conan`、`pypi`、`npm`、`cargo`、`maven`（`ECS/backend/gateway/services/cnb_registry_client.py:31`）。
- 另有一个只拼字符串、不发请求的函数，生成网页端地址：`<网页基地址>/<组>/<仓库名>/-/registries/<包名>`，可再加 `/-/tag/<版本>`；网页基地址默认 `https://cnb.cool`，仓库名 `conan` 在地址里写成 `Conan`（`ECS/backend/gateway/services/cnb_registry_client.py:264-275`；`ECS/backend/gateway/config.py:149`）。

**认证**

- HTTP Basic 认证：用户名取配置项 `cnb_registry.username`，口令取配置项 `cnb_registry.token` 的内容（`ECS/backend/gateway/services/cnb_registry_client.py:71-75`）。令牌的取值没有读取，也没有写入本文件。
- 对应的环境变量名是 `CNB_REGISTRY_USER` 和 `CNB_REGISTRY_TOKEN`（`ECS/backend/gateway/config.py:399-406`）。用户名在代码里的默认值是 `cnb`（`ECS/backend/gateway/config.py:156`；文件注释 `ECS/backend/gateway/services/cnb_registry_client.py:10`）。
- 令牌为空时，请求不带认证信息（`ECS/backend/gateway/services/cnb_registry_client.py:73-75`）。超时默认 30 秒，每页条数默认 50（`ECS/backend/gateway/config.py:159`、`:161`）。

**同步范围**

- 仓库列表取自配置项 `cnb_registry.registries`，默认 `("conan", "pypi")`（`ECS/backend/gateway/config.py:154`）；传入 `only` 时只保留其中列出的仓库（`ECS/backend/gateway/services/cnb_sync_service.py:425-427`）。
- 类型由仓库名转小写得到（`:451-453`）。类型是 `pypi` 时写 `python_packages`；类型是 `conan`、`cargo`、`npm`、`maven` 时写 `reg_packages`（`:33-39`、`:433-436`）。配置的注释写 `npm`、`cargo`、`maven` 暂不同步（`ECS/backend/gateway/config.py:144`、`:153`）。
- 令牌未配置时整个同步跳过，每个仓库记一条错误 `no token configured`（`:418-423`）。
- 每个仓库先翻页取全部包名，再以并发 10 取每个包的详情（`:42`、`:205-214`、`:296-299`）。
- `reg_packages`：每个包只写版本最新的那一行，版本取标签里推送时间最新的一个（`:103-117`、`:146-164`）。
- `python_packages`：每个版本标签写一行；详情里给的标签数少于 `tag_total` 时，再用标签接口翻页取全量（`:301-323`、`:335-361`）。

**`python_packages` 里写死的值**

- `license` 固定为空，`home_page` 固定为空，`category` 固定为 `"utilities"`，`status` 固定为 `"adapted"`，`requires_python` 固定为空，`tested` 固定为假，`ci_status` 固定为 `"none"`（`:348-355`）。
- 没有传的 `requires_dist`、`blockers` 取 `upsert_package` 的默认值，都是空列表（`ECS/backend/gateway/repositories/python_repo.py:149`、`:152`、`:167-168`）。
- `project_url` 与 `web_url` 是同一个网页端地址（`:350`、`:357`）。`summary` 取详情描述、列表描述，都没有时是空串（`:346`）。`author` 和 `pusher` 都取推送者昵称（`:347`、`:358`）。
- `reg_packages` 这边：`license` 固定为空，`homepage` 固定为空，`deps` 固定为空列表（`:156-159`）；文件注释写的原因是 CNB 的列表和详情接口不直接返回许可信息（`:156`）。

**写入 `python_packages` 的列**

- 已有同包同版本的行：更新 `version`、`summary`、`author`、`license`、`home_page`、`project_url`、`category`、`status`、`requires_python`、`requires_dist`、`tested`、`ci_status`、`uploaded_at`、`blockers`、`updated_at`；`pull_count`、`web_url`、`pusher`、`registry_address`、`synced_at` 新值为空时保留旧值（`ECS/backend/gateway/repositories/python_repo.py:172-222`）。
- 没有：插入 `name`、`version`、`summary`、`author`、`license`、`home_page`、`project_url`、`category`、`status`、`requires_python`、`requires_dist`、`tested`、`ci_status`、`uploaded_at`、`blockers`、`pull_count`、`web_url`、`pusher`、`registry_address`、`synced_at`（`ECS/backend/gateway/repositories/python_repo.py:224-240`）。`created_at`、`updated_at`、`owner_user_id` 不在插入列表里。
- `uploaded_at` 每次写入都设为当前时间（`ECS/backend/gateway/repositories/python_repo.py:212`、`:255`）。

**拉取不完整时的保护**

- 客户端一侧（`ECS/backend/gateway/services/cnb_registry_client.py:124-175`）：
  - 页数上限 400（`ECS/backend/gateway/services/cnb_registry_client.py:129`）。
  - 第一页之后遇到空页，等 1 秒再取，最多重试 2 次，仍为空才结束（`ECS/backend/gateway/services/cnb_registry_client.py:144-158`）；第一页就为空则直接结束（`:159-160`）。
  - 某页不足一页时，等 0.5 秒再取一次同一页，结果更长就用新结果继续翻页（`ECS/backend/gateway/services/cnb_registry_client.py:161-171`）。
- 删除旧数据前的三道判断：
  1. 列表里的包名数少于库里不同包名数的 60% 时，本轮不删除。`reg_packages` 按网页地址里含仓库名来数（`ECS/backend/gateway/services/cnb_sync_service.py:245-258`）；`python_packages` 数全表不同的包名（`:371-381`）。
  2. 仓库名不在配置项 `cnb_registry.purge_registries` 里时不删除；这项默认是 `("pypi",)`（`:259-263`、`:382-386`；`ECS/backend/gateway/config.py:164`）。对应的环境变量名是 `CNB_PURGE_REGISTRIES`，多个仓库名用逗号分隔（`ECS/backend/gateway/config.py:401`、`:407-410`）。
  3. 只对 `reg_packages`：详情取失败的包超过 20% 时不删除（`:264-270`）。
- 删除语句：
  - `reg_packages`：删除网页地址匹配该仓库名、且包名不在本次列表里的行（`:272-274`；`ECS/backend/gateway/repositories/registry_repo.py:291-328`）。
  - `python_packages`：`DELETE FROM python_packages WHERE name NOT IN <本次列表里的包名>`，没有按仓库或来源限定（`:387-395`）。

**来源保护**

- `python_packages` 和 `reg_packages` 都没有 `source` 列，写入时不区分来源。

**失败时的处理**

- 某个仓库的列表为空：直接返回，不写库，也不删除（`:207-208`、`:293-294`）。
- 详情取失败：该包计入跳过数；`reg_packages` 不写这个包，`python_packages` 用列表里的版本或 `latest` 写一行（`:222-225`、`:334-340`）。
- 单个版本写入出错：记警告并计入跳过数（`:341-364`）。
- 写库阶段抛出异常：记错误日志，把这个仓库的结果记为 `db write failed`（`:278-280`、`:397-400`）。
- 整个同步结束后关闭 HTTP 客户端（`:444-446`）。

**依赖的平台模块**

- `cnb_sync_service.py`：`collector.package_classifier.classify`（`:23`）、`gateway.config.CnbRegistryConfig`（`:24`）、`gateway.repositories.python_repo` 和 `registry_repo`（`:25`、`:234`、`:342`）、`gateway.schemas.registry.PackageUpsertInput`（`:26`）、`cnb_registry_client` 里的 `CnbRegistryClient` 和 `build_web_url`（`:27`）、`shared.db.get_session`（`:28`）。
- `cnb_registry_client.py`：`gateway.config.CnbRegistryConfig`（`ECS/backend/gateway/services/cnb_registry_client.py:25`）、第三方库 `httpx`（`:23`）。

**注释与代码的对应**

- 客户端文件头写详情接口返回许可、主页、描述等完整字段（`ECS/backend/gateway/services/cnb_registry_client.py:7-8`）；同步服务把许可和主页固定写成空（`ECS/backend/gateway/services/cnb_sync_service.py:156-157`）。
- 热门制品脚本写明 CNB 列表接口返回的 `count` 是当前页条数而不是总数（`ECS/backend/collector/hot_packages.py:58`）；同步服务的客户端按「不足一页」判断结束，没有使用 `count`（`ECS/backend/gateway/services/cnb_registry_client.py:161-171`）。

### 1.7 `ECS/backend/collector/timeline_sync.py`

- 做的是生态大事记同步：读取本机检出目录 `<生态大事记源仓目录>` 里的 `events.yml`，写入 `timeline_events` 表，与制品数据无关（`ECS/backend/collector/timeline_sync.py:1-8`、`:25-26`）。只读了文件头和常量定义行，没有通读全文。

### 1.8 这些表在非测试代码里的全部写入点

检索范围是 `ECS/backend/` 下的 `collector`、`gateway`、`shared`、`dispatcher`、`scripts`，不含测试目录；检索式是 `insert into`、`insert or replace into`、`update`、`delete from` 后面紧跟表名。

| 表 | 写入位置 |
|---|---|
| `python_support` | `ECS/backend/collector/support_sync.py:444`、`:674`（插入或更新）、`:689`（删除）；`ECS/backend/gateway/routers/report.py:504`（插入或更新） |
| `python_support_daily` | `ECS/backend/collector/support_sync.py:492` |
| `python_packages` | `ECS/backend/gateway/repositories/python_repo.py:175`（更新）、`:226`（插入）、`:275`（按包名删除，删除时经外键级联删除 `python_wheels` 里对应的行）；`ECS/backend/gateway/services/cnb_sync_service.py:391`（删除）；`ECS/backend/gateway/routers/report.py:560`（插入或更新） |
| `reg_packages` | `ECS/backend/gateway/repositories/registry_repo.py:190`（更新）、`:223`（插入）、`:263`（按编号删除）、`:310`、`:320`（按仓库名删除）；`ECS/backend/gateway/services/ai_task_close.py:69`（插入，包名加空版本号，已存在时不做）；`ECS/backend/gateway/services/scheduler.py:832`、`:1094`（插入，包名加空版本号，已存在时不做） |
| `npm_packages` | `ECS/backend/collector/support_sync.py:552`（插入或更新）、`:571`（删除） |
| `npm_daily` | `ECS/backend/collector/support_sync.py:584` |
| `support_sync_state` | `ECS/backend/collector/support_sync.py:628` |
| `hot_packages_stats` | `ECS/backend/collector/hot_packages.py:161`、`:172` |
| `python_wheels` | 没有写入点（见 2.11） |

- `python_repo.delete_package` 在非测试代码里没有调用方；检索到的调用只在 `ECS/backend/tests/test_routers/test_python.py:178`。
- `registry_repo.delete_package`（按编号删除）的调用方没有逐个核对。

## 2. 表结构

建表语句都在 `ECS/backend/shared/schema_pg.sql`（PostgreSQL 用）。下面逐表列出；「可空」为「否」表示带 `NOT NULL`。

### 2.1 `python_support`（`:3556-3574`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `name` | TEXT | 否 | 无 | 唯一（`:3557`）；表没有单独声明主键 |
| `version` | TEXT | 是 | 无 | |
| `flag` | TEXT | 否 | 无 | 取值只能是 `是` 或 `否`（`:3561`、`:3573`） |
| `success_date` | date | 是 | 无 | |
| `first_seen` | timestamptz | 否 | `now()` | |
| `last_seen` | timestamptz | 否 | `now()` | |
| `prev_success_date` | date | 是 | 无 | |
| `category` | TEXT | 否 | `'other'` | |
| `source` | TEXT | 否 | `'support_list'` | |

索引：`idx_python_support_flag (flag)`（`:3924`）、`idx_python_support_success_date (success_date)`（`:3926`）、`idx_python_support_last_seen (last_seen)`（`:3928`）。

### 2.2 `python_support_daily`（`:3577-3591`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `date` | date | 否 | 无 | 主键（`:3578`） |
| `total` | integer | 否 | 0 | |
| `native` | integer | 否 | 0 | |
| `pure` | integer | 否 | 0 | |
| `in_progress` | integer | 否 | 0 | |
| `new_rows` | integer | 否 | 0 | |
| `newly_succeeded` | integer | 否 | 0 | |

除主键外没有索引。

### 2.3 `python_packages`（`:425-461`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `id` | bigint | 否 | 自增 | 主键（`:426`） |
| `name` | TEXT | 否 | 无 | |
| `version` | TEXT | 否 | 无 | |
| `summary` | TEXT | 否 | `''` | |
| `author` | TEXT | 是 | 无 | |
| `license` | TEXT | 是 | 无 | |
| `home_page` | TEXT | 是 | 无 | |
| `project_url` | TEXT | 是 | 无 | |
| `category` | TEXT | 否 | 无 | |
| `status` | TEXT | 否 | `'planned'` | 取值只能是 `adapted`、`pure_python`、`in_progress`、`blocked`、`planned`（`:459`） |
| `requires_python` | TEXT | 是 | 无 | |
| `requires_dist` | TEXT | 否 | `'[]'` | |
| `tested` | smallint | 否 | 0 | |
| `ci_status` | TEXT | 否 | `'none'` | 取值只能是 `passed`、`failed`、`pending`、`none`（`:460`） |
| `uploaded_at` | timestamptz | 是 | 无 | |
| `blockers` | TEXT | 否 | `'[]'` | |
| `created_at` | timestamptz | 否 | `now()` | |
| `updated_at` | timestamptz | 否 | `now()` | |
| `registry_address` | TEXT | 是 | 无 | |
| `pull_count` | integer | 否 | 0 | |
| `web_url` | TEXT | 是 | 无 | |
| `pusher` | TEXT | 是 | 无 | |
| `synced_at` | timestamptz | 是 | 无 | |
| `owner_user_id` | bigint | 是 | 无 | 外键到 `users(id)`，删除时置空（`:455`） |

- 唯一约束 `(name, version)`（`:458`）。语句上方的注释写：原先只有包名唯一，生产上先改成了包名加版本，仓库里的建表语句到这次才改成一样（`:456-457`）。
- 索引：`idx_python_packages_name (name)`（`:3689`）、`idx_python_packages_category (category)`（`:3691`）、`idx_python_packages_status (status)`（`:3693`）、`idx_python_packages_owner (owner_user_id)`（`:3771`）。
- 触发器 `trg_sync_id_seq`：插入时如果显式给了 `id`，把自增序列同步到这个值（`:4874-4875`；函数定义 `:4808`）。

### 2.4 `python_wheels`（`:464-482`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `id` | bigint | 否 | 自增 | 主键（`:465`） |
| `package_id` | bigint | 否 | 无 | 外键到 `python_packages(id)`，删除时级联删除（`:466`、`:479`） |
| `arch` | TEXT | 否 | 无 | 取值只能是 `aarch64`、`x86_64`、`noarch`（`:481`） |
| `python_tag` | TEXT | 否 | 无 | |
| `abi_tag` | TEXT | 否 | 无 | |
| `platform_tag` | TEXT | 否 | 无 | |
| `filename` | TEXT | 否 | 无 | 唯一（`:480`） |
| `size` | integer | 否 | 无 | |
| `sha256` | TEXT | 否 | 无 | |
| `uploaded_at` | timestamptz | 否 | `now()` | |

索引：`idx_python_wheels_pkg (package_id)`（`:3695`）。触发器 `trg_sync_id_seq`（`:4876-4877`）。

### 2.5 `npm_packages`（`:3594-3608`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `name` | TEXT | 否 | 无 | 唯一（`:3595`）；表没有单独声明主键 |
| `version` | TEXT | 是 | 无 | |
| `type` | TEXT | 否 | 无 | 取值只能是 `adapted` 或 `compatible`（`:3606`） |
| `is_platform_binary` | smallint | 否 | 0 | 取值只能是 0 或 1（`:3607`） |
| `published_at` | timestamptz | 是 | 无 | |
| `first_seen` | timestamptz | 否 | `now()` | |
| `last_seen` | timestamptz | 否 | `now()` | |

索引：`idx_npm_packages_type (type)`（`:3930`）、`idx_npm_packages_last_seen (last_seen)`（`:3932`）。

### 2.6 `npm_daily`（`:3611-3623`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `date` | date | 否 | 无 | 主键（`:3612`） |
| `adapted_total` | integer | 否 | 0 | |
| `adapted_main` | integer | 否 | 0 | |
| `adapted_platform` | integer | 否 | 0 | |
| `compatible` | integer | 否 | 0 | |
| `new_adapted` | integer | 否 | 0 | |

除主键外没有索引。

### 2.7 `reg_packages`（`:402-422`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `id` | bigint | 否 | 自增 | 主键（`:403`） |
| `name` | TEXT | 否 | 无 | |
| `version` | TEXT | 否 | 无 | |
| `category` | TEXT | 是 | 无 | |
| `license` | TEXT | 是 | 无 | |
| `homepage` | TEXT | 是 | 无 | |
| `description` | TEXT | 是 | 无 | |
| `deps` | TEXT | 否 | `'[]'` | |
| `created_at` | timestamptz | 否 | `now()` | |
| `updated_at` | timestamptz | 否 | `now()` | |
| `registry_address` | TEXT | 是 | 无 | |
| `pull_count` | integer | 否 | 0 | |
| `web_url` | TEXT | 是 | 无 | |
| `pusher` | TEXT | 是 | 无 | |
| `synced_at` | timestamptz | 是 | 无 | |
| `owner_user_id` | bigint | 是 | 无 | 外键到 `users(id)`，删除时置空（`:420`） |

唯一约束 `(name, version)`（`:421`）。索引：`idx_reg_name (name)`（`:3685`）、`idx_reg_category (category)`（`:3687`）、`idx_reg_packages_owner (owner_user_id)`（`:3769`）。触发器 `trg_sync_id_seq`（`:4878-4879`）。

### 2.8 `hot_packages_stats`（`:4914-4919`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `repo` | TEXT | 否 | 无 | 主键（`:4915`） |
| `stats_date` | TEXT | 否 | 无 | |
| `payload` | TEXT | 否 | 无 | |
| `generated_at` | timestamptz | 否 | `now()` | |

这条语句带 `IF NOT EXISTS`，位于文件末尾，上方的注释标着迁移编号 090（`:4913-4914`）。除主键外没有索引。

### 2.9 `support_sync_state`（`:3626-3629`）

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `key` | TEXT | 否 | 无 | 主键（`:3627`） |
| `value` | TEXT | 是 | 无 | |

### 2.10 名字里含 `report` 的表

名字里含 `report` 的表有三个。`api_reporters` 和 `api_report_logs` 与三方库上报有关；`content_reports` 是内容举报表（举报对象是评论、公告、个人资料等，`:844-865`），与三方库上报无关。

`api_reporters`（`:3632-3643`）：

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `id` | bigint | 否 | 自增 | 主键（`:3633`） |
| `user_id` | bigint | 否 | 无 | 唯一；外键到 `users(id)`，删除时级联删除（`:3634`） |
| `token_hash` | TEXT | 否 | 无 | |
| `token_prefix` | TEXT | 否 | 无 | |
| `allowed_langs` | TEXT | 否 | `'["python"]'` | |
| `allowed_scopes` | TEXT | 否 | `'["no_adapt","published"]'` | |
| `rate_limit_per_hour` | integer | 否 | 120 | |
| `status` | TEXT | 否 | `'active'` | 取值只能是 `active` 或 `revoked`（`:3640`） |
| `created_at` | timestamptz | 否 | `now()` | |
| `last_used_at` | timestamptz | 是 | 无 | |

索引：`idx_api_reporters_hash (token_hash)`（`:3934`）。

`api_report_logs`（`:3646-3658`）：

| 列 | 类型 | 可空 | 默认值 | 约束 |
|---|---|---|---|---|
| `id` | bigint | 否 | 自增 | 主键（`:3647`） |
| `reporter_id` | bigint | 否 | 无 | 外键到 `api_reporters(id)`，删除时级联删除（`:3648`） |
| `endpoint` | TEXT | 否 | 无 | |
| `lang` | TEXT | 否 | `''` | |
| `packages_total` | integer | 否 | 0 | |
| `accepted` | integer | 否 | 0 | |
| `rejected` | integer | 否 | 0 | |
| `status` | TEXT | 否 | 无 | |
| `detail` | TEXT | 否 | `''` | |
| `ip` | TEXT | 是 | 无 | |
| `created_at` | timestamptz | 否 | `now()` | |

索引：`idx_api_report_logs_rep (reporter_id, created_at)`（`:3936`）。触发器 `trg_sync_id_seq`（`:4827`）。

### 2.11 这些表后来被迁移脚本改动的情况

迁移脚本在 `ECS/backend/migrations/`。`096_python_packages_unique_name_version.pg.sql` 的注释写：PostgreSQL 不扫描这个目录，建表时只在没有表的情况下执行一次 `shared/schema_pg.sql`；带 `.pg` 后缀的文件用 `psql` 手工执行（`ECS/backend/migrations/096_python_packages_unique_name_version.pg.sql:14-18`）。

| 文件 | 语句 | 出处 |
|---|---|---|
| `001_init_schema.sql` | 建 `reg_packages`（原始版本，9 列）和两个索引 | `:218-234` |
| `003_add_python_apps.sql` | 建 `python_packages` 和 3 个索引；建 `python_wheels` 和 1 个索引 | `:13-42`、`:48-66` |
| `007_add_cnb_metadata.sql` | `reg_packages`、`python_packages` 各加 `pull_count`、`web_url`、`pusher`、`synced_at` | `:15-23` |
| `008_add_registry_address.sql` | 两表各加 `registry_address` | `:8-9` |
| `019_unify_timestamps.sql` | 把三张表里旧格式的时间字符串改成 `YYYY-MM-DDTHH:MM:SSZ`（`reg_packages` 的 `created_at`、`updated_at`、`synced_at`；`python_packages` 的 `created_at`、`updated_at`、`uploaded_at`、`synced_at`；`python_wheels` 的 `uploaded_at`）。这是数据更新，不改结构 | `:97-130` |
| `021_create_packages_unified_view.sql` | 先删除再重建视图 `packages_unified`，把 `reg_packages` 与 `python_packages` 合并 | `:34-69`；视图也写在 `ECS/backend/shared/schema_pg.sql:3940-3973` |
| `023_add_resource_owner.sql` | 两表各加 `owner_user_id` 和对应索引；把已有的空归属统一填成一个用户 | `:25-30`、`:42-48` |
| `084_support_sync.sql` | 建 `python_support`（7 列）和 3 个索引、`python_support_daily`、`npm_packages` 和 2 个索引、`npm_daily`、`support_sync_state` | `:21-35`、`:40-48`、`:53-67`、`:72-79`、`:84-87` |
| `085_python_support_category.sql` | `python_support` 加 `category TEXT NOT NULL DEFAULT 'other'` | `:9` |
| `086_python_support_source.sql` | `python_support` 加 `source TEXT NOT NULL DEFAULT 'support_list'` | `:7` |
| `088_api_reporters.sql` | 建 `api_reporters`、`api_report_logs` 和两个索引 | `:9-36` |
| `090_hot_packages_stats.sql` | 建 `hot_packages_stats` | `:4-9` |
| `096_python_packages_unique_name_version.sql`（SQLite 用） | 把 `python_packages` 改名，按新结构重建，把行原样抄回，删除旧表，重建 4 个索引。文件头写明在关闭外键检查的连接上执行，原因是外键检查开着时删除旧表会按 `python_wheels` 的级联删除把 wheel 行一起删掉 | `:18-22`、`:24-79` |
| `096_python_packages_unique_name_version.pg.sql`（PostgreSQL 用） | 先判断现有约束：已经是「包名加版本唯一」且没有「只有包名唯一」时不做改动；否则删除只有包名唯一的约束或索引，再加上约束 `python_packages_name_version_key UNIQUE (name, version)` | `:60-90` |

- `003_add_python_apps.sql` 现在的内容里，`python_packages` 的唯一约束已经是 `(name, version)`，旁边的注释写原先只有包名唯一，按原先语句建出来的库由 096 改正（`ECS/backend/migrations/003_add_python_apps.sql:33-35`）。
- `024_user_role_assignments.sql` 读取 `reg_packages` 和 `python_packages` 的归属列来生成角色分配记录，不改这两张表（`ECS/backend/migrations/024_user_role_assignments.sql:62-72`）。
- `046_packages_unified.sql` 的注释提到这两张表，实际建的是另一张表 `packages`（`ECS/backend/migrations/046_packages_unified.sql:4-16`）。
- `shared/schema_pg.sql` 里登记了 084、085、086、088 这四个迁移文件名（`ECS/backend/shared/schema_pg.sql:4783-4797`）。
- 这些迁移在各环境里是否已经执行，没有核实（见第 7 节）。

### 2.12 `python_wheels` 表的全部出现位置

检索方式：在 `ECS/` 仓库和 Go 仓库里分别用 `git grep --untracked` 搜 `python_wheels`，排除依赖目录和任务禁止读取的文件；工作区根仓库也搜了一次。

| 位置 | 读还是写 | 说明 |
|---|---|---|
| `ECS/backend/shared/schema_pg.sql:464-482` | 建表 | 见 2.4 |
| `ECS/backend/shared/schema_pg.sql:3695`、`:4876-4877` | 建索引、建触发器 | |
| `ECS/backend/migrations/003_add_python_apps.sql:48-66` | 建表（SQLite 用） | |
| `ECS/backend/migrations/019_unify_timestamps.sql:127-130` | 写（迁移时的数据更新） | `UPDATE python_wheels SET uploaded_at = …`，只改时间格式 |
| `ECS/backend/migrations/096_python_packages_unique_name_version.sql:15-20` | 只在注释里出现 | 说明重建 `python_packages` 时怎样避免级联删除 wheel 行 |
| `ECS/backend/gateway/repositories/python_repo.py:114-128` | 读 | `list_wheels`：按 `package_id` 查 `arch`、`python_tag`、`abi_tag`、`platform_tag`、`filename`、`size`、`sha256`、`uploaded_at` |
| `ECS/backend/gateway/services/python_service.py:123` | 读 | 包详情里调用 `list_wheels`；对外接口是 `GET /api/python/packages/{name}`（`ECS/backend/gateway/routers/python.py:41-43`） |
| `ECS/backend/gateway/repositories/python_repo.py:272-278` | 间接删除 | `delete_package` 删除 `python_packages` 里同名的行；外键带有级联删除，所以对应的 wheel 行也会被删除。非测试代码没有调用这个函数 |
| `ECS/backend/tests/test_migrations.py:113-281` | 写（测试） | 建一张简化结构的表并插入数据 |
| `ECS/backend/tests/test_routers/test_python.py:154`、`:226`、`:366` | 写（测试） | 插入测试数据 |
| `ECS/portalapi/internal/portalapi/catalog/python.go:147-148`、`:259-262` | 读（Go） | 按 `package_id` 查询，与 Python 版同一语句 |
| `ECS/portalapi/internal/portalapi/catalog/models_test.go:303`、`ECS/portalapi/internal/legacycmp/compare_test.go:962` | 测试 | |
| `ECS/backend/docs/README.md:253`、`:293`；`ECS/backend/docs/DB_UNIFIED_DESIGN.md:29` | 文档 | 后者表格里这张表的行数一栏写的是 0 |
| `ECS/portalapi/legacyref/legacy-samples/fixture.json:839` | 样例数据 | |
| Go 仓库 `backend-go/internal/routes/catalog/python.go:147-148`、`:259-262` 及其测试 | 读（Go） | 与 `ECS/portalapi/` 下的同名文件相对应 |
| 工作区根仓库里的 `dev/` 下各调研、调试文档 | 文档 | 例如 `dev/backend-go/调研/网关数据访问与公共库-调研.md`、`dev/research/20261220-artifact-collection-inventory.md`，没有逐条核对内容 |

检索结果：对 `ECS/` 仓库搜索「`insert into`、`update`、`delete from` 后面紧跟 `python_wheels`」，命中的只有迁移 019 的一条和测试文件里的插入语句；Go 仓库里 `.go` 文件没有命中。

## 3. 平台接口怎样读这些表

### 3.1 `ECS/backend/gateway/routers/support.py`

Python 支持列表接口是 `GET /api/python/support`（`:73-77`）。

- 总数：带筛选条件时，总数是满足条件的 `python_support` 行数——`SELECT COUNT(*) FROM python_support ps {where_sql}`（`:141-146`）。筛选条件有库名模糊搜索、状态、成功日期、分类（`:94-111`）。
- 分布（不受筛选条件影响）：
  - `adapted`：`flag = '是'` 且满足「在制品仓」判据的行数。
  - `in_progress`：`flag = '是'` 且不满足「在制品仓」判据的行数。
  - `pure_python`：`flag = '否'` 的行数。
  - 出处：`:148-162`。
- 「在制品仓」判据：`python_packages` 里有同名的行，且 `uploaded_at` 或 `registry_address` 至少一个非空（`:28-34`）。每行的状态由同一个判据算出（`:35-41`、`:127-139`）。
- 按分类计数：`SELECT category AS k, COUNT(*) AS n FROM python_support GROUP BY category`（`:166-174`）。
- 数据截至时间：从 `support_sync_state` 里取键 `python_last_sync_at`（`:57-63`、`:164`）。
- 这个接口数的是 `python_support` 的行，没有对 `python_packages` 去重或计数。
- 同一文件里的另外三个读取点：每日趋势读 `python_support_daily`（`:200-232`）；npm 包清单读 `npm_packages` 并做同样的全量分布统计（`:238-340`）；npm 每日趋势读 `npm_daily`（`:342-375`）。

### 3.2 `ECS/backend/gateway/services/stats_service.py`

**首页**：接口是 `GET /api/dashboard/metrics`，带 30 秒的进程内缓存（`ECS/backend/gateway/routers/dashboard.py:56-72`）。

- 可用三方库总数 `_get_packages_total`（`ECS/backend/gateway/services/stats_service.py:140-174`）：
  - Conan：`SELECT COUNT(*) FROM reg_packages`（`:149`；语句在 `ECS/backend/gateway/repositories/registry_repo.py:284-288`）。
  - Python：`SELECT COUNT(*) FROM python_support ps WHERE ps.flag = '否' OR EXISTS (SELECT 1 FROM python_packages pp WHERE pp.name = ps.name AND (pp.uploaded_at IS NOT NULL OR pp.registry_address IS NOT NULL))`（`:155-165`）。
  - npm：`SELECT COUNT(*) FROM npm_packages`（`:169-171`）。
  - 总数是三者相加（`:174`）。任何一项出错时按 0 计（`:166-167`、`:172-173`）。
- 最近 7 天新增的制品数 `_get_packages_released_recently`：`reg_packages` 里 `created_at` 不早于 7 天前的行数，加 `python_packages` 里同样条件的行数（`:177-206`）。
- 制品数量趋势 `_load_pkg_times`（`:296-378`）：
  - Conan：每行取 `reg_packages.created_at`（`:309-315`）。
  - Python：`python_support` 左连接 `python_packages`，连接条件是包名相等——`FROM python_support ps LEFT JOIN python_packages pp ON pp.name = ps.name WHERE ps.flag = '否' OR (pp.uploaded_at IS NOT NULL OR pp.registry_address IS NOT NULL)`（`:323-335`）。时间优先取 `pp.created_at`，其次 `ps.success_date`，都没有时按包名顺序均匀铺在最近 180 天里（`:337-351`）。
  - npm：每行取 `npm_packages.published_at`，为空时同样铺在最近 180 天里（`:355-375`）。
- 连接 `python_support` 与 `python_packages` 的地方共两处：`_get_packages_total` 里是 `EXISTS` 子查询（`:158-163`）；`_load_pkg_times` 里是 `LEFT JOIN`（`:326-333`）。`LEFT JOIN` 没有去重，也没有按版本或「在制品仓」条件限制 `python_packages` 那一侧的行：查询结果的每一行各追加一个时间点（`:342-351`）。

**生态总览**：接口是 `GET /api/ecosystem/overview`（`ECS/backend/gateway/routers/dashboard.py:157-164`），实现在 `get_ecosystem_overview`（`ECS/backend/gateway/services/stats_service.py:480-576`）。

- Conan：`total` 与 `released` 相同，都是 `SELECT COUNT(*) FROM reg_packages`（`:509-511`）。
- Python：`total` 是 `SELECT COUNT(*) FROM python_support ps`；`released` 是其中 `flag = '否'` 或满足「在制品仓」判据的行数（`:517-526`；判据 `:497-503`）。
- npm：`total` 与 `released` 相同，都是 `SELECT COUNT(*) FROM npm_packages`（`:532-534`）。
- `testing` 一律为 0（`:571`）；`wishlist` 来自 `wishlist_tasks` 表（`:539-560`）。
- 返回的 `total` 是三种语言的 `total` 相加（`:566`）。

**热门制品**：接口 `GET /api/ecosystem/hot-packages` 读 `hot_packages_stats`，读取函数在采集脚本里（`ECS/backend/gateway/routers/dashboard.py:166-178`；`ECS/backend/collector/hot_packages.py:187-205`）。三个仓的数据都在时才返回结果，否则接口返回 404（`ECS/backend/collector/hot_packages.py:205`；`ECS/backend/gateway/routers/dashboard.py:172-177`）。

### 3.3 `ECS/backend/gateway/routers/python.py`

- 这里的行以「包名加版本」为单位：`python_packages` 的唯一约束是 `(name, version)`（`ECS/backend/shared/schema_pg.sql:458`），CNB 同步对每个版本标签写一行（`ECS/backend/gateway/services/cnb_sync_service.py:335-361`）。
- `GET /api/python/stats`：`total` 是 `SELECT COUNT(*) FROM python_packages`；另有按 `status`、按 `category` 的分组计数（`ECS/backend/gateway/routers/python.py:45-80`）。
- `GET /api/python/packages`：列表与总数都直接来自 `python_packages` 的行，没有按包名去重（`ECS/backend/gateway/routers/python.py:25-39`；`ECS/backend/gateway/repositories/python_repo.py:68-92`）。
- `GET /api/python/packages/{name}`：按包名取第一行，查询没有排序，再取这个包的 wheel 列表（`ECS/backend/gateway/routers/python.py:41-43`；`ECS/backend/gateway/repositories/python_repo.py:95-111`；`ECS/backend/gateway/services/python_service.py:115-125`）。
- `GET /api/python/mirror/status`：`package_count` 是 `SELECT COUNT(*) FROM python_packages`（`ECS/backend/gateway/services/python_service.py:145-149`）。

### 3.4 `ECS/backend/gateway/routers/report.py`

**数据模型**

- 单个包 `ReportPackage`：`name`（必填）、`version`（可空）、`category`（可空）、`success_date`（可空）（`:77-83`）。
- 一批 `ReportBatch`：`packages`（至少 1 个）、`batch_id`（可空，只记入审计日志）（`:86-88`）。单批上限 500 个（`:66`、`:466-470`）。
- 校验规则：包名最长 128，只能用字母、数字、点、下划线、连字符，且以字母或数字开头；版本最长 64；分类必须是 8 个分类键之一；日期格式为 `YYYY-MM-DD`（`:67-74`、`:448-459`）。

**接口**

- 三组路由器都挂在 `/api` 下（`ECS/backend/gateway/main.py:292-294`）；路由器自身的前缀分别是 `/v1/report`、`/report`、`/admin/reporters`（`ECS/backend/gateway/routers/report.py:93`、`:167`、`:253-254`）。
- 外部团队用令牌调用：`POST /api/v1/report/{lang}/no-adapt`（写 `flag = '否'`，`:105-126`）和 `POST /api/v1/report/{lang}/published`（写 `flag = '是'`，`:128-160`）。鉴权和限速在 `ECS/backend/gateway/services/reporter_auth.py:54-116`。
- 平台用户管理自己的令牌：`GET`、`POST`、`DELETE /api/report/my-token`（`:165-248`）。
- 管理员管理上报权限：`/api/admin/reporters` 一组接口（`:251-443`）。

**写入语句**

- 写 `python_support`（`:502-525`）：
  - 插入的列：`name`、`version`、`flag`、`success_date`、`category`、`source`（固定 `'api_report'`）、`first_seen`、`last_seen`。
  - 冲突时更新：`version`（新值为空时保留旧值）、`flag`、`success_date`（上报为「是」时新值为空就保留旧值，上报为「否」时置空）、`category`（新值不是 `other` 时才改）、`source`（写成 `api_report`）、`last_seen`（`:510-521`）。
- 写 `python_packages`（`:558-569`）：上报为「已适配发布」且接口接受了至少一个包时，在后台任务里逐个包向 CNB 查详情；查到就执行 `INSERT INTO python_packages (name, version, uploaded_at, updated_at) … ON CONFLICT(name) DO UPDATE SET version = excluded.version, updated_at = …`（`:141-144`、`:529-570`）。
- 写 `api_report_logs`：每次上报请求结束后插入一行，列是 `reporter_id`、`endpoint`、`lang`、`packages_total`、`accepted`、`rejected`、`status`、`detail`、`ip`（`:114-124`、`:145-155`；语句在 `ECS/backend/gateway/services/reporter_auth.py:155-167`）。
- 写 `api_reporters`：插入（`:357-370`）；更新令牌、状态、权限（`:215-222`、`:240-244`、`:406-408`；鉴权时更新最近使用时间 `ECS/backend/gateway/services/reporter_auth.py:102-106`）；删除（`ECS/backend/gateway/routers/report.py:419-422`）。

**冲突判断用的列**

- `python_support`：`ON CONFLICT(name)`（`:510`）。表的唯一约束也在 `name` 上（`ECS/backend/shared/schema_pg.sql:3557`）。
- `python_packages`：`ON CONFLICT(name)`（`:563`）。表的唯一约束是 `(name, version)`（`ECS/backend/shared/schema_pg.sql:458`）。
- 这条插入语句给出的列只有 `name`、`version`、`uploaded_at`、`updated_at`（`:560-562`）；`category` 列非空且没有默认值（`ECS/backend/shared/schema_pg.sql:434`）。

**来源保护**

- 上报接口写 `python_support` 时不检查已有行的 `source`，一律更新，并把 `source` 写成 `api_report`（`:510-521`）。

## 4. 定时与运行方式

### 4.1 转引自 `dev/backend-go/调研/采集器脚本-调研.md`

以下内容转引自该文档第 2.1 节的表格和紧随其后的「补充事实」。该文档读过 `ECS/_ops/` 下的现行单元文件；本次按约束没有打开这些文件。

| 脚本 | 定时器名称 | 周期 | 工作目录 | 环境文件 |
|---|---|---|---|---|
| `registry_collector.py` | 归档副本 `ohpcd-collector.timer`；该文档写生产上的单元文件不在仓库 | `OnCalendar=*-*-* 00/6:00:00`，即每 6 小时；`Persistent=true` | `<后端目录（旧版本）>`（归档副本所写，是旧目录名） | `<平台凭据文件>`；另有 `OHPCD_CONFIG=<平台配置文件>`；运行用户 `ohpcd` |
| `support_sync.py` | `ohpcd-support-sync.timer`（单元文件在 `ECS/_ops/` 下） | `OnCalendar=*-*-* 04:40:00`，即每天一次；`Persistent=true` | `<后端目录（现行版本）>` | `<平台凭据文件>`；另有 `OHPCD_CONFIG=<平台配置文件>`；运行用户 `ohpcd` |
| `hot_packages.py` | 没有自己的定时器 | 每天 `support_sync.py` 跑完支持列表同步之后 | 同 `support_sync.py` | 同 `support_sync.py` |
| `brew_sync.py` | 仓库里没有单元文件 | 文件头写每 30 分钟；状态页登记的周期是 1800 秒 | 仓库里没有记载 | 仓库里没有记载 |
| `timeline_sync.py` | 仓库里没有单元文件 | 文件头写「每日」；状态页登记的周期是 1800 秒（该文档写两者不一致） | 仓库里没有记载 | 仓库里没有记载 |
| `package_classifier.py` | 不单独运行 | 无 | 无 | 无 |

- 该文档注明：生产上采集器的单元文件不在仓库里；归档副本写的工作目录 `<后端目录（旧版本）>` 是旧目录名（第 2.1 节「补充事实」第一条）。
- 该文档的 `registry_collector.py` 一行还转述了生产清理脚本注释里的记录：2026-12-20 核对时，采集器当天 12 点仍在运行，拉取了 11,287 个包（第 2.1 节表格）。
- `cnb_sync_service.py`、`cnb_registry_client.py` 在网关进程里运行，没有单独的定时器（见 4.2）。

### 4.2 `ECS/backend/gateway/services/scheduler.py` 里 CNB 同步任务的登记

- 任务名 `cnb-sync`，登记语句是 `_register("cnb-sync", interval, "同步 CNB 制品仓（conan/pypi，6 小时）", enabled=True)`，同时登记可手动触发的执行函数（`:417-418`）。
- 间隔取配置项 `cnb_sync_interval_seconds`，代码里的默认值是 `21600`（`:411`；`ECS/backend/gateway/config.py:246`）；对应的环境变量名是 `CNB_SYNC_INTERVAL_SECONDS`（`ECS/backend/gateway/config.py:365`）。
- 开关是配置项 `cnb_sync_enabled`，默认为真，对应的环境变量名是 `CNB_SYNC_ENABLED`（`ECS/backend/gateway/config.py:252`、`:366`）；关闭时不启动（`ECS/backend/gateway/services/scheduler.py:400-402`）。
- 启动时如果取不到令牌和用户名，也不启动（`:405-410`）。其中令牌字段在配置类里的类型是 `SecretStr`（`ECS/backend/gateway/config.py:157`），`:406` 取到的是这个类型的对象，`:408` 直接对它做真值判断（是否能在令牌为空时触发这个分支，没有核实，见第 7 节）。
- 周期循环 `_run_periodic` 默认在启动后立即执行一次，之后每隔一个间隔执行一次（`:177-226`；调用处 `:419-422` 没有另外指定）。
- 这个任务只在抢到文件锁的领导进程里启动（`ECS/backend/gateway/main.py:100-112`、`:136`、`:144`）。
- 任务状态可通过 `GET /api/admin/scheduler/tasks` 查看（`ECS/backend/gateway/routers/admin.py:221-228`；`ECS/backend/gateway/services/scheduler.py:125-130`）。

### 4.3 `ECS/backend/gateway/routers/admin_system_status.py` 里状态页列出的定时器

- 定时器清单写在 `TIMERS` 里，每项是「显示名，超过多少秒没有成功运行算异常」，这个秒数是周期的 1.5 倍（`:53-67`）。

| 定时器 | 显示名 | 阈值（秒） | 出处 |
|---|---|---|---|
| `ohpcd-collector.timer` | 制品目录采集 | 6 小时的 1.5 倍 | `:60` |
| `ohpcd-catalog-export.timer` | 生态目录导出 | 1 小时的 1.5 倍 | `:61` |
| `ohpcd-brew-sync.timer` | brew 配方同步 | 30 分钟的 1.5 倍 | `:62` |
| `ohpcd-timeline-sync.timer` | 大事记同步 | 30 分钟的 1.5 倍 | `:63` |
| `ohpcd-buildbot-watchdog.timer` | 构建引擎看护 | 5 分钟的 1.5 倍 | `:64` |
| `ohpcd-buildbot-maint.timer` | 构建引擎日常维护 | 1 天的 1.5 倍 | `:65` |
| `ohpcd-support-sync.timer` | 支持列表同步 | 1 天的 1.5 倍 | `:66` |

- 清单上方的注释写明各定时器的周期：采集 `00/6:00:00` 即 6 小时；目录导出每小时；brew 同步与大事记同步 `*:00/30:00` 即 30 分钟；看护 `OnUnitActiveSec=5min`；日常维护 04:30、支持列表同步 04:40 即每天。注释还写明这些周期照抄各单元文件，并要求改单元文件时同步改这里（`:55-58`）。
- 这个清单里没有 `cnb-sync`，它是网关进程内的任务（见 4.2）。
- 判断方式：定时器未启用记为未运行；取 systemd 记录的上次运行结果和退出时间，上次成功距今超过阈值记为降级，上次失败记为未运行（`:171-207`）。

### 4.4 归档的单元文件（`ECS/_archive/ops-history/systemd/`）

`.timer` 文件打开核对了周期；`.service` 文件只查看了任务允许汇报的几类行。

| 文件 | 行 | 内容 |
|---|---|---|
| `ohpcd-collector.timer` | `:6` | `OnCalendar=*-*-* 00/6:00:00` |
| `ohpcd-collector.timer` | `:7` | `Persistent=true` |
| `ohpcd-collector.service` | `:7` | `User=ohpcd` |
| `ohpcd-collector.service` | `:9` | `WorkingDirectory=<后端目录（旧版本）>` |
| `ohpcd-collector.service` | `:10` | `EnvironmentFile=<平台凭据文件>` |
| `ohpcd-collector.service` | `:12` | `ExecStart=<后端目录（旧版本）>/.venv/bin/python -m collector.registry_collector` |
| `ohpcd-gateway.service` | `:7` | `User=ohpcd` |
| `ohpcd-gateway.service` | `:9` | `WorkingDirectory=<后端目录（旧版本）>` |
| `ohpcd-gateway.service` | `:10` | `EnvironmentFile=<平台凭据文件>` |
| `ohpcd-gateway.service` | `:12-16` | `ExecStart=<后端目录（旧版本）>/.venv/bin/uvicorn gateway.main:create_app --factory --host 127.0.0.1 --port 8098 --workers 2` |
| `ohpcd-dispatcher.service` | `:8` | `User=ohpcd` |
| `ohpcd-dispatcher.service` | `:10` | `WorkingDirectory=<后端目录（旧版本）>` |
| `ohpcd-dispatcher.service` | `:11` | `EnvironmentFile=<平台凭据文件>` |

- 三个 `.service` 文件各有 `Environment` 行 1 条，未读取。
- 这个目录里没有支持列表同步、brew 同步、大事记同步的单元文件。
- 归档副本的工作目录是 `<后端目录（旧版本）>`；4.1 转引的现行支持列表同步单元文件写的是 `<后端目录（现行版本）>`。

## 5. Go 改写版里有没有这些采集代码

- 没有采集代码的 Go 实现。在 Go 仓库的 `.go` 文件里按表名和「support sync」「cnb」「`/-/packages`」「registry.npmjs.org」「ohos-python」「ohos-ports」「hot packages」「brew sync」等关键词检索，并单独检索了针对这些表的 `insert into`、`update`、`delete from`，没有命中任何写入语句。
- Go 代码里只有读这些表的接口代码：

| Go 仓库里的文件 | 做什么 |
|---|---|
| `backend-go/internal/routes/catalog/support.go` | `GET /api/python/support`（读 `python_support`、`support_sync_state`，`:52-132`）和每日趋势接口（读 `python_support_daily`，`:226-240`） |
| `backend-go/internal/routes/catalog/python.go` | Python 包列表、详情（含读 `python_wheels`，`:258-262`）、统计、镜像状态（读 `python_packages`，`:170-359`） |
| `backend-go/internal/routes/catalog/registry.go` | Conan 制品列表、分类汇总、统计、详情（读 `reg_packages`，`:168-298`） |
| `backend-go/internal/routes/bizops/ecosystem.go` | 生态总览（读 `reg_packages`、`python_support`、`python_packages`、`npm_packages`，`:98-134`）和热门制品（读 `hot_packages_stats`，`:58-80`） |
| `backend-go/internal/routes/bizops/npm.go` | npm 包清单（读 `npm_packages`、`support_sync_state`，`:71-155`）和每日趋势（读 `npm_daily`，`:195-208`） |
| `backend-go/internal/routes/resources/discovery.go`、`brew.go` | 前者是写死在代码里的发现服务清单文本，里面含有 CNB 制品仓的地址（`discovery.go:47-71`）；后者读 brew 清单文件（`brew.go:14-47`）；同文件第 50 行起是 `GET /api/brew/catalog`（`brew.go:50-105`）。`backend-go/internal/routes/resources/` 目录在 Go 仓库的工作区里是未纳入版本管理的内容，不属于提交 `ebc1eaa` |
| `portalapi/internal/portalapi/` 下的 `catalog/python.go`、`catalog/registry.go`、`bizops/ecosystem.go`、`bizops/npm.go` | 与上面对应的读接口；`ECS/portalapi/` 下有同名文件 |

- Go 代码里没有首页总览指标里用到这些表的部分：检索 `dashboard/metrics`、`packages_total`、`packages_trend` 没有命中。
- Go 代码里没有上报接口：检索 `v1/report`、`no-adapt`、`api_reporters`、`api_report_logs`、`my-token`、`admin/reporters` 没有命中。
- Go 代码里没有 CNB 同步任务：`cnb-sync` 只出现在一份测试文件的样例数据里（`backend-go/internal/app/approutes_test.go:120-121`）。
- Go 仓库的 `backend/` 目录是 Python 后端的一份副本，里面有 `backend/collector/` 下的同样 6 个脚本。与 `ECS/backend/` 逐个比对：`support_sync.py`、`hot_packages.py`、`brew_sync.py`、`package_classifier.py`、`timeline_sync.py`、`cnb_sync_service.py`、`cnb_registry_client.py`、`scheduler.py`、`schema_pg.sql` 内容相同；`registry_collector.py` 只有换行符不同；`python_repo.py`、`registry_repo.py` 在搜索转义的写法上不同（Go 仓库的副本没有 `LIKE_ESCAPE`）。这份 Python 副本是否被部署或运行，没有核实。

## 6. 上游支持列表的解析

解析函数是 `parse_support_markdown`，位于 `ECS/backend/collector/support_sync.py:211-241`。

- **表头怎么识别**：没有按表头文字识别。逐行处理以 `|` 开头的行，去掉首尾的 `|` 后按 `|` 切成格子（`:220-224`）；格子少于 5 个的行跳过（`:225-226`）；第 2 格为空、或第 4 格不是 `是` 也不是 `否` 的行跳过——表头行和分隔行就是这样被跳过的（`:227-229`）。
- **取前几格**：只取前 5 格，依次对应序号、库名、版本号、是否需要迁移、最终成功日期（`:214`、`:227`）。库名和是否需要迁移原样保存；版本号为空时存空值；成功日期符合 `YYYY-MM-DD` 才保存，否则存空值（`:186`、`:233-240`）。
- **重复行怎么处理**：库名重复时保留第一次出现的那一行（`:219`、`:230-232`）。
- **新增的「已适配 Python 版本」列**：现在没有被读取。函数的注释写明「之后的列不采集（上游 2026-12 在末尾加了『已适配 Python 版本』列）」（`:214-215`）；第 6 格及以后的格子没有进入任何变量（`:227`）。

对应的测试在 `ECS/backend/tests/test_support_sync.py`：

- 样例表头有两种：现在的表头有 6 列（序号、库名、版本号、是否需要迁移、最终成功日期、已适配 Python 版本，`:7`）；旧的表头有 5 列（`:8`）。分隔行按 5 列写（`:9`）。
- 断言覆盖的列：库名（`:23`、`:34`、`:50`）、版本号（`:24`、`:51`）、是否需要迁移（`:25`、`:27`）、成功日期（`:26`、`:28`、`:35`、`:52`）。序号列和「已适配 Python 版本」列没有断言。
- 覆盖的情形：6 列的行能解析（`:13-28`）；5 列的行仍能解析（`:30-35`）；表头、分隔行、格子不足的行、库名重复的行、日期格式不对的行、不是表格的行的处理（`:37-52`）；空输入和没有表格的输入返回空列表（`:54-56`）。
- 另一份测试 `ECS/backend/tests/test_routers/test_support.py:140-182` 也调用这个函数，断言同样只涉及库名、版本号、是否需要迁移、成功日期（`:146-178`）。

## 7. 没有核实的事项

| 序号 | 事项 | 没有核实的原因 |
|---|---|---|
| 1 | 生产机上实际安装的定时器单元文件：采集器、支持列表同步、brew 同步、大事记同步的现行周期、工作目录、环境文件 | 现行文件在 `ECS/_ops/` 下，任务禁止打开；只读了归档副本和调研文档的转述。要确认需要登录服务器 |
| 2 | 三个归档 `.service` 文件里 `Environment` 行的内容 | 任务规定不读取、不汇报 |
| 3 | 生产库和测试库里这些表的实际结构：唯一约束的形式和名称、迁移 084 至 096 是否已执行、各表行数 | 需要连接数据库，任务禁止 |
| 4 | `report.py` 写 `python_packages` 的语句在运行时的表现：`ON CONFLICT(name)` 与表上的 `(name, version)` 唯一约束是否匹配；插入语句没有给出 `category` 列时是否报错 | 没有运行代码，也没有连接数据库。只核对了语句与建表语句的字面 |
| 5 | `scheduler.py:405-410`「取不到令牌和用户名就不启动」这个分支在令牌为空时是否真的触发 | 取到的令牌是 `SecretStr` 类型的对象，真值判断作用于这个对象；没有运行验证 |
| 6 | CNB 接口的实际响应：列表接口是否带版本和标签、详情接口是否带许可和主页、`count` 字段的含义、标签接口的响应结构 | 没有调用 CNB 接口，只读了代码里的注释；代码注释之间写法不同（见 1.6） |
| 7 | CNB 公开文档里有没有「列出一个包的全部文件」的接口 | 查了 5 个页面（见下），没有找到这样的接口说明；接口清单文件在读取时被截断，不能据此断定没有 |
| 8 | 上游支持列表当前的表头和列数 | 2026-12-21 00:30 已核实（只取了一次公开文件，3,517,219 字节）：表头是 `序号 | 库名 | 版本号 | 是否需要迁移 | 最终成功日期 | 已适配 Python 版本`，61,740 个数据行都是 6 格，第 6 格都有值 |
| 9 | npm 下载量接口 `api.npmjs.org/downloads/point/last-month/…` 当前是否可用 | 没有调用 |
| 10 | `conan list`、`conan graph info` 命令的实际输出格式 | 没有运行 `conan` |
| 11 | 各环境变量（`OHPCD_SUPPORT_LIST_URL`、`CNB_REGISTRY_*`、`CNB_SYNC_*` 等）的实际取值 | 任务规定只写变量名和默认地址，不读取取值 |
| 12 | 本文件提到的测试在当前代码上是否通过 | 没有运行测试 |
| 13 | `timeline_sync.py` 的完整逻辑 | 任务只要求一行说明，只读了文件头和常量定义行 |
| 14 | Go 仓库里 `backend/` 这份 Python 副本是否被部署或运行 | 只做了文件比对，没有查部署说明和服务器 |
| 15 | 工作区根仓库 `dev/` 下各文档里关于 `python_wheels` 的说法是否准确 | 只统计了出现位置，没有逐条核对内容 |
| 16 | `registry_repo.delete_package` 在非测试代码里的调用方 | 没有逐个核对 |

第 7 项访问的 5 个页面：

1. `https://docs.cnb.cool/zh/`：首页，没有制品库接口的说明，只有「制品库」和「Open API」两个入口链接。
2. `https://docs.cnb.cool/zh/artifact/intro.html`：制品库介绍，列出各类制品库的子页面，没有列出任何接口路径。
3. `https://docs.cnb.cool/zh/artifact/pypi.html`：PyPI 制品库的使用说明，只给出索引地址 `https://pypi.cnb.cool/cnb/pypi-repo/-/packages/simple` 和用 pip、twine、poetry 拉取、上传的用法；没有「列出一个包的全部文件」的接口说明。
4. `https://docs.cnb.cool/zh/develops/openapi.html`：Open API 概览，没有接口路径，指向 `https://api.cnb.cool` 和 `https://api.cnb.cool/swagger.json`。
5. `https://api.cnb.cool/swagger.json`：读取到的内容在中途被截断，可见部分没有制品库相关的路径。

以上 5 页的内容是经网页抓取工具转述后读到的，没有逐字核对原文。
