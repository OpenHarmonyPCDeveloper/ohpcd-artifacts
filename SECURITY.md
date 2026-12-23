# 安全政策 | Security policy

[English](#english) | [简体中文](#中文)

## 中文

### 报告漏洞

请不要在公开的问题（issue）里报告安全问题。到 GitHub 仓库的 [Security](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/security) 一页，点「Report a vulnerability」，走私密漏洞报告：只有维护者能看到，修复以后再公开。

[AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts) 上的仓库是从 GitHub 同步过去的同一份代码，不接收报告。

### 报告里写什么

- 问题在哪里：哪个程序（`ohpcd-artifacts`、`contractcheck`）、哪个子命令、哪个工作流或哪一份文档。
- 怎样触发，你看到了什么；能重现的话写下步骤。
- 你认为的影响：例如凭据会泄露到运行记录里、工作流会被外来的输入带着执行命令、核对程序放过了会破坏读方的数据包。
- 需要的话附上有关的输出或日志。请先把凭据、内网地址和个人信息遮盖掉，不要把真实的令牌或口令写进报告。

### 哪些算安全问题

- 仓库、数据包或运行记录里出现了凭据，或者程序会把凭据写出去。
- 工作流或脚本可以被外来的输入操纵（例如执行了不是预期里的命令），或者用到的动作没有固定到完整的提交号。
- `contractcheck` 或流水线的核对放过了不合约定、会让读方出错的数据包。
- 这个组件采集或发布的数据违反了数据来源的条款（见 [docs/数据来源与使用条款.md](docs/数据来源与使用条款.md)）。

程序的一般错误、文档的错误和使用上的问题，请提普通的问题（见 [SUPPORT.md](SUPPORT.md)）。

### 支持的范围

只有 `main` 分支上最新的提交。更早的提交不另外修复。

### 报告以后

维护者会确认收到并核实。修复的快慢取决于问题的大小与影响；修好以后，会在报告里说明做了什么，并公布修复后的第一个提交。报告在修复公开以前请勿对外透露。

## English

### Reporting a vulnerability

Please do not report security problems in a public issue. On the [Security](https://github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/security) page of the GitHub repository, choose “Report a vulnerability” and use private vulnerability reporting: only the maintainers can see it, and it is disclosed after a fix.

The repository on [AtomGit](https://atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts) is the same code, synchronized from GitHub; it does not take reports.

### What to put in a report

- Where the problem is: which program (`ohpcd-artifacts`, `contractcheck`), which subcommand, which workflow or which document.
- How it is triggered and what you observed; include the steps if it can be reproduced.
- What you think the impact is: for example, a credential leaking into a run log, a workflow being made to run commands by outside input, or the verification accepting a data package that breaks a reader.
- Attach relevant output or logs if useful. Redact credentials, internal addresses and personal information first, and never put a real token or password in a report.

### What counts as a security problem

- A credential appears in the repository, in a data package or in a run log, or the program writes one out.
- A workflow or a script can be manipulated by outside input (for example, made to run commands it is not meant to run), or an action it uses is not pinned to a full commit SHA.
- `contractcheck` or the pipeline's verification accepts a data package that violates the specification and would break a reader.
- Data collected or published by this component violates the terms of a data source (see [docs/数据来源与使用条款.md](docs/数据来源与使用条款.md)).

For ordinary bugs, documentation errors and questions about using the component, please open a regular issue (see [SUPPORT.md](SUPPORT.md)).

### Supported versions

Only the latest commit on the `main` branch. Earlier commits are not fixed separately.

### After you report

The maintainers acknowledge and verify the report. How quickly a fix is ready depends on the size and the impact of the problem; once it is fixed, the report says what was done and names the first commit that contains the fix. Please do not disclose the report publicly before the fix is published.
