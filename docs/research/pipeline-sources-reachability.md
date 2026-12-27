# 采集的各个来源能不能从 GitHub 的运行环境连上（官方文档核实，2026-12-21）

[English](../en/research/pipeline-sources-reachability.md) | 简体中文

读法：

- 「官方文档写明」：本次用抓取工具从官方文档页取到的原文。引文由工具提取，个别标点可能与页面略有出入。
- 「本机探测」：从本机（中国大陆网络）发一次不带凭据的请求，只看状态码。不代表 GitHub 的运行环境。
- 「未能取到」：官方页面取不到，下面写明地址。
- 「凭记忆，未核实」：没有取到依据，只作提示，不能当事实用。
- 白名单以外的主机（各家的文档站、GitHub 的上传主机）只写成「某主机的子域」，不写完整主机名。
- 取文档的时间是 2026-12-21 晚到 12-22 凌晨（本机时间）。

本机对 GitHub 自己的几个主机连不上或很慢：`github.com` 连接超时，`raw.githubusercontent.com` 20 秒内收到 0 字节，`ohos-python.github.io` 20 秒只收到 3.5 MB 中的 0.37 MB。所以 GitHub 的文档只经文档站取到；npm 放在 `github.com` 上的仓库文档没能取到。

## 1 来源表

依据：`采集组件仓库\internal\config\config.go` 的 `Default()` 与 `SecretsFromEnv()`，README 的「设置与凭据」「每件事的细节」，以及 `internal\cnb`、`internal\pipindex`、`internal\jobs`、`internal\fetch`、`internal\readers`、`internal\contract`。

| 编号 | 地址 | 用途（子命令） | 凭据（只有环境变量名） | 备注 |
|---|---|---|---|---|
| S1 | `https://api.cnb.cool/OpenHarmonyPCDeveloper/<仓>/-/packages?type=…&page=…&page_size=…`，以及 `…/-/packages/<类型>/<包>/-/tags` | 列出 Conan、PyPI 两个仓的全部包，逐个取详情与标签（`registry`、`support` 的热门制品统计、`serve`） | 要。HTTP Basic 认证，用户名 `cnb`，密码是访问令牌：`CNB_REGISTRY_USER`、`CNB_REGISTRY_TOKEN`。令牌没配置时 `registry` 这件事失败 | 遇到 429、5xx 或连不上最多试 5 次，间隔 1、2、4、8 秒，按 `Retry-After` 等时最多 60 秒 |
| S2 | `https://pypi.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages/simple/<包>/` | PyPI 每个包的文件列表页（`registry`） | 不要（代码不带认证头） | 重试规则与 S1 相同 |
| S3 | conan 里配置的 remote `ohpcd`。主机是 `conan.cnb.cool`，地址不在程序里，在 conan 自己的配置里 | `conan list '*' -r ohpcd -f json`（`conan`） | 不要。`conan list` 用的搜索接口匿名可用；流水线登记 remote 时不登录（2026-12-23 探测以后的做法）。官方文档另有登录的示例，记在第 2.1 节的表里 | 地址不对时 conan 退出码仍是 0，组件按出错处理 |
| S4 | `https://registry.npmjs.org/-/v1/search?text=…&size=250&from=…` | `@ohos-ports` 下的适配包（`support`） | 不要 | 每页 250 条，最多 100 页，页间等 0.8 秒 |
| S5 | `https://api.npmjs.org/downloads/point/last-month/<包名 1>,<包名 2>,…`（成批查询，2026-12-24 起；以前是 `…/last-month/<包>`，每个包 1 次请求） | 每个适配包对应的上游包（名字去掉 `@ohos-ports/`）上个月的下载次数（`support`） | 不要 | 一批最多 128 个包名，包名连同逗号合计不超过 4,000 字节，相邻两批间隔 1 秒。取不到只记日志，不算失败 |
| S6 | `https://api.github.com/repos/ohos-ports/ohos-compatible-packages/contents/data` | 无需适配清单的目录列表（`support`） | 不要。流水线里代码带上 GitHub 自动提供的令牌（环境变量 `GITHUB_API_TOKEN`，2026-12-24 起）；没有设这个变量时按匿名请求计 | 1 个请求 |
| S7 | `https://raw.githubusercontent.com/ohos-ports/ohos-compatible-packages/main/data/<文件>.jsonl` | 无需适配清单的文件（`support`） | 不要 | 文件个数本机取不到 |
| S8 | `https://ohos-python.github.io/ohos-python-support-list/support_list.md` | 上游适配清单，约 3.5 MB（`support`） | 不要 | |
| S9 | `https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories/<分类>` | 8 个分类文件（`support`） | 不要 | |
| S10 | `https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git` | 配方仓库：克隆、取回（`brew`） | 读不要。程序没有为它配置凭据 | |
| S11 | `https://harmonybrew.atomgit.com/api/formula.jws.json` | 官方配方清单，约 12 MB（`brew`） | 不要 | 超时 120 秒 |
| S12 | `https://gitcode.com/OpenHarmonyPCDeveloper/distro.git` 的 `data` 分支 | 克隆、取上一批的文件、推送新一批（`export`） | 推送要 `OHPCD_GIT_PUSH_TOKEN`（git 的凭据助手，用户名 `oauth2`）；克隆与取回按匿名 | 令牌没配置时这一次不推送并报错 |
| S13 | `https://raw.atomgit.com/<仓库>/blobs/<sha>/<文件名>` | 读方模型里写死的下载地址（DevBox、网关）。只在 `contractcheck` 核对时作为规则，程序自己不访问 | 不要 | `internal\readers\devbox.go`、`portal.go`，`internal\contract\contract.go` |

与来源有关、但不是网络地址的几项：

- `OHPCD_DB_URL`：平台数据库的连接串。`compare`、`seed-adapted` 用它，设置里 `platform.write` 为真时 `registry`、`support`、`conan` 也用它。平台库在内网，GitHub 的运行环境连不上。
- `BREW_JWS_PRIVATE_KEY`：签名私钥文件的位置。程序运行签名脚本以前先检查这个文件存在并且能打开。
- `DISCOVERY_FINGERPRINTS_PATH`：网关读的指纹文件的位置。只有这一次导出会推送时才写。
- `OHPCD_ARTIFACTS_CONTROL_TOKEN`、`CNB_PURGE_REGISTRIES`：分别用于 `serve` 的控制接口和覆盖删除名单，与来源无关。
- 配置里没有、但流水线一定会用到的隐含来源（推断，未经代码核实）：安装 conan 要从 PyPI 官方源取包，编译程序要取 Go 模块。

