package platform

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// 离线生成装载数据时用不到平台的数据库，列的类型按约定记在这里（与 testdata/platform/schema.sql 相同，
// 由 TestLoadTypesMatchSchema 核对）。没有列在这里的列都是 text。
var loadTypes = map[string]map[string]string{
	"python_packages": {
		"tested":      "smallint",
		"pull_count":  "integer",
		"uploaded_at": "timestamp with time zone",
		"synced_at":   "timestamp with time zone",
	},
	"python_wheels": {"package_id": "bigint", "size": "integer", "uploaded_at": "timestamp with time zone"},
}

func loadColumns(table string) []column {
	var cols []column
	for c, typ := range loadTypes[table] {
		cols = append(cols, column{name: c, dataType: typ})
	}
	return cols
}

// Literal 把映像里的一列的值按平台这张表这一列的类型写成 SQL 的字面量，给装载脚本用（《制品采集独立化 设计》
// 第 8.7 节）。转换与直接写平台的表时相同（columnValue）：空的类型值写 NULL，时间写成带时区的时间字面量，
// 整数写成数字，文字用单引号括起来（里面的单引号写成两个），布尔值写成 TRUE 或 FALSE。
// 文字里有空字符或不是 UTF-8 时报错：平台的数据库不接受这样的文字。
func Literal(table, col string, v any) (string, error) {
	x, err := columnValue(loadColumns(table), col, v)
	if err != nil {
		return "", fmt.Errorf("表 %s 的 %s 列: %w", table, col, err)
	}
	switch a := x.(type) {
	case nil:
		return "NULL", nil
	case time.Time:
		return "'" + a.UTC().Format("2006-01-02T15:04:05.999999999Z") + "'::timestamptz", nil
	case int16:
		return fmt.Sprintf("%d", a), nil
	case int32:
		return fmt.Sprintf("%d", a), nil
	case int64:
		return fmt.Sprintf("%d", a), nil
	case bool:
		if a {
			return "TRUE", nil
		}
		return "FALSE", nil
	default:
		return QuoteText(asText(x))
	}
}

// QuoteText 把一段文字写成 SQL 的字符串字面量。
func QuoteText(s string) (string, error) {
	if !utf8.ValidString(s) {
		return "", fmt.Errorf("文字不是 UTF-8 编码")
	}
	if strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("文字里有空字符")
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'", nil
}

// QuoteIdent 把一个名字写成 SQL 里带双引号的名字。
func QuoteIdent(name string) string { return Quote(name) }
