package platform

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"slices"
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

// Explained 是一类已经解释的差别（架构会话第 20 条第三节第 2 点）。这些行单独列出，
// 不计入 OnlyComponent、OnlyPlatform、Different，不算需要解释的差别。
type Explained struct {
	Kind     string       `json:"kind"`  // category_update、latest_version、daily_snapshot、sample_row
	Label    string       `json:"label"` // 给人看的名字
	Rows     int          `json:"rows"`
	Reason   string       `json:"reason"`
	Examples []Difference `json:"examples,omitempty"`
}

// TableResult 是一张表的比对结果。OnlyComponent、OnlyPlatform、Different、Same 是行数；
// Examples 是每类差别的前几条，供人看清差在哪里。已经解释的差别（Explained）与允许的 latest 行不计入前三项。
type TableResult struct {
	Table           string   `json:"table"`
	Keys            []string `json:"keys"`
	ColumnsCompared []string `json:"columns_compared"`
	ColumnsIgnored  []string `json:"columns_ignored"`
	ComponentRows   int      `json:"component_rows"`
	PlatformRows    int      `json:"platform_rows"`
	OnlyComponent   int      `json:"only_component"`
	OnlyPlatform    int      `json:"only_platform"`
	Different       int      `json:"different"`
	Same            int      `json:"same"`
	AllowedLatest   int      `json:"allowed_latest_rows,omitempty"`
	// AllowedLatestKeys 是允许的 latest 行的键，按键排序：只在组件的行可以按包名在这里对上。
	AllowedLatestKeys []string     `json:"allowed_latest_keys,omitempty"`
	CounterOnly       int          `json:"counter_only_rows,omitempty"` // 两边都有的行里，只有 pull_count 一列不同、并且组件的数不小于平台的数的行数（不算需要解释）
	Examples          []Difference `json:"examples,omitempty"`
	// CounterExamples 是「计数只增」那一类里最多 MaxExamples 条例子。
	CounterExamples []Difference `json:"counter_examples,omitempty"`
	// Explained 是已经解释的差别，按类别分开列出（见 explainedKinds）。
	Explained []Explained `json:"explained,omitempty"`
	// ColumnsShape 是只比写法的列（见 ShapeColumns）：内容随运行的时刻变化，报告里写明。
	ColumnsShape []string `json:"columns_shape_compared,omitempty"`
}

// Unexplained 是这张表里需要解释的差别的行数：不能用「latest 行」「时间列」「计数只增」与已经解释的几类
// （Explained）解释的差别。
func (r TableResult) Unexplained() int { return r.OnlyComponent + r.OnlyPlatform + r.Different }

// MaxExamples 是每类差别最多列出几条。
const MaxExamples = 20

// explainedKinds 是已经解释的差别的几类，报告里按这个顺序列出。
// 前两类写平台的表时会被更新，切换后第一次写入就消失；后两类两边各留各的，一直留着。
var explainedKinds = []struct{ kind, label, reason string }{
	{"category_update", "分类更新", "组件取到的分类比平台上的新（分类文件更新了）；写平台的表时更新成组件的值"},
	{"latest_version", "平台上版本写作 latest", "平台上这一行是旧采集取不到版本号时写下的（设计第 9.2 节）；组件有具体的版本号，写平台的表时更新"},
	{"daily_snapshot", "每日快照各留各的", "两边各自留下自己运行过的日期的快照；写平台的表只写组件有的日期，平台原有的日期不动"},
	{"sample_row", "样例库模板带的示例行", "按样例库的模板建的库（测试环境）里自带的示例行，不是采集写进去的"},
}

// SampleRows 是样例库的模板自带的示例行：平台的表名 → 示例行的包名。比对时只在平台一边的这些行单独列出
// （见 explainedKinds 的 sample_row）。
var SampleRows = map[string][]string{
	"python_support": {"purepy-ref", "pyexample", "pyexample-tools"},
	"reg_packages":   {"example-tools", "libexample", "libexample-core"},
}

// CompareRows 比一张表。cols 是两边都有的列；platform 里有而组件没有的行，版本写作 latest 的
// 记成允许的差别（设计第 9.2 节），不算需要解释。每类差别最多列 MaxExamples 条例子。
func CompareRows(t Table, cols []string, component, platform []Row) TableResult {
	return CompareRowsLimit(t, cols, component, platform, MaxExamples)
}

