// Package readers 是各个读方解析规则的 Go 转写（读方模型）。每个函数对应一个读方源码里的一处解析，
// 函数注释写着文件与行号。模型只用来比较「同一份输入经过改动之前与改动之后，读方读到的内容是否相同」，
// 不代替读方本体运行。
//
// 模型假定输入符合各自模式文件里的类型（例如 name 是字符串）。读方源码里对非字符串值的隐式转换没有转写。
//
// 行号对应的源码版本：DevBox 仓库提交 3f4f2e7；PolarisTerm 仓库提交 d3de62f 的 src/main/devenv.ts
// （核对时用的 2026-12-20 工作副本与它只差第 62、95、148 行的类型写法，行号相同）；平台仓库 ECS/web 与
// ECS/backend 取 2026-12-20 的 main。
package readers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// Canon 把模型结果写成键有序的 JSON 文本，便于逐字比较。
func Canon(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("<无法序列化：%v>", err)
	}
	return string(bytes.TrimRight(buf.Bytes(), "\n"))
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

// sortedKeys 按键的字典序返回键（JSON 序列化时 Go 也按这个顺序输出 map 的键）。
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// jsNumber 转写 JS 的 Number(`${x}`) || 0：读不出来按 0。
func jsNumber(v any) float64 {
	var s string
	switch x := v.(type) {
	case nil:
		return 0
	case string:
		s = x
	case json.Number:
		s = string(x)
	case bool:
		if x {
			return 1
		}
		return 0
	default:
		return 0
	}
	f, err := json.Number(s).Float64()
	if err != nil {
		return 0
	}
	return f
}

// jsString 转写 JS 的 String(x)。
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case json.Number:
		return string(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return Canon(v)
}
