package catalog

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
)

// SameBatch 报告一份文件的新内容与上一批的内容是不是同一批数据（《制品采集独立化 设计》第 7 节）：
// 四个清单与新文件去掉生成时间与说明文字、不计条目的顺序后比较；manifest.json 去掉 updated 后比较；
// brew 签名文件只比较 payload 里的配方内容，不看签名。prev 为空表示上一批里没有这个文件。
// 说明文字（note）不算数据：组件写的那一句与现在的不同，文件沿用上一批时保留原来的那一句，数据第一次有变化时才换。
func SameBatch(name string, prev, next []byte) (bool, error) {
	if len(prev) == 0 {
		return false, nil
	}
	a, err := decode(name, prev)
	if err != nil {
		return false, fmt.Errorf("上一批的 %s 读不了: %w", name, err)
	}
	b, err := decode(name, next)
	if err != nil {
		return false, fmt.Errorf("这一批的 %s 读不了: %w", name, err)
	}
	if name == BrewJWS {
		return a["payload"] == b["payload"], nil
	}
	delete(a, "generated_at")
	delete(b, "generated_at")
	delete(a, "updated")
	delete(b, "updated")
	delete(a, "note")
	delete(b, "note")
	pa, pb := normalizePackages(a), normalizePackages(b)
	return slices.Equal(pa, pb) && reflect.DeepEqual(a, b), nil
}

// ContentDigest 是一份文件里数据的指纹：去掉时间字段与说明文字、不计条目的顺序后算 SHA-256。
// 同一批数据不管什么时候生成，指纹都相同。
func ContentDigest(name string, content []byte) (string, error) {
	if len(content) == 0 {
		return "", nil
	}
	doc, err := decode(name, content)
	if err != nil {
		return "", fmt.Errorf("%s 读不了: %w", name, err)
	}
	delete(doc, "generated_at")
	delete(doc, "updated")
	delete(doc, "note")
	normalizePackages(doc)
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// decode 解开压缩（名字以 .gz 结尾时）并读成 JSON 对象。数字按原文比较，不转成浮点数。
func decode(name string, content []byte) (map[string]any, error) {
	raw := content
	if strings.HasSuffix(name, ".gz") {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		raw, err = io.ReadAll(io.LimitReader(zr, 256<<20))
		if err != nil {
			return nil, err
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// normalizePackages 把清单里的 packages（数组）换成排好序的规范化文本列表，让条目的顺序不影响比较。
// manifest.json 里的 packages 是对象，原样保留。
func normalizePackages(doc map[string]any) []string {
	items, isList := doc["packages"].([]any)
	if !isList {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		raw, err := json.Marshal(item) // 对象的键按字母顺序输出，所以同一条目总是得到同一段文本
		if err != nil {
			out = append(out, fmt.Sprintf("%v", item))
			continue
		}
		out = append(out, string(raw))
	}
	slices.Sort(out)
	doc["packages"] = out
	return out
}