## 2 逐个来源的证据

### 2.1 CNB（S1、S2、S3）

| 来源 | 类别 | 要不要凭据（变量名） | 地域与速率限制 | 依据（地址与原文） | 核实到什么程度 |
|---|---|---|---|---|---|
| S1 `api.cnb.cool` | 制品仓接口 | 要：`CNB_REGISTRY_USER`、`CNB_REGISTRY_TOKEN` | 文档没有写速率限制，也没有写地域或海外访问 | `https://docs.cnb.cool/zh/artifact/intro.html`：「匿名操作，仅允许拉取公开制品库制品，其余操作被拒绝。」「访问令牌缺失时，系统视为匿名访问，操作权限会受限。」 | 认证方式官方文档写明；匿名列包返回 401 是本机探测 |
| S1 认证的写法 | 同上 | 用户名固定为 `cnb`，密码是访问令牌 | 令牌有到期时间 | `https://docs.cnb.cool/zh/guide/access-token.html`：「访问代码仓库和制品库时，用户名固定为 cnb，密码填访问令牌。」「到期时间：过期后无法使用」 | 官方文档写明 |
| S1 令牌失效的后果 | 同上 | | | `https://docs.cnb.cool/zh/artifact/intro.html`：「携带错误的访问令牌（令牌登录之后过期也会被视为非正常令牌），即使是拉取公开制品库的制品，也会被拒绝。」 | 官方文档写明 |
| S2 `pypi.cnb.cool` | 文件列表页 | 不要（文档的安装示例都带令牌，但没有一句话说公开库必须带令牌） | 文档没有写 | 同上页：「公开制品库制品拉取任何人都可以拉取，无需登录鉴权」；`https://docs.cnb.cool/zh/artifact/pypi.html` 的示例地址以 `/-/packages/simple` 结尾 | 官方文档写明（匿名可拉取）；文件列表页匿名返回 200 是本机探测 |
| S3 `conan.cnb.cool` | conan remote | 要：`conan remote login -p <令牌> <remote> cnb` | 文档没有写 | `https://docs.cnb.cool/zh/artifact/conan.html`：示例 `conan remote add cnb-conan-repo https://conan.cnb.cool/cnb/conan-repo/-/packages/`，登录命令 `conan remote login -p <YOUR_TOKEN> <REMOTE_NAME> cnb` | 官方文档写明（地址形式与登录方式）；`ohpcd` 这个 remote 的实际地址在服务器的 conan 配置里，本次没有看。现行做法：流水线登记 remote 时不登录，`conan list` 用的搜索接口匿名可用（2026-12-23 从运行环境探测返回 200，第 5.1 节） |
| CNB 整体 | 托管位置与额度 | | 免费额度只有存储一项，没有流量和调用次数的限制 | `https://docs.cnb.cool/zh/pricing.html`：「对象存储：制品、LFS 对象、图片及附件占用的存储空间，免费额度 100GiB。」「社区版数据托管于 CNB 公有云，开箱即用」 | 官方文档写明；「托管在 CNB 公有云」不是地域说明 |
| CNB 海外访问 | | | | 查了 `https://docs.cnb.cool/` 的首页（中、英）、访问令牌、制品库介绍、PyPI、Conan、定价、常见问题共 8 页，没有一句关于海外访问、加速、地域或限流 | 未能取到：没有官方表述 |

本机探测（不带凭据，不代表 GitHub 的运行环境）：

- `api.cnb.cool` 的列包地址返回 401，用时 0.28 秒。与文档一致：列包不属于「拉取制品」，匿名被拒。
- `pypi.cnb.cool` 上 `numpy` 的文件列表页返回 200，用时 0.44 秒。
- `conan.cnb.cool/` 返回 404：主机能连上，根路径没有页面。
- 2026-12-23（架构会话第 63 条）不带任何凭据又探测一次，逐项的状态码与用时写在《制品采集-流水线运行与发布 设计》第 8.6 节。要点：`api.cnb.cool` 的列包与取详情匿名都是 401；pip 读的包名索引没有根页（`/-/packages/simple/` 匿名返回 404），网页端的列表页（`/-/registries`）匿名能打开但页面里没有包名；每个包的文件列表页匿名返回 200（只有网页这一种形式）；匿名下载一个公开的 wheel 成功，SHA-256 与页面上的相同；对文件发 HEAD 返回 404，匿名拿不到文件大小；Conan：`conan list` 用的搜索接口（`/-/packages/v2/conans/search`）匿名返回 200（11,287 条），配方的修订清单（`/v2/conans/<包名>/<版本>/_/_/revisions`）与配方文件（其下的 `/files/conanfile.py`）匿名返回 200，`v2/ping` 返回 404，包清单的地址没有找到对的写法。对制品仓的两个主机、网页端与文档站一共 41 次请求（39 次 GET、2 次 HEAD）。

### 2.2 npm（S4、S5）

| 来源 | 类别 | 要不要凭据（变量名） | 地域与速率限制 | 依据（地址与原文） | 核实到什么程度 |
|---|---|---|---|---|---|
| S4 `registry.npmjs.org/-/v1/search` | 搜索接口 | 不要 | 登录用户的请求频率比匿名高，具体数字没有写 | `https://blog.npmjs.org/post/164799520460/api-rate-limiting-rolling-out.html`（2017-08-30）：「We're therefore rolling out more explicit rate-limiting for all registry apis.」「We will be allowing logged-in users to make requests at a higher rate than anonymous users.」「Your tools should be ready to handle responses with http status code 429」 | 官方博客写明有限流；没有数字 |
| S4 查询条件 | 同上 | | 查询词至少 3 个字符 | 同上：「we limit package search requests to queries that are at least three characters long.」 | 官方博客写明 |
| S4、S5 整体 | 可接受用量 | | 每月 500 万次请求以内算可接受 | `https://blog.npmjs.org/post/187698412060/acceptible-use.html`（2019-09-13）：「Up to five million requests to the registry per month are considered acceptable at this time.」「A request rate above that threshold is considered excessive, unacceptable use.」 | 官方博客写明。2019 年的数字，现在是否仍是这个数未能取到 |
| S5 `api.npmjs.org` | 下载量接口 | 不要 | 单个包一次最多取 18 个月的数据 | 同第一篇：「You may now request at most 18 months of data at a time for single-package queries.」「We reserve the right to further limit API usage without warning」 | 官方博客写明。现行做法：组件从 2026-12-24 起用成批查询，见本表下面一段 |
| S4、S5 现行限额 | | | | npm 仓库里的接口文档放在 `github.com` 的 npm 组织下，本机连接超时 | 未能取到 |
| 地域 | | | | 查过的官方页面里没有关于地域或海外访问的表述 | 未能取到 |

