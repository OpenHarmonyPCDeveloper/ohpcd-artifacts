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
	"reflect"
	"slices"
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

// EncodeCompact 按紧凑的写法输出（键与值之间没有空格），与 Python 的 json.dumps(separators=(",", ":")) 相同。
func EncodeCompact(v any) []byte {
	var b strings.Builder
	writeCompact(&b, v)
	return []byte(b.String())
}

func writeCompact(b *strings.Builder, v any) {
	switch x := v.(type) {
	case *Object:
		b.WriteByte('{')
		for i, k := range x.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(quote(k))
			b.WriteByte(':')
			writeCompact(b, x.Values[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCompact(b, item)
		}
		b.WriteByte(']')
	default:
		writeValue(b, v, 0)
	}
}

// EncodeSorted 按紧凑的写法输出，键按字符顺序排列，与 Python 的 json.dumps(sort_keys=True, separators=(",", ":")) 相同。
// 现在发布的四份清单就是这样写出来的；组件生成的清单用同样的写法，文件的形状不变。
// 结构体的字段名取 json 标签（没有标签时用字段名），带 omitempty 的字段值为空时不输出。
func EncodeSorted(v any) ([]byte, error) {
	var b strings.Builder
	if err := writeSorted(&b, reflect.ValueOf(v)); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

var (
	numberType = reflect.TypeOf(json.Number(""))
	rawType    = reflect.TypeOf(json.RawMessage(nil))
)

func writeSorted(b *strings.Builder, rv reflect.Value) error {
	if !rv.IsValid() {
		b.WriteString("null")
		return nil
	}
	if rv.Type() == numberType {
		b.WriteString(rv.String())
		return nil
	}
	if rv.Type() == rawType {
		raw := rv.Bytes()
		if len(bytes.TrimSpace(raw)) == 0 {
			b.WriteString("null")
		} else {
			b.Write(raw)
		}
		return nil
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		if rv.IsNil() {
			b.WriteString("null")
			return nil
		}
		return writeSorted(b, rv.Elem())
	case reflect.Struct:
		type field struct {
			name  string
			index int
		}
		fields := make([]field, 0, rv.NumField())
		for i := 0; i < rv.NumField(); i++ {
			f := rv.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			name, omit, skip := jsonFieldName(f)
			if skip {
				continue
			}
			if omit && rv.Field(i).IsZero() {
				continue
			}
			fields = append(fields, field{name: name, index: i})
		}
		slices.SortFunc(fields, func(a, c field) int { return strings.Compare(a.name, c.name) })
		b.WriteByte('{')
		for i, f := range fields {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(quote(f.name))
			b.WriteByte(':')
			if err := writeSorted(b, rv.Field(f.index)); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			b.WriteString("null") // 与标准库相同：空切片写成 null
			return nil
		}
		b.WriteByte('[')
		for i := 0; i < rv.Len(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeSorted(b, rv.Index(i)); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case reflect.Map:
		if rv.IsNil() {
			b.WriteString("null")
			return nil
		}
		keys := make([]string, 0, rv.Len())
		byKey := map[string]reflect.Value{}
		for _, k := range rv.MapKeys() {
			keys = append(keys, k.String())
			byKey[k.String()] = rv.MapIndex(k)
		}
		slices.Sort(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(quote(k))
			b.WriteByte(':')
			if err := writeSorted(b, byKey[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case reflect.Bool:
		b.WriteString(strconv.FormatBool(rv.Bool()))
	case reflect.String:
		b.WriteString(quote(rv.String()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		b.WriteString(strconv.FormatInt(rv.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		b.WriteString(strconv.FormatUint(rv.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		b.WriteString(strconv.FormatFloat(rv.Float(), 'g', -1, rv.Type().Bits()))
	default:
		return fmt.Errorf("不会写这种值：%s", rv.Kind())
	}
	return nil
}

// jsonFieldName 取字段的键名，以及它是不是 omitempty、是不是不输出。
func jsonFieldName(f reflect.StructField) (name string, omit, skip bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false, true
	}
	name = f.Name
	if i := strings.IndexByte(tag, ','); i >= 0 {
		if tag[:i] != "" {
			name = tag[:i]
		}
		return name, strings.Contains(tag[i+1:], "omitempty"), false
	}
	if tag != "" {
		name = tag
	}
	return name, false, false
}
