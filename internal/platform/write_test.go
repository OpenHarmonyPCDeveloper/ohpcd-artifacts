package platform

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestUpsertSQL(t *testing.T) {
	sp := specs["support_sync_state"]
	got := upsertSQL("support_sync_state", sp, 2, ApplyOptions{})
	want := `INSERT INTO "support_sync_state" ("key", "value") VALUES ($1,$2),($3,$4)` +
		` ON CONFLICT ("key") DO UPDATE SET value = excluded.value`
	if got != want {
		t.Fatalf("语句不对：\n%s\n要的是\n%s", got, want)
	}
	sp = specs["python_packages"]
	got = upsertSQL("python_packages", sp, 2, ApplyOptions{})
	if !strings.Contains(got, `ON CONFLICT ("name", "version") DO UPDATE SET version = excluded.version,`) ||
		!strings.Contains(got, "$40)") || strings.Contains(got, "$41") {
		t.Fatalf("两行、每行 20 列的语句不对：\n%s", got)
	}
	if strings.Contains(got, `"created_at"`) || strings.Contains(got, "created_at =") {
		t.Fatalf("created_at 不该写：%s", got)
	}
}

// reg_packages 的说明一列：制品仓同步用映像里的值改写；conan 这件事（KeepEmptyDescription）在映像里是空时
// 保留平台里的值（架构会话第 20 条第三节第 1 点）。别的表不受这个开关影响。
func TestUpsertSQLKeepDescription(t *testing.T) {
	sp := specs["reg_packages"]
	plain := upsertSQL("reg_packages", sp, 1, ApplyOptions{})
	if !strings.Contains(plain, "description = excluded.description,") || strings.Contains(plain, "NULLIF") {
		t.Fatalf("制品仓同步的写法应当是用映像里的值改写：%s", plain)
	}
	keep := upsertSQL("reg_packages", sp, 1, ApplyOptions{KeepEmptyDescription: true})
	if !strings.Contains(keep, descriptionUpdate+", deps = excluded.deps,") || strings.Contains(keep, "description = excluded.description,") {
		t.Fatalf("conan 这件事的写法应当是映像里为空就保留平台里的值：%s", keep)
	}
	// 除了说明一列，其余相同。
	if strings.Replace(keep, descriptionUpdate, "description = excluded.description", 1) != plain {
		t.Fatalf("两种写法只应当差说明一列：\n%s\n%s", plain, keep)
	}
	if got := upsertSQL("python_packages", specs["python_packages"], 1, ApplyOptions{KeepEmptyDescription: true}); strings.Contains(got, "NULLIF") {
		t.Fatalf("别的表不受这个开关影响：%s", got)
	}
}

// 只插入（InsertOnly，只写 Python 两张表的方式）：按唯一键插入平台里没有的行，已有的行不改——语句里没有
// 「DO UPDATE SET」，冲突时什么都不做。带不带 KeepEmptyDescription 都一样。
func TestUpsertSQLInsertOnly(t *testing.T) {
	sp := specs["python_packages"]
	got := upsertSQL("python_packages", sp, 2, ApplyOptions{InsertOnly: true})
	if !strings.Contains(got, `INSERT INTO "python_packages" (`) || !strings.Contains(got, "$40)") || strings.Contains(got, "$41") {
		t.Fatalf("两行、每行 20 列的语句不对：\n%s", got)
	}
	if !strings.HasSuffix(got, `ON CONFLICT ("name", "version") DO NOTHING`) {
		t.Fatalf("只插入时冲突应当什么都不做：%s", got)
	}
	if strings.Contains(got, "DO UPDATE") || strings.Contains(got, "excluded.") {
		t.Fatalf("只插入时不该有更新：%s", got)
	}
	sp = specs["reg_packages"]
	if got := upsertSQL("reg_packages", sp, 1, ApplyOptions{InsertOnly: true, KeepEmptyDescription: true}); strings.Contains(got, "NULLIF") {
		t.Fatalf("只插入时不该带保留说明的写法：%s", got)
	}
}

