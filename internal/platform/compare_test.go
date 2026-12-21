package platform

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestNormalizeDSN(t *testing.T) {
	// 样例里只写用户名，不写口令：这里核对的是地址开头的写法。
	for in, want := range map[string]string{
		"postgresql+psycopg://u@h:5432/db": "postgres://u@h:5432/db",
		"postgresql+asyncpg://u@h/db":      "postgres://u@h/db",
		"postgresql://u@h/db":              "postgresql://u@h/db",
		"postgres://u@h/db":                "postgres://u@h/db",
		"host=h dbname=db user=u":          "host=h dbname=db user=u",
		"  postgresql://u@h/db  ":          "postgresql://u@h/db",
	} {
		if got := NormalizeDSN(in); got != want {
			t.Errorf("%q: 得到 %q，要是 %q", in, got, want)
		}
	}
}

func table(t *testing.T, name string) Table {
	t.Helper()
	for _, tb := range Tables {
		if tb.Name == name {
			return tb
		}
	}
	t.Fatalf("没有表 %s", name)
	return Table{}
}

func TestCompareRows(t *testing.T) {
	tab := table(t, "python_support")
	cols := []string{"name", "version", "flag", "success_date", "last_seen", "category"}
	component := []Row{
		{"name": "numpy", "version": "2.2.6", "flag": "是", "success_date": "2026-01-02", "last_seen": "2026-12-21T01:00:00Z", "category": "ai-ml"},
		{"name": "requests", "version": "2.34.2", "flag": "否", "success_date": nil, "last_seen": nil, "category": "web-network"},
		{"name": "only-c", "version": "1", "flag": "是", "category": "other"},
		{"name": "changed", "version": "2", "flag": "否", "category": "other"},
	}
	plat := []Row{
		{"name": "numpy", "version": "2.2.6", "flag": "是", "success_date": "2026-01-02", "last_seen": "2026-12-20T01:00:00Z", "category": "ai-ml"},
		{"name": "requests", "version": "2.34.2", "flag": "否", "success_date": "", "last_seen": "", "category": "web-network"},
		{"name": "only-p", "version": "1", "flag": "是", "category": "other"},
		{"name": "changed", "version": "1", "flag": "是", "category": "other"},
	}
	res := CompareRows(tab, cols, component, plat)
	// numpy 的 last_seen 两边不同：时间列不比。requests 的 success_date 一边是空、一边是空串：相同。
	if res.Same != 2 || res.OnlyComponent != 1 || res.OnlyPlatform != 1 || res.Different != 1 {
		t.Fatalf("结果不对：%+v", res)
	}
	if res.ComponentRows != 4 || res.PlatformRows != 4 || res.Unexplained() != 3 {
		t.Fatalf("行数不对：%+v", res)
	}
	var both Difference
	for _, e := range res.Examples {
		if e.Side == "both" {
			both = e
		}
	}
	if both.Key != "changed" || len(both.Columns) != 2 || both.Columns["version"] != [2]string{"2", "1"} ||
		both.Columns["flag"] != [2]string{"否", "是"} {
		t.Fatalf("值不同的例子不对：%+v", both)
	}
	if len(res.ColumnsIgnored) != len(IgnoredColumns) {
		t.Fatalf("不比的列应当列出来：%+v", res)
	}
}

func TestCompareRowsAllowsLatest(t *testing.T) {
	tab := table(t, "python_packages")
	cols := []string{"name", "version", "status"}
	res := CompareRows(tab, cols,
		[]Row{{"name": "numpy", "version": "2.2.6", "status": "adapted"}},
		[]Row{
			{"name": "numpy", "version": "2.2.6", "status": "adapted"},
			{"name": "old-a", "version": "latest", "status": "adapted"},
			{"name": "old-b", "version": "latest", "status": "adapted"},
			{"name": "old-c", "version": "1.0", "status": "adapted"},
		})
	// 平台上多出三行：两行的版本写作 latest，是允许的差别；old-c 要解释。
	if res.AllowedLatest != 2 || res.OnlyPlatform != 1 || res.Unexplained() != 1 || res.Same != 1 {
		t.Fatalf("latest 行应当算允许的差别：%+v", res)
	}
	// 允许的 latest 行的键列出来（架构会话第 20 条第三节第 2 点）：只在组件的行能按包名在这里对上。
	if got := strings.Join(res.AllowedLatestKeys, ","); got != "old-a\x1flatest,old-b\x1flatest" {
		t.Fatalf("允许的 latest 行的键不对：%q", got)
	}
	// 别的表里版本写作 latest 的行不算允许的差别。
	res = CompareRows(table(t, "reg_packages"), cols, nil, []Row{{"name": "x", "version": "latest"}})
	if res.AllowedLatest != 0 || res.OnlyPlatform != 1 {
		t.Fatalf("别的表的 latest 行不算允许的差别：%+v", res)
	}
}

