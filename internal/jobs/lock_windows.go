//go:build windows

package jobs

import (
	"fmt"
	"os"
	"path/filepath"
)

// acquire 给一件事加锁：在 dir 下独占建一个锁文件，里面写着进程号。
// Windows 上没有整文件锁，用「文件已存在」表示有人在运行。运行被强行结束（没有走退出流程）时
// 锁文件会留下，下次运行会报「已有运行在进行」；确认没有运行之后删掉那个文件即可。
// 服务器都在 Linux 上，那里的实现用整文件锁，进程退出时自动释放。
func acquire(dir, job string) (release func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, job+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrAlreadyRunning, job)
		}
		return nil, err
	}
	fmt.Fprintf(f, "%d\n", os.Getpid())
	f.Close()
	return func() { os.Remove(path) }, nil
}

// processAlive 报告进程号 pid 的进程是不是还在。Windows 上打开不存在的进程会失败，以此判断。
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