程序对 npm 的用量很小：搜索最多 100 页（实际页数由结果总数决定），下载量用 npm 的成批查询，一次请求最多带 128 个上游包名（2026-12-24 起是这个做法，以前是每个适配包 1 次请求）。

本机探测：搜索接口返回 200（3.1 秒），下载量接口返回 200（1.0 秒）。

### 2.3 GitHub（S6 到 S9，以及运行环境自己）

| 来源 | 类别 | 要不要凭据（变量名） | 地域与速率限制 | 依据（地址与原文） | 核实到什么程度 |
|---|---|---|---|---|---|
| S6 `api.github.com` | REST 接口 | 流水线里带 GitHub 自动提供的令牌（环境变量 `GITHUB_API_TOKEN`，只发给这一个主机，2026-12-24 起）；没有设这个变量时不带 | 匿名：每个来源地址每小时 60 次；个人令牌：每小时 5,000 次；Actions 里的 `GITHUB_TOKEN`：每个仓库每小时 1,000 次 | GitHub 文档站（`github.com` 的 docs 子域）`/en/rest/using-the-rest-api/rate-limits-for-the-rest-api`：「The primary rate limit for unauthenticated requests is 60 requests per hour.」「Unauthenticated requests are associated with the originating IP address, not with the user or application that made the request.」「count towards your personal rate limit of 5,000 requests per hour.」「The rate limit for `GITHUB_TOKEN` is 1,000 requests per hour per repository.」 | 官方文档写明 |
| S6 超限以后 | 同上 | | 超限返回 403 或 429，等到 `x-ratelimit-reset` 指定的时刻再试；并发不超过 100 | 同上页：「If you exceed your primary rate limit, you will receive a `403` or `429` response」「No more than 100 concurrent requests are allowed.」 | 官方文档写明 |
| S7、S9 `raw.githubusercontent.com` | 原始文件 | 不要 | 没有找到文档写限额 | 取到的文档页里没有专门说这个主机的限额 | 未能取到 |
| S8 `ohos-python.github.io` | GitHub Pages 站点 | 不要 | 软限额：每月带宽 100 GB | GitHub 文档站 `/en/pages/getting-started-with-github-pages/github-pages-limits`：「GitHub Pages sites have a *soft* bandwidth limit of 100 GB per month.」「If your site exceeds these usage quotas, we may not be able to serve your site」 | 官方文档写明。每轮取一次 3.5 MB，远低于限额 |
| 运行环境在哪里 | 运行环境 | | 标准的 Linux 运行环境用多云池，在 AWS 或 Azure 上；取到的文档没有写可以选定区域 | GitHub 文档站 `/en/actions/concepts/runners/github-hosted-runners`：「GitHub Actions uses a multi-cloud compute pool to help improve runner availability for eligible Linux jobs.」「These jobs can run on either Amazon Web Services (AWS) or Microsoft Azure.」「GitHub hosts Windows runners and Linux runners that don't use multi-cloud compute on virtual machines in Azure.」 | 官方文档写明。取到的两页里没有写具体的区域名，也没有写使用者可以选择区域 |
| 运行环境的出口地址 | 同上 | | 出口地址不限于 Azure 的地址段，也不专用于 Actions；清单每周更新一次；官方不建议把这些地址段加进白名单 | GitHub 文档站 `/en/actions/reference/runners/github-hosted-runners`：「Eligible Linux runners use a multi-cloud compute pool, so their outbound IP addresses are not limited to Azure datacenter ranges.」「These ranges are not dedicated to GitHub Actions.」「The list of GitHub Actions IP addresses returned by the API is updated once a week.」「If you use an allowlist to control access to your internal resources from GitHub-hosted runners, we do not recommend adding these ranges to it.」 | 官方文档写明 |
| 出口地址清单 | 同上 | | `https://api.github.com/meta` 的 `actions` 字段 | 同上页：「To get the full set of IP address ranges from which GitHub-hosted runners may be assigned an IP address, use the `actions` key」 | 官方文档写明。本机取这个接口时应答头是 `Cache-Control: public, max-age=60, s-maxage=60`，列出的地址段有几百个（内容被截断，没有数清） |
| 运行环境能不能主动连外网 | 同上 | | 运行环境必须能连到 GitHub 自己的几个域名；文档没有对外网访问作别的限制 | 同上页：「A GitHub-hosted runner must establish connections to GitHub-owned endpoints to perform essential communication」 | 官方文档写明（只写了必须连到的域名）；「对外网没有限制」是从文档没有写限制推出来的 |

本机探测：`raw.githubusercontent.com` 20 秒超时，`ohos-python.github.io` 20 秒内没有取完。这是本机到 GitHub 的方向不通，与 GitHub 的运行环境去取这些文件是两件事。

### 2.4 GitCode 与 AtomGit（S10、S12、S13、S11）

