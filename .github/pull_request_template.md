<!-- 合并请求的标题会成为合并后那一个提交的第一行：写成「[制品采集] 一句话」。
     The title of the pull request becomes the first line of the squashed commit: write it as “[制品采集] one line”. -->

## 改了什么 | What changed

<!-- 做了什么，依据哪一条约定或文档。
     What this does, and which specification or document it follows. -->

## 怎样核对的 | How it was checked

- [ ] 本地运行并通过：`gofmt -l .`、`go vet ./...`、`go test ./... -count=1`
      Ran locally and passed: `gofmt -l .`, `go vet ./...`, `go test ./... -count=1`
- [ ] 新的行为有测试覆盖；改了规则时，不合规则的例子也被测试拦下
      New behaviour is covered by tests; when a rule changed, a case that violates it is rejected by a test
- [ ] 涉及文档的改动，中文与英文两份一起改了（`internal/repocheck` 的测试通过）
      Documentation changes were made in both Chinese and English (the tests in `internal/repocheck` pass)
- [ ] 没有凭据、内网地址、服务器上的路径、个人的姓名与邮箱
      No credentials, internal addresses, paths on servers, or personal names and e-mail addresses
- [ ] 改了架构图上的文字时，重新生成了 `docs/images/` 下的四个文件
      When the text of the architecture diagrams changed, the four files under `docs/images/` were regenerated

## 相关的问题 | Related issues

<!-- 这个合并请求解决了哪些问题（写「Fixes #编号」），或者与哪些讨论有关。
     Which issues this pull request fixes (“Fixes #123”), or which discussions it relates to. -->
