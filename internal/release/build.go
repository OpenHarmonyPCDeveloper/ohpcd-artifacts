package release

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
)

// 生成一个数据包：读组件自己的库，写出 13 个附件、说明文件与校验文件（约定第 3.6、3.7 节）。
// 说明文件里现在不写两边 data 分支的提交号与主数据附件在 data 分支上的编号，Release 里没有签名文件——推 data 分支与
// 发布签名放进以后的计划（《制品采集-流水线运行与发布 设计》第 8.7 节）。

// ManifestName 与 SumsName 是说明文件与校验文件的名字；StateName 是状态附件的名字（约定第 3.7 节，第 4 版起）。
const (
	ManifestName = "release.json"
	SumsName     = "SHA256SUMS"
	StateName    = "state.tar.gz"
)

// Component 是组件的版本与这一次运行的程序。
type Component struct {
	Version       string // 组件的标签；没有打过标签时是空
	Commit        string // 组件的提交号
	ProgramSHA256 string // 这一次编出来的程序的 SHA-256
}

// RegistryResult 是 registry 这件事对一个仓库的同步结果里与删除有关的几项。
type RegistryResult struct {
	Slug   string // 仓库名
	Pulled int64  // 列包接口返回的条数
	Error  string // 这一次同步出错的说明；没有出错时是空
}

// RegistrySync 是 registry 这件事这一次的输出里与删除有关的几项。
type RegistrySync struct {
	Registries   []RegistryResult
	TotalSkipped int64    // 全部的仓合计跳过的条数（取详情失败、字段不全）；输出里没有单个仓的这项
	Only         []string // registry 这一次用了 --only 时给出的项；没有用时为空
}

// Result 取对一个仓库的同步结果；这一次没有同步这个仓库时返回假。
func (r *RegistrySync) Result(slug string) (RegistryResult, bool) {
	for _, x := range r.Registries {
		if strings.EqualFold(strings.TrimSpace(x.Slug), slug) {
			return x, true
		}
	}
	return RegistryResult{}, false
}

// ParseRegistryReport 读 registry 子命令输出到标准输出的 JSON：整段输出（结果在 result 一项里），或者只有 result 那一项。
// 只取与删除有关的几项；其余的不记进数据包。
func ParseRegistryReport(data []byte) (*RegistrySync, error) {
	root, err := jsonorder.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("registry 的输出不是 JSON 对象: %w", err)
	}
	obj := root
	if inner, ok := root.Get("result"); ok {
		if o, isObj := inner.(*jsonorder.Object); isObj {
			obj = o
		}
	}
	items, ok := obj.Values["registries"].([]any)
	if !ok {
		return nil, errors.New("registry 的输出里没有 registries 一项")
	}
	rs := &RegistrySync{}
	// only 写在整段输出的最外层（与 result 并列），不在 result 里。
	if items, ok := field[[]any](root, "only"); ok {
		for _, it := range items {
			if s, isStr := it.(string); isStr {
				rs.Only = append(rs.Only, s)
			}
		}
	}
	if n, ok := fieldInt(obj, "total_skipped"); ok {
		rs.TotalSkipped = n
	}
	for _, it := range items {
		o, isObj := it.(*jsonorder.Object)
		if !isObj {
			return nil, errors.New("registry 的输出里 registries 的一项不是对象")
		}
		r := RegistryResult{}
		r.Slug, _ = stringField(o, "slug")
		r.Error, _ = stringField(o, "error")
		if n, ok := fieldInt(o, "pulled"); ok {
			r.Pulled = n
		}
		rs.Registries = append(rs.Registries, r)
	}
	return rs, nil
}

func stringField(o *jsonorder.Object, key string) (string, bool) {
	v, ok := o.Get(key)
	s, isStr := v.(string)
	return s, ok && isStr
}

// fieldInt 取一项的整数值。数是从 JSON 里读出来的，按 int64 存放，不换成 int：换成 int 在 int 比 int64 窄的机器上会丢精度。
func fieldInt(o *jsonorder.Object, key string) (int64, bool) {
	v, ok := o.Get(key)
	n, isNum := v.(json.Number)
	if !ok || !isNum {
		return 0, false
	}
	i, err := strconv.ParseInt(n.String(), 10, 64)
	return i, err == nil
}

// Options 是生成一个数据包时要给的各项。
type Options struct {
	Tag         string    // 这一期 Release 的标签；约定是 catalog-<世界时的日期与时分>
	Repository  string    // 发布数据包的仓库在 GitHub 上的名字（组织加仓库名）
	GeneratedAt time.Time // 这一批数据生成的时间；精确到秒
	ColdStart   bool      // 这一次运行是不是冷启动
	Component   Component
	Registries  []string      // 设置里的制品仓列表（仓库名）
	Purge       []string      // 删除名单里的仓库（仓库名）
	Registry    *RegistrySync // 这一次运行里 registry 这件事的输出；这一次没有运行 registry、没有给出它的输出时为空
	State       []byte        // 状态附件 state.tar.gz 的内容（组件的 state save 写出的文件）；这一期不带状态时为空
}

