package jobs

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// 抄入适配包行（架构会话第 20 条第二节第 2 点，做法 A）：只抄平台表里 @ohos-ports/ 下、类型是 adapted、并且组件的库里
// 没有的行；已有的行不覆盖；各列照平台上的值。再运行一次什么都不抄。平台那一边在本机用 SQLite 代替。
func TestSeedAdapted(t *testing.T) {
	f := newFixture(t)
	pdb, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pdb.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// 列与平台的表相同（时间是文字，代替平台上的时间类型）。
	exec(`CREATE TABLE npm_packages (name TEXT NOT NULL UNIQUE, version TEXT, type TEXT NOT NULL,
	    is_platform_binary INTEGER NOT NULL DEFAULT 0, published_at TEXT, first_seen TEXT NOT NULL, last_seen TEXT NOT NULL)`)
	exec(`INSERT INTO npm_packages VALUES
	    ('@ohos-ports/a', '1.0.0', 'adapted', 0, '2024-01-02T03:04:05.123Z', '2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z'),
	    ('@ohos-ports/b', '2.0.0', 'adapted', 1, NULL, '2026-02-01T00:00:00Z', '2026-06-02T00:00:00Z'),
	    ('@ohos-ports/c', '3.0.0', 'adapted', 0, NULL, '2026-03-01T00:00:00Z', '2026-06-03T00:00:00Z'),
	    ('@ohos-ports/d', NULL, 'adapted', 0, NULL, '2026-03-01T00:00:00Z', '2026-06-03T00:00:00Z'),
	    ('lodash', '4.17.21', 'compatible', 0, NULL, '2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z'),
	    ('bad-adapted', '1.0.0', 'adapted', 0, NULL, '2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z'),
	    ('@ohos-ports/compat', '1.0.0', 'compatible', 0, NULL, '2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z'),
	    ('@Ohos-Ports/upper', '1.0.0', 'adapted', 0, NULL, '2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z')`)

	// 组件的库里已经有 c：平台上的值不覆盖它。
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO npm_packages (name, version, type, is_platform_binary, published_at, first_seen, last_seen)
	    VALUES ('@ohos-ports/c', '9.9.9', 'adapted', 1, '2020-01-01T00:00:00Z', '2025-01-01T00:00:00Z', '2025-01-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	st.Close()

	rep, err := seedAdapted(ctx, pdb, f.paths, f.log)
	if err != nil {
		t.Fatal(err)
	}
	// 平台上的适配包行：a、b、c、d（大小写不同的 upper 不算，范围要分清大小写）。
	if want := (SeedReport{PlatformAdapted: 4, Inserted: 3, Present: 1}); rep != want {
		t.Fatalf("结果不对：得到 %+v，要的是 %+v", rep, want)
	}
	readRows := func() []string {
		t.Helper()
		rows, err := st.DB().Query(`SELECT name, version, type, is_platform_binary, COALESCE(published_at, '-'),
		    first_seen, last_seen FROM npm_packages ORDER BY name`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var name string
			var version sql.NullString
			var typ string
			var binary int
			var published, first, last string
			if err := rows.Scan(&name, &version, &typ, &binary, &published, &first, &last); err != nil {
				t.Fatal(err)
			}
			got = append(got, strings.Join([]string{name, version.String, typ, strconv.Itoa(binary), published, first, last}, " "))
		}
		return got
	}
	st, err = OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// 抄进来的行各列照平台上的值：发布时间写成世界时、精确到秒；c 是组件库里原来的行；d 的版本是空的。
	want := []string{
		"@ohos-ports/a 1.0.0 adapted 0 2024-01-02T03:04:05Z 2026-01-01T00:00:00Z 2026-06-01T00:00:00Z",
		"@ohos-ports/b 2.0.0 adapted 1 - 2026-02-01T00:00:00Z 2026-06-02T00:00:00Z",
		"@ohos-ports/c 9.9.9 adapted 1 2020-01-01T00:00:00Z 2025-01-01T00:00:00Z 2025-01-02T00:00:00Z",
		"@ohos-ports/d  adapted 0 - 2026-03-01T00:00:00Z 2026-06-03T00:00:00Z",
	}
	if got := readRows(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("组件库里的行不对：\n得到：\n%s\n要是：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// 运行记录里有这一次运行，细节里记着抄进去的包名。
	var details string
	if err := st.DB().QueryRow(`SELECT details FROM runs WHERE job = ?`, SeedJob).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if details != `{"inserted_names":["@ohos-ports/a","@ohos-ports/b","@ohos-ports/d"]}` {
		t.Fatalf("运行记录的细节不对：%s", details)
	}

	// 再运行一次：组件的库里都有了，什么都不抄。
	rep, err = seedAdapted(ctx, pdb, f.paths, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if want := (SeedReport{PlatformAdapted: 4, Inserted: 0, Present: 4}); rep != want {
		t.Fatalf("第二次运行的结果不对：得到 %+v，要的是 %+v", rep, want)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM npm_packages`); n != 4 {
		t.Fatalf("第二次运行以后行数不对：%d", n)
	}
	// 状态文件里没有这一步（状态文件里只有定时运行的那几件事）。
	if _, err := ReadStatus(f.paths); err == nil {
		t.Fatal("抄入这一步不该写状态文件")
	}
}

// 没有 OHPCD_DB_URL 时说清原因；support 这件事正在运行时这一步不运行；平台的表读不了时出错，组件的库不变。
func TestSeedAdaptedGuards(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := RunSeedAdapted(ctx, config.Secrets{}, f.paths, f.log); err == nil || !strings.Contains(err.Error(), "OHPCD_DB_URL") {
		t.Fatalf("没有 OHPCD_DB_URL 时应当报错：%v", err)
	}
	pdb, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pdb.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// support 这件事正在运行：这一步不运行（返回「已有运行在进行」），平台的表读了也不写。
	exec(`CREATE TABLE npm_packages (name TEXT NOT NULL UNIQUE, version TEXT, type TEXT NOT NULL,
	    is_platform_binary INTEGER NOT NULL DEFAULT 0, published_at TEXT, first_seen TEXT NOT NULL, last_seen TEXT NOT NULL)`)
	exec(`INSERT INTO npm_packages VALUES ('@ohos-ports/a', '1.0.0', 'adapted', 0, NULL, '2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z')`)
	release, err := Acquire(f.paths, "support")
	if err != nil {
		t.Fatal(err)
	}
	_, err = seedAdapted(ctx, pdb, f.paths, f.log)
	release()
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("support 正在运行时应当返回已有运行在进行：%v", err)
	}
	// 平台的表少了列：出错；读平台的表在打开组件的库以前，组件的库里没有写进任何行。
	exec(`DROP TABLE npm_packages`)
	exec(`CREATE TABLE npm_packages (name TEXT, version TEXT)`)
	exec(`INSERT INTO npm_packages VALUES ('@ohos-ports/a', '1.0.0')`)
	if _, err := seedAdapted(ctx, pdb, f.paths, f.log); err == nil || !strings.Contains(err.Error(), "读平台的表") {
		t.Fatalf("平台的表读不了时应当报错：%v", err)
	}
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if n := countRows(t, st, `SELECT COUNT(*) FROM npm_packages`); n != 0 {
		t.Fatalf("出错时不该写组件的库：%d 行", n)
	}
}
