package jobs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 这几条测试用的是真的运行命令的做法（defaultRunner），运行的是测试程序自己。
// 测试里换上去的假做法都会直接给出退出码，查不出「成功时退出码记错」这样的错误。

// TestRunnerHelperProcess 不是测试：被 TestDefaultRunner 当作要运行的命令。环境变量
// OHPCD_ARTIFACTS_RUNNER_HELPER 为 1 时，最后一个参数是退出码：0 正常结束，负数睡着不动，其余直接以它退出。
func TestRunnerHelperProcess(t *testing.T) {
	if os.Getenv("OHPCD_ARTIFACTS_RUNNER_HELPER") != "1" {
		return
	}
	code, _ := strconv.Atoi(os.Args[len(os.Args)-1])
	if os.Getenv("OHPCD_ARTIFACTS_RUNNER_HELPER_CWD") == "1" {
		wd, _ := os.Getwd()
		os.Stdout.WriteString(wd + "\n")
		return
	}
	os.Stdout.WriteString("out\n")
	os.Stderr.WriteString("err\n")
	if code < 0 {
		time.Sleep(30 * time.Second)
		return
	}
	if code != 0 {
		os.Exit(code)
	}
}

func helperCommand(t *testing.T, exitCode string) []string {
	t.Helper()
	t.Setenv("OHPCD_ARTIFACTS_RUNNER_HELPER", "1")
	return []string{os.Args[0], "-test.run=^TestRunnerHelperProcess$", "--", exitCode}
}

func TestDefaultRunnerSuccessIsExitCodeZero(t *testing.T) {
	// 2026-12-21 在测试机上第一次试运行：brew 的克隆成功了，却因为成功时退出码留成 -1 被当成失败。
	res := defaultRunner(helperCommand(t, "0"), time.Minute)
	if res.ExitCode != 0 || res.TimedOut || res.NotFound {
		t.Fatalf("成功的命令应当是退出码 0: %+v", res)
	}
	if !strings.Contains(res.Stdout, "out") || !strings.Contains(res.Stderr, "err") {
		t.Fatalf("标准输出与标准错误没有分别收下: %q %q", res.Stdout, res.Stderr)
	}
	if got := commandFailure(res); got != "退出码 0" {
		t.Fatalf("commandFailure 对成功的命令说明不对: %q", got)
	}
}

func TestDefaultRunnerNonZeroExit(t *testing.T) {
	res := defaultRunner(helperCommand(t, "3"), time.Minute)
	if res.ExitCode != 3 || res.TimedOut || res.NotFound {
		t.Fatalf("以 3 退出的命令: %+v", res)
	}
	if got := commandFailure(res); got != "退出码 3" {
		t.Fatalf("commandFailure: %q", got)
	}
}

func TestDefaultRunnerTimeout(t *testing.T) {
	res := defaultRunner(helperCommand(t, "-1"), time.Second)
	if !res.TimedOut || res.ExitCode != -1 {
		t.Fatalf("到了时间的命令: %+v", res)
	}
	if got := commandFailure(res); got != "到了时间没有结束" {
		t.Fatalf("commandFailure: %q", got)
	}
}

func TestDefaultRunnerNotFound(t *testing.T) {
	res := defaultRunner([]string{"ohpcd-artifacts-no-such-command-9f3a"}, time.Minute)
	if !res.NotFound || res.ExitCode != -1 || res.TimedOut {
		t.Fatalf("找不到的命令: %+v", res)
	}
	if got := commandFailure(res); got != "找不到命令" {
		t.Fatalf("commandFailure: %q", got)
	}
}

// 运行命令行时所在的工作目录是数据目录，不是启动程序时的当前目录（Conan 2 从当前目录往上找工作区文件，
// 当前目录读不到时直接出错）；没有设置时才是程序自己的当前目录。
func TestDefaultRunnerRunsInCommandWorkDir(t *testing.T) {
	t.Setenv("OHPCD_ARTIFACTS_RUNNER_HELPER", "1")
	t.Setenv("OHPCD_ARTIFACTS_RUNNER_HELPER_CWD", "1")
	cmd := []string{os.Args[0], "-test.run=^TestRunnerHelperProcess$", "--", "0"}
	wd, _ := os.Getwd()
	if res := defaultRunner(cmd, time.Minute); !strings.Contains(res.Stdout, wd) {
		t.Fatalf("没有设置工作目录时应当在当前目录 %s 运行：%q", wd, res.Stdout)
	}
	dir := t.TempDir()
	SetCommandWorkDir(dir)
	t.Cleanup(func() { SetCommandWorkDir("") })
	if res := defaultRunner(cmd, time.Minute); !strings.Contains(res.Stdout, dir) {
		t.Fatalf("应当在 %s 运行：%q", dir, res.Stdout)
	}
	// 设置的目录不存在：退回当前目录，不让命令因为目录不对而运行不了。
	SetCommandWorkDir(filepath.Join(dir, "missing"))
	if res := defaultRunner(cmd, time.Minute); !strings.Contains(res.Stdout, wd) {
		t.Fatalf("目录不存在时应当在当前目录运行：%q", res.Stdout)
	}
}
