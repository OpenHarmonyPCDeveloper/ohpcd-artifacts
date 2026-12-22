package cnb

import "encoding/json"

// FieldShape 是一个应答的字段形状：只有字段名与类型，没有任何值。
// 数组记下项数，各项的字段合在一起记；数组的每一项都是对象时，每个字段在多少项里有记在 present 里
// （数组只有一项时不记）。
type FieldShape struct {
	Type    string                 `json:"type"`              // object、array、string、number、boolean、null；类型不一样的字段合起来是 mixed
	Fields  map[string]*FieldShape `json:"fields,omitempty"`  // 对象：每个字段的形状
	Count   int                    `json:"count,omitempty"`   // 数组：项数（嵌在各项里的数组取各项里最大的项数）
	Items   *FieldShape            `json:"items,omitempty"`   // 数组：各项合起来的形状（空数组时没有）
	Present int                    `json:"present,omitempty"` // 数组各项对象里的字段：在多少项里有这个字段
}

// maxShapeItems 是一个数组最多看多少项。
const maxShapeItems = 1000

// ShapeOf 给出一个按 decodeJSON 解码出来的应答的字段形状。只看每个位置上是什么类型，不取任何字段的值。
func ShapeOf(v any) *FieldShape { return shapeOf(v) }

func shapeOf(v any) *FieldShape {
	switch x := v.(type) {
	case map[string]any:
		s := &FieldShape{Type: "object", Fields: make(map[string]*FieldShape, len(x))}
		for k, val := range x {
			s.Fields[k] = shapeOf(val)
		}
		return s
	case []any:
		s := &FieldShape{Type: "array", Count: len(x)}
		n := min(len(x), maxShapeItems)
		for _, it := range x[:n] {
			s.Items = mergeShape(s.Items, shapeOf(it))
		}
		if n > 1 && s.Items != nil && s.Items.Type == "object" {
			for _, it := range x[:n] {
				if m, ok := it.(map[string]any); ok {
					for k := range m {
						if f := s.Items.Fields[k]; f != nil {
							f.Present++
						}
					}
				}
			}
		}
		return s
	case nil:
		return &FieldShape{Type: "null"}
	case string:
		return &FieldShape{Type: "string"}
	case json.Number, float64, int, int64:
		return &FieldShape{Type: "number"}
	case bool:
		return &FieldShape{Type: "boolean"}
	}
	return &FieldShape{Type: "unknown"}
}

// mergeShape 把同一个位置上的两个形状合成一个：字段取并集，共有的字段递归合起来。不改传进来的两个形状。
func mergeShape(a, b *FieldShape) *FieldShape {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := &FieldShape{Type: a.Type, Count: max(a.Count, b.Count)}
	switch {
	case a.Type == b.Type:
	case a.Type == "null":
		out.Type = b.Type // 空值不改变类型
	case b.Type != "null":
		out.Type = "mixed"
	}
	for k, f := range a.Fields {
		out.Fields = setShapeField(out.Fields, k, f)
	}
	for k, f := range b.Fields {
		if g := out.Fields[k]; g != nil {
			f = mergeShape(g, f)
		}
		out.Fields = setShapeField(out.Fields, k, f)
	}
	out.Items = mergeShape(a.Items, b.Items)
	return out
}

// setShapeField 把一个字段放进字段表（表是空的时候先建）。
func setShapeField(fields map[string]*FieldShape, k string, f *FieldShape) map[string]*FieldShape {
	if fields == nil {
		fields = map[string]*FieldShape{}
	}
	fields[k] = f
	return fields
}
