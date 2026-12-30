# ohpcd-artifacts

[English](README.en.md) | 简体中文

[![检查](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/actions/workflows/ci.yml/badge.svg)](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/actions/workflows/ci.yml) [![许可：MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

制品采集组件的仓库：采集「语言运行时制品与三方库」的信息（包、版本、文件、支持列表），存进组件自己的库，生成数据包，发布在本仓库的 Release 上。编译好的程序也发布在本仓库的 Release 上（标签以 `v` 开头），可以直接下载到设备上运行，见「下载现成的程序」。组件也可以在本机单独运行：采集、生成发布集、核对发布集与数据包。

代码仓库在两个平台上，内容相同：[GitHub](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts)（主仓库，问题与合并请求请提在这里）与 [AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts)（从 GitHub 同步过去的同一份代码）。英文文档见 [README.en.md](README.en.md) 与 [`docs/en/`](docs/en/)。

怎样提交改动见 [CONTRIBUTING.md](CONTRIBUTING.md)，报告安全问题见 [SECURITY.md](SECURITY.md)，使用上的问题见 [SUPPORT.md](SUPPORT.md)；在仓库里工作的编程助手要看 [AGENTS.md](AGENTS.md)；参与时要遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。这几份文件都是中英文写在同一个文件里。

## 架构图

一张图说明数据从哪里来（外部来源与制品仓库）、组件怎样采集、流水线怎样发布、数据供给谁，以及每张表的数据关系：

![制品采集的架构与数据关系](docs/images/architecture.zh-CN.png)

[矢量图（SVG，可以任意放大）](docs/images/architecture.zh-CN.svg) · [English version](docs/images/architecture.en.png) · [图的生成脚本](tools/diagram/README.md)

仓库里有两个程序：

| 程序 | 做什么 |
|---|---|
| `ohpcd-artifacts` | 采集制品仓、支持列表、npm 清单、Conan、brew 配方；导出发布集；并行运行期间与旧采集比对；在本机的控制套接字上接收平台的调用；生成流水线发布的数据包 |
| `contractcheck` | 按《制品数据发布格式 约定》核对发布集与流水线发布的数据包。发布集指 distro 仓库 `data` 分支 `catalog/` 下的 6 个文件，加上网关对外提供的发现文档（`discovery.json`）；数据包指平台各表的附件、`release.json` 与 `SHA256SUMS` |

## 组成

| 路径 | 内容 |
|---|---|
| `cmd/ohpcd-artifacts` | 采集组件的命令行程序 |
| `cmd/contractcheck` | 核对发布集的命令行程序 |
| `internal/config` | 设置文件与环境变量里的凭据 |
| `internal/jobs` | 每件事：`registry`、`support`、`conan`、`brew`，一次做完这四件事的 `collect`；`export`、`compare`、`seed-adapted`、`python-load`、`python-reload`、`package`、`serve`；运行记录、文件锁、状态文件 |
| `internal/pyload` | `python-load`、`python-reload`：从组件自己的库生成把 Python 两张表装进平台数据库用的文件（装载、核对、撤回三个脚本，清单） |
| `internal/release` | `package`：从组件自己的库生成流水线发布的数据包（《制品数据发布格式 约定》第 3.6、3.7 节）——平台各表的 13 个附件、说明文件 `release.json`、校验文件 `SHA256SUMS`，可以另带状态附件 `state.tar.gz`（流水线下一次运行取回状态用）；`contractcheck check-release` 核对这样的数据包，`check-state` 核对从 Release 下载下来的说明文件、校验文件与状态附件三个文件。发布数据包时用到的三个判断也在这里：这一期要不要建 Release、发布了以后删哪些旧的 Release、从 Release 下载下来的文件怎样放回数据包的目录（`contractcheck release-decide`、`release-select`、`release-restore`） |
| `internal/state` | `state save`、`state restore`、`state info`：把数据目录最上一层的文件存成一个包（包里第一个文件是它的说明 `state.json`），逐个核对包里的文件与说明以后放回数据目录 |
| `internal/buildinfo` | 组件自己的版本与提交号（编译时写进程序），以及运行中的程序的 SHA-256；`package` 把它们写进说明文件 |
| `internal/store` | 组件自己的库（SQLite，表结构在 `schema_1.sql`、`schema_2.sql`、`schema_3.sql`，按文件名里的序号依次执行，库里记着执行到第几版） |
| `internal/cnb`、`internal/pipindex`、`internal/wheel` | 制品仓接口的客户端；pip 索引文件列表页的读取；wheel 文件名的解析 |
| `internal/platform` | 平台 9 张表的列定义，逐行比较两边的内容，连接平台的库（只读） |
| `internal/catalog`、`internal/jsonorder` | 生成发布集里的清单；保持键顺序的 JSON 读写 |
| `internal/fetch` | 带重试的 HTTP GET |
| `internal/schema`、`internal/schemas`、`internal/contract`、`internal/readers` | 约定核对用到的那一部分：JSON Schema 子集的解释器、三份模式文件的副本、格式与兼容性核对、各读方解析规则的 Go 转写 |
| `testdata/published`、`testdata/samples` | 固定下来的两批发布文件与样例（见「测试」一节） |
| `tools/mksamples` | 从固定下来的那一批生成样例的程序 |
| `tools/conan_requirements.py` | 按「包名==版本」的清单，从 PyPI 的接口取出每个版本全部 wheel 的 SHA-256，写出带摘要的 pip 清单（`.github/publish/requirements-conan.txt` 就是它生成的）。更新 Conan 的版本时改参数重新生成 |
| `.github/workflows/probe-sources.yml`、`.github/probe/probe_sources.py` | 探测用的工作流，只用手动触发：从 GitHub 的运行环境对采集的各个来源各发一次只读请求（不重试、不带凭据），另装固定版本的 Conan 2、取 Go 模块各一次。不采集、不推送、不发布、不读取任何机密；仓库的默认权限是只读。每个来源的状态码、用时、限流的应答头写在这一步的摘要和日志里 |
| `.github/workflows/publish.yml`、`.github/publish/release.sh`、`.github/publish/state.sh`、`.github/publish/env.sh`、`.github/publish/collect.sh`、`.github/publish/requirements-conan.txt` | 发布数据包用的工作流（见「发布数据包的工作流」一节），手动触发或定时触发（世界时 4 点起每 3 小时一次）：恢复状态、准备环境、采集、存状态、生成数据包、发布 |
| `.github/workflows/release.yml`、`.github/release/build.sh`、`.github/release/publish.sh` | 发布程序用的工作流（见「下载现成的程序」一节）：推送 `v` 开头的标签时，把组件编译成四个平台的程序包与校验文件（`build.sh`），为这个标签建一个草稿 Release 并上传（`publish.sh`），核对以后由人发布；手动触发时只编译，不建 Release |
| `.github/workflows/ci.yml` | 门禁用的工作流：每次推送到 `main` 与每个合并请求上运行整套门禁——格式、静态检查、带竞态检测的测试、连数据库的测试、模块文件检查、脚本与工作流检查、凭据扫描、文档检查（见「测试」一节）；全部通过，合并请求才能合并 |
| `.github/dependabot.yml` | 依赖的自动更新：Go 模块与工作流里用到的动作，每周检查一次，有新版本时开合并请求 |

## 快速开始

编译两个程序，再用核对程序核对仓库里带着的一批发布文件。这一段不需要凭据，也不联网：

```sh
go build -o ohpcd-artifacts ./cmd/ohpcd-artifacts
go build -o contractcheck ./cmd/contractcheck

# 每个文件的格式，以及指纹与文件是否一致
./contractcheck check-set --dir testdata/published/data-b6cfe75

# 这一批文件与基线逐字节相同
./contractcheck check-baseline --dir testdata/published/data-b6cfe75 --baseline testdata/published/data-b6cfe75/baseline.json
```

两条命令的最后一行都是「结论：通过」，退出码是 0。采集各个来源、生成数据包并发布由工作流完成（见「发布数据包的工作流」）；在本机手动运行各个子命令的做法见「用法」与「设置与凭据」。

## 下载现成的程序

不想编译时，可以直接下载编译好的 `ohpcd-artifacts`。程序包发布在本仓库 GitHub 的 Release 上，每个版本一个（标签以 `v` 开头，如 `v0.1.0`）：<https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/releases>。

每个版本有四个程序包（Linux 与 macOS 各两种架构）和一个校验文件 `SHA256SUMS`。每个程序包是一个压缩包，里面有程序 `ohpcd-artifacts`、`LICENSE` 与 `NOTICE`：

| 文件 | 用在哪里 |
|---|---|
| `ohpcd-artifacts-<版本>-linux-amd64.tar.gz` | Linux，x86-64 |
| `ohpcd-artifacts-<版本>-linux-arm64.tar.gz` | Linux，ARM64 |
| `ohpcd-artifacts-<版本>-darwin-amd64.tar.gz` | macOS，Intel 芯片 |
| `ohpcd-artifacts-<版本>-darwin-arm64.tar.gz` | macOS，Apple Silicon |

程序不依赖系统上的其他库。下载以后先核对，再解开放进 `PATH`（下面的 `<版本>` 换成实际的版本）：

```sh
sha256sum -c SHA256SUMS
tar -xzf ohpcd-artifacts-<版本>-linux-amd64.tar.gz
sudo install -m 755 ohpcd-artifacts-<版本>-linux-amd64/ohpcd-artifacts /usr/local/bin/ohpcd-artifacts
ohpcd-artifacts version
```

`version` 打印程序的版本与提交号，版本与下载的相同就是对的。

### 在设备上运行

1. **设置文件**（可以没有）。没有设置文件时全部取默认值（见「设置与凭据」）。默认的路径是给生产机定的，在别的设备上运行时写一个设置文件，至少改 brew 的两个路径：

   ```yaml
   brew:
     repo_dir: /var/lib/ohpcd-artifacts/brew
     out_path: /var/lib/ohpcd-artifacts/brew-manifest.json
   ```

2. **制品仓的令牌**。同步制品仓要登录：令牌放在环境变量 `CNB_REGISTRY_TOKEN` 里（用户名默认是 `cnb`；令牌由运行程序的人放进自己的环境，不写进设置文件，也不写进命令）。没有令牌时 `registry` 这件事以 4 结束，其余三件照常运行。

3. **四件事各需要什么**。`conan` 要设备上有 conan 命令（Conan 2），并设置环境变量 `CONAN_HOME`（制品仓的 remote 登记在它指到的配置目录里，名字与设置里的 `conan.remote` 相同，默认是 `ohpcd`）；需要登录制品仓时用 conan 自己的命令登录，组件不读 conan 的登录信息。`brew` 要有 `git` 与 `python3`；`registry` 与 `support` 只要能联网。

4. **运行**。一条命令依次做完四件事：

   ```sh
   ohpcd-artifacts collect --config <设置文件> --data-dir <数据目录> --run-dir <运行时目录>
   ```

   某一件事没有成功不影响后面的几件事。标准输出是一份 JSON，每一件事一项：成功没有、用时、没有成功的原因与退出码。有事情没有成功时退出码不是 0。每天运行一次时把它写进 cron；运行得比每天一次勤时加 `--due`，只运行今天（世界时）还没有成功运行的几件事。

5. **取结果**。采集的数据在数据目录里组件自己的库中。要得到与流水线发布的格式相同的数据包（平台各表的附件、`release.json`、`SHA256SUMS`），运行：

   ```sh
   ohpcd-artifacts package --out-dir <输出目录> --repository <组织/仓库> --config <设置文件> --data-dir <数据目录> --run-dir <运行时目录>
   ```

   `--repository` 记的是数据包的归属；自己留用时写任意一个「组织/仓库」形式的名字。

### 发布新版本的做法

维护者在版本号定下以后推送一个 `v` 开头的标签（如 `v0.1.0`）。工作流「发布程序」（`.github/workflows/release.yml`）把组件编译成上面四个程序包与校验文件（`build.sh`），为这个标签建一个草稿 Release 并上传（`publish.sh`）；下载回来核对、试运行以后再发布这个 Release。手动触发这个工作流只编译、不建 Release，用来先验证编译过程。数据包的 Release 以 `catalog-` 开头，由另一个工作流管理，两者互不影响。

## 用法

在仓库根目录编译（Go 1.27 及以上；`go.mod` 的 `toolchain` 一行写着编程序用的版本，运行机器上自带的 Go 比它旧时，`go` 命令自己取那一个版本来用）：

```sh
go build -o ohpcd-artifacts ./cmd/ohpcd-artifacts
go build -o contractcheck ./cmd/contractcheck
```

### 子命令

| 子命令 | 做什么 | 写什么 |
|---|---|---|
| `registry` | 同步制品仓的各个仓库，并取 pypi 包的文件列表页。`--only` 取其中几项；`--skip-files` 不取文件列表页；`--refetch-files` 全部重新取 | 只写组件自己的库 |
| `support` | 上游支持列表、npm 清单、每日快照、热门制品统计。`--only python` 或 `--only npm` 只做其中一个源 | 只写组件自己的库 |
| `conan` | 在本机调用 conan 命令行列出 Conan 制品仓里的包 | 只写组件自己的库 |
| `brew` | 更新 brew 配方仓库的检出，运行仓库里的脚本生成配方清单，写入官方配方清单的条数 | 配方仓库的检出、配方清单文件（设置里不推送时写在数据目录里）；库里只记运行记录 |
| `collect` | 一条命令依次做完 `registry`、`conan`、`support`、`brew` 四件事（给在本机单独运行组件的设备用，见「下载现成的程序」）。某一件事没有成功不影响后面的几件事。`--due` 只运行今天（世界时）还没有成功运行的几件事，判断的办法与流水线的定时运行相同 | 与单独运行这四件事时相同 |
| `version` | 打印这个程序的版本与提交号（编译时写进程序）。不读设置文件 | 不写任何东西 |
| `export` | 生成发布集：数据有变化的文件才换；`--no-push` 只生成、比较，不推送 | 组件自己的检出发往 `data` 分支（设置里允许推送时）、指纹文件（只生成、不推送时写在数据目录里） |
| `compare` | 把组件将要写进平台表的内容与旧采集写进平台表的内容逐表比较 | 不写任何库；只读平台的表 |
| `seed-adapted` | 切换的时候运行一次：把平台的表 `npm_packages` 里现有的适配包行（`@ohos-ports/` 下、类型是 `adapted`）抄进组件自己的库，只抄组件的库里没有的行 | 组件自己的库；只读平台的表 |
| `python-load` | 从自己的库生成把 Python 两张表装进一个平台数据库用的文件：装载、核对、撤回三个脚本，清单，wheel 文件的清单（见「每件事的细节」）。`--out-dir <目录>` 是输出目录，里面已经有这些文件时不覆盖 | 输出目录里的 5 个文件；不连数据库，不记运行 |
| `python-reload` | 平台的表里已经有数据时用：生成同名的 5 个文件，内容不同——装载脚本只插入平台里没有的行，并把已有的 wheel 文件行的 `uploaded_at`、`size` 与 `sha256` 改成这次数据里的值（见「每件事的细节」）。`--out-dir <目录>` 同上 | 输出目录里的 5 个文件；不连数据库，不记运行 |
| `package` | 从自己的库生成流水线发布的数据包：平台各表的 13 个附件、说明文件 `release.json`、校验文件 `SHA256SUMS`（见「每件事的细节」）。`--out-dir <目录>` 是输出目录，还不存在或者是空目录；`--repository <组织/仓库>` 是发布数据包的仓库；`--tag <标签>` 不给时是 `catalog-<世界时的日期与时分>`；`--registry-report <文件>` 是这一次运行里 `registry` 的输出；`--cold-start` 表示这一次运行是冷启动；`--state <文件>` 带上状态附件（`state save` 写出的包，先核对它没有损坏），说明文件里多一项 `state` | 输出目录里的 15 个文件（带状态附件时 16 个）；只读组件自己的库，不连数据库，不加锁、不记运行 |
| `state` | 存下与取回组件的状态，给流水线用（`.github/publish/state.sh` 调用）。`state save --out <文件> [--tag <标签>] [--run-id <运行编号>]` 把数据目录最上一层的文件（库、brew 配方清单、指纹等；不含目录与符号链接）存成一个包，包里第一个文件是它的说明 `state.json`（表结构的版本号、存下的时间、标签、运行编号、组件的提交号，与每个文件的名字、字节数、SHA-256）；`state restore --in <文件> [--expect-tag <标签>]` 逐个核对包里的文件与说明以后把它放回数据目录（数据目录里已经有东西、标签与 `--expect-tag` 不同时拒绝；包里的表结构版本号比程序新时按冷启动处理，不报错）；`state info --in <文件>` 读包里的说明；`state schema-version` 打印程序的表结构版本号。`save` 发现这一次运行拿到的凭据的值出现在要存的文件里时不存、报错并写出那个文件的名字（不写出凭据的值）。不读设置文件（`--config` 给了也不读），不连数据库，不加锁、不记运行 | `save` 写出一个文件；`restore` 写数据目录最上一层的文件 |
| `due` | 判断这一次运行要运行哪几件事，给流水线用。`--jobs registry,conan,support,brew` 只运行这几件事，`--all` 全部运行：给出了其中一个就不做判断（手动运行指定了几件、或者没有指定时用）。两个都不给时按天判断：每一件事今天（世界时）还没有成功运行过才运行，留给定时的运行；组件的库里还没有成功的记录时全部运行。`--write <文件>` 把每一件事运行还是不运行写进文件，一行一个 | 只读组件自己的库，不加锁、不记运行。数据目录里还没有库时不建库，按全部运行处理 |

每个子命令都接受：

```sh
--config <设置文件>     默认 /etc/ohpcd-artifacts/config.yaml
--data-dir <数据目录>   默认 /var/lib/ohpcd-artifacts
--run-dir <运行时目录>  默认 /run/ohpcd-artifacts（状态文件、控制套接字）
```

例子（地址、令牌、用户名一律按实际环境填写，不写进命令）：

```sh
ohpcd-artifacts registry --only pypi/numpy --config <设置文件> --data-dir <数据目录> --run-dir <运行时目录>
ohpcd-artifacts registry --only conan,pypi/numpy
ohpcd-artifacts support --only npm
ohpcd-artifacts export --no-push
ohpcd-artifacts compare
ohpcd-artifacts python-load --out-dir <输出目录>
ohpcd-artifacts python-reload --out-dir <输出目录>
ohpcd-artifacts registry > <registry 的输出>.json
ohpcd-artifacts package --out-dir <输出目录> --repository <组织/仓库> --registry-report <registry 的输出>.json --state <状态包>
ohpcd-artifacts state save --data-dir <数据目录> --out <状态包> --tag <标签> --run-id <运行编号>
ohpcd-artifacts state restore --data-dir <数据目录> --in <状态包> --expect-tag <标签>
ohpcd-artifacts serve
```

退出码：

| 退出码 | 含义 |
|---|---|
| 0 | 成功。`compare` 表示没有要解释的差别；`serve` 表示正常退出（空闲退出，或收到停止的请求） |
| 1 | 出错。`compare` 还表示有要解释的差别（差别不是出错；出错时标准错误输出里有「compare 出错」） |
| 2 | 用法不对 |
| 3 | 这件事已有运行在进行（文件锁被占用）。`serve` 不用这个退出码：同一件事已在运行时，它回 `409` |
| 4 | 制品仓的认证失败（`registry`）：令牌没有配置，或者已经过期、不正确（接口回答 401、403）。流水线据此不生成数据包、不建 Release |
| — | `collect` 有事情没有成功时，退出码是没有成功的那几件事里最要紧的一个：先是 1，其次 3，最后 4 |

每次运行的标准输出是一份 JSON（`result`，有的带 `details`、`elapsed_seconds`；`registry` 带 `--only` 时另有 `only`，列出给出的几项；`serve` 不输出）；日志写在标准错误输出。

### 同一件事只跑一个

每件事开始时给自己的事加文件锁（数据目录下的 `lock/<事名>.lock`），锁文件里记着进程号。已有运行在进行时，新的一次直接退出，退出码 3，不写运行记录。进程被强制结束的那一次运行，在下一次运行这件事时记成「中断」。

## 设置与凭据

设置文件是 YAML，只放不敏感的项；没有写的项取默认值。文件不存在时全部取默认值。

| 键 | 默认值 | 内容 |
|---|---|---|
| `registry.group`、`registry.api_base`、`registry.web_base`、`registry.username` | `OpenHarmonyPCDeveloper`、`https://api.cnb.cool`、`https://cnb.cool`、`cnb` | 制品仓所在的组、接口与网页端的基地址、HTTP Basic 认证的用户名 |
| `registry.registries` | `[conan, pypi]` | 要同步的仓库名 |
| `registry.purge_registries` | `[pypi]` | 允许删除列表里已经没有的行的仓库名 |
| `registry.page_size`、`registry.timeout_seconds`、`registry.detail_threads` | `50`、`30`、`10` | 列包接口每页的条数、单个请求的超时（秒）、同时取包详情与版本详情的个数 |
| `files.index_base` | `https://pypi.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages/simple` | pip 索引的基地址（到 `simple` 为止） |
| `files.threads`、`files.timeout_seconds` | `4`、`30` | 同时取文件列表页的个数、单个请求的超时（秒） |
| `support.list_url`、`support.category_base`、`support.npm_search_url`、`support.gh_contents_url`、`support.gh_raw_base`、`support.npm_downloads_base` | 见 `internal/config` 的 `Default()` | 上游支持列表、分类文件、npm 搜索接口、无需适配清单的目录与原始文件、npm 下载量接口的地址 |
| `support.timeout_seconds` | `30` | 单个请求的超时（秒） |
| `conan.binary`、`conan.remote` | `conan`、`ohpcd` | conan 可执行文件、conan 里配置好的 remote 的名字 |
| `brew.repo_url`、`brew.repo_dir`、`brew.out_path`、`brew.gen_script` | `https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git`、`/opt/ohpcd-brew`、`/opt/ohpcd-data/brew-manifest.json`、`tools/gen_manifest.py` | 配方仓库、检出到本机的目录、生成出来的配方清单、仓库里生成清单的脚本 |
| `brew.python`、`brew.core_jws_url`、`brew.timeout_secs` | `python3`、`https://harmonybrew.atomgit.com/api/formula.jws.json`、`120` | 运行脚本的 Python、官方配方清单的地址、取官方清单的超时（秒） |
| `export.repo_url`、`export.branch`、`export.repo_slug` | `https://gitcode.com/OpenHarmonyPCDeveloper/distro.git`、`data`、`OpenHarmonyPCDeveloper/distro` | distro 仓库；组件从这里取 `data` 分支上一批的文件，也推送到这里；指纹文件里记的仓库名 |
| `export.distro_dir` | `/opt/ohpcd-distro` | distro 仓库的检出，生成 `manifest.json` 与 brew 签名文件的两个脚本在这里 |
| `export.checkout_dir` | `/var/lib/ohpcd-artifacts/distro-data` | 组件自己的检出（推送 `data` 分支用） |
| `export.commit_name`、`export.commit_email`、`export.python` | `OHPCD Bot`、`bot@ohpcd.atomgit.com`、`python3` | 推送 `data` 分支时的提交人与邮箱；运行 distro 仓库里脚本的 Python |
| `export.brew_manifest`、`export.brew_manifest_2` | `/opt/ohpcd-data/brew-manifest.json`、`/opt/ohpcd-brew/manifest.json` | 生成 brew 签名文件用的配方清单；前一个没有时用的备用清单 |
| `export.include_wheels` | `false` | 是否生成 `python-wheels.json.gz` |
| `export.push` | 推送 | 导出后推不推送。没有写时推送；写 `false` 时只生成、比较（与 `--no-push` 相同）。不推送时组件不是发布者，网关读的两个文件（指纹文件、配方清单）不写，写在数据目录里（见「每件事的细节」） |
| `platform.write` | `false` | 切换以后为真：每件事写完自己的库以后，把这件事涉及的表写进平台的数据库（见「写平台的表」）。并行运行期间为假，组件只写自己的库 |
| `platform.tables` | 不写（全部的表） | 只写其中几张表。恰好写 `python_packages` 与 `python_wheels` 两张时是「只写 Python 两张表的方式」：`registry` 只写这两张表，并且只插入、不更新、不删除（见「写平台的表」）。`python_wheels` 只能这样写，单写它或与别的表一起写时读设置文件出错；写了约定的 9 张表以外的名字也出错 |

凭据只从环境变量读，不写进设置文件，也不进命令的参数：

| 环境变量 | 哪些子命令用 | 内容 |
|---|---|---|
| `CNB_REGISTRY_USER`、`CNB_REGISTRY_TOKEN` | `registry`、`support`、`collect`、`serve` | 制品仓的认证。令牌没有配置，或者接口回答 401、403（令牌已过期或不正确）时，`registry` 这件事以 4 退出，出错信息里写明连这是第几次 |
| `GITHUB_API_TOKEN` | `support`、`collect` | 访问 GitHub 的接口（列「无需适配清单」的目录）时带的令牌，只发给设置里 `support.gh_contents_url` 的那一个主机。流水线里由 Actions 自动提供（值取 GitHub 自动给的令牌）；不设置时匿名访问，按出口地址计限额（每小时 60 次，运行机的出口地址多人共用） |
| `CNB_PURGE_REGISTRIES` | `registry`、`serve` | 逗号分隔的仓库名；写了就覆盖设置里的 `registry.purge_registries` |
| `OHPCD_DB_URL` | `compare`、`seed-adapted`；设置里 `platform.write` 为真时的 `registry`、`support`、`conan`（`collect` 运行到这几件事时相同） | 平台数据库的连接串。`compare`、`seed-adapted` 只读；`platform.write` 为真时组件用它写平台的表。没有设置时 `compare`、`seed-adapted` 出错，`platform.write` 为真时这三件事出错并说明原因。`python-load`、`python-reload` 不连数据库，不用它 |
| `OHPCD_GIT_PUSH_TOKEN` | `export` | 推送 `data` 分支的令牌；git 的凭据助手从这里取。仓库地址是 `http…` 而令牌没有配置时，这一次不推送并报错 |
| `BREW_JWS_PRIVATE_KEY` | `export` | 生成 brew 签名文件的脚本用的私钥文件的位置。组件在运行脚本以前先检查这个文件存在并且能打开（见「每件事的细节」）。值指到现有的那一把私钥，不复制出第二份；这个文件不能删除、移动或改名——脚本找不到它时会新生成一把密钥，签名就对不上了 |
| `DISCOVERY_FINGERPRINTS_PATH` | `export` | 网关读的指纹文件的位置。这一次导出会推送时才写它；只生成、不推送时指纹写在数据目录里的 `fingerprints.json`。没有设置时网关读的那一份不写 |
| `OHPCD_ARTIFACTS_CONTROL_TOKEN` | `serve` | 控制接口的令牌（见「控制接口」一节） |

凭据遮盖：组件启动时把本轮载入的凭据值（非空、不少于 8 个字符的）登记下来；写日志、报告、运行记录、状态文件和控制接口的应答以前，把这些值原样出现的地方换成占位符 `[已遮盖:变量名]`（JSON 文本里的转义写法也认得）。少于 8 个字符的值不遮盖，这是一处已知的限制：太短的文字也会出现在别处，例如制品仓的用户名也出现在域名里，遮盖它会把正常的内容也改掉。原样以外的写法（例如编码过的）不认得。

## 每件事的细节

- `registry`：按 `registry.registries` 逐个仓库列出全部包，逐个取详情，写制品仓的版本与包。列包失败时（接口回答 401、403 或别的状态码，重试后仍连不上，或者翻页中途某一页取不到）这件事记为失败，哪一个仓库都不写：不把「没有取到」写成 0 个包，也不拿残缺的清单去删除旧行。在 `registry.purge_registries` 里的仓库，列表里已经没有的行按保护规则删除。`--only` 的每一项是一个仓库名（同步整个仓库），或「仓库名/包名」（只采集这一个包，不删除任何行）；「仓库名/包名」一次最多 500 项。文件列表页：版本标签变了的包、上一轮没取到的包每一轮都取；版本标签没有变的包每天（世界时）第一次运行时也取一次，当天已经取到的不再取。每轮日志里有一行「文件列表页取完」，带 `checked`、`skipped`、`failed` 三个数。调用制品仓接口与取文件列表页时遇到 429、5xx 或连不上，最多试 5 次，间隔逐次加长（1、2、4、8 秒），应答给了 `Retry-After` 时按它等，最多 60 秒。

  取文件大小（架构会话第 52 条、第 53 条）：文件列表页没有文件大小。取完文件列表页以后，为本平台有 wheel 文件的每个版本请求一次制品仓的版本详情接口（`/{仓库名}/-/packages/pypi/{包名}/-/tag/{版本}`，一个版本一次；第一轮是 8,608 次），把应答里每个文件的大小（字节）记进 `registry_files.size`，并在 `registry_versions.sizes_push_at` 里记下取大小时这个版本标签的推送时间。以后的运行里推送时间没有变的版本不再请求；版本标签重新推送、或者已取过的版本多了一个本平台的 wheel 文件时，这一个版本再请求一次。重新采集版本与文件时已有的文件大小留着。一个版本没有取到时（接口回答 404、401、403、别的状态码，超时，应答读不出来，应答里没有 `files`）记一条告警，不记成取过，下一次运行再请求；接口回答 401、403 时不重试。取到了应答但这个版本里仍有文件没有大小（应答里没有 `size`、或者它不是不小于 0 的整数）时同样下一次运行再请求。连续 20 个版本取不到时这一轮停掉取大小这一步（停掉时已经交出去的请求做完为止），运行照常成功。大小超过 2,147,483,647 字节的按取不到处理（平台的表里这一列是 4 字节的整数）。`--skip-files` 时也不取大小；`--only pypi/<包名>` 时只给这个包取。每轮日志里有一行「文件的大小取完」，带这一次请求了多少个版本（`requests`）与一次请求用多久的最短、平均、最长毫秒数（`request_ms_min`、`request_ms_mean`、`request_ms_max`；重试时等待的时间也算在里面）；结果 `details.sizes` 里分三个数：`fetched`（取到的版本数）、`not_found`（接口回答 404 的）、`failed`（别的失败），另有 `unknown_files`（取到了应答但没有大小的文件数）、`stopped`（这一轮有没有因为连续取不到而停掉）、`failed_names`（没有取到的版本与原因类别，最多 50 个）。
- `support`：两个源各自处理失败，一个失败不影响另一个，但只要有一个失败这次运行就记成失败；热门制品统计失败只记日志。热门制品统计要列制品仓的两个仓库，用到 `CNB_REGISTRY_USER`、`CNB_REGISTRY_TOKEN`；列不到包时这一次不写统计（上一次的留着），报告的 `hot_error` 里写明哪一页没有取到，不把「没有取到」写成 0。读上游支持列表的表格时只取前 5 列，之后多出来的列不取。同步完成的时刻写进 `support_sync_state`，写法与旧采集相同（Python 的 `str(datetime)`，如 `2026-12-20 18:12:20.259348+00:00`）——这一列是文字，接口原样带给前端。
- `conan`：运行 `conan list '*' -r <conan.remote> -f json`。制品仓的登录信息在 conan 自己的配置里，组件不读。conan 从环境变量 `CONAN_HOME` 找它的配置目录（制品仓登记在那里）；服务单元文件里设置了这个变量，手工运行时要把它带在环境里。组件在列包以前先检查它：`CONAN_HOME` 没有设置、或指到的目录不存在时不运行 conan，映像与平台的表都不写，这次运行记成失败并写明原因（没有设置时 conan 会在运行用户的主目录里新建一个配置目录，那里没有登记制品仓）。Conan 2 在远程出错时（地址不对、没有登录）退出码仍是 0，只在输出的 JSON 里写一个 `error`；组件把这种情况当作这件事出错，不当作仓是空的。组件调用命令行（conan、git、python3）时都在数据目录里运行，不依赖启动程序时的当前目录：Conan 2 会从当前目录往上找工作区文件，当前目录读不到时它直接出错。conan 的列表里没有说明（description）：写组件的库和写平台的表时，取到的说明是空就保留原来的值，取到了说明才改写；新插入的行说明是空。
- `brew`：配方仓库的检出不存在时克隆，存在时取回远端、硬重置到远端跟踪分支（更新到远端的最新提交）；运行 `brew.gen_script` 生成 `brew.out_path`。取回与硬重置任何一步失败时不再往下做：有上一次的清单就沿用（结果里 `manifest` 写 `kept-old`），没有时这一次运行记成失败。报错是锁时——另一个程序正在改同一个检出，例如接管前一天还在运行的旧采集程序——等 30 秒把取回与硬重置再做一遍，只重试一次，再失败才照上面处理。设置里 `export.push` 为 `false` 时清单不写 `brew.out_path`（那是网关读的文件，并行运行期间由旧的同步写着），写进数据目录里的 `brew-manifest.json`，留着比对。组件在 `brew.repo_dir` 与 `export.checkout_dir` 两个检出里运行 git，这两个目录要属于运行组件的用户：git 不允许别的用户（root 也不行）在属主是别人的仓库里工作（报 `detected dubious ownership`）。
- `collect`：依次运行 `registry`、`conan`、`support`、`brew`，每一件事与单独运行它时相同（各加各的文件锁、各记各的运行记录）。某一件事没有成功不影响后面的几件事；标准输出的报告里每一件事一项（运行了没有、成功没有、用时、没有成功的原因与退出码、这件事自己的报告）。`--due` 时先按天判断（与 `due` 子命令相同），今天已经成功运行过的几件事不运行，只记下原因。
- `export`：生成四个清单（`python-status.json.gz`、`python-packages.json.gz`、`npm-packages.json.gz`、`conan-packages.json.gz`；设置 `export.include_wheels` 时加 `python-wheels.json.gz`），调用 distro 检出里的 `tools/gen_manifest.py` 生成 `manifest.json`，调用 `tools/gen_brew_jws.py` 生成 `ohpcd-brew-formula.jws.json`。每个文件与 `data` 分支上一批比较：没有变的沿用上一批的文件，有变化的才换；`manifest.json` 与 brew 签名文件的两步出错时记为「跳过」，结果里 `manifest`、`jws` 两项写 `skipped:` 与原因。运行 `tools/gen_brew_jws.py` 以前，组件先检查 `BREW_JWS_PRIVATE_KEY` 指到的密钥文件：给了位置、是普通文件、能打开才运行脚本；不满足时不运行（脚本在密钥文件不存在时会在那个位置新生成一把密钥来签名，这样的签名读的一方核对不过），`jws` 记为「跳过」并写明原因，原因里不带路径。一项被跳过时这一批照常处理：其余有变化的文件照常提交、推送；被跳过的文件这一批不生成，`data` 分支上沿用上一批的版本（`state` 记 `unchanged`），上一批里没有它时记为 `missing`，日志里告警。所以结果里有 `skipped:` 的项时这一次运行不算失败，要停下来弄清原因。清单的来源表一行都没有时（这件事还没有运行过，或者运行失败），这个文件这一批不生成：上一批有就沿用，没有就记为 `missing`，结果里的 `reason` 写明「来源表没有行」。指纹只在有变化时才变；指纹文件只在指纹变化时重写。指纹文件描述的是 `data` 分支上发布着的文件，网关按它生成发现文档，所以只在这一次导出会推送时（设置里 `export.push` 不是 `false`、也没有带 `--no-push`）才写网关读的那一份，位置由 `DISCOVERY_FINGERPRINTS_PATH` 给出；只生成、不推送时 `data` 分支还是旧的导出在推送，指纹文件也由它写，组件把指纹写进数据目录里的 `fingerprints.json`，留着比对。生成 brew 签名文件用的配方清单：设置里 `export.push` 为 `false` 时先找数据目录里的 `brew-manifest.json`（brew 这件事这时写在那里），没有时再用 `export.brew_manifest`、`export.brew_manifest_2`。推送时只提交换掉的文件。清单顶层的 `note` 只是说明文字，比较时不看它。
- `compare`：组件这一边是库里 8 张表的映像，加上由 `registry_files` 得出的 `python_wheels`（平台标记是 `ohos_aarch64` 的 wheel）；平台那一边是对应的 9 张表。逐表比较每一行、每一列。时间列不比；平台上有而组件没有的行里，版本写作 `latest` 的行算允许的差别，这些行的键按包名列在这张表的 `allowed_latest_keys`；两边都有的行里，只有 `pull_count` 一列不同、并且组件的数不小于平台的数的行记成「计数只增」，每张表写明这一类有多少行（`counter_only_rows`），不算要解释的差别，其余的不同照旧列出；另有四类已经有解释的差别分开列在每张表的 `explained` 里，也不算要解释的差别——分类更新（组件取到的分类比平台上的新）、平台上版本写作 `latest` 的行、每日快照各留各的行（`python_support_daily`、`npm_daily`）、样例库模板带的示例行（按样例库的模板建的库里自带的行，`python_support` 的 `purepy-ref`、`pyexample`、`pyexample-tools` 与 `reg_packages` 的 `example-tools`、`libexample`、`libexample-core`），每一类写明行数、原因与几条例子；`python_wheels` 不比 `size`；随运行的时刻变化的两列只比写法、不比内容——`hot_packages_stats` 的 `payload`（比顶层的键与每个列表的项数，下载量与排名不比）与 `support_sync_state` 的 `value`（比是不是同一种时间的写法），报告里每张表的 `columns_shape_compared` 列出这样的列，写法不同（例如一边没有列到包、列表是空的）照旧算差别；平台上是空的、现在也没有别的程序写的表不算差别。对平台的库只在只读事务里查询。标准错误输出里每张表一行，最后是要解释的差别的行数。核对某几行差别时用 `--examples N` 调大每类差别列出的条数（缺省 20）。
- 写平台的表（设置里 `platform.write` 为真时；`registry`、`support`、`conan` 三件事做）：每件事结束时，把这件事涉及的几张映像写进平台对应的表——`support` 写 `python_support`、`python_support_daily`、`support_sync_state`、`npm_packages`、`npm_daily`、`hot_packages_stats`；`registry` 写 `python_packages`、`reg_packages`；`conan` 写 `reg_packages`。写法照旧采集：一张表一个事务，先按唯一键插入或更新（`pull_count` 取到的数是 0 时留平台原来的数；`python_support` 里 `api_report` 来源的行的支持标记与成功日期不动），再按这张表的删除规则删除——`python_support` 删来源是 `registry_only`、包名不在 `python_packages` 里的行；`npm_packages` 删类型是 `adapted`、名字不是 `@ohos-ports/` 开头的行；`python_packages`、`reg_packages` 只在仓库名在删除名单里时删除，并且映像里的包名不到平台里的 60% 时不删，`reg_packages` 只删网页地址里带这个仓库名的行；Conan 采集不删除，说明是空时保留平台原来的说明。这件事自己出错时，映像里成功的部分照写；平台的表写失败时这次运行记为失败，结果里的 `platform` 一项列出每张表写了多少行、删了多少行。全部的表的方式下不写 `python_wheels`。只写 Python 两张表的方式（设置 `platform.tables: [python_packages, python_wheels]`）下 `registry` 只写这两张表，都只插入、不更新、不删除：`python_packages` 按包名与版本，平台里已有的行不动；`python_wheels` 按文件名，行由 `registry_files` 得出——为本平台编译的 wheel（平台标记是 `ohos_aarch64`）、包在制品仓的 PyPI 仓库的列表里、所属的版本标签有名字（不是空、不是 `latest`），与发布文件 `python-wheels.json.gz` 取同样的文件；每一行的 `package_id` 按包名与版本在 `python_packages` 里找，找不到的行不写；`size` 写组件库里这个文件的大小（字节，取法见上面 `registry` 一项），没有取到时写 0（表示未知）；`python_tag`、`abi_tag`、`sha256` 没有值时写空串（这三列在平台的表里不能为空）。`python_packages` 没有写成时不写 `python_wheels`。这种方式下 `registry` 不删除任何行。`compare` 始终只读。

  组件写平台的表用的数据库身份（连接串在 `OHPCD_DB_URL` 里）要有的权限：使用 public 模式；建临时表（写 `python_packages`、`reg_packages` 时，删除规则用临时表记下这一次列表里的包名）；这 9 张表的查询、插入、更新、删除；`python_packages_id_seq`、`python_wheels_id_seq`、`reg_packages_id_seq` 三个序号上的查询、使用与设值（序号上的 `SELECT`、`USAGE` 与 `UPDATE`）。要序号上的权限是因为平台的触发器 `trg_sync_id_seq`：平台上每一张带自增编号的表都有它（参照库上查到 44 张），组件涉及的表里是 `python_packages`、`python_wheels`、`reg_packages` 三张。插入以前它按被插入的那张表找出编号列的序号（只读这一个序号），读序号的当前值，新行的编号不小于当前值时把序号对齐到新行的编号。组件插入时不给编号，编号由表的自增默认值填上，触发器运行时看到的是填好的编号，所以每一次插入都要读、写这个序号；没有这项权限时插入被触发器拦住（`permission denied for sequence`），这件事以失败结束。只写 Python 两张表的方式下组件写 `python_wheels`，用到 `python_wheels_id_seq` 上的权限与这张表的插入。生产上这 9 张表与 3 个序号属于现在写它们的那个身份，除它以外没有身份能写（架构会话第 21 条第二节，平台门户会话在生产上只读查到）；组件的单独身份要在切换的时候由平台门户会话明确授予，动手以前得到用户的同意。

- `python-load`：从组件自己的库生成把 Python 两张表装进一个平台数据库用的文件（《制品采集独立化 设计》第 8.7 节）。只读自己的库，不连数据库，不记运行，不写状态文件。输出目录里 5 个文件：
  - `load.sql`：装载脚本，用 psql 执行，运行时要带两个参数：`-v target=production`（装进生产的库）或 `-v target=rehearsal`（演练），`-v ledger_dir=<台账目录>`。只插入——`python_packages` 按包名与版本，`python_wheels` 按文件名，平台里已经有同一键的行时不插入、不改它，不删任何行；一个事务，任何一步出错就整体撤回。`python_wheels` 的行与只写 Python 两张表的方式相同（`size` 写组件库里的大小，没有取到时写 0；没有值的标记写空串）。做完把实际插入的行记进台账目录里的两个台账文件（`python_packages.inserted.csv`、`python_wheels.inserted.csv`，带表头），并打印这次的行数（`python_wheels` 另给出插入的行里 `uploaded_at` 是装载时刻的行数、大小没有取到的行数）。台账目录要事先建好，运行 psql 的用户要能在里面写文件，路径里不能有空格或引号；目录里已经有台账的行（上一次装载记下的）时不装：一次装载用一个目录，上一次装载撤回以后换一个目录。两个参数有一个不带、`target` 不是这两个值、台账目录不存在时什么都不做；按 `production` 运行时装载以前 `python_wheels` 必须是空的（生产上是 0 行），不是空的也不装。
  - `verify.sql`：核对脚本，只读。两张表的行数；按设计稿第 8.2 节的七条规则从 `python_wheels` 算出的适配单元数，按运行时版本分，带这次的数据算出来的期望值（平台的 `python_wheels` 里装载以前没有别的行时，装载以后两列应当相同）；「验证通过」与「合计」的参考数（与网站相同的算法：验证通过是状态清单里无需适配、并且没有本平台 wheel 的包，按包名数）；`python_wheels` 里 `uploaded_at` 写装载时刻的行数，带期望值（这次的数据里没有版本标签推送时间的行数）；`python_wheels` 里 `size` 是 0（大小未知）的行数，带期望值（这次的数据里大小没有取到的行数；平台里装载以前就有的 `size` 是 0 的行也数在里面，这个脚本不带台账，分不出哪些行是这次装入的），以及有文件大小的行数与大小的合计。
  - `rollback.sql`：撤回脚本，用 psql 执行，运行时带同样的两个参数（`ledger_dir` 是装载时用的那个台账目录）。只删台账里记的行，先删 `python_wheels`、后删 `python_packages`。台账里的行已经不在、包名版本或文件名变了，或者有别的 `python_wheels` 行指向这次装入的包版本时，不撤回并报出原因；台账目录里没有台账文件时不撤回；两个参数有一个不带或不对时什么都不做。
  - `manifest.json`：清单——生成时间、数据取自哪一个库文件、两张表将要装的行数、没有版本标签推送时间的 wheel 行数（`python_wheels_without_push_time`）、大小没有取到的 wheel 行数（`python_wheels_without_size`）、期望的适配单元数（合计与按运行时版本）、有 wheel 的包数与包版本数、其余 4 个文件的 SHA-256。
  - `python-wheels.tsv.gz`：将要写进 `python_wheels` 的每个文件一行，制表符分隔、带表头：包名、版本、`python_tag`、`abi_tag`、`platform_tag`、`arch`、文件名、版本标签的推送时间（`uploaded_at`，世界时；没有时为空）、文件的大小（`size`，字节；没有取到时是 0）。

  三个脚本用 psql 执行（`psql -X -v ON_ERROR_STOP=1 -d <平台的库> -f <脚本>`，装载与撤回脚本再加上面说的两个参数；连接参数由执行的一方给出），要用 PostgreSQL 10 以后的客户端，装载脚本与撤回脚本要用本机的 shell。把数据装进生产的数据库由平台门户会话执行，组件不进生产。

- `python-reload`：用在平台的表里已经有数据的时候（架构会话第 54 条、第 56 条、第 57 条）。从组件自己的库生成与 `python-load` 同名的 5 个文件，内容不同。只读自己的库，不连数据库，不记运行。
  - `load.sql`：装载脚本，运行时要带四个参数：`-v target=production`（或演练用的 `rehearsal`）、`-v ledger_dir=<台账目录>`、`-v expect_db=<库名>`、`-v expect_wheels=<装载以前 python_wheels 的行数>`。一个事务：`python_packages` 按包名与版本、`python_wheels` 按文件名，只插入平台里没有的行；已有的 wheel 文件行里，文件名与这次的数据相同、包的版本也相同的行，`uploaded_at` 改成这次的数据里版本标签的推送时间，`size` 改成这次的数据里文件的大小，`sha256` 改成这次的数据里文件的 sha256——这次的数据里没有推送时间、大小没有取到（0）、或者没有 sha256 的那一项不改，保留平台里原来的值；文件名相同、包的版本不同的行不改；这次的数据没有给的行不动。做完把实际插入的行与更新过的行记进 `-v ledger_dir` 指定的台账目录里的三个台账文件（`python_packages.inserted.csv`、`python_wheels.inserted.csv`，以及记着改以前的值的 `python_wheels.updated.csv`——编号、文件名、改以前的 `uploaded_at`、`size` 与 `sha256`、改成的值），并打印这次的行数。四个参数有一个不带、`target` 不是那两个值、连到的库不是 `expect_db` 给的库（这时报出实际连到的库名）、`expect_wheels` 不是非负整数或与表里现在的行数不相等、台账目录不存在或里面已经有台账的行时什么都不做。脚本自己不回显语句的执行回执（数据写在脚本里，逐批插入临时表的回执有几百行），输出只有检查运行参数时的信息、出错信息与最后的结果表；运行时不加 `-q` 也是这样，加了输出也不变。
  - `verify.sql`：核对脚本，只读，运行时带四个参数：`-v expect_db=<库名>`、`-v expect_wheels=<装载以前 python_wheels 的行数>`、`-v ledger_dir=<装载时的台账目录>`、`-v data_dir=<这个脚本所在的目录>`。六节：行数（装载以前的行数加这次插入的行等于现在的行数）；台账里的行都在、值没有变；适配单元数与期望；「验证通过」与「合计」的参考数；`uploaded_at`、`size` 与 `sha256` 的几个数；逐行核对——用 `python-wheels.tsv.gz` 比对表里的每一行（包的版本、大小、`uploaded_at`、`sha256`、三个标记）。行数、台账里的行、逐行核对三节里有一处不相同时报错；逐行核对的按类别列出文件名（每一类最多 20 个）。三个标记（`python_tag`、`abi_tag`、`platform_tag`）与 `arch` 装载时不更新，核对脚本只比对、报告。文件名相同、包的版本不同的行和表里有而数据里没有的行只列出数目，不算不相同。逐行核对要用本机的 `gzip`：没有 `gzip` 时前 5 节照常，这一节不运行，并明确报出「第 6 节没有运行」，脚本以出错结束——核对没有完成，不能算作通过。脚本不改平台的表（台账与数据读进这次连接自己的临时表，核对的语句在一个只读事务里）。每一节没有发现不对时打印一行「第 N 节：通过」：第 1、2、6 节有不相同的地方时报错，没有这一行；第 3 节到第 5 节只报告数、不设出错条件，打印「通过」表示这一节算完了。六节都打印「通过」以后，最后一行是「核对完成」。
  - `rollback.sql`：撤回脚本，运行时带三个参数：`-v target=…`、`-v ledger_dir=<装载时的台账目录>`、`-v expect_db=<库名>`。先核对台账里的行都还在、包名版本或文件名没有变、没有别的 `python_wheels` 行指向这次装入的包版本、更新过的行现在的值还是这次装载写进去的值，有一处不对就不撤回并报出原因；然后删掉这次插入的 `python_wheels` 行与 `python_packages` 行，把这次更新的行的 `uploaded_at`、`size` 与 `sha256` 改回台账里记的值。参数有一个不带或不对时什么都不做。
  - `manifest.json`：与 `python-load` 的清单相同的几项，另有一项 `mode`（值是 `reload`）；`ledger_files` 列三个台账文件。
  - `python-wheels.tsv.gz`：与 `python-load` 的文件相同的 9 列，最后多一列 `sha256`。

  三个脚本这样运行。参数要写全：装载脚本四个（`target`、`ledger_dir`、`expect_db`、`expect_wheels`），核对脚本四个（`expect_db`、`expect_wheels`、`ledger_dir`、`data_dir`），撤回脚本三个（`target`、`ledger_dir`、`expect_db`）；少一个时脚本不做任何事，以出错结束。连接参数由执行的一方给出。

  ```
  psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v target=production -v ledger_dir=<台账目录> -v expect_db=<库名> -v expect_wheels=<装载以前 python_wheels 的行数> -f <脚本所在的目录>/load.sql
  psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v expect_db=<库名> -v expect_wheels=<装载以前 python_wheels 的行数> -v ledger_dir=<装载时的台账目录> -v data_dir=<脚本所在的目录> -f <脚本所在的目录>/verify.sql
  psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v target=production -v ledger_dir=<装载时的台账目录> -v expect_db=<库名> -f <脚本所在的目录>/rollback.sql
  ```

  演练时 `target` 写 `rehearsal`。`expect_wheels` 的数由运行的人在装载以前只读地数出来（`SELECT count(*) FROM python_wheels;`），装载与核对时填同一个数；`ledger_dir` 是一个事先建好的空目录，装载与核对、撤回用同一个。

- `package`：从组件自己的库生成流水线发布的数据包（《制品数据发布格式 约定》第 3.6、3.7 节）。只读自己的库，不连数据库，不加锁、不记运行，不写状态文件。输出目录里 15 个文件：
  - `platform/` 下的 13 个附件：平台各表的全部行，每行一个紧凑的 JSON 对象，整个文件用 gzip 压缩——`python_support`、`npm_packages`、`python_packages`、`reg_packages` 各有主数据与易变数据两个附件，`python_support_daily`、`npm_daily`、`python_wheels` 各一个，`support_sync_state`、`hot_packages_stats` 只有易变数据的一个。行按唯一键排序且不重复；时间写成世界时的 `年-月-日T时:分:秒Z`，日期写成 `年-月-日`，整数写成整数，空值写 `null`；压缩包的头部不写生成时间与原文件名。同一批行两次写出的附件字节相同。`python_wheels` 的行由库里的文件记录得出（与只写 Python 两张表的方式取同样的文件）：没有大小写 0，没有版本标签推送时间的 `uploaded_at` 写 `null`。
  - `release.json`：说明文件——格式版本、标签、仓库名、生成时间、是不是冷启动、组件的版本、提交号与程序的 SHA-256、各来源最近一次成功运行结束的时刻、每个附件的字节数、SHA-256 与行数；`python_packages`、`reg_packages` 的主数据附件另带 `delete_allowed`（读的一方写进平台的表时允不允许删除列表里没有的行），`reg_packages` 允许删除时另带 `url_pattern`。
  - `SHA256SUMS`：每个附件与 `release.json` 一行，写法与 `sha256sum` 的输出相同（`sha256sum -c SHA256SUMS` 能直接核对）。

  `delete_allowed` 的规则与组件直接写平台的表时相同：`python_packages` 要删除名单（`registry.purge_registries`）里有 `pypi`、并且这一次 `registry` 完整地同步了 `pypi`、没有出错；`reg_packages` 要删除名单里有类型不是 `pypi` 的仓、这一次完整地同步了它、取详情失败的包不超过 20%（`registry` 的输出里只有全部的仓合计跳过的条数，所以按合计判断，比按单个仓判断更严）。这一次没有运行 `registry`（没有给 `--registry-report`）、`registry` 用了 `--only`、或者没有同步设置里的全部仓库时，两张表都不允许删除。删除名单里有几个类型不是 `pypi` 的仓时 `reg_packages` 也不删除（说明文件里只记得出一个网页地址样式）。
  映像是空的而这张表的映像不应该为空时（`python_support`、`npm_packages`、`python_packages`、`reg_packages`；上游取到的东西为空时组件不写映像）不生成数据包：这样的数据包发出去，读的一方会把它当成完整的数据。
- `seed-adapted`：切换的时候运行一次，不放进定时运行。读平台的表 `npm_packages` 里 `@ohos-ports/` 下、类型是 `adapted` 的行，把组件的库里没有的包名抄进组件自己的库，已有的行不覆盖；抄进来的行各列照平台上的值（版本、是否平台二进制、发布时间、第一次与最后一次见到的时间），以后与搜索取到的适配包行一样处理。为什么要抄：旧采集从不删除 `@ohos-ports/` 下的适配包行，npm 的搜索接口返回不全，平台的表里留着搜索现在不返回的包；组件的库是从空开始的，不抄的话切换后发布的 npm 清单会少这些包。旧采集在切换以前还在往平台的表里加行，所以这一步放在切换的步骤里运行一次，不重复运行。这一步与 `support` 互斥（两者都写组件库里的 `npm_packages`），`support` 正在运行时退出码是 3，等它结束以后再运行。结果里是三个数：`platform_adapted_rows`（平台的表里的适配包行）、`inserted`（抄进来的）、`already_present`（组件的库里已有的）；运行记录的细节里记着抄进去的包名（`inserted_names`）。这一步不写状态文件。对平台的表只在只读事务里查询。

## 数据目录、运行记录与状态文件

| 位置 | 内容 |
|---|---|
| `<数据目录>/artifacts.db` | 组件自己的库。`runs` 表记每件事每次运行（编号、开始与结束时间、结果、输入与输出的指纹、错误摘要）；其余的表是采集结果与平台表的映像 |
| `<数据目录>/lock/<事名>.lock` | 文件锁，内容是持有锁的进程号 |
| `<数据目录>/distro-data/`（`export.checkout_dir`） | 组件自己的检出，推送 `data` 分支用 |
| `<数据目录>/fingerprints.json`、`<数据目录>/brew-manifest.json` | 只在只生成、不推送时写：这一批发布文件的指纹、brew 这件事生成的配方清单。网关不读这两个文件；并行运行期间拿来与旧的导出写的两个文件比对 |
| `<运行时目录>/status.json` | 状态文件（见下表）。写法是先写同目录下的 `status.json.tmp`，再改名成 `status.json` |
| `<运行时目录>/control.sock` | 控制套接字（见「控制接口」一节） |

运行编号由三段用连字符连接：开始时间（世界时，形如 `20261221T013705Z`）、事名、4 个十六进制字符的随机串。`runs` 表里一次运行的状态是 `running`、`ok`、`failed`、`interrupted` 之一；`export` 的运行另有一个结论，`unchanged`（数据没有变）或 `changed`（有变化）。

状态文件的内容（时间是世界时，RFC 3339，精确到秒）：

| 位置 | 键 | 内容 |
|---|---|---|
| 顶层 | `schema_version` | 现在是 `1` |
| 顶层 | `updated_at` | 这份文件的写入时间 |
| 顶层 | `jobs` | 一个对象。键是事情的名字（`support`、`registry`、`conan`、`brew`、`export`），值是下面各行组成的一项 |
| 每件事 | `last_run_id` | 最近一次运行的编号 |
| 每件事 | `last_started_at` | 最近一次运行的开始时间 |
| 每件事 | `last_result` | `running`（正在运行）、`ok`、`failed` 之一 |
| 每件事 | `last_ended_at` | 最近一次运行的结束时间。正在运行时没有这个键 |
| 每件事 | `last_duration_seconds` | 最近一次运行的用时，单位秒。正在运行时没有这个键 |
| 每件事 | `last_error` | 失败时的错误摘要，最多 500 个字符。没有失败时没有这个键 |
| 每件事 | `last_outcome` | 只有 `export` 有：`unchanged`（数据没有变）或 `changed`（有变化） |

```json
{
  "schema_version": 1,
  "updated_at": "2026-12-21T06:40:19Z",
  "jobs": {
    "registry": {
      "last_run_id": "20261221T060001Z-registry-3f9a",
      "last_started_at": "2026-12-21T06:00:01Z",
      "last_result": "ok",
      "last_ended_at": "2026-12-21T06:03:40Z",
      "last_duration_seconds": 219
    },
    "export": {
      "last_run_id": "20261221T064005Z-export-8c21",
      "last_started_at": "2026-12-21T06:40:05Z",
      "last_result": "ok",
      "last_ended_at": "2026-12-21T06:40:19Z",
      "last_duration_seconds": 14,
      "last_outcome": "unchanged"
    }
  }
}
```

进程被强制结束时，那一次运行的结束时间写不进去，条目停在 `last_result` 是 `running`、没有 `last_ended_at` 的样子。读的一方看到 `running` 而开始时间已经过去很久，按中断看待。

进程收到停止请求（`SIGTERM`）时，正在进行的运行按编号查询记成 `interrupted`；状态文件里这一次记成 `failed`，`last_error` 写「运行被中断」——状态文件的结果只有运行中、成功、失败三种。导出中途被打断时，组件自己的检出里可能留下写了一半的文件；下一次导出开始时先取回并重置到远端的 `data` 分支，不接着写，也不用人工清理。

## systemd 单元文件

`deploy/systemd/` 下是 5 个定时器、5 个服务、控制套接字与它的服务，以及运行时目录的一条 tmpfiles 配置。

| 做什么 | 定时器 | 什么时候运行 | 服务里运行的子命令 |
|---|---|---|---|
| 支持列表、npm 清单、每日快照、热门制品 | `ohpcd-support-sync.timer` | 每天 04:40 | `support` |
| 制品仓同步 | `ohpcd-artifacts-cnb-sync.timer` | 每 6 小时，0 点 15 分起（与同一时刻的 Conan 采集错开） | `registry` |
| Conan 采集 | `ohpcd-collector.timer` | 每 6 小时，0 点起 | `conan` |
| brew 配方同步 | `ohpcd-brew-sync.timer` | 每 30 分钟 | `brew` |
| 导出发布集 | `ohpcd-catalog-export.timer` | 每小时 | `export` |
| 接收平台的调用 | `ohpcd-artifacts-serve.socket` | 有调用时启动 `ohpcd-artifacts-serve.service`，空闲 2 分钟后退出 | `serve` |

- 与现在的采集同名的 4 个定时器（支持列表、Conan、brew、导出）名字与周期不变，只是服务里改成运行组件；制品仓同步的定时器是新增的。
- 服务都以 `ohpcd` 用户运行，工作目录是 `/var/lib/ohpcd-artifacts`，凭据只从 `/etc/ohpcd-artifacts/secrets.env` 读（制品仓的认证 `CNB_REGISTRY_USER`、`CNB_REGISTRY_TOKEN` 也要写在里面；组件不读平台的 `/etc/ohpcd/secrets.env`）。这件事已有运行时程序以 3 退出，服务单元里写 `SuccessExitStatus=3`，不算失败。
- Conan 采集用主机上现有的 `conan` 命令（生产上是 2.30.0）与它现有的配置目录：`ohpcd-collector.service` 里设 `CONAN_HOME=/var/lib/ohpcd/conan2`，与原来的采集相同。这个目录现在属于 `ohpcd` 用户，权限 0755；正式安装时把权限改成 0750（架构会话第 18 条第六节）。手工运行 Conan 采集时要把 `CONAN_HOME` 带在环境里：组件在列包以前先检查它，没有设置、或指到的目录不存在时不运行，这次运行记成失败并写明原因。其余 5 个服务单元文件里没有 `Environment=` 这一行。
- 数据库身份：设置里 `platform.write` 为真以后组件写平台的表，它连接平台数据库用的身份要有的权限见「每件事的细节」里「写平台的表」一项（9 张表的读写、使用 public 模式、建临时表，`python_packages_id_seq`、`python_wheels_id_seq`、`reg_packages_id_seq` 三个自增序号上的查询、使用与设值；只写 Python 两张表的方式用到其中 `python_packages`、`python_wheels` 两张表与两个序号）。这个身份和 `/etc/ohpcd-artifacts/secrets.env` 里的 `OHPCD_DB_URL` 由安装的人在建单元文件以前准备好。
- 控制套接字 `/run/ohpcd-artifacts/control.sock` 由套接字单元建立，权限 `0600`、属于 `ohpcd`；运行时目录由 `tmpfiles.d/ohpcd-artifacts.conf` 在开机时建立（`0750 ohpcd`）。
- 定时器都带 `Persistent=true`，停机错过的那次在开机后补跑。服务是 `oneshot`，没有启动超时。
- 单元文件在本机用 systemd 249 的 `systemd-analyze verify` 核对过；测试机与生产的 systemd 版本更新，安装时再核对一遍。

安装用 `deploy/install-units.sh`：不带 `--apply` 时只列出要做什么。`--prefix test-` 把每个单元名加上前缀（测试机上用，不与管理页列出的定时器重名）；目录里已有的定时器文件默认不替换（生产上已有的 4 个定时器周期不变，安装的人先核对周期；确需替换时加 `--replace-timers`）。安装定时器就是切换：要按切换步骤的次序停旧的采集、再装组件的定时器，脚本不代劳；生产上的每一步都要事先得到同意。切换的步骤里，停掉旧的采集以后、装组件的定时器以前，以 `ohpcd` 用户运行一次 `ohpcd-artifacts seed-adapted`，把平台表里现有的适配包行抄进组件的库（见「每件事的细节」里 `seed-adapted` 一项；它读 `OHPCD_DB_URL`，运行时把这个变量放进进程环境，与定时运行时读的同一个值，不经过命令的参数）。

## 控制接口

`serve` 在本机的 Unix 域套接字上讲 HTTP/1.1，不监听 TCP 端口。

| 项 | 取值 |
|---|---|
| 套接字的路径 | `<运行时目录>/control.sock`，默认 `/run/ohpcd-artifacts/control.sock` |
| 怎样建立 | `serve` 自己建立套接字（权限 `0600`，退出时删除）。由 systemd 的套接字单元启动时（文件描述符 3，`LISTEN_FDS=1`），用交来的那个套接字 |
| 何时退出 | 没有连接、也没有自己启动的运行在进行时，120 秒后退出；收到 `SIGTERM` 或 `SIGINT` 时结束，这时它里面正在进行的运行记成中断 |
| 鉴权 | 请求头 `Authorization: Bearer <令牌>`。令牌从环境变量 `OHPCD_ARTIFACTS_CONTROL_TOKEN` 读；比较用恒定时间的办法。没有配置令牌时拒绝一切请求并记下错误；令牌不对时回 `401` |

请求与应答（请求体与应答体都是 JSON）：

| 请求 | 应答 |
|---|---|
| `POST /v1/runs`，请求体 `{"job": "registry", "only": ["pypi"], "wait_seconds": 20}`。`job` 现在只有 `registry`；`only` 可以省略，表示全部仓库，每一项是一个仓库名（如 `pypi`）或「仓库名/包名」（如 `pypi/numpy`）；`wait_seconds` 取 0 到 300，省略时是 0 | 运行完成：`200`，`{"run_id": "…", "job": "registry", "state": "succeeded", "started_at": "…", "finished_at": "…", "result": {…}}`。到了 `wait_seconds` 还在运行：`202`，`{"run_id": "…", "job": "registry", "state": "running", "started_at": "…"}`。同一件事已经在运行：`409`，`{"error": "already_running", "run_id": "…", "started_at": "…"}`，其中 `run_id` 是正在运行的那一次。请求不合法：`400`。没带令牌或令牌不对：`401`。运行本身出错：`500`，`{"error": "run_failed", "run_id": "…", "started_at": "…", "message": "…"}`，这次运行在 `runs` 表里记成失败，之后按编号查是 `failed`。组件没有配置令牌：`500`，`{"error": "not_configured"}`。其余组件内部出错：`500` |
| `GET /v1/runs/{run_id}` | `200`，内容与上面运行完成的应答相同，`state` 是 `running`、`succeeded`、`failed` 或 `interrupted`；`failed` 与 `interrupted` 时带 `error`，没有 `result`。编号不存在：`404` |
| `GET /v1/status` | `200`，每件事的上次开始时间、上次结束时间、上次结果，与状态文件的内容相同 |

- `result` 的结构：`ok`、`total_pulled`、`total_written`、`total_skipped`、`total_purged`、`registries`。`registries` 里每个仓库一项：`slug`、`type`、`pulled`、`written`、`purged`、`error`。
- 出错与不合法的应答体都是 `{"error": "<代号>", "message": "<原因>"}`，有的带 `run_id`、`started_at`；代号是 `bad_request`、`unauthorized`、`already_running`、`run_failed`、`not_configured`、`internal_error`、`not_found`、`method_not_allowed`。
- 请求在启动运行之前核对：请求体不是 JSON、`job` 不是 `registry`、`only` 里有不认识的项、`wait_seconds` 越界、请求体超过 64 KiB，都回答 `400`，不启动运行，库里不留运行的记录。读请求头与请求体最多 10 秒。
- 等待运行期间调用方断开，不取消运行。
- 一条连接上 30 秒没有请求时，组件关掉这条连接。调用方每次请求用一条新的连接，或者在自己的连接被组件关掉以后重新连接再发。
- 按编号查询时，记成「运行中」的运行是不是还在进行，看锁文件里的进程号：进程还在就是 `running`，已经不在了就是 `interrupted`；锁文件里没有进程号或读不出来时，按 `running` 回答。

## contractcheck

```sh
# 核对一个目录里的发布集：每个文件的格式，以及指纹与文件是否一致
./contractcheck check-set --dir <目录>

# 核对一个目录里的 6 个文件与基线逐字节相同，并通过格式核对
./contractcheck check-baseline --dir <目录> --baseline <基线文件>

# 核对新的一批相对旧的一批是「只增」还是「不兼容」
./contractcheck compare --baseline <旧的一批所在目录> --candidate <新的一批所在目录> [--json]

# 打印每个读方模型在各文件上读到的条数
./contractcheck readers --dir <目录>

# 核对一个流水线发布的数据包（package 写出的目录）；给了 --tag、--repository 时，还要与说明文件里的相同才算通过
./contractcheck check-release --dir <目录> [--tag <标签>] [--repository <组织/仓库>]

# 判断这一期要不要建 Release：这一期的说明文件与上一期的比较，只比主数据的附件；主数据有变化才建（不看距上一期过了多久）
./contractcheck release-decide --current <这一期的 release.json> [--previous <上一期的 release.json>]

# 按 gh release list --json tagName,isDraft,publishedAt 的输出挑出标签，一行一个：
#   不带选择项——发布了新的一期以后要删除的旧 Release（超过 14 天，最新的一期与上一期除外）；
#   --previous——上一期的标签；--drafts——流水线留下的草稿
./contractcheck release-select --list <文件> [--previous|--drafts] [--max-age 336h]

# 把从 Release 下载下来的一批文件按说明文件放回数据包的目录结构（Release 里的附件名不带目录）；放回以后再用 check-release 核对
./contractcheck release-restore --dir <目录>

# 核对从同一个 Release 下载下来的三个文件：release.json、SHA256SUMS、state.tar.gz 都在 <目录> 这一层（不下载 13 个数据附件）；
#   通过是 0，有问题是 1，说明文件里没有 state 一项（这一期不带状态附件）是 3
./contractcheck check-state --dir <目录> [--tag <正在取的 Release 的标签>]
```

`check-release` 核对：`release.json` 是约定的写法（缩进 2 格、末尾一个换行、键的顺序固定）；`SHA256SUMS` 每行的写法与 `sha256sum` 的输出相同、按名字排序、不重复，有 `release.json` 的一行；目录里的文件恰好是说明文件列出的附件加上 `release.json` 与 `SHA256SUMS`（状态附件 `state.tar.gz` 不算在里面：说明文件里有 `state` 一项时要有它，字节数与 SHA-256 与这一项相同；没有这一项时可有可无）；这些文件在 Release 里的名字（不带目录的那一段）互不相同；每个附件的字节数、SHA-256、行数与两个文件里记的相同；`platform/` 下每个附件的内容合乎约定（每行的键与顺序、值的写法、按唯一键排序且不重复、紧凑的写法、压缩包的头部）。

`check-state` 核对三件事：`release.json` 在 `SHA256SUMS` 里的一行与文件一致（说明文件没有损坏）；给了 `--tag` 时与说明文件里的标签相同（取的是要取的那一期）；说明文件里有 `state` 一项时 `state.tar.gz` 在目录里，字节数与 SHA-256 与这一项相同（状态附件没有损坏）。状态包里面的文件与它自带的说明是否一致，由 `ohpcd-artifacts state restore` 取回时再核对一遍。

`release-decide` 只比主数据的附件：拉取次数与每一行的同步时间每次采集都会变，拿它们比会得出「每一期都有变化」；这些易变数据的附件每一期照常带在数据包里，但不参与比较。

退出码：`check-set`、`check-baseline`、`readers`、`check-release` 通过是 0、有问题是 1；`check-state` 通过是 0、有问题是 1、这一期不带状态附件是 3；`compare` 只增（或没有变化、只多了新文件）是 0、有不兼容的改动是 1、没有不兼容的改动但有「数据不同」或「取值有改动」的文件是 3；`release-decide` 要建 Release 是 0、不建是 3；用法不对是 2。

`check-set` 的指纹来源：目录里有 `discovery.json` 时用它的 `catalog_fingerprints`，否则用导出过程写出的 `fingerprints.json`，两者都没有时只核对文件格式。

`compare` 对每个文件给出的结论：

| 结论 | 含义 |
|---|---|
| 没有变化 | 解开压缩之后内容相同（每次生成都会变的时间、指纹与签名除外） |
| 只增 | 只多了键，没有少键、改类型，读方读到的内容也不变 |
| 新增文件 | 旧的一批没有这个文件；新文件通过了格式核对 |
| 取值有改动 | 已有的键取值变了，需要人看 |
| 数据不同 | 数组的长度变了（条目有增减），需要人看 |
| 不兼容 | 少了文件或键、改了类型、不符合模式文件、读方读不到或不接受 |
| 基线有问题 | 旧的一批读不了 |

## 发布数据包的工作流

`.github/workflows/publish.yml`（名字是「采集并发布」）把数据包发布到本仓库的 Release。它可以手动触发，也可以定时触发（世界时 4 点起每 3 小时一次，定在第 17 分，不写在整点，因为整点前后 GitHub 的负载高）。四件事每天完整运行一次。手动运行可以指定只运行哪几件事（输入 `jobs`，逗号分隔），不指定时全部运行；定时的运行按天判断：每一件事今天还没有成功运行过才运行。一天触发多次，是因为定时的运行可能被推迟、甚至不触发：某一次没有触发时后面的几次补上，四件事今天都已经运行过的那几次只用一两分钟。定时的运行只在默认分支的最新提交上运行。

| 作业 | 做什么 |
|---|---|
| `package`（生成数据包） | 取源码、编程序；取缓存里的状态与上一期 Release 里的说明文件、校验文件、状态附件，恢复状态；准备环境（装固定版本的 Conan 2、登记制品仓、写设置文件）；采集（依次运行组件的各个子命令）；存状态；`package` 生成数据包，`check-release` 核对；`release-decide` 判断这一期要不要建 Release；要建时把这一期的数据包交给下一个作业；把这一次存的状态存进缓存 |
| `release`（建 Release） | 取源码、编核对程序；取回这一期的数据包；运行 `.github/publish/release.sh` |

- 标签是 `catalog-<世界时的日期与时分>`，与 `package` 的 `--tag` 不给时的写法相同。
- 仓库里还没有 Release，或者这一期的主数据与上一期不同，才建 Release；主数据没有变化时不建，不论距上一期过了多久（2026-12-25 起；一天里不采集的那几次定时运行因此不建 Release）。不建时「建 Release」的作业不运行，运行记录的摘要里写明原因。
- 状态（组件自己的库与数据目录最上一层的那几个文件）有两个来处：Actions 的缓存（走到「把状态存进缓存」那一步的运行都存：建没建 Release 都一样，制品仓的令牌失效的那一次运行也存；键是 `artifacts-state-linux-<表结构的版本号>-<运行编号>`，只按表结构的版本号匹配、取最近存的一份；取缓存与存缓存写同一个路径，因为 `actions/cache` 按存的时候的绝对路径把文件放回去）与上一期 Release 里的状态附件 `state.tar.gz`（保底）。先试缓存，缓存里没有或核对不过，再试上一期 Release；两个都没有时按冷启动处理（`package` 带 `--cold-start`）。缓存里的状态核对不过时丢开它；上一期 Release 里的状态附件核对不过时这一次运行停下、不按冷启动处理（已发布的 Release 里有损坏的东西）。恢复状态与存状态的做法在 `.github/publish/state.sh` 里，实际的活在组件程序的 `state restore`、`state save` 里。
- 上一期 Release 里的状态附件核对不过时，这一次运行在「取上一期」那一步停下：运行记录里写明是哪一期的标签、哪一道核对没有过（只有文件名与字节数，不写出文件里的内容），这一次不发布任何东西，也不更新缓存。以后每一次运行都在同一步停下，直到人把这一期损坏的 Release 删掉（连同它的标签）。删掉以后的下一次运行取它以前的那一期；缓存里有可用的状态时先用缓存里的；以前的 Release 也没有时按冷启动处理。
- 准备环境的做法在 `.github/publish/env.sh` 里，分三段。`conan-install` 在运行机的临时目录里建一个虚拟环境，只按 `.github/publish/requirements-conan.txt` 装 Conan 2：清单里每个包（Conan 与它依赖的 14 个包）的版本和这一个版本全部 wheel 的 SHA-256 都写明，pip 带上 `--require-hashes` 逐个核对，对不上就不装；只装 wheel、只从 PyPI 取；装完核对 `conan --version` 报的版本与清单里写的相同，不同时停下。`conan-remote` 在 Conan 的配置目录（`CONAN_HOME`）里登记制品仓，不登录（`conan list` 用的搜索接口匿名可用）；已有同名、同地址的条目时不改。`config` 写出流水线用的设置文件：不写平台的数据库、不推送，Conan 的程序与 brew 配方仓库检出的位置指向运行机的临时目录，其余的项取组件的默认值。brew 配方仓库由组件的 `brew` 子命令运行时自己检出，工作流不另外克隆。
- 采集的做法在 `.github/publish/collect.sh` 里。它先让组件判断这一次要运行哪几件事（`ohpcd-artifacts due`）：手动运行指定了几件时只运行这几件，没有指定时全部运行；定时的运行按天判断——每一件事今天（世界时）还没有成功运行过才运行。组件的库里还没有成功的记录时全部运行。然后依次运行 `registry`、`conan`、`support`、`brew`，每件事带着 `CONAN_HOME`、设置文件、数据目录与运行目录；制品仓的令牌只交给 `registry` 与 `support`；GitHub 自动提供的令牌只交给 `support`（环境变量 `GITHUB_API_TOKEN`；它列「无需适配清单」的目录时访问 GitHub 的接口）。某一件事失败时，它日志的最后 30 行写进运行记录的摘要与运行日志，看得出是哪一步、什么错（组件写日志时已经遮盖凭据）。`registry` 的报告存起来，生成数据包时用它判断两张表允不允许删除；这一次没有运行 `registry` 时两张表都不允许删除。
- 制品仓的认证失败时（令牌没有配置，或者已经过期、不正确：`registry` 以 4 退出），这一件事停下并写明连这是第几次，其余几件照常运行；这一次不生成数据包、不建 Release，状态照常保存并存进缓存。存进缓存以后，「生成数据包」作业的最后一步往运行记录的摘要里写明原因，这一次运行以失败结束（2026-12-29 起）：网站按「最近一次成功的运行距今多久」判断流水线停了没有（《网站取用任务 约定》第 7 节），这一次运行如果显示为成功，令牌失效就没有别的地方会报告。别的事失败时这一次运行同样记为失败。
- 「生成数据包」作业的时限是 360 分钟，给冷启动的一次运行留出余地（冷启动时 `registry` 要取全部包的文件列表页）。`support` 取 npm 的下载次数用 npm 的成批查询（一次请求最多 128 个包名，查的是适配包对应的上游包），几千个包只要几十次请求，不会被 npm 的接口限流。
- `release.sh` 依次做：再核对一遍数据包；列出 Release，删掉上一次留下的草稿；仓库里已经有同一标签的 Release 时停下（标签只写到分钟，同一分钟里不发布两期）；建草稿并上传 `release.json`、`SHA256SUMS` 与 `platform/` 下的全部附件（数据包里带有状态附件 `state.tar.gz` 时也上传它）；把草稿里的附件下载回来，`release-restore` 放回目录，`check-release` 逐个核对；核对通过才发布，并标成最新的一期；删除保留期（14 天）以前的 Release。
- Release 里的附件名不带目录：`platform/` 下的附件在 Release 里叫它自己的文件名（`gh` 上传时取文件的基本名字）。下载以后按说明文件里记的名字放回目录。
- 同一个 Release 里全部附件不带目录的名字互不相同：生成数据包以后 `check-release` 核对；发布以前把附件下载回来、放回目录时再核对（两个附件的名字相同时 `release-restore` 拒绝放回，`check-release` 也不通过）。
- 删除旧的 Release 只在发布以后做：不删最新的一期与上一期，只删标签以 `catalog-` 开头的（连同标签），别的标签不碰。删失败不影响这一次发布，在日志里写明，下一次发布以后再删。
- 核对不过时不发布：这一次运行记为失败，草稿留给下一次运行删除。
- 权限：工作流的默认权限是只读，只有「建 Release」的作业有 `contents: write`，用在建 Release、上传附件、删除 Release 上；用的是流水线自带的 `GITHUB_TOKEN`。采集那一步也带着它（环境变量 `GITHUB_API_TOKEN`），只交给 `support`，用来读 GitHub 的接口。取源码时不把令牌留在检出的目录里。用到的动作（取源码、缓存的取与存、上传与取回数据包）都固定到完整的提交号。
- 同一时间只运行一个：后来的排队，不取消正在运行的那个。

## 测试

```sh
gofmt -l .                # 不列出任何文件
go vet ./...
go test ./...
GOOS=linux go vet ./...   # 文件锁的一段在 Windows 上不编译，改到它时再看一遍 Linux 的
go run ./tools/mksamples  # 重新生成 testdata/samples
```

每次推送到 `main` 与每个合并请求上，工作流 `.github/workflows/ci.yml` 自动运行整套门禁，全部通过合并请求才能合并（`main` 受分支规则保护，见 `CONTRIBUTING.md`）：

- 格式（`gofmt -l .` 不列出任何文件）、`go vet ./...`、带竞态检测的 `go test -race ./... -count=1`；
- 连数据库的测试：工作流临时起一个 PostgreSQL 16，把 `OHPCD_TEST_PG_HOST` 等变量交给测试；
- 模块文件：`go mod tidy` 以后没有改动，`go mod verify` 通过；
- 脚本与工作流：`.github/publish/*.sh` 过 shellcheck，`.github/workflows/*.yml` 过 actionlint；
- 凭据扫描：gitleaks 扫描工作区的全部文件与全部提交历史，已知的测试用假值列在 `.gitleaks.toml` 里；
- 文档：每一份中文文档都有英文版（标题与表格行数相同），文档里的相对链接都指向存在的文件，提到代码仓库时 GitHub 与 AtomGit 两个地址一起写。

每一步用的工具都从官方发布处下载，并核对 SHA-256。

依赖有新版本时（`go.mod` 里的模块、工作流里用到的动作），Dependabot 每周检查一次并开合并请求（`.github/dependabot.yml`）；合并以前同样要过上面的检查。

写平台的表那一段的测试要连一个 PostgreSQL（`internal/platform/write_pg_test.go`）：设置了 `OHPCD_TEST_PG_HOST` 才运行，否则跳过。`OHPCD_TEST_PG_PORT`、`OHPCD_TEST_PG_USER`、`OHPCD_TEST_PG_NAME` 默认是 `5432`、`ohpcd_test`、`ohpcd_artifacts_test`；这个库要事先建好、是空的，测试自己按 `internal/platform/testdata/platform/schema.sql` 建表，跑完把表清掉。库要求口令时把口令放进环境变量 `OHPCD_TEST_PG_PASSWORD`（运行测试以前由运行的人从凭据文件载入进程的环境，不进命令的参数、不显示）；没有这个变量时连接不带口令。平台与测试机上的数据库是 PostgreSQL 16，本机只有 14 时在 14 上先跑一遍，切换前再到 16 上跑一遍。用 psql 把装载、核对、撤回三个脚本真的跑一遍的测试（`internal/jobs/pythonload_test.go` 的 `TestPythonLoadScriptsRoundTrip`）还要求在 `PATH` 里找得到 `psql`，找不到时跳过。

`testdata/published/data-b6cfe75` 是固定下来的一批发布文件（6 个）与它的 `baseline.json`、`fingerprints.json`；`data-b6cfe75-prev` 是它的前一批，用来测试相邻两批的比较。`testdata/samples` 里有 `valid`（有效样例）、`extended`（加了字段）、`incompatible/`（不兼容的反例）与 `incompatible.json`（每个反例应当得出的结论）。

约定核对的测试覆盖约定里的检查用例：

- 固定下来的一批与基线逐字节相同，并通过格式核对与发布集一致性核对（`TestPublishedBatchMatchesBaseline`、`TestBaselinePinsRecordedValues`、`TestPublishedSetPassesCheckSet`）。
- 每个读方模型在固定下来的一批上读到的条数，与按读方源码的字符规则另外数出来的结果相同（`TestReaderModelsOnPublishedBatch`）。
- 加了字段的样例里，已有的文件都判为「只增」，新文件判为「新增文件」，每个读方读到的内容不变（`TestExtendedSampleIsAdditive`）。
- 18 个不兼容的反例都被拦下（`TestIncompatibleSamplesAreRejected`）。
- 只是数据更新时判为「数据不同」或「取值有改动」，不判为不兼容（`TestDataChangesAreNotIncompatible`）。
- 数据分支上相邻的两批真实文件：六个文件的字节都不同，没有不兼容的改动；数据没有变的文件判为「没有变化」（`TestTwoHourlyBatchesAreCompatible`）。
- 三份模式文件只用到解释器支持的关键字（`TestSchemasUseOnlySupportedKeywords`、`TestSchemaRefNodesHaveNoSiblingRules`）。
- 数据包（`internal/release`）：13 个附件里每一行的键与约定第 3.6 节的表相同、顺序相同，行按唯一键排序，值的类型合乎列的类型与规定（约定第 8 节的用例 9、10、11；`TestAttachmentsMatchAgreedFormat`）；列的类型与能不能为空与平台表的建表语句相同（`TestColumnKindsMatchPlatformSchema`）；同一批行两次写出的附件字节相同（用例 12；`TestAttachmentsAreByteIdentical`）；说明文件与校验文件的写法（`TestManifestAndSumsShape`）；核对能查出改一个字节、少一个附件、多一个文件、说明文件少列或多列、校验文件少一行、行数不对、键的顺序不对（用例 13、24；`TestCheckPassesAndDetectsEveryChange`），以及附件内容不合约定的各种情形（`TestValidateAttachmentRejectsBadContent`）；校验文件能用 `sha256sum -c` 核对（`TestSumsMatchesSha256sum`）；`delete_allowed` 的各种情形（`TestDeleteDecision`）。`internal/jobs` 的 `TestRunPackageProducesCheckableRelease` 从命令这一层生成数据包并核对。
- 发布数据包（`internal/release`）：这一期要不要建 Release——还没有 Release、主数据有变化（含上一期没有的附件）、只改了易变数据、主数据没有变化时距上一期过了多久都不建、说明文件读不了（`TestDecidePublishFirstRelease`、`TestDecidePublishComparesMainDataOnly`、`TestDecidePublishChangedMainData`、`TestDecidePublishReadErrors`）；用 `package` 真的生成几期数据包来比较（`TestDecidePublishWithBuiltPackages`）；发布了以后删哪些旧的 Release（`TestDecidePrune`）、草稿与上一期（`TestStaleDraftsAndPreviousRelease`）、读 `gh release list` 的输出（`TestParseReleaseList`、`TestGHTimeFormat`）、结论里时长的写法（`TestRoundDuration`）；13 个附件在 Release 里的名字各不相同（`TestAttachmentAssetNamesAreUnique`）；说明文件里列出的附件与两个小文件在 Release 里的名字互不相同，多列一个去掉目录以后同名的附件时核对报错（约定第 8 节的用例 28；`TestCheckRejectsDuplicateAssetNames`）；下载后放回目录，目录里多出或少掉文件时拒绝（`TestRestoreLayout`、`TestRestoreLayoutRefusesUnexpectedFiles`）；`release.sh` 配一个假的 `gh` 跑一遍各种情形——第一期、有草稿与旧的 Release、传上去的附件与原来的不同、删旧的失败、标签已经用过、没有令牌（`TestReleaseScript`）；把 `publish.yml` 里各个 `run` 步骤的脚本按次序跑三轮——第一期、没有变化不建、主数据变化建第二期——程序是真的编出来的，`gh` 与 `date` 是假的（`TestPublishWorkflowSteps`）。后两个测试要跑 bash 脚本，没有 bash 时跳过；Windows 上用 Git 自带的 bash。
- 准备环境（`internal/release`）：`env.sh` 配一个假的 `python3`（建虚拟环境时放假的 pip 与 conan）跑一遍——只按带摘要的清单装、装上的版本与清单不同时停下、pip 装不上时停下并写出它的输出、登记制品仓时新登记、地址相同不改、地址不同改掉、写出的设置文件组件读得懂（`TestEnvScript`）；带摘要的清单里每个包的版本写明、至少一条 SHA-256、包就是那 15 个（`TestConanRequirementsFile`）。
- 文档（`internal/repocheck`）：每一份中文文档都有对应的英文文档，标题数与表格行数相同（`TestDocsBilingual`）；文档里提到代码仓库时 GitHub 与 AtomGit 两个地址一起写（`TestDocsRepositoryLinks`）；文档里的相对链接都指向存在的文件（`TestDocsLinks`）。
- 工作流文件（`internal/release`）：`.github/workflows` 里每一个工作流文件用到的动作都固定到完整的提交号、默认权限是只读、没有回车符（`TestWorkflowFilesArePinnedAndReadOnly`）。
- 采集那一步（`internal/release`）：`collect.sh` 配一个假的组件程序跑一遍——先按天判断再依次运行、手动运行没有指定时全部运行、制品仓的令牌只交给 `registry` 与 `support`、`GITHUB_API_TOKEN` 只交给 `support`、每件事带着哪些目录、手动指定的几件交给 `due`、制品仓的认证失败时采集这一步本身不算失败并写出 `token_failed=true`、别的失败时立刻停下并写出这件事日志的最后 30 行、热门制品统计没有写不算失败、今天都已经成功运行过时什么都不运行、没有 `CONAN_HOME` 或设置文件时停下（`TestCollectScript`）。`TestPublishWorkflowSteps` 里另有「令牌不可用」的一轮：不生成数据包、不建 Release，状态照常保存并存进缓存，然后「令牌失效时这一次运行以失败结束」那一步以 1 退出，运行的摘要里写明原因。
- 按天判断与列包失败（`internal/jobs`、`internal/cnb`）：`due` 在没有库、有运行记录、手动指定、今天都已经成功运行过、给出了不认识的事各种情形下的判断（`TestRunDue`）；列包接口回答 401 时 `registry` 以 4 退出、写明连续第几次、映像保持上一轮的样子，成功一轮以后重新从 1 数（`TestRunRegistryListingUnauthorized`）；因为别的原因列不到包时同样失败（`TestRunRegistryListingFailed`）；`SyncRegistry` 在列包失败时不带有任何包（`TestSyncRegistryListingUnauthorized`），翻页中途某一页取不到时严格的取法返回错误、不交出残缺的清单（`TestListAllPackagesStrictStopsAtFailedPage`）。

## 文档

设计稿、约定与底稿在 `docs/` 里，各份文档的内容见 `docs/README.md`；英文版在 `docs/en/` 里，文件一一对应。每一份中文文档都要有英文版，文档里的相对链接都要指向存在的文件，提到代码仓库时 GitHub 与 AtomGit 两个地址要一起写——这三条由测试核对（`TestDocsBilingual`、`TestDocsRepositoryLinks`、`TestDocsLinks`）。其中《制品数据发布格式 约定》是读方与这个组件共同遵守的格式约定。采集的各个数据来源与它们的使用条款见 `docs/数据来源与使用条款.md`。文档里尖括号括起来的词是服务器上某个位置的占位，不是实际的路径。

## 约定

- **发布的制品数据要与 distro、发现服务、DevBox、PolarisTerm 兼容。** 不兼容的改动（改已有字段的意思、改下载域名、改文件名或已有的键名等）不做；只增不改的改动（加字段、加新的文件）要先在约定文档里写明。推送 `data` 分支之前，组件核对这一批的每个文件都合乎《制品数据发布格式 约定》，不合就停下来，不推送。
- **`note` 只给人看。** 清单顶层的 `note` 是说明文字，不属于要与各个读方保持兼容的那一部分数据，程序不解析它。
- **模式文件的副本**：`catalog.schema.json` 与 `manifest.schema.json` 与 distro 仓库 `main` 分支上的文件逐字节相同；`discovery.schema.json` 只把 `$id` 里的门户主机名换成 `portal.example`（门户的地址不进本仓库，`$id` 不参与格式核对）。distro 的模式文件有改动时整份替换，更新 `sources.json`，再跑一遍测试。
- **读方模型**是读方源码的转写，函数注释里写着来源文件与行号、对应的源码版本（见 `internal/readers/common.go` 的包注释）。读方的解析代码有改动时同步修改模型。
- **「逐字节不变」**指固定下来的一批：`baseline.json` 记着每个文件的字节数、git blob 编号与 SHA-256，`check-baseline` 逐个核对。压缩文件 `.json.gz` 的头部带着生成时间与原文件名，同样的内容每次压缩得到的字节并不相同；组件生成的清单用固定的方式压缩（头部不写时间与原文件名），比较时比的是解开压缩之后的 JSON 内容。
- 仓库里不放线上取来的发现文档（里面有门户的地址）；样例里的门户地址一律写成 `https://portal.example`。凭据、真实的地址与用户名不写进仓库。

## 许可证

本仓库的代码按 MIT 许可，全文见 `LICENSE`（版权归 OpenHarmonyPCDeveloper）。用到的第三方组件与它们的许可列在 `NOTICE` 里；采集的数据来自哪些来源、各按什么条款，见 `docs/数据来源与使用条款.md`。
