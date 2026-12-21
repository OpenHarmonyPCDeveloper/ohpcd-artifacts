package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

const brewJWSURL = "https://harmonybrew.atomgit.com/api/formula.jws.json"

// 生成脚本写出的清单（没有官方配方清单的条数）。
const brewManifest = `{"generated_at":"2026-12-21T00:00:00Z","formulas":[{"name":"zlib","version":"1.2.13"},{"name":"openssl","version":"3.2.1"}],"count":2}`

// brewFake 代替 brew 这件事用到的几个外部动作：命令行与取官方配方清单。
type brewFake struct {
	t         *testing.T
	repo      string
	out       string
	manifest  string // 生成脚本写出的清单
	head      string // git rev-parse 的返回值
	nextHead  string // git fetch 之后的提交
	gitFail   string // "clone" 或 "fetch"：让这一步失败
	lockStep  string // "fetch" 或 "reset"：让这一步因为锁（另一个程序正在改同一个检出）失败
	lockTimes int    // 因为锁失败几次
	lockSeen  int    // 已经因为锁失败了几次
	resetErr  string // 硬重置的报错（不是锁）
	genExit   int    // 生成脚本的退出码
	genOut    string // 生成脚本的标准输出
	genErr    string // 生成脚本的标准错误
	genHang   bool   // 生成脚本到时间没有结束
	jws       string // 官方配方清单的内容
	jwsErr    error  // 取官方配方清单时的错误
	fetches   int    // 取官方配方清单的次数
	calls     []string
}

func (f *brewFake) run(args []string, _ time.Duration) commandResult {
	f.calls = append(f.calls, strings.Join(args, " "))
	sub := ""
	if len(args) > 1 {
		sub = args[1]
	}
	if sub == "-C" {
		sub = args[3]
	}
	switch {
	case args[0] == "git" && sub == "clone":
		if f.gitFail == "clone" {
			return commandResult{ExitCode: 128, Stderr: "fatal: 无法访问"}
		}
		if err := os.MkdirAll(filepath.Join(f.repo, ".git"), 0o755); err != nil {
			f.t.Fatal(err)
		}
		f.head = "abc1234"
		return commandResult{}
	case args[0] == "git" && sub == "rev-parse":
		return commandResult{Stdout: f.head + "\n"}
	case args[0] == "git" && sub == "fetch":
		if f.gitFail == "fetch" {
			return commandResult{ExitCode: 128, Stderr: "fatal: 网络不通"}
		}
		if f.lockFail("fetch") {
			return commandResult{ExitCode: 1, Stderr: "error: cannot lock ref 'refs/remotes/origin/main': " +
				"Unable to create '/opt/ohpcd-brew/.git/refs/remotes/origin/main.lock': File exists."}
		}
		f.head = f.nextHead
		return commandResult{}
	case args[0] == "git" && sub == "reset":
		if f.lockFail("reset") {
			return commandResult{ExitCode: 128, Stderr: "fatal: Unable to create '/opt/ohpcd-brew/.git/index.lock': File exists."}
		}
		if f.resetErr != "" {
			return commandResult{ExitCode: 128, Stderr: f.resetErr}
		}
		return commandResult{}
	case args[0] == "python3":
		want := []string{"python3", filepath.Join(f.repo, "tools/gen_manifest.py"), "--out", f.out}
		if !reflect.DeepEqual(args, want) {
			f.t.Errorf("生成脚本的参数：得到 %v，要是 %v", args, want)
		}
		if f.genHang {
			return commandResult{ExitCode: -1, TimedOut: true}
		}
		if f.genExit != 0 && f.genExit != 2 {
			return commandResult{ExitCode: f.genExit, Stderr: f.genErr}
		}
		if err := os.WriteFile(f.out, []byte(f.manifest), 0o644); err != nil {
			f.t.Fatal(err)
		}
		return commandResult{ExitCode: f.genExit, Stdout: f.genOut, Stderr: f.genErr}
	}
	f.t.Errorf("没有料到的命令：%v", args)
	return commandResult{}
}