// explained 按类别取一张表里已经解释的差别；没有这一类时返回空。
func explained(res TableResult, kind string) *Explained {
	for i := range res.Explained {
		if res.Explained[i].Kind == kind {
			return &res.Explained[i]
		}
	}
	return nil
}

// 已经解释的差别（架构会话第 20 条第三节第 2 点）：分类更新、平台上版本写作 latest 的行、每日快照各留各的行、
// 样例库模板带的示例行。四类分开列出、各有行数与例子，不算需要解释的差别；别的差别照旧算。
func TestCompareRowsExplained(t *testing.T) {
	ps := table(t, "python_support")
	cols := []string{"name", "version", "flag", "category"}
	res := CompareRows(ps, cols,
		[]Row{
			{"name": "cat-a", "version": "1", "flag": "是", "category": "ai-ml"},
			{"name": "cat-b", "version": "1", "flag": "是", "category": "other"},
			{"name": "lat-a", "version": "1.4.0", "flag": "是", "category": "other"},
			{"name": "both-a", "version": "1.4.0", "flag": "是", "category": "ai-ml"},
			{"name": "flag-a", "version": "1", "flag": "否", "category": "other"},
			{"name": "same", "version": "1", "flag": "是", "category": "other"},
		},
		[]Row{
			{"name": "cat-a", "version": "1", "flag": "是", "category": "other"},
			{"name": "cat-b", "version": "1", "flag": "是", "category": "ai-ml"},
			{"name": "lat-a", "version": "latest", "flag": "是", "category": "other"},
			{"name": "both-a", "version": "latest", "flag": "是", "category": "other"},
			{"name": "flag-a", "version": "1", "flag": "是", "category": "other"},
			{"name": "same", "version": "1", "flag": "是", "category": "other"},
			{"name": "pyexample", "version": "1", "flag": "是", "category": "other"},
			{"name": "real-only-p", "version": "1", "flag": "是", "category": "other"},
		})
	// 分类更新：cat-a（组件的分类不是 other，写平台的表时会更新）。cat-b 组件是 other，写平台的表时平台上的不变：要解释。
	// 版本写作 latest：lat-a。both-a 的分类与版本都不同：要解释。flag-a 的 flag 不同：要解释。
	if e := explained(res, "category_update"); e == nil || e.Rows != 1 || e.Examples[0].Key != "cat-a" ||
		e.Examples[0].Columns["category"] != [2]string{"ai-ml", "other"} {
		t.Fatalf("分类更新不对：%+v", res.Explained)
	}
	if e := explained(res, "latest_version"); e == nil || e.Rows != 1 || e.Examples[0].Key != "lat-a" ||
		e.Examples[0].Columns["version"] != [2]string{"1.4.0", "latest"} {
		t.Fatalf("版本写作 latest 的行不对：%+v", res.Explained)
	}
	if e := explained(res, "sample_row"); e == nil || e.Rows != 1 || e.Examples[0].Key != "pyexample" {
		t.Fatalf("示例行不对：%+v", res.Explained)
	}
	if res.Same != 1 || res.Different != 3 || res.OnlyPlatform != 1 || res.Unexplained() != 4 || len(res.Examples) != 4 {
		t.Fatalf("没有解释的差别不对：%+v", res)
	}
	if len(res.Explained) != 3 {
		t.Fatalf("应当只列出有的三类：%+v", res.Explained)
	}
	for _, e := range res.Explained {
		if e.Label == "" || e.Reason == "" {
			t.Errorf("每一类都要有名字与原因：%+v", e)
		}
	}

	// 每日快照：按日期各留各的行（两边各有只在一边的日期）；同一个日期、数值不同的行要解释。
	daily := table(t, "npm_daily")
	dcols := []string{"date", "adapted_total"}
	res = CompareRows(daily, dcols,
		[]Row{{"date": "2026-12-21", "adapted_total": int64(5068)}, {"date": "2026-12-20", "adapted_total": int64(5061)}, {"date": "2026-12-18", "adapted_total": int64(5)}},
		[]Row{{"date": "2026-12-20", "adapted_total": int64(5061)}, {"date": "2026-12-19", "adapted_total": int64(5060)}, {"date": "2026-12-18", "adapted_total": int64(4)}})
	if e := explained(res, "daily_snapshot"); e == nil || e.Rows != 2 || e.Examples[0].Side != "platform" || e.Examples[0].Key != "2026-12-19" ||
		e.Examples[1].Side != "component" || e.Examples[1].Key != "2026-12-21" {
		t.Fatalf("每日快照不对：%+v", res.Explained)
	}
	if res.Same != 1 || res.Different != 1 || res.Unexplained() != 1 {
		t.Fatalf("同一个日期数值不同的行要解释：%+v", res)
	}

	// reg_packages 的示例行按包名认（键是包名与版本）；别的只在平台的行照旧列出。
	reg := table(t, "reg_packages")
	rcols := []string{"name", "version"}
	res = CompareRows(reg, rcols, nil, []Row{
		{"name": "example-tools", "version": "2.0.0"}, {"name": "libexample", "version": "1.0.0"}, {"name": "libexample", "version": "1.2.3"},
		{"name": "zlib", "version": "1.3.1"}})
	if e := explained(res, "sample_row"); e == nil || e.Rows != 3 {
		t.Fatalf("reg_packages 的示例行不对：%+v", res.Explained)
	}
	if res.OnlyPlatform != 1 || res.Unexplained() != 1 {
		t.Fatalf("不是示例行的行要解释：%+v", res)
	}
	// 只在组件的行里有示例行的包名：不算示例行（组件的库里没有样例数据）。
	res = CompareRows(reg, rcols, []Row{{"name": "libexample", "version": "1.0.0"}}, nil)
	if len(res.Explained) != 0 || res.OnlyComponent != 1 {
		t.Fatalf("只在组件的行不该算示例行：%+v", res)
	}
}

