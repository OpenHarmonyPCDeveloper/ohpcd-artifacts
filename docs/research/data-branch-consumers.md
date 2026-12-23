# distro 仓库 data 分支的输出有哪些使用方（只读核对，2026-12-21）

[English](../en/research/data-branch-consumers.md) | 简体中文

范围：只读。没有登录任何服务器，没有运行项目程序。路径前缀：`distro/` = `本机的 distro 检出`；`CI/` = `工作区`；`DevBox/` = `本机的 DevBox 源码`；`artifacts/` = `采集组件仓库`；`platform-go/` = `本机的 ohpcd-system/ohpcd-platform-go/backend-go`（平台后端的 Go 改写）。门户网关与门户网站的地址一律写作「门户网关的地址」。

## 0. 结论

1. **没有任何使用方按「分支名 + 路径」去读 `data` 分支。** 所有的读取都是内容寻址：先拿到文件的 git blob 编号，再按 `https://raw.atomgit.com/OpenHarmonyPCDeveloper/distro/blobs/{blob_sha}/{文件名}` 下载（`distro/docs/DISCOVERY.md:88-94`）。
2. **blob 编号只有一个来源：服务器上的指纹文件** `<平台暂存目录>/fingerprints.json`，由导出任务在每次推送以后写（`distro/tools/gen_catalogs.py:258-273`）。网关读它拼出发现文档；DevBox、PolarisTerm、门户网页都从发现文档里拿编号。
3. **直接从 `raw.atomgit.com` 下载这 6 个文件的只有三方**：DevBox（全部 5 个目录文件，brew 签名清单经门户接口间接取）、PolarisTerm（`python-status`、`python-packages`、`manifest.json`）、门户网页的服务端（只有 `manifest.json`）。网关自己只下载 `manifest.json`。
4. **DevBox 与 PolarisTerm 都把仓库路径写死在程序里**，不从发现文档读地址（`DevBox/entry/src/main/ets/utils/DiscoveryService.ets:132`、`CI/ai-terminal/src/main/devenv.ts:1405`）。所以只改服务端不能让它们改读 Release，必须发版。
5. 没有任何使用方验证 brew 签名清单的签名，也没有使用方核对内容的校验值。

## 1. 使用方清单

data 分支上现有的 6 个文件（`git ls-tree origin/data catalog/`）：`conan-packages.json.gz`（81,801 字节）、`manifest.json`（549,952，不压缩）、`npm-packages.json.gz`（822,157）、`ohpcd-brew-formula.jws.json`（65,273）、`python-packages.json.gz`（79,358）、`python-status.json.gz`（522,842）。`python-wheels.json.gz` 还没有发布，没有使用方。

