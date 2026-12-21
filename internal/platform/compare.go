package platform

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
)

// Row 是一行的内容：列名 → 值。
type Row map[string]any

// Difference 是一处差别。Side 是 component（组件有、平台没有）、platform（平台有、组件没有）、
// both（两边都有，列的值不同；Columns 是 列名 → [组件的值, 平台的值]）。
type Difference struct {
	Side    string               `json:"side"`
	Key     string               `json:"key"`
	Columns map[string][2]string `json:"columns,omitempty"`
}

// TableResult 是一张表的比对结果。OnlyComponent、OnlyPlatform、Different、Same 是行数；
// Examples 是每类差别的前几条，供人看清差在哪里。
type TableResult struct {
	Table           string       `json:"table"`
	Keys            []string     `json:"keys"`
	ColumnsCompared []string     `json:"columns_compared"`
	ColumnsIgnored  []string     `json:"columns_ignored"`
	ComponentRows   int          `json:"component_rows"`
	PlatformRows    int          `json:"platform_rows"`
	OnlyComponent   int          `json:"only_component"`
	OnlyPlatform    int          `json:"only_platform"`
	Different       int          `json:"different"`
	Same            int          `json:"same"`
	AllowedLatest   int          `json:"allowed_latest_rows,omitempty"`
	Examples        []Difference `json:"examples,omitempty"`
}

// Unexplained 是这张表里不能用「latest 行」与「时间列」解释的差别的行数。
func (r TableResult) Unexplained() int { return r.OnlyComponent + r.OnlyPlatform + r.Different }

// MaxExamples 是每类差别最多列出几条。
const MaxExamples = 20

// CompareRows 比一张表。cols 是两边都有的列；platform 里有而组件没有的行，版本写作 latest 的
// 记成允许的差别（设计第 9.2 节），不算需要解释。
func CompareRows(t Table, cols []string, component, platform []Row) TableResult {
	res := TableResult{Table: t.Name, Keys: t.Keys, ColumnsCompared: cols, ComponentRows: len(component), PlatformRows: len(platform)}
	ignored := map[string]bool{}
	for _, c := range IgnoredColumns {
		ignored[c] = true
	}
	byKey := func(rows []Row) map[string]Row {
		m := make(map[string]Row, len(rows))
		for _, r := range rows {
			m[keyOf(t.Keys, r)] = r
		}
		return m
	}
	cKeys, pKeys := byKey(component), byKey(platform)
	var onlyC, onlyP, diff []Difference
	for k, cr := range cKeys {
		pr, ok := pKeys[k]
		if !ok {
			onlyC = append(onlyC, Difference{Side: "component", Key: k})
			continue
		}
		if d := rowDiff(k, cols, ignored, cr, pr); d != nil {
			diff = append(diff, *d)
		} else {
			res.Same++
		}
	}
	for k, pr := range pKeys {
		if _, ok := cKeys[k]; !ok {
			if isLatestRow(t, pr) {
				res.AllowedLatest++
				continue
			}
			onlyP = append(onlyP, Difference{Side: "platform", Key: k})
		}
	}
	sortDiffs(onlyC)
	sortDiffs(onlyP)
	sortDiffs(diff)
	res.OnlyComponent, res.OnlyPlatform, res.Different = len(onlyC), len(onlyP), len(diff)
	for _, list := range [][]Difference{onlyC, onlyP, diff} {
		for i, e := range list {
			if i >= MaxExamples {
				break
			}
			res.Examples = append(res.Examples, e)
		}
	}
	res.ColumnsIgnored = append(res.ColumnsIgnored, IgnoredColumns...)
	return res
}

func sortDiffs(d []Difference) {
	sort.Slice(d, func(i, j int) bool { return d[i].Key < d[j].Key })
}

func isLatestRow(t Table, r Row) bool {
	if t.Name != "python_packages" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(r["version"])), "latest")
}

func keyOf(keys []string, r Row) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = Normalize(r[k], false)
	}
	return strings.Join(parts, "\x1f")
}

func rowDiff(key string, cols []string, ignored map[string]bool, a, b Row) *Difference {
	var d *Difference
	for _, c := range cols {
		if ignored[c] {
			continue
		}
		jsonCol := false
		for _, j := range JSONColumns {
			if j == c {
				jsonCol = true
			}
		}
		av, bv := Normalize(a[c], jsonCol), Normalize(b[c], jsonCol)
		if av != bv {
			if d == nil {
				d = &Difference{Side: "both", Key: key, Columns: map[string][2]string{}}
			}
			d.Columns[c] = [2]string{av, bv}
		}
	}
	return d
}

// Normalize 把一个值化成可比的写法：空是空串；时间是世界时、精确到秒；JSON 的列按内容重新写一遍
// （键排序、没有多余空格），文字的写法不同不算不同。
func Normalize(v any, jsonCol bool) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return Normalize(string(x), jsonCol)
	case time.Time:
		return x.UTC().Format("2006-01-02T15:04:05Z")
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		s := strings.TrimSpace(x)
		if jsonCol {
			return normalizeJSON(s)
		}
		return s
	case driver.Valuer:
		if y, err := x.Value(); err == nil {
			return Normalize(y, jsonCol)
		}
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if jsonCol {
		return normalizeJSON(s)
	}
	return s
}

func normalizeJSON(s string) string {
	if s == "" {
		return ""
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	b, err := jsonorder.EncodeSorted(v)
	if err != nil {
		return s
	}
	return string(b)
}

// LoadRows 读一张表的全部行，只要给出的列。
func LoadRows(ctx context.Context, q Queryer, table string, cols []string) ([]Row, error) {
	if len(cols) == 0 {
		return nil, fmt.Errorf("表 %s 没有可比的列", table)
	}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = Quote(c)
	}
	rows, err := q.QueryContext(ctx, "SELECT "+strings.Join(quoted, ", ")+" FROM "+Quote(table))
	if err != nil {
		return nil, fmt.Errorf("读表 %s: %w", table, err)
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := make(Row, len(cols))
		for i, c := range cols {
			r[c] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CommonColumns 从两边都有的列里去掉不比的列，按 cols 的顺序。返回可比的列与被去掉的列。
func CommonColumns(cols []string) (compared, ignored []string) {
	skip := map[string]bool{}
	for _, c := range IgnoredColumns {
		skip[c] = true
	}
	for _, c := range cols {
		if skip[c] {
			ignored = append(ignored, c)
		} else {
			compared = append(compared, c)
		}
	}
	return compared, ignored
}

// TableExists 报告平台上有没有这张表。
func TableExists(ctx context.Context, q Queryer, table string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
	    WHERE table_schema = current_schema() AND table_name = $1`, table).Scan(&n)
	return n > 0, err
}