// DefaultTag 给出默认的标签：catalog 加世界时的日期与时分。
func DefaultTag(now time.Time) string { return "catalog-" + now.UTC().Format("20060102-1504") }

var (
	tagRE        = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	repositoryRE = regexp.MustCompile(`^[A-Za-z0-9.-]+/[A-Za-z0-9._-]+$`)
	hex64RE      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Validate 核对 Options 里的文字项。
func (o Options) Validate() error {
	var problems []string
	switch {
	case o.Tag == "":
		problems = append(problems, "没有给标签")
	case !tagRE.MatchString(o.Tag):
		problems = append(problems, fmt.Sprintf("标签 %q 只能由字母、数字、点、下划线与连字符组成，最多 100 个字符", o.Tag))
	}
	if !repositoryRE.MatchString(o.Repository) {
		problems = append(problems, fmt.Sprintf("仓库名 %q 要写成「组织加仓库名」", o.Repository))
	}
	if !hex64RE.MatchString(o.Component.ProgramSHA256) {
		problems = append(problems, "程序的 SHA-256 要是 64 位小写的十六进制")
	}
	if o.GeneratedAt.IsZero() {
		problems = append(problems, "没有给生成的时间")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "；"))
	}
	return nil
}

// File 是数据包里的一个附件。
type File struct {
	Name string
	Data []byte
	Rows int // 附件里的行数
}

// Package 是生成好的一个数据包：13 个附件、说明文件与校验文件，都在内存里；带了状态附件时另有它一个文件。
type Package struct {
	GeneratedAt string          // 这一批数据生成的时间（世界时，年-月-日T时:分:秒Z）
	Attachments []File          // 按名字排序
	Manifest    []byte          // release.json
	Sums        []byte          // SHA256SUMS
	State       []byte          // 状态附件 state.tar.gz；这一期不带状态时为空
	Delete      map[string]bool // python_packages、reg_packages 这一次写进平台时允不允许删除（约定第 3.6.3 节第 5 点）
	URLPattern  string          // reg_packages 删除时匹配的网页地址样式；不允许删除时是空
	Notes       []string        // 生成时记下的话：两张表为什么允许或不允许删除
}

// sourceJobs 是说明文件 sources 里记的四个来源，与组件的子命令同名。
var sourceJobs = []string{"registry", "conan", "support", "brew"}

// Build 从组件自己的库生成一个数据包。选项里的文字项先核对；读到的值不合约定时返回错误，不生成。
func Build(ctx context.Context, db *sql.DB, opts Options) (*Package, error) {
	if err := opts.Validate(); err != nil {
		return nil, fmt.Errorf("生成数据包的选项不对: %w", err)
	}
	pk := &Package{Delete: map[string]bool{"python_packages": false, "reg_packages": false}}
	for _, a := range Attachments {
		rows, err := a.readRows(ctx, db)
		if err != nil {
			return nil, fmt.Errorf("生成 %s: %w", a.Name, err)
		}
		// 映像是空的而这张表的映像不应该为空：上游取到的东西为空时组件不写映像，所以空的映像说明这一次的采集不完整
		// （与写平台的表时相同，internal/platform 的 ErrMirrorEmpty）。这样的数据包发出去，读的一方会把它当成完整的数据。
		if a.Mirror != "" && !a.AllowEmpty && len(rows) == 0 {
			return nil, fmt.Errorf("生成 %s: 映像表 %s 是空的，这一次的采集不完整，不生成数据包", a.Name, a.Mirror)
		}
		data, err := a.encode(rows)
		if err != nil {
			return nil, fmt.Errorf("生成 %s: %w", a.Name, err)
		}
		pk.Attachments = append(pk.Attachments, File{Name: a.Name, Data: data, Rows: len(rows)})
	}
	sort.Slice(pk.Attachments, func(i, j int) bool { return pk.Attachments[i].Name < pk.Attachments[j].Name })
	pk.decideDelete(opts)
	sources, err := lastSyncTimes(ctx, db)
	if err != nil {
		return nil, err
	}
	pk.GeneratedAt = opts.GeneratedAt.UTC().Format(timeFormat)
	pk.State = opts.State
	pk.Manifest = pk.manifest(opts, sources)
	pk.Sums = pk.sums()
	return pk, nil
}