// 计数只增：两边都有的行里，只有 pull_count 一列不同、并且组件的数不小于平台的数，不算需要解释的差别；
// 其余的不同（组件的数更小、还有别的列不同、数读不出整数）照旧算。
func TestCompareRowsCounterOnly(t *testing.T) {
	tab := table(t, "reg_packages")
	cols := []string{"name", "version", "pull_count", "address"}
	res := CompareRows(tab, cols,
		[]Row{
			{"name": "a", "version": "1", "pull_count": int64(150), "address": "x"},
			{"name": "b", "version": "1", "pull_count": int64(150), "address": "x"},
			{"name": "c", "version": "1", "pull_count": int64(90), "address": "x"},
			{"name": "d", "version": "1", "pull_count": int64(150), "address": "y"},
			{"name": "e", "version": "1", "pull_count": "many", "address": "x"},
			{"name": "f", "version": "1", "pull_count": int64(7), "address": "x"},
		},
		[]Row{
			{"name": "a", "version": "1", "pull_count": int64(100), "address": "x"},
			{"name": "b", "version": "1", "pull_count": int64(150), "address": "x"},
			{"name": "c", "version": "1", "pull_count": int64(100), "address": "x"},
			{"name": "d", "version": "1", "pull_count": int64(100), "address": "x"},
			{"name": "e", "version": "1", "pull_count": int64(100), "address": "x"},
			{"name": "f", "version": "1", "pull_count": int64(7), "address": "x"},
		})
	// a 是计数只增；b 两边相同；c 组件的数更小；d 还有别的列不同；e 读不出整数；f 没有不同。
	if res.CounterOnly != 1 || res.Different != 3 || res.Same != 2 || res.Unexplained() != 3 {
		t.Fatalf("计数只增的归类不对：%+v", res)
	}
	if len(res.CounterExamples) != 1 || len(res.Examples) != 3 {
		t.Fatalf("两类例子应当分开列出：%+v", res)
	}
	if got := res.CounterExamples[0].Columns["pull_count"]; got != [2]string{"150", "100"} {
		t.Fatalf("例子里的两个数应当是组件的在前、平台的在后：%v", got)
	}
}

