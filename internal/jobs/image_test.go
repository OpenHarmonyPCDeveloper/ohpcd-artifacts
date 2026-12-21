package jobs

import (
	"context"
	"database/sql"
	"testing"
)

// reg_packages 的说明（架构会话第 20 条第三节第 1 点）：conan 这件事取不到说明，取到的说明是空（NULL 或空串）时
// 保留原来的值；取到了新的说明时改写。制品仓同步的写法不变：用取到的值改写。
func TestRegPackagesDescription(t *testing.T) {
	f := newFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	ts := "2026-12-21T00:00:00Z"
	exec := func(stmt string, name, version string, description any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, stmt, name, version, "compression", description, ts, ts, "", 0, "", "", ts); err != nil {
			t.Fatal(err)
		}
	}
	description := func(name, version string) (string, bool) {
		t.Helper()
		var d sql.NullString
		if err := st.DB().QueryRowContext(ctx, `SELECT description FROM reg_packages WHERE name = ? AND version = ?`, name, version).Scan(&d); err != nil {
			t.Fatal(err)
		}
		return d.String, d.Valid
	}
	exec(regPackagesInsert, "zlib", "1.2.13", "制品仓同步写的说明")
	exec(regPackagesInsert, "openssl", "3.2.1", "制品仓同步写的说明")
	exec(regPackagesInsert, "curl", "8.5.0", "制品仓同步写的说明")
	// 取到的说明是空：保留原来的值。
	exec(regPackagesInsertKeepDescription, "zlib", "1.2.13", "")
	if d, ok := description("zlib", "1.2.13"); !ok || d != "制品仓同步写的说明" {
		t.Fatalf("说明是空串时应当保留原值：%q %v", d, ok)
	}
	exec(regPackagesInsertKeepDescription, "openssl", "3.2.1", nil)
	if d, ok := description("openssl", "3.2.1"); !ok || d != "制品仓同步写的说明" {
		t.Fatalf("说明是 NULL 时应当保留原值：%q %v", d, ok)
	}
	// 取到了新的说明：改写。
	exec(regPackagesInsertKeepDescription, "zlib", "1.2.13", "新的说明")
	if d, _ := description("zlib", "1.2.13"); d != "新的说明" {
		t.Fatalf("取到了新的说明时应当改写：%q", d)
	}
	// 制品仓同步的写法不变：用取到的值改写（取到空就写成空）。
	exec(regPackagesInsert, "curl", "8.5.0", "新的说明")
	if d, _ := description("curl", "8.5.0"); d != "新的说明" {
		t.Fatalf("制品仓同步取到了新的说明时应当改写：%q", d)
	}
	exec(regPackagesInsert, "curl", "8.5.0", "")
	if d, _ := description("curl", "8.5.0"); d != "" {
		t.Fatalf("制品仓同步取到空串时照旧写成空：%q", d)
	}
}

// 旧采集清理 reg_packages 时看的是「网页地址里带这个仓库名」的行（%/conan/%）。
// 映像里的样式曾经写成 %/conan/（要求地址以它结尾），一行也匹配不到。
func TestPurgeImageMatchesRepositoryInWebURL(t *testing.T) {
	f := newFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	ts := "2026-12-21T00:00:00Z"
	insert := func(name, version, web string) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, regPackagesInsert, name, version, "compression", "d", ts, ts,
			"", 5, web, "someone", ts); err != nil {
			t.Fatal(err)
		}
	}
	url := func(name string) string { return "https://cnb.cool/OpenHarmonyPCDeveloper/Conan/-/registries/" + name }
	// 本次列表里的 5 个包，加上一个不在列表里的旧包；另有一行是 Conan 采集写的，没有网页地址。
	keep := []string{"zlib", "openssl", "curl", "jsoncpp", "fmt"}
	for _, n := range keep {
		insert(n, "1.0", url(n))
	}
	insert("oldpkg", "2.0", url("oldpkg"))
	insert("from-conan-collector", "3.0", "")
	// purge 在一个事务里做；读映像要在事务结束以后（写事务没有结束时，别的连接读不到）。
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := purgeImage(ctx, tx, "reg_packages", regURLPattern("conan"), keep, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("应当删掉 oldpkg 这 1 行，实际 %d", deleted)
	}
	for name, want := range map[string]int{"zlib": 1, "oldpkg": 0, "from-conan-collector": 1} {
		if n := countRows(t, st, `SELECT COUNT(*) FROM reg_packages WHERE name = ?`, name); n != want {
			t.Fatalf("%s 应当剩 %d 行，实际 %d", name, want, n)
		}
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM reg_packages`); n != 6 {
		t.Fatalf("一共应当剩 6 行，实际 %d", n)
	}

	// 对照：以前的样式一行也匹配不到；保护仍然有效（列表里的包名少于映像里的 60% 时不删）。
	insert("oldpkg", "2.0", url("oldpkg"))
	for _, c := range []struct {
		pattern string
		keep    []string
	}{{"%/conan/", keep}, {regURLPattern("conan"), []string{"zlib"}}} {
		tx, err := st.DB().BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		deleted, err := purgeImage(ctx, tx, "reg_packages", c.pattern, c.keep, true)
		_ = tx.Rollback()
		if err != nil || deleted != 0 {
			t.Fatalf("样式 %q 不应当删除任何一行：%d %v", c.pattern, deleted, err)
		}
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM reg_packages WHERE name = 'oldpkg'`); n != 1 {
		t.Fatal("oldpkg 应当还在")
	}
}
