package jobs

import (
	"context"
	"errors"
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

var defaultRunner commandRunner = func(args []string, timeout time.Duration) commandResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := commandResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: -1}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		res.ExitCode = ee.ExitCode()
	}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
	}
	var notFound *exec.Error
	if errors.As(err, &notFound) {
		res.NotFound = true
	}
	return res
}