// decideDelete 定下两个写入参数，规则与组件现在直接写平台的表时相同（internal/jobs 的 registryTargets；
// 《制品数据发布格式 约定》第 3.6.3 节第 5 点）。python_packages 是删除名单里的仓库（默认只有 pypi）这一次完整地同步了、
// 没有出错；reg_packages 是删除名单里有这个仓库（默认没有，所以默认不删），并且取详情失败的包不超过 20%
// （registry 的输出里只有全部的仓合计跳过的条数，所以这里用合计来判断，比按单个仓判断更严）。
// 这一次没有运行 registry，或者 registry 只采集了给出的几个包、没有同步设置里的全部仓库时都不删。
func (pk *Package) decideDelete(o Options) {
	purge := map[string]bool{}
	for _, s := range o.Purge {
		purge[strings.ToLower(strings.TrimSpace(s))] = true
	}
	switch {
	case o.Registry == nil:
		pk.Notes = append(pk.Notes, "这一次运行没有给出 registry 的输出：python_packages、reg_packages 都不允许删除")
		return
	case len(o.Registry.Only) > 0:
		pk.Notes = append(pk.Notes, "这一次 registry 只采集了给出的几项（--only）：python_packages、reg_packages 都不允许删除")
		return
	case !o.allRegistriesSynced():
		pk.Notes = append(pk.Notes, "这一次 registry 没有同步设置里的全部仓库：python_packages、reg_packages 都不允许删除")
		return
	}
	if !purge["pypi"] {
		pk.Notes = append(pk.Notes, "删除名单里没有 pypi：python_packages 不允许删除")
	} else if r, ok := o.Registry.Result("pypi"); !ok || r.Error != "" || r.Pulled <= 0 {
		pk.Notes = append(pk.Notes, "这一次没有完整地同步 pypi 仓：python_packages 不允许删除")
	} else {
		pk.Delete["python_packages"] = true
	}
	var slugs []string
	seen := map[string]bool{}
	for _, reg := range o.Registries {
		slug := strings.ToLower(strings.TrimSpace(reg))
		if slug == "" || slug == "pypi" || !purge[slug] || seen[slug] {
			continue
		}
		seen[slug] = true
		slugs = append(slugs, slug)
	}
	switch {
	case len(slugs) == 0:
		pk.Notes = append(pk.Notes, "删除名单里没有类型不是 pypi 的仓：reg_packages 不允许删除")
	case len(slugs) > 1:
		// 说明文件里 reg_packages 只记得出一个网页地址样式，所以删除名单里有几个这样的仓时都不删。
		pk.Notes = append(pk.Notes, "删除名单里有多个类型不是 pypi 的仓（"+strings.Join(slugs, "、")+"），说明文件里只记得出一个网页地址样式：reg_packages 不允许删除")
	default:
		if r, ok := o.Registry.Result(slugs[0]); !ok || r.Error != "" || r.Pulled <= 0 || o.Registry.TotalSkipped*5 > r.Pulled {
			pk.Notes = append(pk.Notes, "这一次没有完整地同步 "+slugs[0]+" 仓，或者取详情失败的包超过 20%：reg_packages 不允许删除")
		} else {
			pk.Delete["reg_packages"], pk.URLPattern = true, "%/"+slugs[0]+"/%"
		}
	}
}

// allRegistriesSynced 报告 registry 的输出里有没有设置里的每一个仓库（同步出错的仓也在输出里，带着出错说明）。
func (o Options) allRegistriesSynced() bool {
	for _, reg := range o.Registries {
		slug := strings.ToLower(strings.TrimSpace(reg))
		if slug == "" {
			continue
		}
		if _, ok := o.Registry.Result(slug); !ok {
			return false
		}
	}
	return true
}

// SHA256 是这个附件的 SHA-256（64 位小写的十六进制）。
func (f File) SHA256() string { return sha256Hex(f.Data) }

// lastSyncTimes 读各来源最后同步的时刻：组件的运行记录里每件事最近一次成功的运行结束的时刻。
// 还没有成功运行过的来源不写进去。
func lastSyncTimes(ctx context.Context, db *sql.DB) (*jsonorder.Object, error) {
	o := jsonorder.New()
	for _, job := range sourceJobs {
		var ended string
		err := db.QueryRowContext(ctx, `SELECT ended_at FROM runs WHERE job = ? AND status = 'ok' AND ended_at IS NOT NULL
		    ORDER BY started_at DESC, rowid DESC LIMIT 1`, job).Scan(&ended)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("读 %s 最后同步的时刻: %w", job, err)
		}
		o.Set(job, ended)
	}
	return o, nil
}

