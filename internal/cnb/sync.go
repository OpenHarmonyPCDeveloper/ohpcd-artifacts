package cnb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Package 是列包接口里的一个包，连同取到的详情与版本标签。
type Package struct {
	Name     string           `json:"name"`
	ListItem map[string]any   `json:"-"`
	Detail   map[string]any   `json:"-"` // 详情取失败时是空
	Tags     []map[string]any `json:"-"` // 全部版本标签，按推送时间从新到旧；详情取失败时是空
}

// Result 是同步一个仓库的结果，各项的含义与平台后端现在的相同。
type Result struct {
	Slug    string `json:"slug"`
	Type    string `json:"type"`
	Pulled  int    `json:"pulled"`  // 列包接口返回的条数（即包数）
	Written int    `json:"written"` // 写进库里的条数
	Skipped int    `json:"skipped"` // 跳过的条数（详情取失败、字段不全等）
	Purged  int    `json:"purged"`  // 从平台表里删除的条数；只写自己的库时是 0
	Error   string `json:"error,omitempty"`
}

// OK 报告这个仓库的同步有没有出错。
func (r Result) OK() bool { return r.Error == "" }

// Outcome 是同步一个仓库取到的全部内容。
type Outcome struct {
	Result   Result
	Packages []Package
}

// TableOfType 给出一种类型的仓库写平台的哪张表。
func TableOfType(typ string) string {
	switch typ {
	case "conan", "cargo", "npm", "maven":
		return "reg_packages"
	case "pypi":
		return "python_packages"
	}
	return ""
}

// TypeOfSlug 由仓库名得到接口里的类型：小写的仓库名。
func TypeOfSlug(slug string) string { return strings.ToLower(slug) }

func tagPushAt(tag map[string]any) string {
	lp := AsMap(tag["last_pusher"])
	if lp == nil {
		return ""
	}
	return AsString(lp["push_at"])
}

// SortTagsNewestFirst 按推送时间从新到旧排列版本标签。时间相同保持原来的先后。
func SortTagsNewestFirst(tags []map[string]any) {
	sort.SliceStable(tags, func(i, j int) bool { return tagPushAt(tags[i]) > tagPushAt(tags[j]) })
}

// LatestTag 取推送时间最新的那个版本标签。没有标签时返回空。
func LatestTag(detail map[string]any) map[string]any {
	tags := TagsNewestFirst(detail)
	if len(tags) == 0 {
		return nil
	}
	return tags[0]
}

// TagsNewestFirst 把详情里的标签按推送时间从新到旧排好返回。
func TagsNewestFirst(detail map[string]any) []map[string]any {
	tags := AsMaps(detail["tags"])
	SortTagsNewestFirst(tags)
	return tags
}

