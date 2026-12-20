package contract

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/readers"
)

// 一批文件相对另一批的核对结论。
const (
	StateUnchanged    = "没有变化"
	StateAdditive     = "只增"
	StateNewFile      = "新增文件"
	StateValueChange  = "取值有改动"
	StateIncompatible = "不兼容"
	StateDataDiffers  = "数据不同"
	StateBaselineBad  = "基线有问题"
)

// CompareReport 是新的一批相对旧的一批的核对结果。
type CompareReport struct {
	Files []FileCompare `json:"files"`
	// OK 为真表示新的一批相对旧的一批只增（或没有变化、只多了新文件）。
	OK bool `json:"ok"`
	// Compatible 为真表示没有任何文件判为「不兼容」或「基线有问题」；「数据不同」与「取值有改动」
	// 不是格式问题，但要人看过才能发布。
	Compatible bool `json:"compatible"`
}

// FileCompare 是一个文件的核对结果。路径里数组的下标一律写成 [*]，同类的地方只列一次。
type FileCompare struct {
	Name          string          `json:"name"`
	State         string          `json:"state"`
	Added         []string        `json:"added,omitempty"`
	Removed       []string        `json:"removed,omitempty"`
	TypeChanged   []string        `json:"type_changed,omitempty"`
	ValueChanged  []string        `json:"value_changed,omitempty"`
	LengthChanged []string        `json:"length_changed,omitempty"`
	TimeVarying   []string        `json:"time_varying,omitempty"`
	URLs          []string        `json:"urls,omitempty"`
	Known         []string        `json:"known,omitempty"`
	Problems      []string        `json:"problems,omitempty"`
	Readers       []ReaderCompare `json:"readers,omitempty"`
}

// ReaderCompare 是一个读方模型在两批文件上的结果比较。
type ReaderCompare struct {
	Name string `json:"name"`
	Same bool   `json:"same"`
	Note string `json:"note,omitempty"`
}

// maxListed 是每一类路径最多列出的条数。
const maxListed = 40

type diffOut struct {
	buckets map[string]map[string]bool
}

func newDiffOut() *diffOut {
	return &diffOut{buckets: map[string]map[string]bool{}}
}

// add 记一处差异：数组的下标一律写成 [*]，同一处只记一次。
func (d *diffOut) add(bucket, key string) {
	key = collapse(key)
	if d.buckets[bucket] == nil {
		d.buckets[bucket] = map[string]bool{}
	}
	d.buckets[bucket][key] = true
}

func (d *diffOut) list(bucket string) []string {
	set := d.buckets[bucket]
	if len(set) == 0 {
		return nil
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var indexInPath = regexp.MustCompile(`\[\d+\]`)

// Compare 核对 candidate 目录里的一批文件相对 baseline 目录里的一批：格式有没有问题，
// 旧文件里的键有没有被去掉或改类型，每个读方读到的内容有没有变。两边目录里以 .json 或 .json.gz 结尾的
// 文件都在核对范围内（fingerprints.json 是导出过程的中间文件，不算）。
func Compare(baselineDir, candidateDir string) CompareReport {
	names := map[string]bool{}
	for _, dir := range []string{baselineDir, candidateDir} {
		for _, name := range PublishedFiles {
			names[name] = true
		}
		names[DiscoveryFile] = true
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			n := e.Name()
			if !e.IsDir() && n != "fingerprints.json" && n != "baseline.json" && (strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".json.gz")) {
				names[n] = true
			}
		}
	}
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Strings(list)
	report := CompareReport{OK: true, Compatible: true}
	for _, name := range list {
		fc := compareFile(name, baselineDir, candidateDir)
		if fc.State != StateUnchanged && fc.State != StateAdditive && fc.State != StateNewFile {
			report.OK = false
		}
		if fc.State == StateIncompatible || fc.State == StateBaselineBad {
			report.Compatible = false
		}
		report.Files = append(report.Files, fc)
	}
	return report
}