// 写法里的列都要是平台表里真有的列：平台改了列而约定没跟上时，这条测试先失败。
func TestSpecColumnsExistInPlatformSchema(t *testing.T) {
	ddl := readSchema(t)
	for name, sp := range specs {
		cols := ddlColumns(t, ddl, name)
		if len(cols) == 0 {
			t.Fatalf("建表语句里没有表 %s", name)
		}
		table, _ := TableByName(name)
		for _, c := range append(append([]string{}, table.Keys...), sp.insert...) {
			if !cols[c] {
				t.Errorf("表 %s 的写法用到平台没有的列 %s", name, c)
			}
		}
		for _, u := range sp.update {
			// SET 的各项里出现的列（excluded. 后面的与表名. 后面的）也都要有。
			for _, m := range regexp.MustCompile(`(?:excluded|`+name+`)\.(\w+)`).FindAllStringSubmatch(u, -1) {
				if !cols[m[1]] {
					t.Errorf("表 %s 的更新用到平台没有的列 %s：%s", name, m[1], u)
				}
			}
		}
	}
	// python_wheels 没有映像的写法：它的行由组件库得出，在 wheels.go 里写（只写 Python 两张表的方式）。
	if _, ok := specs["python_wheels"]; ok {
		t.Errorf("python_wheels 由 wheels.go 写，不该有映像的写法")
	}
	if InsertColumns("python_wheels") != nil || InsertColumns("nope") != nil {
		t.Fatal("没有写法的表应当返回空")
	}
	if len(InsertColumns("npm_packages")) != 7 {
		t.Fatal("npm_packages 应当写 7 列")
	}
}

func readSchema(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "platform", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ddlColumns 从建表语句里数出一张表的列名。
func ddlColumns(t *testing.T, ddl, table string) map[string]bool {
	t.Helper()
	in := false
	cols := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(ddl))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "CREATE TABLE"):
			in = strings.Contains(line, table+" ")
		case in && line == ");":
			in = false
		case in:
			f := strings.Fields(line)
			if len(f) >= 2 && !strings.HasPrefix(line, "--") {
				cols[f[0]] = true
			}
		}
	}
	return cols
}