| 使用方 | 读哪些文件 | 在哪里读 | 怎样取 | 现在依赖什么 |
|---|---|---|---|---|
| 导出任务（`ohpcd-catalog-export.timer`，每小时，`CI/ECS/backend/gateway/routers/admin_system_status.py:56`、`:61`；程序是 `distro/tools/gen_catalogs.py`） | 写全部 6 个文件；只「读」`data` 分支的目录清单 | `distro/tools/gen_catalogs.py:59-68`、`:117-120`（4 个 `.json.gz`）、`:124-143`（`manifest.json`）、`:145-164`（签名清单）、`:224-232` | 连平台数据库生成；在本地检出里 `git fetch`、`checkout`、`reset` 到 `origin/data`，再 `git ls-tree` 取旧的 blob 编号；有变化才提交并推送，没变化就结束（`:244-255`）；推送目标是 `gitcode.com`（`:253`） | 数据库的 4 张表；分支名 `data`（`:88`）；推送到 `gitcode.com` 的令牌（环境变量 `OHPCD_GIT_PUSH_TOKEN`，`:95-97`）；gzip |
| 导出任务写的指纹文件（不是 `data` 分支上的文件，但所有使用方都靠它） | 指纹文件 | `distro/tools/gen_catalogs.py:258-273` | 推送以后写一次；内容是 `repo` 和每个文件的 `blob_sha`、`bytes`；没有 `sha256` | 环境变量 `DISCOVERY_FINGERPRINTS_PATH`；文件名作键（带 `.gz`） |
| 网关：发现接口 `GET /api/discovery` | 本地的 `endpoints.json` 副本；指纹文件 | `CI/ECS/backend/gateway/routers/discovery.py:221-234`、`:252-268` | 请求时读服务器本地文件，不联网；进程内缓存，键是这两个文件的修改时间与大小（`:169-185`、`:301-320`）；变了就重建并重写静态快照（`:319`、`:323-341`） | 本地文件；`catalog_repo`；模板 `https://raw.atomgit.com/{repo}/blobs/{blob_sha}/manifest.json`（`:267-268`） |
| 网关：目录接口 `/api/runtimes/catalog`、`/api/runtimes/download`、`/api/runtimes/dl/...` | 指纹文件；`manifest.json` | `CI/ECS/backend/gateway/routers/runtimes.py:38`、`:51-61`、`:219-259` | 每次请求读一次指纹文件（`:228`）；进程内缓存，键是 `manifest.json` 的 blob 编号（`:47`、`:237-238`）；编号变了才用 httpx 下载（`:243`）；下载失败沿用旧清单，30 秒后再试（`:43`、`:248`） | `raw.atomgit.com`（`:39`）；blob 编号；不压缩的 JSON |
| 网关：`/api/ohpcd-brew/formula.jws.json` | 指纹文件；签名清单 | `CI/ECS/backend/gateway/routers/brew.py:78-97` | 每次请求读指纹文件（没有缓存），回 302，地址是 `https://raw.atomgit.com/{repo}/blobs/{blob_sha}/ohpcd-brew-formula.jws.json`（`:95-97`） | `raw.atomgit.com`；blob 编号；文件名 |
| 网关：`/api/brew/catalog` | 不读 `data` 分支 | `CI/ECS/backend/gateway/routers/brew.py:22-23`、`:30-56` | 读本地的 brew 清单文件（由另一个定时任务生成，`CI/ECS/backend/collector/brew_sync.py:29`），缓存 5 分钟（`:25`、`:33`） | 本地文件 |
| 网关：文档、技能、软件中心三个清单接口 | 不读 `data` 分支（三份清单只写在暂存目录，不推送） | `distro/tools/gen_catalogs.py:166-221`；`CI/ECS/backend/gateway/routers/docs.py:36-40`、`skills.py:36-40`、`software.py:33-36` | 读暂存目录里的三份清单；兜底代理从 `raw.atomgit.com` 取文档源仓、技能源仓的内容（`docs.py:117-146`） | 本地文件；其他仓库的 blob 编号 |
| 网关的后端改写（Go，尚未替换） | 与上面网关各项相同 | `platform-go/internal/routes/resources/resources.go:47-49`、`discovery.go:281`、`runtimes.go:273-299`、`brew.go:104` | 与 Python 版相同的指纹文件和地址模板 | 同上 |
| 门户网页：开发资源页（服务端取数） | 发现文档；`manifest.json` | `CI/ECS/web/src/lib/resources/load.ts:22-24`、`:73`、`:87-112` | 服务端取 `/api/discovery`，再按 `artifact_repo.manifest` 里的地址下载 `manifest.json`；进程内缓存，键是这个地址（`:84-110`）；页面每 10 分钟重新生成（`CI/ECS/web/src/app/resources/page.tsx:20`） | 地址只要是 `https://` 开头（`:88-89`）；发现文档里必须有 `catalog_fingerprints` 对象（`:59-60`）；`manifest.json` 的 `packages`（`:97`） |
| 门户网页：发现协议说明页 | 发现文档 | `CI/ECS/web/src/app/docs/api/discovery/page.tsx:27`、`:48-59`、`:66-67` | 服务端取一次，每 300 秒重新取；只显示 `manifest.json` 的编号和字节数 | 写死的门户网关的地址 |
| 门户网页：浏览器一侧 | 不直接读 `data` 分支 | `CI/ECS/web/src/components/PkgCatalogBoard.tsx:675`、`BrewBoard.tsx:114` | 浏览器取网关的目录接口和 brew 目录接口 | 网关接口 |
| brew 配方页（服务器上的静态页，浏览器取数） | 签名清单 | `CI/newui/prototype-a11y/brew-packages.html:94`、`:176`、`:563` | 浏览器取门户网关的 `/api/ohpcd-brew/formula.jws.json`，跟着 302 到 `raw.atomgit.com`；失败时取同目录里的一份快照 | 门户接口；`raw.atomgit.com` |
| DevBox | 发现文档；`manifest.json`、`python-status`、`python-packages`、`npm-packages`、`conan-packages`；签名清单（间接） | `DevBox/entry/src/main/ets/utils/DiscoveryService.ets:22`、`:129-135`、`:282-290`；`EnvStore.ets:141-198`；`PyCatalogService.ets:96-117`；`NpmCatalogService.ets:85-104`；`ConanCatalogService.ets:96-101`；`PyVersionsService.ets:64-83` | 启动时取一次发现文档，进程内 1 小时内不重复取（`DiscoveryService.ets:143`、`:160`）；取不到用上次保存的文档（`:205-234`）；地址按 `https://raw.atomgit.com/OpenHarmonyPCDeveloper/distro/blobs/{blob_sha}/{文件名}` 拼出，文件名分别写成 `manifest.json.gz`（`EnvStore.ets:166`）、`python-status.json.gz` 等 | 写死的仓库路径；blob 编号；主机白名单里没有 `github.com`（`DiscoveryService.ets:28-31`）；gzip 或不压缩都能读 |
| PolarisTerm（`ai-terminal`） | 发现文档；`python-status`、`python-packages`；`manifest.json` | `CI/ai-terminal/src/main/devenv.ts:563`、`:568`、`:629-649`、`:1361-1418`；`CI/ai-terminal/src/renderer/src/DevEnvPanel.tsx:532-562` | 发现文档 60 秒内不重复取（`devenv.ts:684-690`），取不到用保存的文档，再用安装包里的快照（`:689-714`；快照在 `discovery-seed.ts:8`）；两份清单每个进程加载一次（`:1450-1459`），地址是 `https://raw.atomgit.com/OpenHarmonyPCDeveloper/distro/blobs/{blob_sha}/{文件名}.gz`（`:1378-1379`、`:1405`）；磁盘缓存按 blob 编号判断（`:1388-1391`）；`manifest.json` 按 `artifact_repo.manifest` 下载，缓存 5 分钟（`DevEnvPanel.tsx:548-562`） | 写死的仓库路径；blob 编号；发现文档里的 `catalogs.python_status`（`:1371`）；主机白名单里没有 `github.com`（`:568`）；地址以 `.gz` 结尾才解压（`:1355`） |
| 采集组件里的读者模型（只用来比对，不是线上使用方） | 6 个文件、发现文档 | `artifacts/internal/readers/devbox.go:28-37`、`:135`、`:320`、`:335`；`portal.go:12`、`:27-33`、`:48-75`；`polaris.go:174-215`；`artifacts/internal/contract/contract.go:24-31`、`:51`、`:241-283` | 转写上面三方与网关的取法；`contract.go:276-283` 要求 `artifact_repo.manifest` 等于 `raw.atomgit.com` 的 blob 地址 | 同上 |

