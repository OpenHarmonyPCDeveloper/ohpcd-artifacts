package release

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var (
	regexpUses = regexp.MustCompile(`uses: (\S+)@(\S+)`)
	regexpSHA  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// programTargets 是发布程序时编译的四个平台，与 .github/release/build.sh 里写的次序相同。
var programTargets = []string{"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"}

// publish.sh 给程序的一个版本建草稿 Release。用假的 gh 核对六种情形：仓库里还没有这个标签的 Release；
// 上一次运行留下的草稿；已经发布出去的 Release；上传的文件与程序包不一致；程序包目录本身核对不过；没有 GH_TOKEN。
func TestProgramPublishScript(t *testing.T) {
	bash, usrBin := gitShell(t)
	root := repoRoot(t)
	script := filepath.Join(root, ".github", "release", "publish.sh")
	if b, err := os.ReadFile(script); err != nil {
		t.Fatal(err)
	} else if bytes.Contains(b, []byte("\r\n")) {
		t.Fatalf("%s 里有回车符（要写成 LF）", script)
	}
	slash := func(p string) string { return filepath.ToSlash(p) }
	const tag, repository = "v0.1.0", "example-org/example-repo"

	// 程序包目录：四个压缩包（内容随意）与校验文件。
	dist := filepath.Join(t.TempDir(), "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	var sums bytes.Buffer
	for _, target := range programTargets {
		name := "ohpcd-artifacts-" + tag + "-" + target + ".tar.gz"
		content := []byte("program package " + target + "\n")
		if err := os.WriteFile(filepath.Join(dist, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(content), name)
	}
	sumsPath := filepath.Join(dist, "SHA256SUMS")
	if err := os.WriteFile(sumsPath, sums.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(notes, []byte("正文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	bin := filepath.Join(work, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}
	log, state := filepath.Join(work, "gh.log"), filepath.Join(work, "gh-state")
	if err := os.Mkdir(state, 0o755); err != nil {
		t.Fatal(err)
	}

	type result struct {
		code   int
		output string
		calls  []string
		files  []string // 仓库里（假的 gh 记着的）这个标签的 Release 里的文件
	}
	run := func(env map[string]string) result {
		t.Helper()
		_ = os.Remove(log)
		cmd := exec.Command(bash, slash(script), slash(dist), tag, repository, slash(notes))
		cmd.Env = append(os.Environ(), "GH_TOKEN=x", "GH_FAKE_LOG="+log, "GH_FAKE_STATE="+slash(state), "PATH="+bashPath(bin, "", usrBin))
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		out, err := cmd.CombinedOutput()
		res := result{output: string(out)}
		if err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatal(err)
			}
			res.code = ee.ExitCode()
		}
		if b, err := os.ReadFile(log); err == nil {
			res.calls = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		}
		if ents, err := os.ReadDir(filepath.Join(state, tag)); err == nil {
			for _, e := range ents {
				if e.Name() != "meta" {
					res.files = append(res.files, e.Name())
				}
			}
		}
		return res
	}
	// index 找出以 prefix 开头的第一条调用；没有时返回 -1。
	index := func(calls []string, prefix string) int {
		for i, c := range calls {
			if strings.HasPrefix(c, prefix) {
				return i
			}
		}
		return -1
	}

	// 仓库里还没有这个标签的 Release：看一次、建草稿、下载回来核对；不发布（没有 edit）。
	r := run(nil)
	if r.code != 0 || len(r.files) != len(programTargets)+1 {
		t.Fatalf("应建好带着五个文件的草稿：退出码 %d，文件 %v\n%s", r.code, r.files, r.output)
	}
	ci := index(r.calls, "create ")
	if index(r.calls, "view ") != 0 || ci != 1 || index(r.calls, "download ") != 2 || len(r.calls) != 3 {
		t.Fatalf("应依次调用 view、create、download，不调用别的：%v", r.calls)
	}
	create := r.calls[ci]
	if !strings.Contains(create, "--draft --verify-tag") || !strings.Contains(create, "--title "+tag) || !strings.Contains(create, "--notes-file") {
		t.Errorf("建草稿时应写明是草稿、核对标签、标题与正文：%s", create)
	}
	for _, target := range programTargets {
		if !strings.Contains(create, "ohpcd-artifacts-"+tag+"-"+target+".tar.gz") || !strings.Contains(r.output, "ohpcd-artifacts-"+tag+"-"+target+".tar.gz: OK") {
			t.Errorf("应上传并核对 %s 的程序包：%s\n%s", target, create, r.output)
		}
	}
	if !strings.Contains(create, "SHA256SUMS") || index(r.calls, "edit ") >= 0 {
		t.Errorf("应上传校验文件，不发布：%v", r.calls)
	}

	// 上一次运行留下的草稿：删掉重来。
	if err := os.WriteFile(filepath.Join(state, tag, "meta"), []byte("draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = run(nil)
	if r.code != 0 || len(r.files) != len(programTargets)+1 || index(r.calls, "delete "+tag+" ") != 1 || index(r.calls, "create ") != 2 {
		t.Errorf("已有草稿时应先删除再重建：退出码 %d，文件 %v\n%v\n%s", r.code, r.files, r.calls, r.output)
	}

	// 已经发布出去的 Release：不碰它，停下。
	if err := os.WriteFile(filepath.Join(state, tag, "meta"), []byte("published 2026-12-25T00:00:00Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = run(nil)
	if r.code != 1 || len(r.calls) != 1 || index(r.calls, "view ") != 0 || len(r.files) != len(programTargets)+1 {
		t.Errorf("已发布的 Release 不应被修改：退出码 %d，调用 %v，文件 %v\n%s", r.code, r.calls, r.files, r.output)
	}
	// 假的 gh 用目录记着 Release：删掉这个目录，回到仓库里还没有这个标签的 Release 的情形。
	if err := os.RemoveAll(filepath.Join(state, tag)); err != nil {
		t.Fatal(err)
	}

	// 上传的文件与程序包不一致（假的 gh 把一个文件换掉）：下载回来核对不过，停下；草稿留着。
	r = run(map[string]string{"GH_FAKE_CORRUPT": "ohpcd-artifacts-" + tag + "-linux-arm64.tar.gz"})
	if r.code != 1 || !strings.Contains(r.output, "不一致") || index(r.calls, "create ") < 0 {
		t.Errorf("下载回来核对不过时应以 1 退出并写明原因：退出码 %d\n%v\n%s", r.code, r.calls, r.output)
	}

	// 程序包目录本身核对不过：不调用 gh。
	bad := strings.Replace(sums.String(), sums.String()[:64], strings.Repeat("0", 64), 1)
	if err := os.WriteFile(sumsPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(nil); r.code != 1 || len(r.calls) != 0 {
		t.Errorf("程序包与校验文件对不上时不应调用 gh：退出码 %d，调用 %v\n%s", r.code, r.calls, r.output)
	}
	if err := os.WriteFile(sumsPath, sums.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	// 没有 GH_TOKEN：不调用 gh。
	if r := run(map[string]string{"GH_TOKEN": ""}); r.code != 1 || len(r.calls) != 0 {
		t.Errorf("没有 GH_TOKEN 时应以 1 退出、不调用 gh：退出码 %d，调用 %v\n%s", r.code, r.calls, r.output)
	}
}

// release.yml（发布程序）：推送 v 开头的标签时编译程序包、建草稿 Release；手动触发时只编译。
// 默认权限只读，只有建草稿 Release 的作业要写权限；不带任何机密（建 Release 用 GitHub 自动给工作流的令牌）；动作固定到完整的提交号。
func TestReleaseWorkflow(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("\r\n")) {
		t.Fatal("release.yml 里有回车符（要写成 LF）")
	}
	type step struct {
		Name string            `yaml:"name"`
		If   string            `yaml:"if"`
		Uses string            `yaml:"uses"`
		Run  string            `yaml:"run"`
		Env  map[string]string `yaml:"env"`
	}
	type job struct {
		If          string            `yaml:"if"`
		Needs       yaml.Node         `yaml:"needs"`
		Permissions map[string]string `yaml:"permissions"`
		Steps       []step            `yaml:"steps"`
	}
	var wf struct {
		On          map[string]yaml.Node `yaml:"on"`
		Permissions map[string]string    `yaml:"permissions"`
		Jobs        map[string]job       `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}

	// 触发的方式：推送 v 开头的标签，另有手动触发；不在推送分支与合并请求上运行。
	var push struct{ Tags []string }
	onPush := wf.On["push"]
	if err := onPush.Decode(&push); err != nil || len(push.Tags) != 1 || push.Tags[0] != "v[0-9]*" {
		t.Errorf("应在推送 v 开头的标签时触发：%+v %v", push, err)
	}
	for _, not := range []string{"pull_request", "schedule"} {
		if _, ok := wf.On[not]; ok {
			t.Errorf("工作流不应有 %s 触发", not)
		}
	}
	if _, ok := wf.On["workflow_dispatch"]; !ok {
		t.Error("工作流应能手动触发（只编译，不建 Release）")
	}

	// 权限：默认只读；只有建草稿 Release 的作业要写权限，它只在推送标签时运行、依赖编译的作业。
	if wf.Permissions["contents"] != "read" {
		t.Errorf("工作流的默认权限应是只读：%v", wf.Permissions)
	}
	if len(wf.Jobs) != 2 || len(wf.Jobs["build"].Permissions) != 0 || wf.Jobs["release"].Permissions["contents"] != "write" {
		t.Errorf("只有「建草稿 Release」的作业要有写权限：build %v，release %v", wf.Jobs["build"].Permissions, wf.Jobs["release"].Permissions)
	}
	if wf.Jobs["release"].If != "github.event_name == 'push'" || wf.Jobs["release"].Needs.Value != "build" {
		t.Errorf("「建草稿 Release」应只在推送标签时运行、依赖「编译程序包」：if %q，needs %q", wf.Jobs["release"].If, wf.Jobs["release"].Needs.Value)
	}

	// 动作固定到完整的提交号；不带任何机密；编译的作业里没有 GitHub 的令牌。
	for _, m := range regexpUses.FindAllStringSubmatch(string(raw), -1) {
		if !regexpSHA.MatchString(m[2]) {
			t.Errorf("动作 %s 没有固定到完整的提交号：%s", m[1], m[2])
		}
	}
	if strings.Contains(string(raw), "secrets.") {
		t.Error("工作流不应带任何机密")
	}
	for name, j := range wf.Jobs {
		for _, s := range j.Steps {
			if name == "build" && strings.Contains(fmt.Sprint(s.Env), "github.token") {
				t.Errorf("「编译程序包」的作业不应带着令牌：%s", s.Name)
			}
			if name == "release" && s.Name == "建草稿 Release" && s.Env["GH_TOKEN"] != "${{ github.token }}" {
				t.Errorf("「建草稿 Release」应用 GitHub 自动给工作流的令牌：%v", s.Env)
			}
		}
	}
	byName := func(jobName, prefix string) step {
		t.Helper()
		for _, s := range wf.Jobs[jobName].Steps {
			if strings.HasPrefix(s.Name, prefix) {
				return s
			}
		}
		t.Fatalf("release.yml 的 %s 作业里没有以「%s」开头的一步", jobName, prefix)
		return step{}
	}
	// 编译与建草稿各调用 .github/release 下的脚本；建草稿的作业先取源码（脚本在仓库里）。
	if run := byName("build", "编译").Run; !strings.Contains(run, ".github/release/build.sh") {
		t.Errorf("编译那一步应调用 .github/release/build.sh：\n%s", run)
	}
	if run := byName("release", "建草稿").Run; !strings.Contains(run, ".github/release/publish.sh") {
		t.Errorf("建草稿那一步应调用 .github/release/publish.sh：\n%s", run)
	}
	if steps := wf.Jobs["release"].Steps; steps[0].Uses == "" || !strings.HasPrefix(steps[0].Name, "取组件的源码") {
		t.Errorf("「建草稿 Release」的作业的第一步应是取源码：%+v", steps[0])
	}
}
