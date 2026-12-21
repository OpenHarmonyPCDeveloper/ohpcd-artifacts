// Package redact 把本轮载入的凭据值从组件写出的文字里去掉。
//
// 组件把一行写进日志、报告、运行记录或状态文件以前先经过这里：登记过的凭据值在文字里原样出现时换成占位符。
// 这是最小的一条规则，只认得原样出现（含 JSON 文本里的转义写法）的值；少于 8 个字符的值不登记，
// 因为太短的文字也会出现在别处（例如制品仓的用户名也出现在域名里）。
package redact

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"unicode/utf8"
)

// minRunes 是会被遮盖的值的最少字符数（按字符数，不按字节）。
const minRunes = 8

type entry struct {
	name  string // 变量名，写进占位符
	value string // 要换掉的那一段文字
}

var (
	mu      sync.RWMutex
	entries []entry
)

// Register 登记一个本轮载入的凭据：name 是变量名，value 是它的值。值为空或少于 8 个字符的不登记。
// 值只用来遮盖，没有取回它的办法。
func Register(name, value string) {
	if utf8.RuneCountInString(value) < minRunes {
		return
	}
	forms := []string{value}
	for _, f := range jsonForms(value) {
		if f != value && !contains(forms, f) {
			forms = append(forms, f)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, f := range forms {
		entries = append(entries, entry{name: name, value: f})
	}
}

// Reset 清空登记。测试用。
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	entries = nil
}

// String 把文字里出现的凭据值换成占位符。
func String(s string) string {
	mu.RLock()
	defer mu.RUnlock()
	for _, e := range entries {
		if strings.Contains(s, e.value) {
			s = strings.ReplaceAll(s, e.value, placeholder(e.name))
		}
	}
	return s
}

// JSON 把一个值写成 JSON 文本，并把其中的凭据值换成占位符。键的顺序不变。
func JSON(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(String(string(b))), nil
}

func placeholder(name string) string { return "[已遮盖:" + name + "]" }

// jsonForms 返回一个值在 JSON 文本里的写法（不带两头的引号）：带超文本转义的与不带的。
// 值里有引号、反斜杠、&、<、> 这类字符时，写出来的文字与值本身不同。
func jsonForms(value string) []string {
	var out []string
	if b, err := json.Marshal(value); err == nil {
		out = append(out, string(trimQuotes(b)))
	}
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err == nil {
		out = append(out, string(trimQuotes([]byte(strings.TrimRight(sb.String(), "\n")))))
	}
	return out
}

func trimQuotes(b []byte) []byte {
	if len(b) >= 2 && b[0] == '"' && b[len(b)-1] == '"' {
		return b[1 : len(b)-1]
	}
	return b
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Handler 是日志处理器：消息与属性里的凭据值换成占位符以后再交给 Inner。
type Handler struct {
	Inner slog.Handler
}

var _ slog.Handler = Handler{}

func (h Handler) Enabled(ctx context.Context, l slog.Level) bool { return h.Inner.Enabled(ctx, l) }

func (h Handler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, String(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(cleanAttr(a))
		return true
	})
	return h.Inner.Handle(ctx, out)
}

func (h Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cleaned := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		cleaned[i] = cleanAttr(a)
	}
	return Handler{Inner: h.Inner.WithAttrs(cleaned)}
}

func (h Handler) WithGroup(name string) slog.Handler { return Handler{Inner: h.Inner.WithGroup(name)} }

func cleanAttr(a slog.Attr) slog.Attr {
	a.Value = cleanValue(a.Value)
	return a
}

// cleanValue 遮盖文字、错误与文字化以后是文字的值，以及组里面的各项；数字、时间等原样留着。
func cleanValue(v slog.Value) slog.Value {
	switch v.Kind() {
	case slog.KindString:
		return slog.StringValue(String(v.String()))
	case slog.KindAny:
		switch x := v.Any().(type) {
		case nil:
		case error:
			return slog.StringValue(String(x.Error()))
		case fmt.Stringer:
			return slog.StringValue(String(x.String()))
		case slog.LogValuer:
			return cleanValue(x.LogValue())
		case []slog.Attr:
			cleaned := make([]slog.Attr, len(x))
			for i := range x {
				cleaned[i] = cleanAttr(x[i])
			}
			return slog.GroupValue(cleaned...)
		}
	}
	return v
}