没有查到使用的地方：`CI/worker-app/`、`CI/buildbot/`、`CI/ECS/portalapi/`（只有录制脚本 `CI/ECS/portalapi/legacyref/record_legacy_samples.py:367` 记下发现接口这个路径）、网关的 `services/scheduler.py` 和 `services/*cnb*`（检索 `discovery|catalog|fingerprint|raw\.|brew` 没有命中）。`CI/dev/backup_repo.sh:33-37`、`CI/dev/backup_repo_local.py:86-91` 取的是 volces 制品仓里的同名文件，不是 `data` 分支。`CI/dev/hnp_parse.py:89-93` 是一个一次性脚本，按发现文档里的编号取 `manifest.json`。

distro 仓库自己的工具都不读 `data` 分支：`tools/check.py` 只对 `endpoints.json` 里的地址探活（`distro/tools/check.py:82-137`），`tools/verify.py` 只核对制品地址（`distro/tools/verify.py:320-341`），`tools/gen_manifest.py`、`gen_brew_jws.py`、`gen_docs_manifest.py`、`gen_skills_manifest.py`、`gen_software_manifest.py` 只生成文件。

两处名字对不上，设计 Release 的文件名时要留意：

- `endpoints.json` 和发现文档里的 `catalogs` 写的是不带 `.gz` 的路径（`distro/endpoints.json:13-16`、`CI/ECS/backend/gateway/routers/discovery.py:75-81`），模式文件也只允许这种写法（`distro/schema/discovery.schema.json:59`）；`data` 分支上的文件都带 `.gz`。PolarisTerm 自己补上 `.gz`（`devenv.ts:1379`），DevBox 不用 `catalogs`。
- brew 签名清单不在 `catalogs` 里，协议文档列出的文件也只有 5 个（`distro/docs/DISCOVERY.md:93-94`）；它只出现在指纹文件里。

