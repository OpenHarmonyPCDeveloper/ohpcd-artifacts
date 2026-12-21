package jobs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// lockHolderAlive 报告拿着某一件事的锁的进程是不是还在。锁文件里记着拿到锁的进程的进程号。
// 锁文件里没有进程号、或者读不出来时没有办法判断，按「还在」回答：
// 把一次还在进行的运行说成已经中断，比反过来更糟。
func lockHolderAlive(dir, job string) bool {
	data, err := os.ReadFile(filepath.Join(dir, job+".lock"))
	if err != nil {
		return true
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return true
	}
	return processAlive(pid)
}