func compareFile(name, baselineDir, candidateDir string) FileCompare {
	b, c := Load(baselineDir, name), Load(candidateDir, name)
	fc := FileCompare{Name: name}
	bMissing := strings.HasPrefix(b.Err, "读取失败")
	cMissing := strings.HasPrefix(c.Err, "读取失败")
	switch {
	case bMissing && cMissing:
		fc.State = StateUnchanged
		return fc
	case cMissing:
		fc.State, fc.Problems = StateIncompatible, []string{"旧的一批有这个文件，新的一批没有"}
		return fc
	case bMissing:
		v := Check(name, c)
		fc.Problems, fc.Known = v.Problems, v.Known
		if len(fc.Problems) > 0 {
			fc.State = StateIncompatible
			return fc
		}
		fc.State = StateNewFile
		return fc
	case b.Err != "":
		fc.State, fc.Problems = StateBaselineBad, []string{"旧的一批读不了：" + b.Err}
		return fc
	}
	// 读方比较对两批都做：新的一批有格式问题时，读方的结果说明这个问题对读方的影响
	fc.Readers = runReaders(name, b, c)
	if c.Err != "" {
		fc.State, fc.Problems = StateIncompatible, []string{"新的一批读不了：" + c.Err}
		return fc
	}
	v := Check(name, c)
	fc.Problems, fc.Known = v.Problems, v.Known
	if len(fc.Problems) > 0 {
		fc.State = StateIncompatible
		return fc
	}

	d := newDiffOut()
	diffJSON(name, b.Doc, c.Doc, "", d)
	fc.Added, fc.Removed, fc.TypeChanged = d.list("added"), d.list("removed"), d.list("type_changed")
	fc.ValueChanged, fc.LengthChanged = d.list("value_changed"), d.list("length_changed")
	fc.TimeVarying, fc.URLs = d.list("time_varying"), d.list("urls")
	if name == readers.BrewFile && str(b.Doc["payload"]) != str(c.Doc["payload"]) {
		// payload 是一段文本，里面配方的增减不会表现为键的变化；按数据不同处理，配方一级的对照由读方比较给出
		fc.LengthChanged = append(fc.LengthChanged, "payload")
	}
	switch {
	case len(fc.Removed) > 0 || len(fc.TypeChanged) > 0:
		fc.State = StateIncompatible
	case anyReaderDiffers(fc.Readers):
		fc.State = StateIncompatible
	case len(fc.URLs) > 0:
		// 新增或改动的地址里有客户端白名单不接受的主机：客户端不改代码就下载不了
		fc.State = StateIncompatible
	case len(fc.LengthChanged) > 0:
		// 数组长度不同说明两批的数据内容不同，没法只从文件判断格式有没有变
		fc.State = StateDataDiffers
	case len(fc.ValueChanged) > 0:
		fc.State = StateValueChange
	case len(fc.Added) > 0:
		fc.State = StateAdditive
	default:
		fc.State = StateUnchanged
	}
	return fc
}

func anyReaderDiffers(rs []ReaderCompare) bool {
	for _, r := range rs {
		if !r.Same {
			return true
		}
	}
	return false
}

