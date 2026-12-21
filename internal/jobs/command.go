package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// 这几件事要在本机调用命令行（conan、git、python3）。运行命令的做法集中在这里，测试时换成不调用命令行的实现。

// errCommandTimeout 表示命令到了时间还没有结束，被结束掉了。
var errCommandTimeout = errors.New("命令到了时间还没有结束")

// commandResult 是一条命令行跑完后的结果。
type commandResult struct {
	Stdout, Stderr string
	ExitCode       int  // 进程自己退出时的退出码；没有退出（到时间被结束、找不到命令）时为 -1
	TimedOut       bool // 到了时间还没有结束，被结束掉了
	NotFound       bool // 找不到命令
}

// commandRunner 运行一条命令行，分别收下标准输出与标准错误。
type commandRunner func(args []string, timeout time.Duration) commandResult

// commandWorkDir 是运行命令行时所在的工作目录（数据目录）。Conan 2 会从当前目录往上找工作区文件，
// 当前目录读不到时它直接出错（测试机第 2 步：脚本从 /root 启动、程序以 ohpcd 运行，conan 报
// Permission denied: '/root/conanws.yml'）；brew 与导出里的脚本都不看当前目录。没有设置、或设置的目录
// 不存在时，用程序自己的当前目录。
var commandWorkDir string

// SetCommandWorkDir 设置运行命令行时所在的工作目录。
func SetCommandWorkDir(dir string) { commandWorkDir = dir }

var defaultRunner commandRunner = func(args []string, timeout time.Duration) commandResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if commandWorkDir != "" {
		if info, err := os.Stat(commandWorkDir); err == nil && info.IsDir() {
			cmd.Dir = commandWorkDir
		}
	}
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := commandResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: -1}
	var ee *exec.ExitError
	switch {
	case err == nil:
		// 成功结束的命令退出码是 0。之前成功时退出码留成 -1，调用的地方都当成失败
		//（2026-12-21 在测试机上第一次试运行时发现：brew 的克隆成功了却报「clone 失败」）。
		res.ExitCode = 0
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode()
	}
	if ctx.Err() == context.DeadlineExceeded {
		// 进程是被结束的，不是自己退出的：退出码一律记 -1（Windows 上被结束时报告的是 1）。
		res.TimedOut = true
		res.ExitCode = -1
	}
	var notFound *exec.Error
	if errors.As(err, &notFound) {
		res.NotFound = true
	}
	return res
}

// commandFailure 用一句话说明一条命令为什么没有成功：到了时间、找不到命令，或者进程自己的退出码。
func commandFailure(res commandResult) string {
	switch {
	case res.TimedOut:
		return "到了时间没有结束"
	case res.NotFound:
		return "找不到命令"
	default:
		return fmt.Sprintf("退出码 %d", res.ExitCode)
	}
}