func TestNormalize(t *testing.T) {
	if Normalize(nil, false) != "" || Normalize([]byte(nil), false) != "" {
		t.Error("空值应当是空串")
	}
	if Normalize(int64(7), false) != "7" || Normalize(7.0, false) != "7" || Normalize(true, false) != "true" {
		t.Error("数字与真假值的写法不对")
	}
	// JSON 的列按内容比：键的顺序、空格不同不算不同；不是 JSON 的文字原样比。
	a, b := `{"b": 1, "a": [1, 2], "c": {"y": "x", "x": "y"}}`, `{"a":[1,2],"b":1,"c":{"x":"y","y":"x"}}`
	if Normalize(a, true) != Normalize(b, true) {
		t.Errorf("写法不同的同一个 JSON 应当相同：%q %q", Normalize(a, true), Normalize(b, true))
	}
	if Normalize(" plain ", false) != "plain" || Normalize("{not json", true) != "{not json" {
		t.Error("普通的文字只去掉首尾空白")
	}
}

func TestLoadRowsFromSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE "python_support" (name TEXT, version TEXT, flag TEXT, last_seen TEXT);
	    INSERT INTO "python_support" VALUES ('numpy', '2.2.6', '是', '2026-12-21T00:00:00Z'), ('requests', NULL, '否', NULL)`); err != nil {
		t.Fatal(err)
	}
	rows, err := LoadRows(context.Background(), db, "python_support", []string{"name", "version", "flag"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("读表：%v，%d 行", err, len(rows))
	}
	if rows[0]["name"] != "numpy" || rows[1]["version"] != nil {
		t.Fatalf("读到的值不对：%v %v", rows[0], rows[1])
	}
	compared, ignored := CommonColumns([]string{"name", "version", "last_seen", "synced_at", "flag"})
	if strings.Join(compared, ",") != "name,version,flag" || strings.Join(ignored, ",") != "last_seen,synced_at" {
		t.Fatalf("列的划分不对：%v %v", compared, ignored)
	}
}

func TestOpenNeedsDSN(t *testing.T) {
	if _, err := Open(context.Background(), " "); err == nil || !strings.Contains(err.Error(), "OHPCD_DB_URL") {
		t.Fatalf("没有连接串时应当报错并写明变量名，得到 %v", err)
	}
}

// 平台上读出来的日期是时间类型，组件库里是文字：两边要能配上，值也要相同。
func TestCompareRowsDateColumns(t *testing.T) {
	daily := Table{Name: "npm_daily", Mirror: "npm_daily", Keys: []string{"date"}}
	comp := []Row{{"date": "2026-12-21", "new_adapted": int64(3)}}
	plat := []Row{{"date": time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), "new_adapted": int64(3)}}
	if res := CompareRows(daily, []string{"date", "new_adapted"}, comp, plat); res.Same != 1 || res.Unexplained() != 0 {
		t.Fatalf("每日快照按日期配对不对：%+v", res)
	}
	ps := Table{Name: "python_support", Mirror: "py_support", Keys: []string{"name"}}
	comp = []Row{{"name": "a", "success_date": "2026-12-20"}, {"name": "b", "success_date": nil}}
	plat = []Row{{"name": "a", "success_date": time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}, {"name": "b", "success_date": nil}}
	if res := CompareRows(ps, []string{"name", "success_date"}, comp, plat); res.Same != 2 || res.Unexplained() != 0 {
		t.Fatalf("成功日期的比较不对：%+v", res)
	}
}

// 组件库里的时间带毫秒时，与平台读出来的时间（精确到秒）算相同。
func TestNormalizeTimeText(t *testing.T) {
	a := Normalize("2024-01-02T03:04:05.000Z", false)
	b := Normalize(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), false)
	if a != b || a != "2024-01-02T03:04:05Z" {
		t.Fatalf("时间的写法应当相同：%q %q", a, b)
	}
	if Normalize("2024-01-02T03:04:05+08:00", false) != "2024-01-01T19:04:05Z" {
		t.Fatal("带时区的时间应当换成世界时")
	}
}

// 平台上有的是 Python 的 str(datetime) 写法的时间文字：与组件写的 RFC 3339 算同一个时刻。
func TestNormalizePythonTimeText(t *testing.T) {
	if Normalize("2026-12-20 18:12:20.259348+00:00", false) != "2026-12-20T18:12:20Z" {
		t.Fatal("Python 写法的时间应当换成同一种写法")
	}
	if Normalize("2026-12-20 18:12:20+00:00", false) != "2026-12-20T18:12:20Z" {
		t.Fatal("没有微秒时也要认")
	}
	if Normalize("2026-12-20", false) != "2026-12-20" || Normalize("v1 18:12:20", false) != "v1 18:12:20" {
		t.Fatal("不是时间的文字不改写")
	}
}

func top50(n int) string {
	items := make([]string, n)
	for i := range items {
		items[i] = `{"name":"p","downloads":1}`
	}
	return "[" + strings.Join(items, ",") + "]"
}

// 随运行的时刻变化的两列只比写法：下载量、排名、同步的时刻不同不算差别；写法不同（例如一边没有列到包）照旧算。
func TestCompareRowsShapeColumns(t *testing.T) {
	hot := table(t, "hot_packages_stats")
	comp := []Row{{"repo": "pypi", "payload": `{"total_packages":7346,"packages_with_downloads":120,"total_downloads":999,"top50":` + top50(50) + `}`}}
	plat := []Row{{"repo": "pypi", "payload": `{"total_packages":7345,"packages_with_downloads":119,"total_downloads":977,"top50":` + top50(50) + `}`}}
	res := CompareRows(hot, []string{"repo", "payload"}, comp, plat)
	if res.Same != 1 || res.Different != 0 || strings.Join(res.ColumnsShape, ",") != "payload" {
		t.Fatalf("数值不同不算差别：%+v", res)
	}
	// 列不到包时写出的载荷没有包：与平台上的写法不同，要算差别。
	comp[0]["payload"] = `{"total_packages":0,"packages_with_downloads":0,"total_downloads":0,"top50":[]}`
	res = CompareRows(hot, []string{"repo", "payload"}, comp, plat)
	if res.Same != 0 || res.Different != 1 || len(res.Examples) != 1 {
		t.Fatalf("列表的项数不同应当算差别：%+v", res)
	}
	if got := res.Examples[0].Columns["payload"]; !strings.Contains(got[0], "top50:[0]") || !strings.Contains(got[1], "top50:[50]") {
		t.Fatalf("例子应当写出两边的写法：%v", got)
	}
	// 同步的时刻：两边写入的时刻不同，只看是不是同一种时间的写法。
	state := Table{Name: "support_sync_state", Mirror: "support_sync_state", Keys: []string{"key"}}
	comp = []Row{{"key": "npm_last_sync_at", "value": "2026-12-21T02:40:21Z"}}
	plat = []Row{{"key": "npm_last_sync_at", "value": "2026-12-20 18:12:20.259348+00:00"}}
	if res := CompareRows(state, []string{"key", "value"}, comp, plat); res.Same != 1 || res.Unexplained() != 0 {
		t.Fatalf("同步的时刻不同不算差别：%+v", res)
	}
	plat[0]["value"] = "昨天"
	if res := CompareRows(state, []string{"key", "value"}, comp, plat); res.Different != 1 {
		t.Fatalf("不是时间的文字应当算差别：%+v", res)
	}
	// 不是这两张表时，同名的列照常比内容。
	other := Table{Name: "python_support", Mirror: "py_support", Keys: []string{"name"}}
	comp = []Row{{"name": "a", "value": "2026-12-21T02:40:21Z"}}
	plat = []Row{{"name": "a", "value": "2026-12-21T02:40:22Z"}}
	if res := CompareRows(other, []string{"name", "value"}, comp, plat); res.Different != 1 || res.ColumnsShape != nil {
		t.Fatalf("别的表里同名的列照常比：%+v", res)
	}
}

// 例子的条数可以调大：核对时把全部差别列出来。
func TestCompareRowsLimit(t *testing.T) {
	tab := Table{Name: "python_support", Mirror: "py_support", Keys: []string{"name"}}
	comp := []Row{{"name": "a"}, {"name": "b"}, {"name": "c"}}
	if res := CompareRows(tab, []string{"name"}, comp, nil); len(res.Examples) != 3 {
		t.Fatalf("少于上限时全部列出：%+v", res)
	}
	comp = make([]Row, 25)
	for i := range comp {
		comp[i] = Row{"name": strconv.Itoa(i)}
	}
	if res := CompareRows(tab, []string{"name"}, comp, nil); len(res.Examples) != MaxExamples {
		t.Fatalf("缺省最多 %d 条，得到 %d", MaxExamples, len(res.Examples))
	}
	if res := CompareRowsLimit(tab, []string{"name"}, comp, nil, 100); len(res.Examples) != 25 || res.OnlyComponent != 25 {
		t.Fatalf("调大后全部列出：%d %d", len(res.Examples), res.OnlyComponent)
	}
	if res := CompareRowsLimit(tab, []string{"name"}, comp, nil, 0); len(res.Examples) != MaxExamples {
		t.Fatal("0 用缺省值")
	}
}