// AsMaps 取一个对象列表；不是列表时返回空。
func AsMaps(v any) []map[string]any {
	list, _ := v.([]any)
	var out []map[string]any
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// ExtractPusher 从版本标签或详情里取推送者的昵称：先看标签里的，标签里没有可用的再看详情里的。
func ExtractPusher(detail, tag map[string]any) string {
	var src any
	if tag != nil {
		src = tag["last_pusher"]
	}
	if !truthy(src) {
		src = detail["last_pusher"]
	}
	switch s := src.(type) {
	case map[string]any:
		if v := AsString(s["nickname"]); v != "" {
			return v
		}
		return AsString(s["name"])
	case string:
		return s
	}
	return ""
}

// truthy 按现行代码的「或」判断一个值算不算有：空值、空对象、空串都算没有。
func truthy(v any) bool {
	switch s := v.(type) {
	case nil:
		return false
	case string:
		return s != ""
	case map[string]any:
		return len(s) > 0
	case bool:
		return s
	}
	return true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// RegRow 是将要写进平台表 reg_packages 的一行（conan 等仓库：每个包一行，取最新的版本）。
type RegRow struct {
	Name         string
	Version      string
	Category     string
	Description  string
	PullCount    int
	WebURL       string
	Pusher       string
	RegistryAddr string
}

// MapToRegRow 把列包接口的一个包与它的详情合成 reg_packages 的一行。字段不全时 ok 为假。
func MapToRegRow(cfg Config, slug string, listItem, detail map[string]any) (RegRow, bool) {
	name := AsString(listItem["name"])
	if name == "" {
		name = AsString(detail["package"])
	}
	if name == "" {
		return RegRow{}, false
	}
	tag := LatestTag(detail)
	version := AsString(tag["name"])
	if version == "" {
		version = AsString(listItem["version"])
	}
	if version == "" {
		return RegRow{}, false
	}
	pull := pullCountOr(detail["pull_count"], listItem["pull_count"])
	hint := AsString(detail["desc"])
	if hint == "" {
		hint = AsString(listItem["description"])
	}
	description := hint
	if description == "" {
		description = AsString(tag["desc"])
	}
	return RegRow{
		Name:         truncate(name, 128),
		Version:      truncate(version, 64),
		Category:     Classify(name, hint),
		Description:  description,
		PullCount:    pull,
		WebURL:       BuildWebURL(cfg, slug, name, version),
		Pusher:       ExtractPusher(detail, tag),
		RegistryAddr: AsString(detail["address"]),
	}, true
}

// PyVersionRow 是将要写进平台表 python_packages 的一个包版本。
type PyVersionRow struct {
	Name         string
	Version      string
	Summary      string
	Author       string
	ProjectURL   string
	PullCount    int
	WebURL       string
	Pusher       string
	RegistryAddr string
}

// UnnamedVersion 是标签取不到名字时代替版本号的名字；组件不写这一种行。
const UnnamedVersion = "latest"

// PyRows 把同步 pypi 仓库的结果变成将要写进 python_packages 的行：每个版本标签一行。
// 标签没有名字时不写这一行，个数记在 unnamed 里（《制品采集独立化 设计》第 9.2 节）。
func PyRows(cfg Config, slug string, pkgs []Package) (rows []PyVersionRow, unnamed int) {
	for _, p := range pkgs {
		if p.Name == "" {
			continue
		}
		tags := p.Tags
		if len(tags) == 0 {
			tags = []map[string]any{{"name": AsString(p.ListItem["version"])}}
		}
		for _, tag := range tags {
			version := AsString(tag["name"])
			if version == "" {
				version = AsString(p.ListItem["version"])
			}
			if version == "" || version == UnnamedVersion {
				unnamed++
				continue
			}
			pull := pullCountOr(tag["pull_count"], p.Detail["pull_count"], p.ListItem["pull_count"])
			summary := AsString(p.Detail["desc"])
			if summary == "" {
				summary = AsString(p.ListItem["description"])
			}
			rows = append(rows, PyVersionRow{
				Name:         p.Name,
				Version:      version,
				Summary:      summary,
				Author:       ExtractPusher(p.Detail, tag),
				ProjectURL:   BuildWebURL(cfg, slug, p.Name, version),
				PullCount:    pull,
				WebURL:       BuildWebURL(cfg, slug, p.Name, version),
				Pusher:       ExtractPusher(p.Detail, tag),
				RegistryAddr: AsString(p.Detail["address"]),
			})
		}
	}
	return rows, unnamed
}

// ErrNotFound 表示制品仓里没有这个包（详情接口返回 404）。
var ErrNotFound = errors.New("制品仓里没有这个包")

// FetchPackage 只取一个包：详情与全部版本标签（详情给的标签不全时再取全量）。
// 只用于「只采集某一个包」的运行。制品仓里没有这个包时返回 ErrNotFound，其余失败返回取到的错误。
func FetchPackage(ctx context.Context, c *Client, slug, name string) (Package, error) {
	typ := TypeOfSlug(slug)
	detail, err := c.PackageDetail(ctx, slug, typ, name)
	if err != nil {
		var se StatusError
		if errors.As(err, &se) && se.Code == 404 {
			return Package{}, ErrNotFound
		}
		return Package{}, err
	}
	p := Package{Name: name, Detail: detail}
	p.Tags = TagsNewestFirst(detail)
	if total, _ := AsInt(detail["tag_total"]); total > len(p.Tags) {
		if tags := c.GetPackageTags(ctx, slug, typ, name); len(tags) > 0 {
			p.Tags = tags
		}
	}
	return p, nil
}

// SyncRegistry 同步一个仓库：先翻页取全部包名，再同时取每个包的详情；pypi 的包在详情给的标签不全时再取全量标签。
// 列包接口返回空时不取详情。
//
// 列包没有取到时（接口回答 401、403 或别的状态码，重试后仍连不上）返回错误，结果里不带任何包：这时分不出仓库里是真的没有包，
// 还是这一轮没有取到。调用方按出错处理，不拿这一轮的结果去写库——残缺的清单不能用来判断哪些行已经不在仓库里。
// 列包成功而个别包的详情、标签取不到时不算错，那几个包记成跳过（见 Result.Skipped）。
func SyncRegistry(ctx context.Context, c *Client, cfg Config, slug string, threads int) (Outcome, error) {
	typ := TypeOfSlug(slug)
	res := Result{Slug: slug, Type: typ}
	items, err := c.ListAllPackagesStrict(ctx, slug, typ, 400)
	if err != nil {
		res.Error = "list failed: " + err.Error()
		return Outcome{Result: res}, err
	}
	res.Pulled = len(items)
	if len(items) == 0 {
		return Outcome{Result: res}, nil
	}

	names := make([]string, 0, len(items))
	for _, it := range items {
		if n := AsString(it["name"]); n != "" {
			names = append(names, n)
		}
	}
	details := fetchDetails(ctx, c, slug, typ, names, threads)

	pkgs := make([]Package, 0, len(items))
	for _, it := range items {
		name := AsString(it["name"])
		p := Package{Name: name, ListItem: it}
		if name == "" {
			res.Skipped++
			pkgs = append(pkgs, p)
			continue
		}
		p.Detail = details[name]
		if len(p.Detail) == 0 {
			res.Skipped++
		} else {
			p.Tags = TagsNewestFirst(p.Detail)
		}
		pkgs = append(pkgs, p)
	}
	if TableOfType(typ) == "python_packages" {
		fetchFullTags(ctx, c, slug, typ, pkgs, threads)
	}
	return Outcome{Result: res, Packages: pkgs}, nil
}

// fetchDetails 同时取每个包的详情，同时进行的个数不超过 limit。取失败的包不在结果里。
func fetchDetails(ctx context.Context, c *Client, slug, typ string, names []string, limit int) map[string]map[string]any {
	if limit <= 0 {
		limit = 10
	}
	out := make(map[string]map[string]any, len(names))
	var mu sync.Mutex
	var wg sync.WaitGroup
	queue := make(chan string)
	for range limit {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range queue {
				if d := c.GetPackageDetail(ctx, slug, typ, name); len(d) > 0 {
					mu.Lock()
					out[name] = d
					mu.Unlock()
				}
			}
		}()
	}
	for _, n := range names {
		queue <- n
	}
	close(queue)
	wg.Wait()
	return out
}

// fetchFullTags 给「标签总数多于详情里给出的个数」的包取全量标签，取到后替换详情里的标签。
func fetchFullTags(ctx context.Context, c *Client, slug, typ string, pkgs []Package, limit int) {
	if limit <= 0 {
		limit = 10
	}
	var need []int
	for i := range pkgs {
		if len(pkgs[i].Detail) == 0 {
			continue
		}
		total, _ := AsInt(pkgs[i].Detail["tag_total"])
		if total > len(pkgs[i].Tags) {
			need = append(need, i)
		}
	}
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for _, i := range need {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			tags := c.GetPackageTags(ctx, slug, typ, pkgs[i].Name)
			<-sem
			if len(tags) > 0 {
				SortTagsNewestFirst(tags)
				pkgs[i].Tags = tags
			}
		}(i)
	}
	wg.Wait()
}

// TagsDigest 给一个包的全部版本标签算一个摘要：标签的名字与推送时间变了，摘要就变。
func TagsDigest(tags []map[string]any) string {
	lines := make([]string, 0, len(tags))
	for _, t := range tags {
		lines = append(lines, AsString(t["name"])+"|"+tagPushAt(t))
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// pullCountOr 按给出的顺序取第一个不是 0 的拉取次数，都没有时是 0。与旧采集相同（它用 or 串起来取值）：
// 版本标签上的拉取次数常常是 0，这时要取包的，不能把 0 写进平台的表
// （测试机第 2 步的比对里有 96 行因此只在拉取次数上不同）。
func pullCountOr(values ...any) int {
	for _, v := range values {
		if n, ok := AsInt(v); ok && n != 0 {
			return n
		}
	}
	return 0
}