func TestColumnValue(t *testing.T) {
	cols := []column{{"uploaded_at", "timestamp with time zone"}, {"success_date", "date"}, {"tested", "smallint"},
		{"pull_count", "integer"}, {"is_platform_binary", "SMALLINT"}, {"name", "text"}, {"deps", "text"}, {"flag", "character varying"}}
	cases := []struct {
		col  string
		v    any
		want any
	}{
		{"uploaded_at", "2026-12-21T02:30:14Z", time.Date(2026, 12, 21, 2, 30, 14, 0, time.UTC)},
		{"uploaded_at", "2024-01-02T03:04:05.123Z", time.Date(2024, 1, 2, 3, 4, 5, 123000000, time.UTC)},
		{"uploaded_at", "2026-12-21 02:30:14", time.Date(2026, 12, 21, 2, 30, 14, 0, time.UTC)},
		{"uploaded_at", "", nil},
		{"uploaded_at", nil, nil},
		{"uploaded_at", int64(5), "err"},
		{"success_date", "2026-12-20", "2026-12-20"},
		{"success_date", "2026-12-20T00:00:00Z", "2026-12-20"},
		{"success_date", nil, nil},
		{"success_date", "2026-13-40", "err"},
		{"tested", int64(1), int16(1)},
		{"tested", "0", int16(0)},
		{"tested", int64(70000), "err"},
		{"pull_count", int64(123456), int32(123456)},
		{"pull_count", int64(1 << 40), "err"},
		{"is_platform_binary", int64(1), int16(1)},
		{"name", "numpy", "numpy"},
		{"name", nil, nil},
		{"name", []byte("bytes"), "bytes"},
		{"deps", "[]", "[]"},
		{"flag", "是", "是"},
	}
	for _, c := range cases {
		got, err := columnValue(cols, c.col, c.v)
		if c.want == "err" {
			if err == nil {
				t.Errorf("%s <- %v 应当出错，得到 %v", c.col, c.v, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s <- %v 出错：%v", c.col, c.v, err)
			continue
		}
		if c.want == nil {
			if got != nil {
				t.Errorf("%s <- %v 应当是空，得到 %v", c.col, c.v, got)
			}
			continue
		}
		if !same(got, c.want) {
			t.Errorf("%s <- %v 得到 %#v，要的是 %#v", c.col, c.v, got, c.want)
		}
	}
}

// same 比较两个值；时间按时刻比。
func same(a, b any) bool {
	if x, ok := a.(time.Time); ok {
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	}
	return a == b
}

func TestContainsPatternAndEscape(t *testing.T) {
	if lit, ok := containsPattern("%/conan/%"); !ok || lit != "/conan/" {
		t.Fatalf("%%/conan/%% 应当取出 /conan/：%q %v", lit, ok)
	}
	for _, bad := range []string{"", "%/conan/", "/conan/%", "conan"} {
		if _, ok := containsPattern(bad); ok {
			t.Errorf("%q 不是「%%…%%」的写法", bad)
		}
	}
	if got := escapeLike(`a_b%c\d`); got != `a\_b\%c\\d` {
		t.Fatalf("转义不对：%s", got)
	}
}

func TestEnoughNames(t *testing.T) {
	for _, c := range []struct {
		a, b int
		want bool
	}{{60, 100, true}, {7346, 7346, true}, {59, 100, false}, {0, 0, true}, {1, 1, true}, {0, 10, false}} {
		if enoughNames(c.a, c.b) != c.want {
			t.Errorf("enoughNames(%d, %d) 应当是 %v", c.a, c.b, c.want)
		}
	}
}

func TestDistinctNames(t *testing.T) {
	rows := []Row{{"name": "a", "web_url": "https://x/Conan/-/registries/a"}, {"name": "b", "web_url": nil},
		{"name": "a", "web_url": "https://x/conan/-/registries/a"}, {"name": "", "web_url": ""}, {"name": "c", "web_url": "https://x/other/-/registries/c"}}
	if got := distinctNames(rows, nil); strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("全部的包名不对：%v", got)
	}
	if got := distinctNames(rows, func(r Row) bool { return strings.Contains(strings.ToLower(asText(r["web_url"])), "/conan/") }); strings.Join(got, ",") != "a" {
		t.Fatalf("匹配样式的包名不对：%v", got)
	}
}

func TestApplyRefusesWhatItShouldNotWrite(t *testing.T) {
	ctx := context.Background()
	wheels, _ := TableByName("python_wheels")
	if _, err := Apply(ctx, nil, wheels, nil, ApplyOptions{}); err == nil || !strings.Contains(err.Error(), "不在这里写") {
		t.Fatalf("python_wheels 应当拒绝（它由 ApplyWheels 写）：%v", err)
	}
	ps, _ := TableByName("python_support")
	if _, err := Apply(ctx, nil, ps, nil, ApplyOptions{}); err == nil || !strings.Contains(err.Error(), ErrMirrorEmpty.Error()) {
		t.Fatalf("空的映像应当拒绝：%v", err)
	}
	// 只写不删的表，映像是空的也不拒绝。
	for name, sp := range specs {
		if sp.allowEmpty == sp.hasDelete {
			t.Errorf("表 %s：只写不删的表才允许映像为空", name)
		}
	}
	if missing := missingColumns([]column{{"name", "text"}}, []string{"name", "version"}); strings.Join(missing, ",") != "version" {
		t.Fatalf("缺的列应当是 version：%v", missing)
	}
}
