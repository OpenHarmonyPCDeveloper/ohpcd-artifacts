# ohpcd-artifacts

制品采集组件的仓库：把「语言运行时制品与三方库」的数据采集做成可以单独运行、单独发布的组件。

现阶段仓库里只有 **contractcheck**——按《制品数据发布格式 约定》核对发布集的程序。发布集指 distro 仓库 `data` 分支 `catalog/` 下的 6 个文件，加上网关对外提供的发现文档（`discovery.json`）。

## 组成

| 路径 | 内容 |
|---|---|
| `cmd/contractcheck` | 命令行程序 |
| `internal/schema` | JSON Schema 子集的解释器（只支持三份模式文件用到的关键字） |
| `internal/schemas` | distro 仓库 `schema/` 下三份模式文件的副本；来源的提交号、git blob 编号与 SHA-256 记在 `sources.json` |
| `internal/contract` | 格式核对、发布集一致性核对、基线核对、两批文件的比较 |
| `internal/readers` | 各读方解析规则的 Go 转写（DevBox 的六个目录服务与清单读取、PolarisTerm、门户网页、网关） |
| `testdata/published/data-b6cfe75` | 固定下来的一批发布文件（6 个），以及它的 `baseline.json` 与 `fingerprints.json` |
| `testdata/published/data-b6cfe75-prev` | 数据分支上固定下来那一批的前一批（6 个文件），用来测试相邻两批的比较 |
| `testdata/samples` | 样例：`valid`（有效样例）、`extended`（加了字段）、`incompatible/`（不兼容的反例）与 `incompatible.json`（每个反例应当得出的结论） |
| `tools/mksamples` | 从固定下来的那一批生成样例的程序 |

## 用法

在仓库根目录运行（Go 1.22 及以上）。

```sh
go build -o contractcheck ./cmd/contractcheck

# 核对一个目录里的发布集：每个文件的格式，以及指纹与文件是否一致
./contractcheck check-set --dir <目录>

# 核对一个目录里的 6 个文件与基线逐字节相同，并通过格式核对
./contractcheck check-baseline --dir <目录> --baseline <基线文件>

# 核对新的一批相对旧的一批是「只增」还是「不兼容」
./contractcheck compare --baseline <旧的一批所在目录> --candidate <新的一批所在目录> [--json]

# 打印每个读方模型在各文件上读到的条数
./contractcheck readers --dir <目录>
```

退出码：`check-set`、`check-baseline`、`readers` 通过是 0、有问题是 1；`compare` 只增（或没有变化、只多了新文件）是 0、有不兼容的改动是 1、没有不兼容的改动但有「数据不同」或「取值有改动」的文件是 3；用法不对是 2。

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

## 测试与样例

```sh
go vet ./... && go test ./...
go run ./tools/mksamples   # 重新生成 testdata/samples
```

测试覆盖约定里的检查用例：

- 固定下来的一批与基线逐字节相同，并通过格式核对与发布集一致性核对（`TestPublishedBatchMatchesBaseline`、`TestBaselinePinsRecordedValues`、`TestPublishedSetPassesCheckSet`）。
- 每个读方模型在固定下来的一批上读到的条数，与按读方源码的字符规则另外数出来的结果相同（`TestReaderModelsOnPublishedBatch`）。
- 加了字段的样例里，已有的文件都判为「只增」，新文件判为「新增文件」，每个读方读到的内容不变（`TestExtendedSampleIsAdditive`）。
- 18 个不兼容的反例都被拦下（`TestIncompatibleSamplesAreRejected`）。
- 只是数据更新时判为「数据不同」或「取值有改动」，不判为不兼容（`TestDataChangesAreNotIncompatible`）。
- 数据分支上相邻的两批真实文件：六个文件的字节都不同，没有不兼容的改动；数据没有变的文件判为「没有变化」（`TestTwoHourlyBatchesAreCompatible`）。
- 三份模式文件只用到解释器支持的关键字（`TestSchemasUseOnlySupportedKeywords`、`TestSchemaRefNodesHaveNoSiblingRules`）。

## 约定

- **模式文件的副本**：`catalog.schema.json` 与 `manifest.schema.json` 与 distro 仓库 `main` 分支上的文件逐字节相同；`discovery.schema.json` 只把 `$id` 里的门户主机名换成 `portal.example`（门户的地址不进本仓库，`$id` 不参与格式核对）。distro 的模式文件有改动时整份替换，更新 `sources.json`，再跑一遍测试。
- **读方模型**是读方源码的转写，函数注释里写着来源文件与行号、对应的源码版本（见 `internal/readers/common.go` 的包注释）。读方的解析代码有改动时同步修改模型。
- **「逐字节不变」**指固定下来的一批：`baseline.json` 记着每个文件的字节数、git blob 编号与 SHA-256，`check-baseline` 逐个核对。压缩文件 `.json.gz` 的头部带着生成时间与原文件名，同样的内容每次压缩得到的字节并不相同；两个生成程序比对时比对的是解开压缩之后的 JSON 内容。
- 仓库里不放线上取来的发现文档（里面有门户的地址）；样例里的门户地址一律写成 `https://portal.example`。