## 2. 各使用方要改读 Release 需要改什么

| 使用方 | 需要改什么 | 只增加、不改旧内容的做法行不行 |
|---|---|---|
| 导出任务 | 现在只会 `git push` 到 `gitcode.com`（`distro/tools/gen_catalogs.py:250-254`），要另加上传 Release 的步骤和另一套令牌 | 同时推送 `data` 分支并上传 Release：对读者是只增加；停掉推送对现有读者不兼容 |
| 网关（发现、目录、brew 三处）和它的 Go 改写 | 网关不读 `data` 分支，只读指纹文件。要让指纹文件多带每个文件的下载地址（或换掉 `repo` 的含义），再把三处写死的 `raw.atomgit.com` 模板改成用这个地址（`discovery.py:267-268`、`runtimes.py:39` 与 `:243`、`brew.py:95-96`；Go 版 `discovery.go:281`、`brew.go:104`、`resources.go:49`）。另外：目录接口下载时没有设置跟随重定向（`runtimes.py:69-72`），Release 的下载地址会不会重定向要另外核对 | 指纹文件只增加字段：旧代码不受影响，可行。模式文件允许指纹条目多出别的键（`distro/schema/discovery.schema.json:75-92`）。发现文档有 8 KB 上限，超出只记日志（`discovery.py:45`、`:315-316`），多 6 个地址仍在余量内（上次实测 4,492 字节，`CI/dev/research/20261220-artifact-collection-inventory.md:175`） |
| 门户网页的开发资源页 | 不用改程序：它跟着 `artifact_repo.manifest` 走，只要求 `https://`（`load.ts:88-89`） | 可行，属于只增加 |
| 门户网页的说明页 | 取法不用改；页面上写死的示例文字要手工更新（`discovery/page.tsx:120-121`、`:184-193`） | 可行 |
| brew 配方页 | 不用改：它取门户接口，由网关跳转 | 可行 |
| DevBox 的 5 个目录文件 | 必须发版。仓库路径写在程序里（`DiscoveryService.ets:132`），它不读发现文档里的 `catalog_repo`、`catalogs`、`artifact_repo.manifest`（`:274-279`）。要么改成读发现文档里的地址，要么改模板。`manifest.json` 这一处还要改文件名：现在用 `manifest.json.gz` 这个名字去取（`EnvStore.ets:166`），而文件实际是不压缩的 `manifest.json`。不压缩的内容它能读（`GunzipUtil.ets:32-34`），所以 Release 资产可以保持不压缩 | 只改服务端对它不兼容。若改成从发现文档取地址，还要把 `github.com` 加进白名单（`DiscoveryService.ets:28-31`） |
| DevBox 的 brew 签名清单 | 不用改：取门户接口（`BrewCatalogService.ets:253`），由网关跳转 | 可行 |
| PolarisTerm 的两份清单 | 必须发版。地址是「编号 + 写死的模板」拼出来的（`devenv.ts:1405`），文件名取自 `catalogs` 里的路径再加 `.gz`（`:1378-1379`） | 只改服务端不兼容 |
| PolarisTerm 的 `manifest.json` | 地址来自 `artifact_repo.manifest`，但主机必须在白名单里，否则整段弃用（`devenv.ts:598`、`:568`） | 地址改到白名单外的域名时不兼容；要发版加白名单 |
| 读者模型（采集组件） | `contract.go:255-261` 要求 `catalogs` 五个路径固定，`:264-275` 要求 6 个文件都有 blob 编号，`:276-283` 要求 `artifact_repo.manifest` 等于 `raw.atomgit.com` 的地址。发现文档的写法一变，这几处核对要跟着改 | — |
| 协议文档 | `distro/docs/DISCOVERY.md:88-94`、`distro/docs/WORKFLOW.md:29-32` 与 `:64-65`、`distro/SPEC.md:162-166`、`data` 分支的 `README.md:6`（写明消费入口是发现接口）要同步改 | — |

