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
	t        *testing.T
	repo     string
	out      string
	manifest string // 生成脚本写出的清单
	head     string // git rev-parse 的返回值
	nextHead string // git fetch 之后的提交
	gitFail  string // "clone" 或 "fetch"：让这一步失败
	genExit  int    // 生成脚本的退出码
	genOut   string // 生成脚本的标准输出
	genErr   string // 生成脚本的标准错误
	genHang  bool   // 生成脚本到时间没有结束
	jws      string // 官方配方清单的内容
	jwsErr   error  // 取官方配方清单时的错误
	fetches  int    // 取官方配方清单的次数
	calls    []string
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
		f.head = f.nextHead
		return commandResult{}
	case args[0] == "git" && sub == "reset":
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
