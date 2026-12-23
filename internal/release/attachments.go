// Package release 生成与核对流水线发布的数据包：《制品数据发布格式 约定》第 3.6 节的平台各表附件（13 个）与
// 第 3.7 节的说明文件 release.json、校验文件 SHA256SUMS。签名文件、按任务编号查发布结果的小索引不在这里（以后的计划）。
//
// 附件是完整的数据，不是增量：每个附件写的是一张表在它那些列上的全部行。同样的一批行两次写出的附件字节相同
// （约定第 3.6.2 节）：行按唯一键排序，JSON 写成紧凑的形式，压缩用 gzip 的第 9 级，压缩包的头部不写生成时间与原文件名。
package release

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
)

// PlatformDir 是数据包里平台各表附件所在的目录。
const PlatformDir = "platform/"

// timeFormat 是附件与说明文件里时间的写法：世界时，年-月-日T时:分:秒Z。
const timeFormat = "2006-01-02T15:04:05Z"

// Attachment 是数据包里的一个附件：一张表的主数据或易变数据（约定第 3.6 节的表）。
type Attachment struct {
	Name     string   // 附件在 Release 里的名字
	Table    string   // 平台的表名
	Mirror   string   // 组件库里映像的表名；python_wheels 没有映像，由库里的文件记录得出
	Volatile bool     // 易变数据的附件
	Columns  []string // 一行里的键，顺序与约定第 3.6 节的表相同

	// AllowEmpty 是这张表的映像可以是空的（只写不删的表）。其余的表映像是空的时说明这一次的采集不完整，不生成数据包
	// （与写平台的表时相同，internal/platform 的 ErrMirrorEmpty）。
	AllowEmpty bool
}

// Attachments 是数据包的全部附件，顺序与约定第 3.6 节的表相同（每张表先主数据、后易变数据）。
var Attachments = []Attachment{
	{Name: PlatformDir + "python_support.jsonl.gz", Table: "python_support", Mirror: "py_support",
		Columns: []string{"name", "version", "flag", "success_date", "category", "source", "first_seen"}},
	{Name: PlatformDir + "python_support.volatile.jsonl.gz", Table: "python_support", Mirror: "py_support", Volatile: true,
		Columns: []string{"name", "last_seen"}},
	{Name: PlatformDir + "python_support_daily.jsonl.gz", Table: "python_support_daily", Mirror: "py_support_daily", AllowEmpty: true,
		Columns: []string{"date", "total", "native", "pure", "in_progress", "new_rows", "newly_succeeded"}},
	{Name: PlatformDir + "npm_packages.jsonl.gz", Table: "npm_packages", Mirror: "npm_packages",
		Columns: []string{"name", "version", "type", "is_platform_binary", "published_at", "first_seen"}},
	{Name: PlatformDir + "npm_packages.volatile.jsonl.gz", Table: "npm_packages", Mirror: "npm_packages", Volatile: true,
		Columns: []string{"name", "last_seen"}},
	{Name: PlatformDir + "npm_daily.jsonl.gz", Table: "npm_daily", Mirror: "npm_daily", AllowEmpty: true,
		Columns: []string{"date", "adapted_total", "adapted_main", "adapted_platform", "compatible", "new_adapted"}},
	{Name: PlatformDir + "support_sync_state.volatile.jsonl.gz", Table: "support_sync_state", Mirror: "support_sync_state", Volatile: true,
		AllowEmpty: true, Columns: []string{"key", "value"}},
	{Name: PlatformDir + "hot_packages_stats.volatile.jsonl.gz", Table: "hot_packages_stats", Mirror: "hot_packages_stats", Volatile: true,
		AllowEmpty: true, Columns: []string{"repo", "stats_date", "payload"}},
	{Name: PlatformDir + "python_packages.jsonl.gz", Table: "python_packages", Mirror: "py_packages",
		Columns: []string{"name", "version", "summary", "author", "license", "home_page", "project_url", "category", "status",
			"requires_python", "requires_dist", "tested", "ci_status", "blockers", "web_url", "pusher", "registry_address"}},
	{Name: PlatformDir + "python_packages.volatile.jsonl.gz", Table: "python_packages", Mirror: "py_packages", Volatile: true,
		Columns: []string{"name", "version", "pull_count", "synced_at", "uploaded_at"}},
	{Name: PlatformDir + "reg_packages.jsonl.gz", Table: "reg_packages", Mirror: "reg_packages",
		Columns: []string{"name", "version", "category", "license", "homepage", "description", "deps", "web_url", "pusher",
			"registry_address"}},
	{Name: PlatformDir + "reg_packages.volatile.jsonl.gz", Table: "reg_packages", Mirror: "reg_packages", Volatile: true,
		Columns: []string{"name", "version", "pull_count", "synced_at"}},
	{Name: PlatformDir + "python_wheels.jsonl.gz", Table: "python_wheels",
		Columns: []string{"package_name", "package_version", "arch", "python_tag", "abi_tag", "platform_tag", "filename", "size",
			"sha256", "uploaded_at"}},
}

