package platform

import (
	"bufio"
	"strings"
	"testing"
	"time"
)

// Literal：映像里的值按平台这一列的类型写成 SQL 的字面量。
func TestLiteral(t *testing.T) {
	cases := []struct {
		table, col string
		v          any
		want       string
	}{
		{"python_packages", "summary", nil, "NULL"},
		{"python_packages", "summary", "it's a \"test\"\nnext \\ line", "'it''s a \"test\"\nnext \\ line'"},
		{"python_packages", "summary", []byte("bytes"), "'bytes'"},
		{"python_packages", "tested", int64(3), "3"},
		{"python_packages", "tested", "0", "0"},
		{"python_packages", "tested", nil, "NULL"},
		{"python_packages", "pull_count", int64(45678901), "45678901"},
		{"python_packages", "uploaded_at", "2026-12-21T02:30:14Z", "'2026-12-21T02:30:14Z'::timestamptz"},
		{"python_packages", "uploaded_at", "2026-12-21 02:30:14", "'2026-12-21T02:30:14Z'::timestamptz"},
		{"python_packages", "uploaded_at", "", "NULL"},
		{"python_packages", "uploaded_at", nil, "NULL"},
		{"python_packages", "synced_at", time.Date(2026, 12, 21, 2, 30, 14, 500000000, time.FixedZone("+8", 8*3600)), "'2026-12-20T18:30:14.5Z'::timestamptz"},
		{"python_wheels", "filename", "a-1.0-cp312-cp312-ohos_aarch64.whl", "'a-1.0-cp312-cp312-ohos_aarch64.whl'"},
		{"python_wheels", "python_tag", "", "''"},
	}
	for _, c := range cases {
		got, err := Literal(c.table, c.col, c.v)
		if err != nil || got != c.want {
			t.Errorf("%s.%s %v：得到 %q、%v，要的是 %q", c.table, c.col, c.v, got, err, c.want)
		}
	}
	for _, bad := range []struct {
		col string
		v   any
	}{{"tested", "abc"}, {"tested", "40000"}, {"pull_count", "1.5"}, {"uploaded_at", "yesterday"}, {"summary", "a\x00b"}, {"summary", "\xff"}} {
		if _, err := Literal("python_packages", bad.col, bad.v); err == nil {
			t.Errorf("%s = %q 应当报错", bad.col, bad.v)
		}
	}
}

// 离线用的列的类型要与平台建表语句里的相同：平台的表改了这些列的类型时，这条测试先失败。
func TestLoadTypesMatchSchema(t *testing.T) {
	ddl := readSchema(t)
	spell := map[string]string{"text": "text", "timestamptz": "timestamp with time zone", "smallint": "smallint", "integer": "integer", "bigint": "bigint"}
	want := map[string]map[string]string{"python_packages": {"name": "text", "version": "text"}, "python_wheels": {}}
	for _, c := range specs["python_packages"].insert {
		want["python_packages"][c] = "text"
	}
	for _, c := range wheelColumns {
		want["python_wheels"][c] = "text"
	}
	for table, types := range loadTypes {
		for c, typ := range types {
			want[table][c] = typ
		}
	}
	for table, cols := range want {
		ddlTypes := ddlColumnTypes(t, ddl, table)
		for c, typ := range cols {
			got, ok := spell[ddlTypes[c]]
			if !ok {
				t.Errorf("建表语句里表 %s 没有列 %s，或者它的类型 %q 不在这条测试认得的几种里", table, c, ddlTypes[c])
			} else if got != typ {
				t.Errorf("表 %s 的列 %s：离线用的类型是 %s，建表语句里是 %s", table, c, typ, ddlTypes[c])
			}
		}
	}
}

// ddlColumnTypes 从建表语句里读出一张表各列的类型：只取类型那几个词（到 NOT NULL、DEFAULT 这类限定词以前），
// 不分大小写，写成几个词的（如 timestamp with time zone）合成一个。
func ddlColumnTypes(t *testing.T, ddl, table string) map[string]string {
	t.Helper()
	limits := map[string]bool{"not": true, "null": true, "default": true, "generated": true, "primary": true, "references": true, "unique": true, "check": true}
	in := false
	types := map[string]string{}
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
			var typ []string
			for _, w := range f[1:] {
				w = strings.TrimSuffix(w, ",")
				if limits[strings.ToLower(w)] {
					break
				}
				typ = append(typ, strings.ToLower(w))
			}
			if len(typ) > 0 {
				types[f[0]] = strings.Join(typ, " ")
			}
		}
	}
	return types
}