// diffJSON 逐层比较两个 JSON 值：新的一批多出来的键记为新增；旧的一批有、新的一批没有的键记为移除；
// 种类不同的记为改类型；取值不同的记为取值改动（每次生成都会变的时间与指纹除外）。
func diffJSON(name string, b, c any, path string, d *diffOut) {
	switch bv := b.(type) {
	case map[string]any:
		cv, ok := c.(map[string]any)
		if !ok {
			d.add("type_changed", path)
			return
		}
		for _, k := range sortedKeys(bv) {
			p := joinPath(path, k)
			if _, has := cv[k]; !has {
				d.add("removed", p)
				continue
			}
			diffJSON(name, bv[k], cv[k], p, d)
		}
		for _, k := range sortedKeys(cv) {
			if _, has := bv[k]; !has {
				p := joinPath(path, k)
				d.add("added", p)
				noteURL(cv[k], p, d)
			}
		}
	case []any:
		cv, ok := c.([]any)
		if !ok {
			d.add("type_changed", path)
			return
		}
		if len(bv) != len(cv) {
			d.add("length_changed", fmt.Sprintf("%s（%d 项 → %d 项）", path, len(bv), len(cv)))
		}
		n := len(bv)
		if len(cv) < n {
			n = len(cv)
		}
		for i := 0; i < n; i++ {
			diffJSON(name, bv[i], cv[i], fmt.Sprintf("%s[%d]", path, i), d)
		}
	default:
		if jsonKind(b) != jsonKind(c) {
			d.add("type_changed", path)
			return
		}
		if jsonEqual(b, c) {
			return
		}
		if timeVarying(name, path) {
			d.add("time_varying", path)
			return
		}
		d.add("value_changed", path)
		noteURL(c, path, d)
	}
}

// noteURL 记下新增或改动取值的地址里，客户端白名单不接受的主机。只看以 http:// 或 https:// 开头的取值
// （两个客户端只接受这样的地址）；内容是地址的文本（例如 brew 签名清单的 payload）不在这里看。
func noteURL(v any, path string, d *diffOut) {
	s, ok := v.(string)
	if !ok || !(strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) {
		return
	}
	host := readers.HostOf(s)
	var who []string
	if !readers.DevBoxHostAllowed(host) {
		who = append(who, "DevBox")
	}
	if !readers.PolarisHostAllowed(host) {
		who = append(who, "PolarisTerm")
	}
	if len(who) > 0 {
		d.add("urls", fmt.Sprintf("%s：%s 的地址，%s 不接受这个主机", collapse(path), host, strings.Join(who, "、")))
	}
}