| 来源 | 类别 | 要不要凭据（变量名） | 地域与速率限制 | 依据（地址与原文） | 核实到什么程度 |
|---|---|---|---|---|---|
| S12 推送 | git 推送 | 要：`OHPCD_GIT_PUSH_TOKEN` | | GitCode 文档站（`gitcode.com` 的 docs 子域）`/docs/apis/`：「大多数 GitCode API 请求需要认证，或者在未提供认证时只返回公共数据。」「你可以通过个人访问令牌使用 GitCode API 进行认证。」 | 官方文档写明的是接口的认证方式；推送用的令牌的权限范围和有效期未能取到 |
| GitCode、AtomGit 接口 | 接口 | | 接口限流：默认每分钟 400 次、每小时 4000 次 | 同上页：「429 Too Many Requests用户超过了应用程序速率限制，默认 400/分，4000/小时」；AtomGit 接口文档站（`atomgit.com` 的 `atomgit-api-doc` 子域）`/guide/3.errors.html`：「429：按返回的限流信息退避后重试，不要在到达上限后继续并发打请求。」 | 官方文档写明。这是接口的限额，git 克隆与推送是否按同一个数计，文档没有写 |
| S10、S12 读取 | git 克隆与取回 | 匿名读取公开仓库 | | 没有找到官方文档写公开仓库可以匿名克隆（查了帮助首页、入门指南、快速入门、接口文档首页） | 未能取到；匿名能读是本机探测 |
| S11 `harmonybrew.atomgit.com` | 配方清单 | 不要 | | 没有找到官方文档 | 未能取到；本机探测 |
| S13 `raw.atomgit.com` | 原始文件 | 不要 | | 没有找到官方文档写这个主机的地址形式 | 未能取到；本机探测 |
| 海外访问 | | | | GitCode 的产品介绍只写它提供「国内 GitHub 加速服务」，取到的页面里没有关于海外访问的表述 | 未能取到 |

本机探测（不代表 GitHub 的运行环境）：

- `git ls-remote` 匿名列出 `distro.git` 的分支成功（看到 `data`、`main` 等分支），匿名列出 `ohpcd-brew.git` 的分支也成功。
- `harmonybrew.atomgit.com` 的配方清单返回 200，用时 7.8 秒。
- `raw.atomgit.com` 能连上（0.29 秒）。用测试数据里的一个地址探测返回 404；这个地址来自固定的测试样本，可能已经过期，不能说明线上的地址失效。

## 3 流水线设计要用的 GitHub 事实

依据都是 GitHub 文档站（`github.com` 的 docs 子域），路径写在表里。

