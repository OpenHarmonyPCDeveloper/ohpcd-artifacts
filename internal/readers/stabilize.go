package readers

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

var (
	blobSHA    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	blobInPath = regexp.MustCompile(`(/blobs/)[0-9a-f]{40}(/)`)
)

// Stabilize 去掉模型结果里每次生成都会变、与兼容性无关的内容，剩下的才用来比较改动前后是否相同：
// updatedAt（发现文档的更新时间）、40 位十六进制的 git blob 编号、地址里 /blobs/<编号>/ 的那一段。
// 结果统一成通用的 JSON 形态（对象、数组、字符串、数字、布尔、null）。
func Stabilize(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var x any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&x); err != nil {
		return v
	}
	return stabilize(x)
}

func stabilize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if k == "updatedAt" {
				continue
			}
			out[k] = stabilize(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = stabilize(e)
		}
		return out
	case string:
		if blobSHA.MatchString(x) {
			return "<blob>"
		}
		return blobInPath.ReplaceAllString(x, "${1}<blob>${2}")
	}
	return v
}

// StableCanon 是 Stabilize 之后再做 Canon。
func StableCanon(v any) string {
	return Canon(Stabilize(v))
}

// HostOf 取地址的主机名（小写）；不是地址时返回空串。
func HostOf(u string) string {
	i := strings.Index(u, "://")
	if i < 0 {
		return ""
	}
	rest := u[i+3:]
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		rest = rest[:j]
	}
	if k := strings.LastIndex(rest, "@"); k >= 0 {
		rest = rest[k+1:]
	}
	if k := strings.Index(rest, ":"); k >= 0 && !strings.HasPrefix(rest, "[") {
		rest = rest[:k]
	}
	return strings.ToLower(rest)
}