三个与 Release 直接相关的差别：

- **地址不再由内容决定。** 现在地址里带着 blob 编号，内容一变地址就变（`distro/docs/DISCOVERY.md:88-91`）。Release 资产如果同名覆盖，地址不变而内容变了，网关按编号判断缓存的逻辑（`runtimes.py:237-238`）和中间缓存都可能给出旧内容。
- **文件名必须完全一致。** DevBox 对 `manifest.json` 请求的名字是 `manifest.json.gz`（`EnvStore.ets:166`），靠 blob 地址按编号返回内容才取得到（`GunzipUtil.ets:23` 的注释这样记载，没有另外实测）。PolarisTerm 以地址是否以 `.gz` 结尾决定解不解压（`devenv.ts:1355`）。
- **两个客户端的白名单里都没有 `github.com`**（`DiscoveryService.ets:28-31`、`devenv.ts:568`）。凡是经过白名单检查的地址都要发版才能放行；DevBox 拼清单地址的那一步不经过白名单检查（`DiscoveryService.ets:129-135`）。

## 3. 网关里发现接口与 brew 的数据路径

1. **写入。** 导出任务推送以后，把每个文件的 blob 编号和字节数写到指纹文件（`distro/tools/gen_catalogs.py:258-273`）。没有变化时不推送也不写（`:244-247`）。清单里带着生成时间（`:109`），所以每次生成的内容都不同，编号每小时都会变（`CI/dev/research/20261220-artifact-collection-inventory.md:134` 记录了相邻两次提交 6 个文件的编号全部不同）。
2. **发现接口怎么用它。** 每次请求先比较两个本地文件（`endpoints.json` 副本、指纹文件）的修改时间与大小，和上次一样就直接返回进程内缓存的文档（`discovery.py:173-185`、`:303-304`）；不一样就重新读两个文件，把指纹文件的 `files` 整体放进 `catalog_fingerprints`，把 `repo` 放进 `catalog_repo`，再拼出 `artifact_repo.manifest`（`:252-268`），然后重写静态快照文件（`:319`、`:323-341`，先写临时文件再替换）。
3. **静态快照优先。** 站点服务器对发现接口的地址先找静态快照文件，找不到才转给网关进程（`CI/dev/nginx_discovery_patch.py:8-17`）。网关进程启动时也会写一次快照（`CI/ECS/backend/gateway/main.py:125-132`）。
4. **「导出运行以后访问一次发现接口」做了什么。** 这一步不在 `gen_catalogs.py` 里（这个文件不联网，`:16-22` 的导入里没有网络模块）。工作区的文档记载：旧导出的单元文件在运行以后「访问一次网关的发现接口」（`CI/dev/handoff/20261221-arch-to-artifacts-n29-notice-portal-readonly-check-results-five-items-and-what-they-mean-for-the-plan.md:18`、`:32`）；单元文件不在平台仓库里（`CI/dev/handoff/20261221-portal-to-arch-n29-six-items-tz-like-escape-python-packages-statement-timers-not-in-deploy-scripts-ro-identity-bandwidth-inventory.md:40`）。按代码推断，这一次访问的作用是：请求到了网关进程，网关发现指纹文件变了，重建发现文档并重写静态快照；此后站点服务器给出的静态快照才是新一批的编号。访问的地址是网关进程的端口还是经站点服务器的对外地址，没有查到（见第 4 节）。
5. **缓存会不会变旧。** 进程内的发现文档没有按时间的过期，也没有后台任务定时刷新（`services/scheduler.py` 里没有相关任务）；它靠「下一次请求到了网关进程」来更新。会变旧的情况有两种：
   - 请求都经站点服务器的对外地址进来，静态快照文件已经存在，于是永远不经过网关进程（`nginx_discovery_patch.py:12`）。这时进程内缓存和静态快照都停在最后一次，直到网关重启（`main.py:125-132`）或有请求直接到达网关进程。
   - 接口响应带着「缓存 300 秒」的头（`discovery.py:360`），客户端和中间缓存最多晚 5 分钟。

   另有一条可能的自愈途径，但没有在服务器上核对：门户网页的开发资源页每 10 分钟在服务端重新生成时取一次发现接口（`load.ts:13`、`:73`、`CI/ECS/web/src/app/resources/page.tsx:20`），按注释生产上取数的基址是「本机回环到网关」（`load.ts:11-12`）。如果属实，这些请求会直接到达网关进程，顺带刷新。环境变量 `DISCOVERY_API_BASE` 只改文档里的平台接口地址（`discovery.py:239-241`），与取数基址不是一回事。