// CompareRowsLimit 与 CompareRows 相同，每类差别最多列 maxExamples 条例子（0 或负数用 MaxExamples）。
// 核对时把数调大，能把全部差别列出来。
func CompareRowsLimit(t Table, cols []string, component, platform []Row, maxExamples int) TableResult {
	if maxExamples <= 0 {
		maxExamples = MaxExamples
	}
	res := TableResult{Table: t.Name, Keys: t.Keys, ColumnsCompared: cols, ComponentRows: len(component), PlatformRows: len(platform)}
	ignored := map[string]bool{}
	for _, c := range IgnoredColumns {
		ignored[c] = true
	}
	shape := map[string]bool{}
	for _, c := range ShapeColumns[t.Name] {
		if !ignored[c] && slices.Contains(cols, c) {
			shape[c] = true
			res.ColumnsShape = append(res.ColumnsShape, c)
		}
	}
	byKey := func(rows []Row) map[string]Row {
		m := make(map[string]Row, len(rows))
		for _, r := range rows {
			m[keyOf(t.Keys, r)] = r
		}
		return m
	}
	cKeys, pKeys := byKey(component), byKey(platform)
	var onlyC, onlyP, diff, counter []Difference
	classes := map[string][]Difference{} // 已经解释的差别：类别 → 这一类里的行
	for k, cr := range cKeys {
		pr, ok := pKeys[k]
		if !ok {
			if kind := explainedOnly(t, "component", cr); kind != "" {
				classes[kind] = append(classes[kind], Difference{Side: "component", Key: k})
				continue
			}
			onlyC = append(onlyC, Difference{Side: "component", Key: k})
			continue
		}
		d := rowDiff(k, cols, ignored, shape, cr, pr)
		switch {
		case d == nil:
			res.Same++
		case isCounterOnly(*d):
			// pull_count 是只增的计数，组件取到的数不小于平台的数：不算需要解释的差别。
			counter = append(counter, *d)
		default:
			if kind := explainedDiff(t, *d); kind != "" {
				classes[kind] = append(classes[kind], *d)
			} else {
				diff = append(diff, *d)
			}
		}
	}
	for k, pr := range pKeys {
		if _, ok := cKeys[k]; ok {
			continue
		}
		switch {
		case isLatestRow(t, pr):
			res.AllowedLatest++
			res.AllowedLatestKeys = append(res.AllowedLatestKeys, k)
		default:
			if kind := explainedOnly(t, "platform", pr); kind != "" {
				classes[kind] = append(classes[kind], Difference{Side: "platform", Key: k})
				continue
			}
			onlyP = append(onlyP, Difference{Side: "platform", Key: k})
		}
	}
	sort.Strings(res.AllowedLatestKeys)
	sortDiffs(onlyC)
	sortDiffs(onlyP)
	sortDiffs(diff)
	sortDiffs(counter)
	res.OnlyComponent, res.OnlyPlatform, res.Different, res.CounterOnly = len(onlyC), len(onlyP), len(diff), len(counter)
	for _, list := range [][]Difference{onlyC, onlyP, diff} {
		for i, e := range list {
			if i >= maxExamples {
				break
			}
			res.Examples = append(res.Examples, e)
		}
	}
	for i, e := range counter {
		if i >= maxExamples {
			break
		}
		res.CounterExamples = append(res.CounterExamples, e)
	}
	for _, k := range explainedKinds {
		list := classes[k.kind]
		if len(list) == 0 {
			continue
		}
		sortDiffs(list)
		e := Explained{Kind: k.kind, Label: k.label, Rows: len(list), Reason: k.reason}
		for i := 0; i < len(list) && i < maxExamples; i++ {
			e.Examples = append(e.Examples, list[i])
		}
		res.Explained = append(res.Explained, e)
	}
	res.ColumnsIgnored = append(res.ColumnsIgnored, IgnoredColumns...)
	return res
}

// explainedDiff 判断两边都有、值不同的一行属不属于已经解释的差别；不属于时返回空。
// 只认看得出原因的两种：python_support 里只有分类不同、并且组件的分类不是 other（写平台的表时会更新成组件的值）；
// 只有版本不同、并且平台上的版本写作 latest。
func explainedDiff(t Table, d Difference) string {
	if t.Name != "python_support" || len(d.Columns) != 1 {
		return ""
	}
	if v, ok := d.Columns["category"]; ok && v[0] != "other" {
		return "category_update"
	}
	if v, ok := d.Columns["version"]; ok && strings.EqualFold(strings.TrimSpace(v[1]), "latest") {
		return "latest_version"
	}
	return ""
}

// explainedOnly 判断只在一边的一行属不属于已经解释的差别；不属于时返回空。
// 每日快照的两张表按日期各留各的行；只在平台一边的示例行是样例库模板带的。
func explainedOnly(t Table, side string, r Row) string {
	switch {
	case t.Name == "python_support_daily" || t.Name == "npm_daily":
		return "daily_snapshot"
	case side == "platform" && slices.Contains(SampleRows[t.Name], asText(r["name"])):
		return "sample_row"
	}
	return ""
}

// isCounterOnly 判断一条差别是不是「计数只增」：只有 pull_count 一列不同，并且组件的数（写在前面）不小于平台的数。
// 两边的数有一个读不出整数时不算。
func isCounterOnly(d Difference) bool {
	if len(d.Columns) != 1 {
		return false
	}
	v, ok := d.Columns["pull_count"]
	if !ok {
		return false
	}
	c, err1 := strconv.ParseInt(v[0], 10, 64)
	p, err2 := strconv.ParseInt(v[1], 10, 64)
	return err1 == nil && err2 == nil && c >= p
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
		parts[i] = normalizeCol(r[k], false, isDateColumn(k))
	}
	return strings.Join(parts, "\x1f")
}