// kind 是平台表里一列的类型（约定第 3.6.2 节「值的写法」）。
type kind int

const (
	kindText  kind = iota // 文字：字符串
	kindInt16             // smallint：整数，在 16 位有符号整数的范围内
	kindInt32             // integer：整数，在 32 位有符号整数的范围内
	kindTime              // timestamptz：世界时的时间，年-月-日T时:分:秒Z
	kindDate              // date：年-月-日
)

// columnKinds 是各表里不是文字的列；没有列在这里的列都是文字（与平台表的建表语句相同，由测试核对）。
var columnKinds = map[string]map[string]kind{
	"python_support": {"success_date": kindDate, "first_seen": kindTime, "last_seen": kindTime},
	"python_support_daily": {"date": kindDate, "total": kindInt32, "native": kindInt32, "pure": kindInt32, "in_progress": kindInt32,
		"new_rows": kindInt32, "newly_succeeded": kindInt32},
	"npm_packages": {"is_platform_binary": kindInt16, "published_at": kindTime, "first_seen": kindTime, "last_seen": kindTime},
	"npm_daily": {"date": kindDate, "adapted_total": kindInt32, "adapted_main": kindInt32, "adapted_platform": kindInt32,
		"compatible": kindInt32, "new_adapted": kindInt32},
	"python_packages": {"tested": kindInt16, "pull_count": kindInt32, "uploaded_at": kindTime, "synced_at": kindTime},
	"reg_packages":    {"pull_count": kindInt32, "synced_at": kindTime},
	"python_wheels":   {"size": kindInt32, "uploaded_at": kindTime},
}

// nullable 是各表里可以为空的列（平台表的建表语句里没有 NOT NULL 的列）。其余的列在附件里不能是空值；
// python_wheels.uploaded_at 除外：空值表示没有版本标签的推送时间，写进平台的表时取写入的时刻（约定第 3.6 节）。
var nullable = map[string][]string{
	"python_support":     {"version", "success_date"},
	"npm_packages":       {"version", "published_at"},
	"support_sync_state": {"value"},
	"python_packages": {"author", "license", "home_page", "project_url", "requires_python", "web_url", "pusher", "registry_address",
		"uploaded_at", "synced_at"},
	"reg_packages":  {"category", "license", "homepage", "description", "web_url", "pusher", "registry_address", "synced_at"},
	"python_wheels": {"uploaded_at"},
}

// restricted 是取值受表的规定限制的列（约定第 3.6.2 节最后一条）。
var restricted = map[string][]string{
	"python_support.flag":             {"是", "否"},
	"python_packages.status":          {"adapted", "pure_python", "in_progress", "blocked", "planned"},
	"python_packages.ci_status":       {"passed", "failed", "pending", "none"},
	"npm_packages.type":               {"adapted", "compatible"},
	"npm_packages.is_platform_binary": {"0", "1"},
	"python_wheels.arch":              {"aarch64", "x86_64", "noarch"},
}

// AttachmentByName 按名字找附件；找不到返回假。
func AttachmentByName(name string) (Attachment, bool) {
	for _, a := range Attachments {
		if a.Name == name {
			return a, true
		}
	}
	return Attachment{}, false
}

// Keys 是这个附件所在表的唯一键（约定第 3.6 节的表「唯一键」一栏）。
func (a Attachment) Keys() []string {
	t, _ := platform.TableByName(a.Table)
	return t.Keys
}

// MainData 报告这个附件是不是主数据：判断一期有没有变化时只比主数据的附件。
func (a Attachment) MainData() bool { return !a.Volatile }

// readRows 读一个附件的全部行：按唯一键排好序，每个值已按列的类型转换并核对过。
// 映像表用 platform.LoadRows 读；python_wheels 没有映像，由库里的文件记录得出（platform.Wheels）。
func (a Attachment) readRows(ctx context.Context, db *sql.DB) ([]*jsonorder.Object, error) {
	var src []platform.Row
	if a.Mirror == "" {
		wheels, err := platform.Wheels(ctx, db)
		if err != nil {
			return nil, fmt.Errorf("读 python_wheels 的行: %w", err)
		}
		src = make([]platform.Row, 0, len(wheels))
		for _, w := range wheels {
			var uploaded any
			if tm, ok, err := w.UploadedAt(); err != nil {
				return nil, fmt.Errorf("%s: %w", w.Filename, err)
			} else if ok {
				uploaded = tm.UTC().Format(timeFormat)
			}
			size := int64(0)
			if w.Known && w.Size >= 0 && w.Size <= math.MaxInt32 {
				size = w.Size
			}
			src = append(src, platform.Row{"package_name": w.Name, "package_version": w.Version, "arch": "aarch64",
				"python_tag": w.PythonTag, "abi_tag": w.ABITag, "platform_tag": w.PlatformTag, "filename": w.Filename,
				"size": size, "sha256": w.SHA256, "uploaded_at": uploaded})
		}
	} else {
		var err error
		if src, err = platform.LoadRows(ctx, db, a.Mirror, a.Columns); err != nil {
			return nil, err
		}
	}
	rows := make([]*jsonorder.Object, 0, len(src))
	for _, r := range src {
		o := jsonorder.New()
		for _, c := range a.Columns {
			v, err := a.convert(c, r[c])
			if err != nil {
				return nil, fmt.Errorf("表 %s 的 %s 列: %w", a.Table, c, err)
			}
			if err := a.checkValue(c, v); err != nil {
				return nil, fmt.Errorf("表 %s 的 %s 列: %w", a.Table, c, err)
			}
			o.Set(c, v)
		}
		rows = append(rows, o)
	}
	keys := a.Keys()
	sort.SliceStable(rows, func(i, j int) bool { return lessByKey(keys, rows[i], rows[j]) })
	for i := 1; i < len(rows); i++ {
		if equalByKey(keys, rows[i-1], rows[i]) {
			return nil, fmt.Errorf("表 %s 的唯一键重复：%s", a.Table, keyValue(keys, rows[i]))
		}
	}
	return rows, nil
}