6. **目录接口不依赖那一次访问。** 它每次请求都读指纹文件，编号变了就重新下载 `manifest.json`（`runtimes.py:228`、`:237-243`）。brew 的跳转同样每次读指纹文件（`brew.py:85`），没有缓存。
7. **`/api/brew/catalog` 与 `data` 分支无关。** 它读的是另一个定时任务生成的本地 brew 清单（`brew.py:22`、`:35-43`）。

## 4. 没有查到的地方 / 不确定

1. 旧导出的单元文件（`ohpcd-catalog-export.service`）不在平台仓库，也不在本机的副本里；它运行以后访问发现接口用的地址、带不带参数，没有查到。服务器上的脚本副本（`/usr/local/bin/gen_catalogs.py`）与仓库里的版本是否一致，没有核对。
2. 生产上网关进程的环境变量 `DISCOVERY_FILE_PATH`、`DISCOVERY_STATIC_PATH`，以及门户网页的 `BACKEND_API_BASE` 的实际值，没有核对；只知道指纹文件的路径（`docs/制品采集-安装与切换方案.md:277`）。
3. 服务器上的 brew 配方页与 `CI/newui/prototype-a11y/brew-packages.html` 是不是同一份，没有核对。
4. `raw.atomgit.com` 的 blob 地址是不是只按编号取内容、不看后面的文件名：只有 DevBox 注释里的记载（`GunzipUtil.ets:23-25`），没有实测。
5. DevBox 取 brew 签名清单时经过门户接口的 302 跳转，设备上的网络库是否自动跟随跳转，没有核对（`BrewCatalogService.ets:100-104`）。
6. GitHub 的 Release 下载地址是否重定向到别的域名、生产的网关和用户的设备能不能连上 GitHub：没有核对（这次任务不允许联网核对）。网关下载时没有设置跟随重定向（`runtimes.py:69-72`）。
7. DevBox 的零流量比对实际不生效：它比较的是指纹里的 `sha256`（`EnvStore.ets:151-159`、`DiscoveryService.ets:287`），而指纹文件里没有这个键（`gen_catalogs.py:262-265`）。这是从代码得出的，没有在设备上验证。
8. `python-wheels.json.gz` 尚未发布；`ai-terminal` 只检索了 `src/`、`hap/`、`native/`、`tools/`、`vendor/`、`rsp-deps/` 下的源码类型文件，构建产物目录没有查。
9. `CI/ECS/_ops/`、`CI/20261218/` 和各种凭据文件按规则没有打开。
