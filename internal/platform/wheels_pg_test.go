package platform

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// python_wheels（只写 Python 两张表的方式）：按文件名插入平台里没有的行，已有的同一文件名的行不改，不删任何行。
// size 写组件库里的大小，没有取到时写 0（表示未知，计入 WithoutSize），编号为 aarch64；没有值的 python_tag、abi_tag 写空串；
// 包名与版本在 python_packages 里找不到的行跳过并计数（WithoutPackage）；同一个文件名只写一行。
func TestApplyWheelsInsertsOnly(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	exec(t, db, `INSERT INTO python_packages (name, version, category, status) VALUES
	    ('numpy', '2.2.6', 'utilities', 'adapted'), ('numpy', '1.26.4', 'utilities', 'adapted'), ('gsd', '5.0.1', 'utilities', 'adapted')`)
	exec(t, db, `INSERT INTO python_wheels (package_id, arch, python_tag, abi_tag, platform_tag, filename, size, sha256)
	    VALUES ((SELECT id FROM python_packages WHERE name = 'gsd' AND version = '5.0.1'), 'aarch64', 'cp311', 'abi3',
	            'ohos_aarch64', 'gsd-5.0.1-cp311-abi3-ohos_aarch64.whl', 123, '平台里的值')`)
	wheels := []WheelRow{
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", PythonTag: "cp312", ABITag: "cp312", PlatformTag: "ohos_aarch64", SHA256: "a1",
			Size: 160460, Known: true},
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", PythonTag: "cp313", ABITag: "cp313", PlatformTag: "ohos_aarch64", SHA256: "a2",
			Size: 178744, Known: true},
		{Name: "gsd", Version: "5.0.1", Filename: "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", PythonTag: "cp311", ABITag: "abi3", PlatformTag: "ohos_aarch64", SHA256: "这一次的值",
			Size: 200000, Known: true},
		{Name: "no-such-pkg", Version: "1.0", Filename: "no_such_pkg-1.0-cp312-cp312-ohos_aarch64.whl", PythonTag: "cp312", ABITag: "cp312", PlatformTag: "ohos_aarch64", SHA256: "x"},
		{Name: "numpy", Version: "1.26.4", Filename: "numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", PlatformTag: "ohos_aarch64"},
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", PythonTag: "cp312", ABITag: "cp312", PlatformTag: "ohos_aarch64", SHA256: "重复的一行"},
		{Name: "numpy", Version: "2.2.6", Filename: "", PlatformTag: "ohos_aarch64"},
	}
	res, err := ApplyWheels(ctx, db, wheels)
	if err != nil {
		t.Fatal(err)
	}
	if res.Table != "python_wheels" || res.Rows != 5 || res.Inserted != 3 || res.Skipped != 1 || res.WithoutPackage != 1 || res.WithoutSize != 1 ||
		res.Deleted != 0 || res.DeleteSkipped != "只插入，不删除" {
		t.Fatalf("第一次写的结果不对：%+v", res)
	}
	if got := count(t, ctx, db, "python_wheels", "TRUE"); got != 4 {
		t.Fatalf("平台里应当有 4 行（原有的 1 行加插入的 3 行），实际 %d", got)
	}
	rows := platformRows(t, ctx, db, "python_wheels")
	// 平台里已有的同一文件名的行不改（这一次给的大小不写进去）。
	if r := one(t, rows, "filename", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl"); cell(r, "size") != "123" || cell(r, "sha256") != "平台里的值" {
		t.Fatalf("平台里已有的行不应当改：%v", r)
	}
	// 插入的行：指向 python_packages 里同包名同版本的那一行，size 是组件库里的大小（没有取到时是 0），编号 aarch64。
	for fn, c := range map[string]struct{ ver, size string }{
		"numpy-2.2.6-cp312-cp312-ohos_aarch64.whl":  {"2.2.6", "160460"},
		"numpy-2.2.6-cp313-cp313-ohos_aarch64.whl":  {"2.2.6", "178744"},
		"numpy-1.26.4-cp312-cp312-ohos_aarch64.whl": {"1.26.4", "0"},
	} {
		r := one(t, rows, "filename", fn)
		var wantID string
		if err := db.QueryRowContext(ctx, `SELECT id::text FROM python_packages WHERE name = 'numpy' AND version = $1`, c.ver).Scan(&wantID); err != nil {
			t.Fatal(err)
		}
		if cell(r, "package_id") != wantID || cell(r, "size") != c.size || cell(r, "arch") != "aarch64" || r["uploaded_at"] == nil {
			t.Fatalf("%s 这一行不对：%v", fn, r)
		}
	}
	// 没有值的 python_tag、abi_tag 写空串（平台的表里这几列不能为空）。
	if got := count(t, ctx, db, "python_wheels", "filename = 'numpy-1.26.4-cp312-cp312-ohos_aarch64.whl' AND python_tag = '' AND abi_tag = ''"); got != 1 {
		t.Fatal("没有值的 python_tag、abi_tag 应当是空串")
	}
	if got := count(t, ctx, db, "python_wheels", "filename LIKE 'no_such_pkg%'"); got != 0 {
		t.Fatal("python_packages 里没有这个包版本，这一行应当跳过")
	}
	// 再写一遍：一行也不插入，已有的 4 行都算跳过；找不到包的那一行仍然计数。
	res, err = ApplyWheels(ctx, db, wheels)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 5 || res.Inserted != 0 || res.Skipped != 4 || res.WithoutPackage != 1 || res.WithoutSize != 0 {
		t.Fatalf("再写一遍的结果不对：%+v", res)
	}
	if got := count(t, ctx, db, "python_wheels", "TRUE"); got != 4 {
		t.Fatalf("再写一遍不应当多出行，实际 %d 行", got)
	}
	// 没有任何一行：不出错，也不动平台里的行。
	res, err = ApplyWheels(ctx, db, nil)
	if err != nil || res.Rows != 0 || res.Inserted != 0 || res.WithoutPackage != 0 || res.WithoutSize != 0 {
		t.Fatalf("没有行时不对：%+v %v", res, err)
	}
	if got := count(t, ctx, db, "python_wheels", "TRUE"); got != 4 {
		t.Fatal("没有行时平台里的行不应当变")
	}
	// 第一行就没有 python_tag、abi_tag、sha256 时也写得进去（空串）；大小没有取到时 size 是 0。
	res, err = ApplyWheels(ctx, db, []WheelRow{{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-py3-none-ohos_aarch64.whl", PlatformTag: "ohos_aarch64"}})
	if err != nil || res.Inserted != 1 || res.WithoutPackage != 0 || res.WithoutSize != 1 {
		t.Fatalf("第一行没有标签时不对：%+v %v", res, err)
	}
	if got := count(t, ctx, db, "python_wheels", "filename = 'numpy-2.2.6-py3-none-ohos_aarch64.whl' AND python_tag = '' AND abi_tag = '' AND sha256 = '' AND size = 0"); got != 1 {
		t.Fatal("没有值的列应当是空串，没有取到的大小应当是 0")
	}
}

// python_wheels 的 uploaded_at：写文件所属版本标签的推送时间（换成世界时）；没有推送时间的行取表的默认值（插入的时刻），
// 行数记在 WithoutPushTime 里；推送时间不是带时区的写法、读不出来时拒绝写，说出是哪个文件，一行也不写。
func TestApplyWheelsUploadedAt(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	exec(t, db, `INSERT INTO python_packages (name, version, category, status) VALUES ('numpy', '2.2.6', 'utilities', 'adapted')`)
	before := time.Now().UTC()
	res, err := ApplyWheels(ctx, db, []WheelRow{
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", PlatformTag: "ohos_aarch64",
			PushAt: "2026-12-17T06:15:17.000+08:00"},
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", PlatformTag: "ohos_aarch64", PushAt: "  "},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 2 || res.WithoutPushTime != 1 {
		t.Fatalf("结果不对：%+v", res)
	}
	var withPush, withoutPush time.Time
	if err := db.QueryRowContext(ctx, `SELECT uploaded_at FROM python_wheels WHERE filename = 'numpy-2.2.6-cp312-cp312-ohos_aarch64.whl'`).Scan(&withPush); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 16, 22, 15, 17, 0, time.UTC); !withPush.Equal(want) {
		t.Errorf("有推送时间的行：uploaded_at 应当是推送时间换成世界时 %s，实际 %s", want, withPush)
	}
	if err := db.QueryRowContext(ctx, `SELECT uploaded_at FROM python_wheels WHERE filename = 'numpy-2.2.6-cp313-cp313-ohos_aarch64.whl'`).Scan(&withoutPush); err != nil {
		t.Fatal(err)
	}
	if withoutPush.Before(before) {
		t.Errorf("没有推送时间的行：uploaded_at 应当是插入的时刻（不早于 %s），实际 %s", before, withoutPush)
	}
	// 读不出来的推送时间：拒绝写，这一批一行也不写。
	bad := []WheelRow{
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp314-cp314-ohos_aarch64.whl", PlatformTag: "ohos_aarch64", PushAt: "2026-12-17 06:15:17"},
		{Name: "numpy", Version: "2.2.6", Filename: "numpy-2.2.6-cp315-cp315-ohos_aarch64.whl", PlatformTag: "ohos_aarch64"},
	}
	if _, err := ApplyWheels(ctx, db, bad); err == nil || !strings.Contains(err.Error(), "numpy-2.2.6-cp314-cp314-ohos_aarch64.whl") || !strings.Contains(err.Error(), "不是能认的时间") {
		t.Fatalf("推送时间读不出来时应当拒绝并说出文件：%v", err)
	}
	if got := count(t, ctx, db, "python_wheels", "TRUE"); got != 2 {
		t.Fatalf("被拒绝的这一批一行也不该写进去，平台里应当还是 2 行，实际 %d 行", got)
	}
}

// 行数多时分成几条语句（每 500 行一条），后面几条的参数编号接着往下数：1,205 行都写得进去。
func TestApplyWheelsManyRows(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	exec(t, db, `INSERT INTO python_packages (name, version, category, status) VALUES ('bulk', '1.0', 'utilities', 'adapted')`)
	var wheels []WheelRow
	for i := 0; i < 1205; i++ {
		wheels = append(wheels, WheelRow{Name: "bulk", Version: "1.0", Filename: fmt.Sprintf("bulk-1.0-cp312-cp312-ohos_aarch64-%04d.whl", i),
			PythonTag: "cp312", ABITag: "cp312", PlatformTag: "ohos_aarch64", SHA256: fmt.Sprintf("%04x", i)})
	}
	res, err := ApplyWheels(ctx, db, wheels)
	if err != nil {
		t.Fatal(err)
	}
	// 这一批行的大小都没有取到：都计入 WithoutSize。
	if res.Rows != 1205 || res.Inserted != 1205 || res.Skipped != 0 || res.WithoutPackage != 0 || res.WithoutSize != 1205 {
		t.Fatalf("1,205 行的结果不对：%+v", res)
	}
	if got := count(t, ctx, db, "python_wheels", "platform_tag = 'ohos_aarch64' AND python_tag = 'cp312' AND size = 0"); got != 1205 {
		t.Fatalf("平台里应当有 1,205 行，实际 %d", got)
	}
	if got := count(t, ctx, db, "python_wheels", "filename = 'bulk-1.0-cp312-cp312-ohos_aarch64-1204.whl' AND sha256 = '04b4'"); got != 1 {
		t.Fatal("最后一行的值不对")
	}
	// 带上大小再写（这一批删掉以后重写）：后面几条语句里的参数编号也接着往下数，最后一条语句里的那一行的大小也要对。
	for i := range wheels {
		wheels[i].Size, wheels[i].Known = int64(1000+i), true
	}
	exec(t, db, `DELETE FROM python_wheels WHERE filename LIKE 'bulk-%'`)
	res, err = ApplyWheels(ctx, db, wheels)
	if err != nil || res.Inserted != 1205 || res.WithoutSize != 0 {
		t.Fatalf("带大小再写一遍的结果不对：%+v %v", res, err)
	}
	var size int64
	if err := db.QueryRowContext(ctx, `SELECT size FROM python_wheels WHERE filename = 'bulk-1.0-cp312-cp312-ohos_aarch64-1204.whl'`).Scan(&size); err != nil || size != 1000+1204 {
		t.Fatalf("最后一行的大小不对：%v %d", err, size)
	}
}

// 平台的 python_wheels 少了要写的列时拒绝写，说出少的是哪一列。
func TestApplyWheelsRefusesMissingColumn(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	exec(t, db, `ALTER TABLE python_wheels RENAME COLUMN sha256 TO sha256_x`)
	_, err := ApplyWheels(ctx, db, []WheelRow{{Name: "a", Version: "1.0", Filename: "a-1.0-cp312-cp312-ohos_aarch64.whl", PlatformTag: "ohos_aarch64"}})
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("少了列时应当拒绝并说出列名：%v", err)
	}
}

