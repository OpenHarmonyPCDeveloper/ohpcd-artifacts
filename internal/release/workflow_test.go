package release

import (
	"bytes"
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
// 取源码、上传与取回数据包用的是动作，这里不跑——数据包直接交给「建 Release」那一步。准备环境那一步要联网装 Conan，
// 这里也不跑（env.sh 由 TestEnvScript 用假的 python3 与 conan 单独核对）；采集那一步要联网采集，这里也不跑
// （collect.sh 由 TestCollectScript 用假的组件程序单独核对）：走到它时把带固定数据的库放进数据目录，并照它写出输出结果的
// 方式写出 token_failed。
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
		With map[string]string `yaml:"with"`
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

	// 触发的方式、权限、动作的固定方式与设计一致（《设计》第 4.1 节、第 4.3 节）：手动触发，另有每天多次的定时触发。
	trigger := regexp.MustCompile(`(?ms)^on:\n(.*?^\S)`).FindStringSubmatch(string(raw))
	if len(trigger) != 2 || !strings.Contains(trigger[1], "workflow_dispatch:") {
		t.Fatalf("工作流应能手动触发：\n%s", string(raw))
	}
	for _, not := range []string{"push:", "pull_request:"} {
		if strings.Contains(trigger[1], not) {
			t.Errorf("工作流不应有 %s", not)
		}
	}
	cron := regexp.MustCompile(`(?m)^\s*-?\s*cron:\s*'(\d{1,2}) ([^' ]+) \* \* \*'\s*$`).FindStringSubmatch(trigger[1])
	if len(cron) != 3 {
		t.Fatalf("工作流应定时触发（cron 的日、月、星期三项都是 *）：\n%s", trigger[1])
	}
	if cron[1] == "0" {
		t.Errorf("定时的时刻不应写在整点（整点前后负载高），现在是 %s 分", cron[1])
	}
	// 定时的运行按天判断，所以一天里多触发几次（某一次没有触发时，后面的几次补上），四件事都已经运行过的那几次很快结束。
	// 第一次触发不早于世界时 4 点：npm 的下载量在世界时零点以后才更新。
	if hours := cronHours(cron[2]); len(hours) < 3 || hours[0] < 4 {
		t.Errorf("一天里应定时触发多次，第一次不早于世界时 4 点；小时一项现在是 %s（即 %v）", cron[2], hours)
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
	// 制品仓的令牌只交给采集那一步。
	for _, s := range wf.Jobs["package"].Steps {
		if s.ID != "collect" && strings.Contains(s.Run+" "+fmt.Sprint(s.Env), "secrets.") {
			t.Errorf("「%s」这一步不该带机密：%s", s.Name, s.If)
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
	// 采集那一步的最后一个参数：定时的运行写成「-」（按天判断），手动运行是输入 jobs。
	if run := byName("package", "采集").Run; !strings.Contains(run, `"${{ github.event_name == 'schedule' && '-' || inputs.jobs }}"`) {
		t.Errorf("采集那一步在定时的运行里应把「-」交给 collect.sh（按天判断）：\n%s", run)
	}
	// 步骤的次序：恢复状态在准备环境以前，准备环境在采集以前，存状态在采集以后、生成数据包以前，存缓存在倒数第二，
	// 最后是「令牌失效时这一次运行以失败结束」——它要在状态存进缓存以后才让这一次运行失败。
	var order []string
	for _, s := range wf.Jobs["package"].Steps {
		order = append(order, s.Name)
	}
	at := func(prefix string) int {
		for i, n := range order {
			if strings.HasPrefix(n, prefix) {
				return i
			}
		}
		t.Fatalf("没有以「%s」开头的一步：%v", prefix, order)
		return -1
	}
	if !(at("取缓存里的状态") < at("恢复状态") && at("恢复状态") < at("准备环境") && at("准备环境") < at("采集") &&
		at("采集") < at("存状态") && at("存状态") < at("生成数据包") && at("生成数据包") < at("判断") &&
		at("判断") < at("把状态存进缓存") && at("把状态存进缓存") == len(order)-2 && at("令牌失效时") == len(order)-1) {
		t.Errorf("步骤的次序不对：%v", order)
	}
	// 「令牌失效时这一次运行以失败结束」只在制品仓的认证失败的那一次运行里运行（看采集那一步的输出 token_failed）。
	if s := byName("package", "令牌失效时"); s.Run == "" || s.If != "steps.collect.outputs.token_failed == 'true'" {
		t.Errorf("「%s」这一步应只在 token_failed 为 true 时运行：条件 %q", s.Name, s.If)
	}
	// 取缓存与存缓存写的是同一个路径：actions/cache 按存的时候的绝对路径把文件放回去，两边不同时取回来的文件
	// 不在「恢复状态」那一步找的目录里，每一次运行都会按冷启动处理（2026-12-24 实际运行时遇到）。
	restorePath, savePath := byName("package", "取缓存里的状态").With["path"], byName("package", "把状态存进缓存").With["path"]
	if restorePath == "" || restorePath != savePath {
		t.Errorf("取缓存与存缓存应写同一个路径：取 %q，存 %q", restorePath, savePath)
	}
	if rel := strings.TrimPrefix(savePath, "${{ runner.temp }}"); !strings.Contains(byName("package", "恢复状态").Run, "-s \"$RUNNER_TEMP"+rel+"\"") {
		t.Errorf("「恢复状态」那一步应在取缓存的路径（%s）上找缓存里的状态", savePath)
	}
	// 制品仓的令牌只交给 registry 与 support（collect.sh 核对）；GITHUB_API_TOKEN 只交给采集那一步，权限仍是只读。
	if collect := byName("package", "采集").Env; collect["GITHUB_API_TOKEN"] != "${{ github.token }}" || collect["CNB_REGISTRY_TOKEN"] != "${{ secrets.CNB_REGISTRY_TOKEN }}" {
		t.Errorf("采集那一步应带 GITHUB_API_TOKEN 与制品仓的令牌：%v", collect)
	}
	for _, s := range wf.Jobs["package"].Steps {
		if s.ID != "collect" && s.Env["GITHUB_API_TOKEN"] != "" {
			t.Errorf("「%s」这一步不该带 GITHUB_API_TOKEN", s.Name)
		}
	}

	work := t.TempDir()
	slash := func(p string) string { return filepath.ToSlash(p) }
	temp := slash(filepath.Join(work, "runner-temp"))
	state := slash(filepath.Join(work, "state"))
	// 模拟 Actions 的缓存：里面只有最近一次存的状态包。
	cacheStore := filepath.Join(work, "state-cache")
	for _, d := range []string{filepath.Join(work, "runner-temp", "data"), filepath.Join(work, "runner-temp", "out"), work + "/state", cacheStore} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 库由采集那一步写出；这里不跑采集，每轮直接往数据目录里放一个带固定数据的库（恢复状态取回的库会被它替换掉）。
	seedDir := filepath.Join(work, "seed")
	if err := os.MkdirAll(seedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	seedDB := filepath.Join(seedDir, "artifacts.db")
	st, err := store.Open(seedDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	seed(t, st.DB())
	if err := store.Checkpoint(st.DB()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "brew-manifest.json"), []byte("{\"count\":12}\n"), 0o644); err != nil {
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
	nowEpoch, runID, jobsInput, eventName := "", "", "", "workflow_dispatch"
	log := slash(filepath.Join(work, "gh.log"))
	outputsFile := filepath.Join(work, "outputs")
	summary := filepath.Join(work, "summary.md")
	// outputs 记各个步骤写到输出文件里的项，键是「步骤的 id.项名」。输出文件是各个步骤接着写的，
	// 所以每一步跑完只读它新加在末尾的那几行（GitHub 的做法：一步的输出是它自己写的那几行）。
	outputs := map[string]string{}
	outputEnd := 0
	readOutputs := func(id string) {
		b, _ := os.ReadFile(outputsFile)
		added := string(b)
		if len(added) >= outputEnd {
			added = added[outputEnd:]
		}
		outputEnd = len(b)
		for _, line := range strings.Split(strings.TrimSpace(added), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if ok {
				outputs[id+"."+k] = v
			}
		}
	}
	// resolve 把工作流里的表达式按这一轮的情形代入：步骤的输出、运行编号、运行机的临时目录。
	resolve := func(s string) string {
		s = regexp.MustCompile(`\$\{\{ steps\.(\w+)\.outputs\.(\w+) \}\}`).ReplaceAllStringFunc(s, func(m string) string {
			parts := regexp.MustCompile(`\w+`).FindAllString(m, -1)
			return outputs[parts[1]+"."+parts[3]]
		})
		s = strings.ReplaceAll(s, "${{ github.run_id }}", runID)
		s = strings.ReplaceAll(s, "${{ github.event_name }}", eventName)
		// 采集那一步的最后一个参数：定时的运行是「-」，手动运行是输入 jobs。
		jobsArg := jobsInput
		if eventName == "schedule" {
			jobsArg = "-"
		}
		s = strings.ReplaceAll(s, "${{ github.event_name == 'schedule' && '-' || inputs.jobs }}", jobsArg)
		s = strings.ReplaceAll(s, "${{ inputs.jobs }}", jobsInput)
		return strings.ReplaceAll(s, "${{ runner.temp }}", temp)
	}

	// runStep 按 GitHub 的做法跑一步的脚本（bash，出错即停、管道里出错也算）。工作流里 env 下的表达式按这一轮的情形代入。
	runStep := func(s step, tag string) (int, string) {
		t.Helper()
		env := append(os.Environ(),
			"PATH="+bashPath(bin, filepath.Join(runtime.GOROOT(), "bin"), usrBin),
			"RUNNER_TEMP="+temp, "GITHUB_REPOSITORY="+testOptions().Repository, "GITHUB_SHA="+strings.Repeat("cd", 20),
			"GITHUB_RUN_ID="+runID, "GITHUB_OUTPUT="+slash(outputsFile), "GITHUB_STEP_SUMMARY="+slash(summary),
			"GH_TOKEN=x", "GH_FAKE_LOG="+log, "GH_FAKE_STATE="+state, "FAKE_NOW="+nowEpoch, "TZ=UTC")
		for k, v := range s.Env {
			v = strings.ReplaceAll(v, "${{ github.token }}", "x")
			v = strings.ReplaceAll(v, "${{ secrets.CNB_REGISTRY_TOKEN }}", "x")
			v = strings.ReplaceAll(v, "${{ needs.package.outputs.tag }}", tag)
			env = append(env, k+"="+resolve(v))
		}
		cmd := exec.Command(bash, "-e", "-o", "pipefail", "-c", resolve(s.Run))
		cmd.Dir = root
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		readOutputs(s.ID)
		return code, string(out)
	}
	cached := filepath.Join(cacheStore, "state.tar.gz")
	// round 跑一轮（相当于一次新的运行，运行机临时的目录是新的）。cacheHit：这一轮取缓存里的状态时取到了没有
	// （Actions 的缓存可能已经被清掉）。采集那一步不跑：走到它时把带固定数据的库放进数据目录，并照 collect.sh 的做法写出
	// 它的输出结果；tokenFailed 为真时写成制品仓的认证失败（collect.sh 那时输出 token_failed=true），这一轮在存进缓存以后
	// 由「令牌失效时这一次运行以失败结束」那一步以 1 退出，这一次运行记为失败。
	round := func(name string, at time.Time, cacheHit, tokenFailed bool) (tag string, publish bool) {
		t.Helper()
		nowEpoch = strconv.FormatInt(at.Unix(), 10)
		runID = "run-" + strconv.FormatInt(at.Unix(), 10)
		for _, d := range []string{"out", "handover", "data", "cache"} {
			if err := os.RemoveAll(filepath.Join(work, "runner-temp", d)); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(work, "runner-temp", d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(outputsFile, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		// 每一轮是一次新的运行：运行的摘要也是新的。
		if err := os.WriteFile(summary, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		outputs, outputEnd = map[string]string{}, 0
		if _, err := os.Stat(filepath.Join(work, "runner-temp", "bin", "ohpcd-artifacts"+exeSuffix())); err != nil {
			if code, out := runStep(byName("package", "编程序"), tag); code != 0 {
				t.Fatalf("%s：「编程序」这一步以 %d 退出：\n%s", name, code, out)
			}
		}
		for _, s := range wf.Jobs["package"].Steps {
			switch {
			case strings.HasPrefix(s.Name, "编程序"):
			case strings.HasPrefix(s.Name, "取缓存里的状态"):
				// 动作不跑：取到了缓存里的状态时，照动作的做法把它放回存的时候的路径（这一步写的路径与存的相同）。
				if cacheHit {
					target := filepath.Join(work, "runner-temp", filepath.FromSlash(strings.TrimPrefix(resolve(s.With["path"]), temp)))
					if b, err := os.ReadFile(cached); err == nil {
						if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(target, b, 0o644); err != nil {
							t.Fatal(err)
						}
					}
				}
			case strings.HasPrefix(s.Name, "准备环境"):
				// 这一步要联网装 Conan：这里不跑，脚本由 TestEnvScript 核对。以后的步骤现在还不依赖它写出的东西。
			case strings.HasPrefix(s.Name, "采集"):
				// 采集那一步不跑（它要联网）：这里直接放进带固定数据的库与 registry 的输出，当作采集已经做过，
				// 再照 collect.sh 的做法写出这一步的输出结果。
				b, err := os.ReadFile(seedDB)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(work, "runner-temp", "data", "artifacts.db"), b, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(work, "runner-temp", "data", "brew-manifest.json"), []byte("{\"count\":12}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(work, "runner-temp", "out", "registry.json"), []byte(`{"registries":[]}`), 0o644); err != nil {
					t.Fatal(err)
				}
				token := "false"
				if tokenFailed {
					token = "true"
				}
				if err := os.WriteFile(outputsFile, []byte("jobs=registry,conan,support,brew\ntoken_failed="+token+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				readOutputs("collect")
			case strings.HasPrefix(s.Name, "把状态存进缓存"):
				// 动作不跑：前面的步骤都成功时才走到这里，把这一轮存的状态包当作缓存里的那一份。
				b, err := os.ReadFile(filepath.Join(work, "runner-temp", "out", "state.tar.gz"))
				if err != nil {
					t.Fatalf("%s：这一轮没有存状态：%v", name, err)
				}
				if err := os.WriteFile(cached, b, 0o644); err != nil {
					t.Fatal(err)
				}
			case strings.HasPrefix(s.Name, "令牌失效时"):
				// 这一步只在制品仓的认证失败的那一轮运行（条件在 if 里，上面核对过）：它往运行的摘要里写明原因，以 1 退出，
				// 这一次运行记为失败。别的轮次里它不运行。
				if !tokenFailed {
					continue
				}
				if code, out := runStep(s, tag); code != 1 {
					t.Errorf("%s：「%s」这一步应以 1 退出（这一次运行记为失败），实际以 %d 退出：\n%s", name, s.Name, code, out)
				}
			case s.Run == "":
			default:
				// 步骤上写着「制品仓的认证失败时不运行」的那一步，在 tokenFailed 的那一轮跳过。
				if tokenFailed && s.If == "steps.collect.outputs.token_failed != 'true'" {
					continue
				}
				if code, out := runStep(s, tag); code != 0 {
					t.Fatalf("%s：「%s」这一步以 %d 退出：\n%s", name, s.Name, code, out)
				}
			}
		}
		tag, publish = outputs["package.tag"], outputs["decide.publish"] == "true"
		// 制品仓的认证失败时生成数据包的那一步不运行，也就没有定这一期的标签。
		if !tokenFailed && !regexp.MustCompile(`^catalog-\d{8}-\d{4}$`).MatchString(tag) {
			t.Fatalf("%s：这一期的标签不对：%q", name, tag)
		}
		// 制品仓的认证没有失败的轮次里，「令牌失效时…」那一步不运行，运行的摘要里没有它写的那一句。
		if !tokenFailed {
			if b, _ := os.ReadFile(summary); strings.Contains(string(b), "这一次运行以失败结束") {
				t.Errorf("%s：制品仓的认证没有失败，运行的摘要里不应写「这一次运行以失败结束」：%s", name, b)
			}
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
	// manifestOf 读这一轮生成的数据包的说明文件。
	manifestOf := func() string {
		b, err := os.ReadFile(filepath.Join(work, "runner-temp", "out", "package", ManifestName))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// 第一轮：仓库里还没有 Release，缓存里也没有状态——按冷启动处理；建第一期，Release 里带着状态附件。
	start := time.Date(2026, 12, 23, 10, 1, 0, 0, time.UTC)
	tag1, publish := round("第一轮", start, false, false)
	if !publish || tags() != tag1 {
		t.Fatalf("第一轮应建第一期（%s）；仓库里的 Release：%s", tag1, tags())
	}
	if tag1 != "catalog-20261223-1001" {
		t.Errorf("标签应按这一轮的时间写成 catalog-<日期>-<时分>：%s", tag1)
	}
	if meta, _ := os.ReadFile(filepath.Join(work, "state", tag1, "meta")); !strings.HasPrefix(string(meta), "published ") {
		t.Fatalf("第一期应是已发布的：%s", meta)
	}
	if s := summaryText(); !strings.Contains(s, "结论：通过") || !strings.Contains(s, "已发布："+tag1) || !strings.Contains(s, "建第一期") ||
		!strings.Contains(s, "按冷启动处理") || !strings.Contains(s, "已存") {
		t.Errorf("运行记录的摘要不对：\n%s", s)
	}
	if m := manifestOf(); !strings.Contains(m, `"cold_start": true`) || !strings.Contains(m, `"state": {`) {
		t.Errorf("第一轮的说明文件应写明冷启动、带状态附件：%s", m)
	}
	if b, err := os.ReadFile(filepath.Join(work, "state", tag1, StateName)); err != nil || len(b) == 0 {
		t.Errorf("第一期的 Release 里应有状态附件：%v", err)
	}
	if _, err := os.Stat(cached); err != nil {
		t.Fatalf("第一轮成功以后缓存里应有状态包：%v", err)
	}

	// 第二轮：数据没有变，不建；状态取自缓存，不是冷启动。
	if tag, publish := round("第二轮", start.Add(10*time.Minute), true, false); publish || tags() != tag1 {
		t.Fatalf("第二轮数据没有变化，不应建 Release（%s）；仓库里的 Release：%s", tag, tags())
	}
	if s := summaryText(); !strings.Contains(s, "这一期不建 Release——主数据没有变化") || !strings.Contains(s, "取回了缓存里的状态") {
		t.Errorf("运行记录的摘要里要写明不建的原因与状态的来源：\n%s", s)
	}
	if m := manifestOf(); !strings.Contains(m, `"cold_start": false`) {
		t.Errorf("第二轮取回了状态，说明文件里应不是冷启动：%s", m)
	}

	// 第二轮之二：缓存里的状态包坏了（截掉一半）——丢开它，改取上一期 Release 里的。
	good, _ := os.ReadFile(cached)
	badBytes := good[:len(good)/2]
	if err := os.WriteFile(cached, badBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, publish := round("第二轮之二", start.Add(15*time.Minute), true, false); publish || tags() != tag1 {
		t.Fatalf("缓存里的状态坏了时改取 Release 里的状态，数据没有变化，不应建 Release；仓库里的 Release：%s", tags())
	}
	if s := summaryText(); !strings.Contains(s, "缓存里的状态核对不过") || !strings.Contains(s, "取回了上一期 Release（"+tag1+"）里的状态附件") ||
		strings.Contains(s, "按冷启动处理") {
		t.Errorf("缓存里的状态坏了时应写明改取 Release 里的：%s", s)
	}

	// 第三轮：主数据变了，缓存已被清掉——从上一期 Release 取回状态，建第二期；第一期在保留期以内，留着。
	if _, err := st.DB().Exec(`UPDATE py_packages SET summary = '又改了' WHERE name = 'numpy'`); err != nil {
		t.Fatal(err)
	}
	if err := store.Checkpoint(st.DB()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cached); err != nil {
		t.Fatal(err)
	}
	tag3, publish := round("第三轮", start.Add(20*time.Minute), false, false)
	if !publish || tags() != fmt.Sprintf("%s %s", tag1, tag3) {
		t.Fatalf("第三轮主数据变了，应建第二期（%s）；仓库里的 Release：%s", tag3, tags())
	}
	if s := summaryText(); !strings.Contains(s, "取回了上一期 Release（"+tag1+"）里的状态附件") {
		t.Errorf("第三轮应从 Release 里取回状态：%s", s)
	}
	if m := manifestOf(); !strings.Contains(m, `"cold_start": false`) {
		t.Errorf("第三轮取回了状态，说明文件里应不是冷启动：%s", m)
	}

	// 第三轮之一：再运行一轮（定时的运行里什么都不采集时就是这样的运行），数据仍然没有变——不建，只保存状态。
	// 只看主数据有没有变化、不看距上一期过了多久，是 2026-12-25 起的规则；这里判断用的是真实的时间，
	// 「过了很久也不建」由 TestDecidePublishComparesMainDataOnly 与 TestDecidePublishWithBuiltPackages 核对。
	if tag, publish := round("第三轮之一", start.Add(7*time.Hour), true, false); publish || tags() != fmt.Sprintf("%s %s", tag1, tag3) {
		t.Fatalf("数据没有变化时，距上一期过了 7 小时也不应建 Release（%s）；仓库里的 Release：%s", tag, tags())
	}
	if s := summaryText(); !strings.Contains(s, "这一期不建 Release——主数据没有变化") {
		t.Errorf("运行记录的摘要里要写明因为主数据没有变化而不建：\n%s", s)
	}

	// 令牌不可用的一轮：制品仓的认证失败（令牌没有配置、已过期或不正确）。采集那一步输出 token_failed=true：不生成数据包、
	// 不建 Release；状态照常保存、存进缓存，仓库里的 Release 不变（《设计》第 6 节）。存进缓存以后，这个作业的最后一步
	// 往运行的摘要里写明原因并以 1 退出：这一次运行记为失败——网站按「最近一次成功的运行距今多久」判断流水线停了没有
	// （《网站取用任务 约定》第 5 版第 7 节），这一次运行显示为成功时令牌失效就发现不了。
	before, _ := os.ReadFile(cached)
	if _, publish := round("令牌不可用的一轮", start.Add(22*time.Minute), true, true); publish || tags() != fmt.Sprintf("%s %s", tag1, tag3) {
		t.Fatalf("制品仓的认证失败时不应建 Release；仓库里的 Release：%s", tags())
	}
	if s := summaryText(); !strings.Contains(s, "这一期不建 Release：制品仓的包清单没有取到") || strings.Contains(s, "数据包（") {
		t.Errorf("运行记录的摘要里应写明因为制品仓的认证失败不建 Release，并且没有生成数据包：\n%s", s)
	}
	if s := summaryText(); !strings.Contains(s, "这一次运行以失败结束：制品仓的认证失败") || !strings.Contains(s, "没有生成数据包，这一期不建 Release") ||
		!strings.Contains(s, "状态已经保存并存进缓存") || !strings.Contains(s, "更换令牌以后的下一次运行照常") {
		t.Errorf("运行记录的摘要里应写明这一次运行以失败结束的原因（制品仓的包清单没有取到、没有生成数据包、不建 Release、状态已经存进缓存）：\n%s", s)
	}
	if _, err := os.Stat(filepath.Join(work, "runner-temp", "out", "package")); err == nil {
		t.Error("制品仓的认证失败时不应生成数据包")
	}
	if after, _ := os.ReadFile(cached); bytes.Equal(before, after) {
		t.Error("制品仓的认证失败时状态仍应保存并存进缓存")
	}

	// 第三轮之二：上一期 Release 里的状态附件坏了（已发布的 Release 里有损坏的东西）：取上一期那一步停下，不按冷启动处理。
	releaseState := filepath.Join(work, "state", tag3, StateName)
	b, err := os.ReadFile(releaseState)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 0x5a
	if err := os.WriteFile(releaseState, b, 0o644); err != nil {
		t.Fatal(err)
	}
	nowEpoch = strconv.FormatInt(start.Add(25*time.Minute).Unix(), 10)
	runID = "run-broken"
	if err := os.WriteFile(outputsFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(summary, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	outputs, outputEnd = map[string]string{}, 0
	// 这一步在新的运行里跑：上一期下载到的目录要是新的。
	if err := os.RemoveAll(filepath.Join(work, "runner-temp", "out", "previous")); err != nil {
		t.Fatal(err)
	}
	// 停下的说明写明是哪一期（标签）、哪一道核对没有过，运行记录的摘要里也有；不写出文件里的内容。
	stopped := "上一期（" + tag3 + "）里的状态附件核对不过，这一次运行停下"
	if code, out := runStep(byName("package", "取上一期的说明文件、校验文件与状态附件"), ""); code == 0 ||
		!strings.Contains(out, "SHA-256 与说明文件里记的不同") || !strings.Contains(out, stopped) ||
		!strings.Contains(out, "没有过的核对：\n问题：state.tar.gz：SHA-256 与说明文件里记的不同") {
		t.Errorf("上一期的状态附件坏了时那一步应停下，并写明是哪一期、哪一道核对没有过：退出码 %d\n%s", code, out)
	}
	if s := summaryText(); !strings.Contains(s, stopped) || !strings.Contains(s, "问题：state.tar.gz：SHA-256 与说明文件里记的不同") {
		t.Errorf("运行记录的摘要里应写明是哪一期、哪一道核对没有过：\n%s", s)
	}
}

// exeSuffix 是这台机器上程序名的后缀。
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// cronHours 把 cron 的小时一项（「a」、「a,b」、「a-b」或「a-b/步长」）展开成小时数，从小到大。
func cronHours(field string) []int {
	var out []int
	for _, part := range strings.Split(field, ",") {
		step := 1
		if i := strings.Index(part, "/"); i >= 0 {
			step, _ = strconv.Atoi(part[i+1:])
			part = part[:i]
		}
		lo, hi := 0, 23
		if i := strings.Index(part, "-"); i >= 0 {
			lo, _ = strconv.Atoi(part[:i])
			hi, _ = strconv.Atoi(part[i+1:])
		} else if part != "*" {
			lo, _ = strconv.Atoi(part)
			hi = lo
		}
		for h := lo; h <= hi && step > 0; h += step {
			out = append(out, h)
		}
	}
	return out
}