| 事项 | 结论 | 依据（路径与原文） |
|---|---|---|
| Release 资产的下载地址 | 文档写明两种写法：仓库地址加 `releases/latest`，以及 `…/releases/latest/download/<资产文件名>` | `/en/repositories/releasing-projects-on-github/linking-to-releases`：「To link directly to a download of your latest release asset that was manually uploaded」，后缀是 `/releases/latest/download/asset-name.zip` |
| 带标签的下载地址 | 文档里没有取到 `releases/download/<标签>/<资产文件名>` 这种写法的原文。这是常见写法，凭记忆，未核实 | |
| 经接口下载资产 | `GET /repos/{owner}/{repo}/releases/assets/{asset_id}`，把 `Accept` 设为 `application/octet-stream`；接口可能返回 302 跳转，也可能直接输出内容，两种都要处理 | `/en/rest/releases/assets`：「Alternatively, set the Accept header of the request to application/octet-stream.」「The API will either redirect the client to the location, or stream it directly if possible.」「API clients should handle both a 200 or 302 response.」 |
| 跳转到哪个主机 | 取到的文档没有写跳转目标的主机名 | 未能取到 |
| 单个资产的大小 | 每个文件必须小于 2 GiB | `/en/repositories/releasing-projects-on-github/about-releases`：「Each file included in a release must be under 2 GiB.」 |
| 资产的个数与总量 | 一个 Release 最多 1000 个资产；总量和带宽没有限制 | 同上页：「Up to 1000 release assets may be associated with a single release.」「There is no limit on the total size of a release, nor bandwidth usage.」 |
| 上传资产 | 用「创建 Release」接口返回的 `upload_url`；上传主机是 GitHub 的另一个子域，要求客户端支持 SNI，正文是文件的原始字节 | `/en/rest/releases/assets`：「Use the upload_url returned in the response of the Create a release endpoint to upload a release asset.」「You need to use an HTTP client which supports SNI to make calls to this endpoint.」「GitHub expects the asset data in its raw binary form, rather than JSON.」 |
| 密文的大小上限 | 每个密文 48 KB | `/en/actions/reference/security/secrets`：「Secrets are limited to 48 KB in size.」 |
| 密文的个数上限 | 组织 1,000 个，仓库 100 个，环境 100 个 | 同上页：「You can store up to 1,000 organization secrets, 100 repository secrets, and 100 environment secrets.」 |
| 仓库密文与环境密文 | 环境密文在引用这个环境的作业开始时读取；同一个名字环境密文优先 | 同上页：「environment secrets are read when a job referencing the environment starts」「the environment-level secret takes precedence」 |
| 谁能读到密文 | 对仓库有写权限的人都能读到仓库的全部密文；可以用环境的必需审查人保护环境密文 | `/en/actions/reference/security/secure-use`：「Any user with write access to your repository has read access to all secrets configured in your repository.」「You can use required reviewers to protect environment secrets.」 |
| 日志遮盖 | GitHub 自动遮盖日志里的一些敏感信息（文档列了若干种）；其余的用 `::add-mask::值` 遮盖 | `/en/actions/security-for-github-actions/security-guides/using-secrets-in-github-actions`：「Mask all sensitive information that is not a GitHub secret by using `::add-mask::VALUE`.」 |
| 来自复刻仓库的运行 | 除 `GITHUB_TOKEN` 以外，密文不交给复刻仓库触发的运行 | 同上页：「With the exception of `GITHUB_TOKEN`, secrets are not passed to the runner when a workflow is triggered from a forked repository.」 |
| 私钥文件怎么给 | 官方文档里没有找到「私钥放进密文、运行时解码成文件、用完删除」这种做法的说明。文档给的变通办法是用 gpg 把大文件加密后存进仓库，口令存为密文。解码成文件是常见做法，凭记忆，未核实 | 同上页：「To use secrets that are larger than 48 KB, you can use a workaround to store secrets in your repository」 |
| 产物证明（可选） | GitHub 用 Sigstore 给产物生成带签名的来源说明，使用方用 `gh attestation verify` 核对。文档写明它不是「产物安全」的保证 | `/en/actions/concepts/security/artifact-attestations`：「Artifact attestations enable you to create unfalsifiable provenance and integrity guarantees for the software you build.」「To generate artifact attestations, GitHub uses Sigstore」 |
| 定时触发 | 最短间隔 5 分钟，按世界时；整点前后负载高，定时的事件可能被推迟，负载很高时排队的作业可能被丢掉；只在默认分支的最新提交上运行 | `/en/actions/reference/workflows-and-actions/events-that-trigger-workflows`：「The shortest interval you can run scheduled workflows is once every 5 minutes.」「The `schedule` event can be delayed during periods of high loads of GitHub Actions workflow runs.」「High load times include the start of every hour.」「If the load is sufficiently high enough, some queued jobs may be dropped.」「Scheduled workflows run on the latest commit on the default branch.」；`/en/actions/reference/workflows-and-actions/workflow-syntax`：「By default, scheduled workflows run in UTC.」。文档没有给出延迟多久的数字 |
| 手动触发 `workflow_dispatch` | 工作流文件必须在默认分支上；输入最多 25 项，总长 65,535 个字符 | 同上页：「This event will only trigger a workflow run if the workflow file exists on the default branch.」；`/en/actions/reference/workflows-and-actions/workflow-syntax`：「The maximum number of top-level properties for `inputs` is 25 .」「The maximum payload for `inputs` is 65,535 characters.」 |
| 前一个工作流完成后触发 `workflow_run` | 可以限定前一个工作流的名字和分支；最多串 3 层。安全文档建议不要把它与不可信的内容一起用 | 同上两页：「You can't use `workflow_run` to chain together more than three levels of workflows.」；`/en/actions/reference/security/secure-use`：「Avoid using the `pull_request_target` and `workflow_run` workflow triggers with untrusted pull requests or code content.」 |
| 外部通知触发 `repository_dispatch` | 经接口触发，必须带 `event_type`，长度不超过 100 个字符 | `/en/actions/reference/workflows-and-actions/events-that-trigger-workflows`：「When you make a request to create a `repository_dispatch` event, you must specify an `event_type` to describe the activity type.」「The `event_type` value is limited to 100 characters.」 |
| 工作流之间调用 `workflow_call` | 一个工作流可以被另一个工作流调用，被调用方收到与调用方相同的事件内容 | 同上页：「`workflow_call` is used to indicate that a workflow can be called by another workflow.」 |
| 同时只跑一个 | `concurrency` 让同一个组里同一时刻只有一个在运行；`cancel-in-progress: true` 时取消组里正在运行的 | `/en/actions/reference/workflows-and-actions/workflow-syntax`：「This means that there can be at most one running job or workflow in a concurrency group at any time.」「To also cancel any currently running job or workflow in the same concurrency group, specify `cancel-in-progress: true`.」 |
| 单个作业的时限 | 每个作业最多运行 6 小时，到了就被终止并记为失败；一次运行最多 35 天 | `/en/actions/reference/limits`：「Each job in a workflow can run for up to 6 hours of execution time. If a job reaches this limit, the job is terminated and fails.」 |
| 同时运行的作业数 | 标准运行环境：Free 20、Pro 40、Team 60、Enterprise 500 | 同上页（表格） |
| 工作流产物的保留期 | 默认 90 天，到期自动删除；公开仓库可改为 1 到 90 天，私有仓库可改为 1 到 400 天，上限受组织或企业的设置限制 | `/en/organizations/managing-organization-settings/configuring-the-retention-period-for-github-actions-artifacts-and-logs-in-your-organization`：「By default, checks, workflow runs, commit statuses, and the artifacts and log files generated by workflows are retained for 90 days before they are automatically deleted.」「For public repositories: you can change this retention period to anywhere between 1 day or 90 days.」「For private repositories: you can change this retention period to anywhere between 1 day or 400 days.」 |
| Release 资产的保留期 | 上面的保留期写的是工作流产物和日志。取到的页面没有直接写 Release 资产不受这个保留期约束 | 未能取到（直接表述） |
| 运行环境的规格 | `ubuntu-latest`：文档把它链到 24.04 的说明页，据此现在对应 Ubuntu 24.04；公开仓库里 4 核、16 GB 内存、14 GB 磁盘，私有仓库里 2 核、8 GB；可以用不带口令的 `sudo`；每个作业是一台新的虚拟机（单核的机型除外） | `/en/actions/reference/runners/github-hosted-runners`：「The Linux and macOS virtual machines both run using passwordless `sudo`.」「each GitHub-hosted runner is a new virtual machine (VM) hosted by GitHub.」 |
| 费用 | 公开仓库用标准的 GitHub 运行环境不收费；私有仓库按月包含一定的额度（Free 12 美元、Pro 18 美元、Team 18 美元、Enterprise Cloud 300 美元），标准 Linux 运行环境每分钟 0.006 美元 | `/en/billing/managing-billing-for-your-products/managing-billing-for-github-actions/about-billing-for-github-actions`：「The use of standard GitHub-hosted runners is free:」，其下第一项是「In public repositories」 |
| 产物存储额度 | Free 500 MB、Pro 1 GB、Team 2 GB、Enterprise Cloud 50 GB；超出部分每 GB 每月 0.25 美元 | 同上页与 `/en/actions/reference/limits` |

## 4 没有核实到的事与建议的实测办法

没有核实到的事：

1. CNB、GitCode、AtomGit、npm 有没有地域限制或海外访问的特殊处理。各家的官方文档里都没有找到表述，不能据此认为没有限制。
2. 从 GitHub 的运行环境到这些主机的实际连通情况、速度和被限流的情况。本机探测只说明本机能连。2026-12-23 已从运行环境不带凭据地实测一次（第 5 节）：不带凭据的来源都连得上。带令牌的制品仓接口（S1）此后在流水线的采集里多次成功（2026-12-24 起；2026-12-25 北京时间 00:29 的一次记在第 5.4 节）；Conan 仓的搜索接口（S3）匿名可用，第一次探测里已经测过（第 5.1 节）。逐个来源的状态码、用时和限流应答头量过两次，一次在白天（2026-12-23，第 5.1 节），一次在夜里（2026-12-28，第 5.5 节）：两次的状态相同，单项用时最大相差 0.47 秒，没有量出白天与夜里的差别。每个来源在每个时刻只请求了一次。
3. npm 现行的匿名限额数字。取到的只有 2017 年和 2019 年的博客。
4. GitCode 推送令牌的权限范围、有效期，以及 git 克隆和推送是否按接口的限额计数。
5. GitHub 原始文件主机（`raw.githubusercontent.com`）有没有文档以外的限额。
6. `ohpcd` 这个 conan remote 的实际地址。它在服务器的 conan 配置里，本次没有看。
7. 带标签的 Release 下载地址、资产下载跳转到哪个主机、作业默认超时（常见说法是 360 分钟）。这三项凭记忆，未核实。
8. 仓库是公开还是私有。这决定运行时间是否收费、产物保留期的上限，以及匿名访问的可行性。

