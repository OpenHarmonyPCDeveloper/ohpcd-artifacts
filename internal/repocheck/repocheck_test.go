package repocheck

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// 本仓库的代码同时放在两个平台：GitHub 是主仓库，AtomGit 是同步过去的同一份代码。文档里写到仓库的地址时两个都要写。
const (
	githubRepo  = "github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts"
	atomgitRepo = "atomgit.com/OpenHarmonyPCDeveloper/ohpcd-artifacts"
)

// 中英文写在同一个文件里的文档：开头一行在两种语言之间切换，先「## 中文」，后「## English」。
var bilingualSingleFiles = []string{
	"CONTRIBUTING.md",
	"SECURITY.md",
	"SUPPORT.md",
	"AGENTS.md",
	"CODE_OF_CONDUCT.md",
	"docs/README.md",
	"tools/diagram/README.md",
}

var (
	// 中文文档开头的切换行：[English](<英文版的相对路径>) | 简体中文
	zhSwitch = regexp.MustCompile(`(?m)^\[English\]\(([^)\s]+)\) \| 简体中文$`)
	// 英文文档开头的切换行：[English] | [简体中文](<中文版的相对路径>)
	enSwitch = regexp.MustCompile(`(?m)^\[English\] \| \[简体中文\]\(([^)\s]+)\)$`)
	// 行内链接或图片的目标：](<目标>)、](目标) 或带标题的 ](目标 "标题")
	linkTarget = regexp.MustCompile(`\]\(<?([^)\s>]*)>?(?:\s+"[^"]*")?\)`)
	// 带协议名的目标（http:、https:、mailto: 等）不核对
	hasScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("找不到这个测试文件自己的位置")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// markdownFiles 列出仓库里所有的 Markdown 文件（相对仓库根目录，次序固定），不含 .git 目录里的。
func markdownFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".md") {
			files = append(files, filepath.ToSlash(strings.TrimPrefix(strings.TrimPrefix(path, root), string(filepath.Separator))))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func countLines(text, prefix string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

// resolveTarget 把链接或切换行里的目标变成相对仓库根目录的路径：去掉 # 后面的部分，还原 %20 这样的转义，再接到所在目录上。
func resolveTarget(t *testing.T, from, target string) string {
	t.Helper()
	if i := strings.IndexByte(target, '#'); i >= 0 {
		target = target[:i]
	}
	decoded, err := url.PathUnescape(target)
	if err != nil {
		t.Fatalf("%s 里的链接 %q 不是合法的写法：%v", from, target, err)
	}
	return filepath.ToSlash(filepath.Clean(filepath.Join(filepath.ToSlash(filepath.Dir(from)), decoded)))
}

func TestDocsBilingual(t *testing.T) {
	root := repoRoot(t)

	// 中文文档：README、docs/ 下除索引（docs/README.md 是双语索引）以外的各个文件、docs/research/ 下的各个文件。
	zhDocs := []string{"README.md"}
	for _, dir := range []string{"docs", "docs/research"} {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() && strings.HasSuffix(name, ".md") && name != "README.md" {
				zhDocs = append(zhDocs, dir+"/"+name)
			}
		}
	}

	translated := map[string]bool{}
	for _, zh := range zhDocs {
		zhText := read(t, root, zh)
		m := zhSwitch.FindStringSubmatch(zhText)
		if m == nil {
			t.Errorf("%s 开头没有一行「[English](<英文版>) | 简体中文」", zh)
			continue
		}
		en := resolveTarget(t, zh, m[1])
		translated[en] = true
		enText, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(en)))
		if err != nil {
			t.Errorf("%s 指向的英文版 %s 读不到：%v", zh, en, err)
			continue
		}
		back := enSwitch.FindStringSubmatch(string(enText))
		if back == nil {
			t.Errorf("%s 开头没有一行「[English] | [简体中文](<中文版>)」", en)
			continue
		}
		if got := resolveTarget(t, en, back[1]); got != zh {
			t.Errorf("%s 的切换行指向 %s，应当指向 %s", en, got, zh)
		}
		if a, b := countLines(zhText, "#"), countLines(string(enText), "#"); a != b {
			t.Errorf("%s 与 %s 的标题行数不同：中文 %d 行，英文 %d 行", zh, en, a, b)
		}
		if a, b := countLines(zhText, "|"), countLines(string(enText), "|"); a != b {
			t.Errorf("%s 与 %s 的表格行数不同：中文 %d 行，英文 %d 行", zh, en, a, b)
		}
	}

	// 英文目录里的每一份文档都要有中文原文指向它。
	var orphans []string
	for _, file := range markdownFiles(t, root) {
		if strings.HasPrefix(file, "docs/en/") && file != "README.en.md" && !translated[file] {
			orphans = append(orphans, file)
		}
	}
	if len(orphans) > 0 {
		t.Errorf("docs/en/ 里有文档没有中文原文指向它：%s", strings.Join(orphans, "、"))
	}
}

