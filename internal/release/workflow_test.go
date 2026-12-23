package release

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 把 publish.yml 里各个 run 步骤的脚本按次序跑几轮：库里的数据是固定的一批，程序是真的编出来的，gh 是假的（fakeGH）。
// 取源码、上传与取回数据包用的是动作，这里不跑——数据包直接交给「建 Release」那一步。采集那一步还没有写，
// 这里也不跑（库由这里直接写好）。
func TestPublishWorkflowSteps(t *testing.T) {
	bash, usrBin := gitShell(t)
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "publish.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\r\n") {
		t.Fatal("publish.yml 里有回车符（要写成 LF）")
	}
	type step struct {
		Name string            `yaml:"name"`
		ID   string            `yaml:"id"`
		If   string            `yaml:"if"`
		Uses string            `yaml:"uses"`
		Run  string            `yaml:"run"`
		Env  map[string]string `yaml:"env"`
	}
	type job struct {
		Permissions map[string]string `yaml:"permissions"`
		Steps       []step            `yaml:"steps"`
	}
	var wf struct {
		Permissions map[string]string `yaml:"permissions"`
		Jobs        map[string]job    `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}

	// 触发的方式、权限、动作的固定方式与设计一致（《设计》第 4.1 节、第 4.3 节）。
	trigger := regexp.MustCompile(`(?ms)^on:\n(.*?^\S)`).FindStringSubmatch(string(raw))
	if len(trigger) != 2 || !strings.Contains(trigger[1], "workflow_dispatch:") {
		t.Fatalf("工作流应能手动触发：\n%s", string(raw))
	}
	for _, not := range []string{"schedule:", "push:", "pull_request:"} {
		if strings.Contains(trigger[1], not) {
			t.Errorf("工作流现在只用手动触发，不应有 %s", not)
		}
	}
	if wf.Permissions["contents"] != "read" {
		t.Errorf("工作流的默认权限应是只读：%v", wf.Permissions)
	}
	if len(wf.Jobs) != 2 || wf.Jobs["release"].Permissions["contents"] != "write" || len(wf.Jobs["package"].Permissions) != 0 {
		t.Errorf("只有建 Release 的作业要有写权限：package %v，release %v", wf.Jobs["package"].Permissions,
			wf.Jobs["release"].Permissions)
	}
	for _, m := range regexp.MustCompile(`uses: (\S+)@(\S+)`).FindAllStringSubmatch(string(raw), -1) {
		if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(m[2]) {
			t.Errorf("动作 %s 没有固定到完整的提交号：%s", m[1], m[2])
		}
	}
	if wf.Jobs["release"].Steps[0].Uses == "" {
		t.Fatal("建 Release 的作业的第一步应是取源码")
	}
	byName := func(jobName, prefix string) step {
		t.Helper()
		for _, s := range wf.Jobs[jobName].Steps {
			if strings.HasPrefix(s.Name, prefix) {
				return s
			}
		}
		t.Fatalf("publish.yml 的 %s 作业里没有以「%s」开头的一步", jobName, prefix)
		return step{}
	}

	work := t.TempDir()
	slash := func(p string) string { return filepath.ToSlash(p) }
	temp := slash(filepath.Join(work, "runner-temp"))
	state := slash(filepath.Join(work, "state"))
	for _, d := range []string{filepath.Join(work, "runner-temp", "data"), filepath.Join(work, "runner-temp", "out"), work + "/state"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 库里写固定的一批数据；registry 的输出按「同步过」写一份最小的。
	st, err := store.Open(filepath.Join(work, "runner-temp", "data", "artifacts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	seed(t, st.DB())
	if err := os.WriteFile(filepath.Join(work, "runner-temp", "out", "registry.json"), []byte(`{"registries":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(work, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}
	// 工作流用 date 算这一期的标签。这里换成假的 date，时间由每一轮给出（nowEpoch）。
	if err := os.WriteFile(filepath.Join(bin, "date"), []byte(fakeDate), 0o755); err != nil {
		t.Fatal(err)
	}
	nowEpoch := ""
	log := slash(filepath.Join(work, "gh.log"))
	outputsFile := filepath.Join(work, "outputs")
	summary := filepath.Join(work, "summary.md")

	// runStep 按 GitHub 的做法跑一步的脚本（bash，出错即停、管道里出错也算）。工作流里 env 下的表达式按这一轮的情形代入。
	runStep := func(s step, tag string) (int, string) {
		t.Helper()
		env := append(os.Environ(),
			"PATH="+bashPath(bin, filepath.Join(runtime.GOROOT(), "bin"), usrBin),
			"RUNNER_TEMP="+temp, "GITHUB_REPOSITORY="+testOptions().Repository, "GITHUB_SHA="+strings.Repeat("cd", 20),
			"GITHUB_OUTPUT="+slash(outputsFile), "GITHUB_STEP_SUMMARY="+slash(summary),
			"GH_TOKEN=x", "GH_FAKE_LOG="+log, "GH_FAKE_STATE="+state, "FAKE_NOW="+nowEpoch, "TZ=UTC")
		for k, v := range s.Env {
			v = strings.ReplaceAll(v, "${{ github.token }}", "x")
			v = strings.ReplaceAll(v, "${{ needs.package.outputs.tag }}", tag)
			v = strings.ReplaceAll(v, "${{ runner.temp }}", temp)
			env = append(env, k+"="+v)
		}
		cmd := exec.Command(bash, "-e", "-o", "pipefail", "-c", s.Run)
		cmd.Dir = root
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return code, string(out)
	}
	round := func(name string, at time.Time) (tag string, publish bool) {
		t.Helper()
		nowEpoch = strconv.FormatInt(at.Unix(), 10)
		// 每一轮相当于一次新的运行：运行机临时的目录里只有这一轮写的东西（registry 的输出由采集那一步写出，这里再写一份）。
		for _, d := range []string{filepath.Join(work, "runner-temp", "out"), filepath.Join(work, "runner-temp", "handover")} {
			if err := os.RemoveAll(d); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Join(work, "runner-temp", "out"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "runner-temp", "out", "registry.json"), []byte(`{"registries":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(outputsFile, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		// 编程序的那一步只在还没有编出来时跑（编一次要几十秒）；其余每一步每轮都跑。
		if _, err := os.Stat(filepath.Join(work, "runner-temp", "bin", "ohpcd-artifacts"+exeSuffix())); err != nil {
			if code, out := runStep(byName("package", "编程序"), tag); code != 0 {
				t.Fatalf("%s：「编程序」这一步以 %d 退出：\n%s", name, code, out)
			}
		}
		for _, prefix := range []string{"生成数据包并核对", "取上一期的说明文件", "判断这一期要不要建 Release"} {
			if code, out := runStep(byName("package", prefix), tag); code != 0 {
				t.Fatalf("%s：「%s」这一步以 %d 退出：\n%s", name, prefix, code, out)
			}
		}
		b, err := os.ReadFile(outputsFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			k, v, _ := strings.Cut(line, "=")
			if k == "tag" {
				tag = v
			}
			if k == "publish" {
				publish = v == "true"
			}
		}
		if !regexp.MustCompile(`^catalog-\d{8}-\d{4}$`).MatchString(tag) {
			t.Fatalf("%s：这一期的标签不对：%q", name, tag)
		}
		if !publish {
			return tag, false
		}
		// 上传与取回数据包的两个动作：这里把数据包与判断的结果直接交给建 Release 的作业。
		handover := slash(filepath.Join(work, "runner-temp", "handover"))
		cp := exec.Command(bash, "-c", `mkdir -p "`+handover+`" && rm -rf "`+handover+`/package" && cp -r "`+temp+
			`/out/package" "`+handover+`/package" && cp "`+temp+`/out/decision.txt" "`+handover+`/decision.txt"`)
		if out, err := cp.CombinedOutput(); err != nil {
			t.Fatalf("转交数据包出错：%v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(work, "runner-temp", "bin", "contractcheck"+exeSuffix())); err != nil {
			if code, out := runStep(byName("release", "编核对程序"), tag); code != 0 {
				t.Fatalf("%s：「编核对程序」这一步以 %d 退出：\n%s", name, code, out)
			}
		}
		if code, out := runStep(byName("release", "建 Release"), tag); code != 0 {
			t.Fatalf("%s：「建 Release」这一步以 %d 退出：\n%s", name, code, out)
		}
		return tag, true
	}
	tags := func() string {
		ents, _ := os.ReadDir(state)
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	summaryText := func() string {
		b, _ := os.ReadFile(summary)
		return string(b)
	}

	// 第一轮：仓库里还没有 Release，建第一期。
	start := time.Date(2026, 12, 23, 10, 1, 0, 0, time.UTC)
	tag1, publish := round("第一轮", start)
	if !publish || tags() != tag1 {
		t.Fatalf("第一轮应建第一期（%s）；仓库里的 Release：%s", tag1, tags())
	}
	if tag1 != "catalog-20261223-1001" {
		t.Errorf("标签应按这一轮的时间写成 catalog-<日期>-<时分>：%s", tag1)
	}
	if meta, _ := os.ReadFile(filepath.Join(work, "state", tag1, "meta")); !strings.HasPrefix(string(meta), "published ") {
		t.Fatalf("第一期应是已发布的：%s", meta)
	}
	if s := summaryText(); !strings.Contains(s, "结论：通过") || !strings.Contains(s, "已发布："+tag1) || !strings.Contains(s, "建第一期") {
		t.Errorf("运行记录的摘要不对：\n%s", s)
	}
	// 第二轮：数据没有变、距上一期不满 6 小时，不建。
	if tag, publish := round("第二轮", start.Add(10*time.Minute)); publish || tags() != tag1 {
		t.Fatalf("第二轮数据没有变化，不应建 Release（%s）；仓库里的 Release：%s", tag, tags())
	}
	if s := summaryText(); !strings.Contains(s, "这一期不建 Release——主数据没有变化") {
		t.Errorf("运行记录的摘要里要写明不建的原因：\n%s", s)
	}
	// 第三轮：主数据变了，建第二期；第一期在保留期以内，留着。
	if _, err := st.DB().Exec(`UPDATE py_packages SET summary = '又改了' WHERE name = 'numpy'`); err != nil {
		t.Fatal(err)
	}
	tag3, publish := round("第三轮", start.Add(20*time.Minute))
	if !publish || tags() != fmt.Sprintf("%s %s", tag1, tag3) {
		t.Fatalf("第三轮主数据变了，应建第二期（%s）；仓库里的 Release：%s", tag3, tags())
	}
}

// exeSuffix 是这台机器上程序名的后缀。
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