最大的风险：

- CNB 的访问令牌有到期时间，过期以后连公开制品的拉取也会被拒绝。令牌放进 Actions 的密文以后要有人按期更换，流水线里要能认出 401 并明确报告。
- GitHub 运行环境的出口地址是动态的、多人共用的。按来源地址计数或按地域拦截的服务，表现可能与本机不同。
- 在 GitHub 的运行环境里，连平台数据库的几件事（`compare`、`seed-adapted`、`serve`、`platform.write`）都用不了；网关读的指纹文件也无法从运行环境直接写到服务器。这两处要在设计里改为经 Release 交付。
- 签名私钥要放进 Actions 密文。对仓库有写权限的人都能读到仓库级密文，私钥应放在带必需审查人的环境密文里。
- 安装 conan、取 Go 模块这些隐含来源没有经过核实，第一次运行时可能在这里失败。

建议的实测办法（设计经审过、向用户提出以后再做；现在不做）：

1. 第一个工作流只做探测，不采集、不推送：对 S1、S2、S4 到 S12 各发一次不带凭据的请求（S1 带令牌发一次），记录状态码、用时，以及 `x-ratelimit-*`、`retry-after` 这类应答头。S1 到 S3 用不带真实令牌的一次运行先看 401 的表现，再决定令牌怎么给。
2. 同一个探测工作流在一天里的两个时间各跑一次，比较用时和状态码有没有差别。
3. 探测通过以后，用 `--no-push` 和不写平台库的设置跑一次完整的采集，看各件事的实际请求次数和总用时，再核对 6 小时的作业时限。
4. 实测时顺便记录运行环境自己看到的出口地址属于哪一家云，只作参考，不写进白名单。

## 5 实测：从 GitHub 的运行环境各请求一次（2026-12-23 白天，2026-12-28 夜里）

做法：组件仓库里的探测用工作流（`.github/workflows/probe-sources.yml`，脚本 `.github/probe/probe_sources.py`，组件仓库提交 `f27e6447`）手动运行一次。运行编号 51306466984，北京时间 18:12 开始，作业用时 36 秒（脚本 30 秒）。运行环境是 `ubuntu-24.04`（镜像 20261129.29.1），在 Azure 的 `westus2`；自带的 Go 是 1.26.11，Python 是 3.12。第 5.1 到 5.3 节记的是这一次；夜里的一次（2026-12-28）记在第 5.5 节。

每个来源只发一次请求，不重试，不带凭据；git 用 `git ls-remote --heads`。限流的应答头原样照录，各家的口径没有核对；请求的对端地址记在作业日志里，这里不抄。上面的建议 1 做了不带凭据的部分，建议 4 做了。建议 1 带令牌的部分与建议 3（完整采集一次）没有用探测工作流做：令牌放进组件仓库的机密（2026-12-24）以后，流水线的完整采集多次成功，各件事的用时记在《制品采集-流水线运行与发布 设计》第 11.3 节，夜里的一次（2026-12-25）记在第 5.4 节；各件事的实际请求次数没有量。建议 2（夜里再跑一次探测）已在 2026-12-28 做了，记在第 5.5 节。

### 5.1 来源表里的 14 项

| 编号 | 请求的是 | 状态 | 用时（秒） | 字节数 | 限流的应答头 |
|---|---|---|---|---|---|
| S1 | 制品仓的接口，匿名（预期 401） | 401 | 0.89 | 83 | 没有 |
| S2 | 制品仓的文件列表页（`pyyaml`） | 200 | 0.89 | 4,263 | `x-ratelimit-limit=200 x-ratelimit-remaining=999 x-ratelimit-reset=4.999995ms` |
| S3 | Conan 仓的搜索接口，匿名 | 200 | 4.07 | 206,715 | `x-ratelimit-limit=100 x-ratelimit-remaining=499 x-ratelimit-reset=9.99999ms` |
| S4 | npm 的搜索接口（第一页） | 200 | 0.19 | 414,036 | 没有 |
| S5 | npm 的下载量接口（`@ohos-ports/mwp-core`） | 200 | 0.21 | 91 | 没有 |
| S6 | GitHub 的目录接口，匿名 | 200 | 0.13 | 49,227 | `x-ratelimit-limit=60 x-ratelimit-remaining=43 x-ratelimit-reset=1798023513 x-ratelimit-resource=core x-ratelimit-used=17` |
| S7 | GitHub 的原始文件（目录里第一个文件 `0-9.jsonl`） | 200 | 0.16 | 7,121 | 没有 |
| S8 | 上游适配清单（GitHub Pages） | 200 | 0.25 | 3,517,219 | 没有 |
| S9 | 上游适配清单的分类文件（`ai-ml.json`） | 200 | 0.24 | 573,281 | 没有 |
| S10 | 配方仓库的远端分支（GitCode） | 列出 5 个分支 | 1.39 | — | — |
| S11 | 官方配方清单 | 200 | 4.24 | 12,181,168 | 没有 |
| S12 | distro 仓库的远端分支（GitCode） | 列出 3 个分支（`data`、`docs/discovery-response-cap-8kb`、`main`） | 1.42 | — | — |
| S13 | `raw.atomgit.com`（样本地址，预期 404） | 404 | 1.13 | 98 | 没有 |
| A1 | distro 仓库的远端分支（AtomGit） | 列出 3 个分支（与 S12 相同） | 1.58 | — | — |

S1 是在来源表之外加的一次：设计稿第 11.1 节把制品仓的接口归在第二步，这里只匿名请求一次，看它从运行环境连不连得上。S5 与 S7 的地址不是固定的：S5 用 S4 结果里第一个包的名字，S7 用 S6 结果里第一个文件的地址。

### 5.2 两件隐含的来源