// python_packages 只插入（只写 Python 两张表的方式）：平台里没有的行插入，已有的行不改，不删任何行——
// 包名不在映像里的行、版本写作 latest 的行都留着，即使带着删除的开关（Purge）也不删。
func TestApplyPythonPackagesInsertOnly(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "python_packages")
	exec(t, db, `INSERT INTO python_packages (name, version, category, status, summary) VALUES
	    ('old', '1.0', 'utilities', 'adapted', '平台里的说明'), ('a', 'latest', 'utilities', 'adapted', ''),
	    ('a', '1.0', 'utilities', 'adapted', '平台里的说明')`)
	pkg := func(name, version string) Row {
		return Row{"name": name, "version": version, "summary": "映像里的说明", "author": nil, "license": nil, "home_page": nil, "project_url": nil,
			"category": "utilities", "status": "adapted", "requires_python": nil, "requires_dist": "[]", "tested": int64(0), "ci_status": "none",
			"uploaded_at": "2026-12-21T02:30:14Z", "blockers": "[]", "pull_count": int64(7), "web_url": nil, "pusher": nil, "registry_address": nil, "synced_at": "2026-12-21T02:30:14Z"}
	}
	res, err := Apply(ctx, db, tb, []Row{pkg("a", "1.0"), pkg("b", "1.0")}, ApplyOptions{InsertOnly: true, Purge: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 2 || res.Inserted != 1 || res.Skipped != 1 || res.Deleted != 0 || res.DeletedLatest != 0 || res.DeleteSkipped != "只插入，不删除" {
		t.Fatalf("只插入的结果不对：%+v", res)
	}
	if got := count(t, ctx, db, "python_packages", "TRUE"); got != 4 {
		t.Fatalf("平台里应当有 4 行（原有的 3 行加插入的 1 行），实际 %d", got)
	}
	if got := count(t, ctx, db, "python_packages", "name = 'old' OR version = 'latest'"); got != 2 {
		t.Fatal("不删版本写作 latest 的行，也不删包名不在映像里的行")
	}
	if got := count(t, ctx, db, "python_packages", "name = 'a' AND version = '1.0' AND summary = '平台里的说明'"); got != 1 {
		t.Fatal("平台里已有的行不应当改")
	}
	if got := count(t, ctx, db, "python_packages", "name = 'b' AND summary = '映像里的说明' AND pull_count = 7"); got != 1 {
		t.Fatal("平台里没有的行应当按映像插入")
	}
}