func (f *brewFake) fetch(url string, timeout time.Duration) ([]byte, error) {
	f.fetches++
	if url != brewJWSURL {
		f.t.Errorf("取官方配方清单的地址：得到 %s", url)
	}
	if timeout != 7*time.Second {
		f.t.Errorf("取官方配方清单的超时：得到 %v", timeout)
	}
	if f.jwsErr != nil {
		return nil, f.jwsErr
	}
	return []byte(f.jws), nil
}

// lockFail 让取回或硬重置因为锁失败，最多 lockTimes 次（报错照 2026-12-21 用 git 2.46 核实到的原文）。
func (f *brewFake) lockFail(step string) bool {
	if f.lockStep == step && f.lockSeen < f.lockTimes {
		f.lockSeen++
		return true
	}
	return false
}

// waitRecorder 代替「遇到锁以后的等待」：record 记下等了几次、每次多久，不真的等。
type waitRecorder struct {
	n     int
	total time.Duration
}

func (w *waitRecorder) record(_ context.Context, d time.Duration) error {
	w.n++
	w.total += d
	return nil
}

func newBrew(t *testing.T) (config.Config, *brewFake, Paths) {
	dir := t.TempDir()
	f := &brewFake{
		t:        t,
		repo:     filepath.Join(dir, "brew"),
		out:      filepath.Join(dir, "brew-manifest.json"),
		nextHead: "abc1234",
		manifest: brewManifest,
		genOut:   "generated 12 formulas",
		jws:      `{"payload":"[{\"name\":\"a\"},{\"name\":\"b\"}]", "signatures": []}`,
	}
	cfg := config.Config{}
	cfg.Brew.RepoURL = "https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git"
	cfg.Brew.RepoDir = f.repo
	cfg.Brew.OutPath = f.out
	cfg.Brew.GenScript = "tools/gen_manifest.py"
	cfg.Brew.Python = "python3"
	cfg.Brew.CoreJWSURL = brewJWSURL
	cfg.Brew.TimeoutSecs = 7
	paths := Paths{DataDir: filepath.Join(dir, "data"), RunDir: filepath.Join(dir, "run")}
	return cfg, f, paths
}

func runBrew(cfg config.Config, f *brewFake, paths Paths) (BrewReport, error) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return RunBrew(context.Background(), cfg, config.Secrets{}, paths, BrewOptions{Run: f.run, FetchJWS: f.fetch}, log)
}

// runBrewWith 像 runBrew，另外给出「遇到锁以后的等待」与停止请求。
func runBrewWith(ctx context.Context, cfg config.Config, f *brewFake, paths Paths,
	wait func(context.Context, time.Duration) error) (BrewReport, error) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return RunBrew(ctx, cfg, config.Secrets{}, paths, BrewOptions{Run: f.run, FetchJWS: f.fetch, Wait: wait}, log)
}

// hasRepo 让替身当作配方仓库已经检出：下一次运行走「取回并硬重置」，不克隆。
func hasRepo(t *testing.T, f *brewFake) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(f.repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.head = "abc1234"
}