// timeVarying 判断一个路径上的取值是不是每次生成都会变、与兼容性无关。
func timeVarying(name, path string) bool {
	switch name {
	case DiscoveryFile:
		return path == "updated_at" || path == "artifact_repo.manifest" || strings.HasPrefix(path, "catalog_fingerprints.")
	case "manifest.json":
		return path == "updated"
	case readers.BrewFile:
		// 每次签名得到的签名字节都不同（PS512 的填充带随机数），与数据无关
		return strings.HasPrefix(path, "signatures")
	default:
		return path == "generated_at"
	}
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func collapse(path string) string {
	return indexInPath.ReplaceAllString(path, "[*]")
}

// readerSpec 是一个读方模型在一类文件上的用法。index 为 nil 的读方（发现文档的读方）整体比较；
// 其余读方按条目比较：index 把读方的结果整理成「名字 → 这一个条目读到的内容」的表。
type readerSpec struct {
	name  string
	file  string
	run   func(doc map[string]any) any
	index func(out any) map[string]any
}

// asAny 把读方模型的结果类型统一成 any。
func asAny[T any](f func(doc map[string]any) T) func(doc map[string]any) any {
	return func(doc map[string]any) any { return f(doc) }
}

func readerSpecs(name string) []readerSpec {
	switch name {
	case "manifest.json":
		return []readerSpec{
			{"DevBox 清单（EnvStore.applyManifest）", name, asAny(readers.DevBoxManifest), readers.KeysIndex},
			{"网关目录接口（runtimes._normalize）", name, asAny(readers.GatewayNormalize),
				func(out any) map[string]any { return readers.RowsIndex(obj(out)["packages"]) }},
			{"门户清单读取（load.ts loadManifest）", name, func(doc map[string]any) any { return readers.PortalManifestUsable(doc) }, nil},
		}
	case "python-status.json.gz":
		return []readerSpec{
			{"DevBox 状态目录（PyCatalogService.parse）", name, asAny(readers.DevBoxPyStatus), readers.RowsIndex},
			{"PolarisTerm 状态索引（dvCatalogLoad）", name, func(doc map[string]any) any { return readers.PolarisCatalog(doc, nil)["status"] }, readers.KeysIndex},
		}
	case "python-packages.json.gz":
		return []readerSpec{
			{"DevBox 版本目录（PyVersionsService.parse）", name, asAny(readers.DevBoxPyVersions), readers.KeysIndex},
			{"PolarisTerm 版本索引（dvCatalogLoad）", name, func(doc map[string]any) any { return readers.PolarisCatalog(nil, doc)["versions"] }, readers.KeysIndex},
		}
	case "npm-packages.json.gz":
		return []readerSpec{{"DevBox npm 目录（NpmCatalogService.parse）", name, asAny(readers.DevBoxNpm), readers.RowsIndex}}
	case "conan-packages.json.gz":
		return []readerSpec{{"DevBox Conan 目录（ConanCatalogService.parse）", name, asAny(readers.DevBoxConan), readers.RowsIndex}}
	case readers.BrewFile:
		return []readerSpec{{"DevBox brew 目录（BrewCatalogService 的 CatalogStore.parse）", name, asAny(readers.DevBoxBrewFormulas), readers.RowsIndex}}
	case DiscoveryFile:
		return []readerSpec{
			{"DevBox 发现文档（DiscoveryService.parse）", name, asAny(readers.DevBoxParseDiscovery), nil},
			{"PolarisTerm 发现文档（discParse）", name, asAny(readers.PolarisParseDiscovery), nil},
			{"PolarisTerm 清单加载条件（dvCatalogLoad）", name, asAny(readers.PolarisCatalogPlan), nil},
			{"门户发现文档（load.ts isUsableDiscovery、loadManifest）", name, func(doc map[string]any) any {
				return map[string]any{"可用": readers.PortalUsableDiscovery(doc), "清单地址": readers.PortalManifestURL(doc)}
			}, nil},
		}
	}
	return nil
}

// runReaders 对两批里的同一个文件各跑一遍读方模型并比较。
//
// 按条目比较的读方：同一个名字的条目在两批里内容相同时，读到的内容必须相同；内容不同时（数据更新），
// 读到的内容只能跟着变——不能从读得到变成读不到，不能把原本有内容的字段置成空串。
// 只在新的一批里出现或只在旧的一批里出现的条目不比较（那是数据的增减，由文件一级的结论表达）。
//
// 整体比较的读方：去掉每次生成都会变的值以后，新的一批读到的内容不能比旧的一批少，也不能有不同的内容；
// 多出来的内容不算。
func runReaders(name string, b, c Document) []ReaderCompare {
	var out []ReaderCompare
	for _, s := range readerSpecs(name) {
		out = append(out, readerCompare(s, b, c))
	}
	return out
}

func readerCompare(s readerSpec, b, c Document) ReaderCompare {
	rc := ReaderCompare{Name: s.name, Same: true}
	ob, oc := readers.Stabilize(s.run(b.Doc)), readers.Stabilize(s.run(c.Doc))
	tb, tc := readers.Canon(ob), readers.Canon(oc)
	rejected := "null"
	if tb == rejected || tc == rejected {
		if tb != tc {
			rc.Same, rc.Note = false, "至少一边被读方拒收"
		}
		return rc
	}
	if s.index == nil {
		if lost := missingInNew(ob, oc, ""); len(lost) > 0 {
			rc.Same, rc.Note = false, "新的一批里读不到或不相同："+strings.Join(lost, "、")
		}
		return rc
	}
	gb, gc := readers.InputGroups(s.file, b.Doc), readers.InputGroups(s.file, c.Doc)
	if len(gb) > 0 && len(gc) == 0 {
		rc.Same, rc.Note = false, "新的一批里读方一条都读不到"
		return rc
	}
	ib, ic := s.index(ob), s.index(oc)
	for _, n := range sortedNames(gb) {
		in, ok := gc[n]
		if !ok {
			continue
		}
		pb, pc := readers.StableCanon(ib[n]), readers.StableCanon(ic[n])
		if in == gb[n] {
			if pb != pc {
				rc.Same, rc.Note = false, "条目 "+n+" 的内容没有变，读到的内容变了"
				return rc
			}
			continue
		}
		sb, sc := readers.Canon(readers.Shape(ib[n])), readers.Canon(readers.Shape(ic[n]))
		if sb != sc {
			switch {
			case sc == "null":
				rc.Same, rc.Note = false, "条目 "+n+" 的内容变了以后，读方读不到它了"
			case sb == "null":
				rc.Same, rc.Note = false, "条目 "+n+" 的内容变了以后，读方才读得到它（旧的一批读不到）"
			default:
				rc.Same, rc.Note = false, "条目 "+n+" 的内容变了以后，读方读到的内容结构变了"
			}
			return rc
		}
		if p, yes := readers.Emptified(ib[n], ic[n]); yes {
			rc.Same, rc.Note = false, "条目 "+n+" 的内容变了以后，读方把 "+p+" 置成了空串"
			return rc
		}
	}
	rc.checkRenamed(s, b, c, gc, ib, ic)
	return rc
}

// checkRenamed 处理改名的条目：两批条目数相同时，同一个位置上名字不同的条目算同一条。
// 旧名字读得到、新名字读不到（包括新名字为空）时判为读方读不到这一条。
func (rc *ReaderCompare) checkRenamed(s readerSpec, b, c Document, gc map[string]string, ib, ic map[string]any) {
	eb, ec := readers.InputEntries(s.file, b.Doc), readers.InputEntries(s.file, c.Doc)
	if len(eb) != len(ec) {
		return
	}
	for i := range eb {
		oldName, newName := eb[i].Name, ec[i].Name
		_, kept := gc[oldName]
		oldRead, newRead := !emptyPart(ib[oldName]), newName != "" && !emptyPart(ic[newName])
		if kept || oldName == newName || !oldRead || newRead {
			continue
		}
		rc.Same, rc.Note = false, "条目 "+oldName+" 改名成「"+newName+"」以后，读方读不到它了"
		return
	}
}

// emptyPart 判断读方结果里某个名字对应的部分是不是没有内容。
func emptyPart(v any) bool {
	if list, ok := v.([]any); ok {
		return len(list) == 0
	}
	return v == nil
}

// missingInNew 列出 b 里有而 c 里没有或不相同的内容（数组的下标对齐比较，多出来的不算）。
func missingInNew(b, c any, path string) []string {
	switch bv := b.(type) {
	case map[string]any:
		cv, ok := c.(map[string]any)
		if !ok {
			return []string{pathOrRoot(path)}
		}
		var out []string
		for _, k := range sortedKeys(bv) {
			p := joinPath(path, k)
			v, has := cv[k]
			if !has {
				out = append(out, p)
				continue
			}
			out = append(out, missingInNew(bv[k], v, p)...)
		}
		return out
	case []any:
		cv, ok := c.([]any)
		if !ok {
			return []string{pathOrRoot(path)}
		}
		var out []string
		for i := range bv {
			if i >= len(cv) {
				out = append(out, fmt.Sprintf("%s（少了 %d 项）", pathOrRoot(path), len(bv)-len(cv)))
				break
			}
			out = append(out, missingInNew(bv[i], cv[i], fmt.Sprintf("%s[%d]", path, i))...)
		}
		return out
	default:
		if jsonKind(b) != jsonKind(c) || !jsonEqual(b, c) {
			return []string{pathOrRoot(path)}
		}
	}
	return nil
}

func pathOrRoot(path string) string {
	if path == "" {
		return "（整体）"
	}
	return path
}

// sortedNames 返回 map 的键的字典序。
func sortedNames(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ReaderSummary 是读方模型在一个文件上的结果概况（条数），供人核对模型是否读到了内容。
func ReaderSummary(name string, d Document) []ReaderCompare {
	var out []ReaderCompare
	if d.Err != "" {
		return out
	}
	add := func(reader string, v any) {
		out = append(out, ReaderCompare{Name: reader, Same: true, Note: summarize(v)})
	}
	switch name {
	case "manifest.json":
		add("DevBox 清单（EnvStore.applyManifest）", readers.DevBoxManifest(d.Doc))
		add("网关目录接口（runtimes._normalize）", readers.GatewayNormalize(d.Doc))
	case "python-status.json.gz":
		add("DevBox 状态目录（PyCatalogService.parse）", readers.DevBoxPyStatus(d.Doc))
		add("PolarisTerm 状态索引（dvCatalogLoad）", readers.PolarisCatalog(d.Doc, nil)["status"])
	case "python-packages.json.gz":
		add("DevBox 版本目录（PyVersionsService.parse）", readers.DevBoxPyVersions(d.Doc))
		add("PolarisTerm 版本索引（dvCatalogLoad）", readers.PolarisCatalog(nil, d.Doc)["versions"])
	case "npm-packages.json.gz":
		add("DevBox npm 目录（NpmCatalogService.parse）", readers.DevBoxNpm(d.Doc))
	case "conan-packages.json.gz":
		add("DevBox Conan 目录（ConanCatalogService.parse）", readers.DevBoxConan(d.Doc))
	case DiscoveryFile:
		add("DevBox 发现文档（DiscoveryService.parse）", readers.DevBoxParseDiscovery(d.Doc))
		add("PolarisTerm 发现文档（discParse）", readers.PolarisParseDiscovery(d.Doc))
		add("PolarisTerm 清单加载条件（dvCatalogLoad）", readers.PolarisCatalogPlan(d.Doc))
	}
	return out
}

// summarize 概括一个读方模型的结果：只数条数，不展开内容。
func summarize(v any) string {
	switch x := v.(type) {
	case nil:
		return "读方拒收"
	case map[string][]string:
		return fmt.Sprintf("%d 个包", len(x))
	case map[string]map[string]any:
		return fmt.Sprintf("%d 项", len(x))
	case map[string]any:
		parts := make([]string, 0, len(x))
		for _, k := range sortedKeys(x) {
			switch e := x[k].(type) {
			case map[string]any:
				parts = append(parts, fmt.Sprintf("%s %d 项", k, len(e)))
			case map[string]string:
				parts = append(parts, fmt.Sprintf("%s %d 项", k, len(e)))
			case map[string][]string:
				parts = append(parts, fmt.Sprintf("%s %d 个包", k, len(e)))
			case string:
				parts = append(parts, fmt.Sprintf("%s %q", k, e))
			default:
				if n := length(x[k]); n >= 0 {
					parts = append(parts, fmt.Sprintf("%s %d 条", k, n))
				} else {
					parts = append(parts, fmt.Sprintf("%s %v", k, e))
				}
			}
		}
		return strings.Join(parts, "，")
	case string:
		if x == "" {
			return "没有"
		}
		return x
	}
	if n := length(v); n >= 0 {
		return fmt.Sprintf("%d 条", n)
	}
	return fmt.Sprint(v)
}

// length 返回数组值的长度；不是数组返回 -1。
func length(v any) int {
	switch x := v.(type) {
	case []map[string]string:
		return len(x)
	case []any:
		return len(x)
	}
	return -1
}

// ListFiles 列出目录里属于发布集的文件名（排序后）；基线文件与导出过程的中间文件 fingerprints.json 不算。
func ListFiles(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && (strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".json.gz")) && n != "baseline.json" && n != "fingerprints.json" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
