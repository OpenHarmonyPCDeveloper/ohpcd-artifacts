package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// 写平台的表（切换以后，设计第 5.1 节）。
//
// 做法与旧采集相同：按唯一键插入或更新，再按这张表的删除规则删除。不同的只是值的来源——
// 组件库里这张表的映像。每件事写完自己的库以后调用（internal/jobs 的 writePlatform）。
// 映像的行整表写入：旧采集每次同步也是把列表里的每一行都插入或更新一遍，写入量相同。
//
// python_wheels 没有映像，由 registry_files 得出的行来写，只插入（wheels.go）。

// ApplyOptions 是写一张表时的开关。
type ApplyOptions struct {
	Purge      bool   // 仓库名在删除名单里。python_packages、reg_packages 的删除还要过这一道，为假时不删
	URLPattern string // reg_packages 删除时只看网页地址匹配这个样式的行（不分大小写），如 %/conan/%
	SkipDelete string // Purge 为假时写在结果里的原因；空表示「仓库名不在删除名单里」
	// KeepEmptyDescription：reg_packages 的说明一列，映像里的值是空（NULL 或空串）时保留平台里的值，与拉取次数的写法相同。
	// conan 这件事写 reg_packages 时为真（conan 的命令行列不出说明）；制品仓同步不用它，说明用取到的值改写。
	KeepEmptyDescription bool
	// InsertOnly：只插入平台里没有的行，已有的行不改，不删任何行（只写 Python 两张表的方式，设计第 8.7 节）。
	InsertOnly bool
}

// ApplyResult 是写一张表的结果。
type ApplyResult struct {
	Table           string `json:"table"`
	Rows            int    `json:"rows"`                        // 映像里的行数；不是只插入的方式时，每一行都做了插入或更新
	Deleted         int    `json:"deleted"`                     // 按删除规则删掉的行数
	DeletedLatest   int    `json:"deleted_latest,omitempty"`    // python_packages：版本写作 latest 的行
	DeleteSkipped   string `json:"delete_skipped,omitempty"`    // 有删除规则而这一次没有删的原因
	Inserted        int    `json:"inserted,omitempty"`          // 只插入的方式：插入的行数
	Skipped         int    `json:"skipped,omitempty"`           // 只插入的方式：平台里已经有、没有动的行数
	WithoutPackage  int    `json:"without_package,omitempty"`   // python_wheels：包版本不在 python_packages 里、跳过的行数
	WithoutPushTime int    `json:"without_push_time,omitempty"` // python_wheels：没有版本标签推送时间的行数（这些行的 uploaded_at 是插入的时刻）
	WithoutSize     int    `json:"without_size,omitempty"`      // python_wheels：插入的行里大小没有取到的行数（这些行的 size 是 0，表示未知）
	NotSelected     bool   `json:"not_selected,omitempty"`      // 设置里 platform.tables 没有选这张表，这一次没有写
}

// ErrMirrorEmpty 表示映像是空的，而这张表的映像不应该为空（上游取到的东西为空时组件不写映像）。
// 这时不写平台的表：整表写入遇到空的映像，等于把平台的表按旧内容重写一遍，删除那一步更是危险。
var ErrMirrorEmpty = errors.New("映像是空的，不写平台的表")

// writeSpec 是一张表的写法：插入时写哪些列，按唯一键冲突时怎样更新。写法照搬旧采集
// （《语言运行时制品与三方库采集代码：事实文件》第 1 节），与组件库里映像的写入语句相同。
type writeSpec struct {
	insert     []string // 插入的列；映像的值按这个顺序取
	update     []string // 按唯一键冲突时 SET 的各项
	allowEmpty bool     // 映像是空的时也照写（只写不删的表）
	hasDelete  bool     // 有删除规则
}

// counterOrOld 是拉取次数的写法：新值不是 0 就用新值，否则保留旧值。
func counterOrOld(table string) string {
	return "pull_count = CASE WHEN excluded.pull_count != 0 THEN excluded.pull_count ELSE " + table + ".pull_count END"
}

