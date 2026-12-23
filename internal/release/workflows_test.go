package release

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// .github/workflows 里的每一个工作流文件（发布数据的、检查的、探测的）都照《设计》第 4.3 节的防护做法写：
// 第三方动作固定到完整的提交号，仓库的默认权限是只读，行尾是 LF。TestPublishWorkflowSteps 只看 publish.yml，这里看全部。
func TestWorkflowFilesArePinnedAndReadOnly(t *testing.T) {
	dir := filepath.Join(repoRoot(t), ".github", "workflows")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	sha := regexp.MustCompile(`^[0-9a-f]{40}$`)
	uses := regexp.MustCompile(`(?m)^\s*(?:-\s+)?uses:\s*(\S+)@(\S+)`)
	files := 0
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) {
			continue
		}
		files++
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "\r\n") {
			t.Errorf("%s 里有回车符（要写成 LF）", name)
		}
		var wf struct {
			Permissions map[string]string `yaml:"permissions"`
		}
		if err := yaml.Unmarshal(raw, &wf); err != nil {
			t.Errorf("%s 读不出工作流文件：%v", name, err)
			continue
		}
		if wf.Permissions["contents"] != "read" {
			t.Errorf("%s 的默认权限应是只读：%v", name, wf.Permissions)
		}
		for _, m := range uses.FindAllStringSubmatch(string(raw), -1) {
			if !sha.MatchString(m[2]) {
				t.Errorf("%s：动作 %s 没有固定到完整的提交号：%s", name, m[1], m[2])
			}
		}
	}
	for _, want := range []string{"publish.yml", "probe-sources.yml", "ci.yml"} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf(".github/workflows 里应有 %s：%v", want, err)
		}
	}
}
