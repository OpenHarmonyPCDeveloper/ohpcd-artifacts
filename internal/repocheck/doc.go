// Package repocheck 核对仓库里的文档，只有测试，在 go test ./... 里运行：
//
//   - 中英文逐份对应：每一份中文文档都有英文版，标题与表格的行数相同（TestDocsBilingual）；
//   - 文档里提到本仓库的 GitHub 地址时，AtomGit 的地址也写在同一个文件里（TestDocsRepositoryLinks）；
//   - 文档里的相对链接都指向存在的文件或目录（TestDocsLinks）；
//   - 检查工作流仍有格式与静态检查、测试、文档与架构图三个作业（TestCIWorkflowJobs）。
//
// 文档改坏了，这里先拦下来，不用等到有人点开才发现。
package repocheck
