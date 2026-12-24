# 怎样参与 | How to contribute

[English](#english) | [简体中文](#中文)

## 中文

谢谢你对这个项目的兴趣。这个文件说明改动怎样提交、合并以前要过哪些检查、改动时要守什么。参与本项目的人都要遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。

代码仓库在两个平台上，内容相同：[GitHub](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts)（主仓库：问题与合并请求都提在这里）与 [AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts)（从 GitHub 同步过去的同一份代码，不接收问题与合并请求）。

### 改动都走合并请求

1. 在 GitHub 上复刻（fork）这个仓库，从 `main` 开一个分支。
2. 做改动，补上测试；涉及文档的改动，中文与英文两份一起改。
3. 发起合并请求，按模板里的清单逐项核对。合并请求的标题会成为合并后那一个提交的第一行，写成 `[制品采集] 一句话`。
4. 检查工作流（`.github/workflows/ci.yml`）全部通过以后，由维护者以压缩合并（squash）的方式合并。`main` 上的历史是线性的，每一步改动是一个提交；合并以后分支自动删除。

`main` 受分支规则保护：只能通过合并请求改动，检查没有通过不能合并，没有解决的评论会挡住合并。维护者自己也按这个流程走。

### 合并以前要过的检查

检查工作流在每次推送到 `main` 与每个合并请求上运行，分三个作业：

| 作业 | 内容 |
|---|---|
| 格式与静态检查 | `gofmt -l .` 不列出任何文件；`go vet ./...`；`go mod tidy` 以后 `go.mod`、`go.sum` 没有改动，`go mod verify` 通过；`shellcheck` 检查所有 shell 脚本；`actionlint` 检查所有工作流；`gitleaks` 扫描工作区的全部文件与全部提交历史 |
| 测试 | `go test ./... -count=1 -race`，连同连数据库的测试：工作流临时起一个 PostgreSQL 16，交给测试使用 |
| 文档与架构图 | 架构图（`docs/images/*.svg`）与生成脚本的结果逐字节相同 |

在本地运行同样的检查（在仓库根目录）：

```sh
gofmt -l .                # 不列出任何文件
go vet ./...
go test ./... -count=1
```

连数据库的测试要另外给一个 PostgreSQL；没有设置 `OHPCD_TEST_PG_HOST` 时它们被跳过，做法见 [README](README.md#测试) 的「测试」一节。改了架构图上的文字或排版时，要重新生成图，做法见 [tools/diagram/README.md](tools/diagram/README.md)。

### 改动时要守的几条

- **兼容是硬要求。** 不改已有字段的意思、下载地址、文件名或已有的键名：要读的一方改了代码才能继续使用的改动，先由仓库的维护者讨论，同意以前不做。只增不改的改动（加字段、加文件）先写进《制品数据发布格式 约定》（在 `docs/` 里），再做。核对用 `contractcheck`。
- **凭据不进仓库。** 令牌、密码、私钥不写进代码、文档、提交说明和运行记录；组件的凭据只从环境变量读。发现了安全问题，按 [SECURITY.md](SECURITY.md) 报告。
- **公开的仓库里不放内部信息。** 凭据、内网地址、服务器上的路径、个人的姓名与邮箱，都不写进代码、文档和提交说明。
- **文档只写现行做法。** 「以前怎样、现在改成怎样」写在提交说明里，不写进仓库里的文档。代码和与它相关的文档改动放在同一个合并请求里。
- **文档是双语的。** `docs/` 里的每一份中文文档都有对应的英文文档（在 `docs/en/` 里），两份的标题与表格行数相同；文档里提到本仓库的地址时，GitHub 与 AtomGit 两个地址写在同一处。这三条由测试核对（`internal/repocheck`）。
- **工作流的安全做法。** 第三方动作固定到完整的提交号；仓库的默认权限是只读，只有确实要写的作业才给写权限；运行记录是公开的，里面不出现机密。
- **加一个新的数据来源时**，在 `docs/数据来源与使用条款.md` 里加一行，写明它的许可或条款。

### 提交说明

- 第一行写成 `[制品采集] 一句话`，下面分点写做了什么、依据哪一条。
- 不改写已经推送的历史，不强推。
- 改了 Conan 的版本时，用 `tools/conan_requirements.py` 重新生成带摘要的清单 `.github/publish/requirements-conan.txt`。
- 改了 `testdata/samples` 的生成规则时，运行 `go run ./tools/mksamples` 重新生成样例。

## English

Thank you for your interest in this project. This file explains how changes are submitted, which checks have to pass before a merge, and what a change has to respect. Everyone who takes part in this project follows the [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

The code repository is on two platforms with the same content: [GitHub](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts) (the primary repository: file issues and pull requests here) and [AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts) (the same code, synchronized from GitHub; it takes neither issues nor pull requests).

### Every change goes through a pull request

1. Fork the repository on GitHub and create a branch from `main`.
2. Make the change and add tests. When documentation changes, change the Chinese and the English document together.
3. Open a pull request and go through the checklist in the template. The title of the pull request becomes the first line of the squashed commit; write it as `[制品采集] one line`.
4. When every check of the CI workflow (`.github/workflows/ci.yml`) has passed, a maintainer merges it by squashing. The history of `main` is linear, with one commit per change; the branch is deleted automatically after the merge.

`main` is protected by branch rules: it can only be changed through pull requests, and it cannot be merged while a check is failing or a review conversation is unresolved. Maintainers follow the same process.

### Checks that have to pass before a merge

The CI workflow runs on every push to `main` and on every pull request, in three jobs:

| Job | Contents |
|---|---|
| Format and static checks | `gofmt -l .` lists no file; `go vet ./...`; `go mod tidy` leaves `go.mod` and `go.sum` unchanged and `go mod verify` passes; `shellcheck` on every shell script; `actionlint` on every workflow; `gitleaks` scans every file in the tree and the whole commit history |
| Tests | `go test ./... -count=1 -race`, including the database tests: the workflow starts a temporary PostgreSQL 16 for them |
| Documentation and diagrams | The architecture diagrams (`docs/images/*.svg`) are byte-identical to what the generator produces |

To run the same checks locally (from the root of the repository):

```sh
gofmt -l .                # lists nothing
go vet ./...
go test ./... -count=1
```

The database tests need a PostgreSQL of their own; without `OHPCD_TEST_PG_HOST` they are skipped. See the “Tests” section of the [README](README.en.md#testing). After changing the text or the layout of the architecture diagrams, regenerate them as described in [tools/diagram/README.md](tools/diagram/README.md).

### What a change has to respect

- **Compatibility is a hard requirement.** Do not change the meaning of an existing field, a download address, a file name or an existing key name. A change that makes readers modify their code before they can continue is discussed by the maintainers first and is not made before they agree. An additive change (a new field, a new file) is written into the *Data Release Format Specification* (under `docs/`) first, then made. Verify with `contractcheck`.
- **No credentials in the repository.** Tokens, passwords and private keys are never written into code, documentation, commit messages or run records; the component reads its credentials only from environment variables. To report a security problem, follow [SECURITY.md](SECURITY.md).
- **No internal information in a public repository.** Credentials, internal addresses, paths on servers, and personal names and e-mail addresses are never written into code, documentation or commit messages.
- **Documentation describes the current practice only.** “It used to be this, now it is that” belongs in the commit message, not in the documentation. A change to code and the related change to documentation go in the same pull request.
- **Documentation is bilingual.** Every Chinese document under `docs/` has an English counterpart (under `docs/en/`) with the same number of headings and table rows; where a document mentions the address of this repository, the GitHub and the AtomGit addresses are written together. Tests check these three rules (`internal/repocheck`).
- **Workflow security.** Third-party actions are pinned to full commit SHAs; the default permission of the repository is read-only, and only a job that really needs to write gets write permission; run logs are public and never contain secrets.
- **When adding a data source**, add a row to `docs/数据来源与使用条款.md` stating its license or terms.

### Commit messages

- The first line is `[制品采集] one line`; below it, list in bullet points what was done and which rule or decision it follows.
- Do not rewrite pushed history and do not force-push.
- After changing the Conan version, regenerate the list with checksums `.github/publish/requirements-conan.txt` with `tools/conan_requirements.py`.
- After changing how `testdata/samples` is generated, regenerate the samples with `go run ./tools/mksamples`.
