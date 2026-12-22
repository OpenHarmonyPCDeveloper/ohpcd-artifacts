package platform

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// python_wheels 的写入（只写 Python 两张表的方式，设计第 8.7 节；架构会话第 41 条）。
//
// 这张表没有映像：行由组件库的 registry_files 得出（Wheels）。写法是只插入——按文件名插入平台里没有的行，
// 平台里已有同一文件名的行不改，不删任何行。一个事务。
//
// size 写组件库里这个文件的大小（字节；取自制品仓的「版本详情」接口，架构会话第 52 条、第 53 条）。没有取到时写 0，
// 表示未知（这一列在平台的表里不能为空；《制品数据发布格式 约定》第 3.6 节：平台表里 0 表示未知），行数记在结果的 WithoutSize 里。
// python_tag、abi_tag、sha256 三列在平台的表里也不能为空，没有值时写空串。
//
// uploaded_at 写这个文件所属版本标签的推送时间（组件库 registry_versions.push_at，架构会话第 49 条、第 51 条；
// 《制品数据发布格式 约定》第 3.6 节）。没有推送时间的行取表的默认值，即插入的时刻，行数记在结果的 WithoutPushTime 里。

// WheelRow 是将要写进 python_wheels 的一行。
type WheelRow struct {
	Name        string // 包名
	Version     string // 版本号（版本标签）
	Filename    string
	PythonTag   string
	ABITag      string
	PlatformTag string
	SHA256      string
	PushAt      string // 版本标签的推送时间：组件库里记的写法（制品仓接口给的，带时区，如 2026-12-17T06:15:17.000+08:00）；没有时是空串
	Size        int64  // 文件的大小（字节）；Known 为假时是 0
	Known       bool   // 文件的大小有没有取到；没有取到时写 0（表示未知）
}

// wheelColumns 是写 python_wheels 时用到的列；package_id、arch 由语句里算出。
var wheelColumns = []string{"package_id", "arch", "python_tag", "abi_tag", "platform_tag", "filename", "size", "sha256", "uploaded_at"}

// wheelsTable 是放进这一次的 wheel 行的临时表，事务结束时自动删掉。
const wheelsTable = "ohpcd_artifacts_wheels"

