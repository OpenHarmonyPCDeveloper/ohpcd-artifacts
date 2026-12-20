// Package jsonorder 读写保持键顺序的 JSON 对象。
//
// Python 的 json.loads 保持键的顺序，json.dumps(indent=2) 按这个顺序输出。
// 组件要改写由 Python 脚本生成的文件（例如往 manifest.json 里写一项），
// 读出来再写回去时键的顺序与写法都要与原来相同，所以这里不用 Go 标准库里打乱顺序的 map。
package jsonorder

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Object 是保持键顺序的 JSON 对象。值是 *Object、[]any、json.Number、string、bool 或 nil。
type Object struct {
	Keys   []string
	Values map[string]any
}

// New 建一个空对象。
func New() *Object { return &Object{Values: map[string]any{}} }

// Get 取一个键的值。
func (o *Object) Get(key string) (any, bool) {
	v, ok := o.Values[key]
	return v, ok
}

// Set 写一个键的值：已有这个键时原位改写，没有时加在末尾（与 Python 的赋值相同）。
func (o *Object) Set(key string, value any) {
	if _, ok := o.Values[key]; !ok {
		o.Keys = append(o.Keys, key)
	}
	o.Values[key] = value
}

// Parse 读一个 JSON 文本，最外层必须是对象。
func Parse(data []byte) (*Object, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("最外层不是对象")
	}
	obj, err := readObject(dec)
	if err != nil {
		return nil, err
	}
	// 对象后面不能再有别的内容（与 Python 的 json.loads 相同）。
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("对象后面还有内容")
		}
		return nil, err
	}
	return obj, nil
}

func readObject(dec *json.Decoder) (*Object, error) {
	o := New()
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("对象的键不是字符串")
		}
		v, err := readValue(dec)
		if err != nil {
			return nil, err
		}
		o.Set(key, v)
	}
	if _, err := dec.Token(); err != nil { // '}'
		return nil, err
	}
	return o, nil
}

func readValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); ok {
		switch d {
		case '{':
			return readObject(dec)
		case '[':
			var arr []any
			for dec.More() {
				v, err := readValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil { // ']'
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("多出的符号 %q", string(rune(d)))
	}
	return tok, nil
}

// EncodeIndent 按 Python 的 json.dumps(indent=2, ensure_ascii=False) 的写法输出。
func EncodeIndent(v any) []byte {
	var b strings.Builder
	writeValue(&b, v, 0)
	return []byte(b.String())
}

func writeValue(b *strings.Builder, v any, depth int) {
	switch x := v.(type) {
	case *Object:
		if len(x.Keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range x.Keys {
			b.WriteString(strings.Repeat("  ", depth+1))
			b.WriteString(quote(k))
			b.WriteString(": ")
			writeValue(b, x.Values[k], depth+1)
			if i < len(x.Keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(strings.Repeat("  ", depth))
		b.WriteByte('}')
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, item := range x {
			b.WriteString(strings.Repeat("  ", depth+1))
			writeValue(b, item, depth+1)
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(strings.Repeat("  ", depth))
		b.WriteByte(']')
	case json.Number:
		b.WriteString(x.String())
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		b.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
	case string:
		b.WriteString(quote(x))
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case nil:
		b.WriteString("null")
	default:
		b.WriteString(quote(fmt.Sprint(x)))
	}
}

// quote 输出一个字符串。不转义非 ASCII 的字符，也不转义 <、>、&（与 Python 的 ensure_ascii=False 相同）。
func quote(s string) string {
	enc, _ := json.Marshal(s)
	out := string(enc)
	for _, pair := range [][2]string{{`\u003c`, "<"}, {`\u003e`, ">"}, {`\u0026`, "&"}, {`\u2028`, "\u2028"}, {`\u2029`, "\u2029"}} {
		out = strings.ReplaceAll(out, pair[0], pair[1])
	}
	return out
}