// specs 是 8 张有映像的表的写法，键是平台的表名。
var specs = map[string]writeSpec{
	// 更新时来源是 api_report 的行（上报接口写的）不改 flag、success_date、prev_success_date；
	// 来源是 registry_only 的行（制品仓补充行）只改 version、last_seen；category 在新值不是 other 时才改。
	"python_support": {
		insert: []string{"name", "version", "flag", "success_date", "category", "source", "first_seen", "last_seen"},
		update: []string{
			"version = excluded.version",
			"last_seen = excluded.last_seen",
			"flag = CASE WHEN excluded.source = 'registry_only' OR python_support.source = 'api_report'" +
				" THEN python_support.flag ELSE excluded.flag END",
			"prev_success_date = CASE" +
				" WHEN excluded.source = 'registry_only' OR python_support.source = 'api_report' THEN python_support.prev_success_date" +
				" WHEN excluded.success_date IS NOT NULL AND python_support.success_date IS NOT NULL" +
				" AND excluded.success_date != python_support.success_date THEN python_support.success_date" +
				" ELSE python_support.prev_success_date END",
			"success_date = CASE WHEN excluded.source = 'registry_only' OR python_support.source = 'api_report'" +
				" THEN python_support.success_date ELSE excluded.success_date END",
			"category = CASE WHEN excluded.source = 'registry_only' THEN python_support.category" +
				" WHEN excluded.category != 'other' THEN excluded.category ELSE python_support.category END",
		},
		hasDelete: true,
	},
	"python_support_daily": {
		insert: []string{"date", "total", "native", "pure", "in_progress", "new_rows", "newly_succeeded"},
		update: []string{"total = excluded.total", "native = excluded.native", "pure = excluded.pure",
			"in_progress = excluded.in_progress", "new_rows = excluded.new_rows", "newly_succeeded = excluded.newly_succeeded"},
		allowEmpty: true,
	},
	"npm_packages": {
		insert: []string{"name", "version", "type", "is_platform_binary", "published_at", "first_seen", "last_seen"},
		update: []string{"version = excluded.version", "type = excluded.type",
			"is_platform_binary = excluded.is_platform_binary",
			"published_at = COALESCE(excluded.published_at, npm_packages.published_at)",
			"last_seen = excluded.last_seen"},
		hasDelete: true,
	},
	"npm_daily": {
		insert: []string{"date", "adapted_total", "adapted_main", "adapted_platform", "compatible", "new_adapted"},
		update: []string{"adapted_total = excluded.adapted_total", "adapted_main = excluded.adapted_main",
			"adapted_platform = excluded.adapted_platform", "compatible = excluded.compatible",
			"new_adapted = excluded.new_adapted"},
		allowEmpty: true,
	},
	"support_sync_state": {
		insert:     []string{"key", "value"},
		update:     []string{"value = excluded.value"},
		allowEmpty: true,
	},
	"hot_packages_stats": {
		insert:     []string{"repo", "stats_date", "payload", "generated_at"},
		update:     []string{"stats_date = excluded.stats_date", "payload = excluded.payload", "generated_at = excluded.generated_at"},
		allowEmpty: true,
	},
	// created_at、updated_at 不在插入的列里：平台建表时给默认值（现在），与旧采集相同。
	"python_packages": {
		insert: []string{"name", "version", "summary", "author", "license", "home_page", "project_url", "category",
			"status", "requires_python", "requires_dist", "tested", "ci_status", "uploaded_at", "blockers",
			"pull_count", "web_url", "pusher", "registry_address", "synced_at"},
		update: []string{
			"version = excluded.version", "summary = excluded.summary", "author = excluded.author",
			"license = excluded.license", "home_page = excluded.home_page", "project_url = excluded.project_url",
			"category = excluded.category", "status = excluded.status", "requires_python = excluded.requires_python",
			"requires_dist = excluded.requires_dist", "tested = excluded.tested", "ci_status = excluded.ci_status",
			"uploaded_at = excluded.uploaded_at", "blockers = excluded.blockers", "updated_at = excluded.updated_at",
			"registry_address = COALESCE(excluded.registry_address, python_packages.registry_address)",
			counterOrOld("python_packages"),
			"web_url = COALESCE(excluded.web_url, python_packages.web_url)",
			"pusher = COALESCE(excluded.pusher, python_packages.pusher)",
			"synced_at = excluded.synced_at",
		},
		hasDelete: true,
	},
	"reg_packages": {
		insert: []string{"name", "version", "category", "license", "homepage", "description", "deps",
			"registry_address", "pull_count", "web_url", "pusher", "synced_at"},
		update: []string{
			"category = excluded.category", "license = excluded.license", "homepage = excluded.homepage",
			"description = excluded.description", "deps = excluded.deps", "updated_at = excluded.updated_at",
			"registry_address = COALESCE(excluded.registry_address, reg_packages.registry_address)",
			counterOrOld("reg_packages"),
			"web_url = COALESCE(excluded.web_url, reg_packages.web_url)",
			"pusher = COALESCE(excluded.pusher, reg_packages.pusher)",
			"synced_at = excluded.synced_at",
		},
		hasDelete: true,
	},
}