// countCalls 数 commands 里有几条以 prefix 开头。
func countCalls(calls []string, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func readOut(t *testing.T, path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// 只生成、不推送时（设置里 export.push 为假）组件不是发布者：清单不写设置里的 out_path（网关读的文件），
// 写到数据目录里（架构会话第 22 条第二节第 1 点）。设置里推送时照旧写 out_path。
func TestRunBrewNoPushKeepsGatewayFileUnwritten(t *testing.T) {
	cfg, f, paths := newBrew(t)
	gateway := f.out // 设置里的 out_path：这里当作网关读的那个文件
	push := false
	cfg.Export.Push = &push
	f.out = filepath.Join(paths.DataDir, dataBrewManifestName)

	report, err := runBrew(cfg, f, paths)
	if err != nil {
		t.Fatal(err)
	}
	if report.Manifest != "generated 12 formulas" {
		t.Errorf("结果：%+v", report)
	}
	if _, err := os.Stat(gateway); !os.IsNotExist(err) {
		t.Errorf("不推送时不应写设置里的 out_path，检查 %s 得到 %v", gateway, err)
	}
	if got := readOut(t, f.out); !strings.Contains(got, `"name": "zlib"`) || !strings.Contains(got, `"core_formula_count": 2`) {
		t.Errorf("数据目录里的清单不对：%s", got)
	}

	// 设置里推送：写设置里的 out_path。
	cfg.Export.Push = nil
	f.out = gateway
	if _, err := runBrew(cfg, f, paths); err != nil {
		t.Fatal(err)
	}
	if got := readOut(t, gateway); !strings.Contains(got, `"name": "zlib"`) || !strings.Contains(got, `"core_formula_count": 2`) {
		t.Errorf("推送时 out_path 里的清单不对：%s", got)
	}
}

func TestRunBrew(t *testing.T) {
	cfg, f, paths := newBrew(t)

	// 第一次：克隆仓库、生成清单、写入官方配方清单的条数。
	report, err := runBrew(cfg, f, paths)
	if err != nil {
		t.Fatal(err)
	}
	if report.Git != "cloned" || report.Manifest != "generated 12 formulas" || report.Errors != 0 || report.CoreCount != "updated 2" {
		t.Errorf("第一次的结果：%+v", report)
	}
	withCount := `{
  "generated_at": "2026-12-21T00:00:00Z",
  "formulas": [
    {
      "name": "zlib",
      "version": "1.2.13"
    },
    {
      "name": "openssl",
      "version": "3.2.1"
    }
  ],
  "count": 2,
  "core_formula_count": 2
}`
	if got := readOut(t, f.out); got != withCount {
		t.Errorf("写回的清单：\n得到：\n%s\n要是：\n%s", got, withCount)
	}
	if _, err := os.Stat(strings.TrimSuffix(f.out, ".json") + ".tmp"); !os.IsNotExist(err) {
		t.Error("临时文件没有换成名正言顺的文件")
	}

	// 第二次：仓库已是最新；官方配方清单取不到。清单是重新生成的，里面没有上一次的条数，所以不写这一项。
	f.jwsErr = errors.New("连接超时")
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Fatal(err)
	}
	if report.Git != "up-to-date" || report.CoreCount != "skipped (no old value)" {
		t.Errorf("第二次的结果：%+v", report)
	}
	if got := readOut(t, f.out); got != brewManifest {
		t.Error("没有旧的条数、又取不到官方清单时文件应该是生成脚本的输出")
	}

	// 第三次：清单里带着条数（上一次写进去的）、这次取不到官方清单：保留原来的条数，文件不变。
	f.manifest = `{"count": 2, "core_formula_count": 5}`
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Fatal(err)
	}
	if report.CoreCount != "kept-old (5)" {
		t.Errorf("第三次的结果：%+v", report)
	}
	kept := readOut(t, f.out)
	if kept != f.manifest {
		t.Error("取不到官方配方清单时文件不应该变")
	}

	// 第四次：取回失败；有上一次的清单就沿用，不算失败，不再往下做。
	f.gitFail = "fetch"
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Errorf("取回失败时有旧清单不应该失败：%v", err)
	}
	if report.Git != "failed: fetch 失败（退出码 128）: fatal: 网络不通" || report.Manifest != "kept-old" || report.CoreCount != "" {
		t.Errorf("第四次的结果：%+v", report)
	}
	if got := readOut(t, f.out); got != kept {
		t.Error("取回失败时文件不应该变")
	}
	f.gitFail = ""

	// 第五次：生成脚本失败（退出码 1）；沿用旧的清单，不算失败，不再往下做。
	f.genExit, f.genErr = 1, "Traceback: 没有 tools"
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Errorf("生成脚本失败时有旧清单不应该失败：%v", err)
	}
	if report.Manifest != "kept-old (gen failed: Traceback: 没有 tools)" || report.CoreCount != "" {
		t.Errorf("第五次的结果：%+v", report)
	}
	if got := readOut(t, f.out); got != kept {
		t.Error("生成脚本失败时文件不应该变")
	}

	// 第六次：生成脚本以 2 退出、标准错误里有两行；算成功，两行都记下来。官方配方清单读不了，不写条数。
	f.manifest, f.genExit, f.genErr, f.jwsErr, f.jws = brewManifest, 2, "warn 1\nwarn 2", nil, "not json"
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors != 2 || report.CoreCount != "skipped (no old value)" {
		t.Errorf("第六次的结果：%+v", report)
	}
	if got := readOut(t, f.out); got != brewManifest {
		t.Error("官方配方清单读不了时文件应该是生成脚本的输出")
	}

	// 第七次：仓库有了新的提交，官方配方清单是空的。
	f.genExit, f.genErr, f.jws, f.nextHead = 0, "", `{"payload":"[]"}`, "def5678"
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Fatal(err)
	}
	if report.Git != "updated abc1234 -> def5678" || report.CoreCount != "updated 0" {
		t.Errorf("第七次的结果：%+v", report)
	}
	if got := readOut(t, f.out); !strings.HasSuffix(got, "\"core_formula_count\": 0\n}") {
		t.Errorf("第七次写回的清单：%s", got)
	}
	if _, err := os.Stat(f.out + ".tmp"); !os.IsNotExist(err) {
		t.Error("临时文件没有换成名正言顺的文件")
	}
}

