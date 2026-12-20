// Package wheel 解析制品仓里的文件名，并按数量口径算出一个文件覆盖哪些 Python 运行时版本。
//
// wheel 的文件名遵守 PEP 427：{分发包名}-{版本}(-{编译标记})?-{Python 标记}-{ABI 标记}-{平台标记}.whl
// 计数规则见《制品采集独立化 设计》第 8.2 节。
package wheel

import (
	"sort"
	"strconv"
	"strings"
)

// 文件的类型。
const (
	KindWheel = "wheel" // .whl
	KindSdist = "sdist" // 源码包
	KindOther = "other" // 其余文件（.egg、.exe、.rpm 等）
)

// OhosPlatform 是为本平台编译的 wheel 的平台标记。
const OhosPlatform = "ohos_aarch64"

// DefaultRuntimes 是运行时版本的范围：3.12 到 3.15。
var DefaultRuntimes = []string{"3.12", "3.13", "3.14", "3.15"}

// File 是从文件名里取出的各个部分。
type File struct {
	Filename     string
	Distribution string // 文件名里的包名部分，没有改写大小写
	Version      string // 不含编译标记
	Build        string // 编译标记；没有时是空串
	Python       string // wheel 的 Python 标记
	ABI          string // wheel 的 ABI 标记
	Platform     string // wheel 的平台标记
	Kind         string
}

// ParseFilename 解析一个文件名。解不出各部分的文件，Kind 是 other。
func ParseFilename(filename string) File {
	f := File{Filename: filename}
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".whl"):
		f.Kind = KindWheel
		parts := strings.Split(strings.TrimSuffix(filename, ".whl"), "-")
		// 从右往左数三段是 Python、ABI、平台标记，最左一段是包名，中间一到两段是版本（与编译标记）。
		if len(parts) < 5 {
			f.Kind = KindOther
			return f
		}
		f.Distribution = parts[0]
		f.Python, f.ABI, f.Platform = parts[len(parts)-3], parts[len(parts)-2], parts[len(parts)-1]
		middle := parts[1 : len(parts)-3]
		f.Version = middle[0]
		if len(middle) >= 2 {
			f.Build = middle[1]
			// 版本号里不会有连字符；中间的段数多于两个时，后面的是编译标记里带的连字符。
			for _, extra := range middle[2:] {
				f.Build += "-" + extra
			}
		}
		if f.Version == "" {
			f.Kind = KindOther
		}
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") ||
		strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".tar.bz2"):
		f.Kind = KindSdist
		base := filename
		for _, ext := range []string{".tar.gz", ".tgz", ".zip", ".tar.bz2"} {
			if strings.HasSuffix(lower, ext) {
				base = filename[:len(filename)-len(ext)]
				break
			}
		}
		// 源码包是 {包名}-{版本}：第一个连字符前面是包名，后面整个是版本。
		if i := strings.Index(base, "-"); i > 0 && i < len(base)-1 {
			f.Distribution, f.Version = base[:i], base[i+1:]
		}
	default:
		f.Kind = KindOther
	}
	return f
}

// IsOhosWheel 报告这是不是为本平台编译的 wheel。
func (f File) IsOhosWheel() bool {
	return f.Kind == KindWheel && f.Platform == OhosPlatform
}

// Runtimes 返回这个文件覆盖的运行时版本，顺序与 runtimes 相同。不是本平台的 wheel 时返回空。
//
//	Python 标记是 cp312 这类：算它写的那个版本，写在范围外的不算。
//	ABI 标记是 abi3：算编译它的那个版本及以上的全部运行时版本。
//	Python 标记是 py3：算全部运行时版本。
//	Python 标记可以是用点连起来的几个（cp312.cp313），各自都算。
func (f File) Runtimes(runtimes []string) []string {
	if !f.IsOhosWheel() {
		return nil
	}
	abi3 := f.ABI == "abi3"
	covered := make([]bool, len(runtimes))
	minors := make([]int, len(runtimes))
	for i, rt := range runtimes {
		minors[i] = minorOf(rt)
	}
	for _, tag := range strings.Split(f.Python, ".") {
		if tag == "py3" {
			return append([]string(nil), runtimes...)
		}
		lowest := minorOf(strings.TrimPrefix(tag, "cp"))
		if lowest < 0 {
			continue
		}
		for i := range runtimes {
			if minors[i] == lowest || (abi3 && minors[i] > lowest) {
				covered[i] = true
			}
		}
	}
	var out []string
	for i, rt := range runtimes {
		if covered[i] {
			out = append(out, rt)
		}
	}
	return out
}

// minorOf 取运行时版本或 cp 标记里的小版本号：「3.12」与「312」都是 12。
// 不是 Python 3 的版本时返回 -1。
func minorOf(s string) int {
	switch {
	case strings.HasPrefix(s, "3."):
		s = s[2:]
	case len(s) > 1 && s[0] == '3':
		s = s[1:]
	default:
		return -1
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

// NormalizeName 按 PyPI 的规则归一包名：不分大小写，连字符、下划线、点等同。
func NormalizeName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		if r == '-' || r == '_' || r == '.' {
			if !lastDash {
				b.WriteByte('-')
			}
			lastDash = true
			continue
		}
		lastDash = false
		b.WriteRune(r)
	}
	return b.String()
}

// SortStrings 按码位从小到大排列。
func SortStrings(s []string) { sort.Strings(s) }
