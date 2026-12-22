package cnb

import (
	"encoding/json"
	"errors"
)

// VersionFile 是「版本详情」接口应答里 files 的一项：文件名与大小。
type VersionFile struct {
	Name string
	Size int64 // 字节数；OK 为假时是 0
	OK   bool  // size 是一个不小于 0 的整数
}

// ErrNoFiles 表示应答里没有 files（外层不是对象、没有 pypi、或者 files 不是数组）。
var ErrNoFiles = errors.New("应答里没有 files")

// VersionFiles 从 VersionDetail 的应答（按 decodeJSON 解码的值）里读出 files 的每一项。
// 应答里没有 files 时返回 ErrNoFiles。
func VersionFiles(v any) ([]VersionFile, error) {
	raw, ok := AsMap(AsMap(v)["pypi"])["files"].([]any)
	if !ok {
		return nil, ErrNoFiles
	}
	out := make([]VersionFile, 0, len(raw))
	for _, it := range raw {
		m := AsMap(it)
		f := VersionFile{Name: AsString(m["name"])}
		f.Size, f.OK = fileSize(m["size"])
		out = append(out, f)
	}
	return out, nil
}

// fileSize 读一个文件的大小：只认不小于 0 的整数（字节数）。
func fileSize(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i < 0 {
		return 0, false
	}
	return i, true
}
