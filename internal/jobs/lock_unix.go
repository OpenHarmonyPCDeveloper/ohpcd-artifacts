//go:build unix

package jobs

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// acquire 给一件事加锁：在 dir 下建一个锁文件并整个锁住它。进程退出时锁自动释放。
func acquire(dir, job string) (release func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, job+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return nil, fmt.Errorf("%w: %s", ErrAlreadyRunning, job)
		}
		return nil, err
	}
	// 锁文件里记下进程号：lockHolderAlive 靠它判断拿着锁的进程是不是还在。
	pidText := []byte(strconv.Itoa(os.Getpid()) + "\n")
	if _, err := f.WriteAt(pidText, 0); err == nil {
		_ = f.Truncate(int64(len(pidText)))
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// processAlive 报告进程号 pid 的进程是不是还在。给别的用户的进程发信号会被拒绝，那也算还在。
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
