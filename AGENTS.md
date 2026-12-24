# 给编程助手与自动程序的说明 | Notes for coding agents

[English](#english) | [简体中文](#中文)

## 中文

在这个仓库里工作的编程助手（AI 编程助手、自动程序）按下面的做。与人协作时的做法见 [CONTRIBUTING.md](CONTRIBUTING.md)。

1. **先说明改动范围。** 改代码、工作流或文档以前，先说明打算改哪些文件、改成什么样；得到同意再动手。
2. **改动走合并请求。** 从 `main` 开分支，不直接推送到 `main`；不改写已经推送的历史，不强推。标签只在两种情况下使用，都不是改代码时建的：数据包的 Release 与标签（`catalog-` 开头）由发布数据的工作流创建；程序的版本用 `v` 开头的标签（如 `v0.1.0`）发布，标签由维护者在版本号定下以后推送，发布程序的工作流据此编译并建一个草稿 Release，核对以后再发布。
3. **提交以前运行检查。** 在仓库根目录运行，全部通过再提交：`gofmt -l ./internal ./cmd`（不列出任何文件）、`go vet ./...`、`go test ./... -count=1`。提交说明的第一行写成 `[制品采集] 一句话`。
4. **不碰凭据。** 不读取、不复制、不输出任何带凭据的文件；令牌、密码、私钥不进命令行、不进文件、不进日志、不进消息。不向任何人索要凭据；需要时说清楚是哪一样，由本人去放在仓库的机密或环境变量里。
5. **这是公开的仓库。** 凭据、内网地址、服务器上的路径、个人的姓名与邮箱，不写进代码、文档、提交说明和运行记录。
6. **文档是双语的。** 改了一份中文文档，就同时改它的英文版（`docs/en/`），两份的标题与表格行数保持相同。文档里提到本仓库的地址时，GitHub 与 AtomGit 两个地址写在同一处。文档只写现行做法。
7. **工作流与脚本。** 工作流里用到的动作固定到完整的提交号，默认权限是只读；shell 脚本过 shellcheck，工作流过 actionlint。
8. **架构图。** 改了图上的文字，运行 `python3 tools/diagram/make_arch.py` 重新生成，并把生成的文件一起提交（见 [tools/diagram/README.md](tools/diagram/README.md)）。
9. **不连接生产或测试用的机器。** 需要在这些机器上做的事，交给维护者。
10. **临时文件不放在仓库目录里。** 试运行的输出、试验用的脚本放在仓库以外；不提交与改动无关的文件。

## English

Coding agents working in this repository (AI coding assistants, automated programs) follow the rules below. For how people work together, see [CONTRIBUTING.md](CONTRIBUTING.md).

1. **State the scope first.** Before changing code, a workflow or documentation, state which files you intend to change and how; wait for agreement before making the change.
2. **Changes go through pull requests.** Create a branch from `main`; do not push to `main` directly. Do not rewrite pushed history and do not force-push. Tags are used only in two situations, and neither is created while changing code: the Releases and tags of data packages (starting with `catalog-`) are created by the workflow that publishes data; a version of the program is published with a tag starting with `v` (such as `v0.1.0`), which the maintainer pushes once the version number has been decided, and the workflow that publishes the program then builds it and creates a draft Release, which is published after it has been checked.
3. **Run the checks before committing.** From the root of the repository, and commit only when all of them pass: `gofmt -l ./internal ./cmd` (lists nothing), `go vet ./...`, `go test ./... -count=1`. The first line of a commit message is `[制品采集] one line`.
4. **Do not touch credentials.** Do not read, copy or print any file that holds a credential; tokens, passwords and private keys never go into command lines, files, logs or messages. Do not ask anybody for a credential; when one is needed, say which one, and let that person put it in the repository secrets or an environment variable.
5. **This is a public repository.** Credentials, internal addresses, paths on servers, and personal names and e-mail addresses are never written into code, documentation, commit messages or run logs.
6. **Documentation is bilingual.** When a Chinese document changes, change its English counterpart under `docs/en/` as well, keeping the same number of headings and table rows. Where a document mentions the address of this repository, the GitHub and the AtomGit addresses are written together. Documentation describes the current practice only.
7. **Workflows and scripts.** Actions used in workflows are pinned to full commit SHAs, and the default permission is read-only; shell scripts pass shellcheck and workflows pass actionlint.
8. **Architecture diagrams.** After changing the text of the diagrams, run `python3 tools/diagram/make_arch.py` and commit the generated files together with the change (see [tools/diagram/README.md](tools/diagram/README.md)).
9. **Do not connect to production or test machines.** Whatever has to be done on those machines is left to the maintainers.
10. **No temporary files inside the repository.** Output from trial runs and experimental scripts stay outside the repository; do not commit files unrelated to the change.