func TestBilingualSingleFiles(t *testing.T) {
	root := repoRoot(t)
	for _, file := range bilingualSingleFiles {
		text := read(t, root, file)
		if !strings.Contains(text, "[English](#english) | [简体中文](#中文)") {
			t.Errorf("%s 开头没有一行「[English](#english) | [简体中文](#中文)」", file)
		}
		zh, en := strings.Index(text, "\n## 中文\n"), strings.Index(text, "\n## English\n")
		if zh < 0 || en < 0 || zh > en {
			t.Errorf("%s 应当先有「## 中文」，后有「## English」", file)
		}
	}
}

func TestDocsRepositoryLinks(t *testing.T) {
	root := repoRoot(t)
	for _, file := range markdownFiles(t, root) {
		text := read(t, root, file)
		if strings.Contains(text, githubRepo) && !strings.Contains(text, atomgitRepo) {
			t.Errorf("%s 写了本仓库的 GitHub 地址，没有写 AtomGit 的地址（%s）；两个要写在同一处", file, atomgitRepo)
		}
	}
}

func TestDocsLinks(t *testing.T) {
	root := repoRoot(t)
	for _, file := range markdownFiles(t, root) {
		for _, m := range linkTarget.FindAllStringSubmatch(read(t, root, file), -1) {
			target := m[1]
			if target == "" || strings.HasPrefix(target, "#") || hasScheme.MatchString(target) {
				continue
			}
			path := resolveTarget(t, file, target)
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
				t.Errorf("%s 里的链接 %s 指向的 %s 不存在", file, target, path)
			}
		}
	}
}

// TestCIWorkflowJobs 核对检查工作流仍有三个作业，名字不变：分支规则按名字要求它们通过，名字改了或少了一个，
// 合并规则就拦不住相应的问题。
func TestCIWorkflowJobs(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\r\n") {
		t.Error("ci.yml 里有回车符（要写成 LF）")
	}
	var wf struct {
		On          map[string]yaml.Node `yaml:"on"`
		Permissions map[string]string    `yaml:"permissions"`
		Jobs        map[string]struct {
			Name string `yaml:"name"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("ci.yml 读不出来：%v", err)
	}
	if wf.Permissions["contents"] != "read" {
		t.Errorf("ci.yml 的默认权限应是只读：%v", wf.Permissions)
	}
	var push struct{ Branches []string }
	onPush := wf.On["push"]
	if err := onPush.Decode(&push); err != nil || len(push.Branches) != 1 || push.Branches[0] != "main" {
		t.Errorf("ci.yml 应当在推送到 main 上运行")
	}
	if _, ok := wf.On["pull_request"]; !ok {
		t.Errorf("ci.yml 应当在每个合并请求上运行")
	}
	want := map[string]string{"lint": "格式与静态检查", "test": "测试", "docs": "文档与架构图"}
	for id, name := range want {
		if job, ok := wf.Jobs[id]; !ok || job.Name != name {
			t.Errorf("ci.yml 里应有作业 %s，名字是「%s」", id, name)
		}
	}
}