| 步骤 | 结果 | 用时（秒） | 说明 |
|---|---|---|---|
| 从 PyPI 取 conan 2.30.0 和它依赖的包（`pip download`） | 成功 | 2.2 | 取到 15 个文件：conan 和它依赖的 14 个包 |
| 核对 conan 的 wheel 的 SHA-256 | 相同 | 0.0 | `conan-2.30.0-py3-none-any.whl`，与 PyPI 接口（`pypi.org/pypi/conan/2.30.0/json`）公布的相同 |
| 安装（`pip install --no-index --find-links`，装进单独的目录） | 成功 | 1.8 | 只从上一步取到的文件里装 |
| `conan --version` | 成功 | 0.4 | `Conan version 2.30.0` |
| 运行环境里的 Go | 成功 | 1.3 | `go1.26.11 linux/amd64` |
| 运行环境里的 `GOPROXY`、`GOSUMDB`、`GOTOOLCHAIN` | 成功 | 0.0 | `https://proxy.golang.org,direct`、`sum.golang.org`、`auto` |
| 取 Go 模块（`go mod download`） | 成功 | 6.5 | 先自动下载了 `go1.27.0`：组件的 go.mod 写的是 `go 1.27`，高于运行环境自带的版本 |
| 模块的个数（`go list -m all`） | 成功 | 0.5 | 41 行 |
| 模块缓存的大小 | 成功 | 0.2 | 683 MB |

这一次装到的依赖的版本（`pip freeze --path`）：certifi 2026.11.20、charset-normalizer 3.5.3、colorama 0.4.6、distro 1.9.0、fasteners 0.20、idna 3.22、Jinja2 3.1.6、MarkupSafe 3.0.4、patch-ng 1.19.1、python-dateutil 2.9.0.post0、PyYAML 6.0.5、requests 2.34.2、six 1.17.0、urllib3 2.8.1。

### 5.3 这一次说明了什么，没有说明什么

说明了：

- 不带凭据的来源（S2 到 S13）从运行环境都连得上，单个请求 0.13 到 4.24 秒。官方配方清单 12 MB 用了 4.24 秒，上游适配清单 3.5 MB 用了 0.25 秒。
- 制品仓的接口匿名返回 401：从运行环境连得上。带上令牌以后：令牌放进组件仓库的机密（2026-12-24）以后，流水线的 `registry` 这件事多次成功（第 5.4 节是其中一次）；设计稿第 11.1 节第二步要的逐个来源的状态码、用时与限流应答头还没有量。
- `api.github.com` 的匿名限额按出口地址计。这一次的应答头是限额 60、已用 17：同一个出口地址上别人的请求也在这个数里。组件每轮对它发 1 个请求（取一次目录列表），其余文件从 `raw.githubusercontent.com` 取。
- Conan 2.30.0 能从 PyPI 取到并装上，conan 自己的 wheel 与 PyPI 公布的摘要相同。Conan 官方的发布页上，`2.30.0-SHA-256.txt` 只列了安装包，没有 PyPI 的 wheel，所以 wheel 的摘要只能以 PyPI 接口公布的为准。依赖的 14 个包没有固定摘要，两次取到的版本可能不同（上表记下了这一次的版本）。
- Go 模块取得到（41 个，缓存 683 MB）。运行环境自带的 Go 低于 go.mod 写的版本，取模块时自动下载了 `go1.27.0`；开发机上用的是 1.27.4。

没有说明：

- 这一次是白天的一次。夜里的一次（2026-12-28，第 5.5 节）状态与这一次相同，单项用时最大相差 0.47 秒，没有量出白天与夜里的差别；每个来源在每个时刻只请求了一次，只能说明这两个时刻。
- 带令牌的制品仓接口没有用探测工作流量过（流水线的采集里成功，第 5.4 节）；git 推送没有测。Conan 仓这一处（S3）流水线里不登录，匿名可用，第一次探测里已经测过（第 5.1 节）。
- 每个来源只请求了一次；完整采集时每个来源的请求次数与用时没有量（各件事整件的用时有数：第 5.4 节）。
- 限流应答头的口径：S2、S3 的 `x-ratelimit-limit` 与 `x-ratelimit-remaining` 不是同一个数量级（200 与 999、100 与 499），各自按什么时间窗计没有核实。

### 5.4 夜里的一次采集（2026-12-25 00:29 到 00:45，北京时间）

这一节记的不是探测工作流，而是流水线的一次完整采集，用来看夜里各来源从运行环境取不取得到数据。手动触发，运行编号 51625000427，组件仓库提交 `9348a1c`，带令牌：制品仓的令牌在组件仓库的机密里，GitHub 的令牌由运行环境自动提供。北京时间 00:29:10 开始，00:45:01 结束，四件事都成功。各件事的开始时刻、用时与结果读自这一次运行存下的状态（Release `catalog-20261224-1643` 的状态附件）。

| 事情 | 用到的来源 | 开始（北京时间） | 用时 | 结果 |
|---|---|---|---|---|
| `registry` | S1（带令牌）、S2（不带凭据） | 00:30:01 | 603 秒（10 分 3 秒） | 成功：列出 Conan 仓 9,799 个包、PyPI 仓 7,384 个包 |
| `conan` | S3（匿名，不登录） | 00:40:04 | 5 秒 | 成功：取到 11,287 条 |
| `support` | S4 到 S9 | 00:40:09 | 212 秒（3 分 32 秒） | 成功：npm 搜索取到 4,881 个适配包；无需适配清单 79,443 条；上游适配清单 59,761 行；4,918 个适配包里 2,317 个取到下载量 |
| `brew` | S10、S11 | 00:43:41 | 11 秒 | 成功：克隆了配方仓库；官方配方清单的条数已写入（4,678 个） |

两件隐含的来源也成功：这一次运行装了 conan、取了 Go 模块并编译了程序（第 5.2 节）。

说明了：

- 在这个时刻，带令牌的 S1、不带凭据的 S2 到 S11，以及两件隐含的来源，都从运行环境取到了数据。
- 带令牌的制品仓接口（S1）在采集里可用：令牌放进组件仓库的机密是 2026-12-24，此后带令牌的运行多次成功，这是其中一次。Conan 仓的搜索接口（S3）匿名可用：流水线登记 remote 时不登录。

没有说明：