// manifest 写说明文件 release.json（约定第 3.7 节）：缩进 2 格，末尾一个换行，键的顺序固定。
// files 按 name 排序；platform/ 下的附件另带 rows，python_packages、reg_packages 另带 delete_allowed，
// reg_packages 允许删除时另带 url_pattern。
// 这一期带状态附件时，最外层在 files 后面另有一项 state：状态附件的名字、字节数与 SHA-256（约定第 3.7 节第 4 版，只增的改动）。
// 状态附件不算进 files，也不写进校验文件：读方只取 files 里的附件，不必取它（internal/state）。
func (pk *Package) manifest(o Options, sources *jsonorder.Object) []byte {
	doc := jsonorder.New()
	doc.Set("schema_version", 1)
	doc.Set("tag", o.Tag)
	doc.Set("repository", o.Repository)
	doc.Set("generated_at", o.GeneratedAt.UTC().Format(timeFormat))
	doc.Set("cold_start", o.ColdStart)
	comp := jsonorder.New()
	comp.Set("version", o.Component.Version)
	comp.Set("commit", o.Component.Commit)
	comp.Set("program_sha256", o.Component.ProgramSHA256)
	doc.Set("component", comp)
	doc.Set("sources", sources)
	files := make([]any, 0, len(pk.Attachments))
	for _, f := range pk.Attachments {
		fo := jsonorder.New()
		fo.Set("name", f.Name)
		fo.Set("bytes", len(f.Data))
		fo.Set("sha256", sha256Hex(f.Data))
		fo.Set("rows", f.Rows)
		switch f.Name {
		case PlatformDir + "python_packages.jsonl.gz":
			fo.Set("delete_allowed", pk.Delete["python_packages"])
		case PlatformDir + "reg_packages.jsonl.gz":
			fo.Set("delete_allowed", pk.Delete["reg_packages"])
			if pk.URLPattern != "" {
				fo.Set("url_pattern", pk.URLPattern)
			}
		}
		files = append(files, fo)
	}
	doc.Set("files", files)
	if pk.State != nil {
		so := jsonorder.New()
		so.Set("name", StateName)
		so.Set("bytes", len(pk.State))
		so.Set("sha256", sha256Hex(pk.State))
		doc.Set("state", so)
	}
	return append(jsonorder.EncodeIndent(doc), '\n')
}

// sums 写校验文件 SHA256SUMS（约定第 3.7 节）：一行是「64 位小写十六进制的 SHA-256、两个空格、附件的名字」，
// 按名字排序，格式与 sha256sum 的输出相同；列出除它自己、签名文件与状态附件以外的全部附件，其中有 release.json 的一行。
// 状态附件不列：读方用 sha256sum -c 核对时不必取它；它的字节数与 SHA-256 记在说明文件的 state 一项里。
func (pk *Package) sums() []byte {
	type entry struct{ name, sum string }
	es := []entry{{ManifestName, sha256Hex(pk.Manifest)}}
	for _, f := range pk.Attachments {
		es = append(es, entry{f.Name, sha256Hex(f.Data)})
	}
	sort.Slice(es, func(i, j int) bool { return es[i].name < es[j].name })
	var b bytes.Buffer
	for _, e := range es {
		b.WriteString(e.sum)
		b.WriteString("  ")
		b.WriteString(e.name)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// Write 把数据包写进 dir：平台各表的附件在 platform/ 子目录里，说明文件与校验文件在最上一层；带了状态附件时它也在最上一层。
// dir 还不存在时建它；已经有 dir 时里面不能有文件（免得与新写出的文件混在一起）。
// 文件的权限 0644、目录 0755。写到一半出错时留下已经写出的文件，由调用方处理这一段输出。
func (pk *Package) Write(dir string) error {
	if err := checkEmpty(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, PlatformDir), 0o755); err != nil {
		return err
	}
	write := func(name string, data []byte) error {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o644)
	}
	for _, f := range pk.Attachments {
		if err := write(f.Name, f.Data); err != nil {
			return fmt.Errorf("写 %s: %w", f.Name, err)
		}
	}
	if err := write(ManifestName, pk.Manifest); err != nil {
		return fmt.Errorf("写 %s: %w", ManifestName, err)
	}
	if err := write(SumsName, pk.Sums); err != nil {
		return fmt.Errorf("写 %s: %w", SumsName, err)
	}
	if pk.State != nil {
		if err := write(StateName, pk.State); err != nil {
			return fmt.Errorf("写 %s: %w", StateName, err)
		}
	}
	return nil
}

// checkEmpty 报告 dir 里有没有文件：目录不存在，或者存在且里面没有文件时通过。
func checkEmpty(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s 不是目录", dir)
	}
	var first string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && first == "" {
			first = path
		}
		return nil
	})
	if err != nil {
		return err
	}
	if first != "" {
		return fmt.Errorf("%s 里已经有文件（例如 %s）；数据包要写进一个空的目录", dir, first)
	}
	return nil
}
