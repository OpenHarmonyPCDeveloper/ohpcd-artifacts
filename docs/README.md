# 文档 | Documentation

[English](#english) | [简体中文](#中文)

## 中文

制品采集组件（ohpcd-artifacts）的设计稿、约定与底稿。只写现行做法；与代码不一致时以代码为准，并改正这里的文档。英文版在 `en/` 目录里，与中文版逐份对应（由测试核对）。

代码仓库：[GitHub](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts)（主仓库）· [AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts)（同步过去的同一份代码）。

| 文件 | 内容 | 英文版 |
|---|---|---|
| `制品采集独立化-设计.md` | 把制品数据的采集从平台后端里独立出来的设计 | [`en/artifact-collection-component-design.md`](en/artifact-collection-component-design.md) |
| `制品采集-流水线运行与发布 设计.md` | 在这个仓库里用流水线采集、生成数据包并发布的设计 | [`en/artifact-collection-pipeline-and-release-design.md`](en/artifact-collection-pipeline-and-release-design.md) |
| `制品采集-安装与切换方案.md` | 把组件装到服务器上、从旧的采集切换过来的方案 | [`en/artifact-collection-installation-and-cutover-plan.md`](en/artifact-collection-installation-and-cutover-plan.md) |
| `制品数据发布格式-约定.md` | 数据包与 Release 的格式约定，读方与这个组件共同遵守 | [`en/data-release-format-specification.md`](en/data-release-format-specification.md) |
| `制品采集-数据包格式-比较.md` | 数据包格式的几种做法的比较 | [`en/data-package-format-comparison.md`](en/data-package-format-comparison.md) |
| `网站取用任务-约定.md` | 平台一侧按 Release 取用数据的任务约定 | [`en/website-ingestion-task-specification.md`](en/website-ingestion-task-specification.md) |
| `数据来源与使用条款.md` | 采集的各个数据来源、从每个来源取什么与发布什么、它们的许可或条款 | [`en/data-sources-and-terms-of-use.md`](en/data-sources-and-terms-of-use.md) |
| `research/` | 写设计以前查过的事实底稿：采集代码的事实、计数的约定、凭据的范围、数据分支的读方、流水线上各来源能不能访问 | [`en/research/`](en/research/) |
| `images/` | 架构图（中文版与英文版，PNG 与 SVG） | [`images/architecture.en.png`](images/architecture.en.png) |

### 位置的占位

文档里尖括号括起来的词是服务器上某个位置的占位，不是实际的路径；各台机器上的实际位置写在各自的设置里。

| 占位 | 指的是 |
|---|---|
| `<平台数据目录>` | 平台放 brew 配方清单等数据的目录 |
| `<平台状态目录>` | 平台在服务器上放运行时数据的目录 |
| `<平台暂存目录>` | 平台生成目录数据的暂存目录，网关读的指纹文件在这里 |
| `<配方仓库目录>` | 平台上 brew 配方仓库的检出目录 |
| `<发行版仓库目录>` | 平台上发行版（distro）仓库的检出目录 |
| `<Conan配置目录>` | 主机上现有的 Conan 配置目录（环境变量 `CONAN_HOME`） |
| `<平台凭据文件>`、`<平台配置文件>` | 平台（网关与旧的采集程序）的凭据文件与配置文件 |
| `<后端目录（现行版本）>`、`<后端目录（旧版本）>` | 平台后端两版程序的目录 |
| `<文档站源仓目录>`、`<技能站源仓目录>`、`<软件中心源仓目录>` | 平台另外三个网站的源码仓库在服务器上的检出目录 |
| `<生态大事记源仓目录>` | 生态大事记的源码仓库在服务器上的检出目录 |
| `<私有工作区仓库>` | 开发时用的一个私有仓库 |

组件自己安装位置的路径照实写：程序在 `/opt/ohpcd-artifacts`，设置与凭据文件在 `/etc/ohpcd-artifacts`，数据在 `/var/lib/ohpcd-artifacts`，运行时的文件在 `/run/ohpcd-artifacts`。

## English

Design notes, specifications and research notes for the artifact-collection component (`ohpcd-artifacts`). They describe the current practice only. Where a document disagrees with the code, the code wins and the document is corrected. The English versions live in `en/` and correspond one-to-one with the Chinese documents (a test checks this).

Code repositories: [GitHub](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts) (primary repository) · [AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts) (the same code, synchronized from GitHub).

| Document | Contents | 中文版 |
|---|---|---|
| [`en/artifact-collection-component-design.md`](en/artifact-collection-component-design.md) | Design for moving artifact-data collection out of the platform backend into this component | `制品采集独立化-设计.md` |
| [`en/artifact-collection-pipeline-and-release-design.md`](en/artifact-collection-pipeline-and-release-design.md) | Design of the pipeline in this repository: collecting, building the data package and publishing it | `制品采集-流水线运行与发布 设计.md` |
| [`en/artifact-collection-installation-and-cutover-plan.md`](en/artifact-collection-installation-and-cutover-plan.md) | Plan for installing the component on a server and cutting over from the old collectors | `制品采集-安装与切换方案.md` |
| [`en/data-release-format-specification.md`](en/data-release-format-specification.md) | Format specification for data packages and Releases, shared by readers and this component | `制品数据发布格式-约定.md` |
| [`en/data-package-format-comparison.md`](en/data-package-format-comparison.md) | Comparison of candidate data-package formats | `制品采集-数据包格式-比较.md` |
| [`en/website-ingestion-task-specification.md`](en/website-ingestion-task-specification.md) | Specification of the platform-side task that takes data from Releases | `网站取用任务-约定.md` |
| [`en/data-sources-and-terms-of-use.md`](en/data-sources-and-terms-of-use.md) | Each data source, what is taken from it and published, and its license or terms | `数据来源与使用条款.md` |
| [`en/research/`](en/research/) | Fact notes gathered before writing the designs: the old collector code, counting conventions, credential scopes, readers of the `data` branch, reachability of each source from the pipeline | `research/` |
| [`images/`](images/) | Architecture diagram (Chinese and English, PNG and SVG) | [`images/architecture.zh-CN.png`](images/architecture.zh-CN.png) |

### Placeholders for locations

In these documents, words in angle brackets are placeholders for locations on a server, not real paths. The actual location on each machine is written in that machine's own configuration.

| Placeholder | Meaning |
|---|---|
| `<平台数据目录>` | The platform's directory for data such as the brew formula manifest |
| `<平台状态目录>` | The platform's directory for run-time data on the server |
| `<平台暂存目录>` | The platform's staging directory for generated catalog data; the gateway reads the fingerprint file from here |
| `<配方仓库目录>` | The check-out of the brew formula repository on the platform |
| `<发行版仓库目录>` | The check-out of the distribution (distro) repository on the platform |
| `<Conan配置目录>` | The host's existing Conan configuration directory (environment variable `CONAN_HOME`) |
| `<平台凭据文件>`、`<平台配置文件>` | The platform's (gateway and old collectors) credential file and configuration file |
| `<后端目录（现行版本）>`、`<后端目录（旧版本）>` | The directories of the two versions of the platform backend |
| `<文档站源仓目录>`、`<技能站源仓目录>`、`<软件中心源仓目录>` | Server check-outs of the source repositories of the platform's three other websites |
| `<生态大事记源仓目录>` | The server check-out of the ecosystem timeline source repository |
| `<私有工作区仓库>` | A private repository used during development |

The component's own installation paths are written as they are: programs in `/opt/ohpcd-artifacts`, configuration and credential files in `/etc/ohpcd-artifacts`, data in `/var/lib/ohpcd-artifacts`, run-time files in `/run/ohpcd-artifacts`.