- 它是采集，不是探测：没有逐个来源的状态码、用时和限流应答头。表里的用时是整件事的用时，其中包含处理数据的时间，不是网络用时。
- 只有一个夜晚、一个时刻（北京时间 00:29 到 00:45）。白天与夜里有没有差别，这一次采集本身不说明；夜里的探测记在第 5.5 节。
- S12（推送，流水线现在不做）与 S13（程序自己不访问）这一次没有用到。

### 5.5 夜里的探测（2026-12-28 00:07，北京时间）与白天的对照

做法与第 5.1、5.2 节相同：同一个探测用的工作流与脚本（两次运行之间这两个文件没有改动），手动运行一次。运行编号 52135029045，组件仓库提交 `ad3285d`，北京时间 00:07:00 开始，作业用时 34 秒（脚本 28 秒）。运行环境与白天那一次相同：`ubuntu-24.04`（镜像 20261129.29.1），在 Azure 的 `westus2`。结果读自这一次运行的步骤摘要与完整日志，两处一致。每个来源只请求了一次，不带凭据。

| 编号 | 请求的是 | 状态 | 用时（秒） | 字节数 | 限流的应答头 |
|---|---|---|---|---|---|
| S1 | 制品仓的接口，匿名（预期 401） | 401 | 0.69 | 83 | 没有 |
| S2 | 制品仓的文件列表页（`pyyaml`） | 200 | 0.83 | 4,263 | `x-ratelimit-limit=200 x-ratelimit-remaining=999 x-ratelimit-reset=4.999995ms` |
| S3 | Conan 仓的搜索接口，匿名 | 200 | 3.85 | 206,715 | `x-ratelimit-limit=100 x-ratelimit-remaining=499 x-ratelimit-reset=9.99999ms` |
| S4 | npm 的搜索接口（第一页） | 200 | 0.17 | 413,853 | 没有 |
| S5 | npm 的下载量接口（`@ohos-ports/mwp-core`） | 200 | 0.31 | 91 | 没有 |
| S6 | GitHub 的目录接口，匿名 | 200 | 0.17 | 49,227 | `x-ratelimit-limit=60 x-ratelimit-remaining=59 x-ratelimit-reset=1798391235 x-ratelimit-resource=core x-ratelimit-used=1` |
| S7 | GitHub 的原始文件（目录里第一个文件 `0-9.jsonl`） | 200 | 0.16 | 7,121 | 没有 |
| S8 | 上游适配清单（GitHub Pages） | 200 | 0.25 | 3,517,219 | 没有 |
| S9 | 上游适配清单的分类文件（`ai-ml.json`） | 200 | 0.71 | 573,281 | 没有 |
| S10 | 配方仓库的远端分支（GitCode） | 列出 5 个分支 | 1.37 | — | — |
| S11 | 官方配方清单 | 200 | 4.36 | 12,183,638 | 没有 |
| S12 | distro 仓库的远端分支（GitCode） | 列出 3 个分支（与白天那一次相同） | 1.12 | — | — |
| S13 | `raw.atomgit.com`（样本地址，预期 404） | 404 | 0.93 | 98 | 没有 |
| A1 | distro 仓库的远端分支（AtomGit） | 列出 3 个分支（与 S12 相同） | 1.29 | — | — |

两件隐含的来源：

| 步骤 | 结果 | 用时（秒） | 说明 |
|---|---|---|---|
| 从 PyPI 取 conan 2.30.0 和它依赖的包（`pip download`） | 成功 | 3.3 | 取到 15 个文件 |
| 核对 conan 的 wheel 的 SHA-256 | 相同 | 0.0 | `conan-2.30.0-py3-none-any.whl` |
| 安装（`pip install --no-index --find-links`，装进单独的目录） | 成功 | 1.5 | 只从上一步取到的文件里装 |
| `conan --version` | 成功 | 0.3 | `Conan version 2.30.0` |
| 运行环境里的 Go | 成功 | 0.6 | `go1.26.11 linux/amd64` |
| 运行环境里的 `GOPROXY`、`GOSUMDB`、`GOTOOLCHAIN` | 成功 | 0.0 | 与白天那一次相同 |
| 取 Go 模块（`go mod download`） | 成功 | 5.2 | 先自动下载了 `go1.27.4`（白天那一次是 `go1.27.0`） |
| 模块的个数（`go list -m all`） | 成功 | 0.1 | 44 行 |
| 模块缓存的大小 | 成功 | 0.1 | 685 MB |

这一次装到的依赖的版本与白天那一次相同（`pip freeze --path`，14 个包）。

与白天那一次（2026-12-23 18:12，第 5.1、5.2 节）对照：

- 状态：14 项都相同。12 项得到 200 或列出分支（列出的分支个数相同），S1 都是 401，S13 都是 404。两件隐含的来源两次都成功。
- 用时：单项最大相差 0.47 秒（S9，0.24 秒对 0.71 秒），其余都在 0.3 秒以内。两个最大的应答（S3 约 207 KB、S11 约 12 MB）是 4.07 秒对 3.85 秒、4.24 秒对 4.36 秒。夜里快一些的 8 项，白天快一些的 4 项，相同的 2 项，相差的方向不一致。
- 字节数：S2、S3、S5 到 S9、S13 相同；S4（414,036 对 413,853）与 S11（12,181,168 对 12,183,638）不同，两次取到的内容不一样，差在哪里没有核对。
- 限流的应答头：S2、S3 两次相同。S6 的限额两次都是 60；「已用」白天是 17、夜里是 1。这个数按出口地址计（第 5.3 节），是这个出口地址在当前限额窗口里已经用掉的次数，随出口地址和别人当时的请求变化，不是来源一方的限流表现。
- Go 模块：模块的个数（41 对 44）与自动下载的 Go 版本（`go1.27.0` 对 `go1.27.4`）不同，是因为两次运行的组件仓库提交不同，go.mod 在这期间改过，与白天夜里无关。

在这两个时刻，不带凭据的来源在夜里也都连得上，状态与白天相同，单项用时有起伏但最大只相差 0.47 秒：没有看到白天与夜里的差别。每个来源在每个时刻只请求了一次，单次请求的用时本来就有起伏，这个对照只能说明这两个时刻没有量出差别，不能说明别的夜晚或别的时刻也一样。带令牌的制品仓接口（S1）两次都没有用探测量，情况与第 5.3 节说的相同。
