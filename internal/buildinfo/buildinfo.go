// Package buildinfo 报告组件自己的版本与这一次运行的程序。
//
// Version 与 Commit 由编译时的链接参数写进来（go build -ldflags "-X …/buildinfo.Version=v1.2.3 -X …/buildinfo.Commit=<提交号>"）；
// 没有写时 Commit 从 Go 的编译信息里取（用 go build 直接编译、目录是一个 git 仓库时才有），都没有时是空。
package buildinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
)

var (
	Version string // 组件的标签（如 v1.2.3）；没有打过标签时是空
	Commit  string // 组件的提交号
)

// Current 报告组件的版本与提交号。
func Current() (version, commit string) {
	version, commit = strings.TrimSpace(Version), strings.TrimSpace(Commit)
	if commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					commit = s.Value
				}
			}
		}
	}
	return version, commit
}

// ProgramSHA256 是这一次运行的程序文件的 SHA-256（64 位小写的十六进制）。
func ProgramSHA256() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("取运行中的程序的位置: %w", err)
	}
	f, err := os.Open(exe)
	if err != nil {
		return "", fmt.Errorf("打开运行中的程序: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("读运行中的程序: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