// InsertColumns 返回写一张平台表时要从映像里取的列，按取值的顺序。没有映像的表返回空。
func InsertColumns(table string) []string {
	sp, ok := specs[table]
	if !ok {
		return nil
	}
	return append([]string(nil), sp.insert...)
}

// TableByName 在约定的表里找一张；找不到返回空值。
func TableByName(name string) (Table, bool) {
	for _, t := range Tables {
		if t.Name == name {
			return t, true
		}
	}
	return Table{}, false
}

// maxParams 是一条语句里参数个数的上限（PostgreSQL 的上限是 65535，留出余量）。
const maxParams = 8000

// Apply 把一张映像的全部行写进平台对应的表：一个事务里先按唯一键插入或更新，再按删除规则删除。
// mirror 是映像的行，至少要有 InsertColumns 里的列。opts.InsertOnly 为真时只插入平台里没有的行：已有的行不改，不删除。
func Apply(ctx context.Context, db *sql.DB, t Table, mirror []Row, opts ApplyOptions) (ApplyResult, error) {
	res := ApplyResult{Table: t.Name}
	sp, ok := specs[t.Name]
	if !ok {
		return res, fmt.Errorf("表 %s 没有映像，不在这里写", t.Name)
	}
	if len(mirror) == 0 && !sp.allowEmpty {
		return res, fmt.Errorf("表 %s：%w", t.Name, ErrMirrorEmpty)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	cols, err := platformColumns(ctx, tx, t.Name)
	if err != nil {
		return res, err
	}
	if missing := missingColumns(cols, append(append([]string{}, t.Keys...), sp.insert...)); len(missing) > 0 {
		return res, fmt.Errorf("平台的表 %s 没有这些列，不能写：%s", t.Name, strings.Join(missing, "、"))
	}
	res.Rows, err = upsertMirror(ctx, tx, t, sp, cols, mirror, opts)
	if err != nil {
		return res, fmt.Errorf("写平台的表 %s: %w", t.Name, err)
	}
	if opts.InsertOnly {
		res.Inserted, res.Skipped = res.Rows, len(mirror)-res.Rows
		res.Rows = len(mirror)
	}
	if err := deleteStale(ctx, tx, t, sp, mirror, opts, &res); err != nil {
		return res, fmt.Errorf("清理平台的表 %s: %w", t.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

// upsertMirror 把映像的行分成几段，每段一条语句插入或更新。返回插入的行数（不是只插入的方式时，
// 每一行都是插入或更新，所以等于映像的行数；只插入的方式时是实际插入的行数）。
func upsertMirror(ctx context.Context, tx *sql.Tx, t Table, sp writeSpec, cols []column, mirror []Row, opts ApplyOptions) (int, error) {
	per := maxParams / len(sp.insert)
	if per < 1 {
		return 0, fmt.Errorf("表 %s 的列太多", t.Name)
	}
	total := 0
	for start := 0; start < len(mirror); start += per {
		end := start + per
		if end > len(mirror) {
			end = len(mirror)
		}
		args := make([]any, 0, (end-start)*len(sp.insert))
		for _, r := range mirror[start:end] {
			for _, c := range sp.insert {
				v, err := columnValue(cols, c, r[c])
				if err != nil {
					return total, fmt.Errorf("包 %s 的 %s 列: %w", keyOf(t.Keys, r), c, err)
				}
				args = append(args, v)
			}
		}
		n, err := tx.ExecContext(ctx, upsertSQL(t.Name, sp, end-start, opts), args...)
		if err != nil {
			return total, err
		}
		affected, _ := n.RowsAffected()
		total += int(affected)
	}
	if !opts.InsertOnly && total != len(mirror) {
		return total, fmt.Errorf("插入或更新了 %d 行，映像里有 %d 行", total, len(mirror))
	}
	return total, nil
}

// descriptionUpdate 是 reg_packages 的说明一列的写法：映像里的值是空时保留平台里的值（ApplyOptions.KeepEmptyDescription）。
const descriptionUpdate = "description = COALESCE(NULLIF(excluded.description, ''), reg_packages.description)"

// upsertSQL 生成一条插入或更新的语句，n 是这一条语句里的行数。opts.KeepEmptyDescription 为真时，
// reg_packages 的说明一列改成「映像里是空就保留平台里的值」。opts.InsertOnly 为真时按唯一键冲突的行什么都不做。
func upsertSQL(table string, sp writeSpec, n int, opts ApplyOptions) string {
	updates := sp.update
	if opts.KeepEmptyDescription && table == "reg_packages" {
		updates = make([]string, len(sp.update))
		copy(updates, sp.update)
		for i, u := range updates {
			if u == "description = excluded.description" {
				updates[i] = descriptionUpdate
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "INSERT INTO %s (%s) VALUES ", Quote(table), quoteList(sp.insert))
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("(")
		for j := 0; j < len(sp.insert); j++ {
			if j > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "$%d", i*len(sp.insert)+j+1)
		}
		b.WriteString(")")
	}
	if opts.InsertOnly {
		fmt.Fprintf(&b, " ON CONFLICT (%s) DO NOTHING", quoteList(keysOf(table)))
		return b.String()
	}
	fmt.Fprintf(&b, " ON CONFLICT (%s) DO UPDATE SET %s", quoteList(keysOf(table)), strings.Join(updates, ", "))
	return b.String()
}

func keysOf(table string) []string {
	for _, t := range Tables {
		if t.Name == table {
			return t.Keys
		}
	}
	return nil
}

func quoteList(cols []string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = Quote(c)
	}
	return strings.Join(out, ", ")
}

func missingColumns(have []column, want []string) []string {
	set := map[string]bool{}
	for _, c := range have {
		set[c.name] = true
	}
	var missing []string
	for _, w := range want {
		if !set[w] {
			missing = append(missing, w)
		}
	}
	return missing
}

// keepTable 是删除时放「本次列表里的包名」的临时表，事务结束时自动删掉。
const keepTable = "ohpcd_artifacts_keep"

// deleteStale 按这张表的删除规则删掉平台表里的旧行。规则与旧采集相同（设计第 5.1 节）：
//
//   - python_support：来源是 registry_only、且包名不在 python_packages 里的行。
//   - npm_packages：type 是 adapted、且包名不以 @ohos-ports/ 开头的行。
//   - python_packages（仓库名在删除名单里时）：包名不在映像里的行；另有版本写作 latest 的行。
//     映像里的包名数少于平台表里不同包名数的 60% 时不删。
//   - reg_packages（仓库名在删除名单里时）：网页地址匹配 opts.URLPattern、且包名不在映像里
//     匹配这个样式的行里的行。映像里匹配的包名数少于平台表里匹配的不同包名数的 60% 时不删。
func deleteStale(ctx context.Context, tx *sql.Tx, t Table, sp writeSpec, mirror []Row, opts ApplyOptions, res *ApplyResult) error {
	if !sp.hasDelete {
		return nil
	}
	if opts.InsertOnly {
		res.DeleteSkipped = "只插入，不删除"
		return nil
	}
	switch t.Name {
	case "python_support":
		n, err := execCount(ctx, tx, `DELETE FROM python_support WHERE source = 'registry_only'
		    AND name NOT IN (SELECT name FROM python_packages)`)
		res.Deleted = n
		return err
	case "npm_packages":
		n, err := execCount(ctx, tx, `DELETE FROM npm_packages WHERE type = 'adapted' AND name NOT LIKE '@ohos-ports/%'`)
		res.Deleted = n
		return err
	}
	if !opts.Purge {
		res.DeleteSkipped = opts.SkipDelete
		if res.DeleteSkipped == "" {
			res.DeleteSkipped = "仓库名不在删除名单里"
		}
		return nil
	}
	var scope, like string
	var likeArg any
	var keep []string
	switch t.Name {
	case "python_packages":
		scope = `SELECT COUNT(DISTINCT name) FROM python_packages`
		keep = distinctNames(mirror, nil)
	case "reg_packages":
		lit, ok := containsPattern(opts.URLPattern)
		if !ok {
			return fmt.Errorf("删除用的网页地址样式 %q 不是「%%…%%」的写法", opts.URLPattern)
		}
		like = `lower(web_url) LIKE $1 ESCAPE '\'`
		likeArg = "%" + escapeLike(lit) + "%"
		scope = `SELECT COUNT(DISTINCT name) FROM reg_packages WHERE ` + like
		keep = distinctNames(mirror, func(r Row) bool { return strings.Contains(strings.ToLower(asText(r["web_url"])), lit) })
	}
	var distinct int
	var err error
	if likeArg == nil {
		err = tx.QueryRowContext(ctx, scope).Scan(&distinct)
	} else {
		err = tx.QueryRowContext(ctx, scope, likeArg).Scan(&distinct)
	}
	if err != nil {
		return err
	}
	if !enoughNames(len(keep), distinct) {
		res.DeleteSkipped = fmt.Sprintf("映像里的包名数（%d）少于平台表里不同包名数（%d）的 60%%", len(keep), distinct)
		return nil
	}
	if err := fillKeep(ctx, tx, keep); err != nil {
		return err
	}
	var n int
	switch t.Name {
	case "python_packages":
		if n, err = execCount(ctx, tx, `DELETE FROM python_packages WHERE name NOT IN (SELECT name FROM `+keepTable+`)`); err != nil {
			return err
		}
		res.Deleted = n
		// 版本写作 latest 的行是旧同步在取不到版本标签时写下的（设计第 9.2 节）；组件不写这样的行。
		res.DeletedLatest, err = execCount(ctx, tx, `DELETE FROM python_packages WHERE lower(trim(version)) = 'latest'`)
		return err
	default:
		n, err = execCount(ctx, tx, `DELETE FROM reg_packages WHERE `+like+`
		    AND name NOT IN (SELECT name FROM `+keepTable+`)`, likeArg)
		res.Deleted = n
		return err
	}
}

// escapeLike 转义 LIKE 样式里有特殊含义的字符（与 ESCAPE '\' 配合）。
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// fillKeep 把本次列表里的包名放进临时表。
func fillKeep(ctx context.Context, tx *sql.Tx, names []string) error {
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS `+keepTable+` (name text PRIMARY KEY) ON COMMIT DROP`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+keepTable); err != nil {
		return err
	}
	for start := 0; start < len(names); start += 500 {
		end := start + 500
		if end > len(names) {
			end = len(names)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "INSERT INTO %s (name) VALUES ", keepTable)
		args := make([]any, 0, end-start)
		for i, n := range names[start:end] {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "($%d)", i+1)
			args = append(args, n)
		}
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

func execCount(ctx context.Context, tx *sql.Tx, query string, args ...any) (int, error) {
	r, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return int(n), nil
}

// enoughNames 报告映像里的包名数够不够删：少于平台表里不同包名数的 60% 时不删（旧采集的保护）。
func enoughNames(mirror, platform int) bool {
	return float64(mirror) >= 0.6*float64(platform)
}

// distinctNames 数映像里不同的包名；filter 不为空时只数满足它的行。
func distinctNames(mirror []Row, filter func(Row) bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range mirror {
		if filter != nil && !filter(r) {
			continue
		}
		n := asText(r["name"])
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// containsPattern 取出「%…%」样式里间的那一段文字；不是这个写法时返回假。
func containsPattern(pattern string) (string, bool) {
	p := strings.TrimSpace(pattern)
	if len(p) < 3 || !strings.HasPrefix(p, "%") || !strings.HasSuffix(p, "%") {
		return "", false
	}
	return strings.ToLower(p[1 : len(p)-1]), true
}

// column 是平台上一张表的一列：列名与数据类型（information_schema.columns 里的写法）。
type column struct {
	name     string
	dataType string
}

// platformColumns 读平台上一张表实际有的列与类型，按定义的顺序。
func platformColumns(ctx context.Context, q Queryer, table string) ([]column, error) {
	rows, err := q.QueryContext(ctx, `SELECT column_name, data_type FROM information_schema.columns
	    WHERE table_schema = current_schema() AND table_name = $1 ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.name, &c.dataType); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("平台的数据库里没有表 %s", table)
	}
	return cols, rows.Err()
}

func (c column) is(typ string) bool { return strings.EqualFold(strings.TrimSpace(c.dataType), typ) }

// columnValue 把映像里的一个值换成平台这一列的类型要的值。映像里时间是世界时的 ISO 8601 文本、
// 日期是 YYYY-MM-DD、整数是 SQLite 的整数；平台的表里时间是 timestamptz、整数分 smallint 与 integer。
func columnValue(cols []column, name string, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	if tm, ok := v.(time.Time); ok {
		return tm.UTC(), nil
	}
	var c column
	for _, x := range cols {
		if x.name == name {
			c = x
			break
		}
	}
	switch {
	case c.is("timestamp with time zone"), c.is("timestamp without time zone"):
		s := strings.TrimSpace(asText(v))
		if s == "" {
			return nil, nil
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
			if tm, err := time.Parse(layout, s); err == nil {
				return tm.UTC(), nil
			}
		}
		return nil, fmt.Errorf("不是能认的时间：%q", s)
	case c.is("date"):
		s := strings.TrimSpace(asText(v))
		if s == "" {
			return nil, nil
		}
		if len(s) > 10 {
			s = s[:10]
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil, fmt.Errorf("不是能认的日期：%q", asText(v))
		}
		return s, nil
	case c.is("smallint"), c.is("integer"), c.is("bigint"):
		n, err := strconv.ParseInt(strings.TrimSpace(asText(v)), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("不是整数：%q", asText(v))
		}
		switch {
		case c.is("smallint"):
			if n < math.MinInt16 || n > math.MaxInt16 {
				return nil, fmt.Errorf("超出 smallint 的范围：%d", n)
			}
			return int16(n), nil
		case c.is("integer"):
			if n < math.MinInt32 || n > math.MaxInt32 {
				return nil, fmt.Errorf("超出 integer 的范围：%d", n)
			}
			return int32(n), nil
		}
		return n, nil
	case c.is("boolean"):
		n, err := strconv.ParseInt(strings.TrimSpace(asText(v)), 10, 64)
		if err != nil {
			b, perr := strconv.ParseBool(strings.TrimSpace(asText(v)))
			if perr != nil {
				return nil, fmt.Errorf("不是布尔值：%q", asText(v))
			}
			return b, nil
		}
		return n != 0, nil
	}
	// 文字列（TEXT、VARCHAR）与按文字存的 JSON 列：原样交过去。
	return asText(v), nil
}

// asText 把映像里的一个值读成文字：空的类型值是空串，字节按 UTF-8 解码，数字按十进制写。
func asText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