// convert 把映像里的一个值换成附件里的写法（约定第 3.6.2 节）。空的类型值写 null，时间写成世界时，整数要在这一列的范围内。
func (a Attachment) convert(col string, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	if tm, ok := v.(time.Time); ok {
		return tm.UTC().Format(timeFormat), nil
	}
	switch columnKinds[a.Table][col] {
	case kindTime:
		s := strings.TrimSpace(asText(v))
		if s == "" {
			return nil, nil
		}
		tm, err := parseTime(s)
		if err != nil {
			return nil, err
		}
		return tm.UTC().Format(timeFormat), nil
	case kindDate:
		s := strings.TrimSpace(asText(v))
		if s == "" {
			return nil, nil
		}
		if len(s) > 10 {
			s = s[:10]
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil, fmt.Errorf("不是能认的日期 %q", asText(v))
		}
		return s, nil
	case kindInt16, kindInt32:
		n, err := strconv.ParseInt(strings.TrimSpace(asText(v)), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("不是整数 %q", asText(v))
		}
		if columnKinds[a.Table][col] == kindInt16 && (n < math.MinInt16 || n > math.MaxInt16) {
			return nil, fmt.Errorf("超出 smallint 的范围：%d", n)
		}
		if columnKinds[a.Table][col] == kindInt32 && (n < math.MinInt32 || n > math.MaxInt32) {
			return nil, fmt.Errorf("超出 integer 的范围：%d", n)
		}
		return int(n), nil
	}
	s := asText(v)
	if !utf8.ValidString(s) {
		return nil, fmt.Errorf("文字不是 UTF-8 编码")
	}
	if strings.ContainsRune(s, 0) {
		return nil, fmt.Errorf("文字里有空字符")
	}
	return s, nil
}

// checkValue 核对转换以后的值：平台表里不能为空的列，在附件里也不能是空值；取值受限制的列只取规定的值。
func (a Attachment) checkValue(col string, v any) error {
	if v == nil {
		if slices.Contains(nullable[a.Table], col) {
			return nil
		}
		return errors.New("平台表里这一列不能为空")
	}
	allowed, ok := restricted[a.Table+"."+col]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		s = asText(v)
	}
	if !slices.Contains(allowed, s) {
		return fmt.Errorf("取值 %q 不在规定的几种里（%s）", s, strings.Join(allowed, "、"))
	}
	return nil
}

// parseTime 读映像里的一个时间：带时区的 ISO 8601（如 2026-12-22T01:00:00Z、2026-12-17T06:15:17.000+08:00），或者只写了
// 世界时的年月日与时分秒（2026-12-22 01:00:00、2026-12-22T01:00:00、2026-12-22）。
func parseTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
		if tm, err := time.Parse(layout, s); err == nil {
			return tm.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("不是能认的时间 %q", s)
}

// asText 把映像里的一个值读成文字。
func asText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// lessByKey 按唯一键比较两行：先比第一个键，再比第二个键，按 UTF-8 字节的顺序。
func lessByKey(keys []string, a, b *jsonorder.Object) bool {
	for _, k := range keys {
		x, y := asText(a.Values[k]), asText(b.Values[k])
		if x != y {
			return x < y
		}
	}
	return false
}

func equalByKey(keys []string, a, b *jsonorder.Object) bool {
	for _, k := range keys {
		if asText(a.Values[k]) != asText(b.Values[k]) {
			return false
		}
	}
	return true
}

func keyValue(keys []string, o *jsonorder.Object) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = asText(o.Values[k])
	}
	return strings.Join(parts, "/")
}

// encode 把排好序的行写成一个附件：每行一个紧凑的 JSON 对象，行尾换行；整个文件用 gzip 的第 9 级压缩，
// 头部不写生成时间与原文件名。row 为空的附件是只有一个 gzip 头与尾的空文件。
func (a Attachment) encode(rows []*jsonorder.Object) ([]byte, error) {
	var raw bytes.Buffer
	for _, r := range rows {
		raw.Write(jsonorder.EncodeCompact(r))
		raw.WriteByte('\n')
	}
	var out bytes.Buffer
	gz, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(raw.Bytes()); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
