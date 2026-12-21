package jobs

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// 这几件事要在本机运行 git（导出时管理组件自己的检出）。命令的参数里从不带凭据：
// 推送时的令牌由 git 的凭据助手从环境变量里取（见 pushData）。

// gitx 在 dir 里运行一条 git 命令（dir 为空表示不改目录），返回标准输出。
// git 不与使用者交互：需要凭据而没有时直接失败。
func gitx(dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("git %s 没有成功（%v）：%s", gitLabel(args), err, snippet(stderr.String(), 300))
	}
	return stdout.String(), nil
}

// gitLabel 取命令的名字，写进错误与日志（例如 fetch、push）。
func gitLabel(args []string) string {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-C":
			i++
		case "-c":
			i++
		default:
			if !strings.HasPrefix(args[i], "-") {
				return args[i]
			}
		}
	}
	return "?"
}