func rowDiff(key string, cols []string, ignored, shape map[string]bool, a, b Row) *Difference {
	var d *Difference
	for _, c := range cols {
		if ignored[c] {
			continue
		}
		if shape[c] {
			av, bv := columnShape(c, a[c]), columnShape(c, b[c])
			if av != bv {
				if d == nil {
					d = &Difference{Side: "both", Key: key, Columns: map[string][2]string{}}
				}
				d.Columns[c] = [2]string{av, bv}
			}
			continue
		}
		jsonCol := isJSONColumn(c)
		dateCol := isDateColumn(c)
		av, bv := normalizeCol(a[c], jsonCol, dateCol), normalizeCol(b[c], jsonCol, dateCol)
		if av != bv {
			if d == nil {
				d = &Difference{Side: "both", Key: key, Columns: map[string][2]string{}}
			}
			d.Columns[c] = [2]string{av, bv}
		}
	}
	return d
}

func isJSONColumn(name string) bool {
	for _, j := range JSONColumns {
		if j == name {
			return true
		}
	}
	return false
}

// ShapeColumns 是只比写法、不比内容的列：内容随运行的时刻变化（下载量与排名、同步的时刻），
// 两边写入的时刻不同时值必然不同。JSON 列比顶层的键、每个键下值的种类与列表的项数；
// 其余的列（时间的文字）只看是不是同一种时间的写法。写法不同照旧算差别。
var ShapeColumns = map[string][]string{"hot_packages_stats": {"payload"}, "support_sync_state": {"value"}}

// columnShape 把一个只比写法的列的值化成写法。
func columnShape(col string, v any) string {
	s := normalizeCol(v, false, false)
	if isJSONColumn(col) {
		return jsonShape(s)
	}
	if _, ok := timeShape(s); ok {
		return "time"
	}
	return "raw:" + s
}

// jsonShape 写出一个 JSON 的写法：对象写成 键:写法 的序列，列表写成项数，其余按种类。
func jsonShape(s string) string {
	if s == "" {
		return ""
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return "raw:" + s
	}
	var b strings.Builder
	writeShape(&b, v)
	return b.String()
}

func writeShape(b *strings.Builder, v any) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for _, k := range keys {
			b.WriteString(k)
			b.WriteByte(':')
			writeShape(b, x[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		b.WriteString(strconv.Itoa(len(x)))
		b.WriteByte(']')
	case string:
		b.WriteString("s")
	case float64:
		b.WriteString("n")
	case bool:
		b.WriteString("b")
	default:
		b.WriteString("null")
	}
}

// pythonTimeFormat 是 Python 的 str(datetime) 的写法：平台后端把时刻写成文字时用的是它
// （如 support_sync_state.value 里的 2026-12-20 18:12:20.259348+00:00；微秒是 0 时不写）。
const pythonTimeFormat = "2006-01-02 15:04:05.999999-07:00"

// timeShape 判断一段文字是不是时刻的写法：RFC 3339 或 Python 的 str(datetime)。
func timeShape(s string) (time.Time, bool) {
	if tm, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return tm, true
	}
	tm, err := time.Parse(pythonTimeFormat, s)
	return tm, err == nil
}

// DateColumns 是内容是日期的列：比较时两边都写成 YYYY-MM-DD（平台上读出来是时间类型，组件库里是文字）。
var DateColumns = []string{"date", "success_date", "prev_success_date"}

func isDateColumn(name string) bool {
	for _, c := range DateColumns {
		if c == name {
			return true
		}
	}
	return false
}

// Normalize 把一个值化成可比的写法：空是空串；时间是世界时、精确到秒；JSON 的列按内容重新写一遍
// （键排序、没有多余空格），文字的写法不同不算不同。
func Normalize(v any, jsonCol bool) string { return normalizeCol(v, jsonCol, false) }

// normalizeCol 同 Normalize，日期列里的时间只写日期。
func normalizeCol(v any, jsonCol, dateCol bool) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return normalizeCol(string(x), jsonCol, dateCol)
	case time.Time:
		if dateCol {
			return x.UTC().Format("2006-01-02")
		}
		return x.UTC().Format("2006-01-02T15:04:05Z")
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		s := strings.TrimSpace(x)
		if dateCol && len(s) >= 10 {
			if _, err := time.Parse("2006-01-02", s[:10]); err == nil {
				return s[:10]
			}
		}
		if jsonCol {
			return normalizeJSON(s)
		}
		// 组件库里的时间是文字，可能带毫秒（如 npm 的发布时间）；平台上有的时间也是文字（Python 的写法）：
		// 都写成同一种写法再比。
		if tm, ok := timeShape(s); ok {
			return tm.UTC().Format("2006-01-02T15:04:05Z")
		}
		return s
	case driver.Valuer:
		if y, err := x.Value(); err == nil {
			return normalizeCol(y, jsonCol, dateCol)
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