func TestRunBrewFailures(t *testing.T) {
	cfg, f, paths := newBrew(t)

	// 克隆失败、又没有上一次的清单：这件事失败。
	f.gitFail = "clone"
	report, err := runBrew(cfg, f, paths)
	if err == nil || !strings.HasPrefix(report.Git, "failed: clone 失败（退出码 128）: fatal: 无法访问") {
		t.Errorf("克隆失败：得到 %v、%+v", err, report)
	}
	if _, err := os.Stat(f.out); !os.IsNotExist(err) {
		t.Error("没有生成清单时不应该有清单文件")
	}

	// 生成脚本失败、又没有上一次的清单：这件事失败。
	f.gitFail = ""
	f.genExit, f.genErr = 127, "python3: can't open file"
	report, err = runBrew(cfg, f, paths)
	if err == nil || !strings.Contains(err.Error(), "python3: can't open file") {
		t.Errorf("生成脚本失败：得到 %v、%+v", err, report)
	}
	if f.fetches != 0 {
		t.Errorf("生成脚本失败之后取了 %d 次官方配方清单", f.fetches)
	}

	// 生成脚本到时间没有结束：即使有上一次的清单，这件事也算失败。
	f.genExit, f.genErr, f.genHang = 0, "", true
	if err := os.WriteFile(f.out, []byte(brewManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = runBrew(cfg, f, paths)
	if !errors.Is(err, errCommandTimeout) {
		t.Errorf("生成脚本没有结束：得到 %v", err)
	}
}

// 硬重置这一步失败时按取回失败处理（架构会话第 24 条第二节）：不在更新以前的文件上运行生成脚本；
// 有上一次的清单就沿用，没有时这一次运行记成失败。
func TestRunBrewResetFailure(t *testing.T) {
	cfg, f, paths := newBrew(t)
	hasRepo(t, f)
	f.resetErr = "fatal: 无法写索引"

	// 没有上一次的清单：这件事失败，生成脚本没有运行，也没有清单文件。
	report, err := runBrew(cfg, f, paths)
	if err == nil || !strings.Contains(err.Error(), "reset 失败（退出码 128）: fatal: 无法写索引") {
		t.Errorf("硬重置失败：得到 %v、%+v", err, report)
	}
	if !strings.HasPrefix(report.Git, "failed: reset 失败（退出码 128）") {
		t.Errorf("硬重置失败时的结果：%+v", report)
	}
	if countCalls(f.calls, "python3 ") != 0 {
		t.Errorf("硬重置失败以后不该运行生成脚本：%v", f.calls)
	}
	if _, err := os.Stat(f.out); !os.IsNotExist(err) {
		t.Error("硬重置失败、又没有上一次的清单时不应该有清单文件")
	}

	// 有上一次的清单：沿用，不算失败，文件不变，生成脚本也没有运行。
	if err := os.WriteFile(f.out, []byte(brewManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	report, err = runBrew(cfg, f, paths)
	if err != nil {
		t.Errorf("硬重置失败时有旧清单不应该失败：%v", err)
	}
	if report.Git != "failed: reset 失败（退出码 128）: fatal: 无法写索引" || report.Manifest != "kept-old" || report.CoreCount != "" {
		t.Errorf("硬重置失败、有旧清单时的结果：%+v", report)
	}
	if countCalls(f.calls, "python3 ") != 0 {
		t.Errorf("硬重置失败以后不该运行生成脚本：%v", f.calls)
	}
	if got := readOut(t, f.out); got != brewManifest {
		t.Error("硬重置失败时文件不应该变")
	}
}

// 取回或硬重置因为锁失败时（另一个程序正在改同一个检出，例如接管前一天还在运行的旧采集程序）
// 等 30 秒把这两步再做一遍，只重试一次（架构会话第 24 条第二节）。
func TestRunBrewLockRetry(t *testing.T) {
	cfg, f, paths := newBrew(t)
	hasRepo(t, f)
	w := &waitRecorder{}
	fetches := "git -C " + f.repo + " fetch --quiet origin"

	// 取回遇到锁一次：等一次，重试成功。
	f.lockStep, f.lockTimes = "fetch", 1
	report, err := runBrewWith(context.Background(), cfg, f, paths, w.record)
	if err != nil || report.Git != "up-to-date" || report.Manifest != "generated 12 formulas" {
		t.Errorf("取回遇到锁一次：%v、%+v", err, report)
	}
	if w.n != 1 || w.total != 30*time.Second {
		t.Errorf("取回遇到锁一次时等了 %d 次、共 %v", w.n, w.total)
	}

	// 硬重置遇到锁一次：等一次，重试成功；新的提交是取回那一步已经取到的。
	f.lockStep, f.lockTimes, f.lockSeen, f.nextHead = "reset", 1, 0, "def5678"
	report, err = runBrewWith(context.Background(), cfg, f, paths, w.record)
	if err != nil || report.Git != "updated abc1234 -> def5678" || report.Manifest != "generated 12 formulas" {
		t.Errorf("硬重置遇到锁一次：%v、%+v", err, report)
	}
	if w.n != 2 || w.total != 60*time.Second {
		t.Errorf("硬重置遇到锁一次时共等了 %d 次、%v", w.n, w.total)
	}

	// 一直是锁：只重试一次，再失败就报告；有上一次的清单就沿用，生成脚本不运行。
	want := map[string]string{
		"fetch": "failed: fetch 失败（退出码 1）: error: cannot lock ref",
		"reset": "failed: reset 失败（退出码 128）: fatal: Unable to create",
	}
	for _, step := range []string{"fetch", "reset"} {
		f.lockStep, f.lockTimes, f.lockSeen, f.calls = step, 5, 0, nil
		report, err = runBrewWith(context.Background(), cfg, f, paths, w.record)
		if err != nil || !strings.HasPrefix(report.Git, want[step]) || report.Manifest != "kept-old" || report.CoreCount != "" {
			t.Errorf("%s 一直是锁：%v、%+v", step, err, report)
		}
		if f.lockSeen != 2 || countCalls(f.calls, "python3 ") != 0 {
			t.Errorf("%s 一直是锁：试了 %d 次，命令：%v", step, f.lockSeen, f.calls)
		}
	}
	if w.n != 4 || w.total != 120*time.Second {
		t.Errorf("一直是锁时共等了 %d 次、%v", w.n, w.total)
	}

	// 等待期间收到停止请求：不再重试，这一次运行按中断处理。
	ctx, cancel := context.WithCancel(context.Background())
	stopped := func(context.Context, time.Duration) error {
		cancel()
		return ctx.Err()
	}
	f.lockStep, f.lockTimes, f.lockSeen = "fetch", 5, 0
	if _, err := runBrewWith(ctx, cfg, f, paths, stopped); !errors.Is(err, context.Canceled) {
		t.Errorf("等待期间收到停止请求：得到 %v", err)
	}
	if f.lockSeen != 1 || w.n != 4 {
		t.Errorf("等待期间收到停止请求以后不该重试：试了 %d 次", f.lockSeen)
	}

	// 不是锁的失败（网络不通）不等、不重试。
	f.gitFail, f.lockStep, f.calls = "fetch", "", nil
	report, err = runBrewWith(context.Background(), cfg, f, paths, w.record)
	if err != nil || !strings.HasPrefix(report.Git, "failed: fetch 失败（退出码 128）: fatal: 网络不通") || report.Manifest != "kept-old" {
		t.Errorf("取回失败（不是锁）：%v、%+v", err, report)
	}
	if countCalls(f.calls, fetches) != 1 || w.n != 4 {
		t.Errorf("取回失败（不是锁）时取回了 %d 次、等了 %d 次", countCalls(f.calls, fetches), w.n-4)
	}

	// 一直是锁、又没有上一次的清单：这件事失败。
	if err := os.Remove(f.out); err != nil {
		t.Fatal(err)
	}
	f.gitFail, f.lockStep, f.lockTimes, f.lockSeen = "", "fetch", 5, 0
	if _, err := runBrewWith(context.Background(), cfg, f, paths, w.record); err == nil ||
		!strings.Contains(err.Error(), "fetch 失败（退出码 1）") {
		t.Errorf("一直是锁、又没有上一次的清单：得到 %v", err)
	}
	if f.lockSeen != 2 {
		t.Errorf("一直是锁、又没有上一次的清单时试了 %d 次", f.lockSeen)
	}
	if _, err := os.Stat(f.out); !os.IsNotExist(err) {
		t.Error("失败以后不应该有清单文件")
	}
}

func TestIsGitLockError(t *testing.T) {
	for _, msg := range []string{
		"fetch 失败（退出码 1）: error: cannot lock ref 'refs/remotes/origin/main': Unable to create '/opt/ohpcd-brew/.git/refs/remotes/origin/main.lock': File exists.",
		"reset 失败（退出码 128）: fatal: Unable to create '/opt/ohpcd-brew/.git/index.lock': File exists.",
	} {
		if !isGitLockError(msg) {
			t.Errorf("应该认出是锁：%s", msg)
		}
	}
	for _, msg := range []string{
		"fetch 失败（退出码 128）: fatal: 网络不通",
		"reset 失败（退出码 128）: fatal: 无法写索引",
		"reset 失败（退出码 128）: fatal: Unable to create '/opt/ohpcd-brew/.git/index.lock': Permission denied",
		"clone 失败（退出码 128）: fatal: 无法访问",
	} {
		if isGitLockError(msg) {
			t.Errorf("不应该当成锁：%s", msg)
		}
	}
}

func TestWaitForLock(t *testing.T) {
	started := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitForLock(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("已经停止时等待得到 %v", err)
	}
	if time.Since(started) > 5*time.Second {
		t.Error("已经停止时不应该等")
	}
	if err := waitForLock(context.Background(), 10*time.Millisecond); err != nil {
		t.Errorf("等到时间得到 %v", err)
	}
}