// Wheels 从组件库得出将要写进 python_wheels 的行，与发布文件 python-wheels.json.gz 取同样的文件
// （internal/catalog 的 BuildWheels）：为本平台编译的 wheel 文件（平台标记是 ohos_aarch64），包在制品仓的
// PyPI 仓库的列表里，所属的版本标签有名字（不是空、不是 latest）。同一个文件名只留一行。
func Wheels(ctx context.Context, db *sql.DB) ([]WheelRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT p.name, v.name, f.filename, f.python_tag, f.abi_tag, f.platform_tag, f.sha256, v.push_at, f.size
	    FROM registry_files f
	    JOIN registry_packages p ON p.id = f.package_id
	    JOIN registry_versions v ON v.package_id = p.id AND v.name = f.version
	    WHERE p.registry = 'pypi' AND p.listed = 1 AND f.is_ohos_wheel = 1 AND v.name <> '' AND v.name <> 'latest'
	    ORDER BY f.filename`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WheelRow
	seen := map[string]bool{}
	for rows.Next() {
		var w WheelRow
		var py, abi, plat, sha, push sql.NullString
		var size sql.NullInt64
		if err := rows.Scan(&w.Name, &w.Version, &w.Filename, &py, &abi, &plat, &sha, &push, &size); err != nil {
			return nil, err
		}
		w.PythonTag, w.ABITag, w.PlatformTag, w.SHA256, w.PushAt = py.String, abi.String, plat.String, sha.String, push.String
		if size.Valid {
			w.Size, w.Known = size.Int64, true
		}
		if w.Filename == "" || seen[w.Filename] {
			continue
		}
		seen[w.Filename] = true
		out = append(out, w)
	}
	return out, rows.Err()
}

// ParsePushTime 读一个版本标签的推送时间（WheelRow.PushAt），换成世界时。读不出来时返回错误。
// 只认带时区的 ISO 8601 写法（制品仓接口给的写法）：不带时区的写法不知道是哪个时区，不猜。
func ParsePushTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("不是能认的时间：%q", s)
	}
	return t.UTC(), nil
}

// UploadedAt 给出一行的 uploaded_at：版本标签的推送时间（世界时）；没有推送时间时 ok 为假。
// 推送时间读不出来时返回错误（说出是哪个文件）。
func (w WheelRow) UploadedAt() (time.Time, bool, error) {
	if strings.TrimSpace(w.PushAt) == "" {
		return time.Time{}, false, nil
	}
	t, err := ParsePushTime(w.PushAt)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("文件 %s 的版本标签推送时间%w", w.Filename, err)
	}
	return t, true, nil
}

// ApplyWheels 把 wheel 行写进平台的 python_wheels：一个事务；按文件名插入，平台里已有同一文件名的行不改，不删任何行。
//
// 每一行的 package_id 按包名与版本在 python_packages 里找，所以要在 python_packages 写完以后调用。
// 找不到的行（这个包版本不在平台的 python_packages 里）跳过，行数记在结果的 WithoutPackage 里。
// 没有任何一行时也打开事务核对表有哪些列。
func ApplyWheels(ctx context.Context, db *sql.DB, wheels []WheelRow) (ApplyResult, error) {
	res := ApplyResult{Table: "python_wheels", DeleteSkipped: "只插入，不删除"}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	cols, err := platformColumns(ctx, tx, "python_wheels")
	if err != nil {
		return res, err
	}
	if missing := missingColumns(cols, wheelColumns); len(missing) > 0 {
		return res, fmt.Errorf("平台的表 python_wheels 没有这些列，不能写：%s", strings.Join(missing, "、"))
	}
	rows := dedupeWheels(wheels)
	res.Rows = len(rows)
	// 每一行的 uploaded_at：版本标签的推送时间；没有推送时间的行是空值，插入时取表的默认值（插入的时刻）。
	uploaded := make([]any, len(rows))
	for i, w := range rows {
		tm, ok, err := w.UploadedAt()
		if err != nil {
			return res, fmt.Errorf("写平台的表 python_wheels: %w", err)
		}
		if !ok {
			res.WithoutPushTime++
			continue
		}
		uploaded[i] = tm
	}
	if err := fillWheels(ctx, tx, rows, uploaded); err != nil {
		return res, fmt.Errorf("写平台的表 python_wheels: %w", err)
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+wheelsTable+` w
	    LEFT JOIN python_packages p ON p.name = w.name AND p.version = w.version
	    WHERE p.id IS NULL`).Scan(&res.WithoutPackage)
	if err != nil {
		return res, fmt.Errorf("写平台的表 python_wheels: %w", err)
	}
	// 编号（id）不给，由表的自增默认值填上；size 写组件库里的数（没有取到时是 0，表示未知）；uploaded_at 没有推送时间时取表的默认值（now()）。
	// 插入的行按语句返回 size：数出其中大小未知（0）的行。
	inserted, err := tx.QueryContext(ctx, `INSERT INTO python_wheels (package_id, arch, python_tag, abi_tag, platform_tag, filename, size, sha256, uploaded_at)
	    SELECT p.id, 'aarch64', w.python_tag, w.abi_tag, w.platform_tag, w.filename, w.size, w.sha256, COALESCE(w.push_at, now())
	    FROM `+wheelsTable+` w JOIN python_packages p ON p.name = w.name AND p.version = w.version
	    ON CONFLICT (filename) DO NOTHING
	    RETURNING size`)
	if err != nil {
		return res, fmt.Errorf("写平台的表 python_wheels: %w", err)
	}
	n := 0
	for inserted.Next() {
		var size int64
		if err := inserted.Scan(&size); err != nil {
			inserted.Close()
			return res, fmt.Errorf("写平台的表 python_wheels: %w", err)
		}
		n++
		if size == 0 {
			res.WithoutSize++
		}
	}
	if err := inserted.Err(); err != nil {
		inserted.Close()
		return res, fmt.Errorf("写平台的表 python_wheels: %w", err)
	}
	inserted.Close()
	res.Inserted = n
	res.Skipped = len(rows) - n - res.WithoutPackage
	if res.Skipped < 0 {
		res.Skipped = 0
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

// dedupeWheels 按文件名去掉重复的行，保留先出现的一行。
func dedupeWheels(wheels []WheelRow) []WheelRow {
	seen := make(map[string]bool, len(wheels))
	out := make([]WheelRow, 0, len(wheels))
	for _, w := range wheels {
		if w.Filename == "" || seen[w.Filename] {
			continue
		}
		seen[w.Filename] = true
		out = append(out, w)
	}
	return out
}

// fillWheels 把这一次的 wheel 行放进临时表（每 500 行一条语句）。临时表里没有值的列是空串，push_at 是空值。
// uploaded 与 rows 一一对应：每一行的 uploaded_at（时间；没有推送时间时是空值）。
func fillWheels(ctx context.Context, tx *sql.Tx, rows []WheelRow, uploaded []any) error {
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS `+wheelsTable+` (
	    name text NOT NULL, version text NOT NULL, arch text NOT NULL,
	    python_tag text NOT NULL DEFAULT '', abi_tag text NOT NULL DEFAULT '',
	    platform_tag text NOT NULL, filename text PRIMARY KEY, sha256 text NOT NULL DEFAULT '',
	    size bigint NOT NULL DEFAULT 0, push_at timestamptz) ON COMMIT DROP`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+wheelsTable); err != nil {
		return err
	}
	const per = 500
	for start := 0; start < len(rows); start += per {
		end := start + per
		if end > len(rows) {
			end = len(rows)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "INSERT INTO %s (name, version, arch, python_tag, abi_tag, platform_tag, filename, sha256, size, push_at) VALUES ", wheelsTable)
		// 每行 9 个参数（arch 写常量）；编号接着上一行往下数。
		const params = 9
		args := make([]any, 0, (end-start)*params)
		for i, w := range rows[start:end] {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "($%d,$%d,'aarch64',$%d,$%d,$%d,$%d,$%d,$%d,$%d)",
				i*params+1, i*params+2, i*params+3, i*params+4, i*params+5, i*params+6, i*params+7, i*params+8, i*params+9)
			args = append(args, w.Name, w.Version, w.PythonTag, w.ABITag, w.PlatformTag, w.Filename, w.SHA256, w.Size, uploaded[start+i])
		}
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return fmt.Errorf("放进第 %d 到 %d 行: %w", start+1, end, err)
		}
	}
	return nil
}
